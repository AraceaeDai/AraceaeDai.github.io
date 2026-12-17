---
layout: post
title: "从零写一个 Coding Agent（3/8）· 调度内核：用 35 行代码串起 Agent Loop"
date: 2026-12-04 16:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, agent-loop]
description: "将对话模型与安全工具箱合拢为自主排错闭环：拆解零业务硬编码的“感知—决策—行动”协同架构，以及守护 35 行调度内核的四条核心运行时不变量。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-03/
---

[← 返回系列总览](/posts/coding-agent/) · 第 3 / 8 章 · [协同架构](#architecture) · [35 行主循环](#loop) · [运行时不变量](#invariants) · [思想小结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：全系统的心脏——连接无状态推理模型与有状态本地工具沙箱的**核心调度循环（`Agent.Ask`）**。
> - **解决的问题**：前两章分别造好了“会聊天的脑”和“守规矩的手”。这一章将两者合拢，让程序能够围绕一个目标自主完成“跑测试 → 读报错 → 查源码 → 改文件 → 再验证”的多步闭环。
> - **核心设计思想**：宿主零业务启发式编码（模型管动态规划，宿主守状态不变量）；工具调用与结果严格一对一配对；调用标识全局防重与步数熔断；单一终端输入所有者原则。
> - **源码落点**：`model.go`、`agent.go`、`cli.go`（教学提交 [`976434445ad9`](https://github.com/AraceaeDai/e-agent/tree/976434445ad98ee5007d5cff0986a1ff3100661c/go)）。
{: .chapter-guide }

## 零业务编码的“感知—决策—行动”协同架构
{:#architecture}

很多人第一次接触 Coding Agent 时，以为程序内部写满了复杂的流程图：“如果用户提到测试失败，就先调 `run_command`，如果退出码非零，再去搜报错里的文件名……”。

事实上，一旦把排查步骤硬编码进宿主程序，它就退化成了一个死板的自动化脚本。真正的 Agent 架构采用的是一种极简的职责分工：**宿主内核一行具体的修 Bug 业务规则都不写，只负责驱动“请求推理 → 执行动作 → 写回观测证据”的通用状态循环。**

![Claude Code 在耗时任务中展示状态与工具调用](/assets/img/coding-agent/claude-code-session.png)
*图 1：Claude Code 处理真实任务时的终端过程（截取自 [claude.com/product/claude-code](https://claude.com/product/claude-code)）。用户的一句提问在后台展开为多轮模型决策与工具观测的交替接力。*
{: .fig-caption }

在这个闭环里，推理模型、调度内核与工具沙箱三方各自守住清晰的边界：

```mermaid
flowchart TB
    subgraph BRAIN["无状态规划层（LLM 推理服务）"]
        DECIDE["读取历史消息与可用工具清单<br/>决定下一步：发起工具调用 Calls 或直接给出最终回复 Text"]
    end

    subgraph KERNEL["确定性调度内核（agent.go :: Ask）"]
        STATE["维护对话账本 a.History"]
        GUARD["执行运行时不变量检查<br/>Call ID 全局去重 · 步数熔断 Limit · 取消检查 ctx.Err()"]
        STATE --> GUARD
    end

    subgraph HANDS["受控执行层（tools.go + workspace.go）"]
        EXEC["Registry.Exec<br/>Schema 校验 → Diff 预览与人工审批 → 沙箱读写/跑命令"]
    end

    KERNEL -->|"1. 发送 Messages + Tools 定义"| BRAIN
    BRAIN -->|"2. 返回 assistant 消息（含 Calls）"| KERNEL
    KERNEL -->|"3. 逐条分派 Call"| HANDS
    HANDS -->|"4. 返回绑定 Call.ID 的观测事实"| KERNEL
    KERNEL -.->|"5. 追加结果到 History，进入下一轮"| BRAIN
```

*图 2：规划、调度与执行三方解耦的 Agent Loop 协同架构*

为了让这套往返跑通，第 1 章的 `Message` 与 `Request` 协议只需增量扩展三个字段（[`go/model.go`](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/model.go)）：

~~~go
type Message struct {
	ID    string `json:"tool_call_id,omitempty"`
	Calls []Call `json:"tool_calls,omitempty"`
	Role  string `json:"role"`
	Text  string `json:"content"`
}
type Request struct {
	Tools    []Args    `json:"tools,omitempty"`
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}
~~~

去程通过 `Request.Tools` 告知模型有哪些工具契约可用；回程若 `Message.Calls` 非空，代表模型请求宿主代为执行外部动作（此时允许正文 `Text` 为空）；宿主执行完毕后，以 `Role: "tool"` 且携带相同 `tool_call_id` 的消息把观测事实贴回历史。

## 35 行调度内核的控制流与账本演进
{:#loop}

把第 1 章的 `agent.go` 升级为完整的多步闭环后，核心 `Ask` 方法一共只有 35 行（[`go/agent.go`](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/agent.go)）：

~~~go
func (a *Agent) Ask(ctx context.Context, s string) string {
	q := append(append([]Message{}, a.History...), Message{Role: "user", Text: s})
	seen := map[string]bool{}
	for _, m := range a.History {
		if m.ID != "" {
			seen[m.ID] = true
		}
	}
	for step := 0; step < a.Limit; step++ {
		if ctx.Err() != nil {
			return ctx.Err().Error()
		}
		m, e := a.Model(ctx, Request{Messages: q, Tools: a.Tools.Definitions()})
		if e != nil {
			return e.Error()
		}
		for _, c := range m.Calls {
			if seen[c.ID] || c.ID == "" {
				return "invalid or duplicate call ID"
			}
			seen[c.ID] = true
		}
		a.History = append(q, m)
		if len(m.Calls) == 0 {
			return m.Text
		}
		for _, c := range m.Calls {
			fmt.Fprintln(a.Out, "tool", c.ID, c.Fn.Name)
			v := a.Tools.Exec(ctx, c, a.Approve)
			a.History = append(a.History, v)
			fmt.Fprintln(a.Out, c.ID, v.Text)
		}
		q = a.History
	}
	return "stopped: model step limit"
}
~~~

将这 35 行展开为状态控制流，可以清晰看到一次提问如何在“继续探索”与“收敛退出”之间流转：

```mermaid
flowchart LR
    U["用户输入任务 s"] --> Q["构造候选草稿<br/>q = History + user"]
    Q --> CHK{"ctx 未取消且<br/>step < Limit ?"}
    CHK -->|"超步数"| STOP["熔断退出<br/>stopped: model step limit"]
    CHK -->|"通过"| REQ["调用 a.Model(q, Tools)"]
    REQ -->|"网络/协议错误"| ERR["中止返回错误<br/>未提交步骤不污染 History"]
    REQ -->|"拿到消息 m"| IDCHK{"整批预检 m.Calls<br/>ID 非空且不在 seen 中？"}
    IDCHK -->|"不合法"| IDERR["拒绝整条消息并退出"]
    IDCHK -->|"合法"| COMMIT["正式写入账本<br/>History = append(q, m)"]
    COMMIT --> DONE{"len(m.Calls) == 0 ?"}
    DONE -->|"是（收敛完成）"| ANS["返回最终回答 m.Text"]
    DONE -->|"否（继续行动）"| RUN["按序执行全部 Calls<br/>逐条追加 tool 结果到 History"]
    RUN --> NEXT["q = History · step++"] --> CHK
```

*图 3：`Agent.Ask` 35 行调度主循环的完整控制流*

以一次典型的“定位测试失败”为例，消息账本 `a.History` 在三步循环中的增长轨迹如下：

```mermaid
sequenceDiagram
    participant H as a.History 消息账本
    participant L as Agent.Ask 循环
    participant M as 模型服务
    participant T as 工具沙箱

    Note over H,T: Step 0：首次推理（先在草稿 q 上试探）
    L->>M: 发送 [user: "检查测试为什么失败"] + Tools
    M-->>L: 返回 assistant(calls: [c1: run_command("go test")])
    L->>H: 校验通过，提交 user + assistant(c1)
    L->>T: 执行 c1（经用户审批）
    T-->>L: 返回 exit=1 与断言报错日志
    L->>H: 追加 tool(id=c1, "exit=1...")

    Note over H,T: Step 1：携带真实报错进入第二轮推理
    L->>M: 发送 [user, assistant(c1), tool(c1)] + Tools
    M-->>L: 返回 assistant(calls: [c2: read_file("add.go")])
    L->>H: 提交 assistant(c2)
    L->>T: 执行 c2（只读免审批）
    T-->>L: 返回 version 哈希与 return a - b 源码
    L->>H: 追加 tool(id=c2, "version ...")

    Note over H,T: Step 2：信息充足，收敛退出
    L->>M: 发送完整 5 条上下文
    M-->>L: 返回纯文本 assistant(calls: [], text: "add.go 第 3 行误写为减号")
    L->>H: 提交最终 assistant 消息，结束本轮循环
```

*图 4：多步排错过程中消息账本 `a.History` 的成对演进轨迹*

## 守护调度内核的四条运行时不变量
{:#invariants}

为什么这段不到 40 行的循环能在真实环境里稳健运转？因为它严格维护了四条系统级不变量：

### 1. 提交前事务隔离，提交后配对闭环

在 `a.History = append(q, m)` 这一行之前，所有错误（网络超时、空回复、`Call ID` 重复）都会直接中止返回，账本保持原样；但一旦携带 `m.Calls` 的 `assistant` 消息正式写入 `a.History`，**批次内的每一个 `Call` 就都必须写入一条具有相同 `ID` 的 `tool` 结果消息**。

第 2 章 `Registry.Exec` 的设计在这里发挥了关键衔接作用：无论某个调用是参数非法、被用户敲 `N` 拒绝，还是运行报错，它返回的始终是一条合法的 `Message{Role: "tool", ID: c.ID}`。因此账本中永远不会出现“悬空的工具调用”，保证了下一轮发往任何大模型 API 时的协议合法性。

### 2. 调用编号整批预检，阻断幻觉重放

大模型并非确定性状态机，偶尔会生成空 `ID` 或重复引用历史中已用过的 `call ID`。如果边执行边检查，可能出现“第 1 个工具已经改了磁盘文件，第 2 个工具才发现 ID 重复被迫中止”的半截脏现场。

因此内核在提交 `m` 和执行任何工具**之前**，先用 `seen` 集合对本轮 `m.Calls` 做整批原子预检——只要有一个编号异常，整批拒绝，一个工具都不启动。（主分支工程版 [`go/sdk/core/loop.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/core/loop.go) 进一步同时扫描历史中的 `m.ID` 与 `m.Calls`，连崩溃恢复历史一并覆盖。）

### 3. 用确定性步数上界（`a.Limit`）约束非确定性循环

把循环退出权交给大模型，就必须防范它在同一个编译报错上来回修改试探、陷入死循环烧光 Token。`a.Limit`（默认 20 步）充当了内核的硬熔断器：一旦耗尽步数预算，循环在保存完最后一步工具观测结果后确定性退出，既止住费用损耗，又保留完整现场供人类接手诊断。

### 4. 单一终端输入所有者原则（为什么 CLI 阶段必须串行）

接入工具后，[`go/cli.go`](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/cli.go) 为 `a.Approve` 挂载了共享同一个 `bufio.Reader` 的终端审批函数：

~~~go
r := bufio.NewReader(in)
a.Out = out
a.Approve = func(detail string) bool {
	fmt.Fprintln(out, detail)
	fmt.Fprint(out, "Approve? [y/N] ")
	s, e := r.ReadString('\n')
	return e == nil && strings.TrimSpace(s) == "y"
}
~~~

这里揭示了一条重要的终端架构原则：**同一时刻只能有一个状态机拥有 `stdin` 的解释权。** 如果在普通行式 CLI 里草率地用 `go a.Ask()` 把循环丢到后台协程、同时让外层 REPL 继续读输入，当后台弹出 `Approve? [y/N]` 而用户敲下 `y` 时，两个协程争抢同一个输入流，系统根本无法判定这个 `y` 是“批准改文件”还是“发一条内容为 `y` 的新提问”。

所以在行式 CLI 形态下，严格串行是最自洽的架构；直到第 8 章升级为独占键盘事件循环的全屏 TUI，由 UI 状态机统一接管输入路由后，我们才在此基础上安全地打开运行中插话（`/steer`）与排队（`/follow`）。

## 本章核心设计思想小结
{:#summary}

> **设计思想沉淀**
>
> - **智能归模型，不变量归内核**：不要在宿主代码里硬编码任务步骤。把“下一步做什么”彻底交给模型的上下文推理，把“ID 唯一、调用配对、步数封顶、输入互斥”牢牢锁在确定性的 35 行内核里。
> - **先整批校验，再产生副作用**：面对模型一次返回的多个工具请求，先完成全部元数据合法性预检再落账执行，避免部分执行带来的状态撕裂。
> - **错误也是观测闭环的一部分**：工具被拒或执行失败不是调度循环崩溃的理由，将失败原因结构化回填进历史账本，模型才能在下一轮自我修正或礼貌停手。
{: .thought-box }

仓库中的 [`day06_test.go`](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/day06_test.go) 用 12 行代码验证了步数熔断不变量——将 `a.Limit` 设为 `1`，确认触发上限时准时停在 `stopped: model step limit`，且当轮工具回执已准确写入 `a.History[2]`：

~~~go
func TestLoop(t *testing.T) {
	a := New()
	a.Limit = 1
	a.Model = func(context.Context, Request) (Message, error) {
		return Message{Role: "assistant", Calls: []Call{call("x", "missing", "{}")}}, nil
	}
	if !strings.Contains(a.Ask(context.Background(), "go"), "limit") || a.History[2].ID != "x" {
		t.Fatal(a.History)
	}
}
~~~

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出本章教学提交并运行主循环测试：

~~~sh
git worktree add --detach ../e-agent-ch03 976434445ad9
cd ../e-agent-ch03/go
go test -count=1 -v -run '^TestLoop$' .
~~~

[查看本章完整源码（`976434445ad9`）](https://github.com/AraceaeDai/e-agent/tree/976434445ad98ee5007d5cff0986a1ff3100661c/go) · [对照主分支通用循环（`sdk/core/loop.go`）](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/core/loop.go)

- [← 上一章（2/8）：工具与安全边界](/posts/coding-agent/ch-02/)
- [返回系列总览](/posts/coding-agent/)
- [下一章（4/8）：持久化会话与崩溃恢复 →](/posts/coding-agent/ch-04/)
{: .chapter-nav }
