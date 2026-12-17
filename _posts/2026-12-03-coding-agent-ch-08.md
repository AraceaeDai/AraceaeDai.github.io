---
layout: post
title: "从零写一个 Coding Agent（8/8）· 客观证据核验与多包 SDK 工程化演进"
date: 2026-12-04 11:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, sdk, tui]
description: "全系列收官之章：用宿主客观证据状态机约束大模型的口头修复结论，走完故障模块复现、修改、重跑与跨进程恢复的全栈闭环，并系统拆解从 800 行单包原型到多包 Go SDK、SSE 流式重组与全屏 TUI 控制队列的工程化架构。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-08/
---

[← 返回系列总览](/posts/coding-agent/) · 第 8 / 8 章 · [客观证据状态机](#evidence) · [全栈毕业闭环](#repair) · [多包工程架构演进](#evolution) · [全系列思想总结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：全系统的**交付核验出口（`report.go`）**，以及从单包教学原型迈向生产级**多包 Go SDK 与全屏 TUI** 的完整工程架构映射。
> - **解决的问题**：大模型有时会在改完代码但未跑测试、甚至测试退出码仍为 `1` 时自信宣称“Bug 已修复”。宿主如何用客观事实约束最终结论？此外，单包原型如何进一步支持 SSE 流式输出、SDK 嵌入和运行中随时插话（`/steer`）？
> - **核心设计思想**：**分离模型主观陈述（Claim）与宿主客观证据（Ground Truth）**；用结构化事件流解耦内核与 UI；用单一输入状态机驱动并发控制队列（`/steer` 与 `/follow`）。
> - **源码落点**：`report.go`（教学终版提交 [`0f25934be177`](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go)）及主分支多包工程实现。
{: .chapter-guide }

## 不轻信口头结论：基于宿主观测的客观证据状态机
{:#evidence}

重度使用过 AI 编程工具的工程师都遇到过一种隐蔽的翻车现象：模型改完源文件后忘了重跑测试，或者最后一次 `go test` 明明返回了非零退出码，模型却在最终总结里信誓旦旦地汇报“所有问题均已解决”。

根源在于，模型的最终文本本质上只是**概率生成的主观陈述（Model Claim）**，而工具沙箱捕获到的文件写入与子进程退出码才是**确定性的客观事实（Host Ground Truth）**。

为了堵上这最后一环，[`go/report.go`](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/report.go) 在宿主侧维护了一个极简却严格的**客观证据状态机**：

```mermaid
stateDiagram-v2
    [*] --> Clean: 会话初始态（Edited 为 false，LastCommand 为空）
    Clean --> EditedUnverified: edit_file 成功落盘（Edited 置 true，清空旧 LastCommand）
    Clean --> CommandPassed: run_command 退出码 == 0
    Clean --> CommandFailed: run_command 退出码 != 0

    CommandPassed --> EditedUnverified: 再次发生 edit_file（旧通过记录立即作废）
    CommandFailed --> EditedUnverified: 再次发生 edit_file

    EditedUnverified --> CommandPassed: 编辑后重跑命令且 exit == 0
    EditedUnverified --> CommandFailed: 编辑后重跑命令但 exit != 0

    EditedUnverified --> ReportWarn: 模型收尾，强制附注 changes unverified
    CommandFailed --> ReportFail: 模型收尾，强制前置 Unresolved command failure
    CommandPassed --> ReportOK: 模型收尾，附上 Recorded evidence exit=0
```

*图 1：`report.go` 编辑与命令验证证据状态机——任何新编辑都会使此前的测试通过证据自动失效*

对应的 36 行实现直接挂接在主循环的工具执行点（`a.record`）与最终收敛出口（`a.report`）上：

~~~go
func (a *Agent) record(c Call, m Message) {
	switch c.Fn.Name {
	case "edit_file":
		if !strings.HasPrefix(m.Text, "error:") {
			a.Edited = true
			a.LastCommand = ""
		}
	case "run_command":
		var v struct{ Exit *int }
		a.LastCommand = "command outcome unverified"
		if json.Unmarshal([]byte(m.Text), &v) == nil && v.Exit != nil {
			a.LastCommand = fmt.Sprintf("%s exit=%d", c.Fn.Arguments, *v.Exit)
			if *v.Exit != 0 {
				a.LastCommand = "FAILED: " + a.LastCommand
			}
		}
	}
}

func (a *Agent) report(text string) string {
	status := a.LastCommand
	if status == "" && a.Edited {
		status = "changes unverified: no completed command after edit"
	}
	if status == "" {
		return "Model: " + text
	}
	if strings.HasPrefix(status, "FAILED:") {
		return "Unresolved command failure: " + status + "\nUnverified model response: " + text
	}
	return "Model: " + text + "\nRecorded evidence: " + status
}
~~~

状态机里最精妙的一笔在于 `case "edit_file":` 中的 **`a.LastCommand = ""`**：哪怕上一分钟测试刚刚全绿，只要模型在最后一刻又顺手改了一行代码却没重跑验证，此前的通过证据立刻作废，最终报告会如实打出 `changes unverified: no completed command after edit`，把“模型说了什么”和“宿主亲眼验证了什么”在视觉上彻底切开。

## 全栈毕业闭环：端到端修复 `testdata/calculator`
{:#repair}

至此，前面八章打造的所有模块终于在贯穿全系列的故障项目 [`go/testdata/calculator/`](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/testdata/calculator)（`Add(a, b)` 误写为 `return a - b`）上完成合拢。

在 [`go/day14_test.go`](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/day14_test.go) 的端到端验收测试 `TestRepair` 中，一次完整的故障修复加跨进程会话恢复，清晰串联起了整套系统的每一层机制：

```mermaid
sequenceDiagram
    actor User as 用户 / 验收测试
    participant AgentA as 实例 A (Prompt + Loop + Report)
    participant Sandbox as 工作区沙箱 (OpenRoot + 哈希锁)
    participant Disk as Session.json (双阶段落盘)
    participant AgentB as 全新实例 B (模拟重启后进程)

    User->>AgentA: "修好失败的测试"（入口动态装配 AGENTS.md 与 Skills 目录）
    AgentA->>Disk: 预写 Started="fail"
    AgentA->>Sandbox: 1. run_command(["go","test","./..."])（经审批）
    Sandbox-->>AgentA: 返回 exit=1, "Add(2,3)=-1, want 5"（登记 FAILED 证据）
    AgentA->>Sandbox: 2. search("Add") & 3. read_file("add.go")（只读免审批，获取哈希 V1）
    AgentA->>Disk: 预写 Started="edit"
    AgentA->>Sandbox: 4. edit_file(version=V1, a - b 改为 a + b)（预览 Diff → 审批 → 二次验哈希原子替换）
    Note over AgentA: 编辑成功，自动清空旧命令记录（进入 EditedUnverified 态）
    AgentA->>Sandbox: 5. run_command(["go","test","./..."])
    Sandbox-->>AgentA: 返回 exit=0, "ok calculator"（更新为 VerifiedPass 态）
    AgentA->>Disk: 落盘完整历史与 Stop 摘要
    AgentA-->>User: 输出 Model 结论 + "Recorded evidence: ... exit=0"

    Note over User,AgentB: 模拟关闭终端并重启新进程
    User->>AgentB: 执行 /resume sessionID（四道校验通过，还原完整上下文）
    User->>AgentB: 追问 "刚才改了哪一行？"
    AgentB-->>User: 基于存档中的 edit_file Diff 证据准确复述修改细节
```

*图 2：串联全系列 8 章模块的端到端故障修复与跨进程恢复时序全景*

## 从 800 行单包原型到生产级多包工程架构
{:#evolution}

按章演进的单包原型（`package agent`，核心代码不到 800 行）刻意把所有文件平铺在 `go/` 根目录下，最大化降低了理解核心机制的认知门槛。当这套内核进一步走向日常主力开发工具与可嵌入组件时，主分支演进出了职责清晰的多包工程架构，重点解决了三项生产级架构命题：

```mermaid
flowchart LR
    subgraph PROTO["单包教学终版（0f25934 · 平铺于 go/）"]
        P1["cli.go + report.go"]
        P2["agent.go + compact.go + budget.go"]
        P3["tools.go + workspace.go + session.go"]
        P4["model.go + prompt.go + skills.go + mcp.go + plugin.go"]
    end

    subgraph PROD["主分支多包工程架构（SDK + 事件总线 + 全屏 TUI）"]
        M1["cmd/eagent + internal/cli + internal/tui + internal/output"]
        M2["sdk + sdk/runtime + sdk/core + sdk/event（通用循环、控制队列与自动脱敏事件流）"]
        M3["sdk/tool + sdk/policy + tools/file,shell + workspace/local + sdk/session"]
        M4["providers/openai（SSE 流式重组）+ extensions/skill,mcp,plugin"]
    end

    P1 -->|"UI 与内核彻底解耦"| M1
    P2 -->|"抽取无 I/O 依赖的 core.Loop"| M2
    P3 -->|"接口化沙箱与策略引擎"| M3
    P4 -->|"流式分片聚合与独立扩展包"| M4
```

*图 3：从单包教学原型到主分支多包工程版的架构演进映射*

### 1. 协议适配演进：SSE 流式输出与分片工具调用重组

在交互体验上，等待模型完整生成几百行分析才一次性刷新屏幕显得过于迟钝。主分支 [`go/providers/openai/stream.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/providers/openai/stream.go) 在不改变外层 `core.Loop` 消息语义的前提下实现了流式适配：一边逐块解析 SSE `Delta.Content` 与 `Delta.Reasoning` 实时推送给界面渲染，一边按 `Index` 在后台缓冲区将碎成数十片的 `tool_calls` JSON 参数重新拼装成完整的 `Call` 数组。**流式的复杂性被彻底消化在适配层内部，内核循环看到的依然是一条干净完整的 `Message`。**

### 2. 交互并发演进：单一输入状态机驱动 `/steer` 插话与 `/follow` 排队

还记得第 3 章留下的那个架构伏笔吗？在简单行式 CLI 中不能并发跑 `go a.Ask()`，否则后台弹出的 `Approve? [y/N]` 会和前台读取新指令争抢同一个 `os.Stdin`。

主分支通过 [`go/internal/tui/`](https://github.com/AraceaeDai/e-agent/tree/main/go/internal/tui) 全屏状态机与 [`go/sdk/runtime/control.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/runtime/control.go) 彻底优雅地解开了这道题：

```mermaid
flowchart TB
    KEY["用户键盘物理输入（TUI 独占唯一读取权）"] --> MODE{"TUI 当前界面焦点状态机"}
    MODE -->|"正处于审批弹窗态"| APR["将按键路由给当前挂起工具的审批 Channel"]
    MODE -->|"Agent 空闲态"| RUN["直接启动新一轮 Runtime 任务"]
    MODE -->|"Agent 运行中：敲入 /steer 指令"| STEER["推入高优 steering 插话队列<br/>当前工具步一结束立即注入下一轮上下文纠偏"]
    MODE -->|"Agent 运行中：敲入 /follow 指令"| FOLLOW["推入 follow 续航队列<br/>等当前任务完整收敛后自动接续执行"]
    MODE -->|"Agent 运行中：取消快捷键"| CANCEL["触发当前任务 Context 取消"]

    APR & STEER & FOLLOW & CANCEL --> LOOP["后台 sdk/core :: Loop<br/>在每步边界轮询 NextInput，全程不直接碰 Stdin"]
```

*图 4：TUI 独占输入所有权并通过 `steering` / `follow` 双队列与后台内核安全协同的架构*

只要后台内核绝不自己去读 `os.Stdin`，而是由 TUI 作为**唯一输入所有者**根据当前交互状态将按键显式分流到“审批通道”“高优插话队列（`steering`）”或“后续排队队列（`follow`）”，并发交互与人工审批就能严丝合缝地共存。

### 3. 可嵌入性演进：脱敏事件流与纯粹的 Go SDK

剥离了 `fmt.Fprintln` 终端硬编码后，内核所有的状态变迁（推理开始、流式增量、工具审批、压缩触发、证据产出）统一收敛为经过 [`go/sdk/event/redact.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/event/redact.go) 自动脱敏的结构化事件流。任何外部 Go 服务只需三行代码即可将整套 Coding Agent 嵌入自身业务（见 [`examples/sdk/main.go`](https://github.com/AraceaeDai/e-agent/blob/main/examples/sdk/main.go)）：

~~~go
a := agent.NewAt(projectRoot)
a.OnEvent = func(e agent.Event) { fmt.Println(e.Sequence, e.Kind) }
result, err := a.Run(ctx, "定位并修复当前模块失败的单元测试")
~~~

## 全系列架构思想回顾
{:#summary}

> **回望 8 章：什么才是一个可靠的 Coding Agent？**
>
> 回头看这趟从 130 行聊天程序到完整工程 SDK 的旅程，你会发现 Coding Agent 真正的核心竞争力从来不在花哨的提示词技巧，而在于**确定性系统工程对非确定性大模型的驯化与托底**：
>
> - **用最小内核承载最大弹性**：核心调度循环始终只有三十余行，不写死一条业务规则，把规划自由度完全释放给模型，同时用 `Registry`、`MCP` 与 `Plugin` 向外无限延展能力边界。
> - **对一切外部跨越保持敬畏**：跨网络请求做超时与脱敏，跨文件读写上 `os.OpenRoot` 与哈希乐观锁，跨进程崩溃做 `Started` 双次落盘与禁止盲目重试，跨模型汇报用宿主真实退出码做客观核验。
> - **用分层视图治理稀缺上下文**：系统提示词按轮无状态装配，`SKILL.md` 目录常驻而正文单次消费，长历史保留审计原件而仅移动 `user` 对齐的视图切点 `Cut`。
>
> 当每一层都守住了自己的状态不变量，大模型强大的推理能力才能真正转化为工程现场可信赖的生产力。
{: .thought-box }

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出教学终版提交，运行包含真实 `go test` 子进程执行、客观证据拦截、保存失败回滚与 MCP 分页发现在内的完整验收套件：

~~~sh
git worktree add --detach ../e-agent-ch08 0f25934be177
cd ../e-agent-ch08/go
go test -count=1 -v -run '^(TestRepair|TestFailedEvidence|TestSaveRollback|TestPagination)$' .
~~~

也可以直接切回主分支，运行多包工程版全量测试或启动全屏 TUI 亲自体验：

~~~sh
cd /path/to/e-agent/go
go test ./...
~~~

[查看教学终版源码（`0f25934be177`）](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go) · [阅读多包工程架构文档（`docs/architecture.md`）](https://github.com/AraceaeDai/e-agent/blob/main/docs/architecture.md) · [查看 SDK 嵌入示例（`examples/sdk/main.go`）](https://github.com/AraceaeDai/e-agent/blob/main/examples/sdk/main.go)

- [← 上一章（7/8）：MCP 与 Plugin 开放扩展](/posts/coding-agent/ch-07/)
- [返回系列总览](/posts/coding-agent/)
{: .chapter-nav }
