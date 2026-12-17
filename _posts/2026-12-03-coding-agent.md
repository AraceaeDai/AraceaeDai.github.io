---
layout: post
title: "从零写一个 Coding Agent：架构与设计思想总览（Go 实战 · 8 章）"
date: 2026-12-04 20:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, agent-loop, mcp]
description: "结合 Go 开源项目 e-agent，用分层架构图与 8 章递进模块拆解 Coding Agent 的核心设计思想：从对话基座、工具沙箱与 35 行调度内核，到崩溃恢复、提示词分层、上下文压缩、MCP / Plugin 扩展与多包 SDK 演进。"
pin: true
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/
---

> **系列导读**
>
> - **核心目标**：用不到 800 行 Go 核心代码从零搭出一个本地 Coding Agent，再演进为支持流式输出与全屏 TUI 的多包工程 SDK，彻底讲清每一层背后的架构取舍与设计思想。
> - **贯穿实验**：全系列围绕同一个极小故障模块（`Add(2, 3)` 错误返回 `-1`，测试期望 `5`）展开。业务题目足够简单，注意力可以全部聚焦在 Agent 自身的控制流、状态与安全边界上。
> - **对应仓库**：[AraceaeDai/e-agent](https://github.com/AraceaeDai/e-agent)（同时保留按章切分的单包教学提交与主分支多包工程实现）。
{: .chapter-guide }

在终端里对 Claude Code 发一句“帮我修好这个失败的测试”，它会自己跑 `go test`、读报错、定位源码、征求你的同意后修改文件，再重跑测试确认变绿。

拆开来看，大语言模型本身只是一个无状态的文本推理服务：它看不见本地磁盘，不能直接起子进程，断电后也不记得刚才做过什么。真正让模型具备工程执行力、同时又不把代码库搞乱的，是包在模型外面的那层**确定性宿主运行时（Host Runtime）**。

这套 8 章专栏按模块依赖从底向上拆解 [e-agent](https://github.com/AraceaeDai/e-agent) 的架构演进：先搭出“对话基座 + 安全工具 + 35 行调度循环”的最小闭环，再依次补齐崩溃恢复、提示词与 Skills 分层、上下文窗口治理、MCP / Plugin 开放扩展，最后加上客观证据核验与多包 SDK 工程化。

## 全局五层架构与 8 章模块落点
{:#architecture}

整个系统按职责切分为五层。每一章只专注解决其中一层的核心问题，且严格只依赖前面章节已经落地的模块：

```mermaid
flowchart TB
    subgraph L1["1. 交互与会话控制层"]
        CLI["终端 REPL 与命令路由（第 1 章）"]
        TUI["全屏 TUI 与运行中插话队列（第 8 章）"]
    end

    subgraph L2["2. 提示词与上下文治理层"]
        PROMPT["角色底线 + AGENTS.md 动态装配（第 5 章）"]
        SKILL["SKILL.md 目录索引与单次按需加载（第 5 章）"]
        COMPACT["非破坏性视图切点与双重预算压缩（第 6 章）"]
    end

    subgraph L3["3. 调度与状态内核层"]
        LOOP["35 行 Agent Loop 调度内核（第 3 章）"]
        SESS["双阶段原子会话落盘与崩溃恢复（第 4 章）"]
        EVID["编辑与命令退出码客观证据账本（第 8 章）"]
    end

    subgraph L4["4. 工具契约、沙箱与扩展层"]
        REG["Registry 契约、Schema 校验与审批门控（第 2 章）"]
        WS["os.OpenRoot 工作区沙箱与乐观锁编辑（第 2 章）"]
        EXT["MCP 跨进程客户端与 Plugin 洋葱钩子（第 7 章）"]
    end

    subgraph L5["5. 模型适配层"]
        MOD["函数式 Model 抽象与安全 HTTP 调用（第 1 章）"]
        SSE["OpenAI SSE 流式分片重组（第 8 章）"]
    end

    CLI --> LOOP
    TUI --> LOOP
    LOOP --> PROMPT
    PROMPT --> SKILL
    LOOP --> COMPACT
    LOOP --> SESS
    LOOP --> EVID
    COMPACT --> MOD
    MOD --> SSE
    LOOP --> EXT
    EXT --> REG
    REG --> WS
```

*图 1：e-agent 五层整体架构及各模块对应的章节落点*

## 贯穿全系列的五条核心设计思想
{:#philosophy}

写一个能跑通 Demo 的 Agent 只需要几十行胶水代码，但要让它在真实代码库里长期可靠工作，背后依赖五条一以贯之的设计原则：

> **核心设计思想总纲**
>
> 1. **认知与执行解耦，提示词与权限隔离**：模型只负责输出带编号的调用意图（`Call`），绝不直接触碰文件系统或子进程。提示词只用来引导工作流程（如“先读后改”），而路径隔离、参数校验和高危操作审批完全由确定性的 Go 代码强制执行，不把安全寄托在模型的自觉上。
> 2. **状态推进事务化（草稿先行，原子提交）**：没有拿到合法响应前绝不改写正式 `History`；上下文压缩若无正收益或写盘失败立即回滚原会话；插件与外部工具整批校验通过后才切换注册表，杜绝半成品脏状态传染后续轮次。
> 3. **非幂等副作用显式留痕，结果未知绝不静默重试**：修改文件、执行命令、调用外部 MCP 服务都具有外部副作用。执行前必须先落盘 `Started` 意图标记；一旦中途崩溃或断线，恢复时如实标为 `unknown outcome`，把现场判断权交回下一轮上下文，绝不盲目自动重放。
> 4. **上下文按需供给与非破坏性压缩**：系统规则每轮动态注入请求头部而不写入历史；Skills 常驻一行轻量目录、选中时单次消费正文；长对话压缩只移动视图切点 `Cut`，完整原始记录始终保留在磁盘会话中供审计回溯。
> 5. **内核极简封闭，扩展向边缘收敛，交付靠证据兜底**：核心主循环保持 35 行且不含任何具体业务判断，跨语言外部服务（MCP）与自定义拦截逻辑（Plugin）全部通过统一工具表和钩子接入；最终汇报时由宿主核对真实的编辑状态与命令退出码，防止模型虚报修复成功。
{: .thought-box }

## 一条指令穿过系统的完整控制流
{:#control-flow}

把上述五层串起来，当用户在终端输入一句修复任务时，请求在宿主各层之间的真实协同顺序如下：

```mermaid
sequenceDiagram
    actor User as 用户终端
    participant Loop as 调度内核 (agent.go)
    participant Ctx as 提示词与预算 (prompt/budget)
    participant LLM as 模型适配层 (model.go)
    participant Sess as 会话存储 (session.go)
    participant Exec as 插件与工具沙箱 (plugin/tools/workspace)

    User->>Loop: 提交任务文本
    Loop->>Ctx: 装配 AGENTS.md / Skills，检查窗口预算（超限则先切分压缩）
    Ctx->>LLM: 发送系统规则 + 可见历史视图 + 工具定义清单
    LLM-->>Loop: 返回助手消息（含文本或一组带 ID 的工具调用）
    Loop->>Loop: 校验 Call ID 非空且无重复，正式提交助手消息到 History
    alt 包含工具调用
        loop 逐个串行执行调用
            Loop->>Sess: 1. 原子落盘 Started = call.ID（防崩溃黑盒）
            Loop->>Exec: 2. Plugin.Before → Schema 校验 → 人工审批 → 沙箱执行 → Plugin.After
            Exec-->>Loop: 返回绑定 call.ID 的 tool 结果
            Loop->>Loop: 记录编辑与命令退出码证据
            Loop->>Sess: 3. 追加结果并清空 Started，二次原子落盘
        end
        Loop->>Ctx: 携带最新工具结果进入下一轮推理
    else 无工具调用（任务收尾）
        Loop->>User: 结合客观命令退出码证据，输出最终核验报告
    end
```

*图 2：单轮任务在宿主运行时、模型与工具沙箱之间的完整控制流*

这套控制流落在第 8 章终版单包代码（[`go/agent.go`](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/agent.go#L41-L85)）里，主循环依然只有不到 45 行：

~~~go
q := append(append([]Message{}, a.History...), Message{Role: "user", Text: s})
rules := a.prompt()                                // 第 5 章：动态装配角色、AGENTS.md 与 Skills
for step := 0; step < a.Limit; step++ {
	if ctx.Err() != nil {
		return ctx.Err().Error()
	}
	m, e := a.complete(ctx, rules, q)              // 第 6 章：预算预检、自动压缩与模型调用
	if e != nil {
		return e.Error()
	}
	for _, c := range m.Calls {                    // 第 3 章：批量预检调用编号，防空 ID 与重放
		if seen[c.ID] || c.ID == "" {
			return "invalid or duplicate call ID"
		}
		seen[c.ID] = true
	}
	a.History = append(q, m)                       // 第 1 章：拿到合法响应后才事务化提交历史
	if len(m.Calls) == 0 {
		return a.report(m.Text)                    // 第 8 章：核对真实编辑与退出码后输出报告
	}
	for _, c := range m.Calls {
		a.Started = c.ID
		if e := a.save(); e != nil {               // 第 4 章：执行前先落盘意图标记
			return e.Error()
		}
		v := a.execute(ctx, c)                     // 第 2、7 章：插件钩子、Schema 校验、审批与沙箱执行
		a.History = append(a.History, v)
		a.record(c, v)                             // 第 8 章：登记文件修改与命令退出码证据
		a.Started = ""
		if e := a.save(); e != nil {
			return e.Error()
		}
	}
	q = a.History
}
return "stopped: model step limit"
~~~

## 8 章全景导读：每一章解决什么问题
{:#chapters}

下面这张全景表列出了 8 章各自的架构模块、要解决的核心问题与核心设计思想，方便按需查阅或顺次阅读：

| 章节 | 架构模块 | 本章解决的核心问题 | 核心设计思想 |
| --- | --- | --- | --- |
| **[第 1 章](/posts/coding-agent/ch-01/)** | 对话基座（`cli.go` / `model.go` / `agent.go`） | 如何在不引入工具复杂度的前提下，搭出可中断、可离线测试的多轮终端对话底座？ | I/O 与函数式模型解耦；草稿切片事务化提交历史；双路径信号取消 |
| **[第 2 章](/posts/coding-agent/ch-02/)** | 工具与沙箱（`tools.go` / `workspace.go`） | 模型输出的参数不可信，如何安全地赋予程序读写工作区与跑命令的能力？ | 契约校验先行；高危默认拒绝（Fail-Closed）；`os.OpenRoot` 沙箱与哈希乐观锁 |
| **[第 3 章](/posts/coding-agent/ch-03/)** | 调度内核（`agent.go` 主循环） | 如何把无状态模型和本地工具箱串成能自主多步排错的闭环，同时防止失控？ | 零业务编码的“感知—决策—行动”循环；调用与结果强制配对；步数熔断与单一输入源 |
| **[第 4 章](/posts/coding-agent/ch-04/)** | 会话持久化（`session.go`） | 工具执行到一半断电或崩溃，重启恢复后如何还原现场且不引发二次破坏？ | 预写意图（`Started` 双次原子落盘）；区分未启动与结果未知；未知副作用绝不自动重试 |
| **[第 5 章](/posts/coding-agent/ch-05/)** | 提示词分层（`prompt.go` / `skills.go`） | 如何注入项目规范与几十份领域手册，既不撑爆上下文，又不被提示词注入越权？ | 提示词管偏好、代码管权限；每轮无状态装配 `AGENTS.md`；Skills 目录常驻与正文单次消费 |
| **[第 6 章](/posts/coding-agent/ch-06/)** | 上下文治理（`compact.go` / `budget.go`） | 多轮排错攒出几万字日志撑爆窗口时，如何安全压缩且不破坏协议配对与审计记录？ | 保留原历史只移视图切点 `Cut`；强制 `user` 边界对齐防断对；本地预检 + 服务端超限双保险 |
| **[第 7 章](/posts/coding-agent/ch-07/)** | 开放扩展（`mcp.go` / `plugin.go`） | 不改动 35 行核心主循环，如何接入跨语言外部工具服务与自定义拦截策略？ | 开闭原则（外部能力统一收敛为 `Tool`）；整批原子发现与断线退役；`Before` 只收紧、`After` 只读隔离 |
| **[第 8 章](/posts/coding-agent/ch-08/)** | 证据交付与工程演进（`report.go` / 多包 SDK） | 模型口头宣称“已修好”凭什么采信？单包教学原型又如何演进为生产级 SDK 与 TUI？ | 宿主客观证据状态机兜底；事件流解耦；流式分片重组；单一输入所有者驱动运行中插话 |

### 阶段一：搭出最小可用闭环（第 1–3 章）

```mermaid
flowchart LR
    C1["第 1 章：对话基座<br/>终端交互 + 模型适配 + 事务历史"] --> C2["第 2 章：安全工具层<br/>契约校验 + 审批门控 + 工作区沙箱"] --> C3["第 3 章：35 行调度内核<br/>感知—决策—行动多步闭环"]
```

*图 3：阶段一递进关系——先立住对话与工具两块独立基石，再用 35 行循环合拢*

1. **[第 1 章 · 对话基座：终端交互、模型适配与事务化历史](/posts/coding-agent/ch-01/)**
   先不引入任何工具概念，专注打通最底层的三块基石：支持管道与双时机 `Ctrl+C` 取消的终端 REPL、带超时与密钥脱敏的函数式 HTTP 模型适配器，以及在收到合法回复前绝不改写正式账本的“草稿延迟提交”多轮历史。
2. **[第 2 章 · 工具与安全边界：注册表契约、审批门控与工作区沙箱](/posts/coding-agent/ch-02/)**
   把所有来自模型的参数一律视为不可信输入。设计统一的 `Registry` 执行管线（JSON Schema 严格校验 → 变更 Diff 预览 → 高风险默认拒绝审批），并用 `os.OpenRoot` 路径隔离和内容哈希乐观锁实现 `search`、`read_file`、`edit_file`、`run_command` 四个专用工具。
3. **[第 3 章 · 调度内核：用 35 行代码串起 Agent Loop](/posts/coding-agent/ch-03/)**
   将前两章的模型接口与安全工具箱接入同一个调度循环。宿主不写死任何业务排查步骤，只守住四条运行时不变量：工具调用与结果严格一对一配对、`Call ID` 全局防重、`Limit` 步数熔断，以及终端单一输入源的串行审批。

### 阶段二：状态持久化与上下文治理（第 4–6 章）

```mermaid
flowchart LR
    C4["第 4 章：状态持久化<br/>双阶段落盘 + 崩溃恢复状态机"] --> C5["第 5 章：提示词分层<br/>AGENTS.md 热加载 + Skills 按需注入"] --> C6["第 6 章：上下文窗口治理<br/>非破坏性视图切点 + 双重预算压缩"]
```

*图 4：阶段二递进关系——从跨进程持久化状态，走向高质量、可控体积的上下文供给*

4. **[第 4 章 · 状态持久化：会话落盘与崩溃恢复状态机](/posts/coding-agent/ch-04/)**
   围绕“有外部副作用的工具执行到一半崩溃怎么办”展开。通过工具执行前后的 `Started` 双次原子落盘，在 `/resume` 恢复时精确区分 `not started` 与 `unknown outcome`，讲清非幂等操作不能自动重试的系统设计原则。
5. **[第 5 章 · 提示词分层：`AGENTS.md` 项目规约与 Skills 按需加载](/posts/coding-agent/ch-05/)**
   划清“提示词管行为习惯、确定性代码管安全权限”的架构边界。构建三层动态提示词装配器：常驻底线指令、每轮实时读取并记录版本哈希的 `AGENTS.md`，以及平时只暴露目录索引、激活后单次注入正文的 `SKILL.md` 渐进加载机制。
6. **[第 6 章 · 上下文窗口治理：非破坏性压缩与双重预算控制](/posts/coding-agent/ch-06/)**
   用“只推进视图切点 `Cut`、不删除原始 `History`”的非破坏性架构替代粗暴删消息。切点强制对齐 `user` 边界以保护工具调用配对，带压缩正收益校验与写盘失败回滚，并通过“本地双因子估算预检 + 服务端超限兜底重试”实现不重跑工具的自动压缩。

### 阶段三：开放扩展与生产级工程演进（第 7–8 章）

```mermaid
flowchart LR
    C7["第 7 章：开放扩展架构<br/>MCP 跨进程协议 + Plugin 洋葱钩子"] --> C8["第 8 章：证据交付与多包演进<br/>客观退出码核验 + SDK / SSE / 全屏 TUI"]
```

*图 5：阶段三递进关系——对扩展开放内核，并用客观证据与多包架构完成工程闭环*

7. **[第 7 章 · 开放扩展架构：MCP 跨进程协议与 Plugin 钩子](/posts/coding-agent/ch-07/)**
   在不修改 35 行调度内核的前提下打开两类扩展通道：对外实现基于 stdio JSON-RPC 2.0 的 MCP 客户端（版本握手、分页原子发现、命名空间隔离与超时退役）；对内实现支持自定义命令、`Before` 收紧门控与 `After` 只读隔离观察的 Plugin 洋葱模型。
8. **[第 8 章 · 客观证据核验与多包 SDK 工程化演进](/posts/coding-agent/ch-08/)**
   引入 `report.go` 客观证据状态机，用宿主亲眼记录的编辑事实与命令退出码约束模型的口头结论，在故障项目上跑通端到端修复与会话恢复追问；最后完整拆解代码库如何演进为多包 Go SDK、OpenAI SSE 流式分片拼接与支持 `/steer` 插话的全屏 TUI。

## 从教学单包版到多包工程版的架构对照
{:#evolution}

为了兼顾阅读体验与生产可用性，[e-agent](https://github.com/AraceaeDai/e-agent) 仓库同时保留了两套形态：8 章教程精准对应按阶段演进的**单包教学提交**（`c421b6e` 至 `0f25934`，所有源码平铺在 `go/` 根目录，方便逐章对照阅读）；主分支则在此基础上演进为职责解耦的**多包工程架构**：

```mermaid
flowchart LR
    subgraph TUT["单包教学原型（提交 c421b6e 至 0f25934 · go/）"]
        T1["cli.go + report.go"]
        T2["agent.go + compact.go + budget.go"]
        T3["tools.go + workspace.go + session.go"]
        T4["model.go + prompt.go + skills.go + mcp.go + plugin.go"]
    end

    subgraph ENG["主分支多包工程版（SDK + TUI + 流式事件）"]
        E1["cmd/eagent + internal/cli + internal/tui + internal/output"]
        E2["sdk + sdk/runtime + sdk/core（通用循环、插话队列与脱敏事件流）"]
        E3["sdk/tool + sdk/policy + tools/file,shell + workspace/local + sdk/session"]
        E4["providers/openai（SSE 流式重组）+ extensions/skill,mcp,plugin"]
    end

    T1 -->|"拆离终端展示，升级单一输入状态机 TUI"| E1
    T2 -->|"抽取 core.Loop 与结构化 Event 总线"| E2
    T3 -->|"独立策略门控、沙箱接口与会话恢复"| E3
    T4 -->|"独立扩展包与流式增量拼接"| E4
```

*图 6：单包教学原型与主分支多包工程版的模块映射关系*

你可以根据目标选择最顺手的切入方式：

| 你的阅读目标 | 推荐使用的版本 | 入口与操作方式 |
| --- | --- | --- |
| 顺着章节理解每一层的架构演进与核心代码 | 单包教学提交（`c421b6e`–`0f25934`） | 从[第 1 章](/posts/coding-agent/ch-01/)开始，执行每章末尾的 `git worktree` 命令边看边跑 |
| 直接在终端体验流式输出、全屏 TUI 与 `/steer` 插话 | 仓库主分支最新工程版 | 参考仓库 [`go/README.md`](https://github.com/AraceaeDai/e-agent/blob/main/go/README.md) 配置模型环境变量后运行 |
| 将 Agent 内核作为 Go SDK 嵌入自己的业务程序 | 仓库主分支最新工程版 | 阅读 [`docs/architecture.md`](https://github.com/AraceaeDai/e-agent/blob/main/docs/architecture.md) 与 [`examples/sdk/main.go`](https://github.com/AraceaeDai/e-agent/blob/main/examples/sdk/main.go) |

## 环境准备与快速运行
{:#quickstart}

本地验证需要 **Go 1.25.4 或更高版本**与 Git。克隆仓库后，无需配置任何大模型密钥即可直接跑通全量离线回归测试：

~~~sh
git clone https://github.com/AraceaeDai/e-agent.git
cd e-agent/go
go test ./...
~~~

若准备连接真实在线模型做交互实验，建议使用不含敏感文件的独立测试目录；涉及命令执行与外部 MCP 子进程时，请在终端审批提示中核对具体参数与工作目录。

- [开始阅读第 1 章：对话基座 →](/posts/coding-agent/ch-01/)
- [查看 e-agent 源码仓库](https://github.com/AraceaeDai/e-agent)
- [直接跳到第 8 章看端到端验收与 SDK 演进 →](/posts/coding-agent/ch-08/)
{: .chapter-nav }
