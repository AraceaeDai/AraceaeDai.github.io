---
title: "从零写一个 Coding Agent（8/8）· 端到端修好一条测试与工程化演进"
date: 2026-12-15 10:08:00
description: "收官之章：加上工具证据核验防止模型虚报修复成功，在真实测试模块上走完复现、修改、重跑与恢复追问的全链路，并对照拆解 e-agent 如何从单包原型演进到多包 SDK、SSE 流式与全屏 TUI。"
categories:
  - 从零写一个 Coding Agent
  - 3 · 扩展与工程化
tags:
  - Go
  - Coding Agent
  - SDK
  - TUI
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-08/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 8 章，共 8 章 · [动手验证](#run-example)

## 这一章要做什么，为什么要做
{:#goal}

回到第 1 章开头那个场景：你在终端里敲一句“帮我修好这个失败的测试”，希望 Agent 自己跑测试、查代码、经你批准改文件、重跑变绿，重启后还能追问它改了哪一行。

前面七章已经把所有零件造齐了，但在真正交付之前，还有一个用过 AI 编程工具的人都遇到过的尴尬问题：**模型有时会“嘴上说修好了”。** 比如它改完 `add.go` 就自信满满地回复“问题已修复”，压根没重跑 `go test`；或者重跑了、退出码明明是 `1`，它却在总结里含糊其辞地说“逻辑已经修正”。

这一章做两件事收尾：

1. **给主循环加上客观证据核验（`report.go`，提交 `0f25934be177`）**，并在极小故障项目 `testdata/calculator` 上走完从复现到恢复追问的完整闭环。
2. **对照最新工程版 `e-agent`**，看看这套不到 800 行的单包原型，后来是怎么拆成可嵌入的多包 Go SDK、接上 SSE 流式输出和全屏 TUI，并安全实现运行中插话（`/steer`）与排队（`/follow`）的。

## 凭证据说话，不轻信模型的口头结论：`report.go`
{:#evidence}

为了防止模型虚报战果，宿主程序不能只把 `m.Text` 原样打印出来，而是要在工具执行完之后自己记一本客观的“事实账”（[go/report.go](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/report.go)，一共 36 行）：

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

在主循环里，每跑完一个工具就调一次 `a.record(c, v)`，等模型不再调工具准备收尾时，用 `return a.report(m.Text)` 替代直接 `return m.Text`。这里有三个非常细心的设计：

- **一改文件，旧的测试通过记录立刻作废**：只要 `edit_file` 成功落盘，`a.Edited` 置为 `true`，同时把之前的 `a.LastCommand` 清空。如果模型改完文件就想直接宣布胜利、`report` 会立刻追附一句 `changes unverified: no completed command after edit`。
- **失败的命令盖不住**：如果最后一次 `run_command` 退出码不是 `0`，哪怕模型正文写着 `"fixed"`，最终返回给用户的文本开头都会被强制标上 `Unresolved command failure: FAILED: ...` 和 `Unverified model response:`。
- **区分了“模型说的”和“宿主亲眼看到的”**：所有正常通过的修复，都会把模型回复和宿主记录的真实退出码分两行打印出来（`Model: ...` 和 `Recorded evidence: ... exit=0`），用户一眼就能分辨哪句是模型推理、哪句是真实执行结果。

## 端到端走一遍：修好 `testdata/calculator`
{:#repair}

仓库里的故障样例 [go/testdata/calculator/](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/testdata/calculator) 故意做得很小，把注意力全留给 Agent 的行为：

~~~go
// add.go
package calculator

func Add(a, b int) int { return a - b }
~~~

~~~go
// add_test.go
package calculator

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2,3)=%d, want 5", got)
	}
}
~~~

在 [go/day14_test.go](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/day14_test.go) 的 `TestRepair` 里，前面七章写的所有模块第一次完整串联到了一起：

~~~text
> 帮我修好这条失败的测试
tool fail run_command  -> {"exit":1,"stdout":"--- FAIL: TestAdd: Add(2,3)=-1, want 5"}
tool find search       -> add.go:3: func Add(a, b int) int { return a - b }
tool read read_file    -> version <sha256>\n1 package calculator\n3 func Add...
tool edit edit_file    -> Approve? [y/N] y -> 已原子替换为 return a + b
tool pass run_command  -> {"exit":0,"stdout":"ok calculator"}
Model: finished
Recorded evidence: {"argv":["go","test","./..."]} exit=0

# 模拟重启：新建一个 Agent 实例，用 /resume 恢复刚才的会话
> 刚才改了哪一行？
# 恢复后的历史里完整保留着 edit_file 的 diff 证据，模型能直接指出 a - b -> a + b
~~~

整条链路上没有任何魔法：
- `fail` 用 `run_command` 拿到了真实的 `exit=1`；
- `find` 和 `read` 都是只读工具，自动放行并拿到文件版本哈希；
- `edit` 拿着版本哈希通过 `Preview` 和审批后原子写入，并清空旧命令记录；
- `pass` 重跑 `go test ./...` 拿到 `exit=0`，让 `report()` 输出了可核验的证据；
- 最后新建一个全新 `Agent` 实例 `b`，只靠磁盘上的会话 JSON 完成 `/resume`，把上下文接上并回答追问。

## 从单包教学原型，演进到多包工程版 `e-agent`
{:#evolution}

到这里，全系列 8 章对应的单包教学代码（提交 `c421b6e0e5f5` 到 `0f25934be177`）已经全部跑通。所有核心文件平铺在 `go/` 根目录，总共不过几百行，非常适合顺着 git 历史从头读到尾。

但如果要把它当成一个每天真的在用的工具，或者嵌入到别的 Go 服务里，单包结构就会碰到几个新需求：

1. **流式输出（SSE）**：等大模型憋完一整段代码才吐出来太慢了，需要边生成边刷新屏幕。
2. **全屏终端界面与运行中插话**：第 3 章我们聊过，在简单 CLI 里不能随手并发 `go a.Ask()`，因为审批提示会和主循环抢 `os.Stdin`。要想支持模型干活到一半时随时插话（`/steer`）或者把下一条指令排进队列（`/follow`），必须把终端输入收归一个统一的状态机来管理。
3. **可观测事件流与 SDK 嵌入**：外部程序调用 Agent 时，往往想订阅每一步的状态变化（发请求、跑工具、审批、压缩）并统一做密钥脱敏，而不是去解析 `fmt.Fprintln` 打出来的纯文本。

所以在完成教学提交之后，[e-agent](https://github.com/AraceaeDai/e-agent) 仓库主分支继续演进成了多包工程架构：

```mermaid
flowchart LR
    subgraph TUT["单包教学版（提交 0f25934 · go/）"]
        T1["cli.go / report.go"]
        T2["agent.go / compact.go / budget.go"]
        T3["tools.go / workspace.go / session.go"]
        T4["model.go / prompt.go / skills.go / mcp.go / plugin.go"]
    end

    subgraph ENG["最新工程版（多包 SDK + TUI）"]
        E1["cmd/eagent + internal/cli + internal/tui + internal/output"]
        E2["sdk + sdk/runtime + sdk/core（通用循环、控制队列与事件流）"]
        E3["tools/file + tools/shell + workspace/local + sdk/session"]
        E4["providers/openai（SSE 流式）+ extensions/skill,mcp,plugin"]
    end

    T1 -->|"拆离展示层，新增全屏 TUI"| E1
    T2 -->|"抽取 core.Loop、controlState 与 Event"| E2
    T3 -->|"抽象 Workspace 与公开工具契约"| E3
    T4 -->|"独立扩展包与流式分片拼接"| E4
```

*图 1：从单包教学版到最新多包工程版的模块演进对照。*

几个关键演进点都可以在主分支直接对照源码来看：

- **SSE 流式拼接（[`go/providers/openai/stream.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/providers/openai/stream.go)）**：逐行解析 SSE chunk，实时回调增量正文（`Delta.Content`）和推理片段（`Delta.Reasoning`），同时按 `Index` 把分片发来的 `tool_calls` 参数重新拼回完整的 `Call`——外层的 `core.Loop` 依然只看到一条规整的 `Message`。
- **运行中控制队列（[`go/sdk/runtime/control.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/runtime/control.go) + [`go/internal/tui/`](https://github.com/AraceaeDai/e-agent/tree/main/go/internal/tui)）**：TUI 独占终端输入后，通过 `controlState` 维护 `steering`（插话）和 `follow`（排队）两个队列，结合 `core.Loop` 的 `NextInput` 和 `ErrYield` 挂起恢复，在不抢占标准输入的前提下把并发交互做了出来。
- **像普通 Go 库一样嵌入（[`examples/sdk/main.go`](https://github.com/AraceaeDai/e-agent/blob/main/examples/sdk/main.go)）**：拆包之后，任何 Go 项目都可以直接引入 `eagent/sdk`，订阅结构化事件流（自动经过 `sdk/event/redact.go` 脱敏）：

~~~go
a := agent.NewAt(root)
a.OnEvent = func(e agent.Event) { fmt.Println(e.Sequence, e.Kind) }
// 不替换 a.Model 时默认调用已配置的在线模型；离线测试可注入假模型函数
result, err := a.Run(context.Background(), "hello")
~~~

## 动手跑一遍
{:#run-example}

先在教学终版提交 `0f25934be177` 上跑完端到端修复与几组关键回归测试（包含真实 `go test` 子进程、证据核验、保存失败回滚与 MCP 分页）：

~~~sh
git worktree add --detach ../e-agent-ch08 0f25934be177
cd ../e-agent-ch08/go
go test -count=1 -v -run '^(TestRepair|TestFailedEvidence|TestSaveRollback|TestPagination)$' .
~~~

也可以直接回到仓库主分支，运行最新多包工程版的全量离线测试，或直接启动全屏 TUI 体验：

~~~sh
cd /path/to/e-agent/go
go test ./...
~~~

[查看教学终版源码（`0f25934be177`）](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go) · [查看多包工程架构说明（`docs/architecture.md`）](https://github.com/AraceaeDai/e-agent/blob/main/docs/architecture.md) · [SDK 嵌入示例（`examples/sdk/main.go`）](https://github.com/AraceaeDai/e-agent/blob/main/examples/sdk/main.go)

> 教学终版实现见提交 [`0f25934be177`](https://github.com/AraceaeDai/e-agent/commit/0f25934be1772e77dbcd2e03d25b9931189ceb2b)。

回头看这 8 章，从第 1 章 130 行的终端多轮聊天程序起步，一步步补上安全工具、35 行主循环、双次落盘恢复、`AGENTS.md` 与 Skills、上下文压缩、MCP/Plugin 扩展，再到客观证据核验与多包工程化，Coding Agent 并没有什么神秘的黑魔法——核心循环几十行就写得完，真正决定它能不能放心交给你改代码的，全是那些守在边缘的状态、权限和恢复细节。

---

[第 7 章 · MCP 外部工具与 Plugin 钩子](/posts/coding-agent/ch-07/) · [返回系列目录](/posts/coding-agent/)
