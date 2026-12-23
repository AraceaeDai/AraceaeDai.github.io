---
title: "从零写一个 Coding Agent（3/8）· 把模型和工具串成闭环：35 行 Agent Loop"
date: 2026-12-15 10:03:00
description: "把第 1 章的模型接口和第 2 章的工具箱接在一起：用 35 行 Go 主循环跑通 model → tool → result 闭环，讲清调用配对、call ID 防重、步数上限与终端串行审批。"
categories:
  - 从零写一个 Coding Agent
  - 1 · 搭出最小闭环
tags:
  - Go
  - Coding Agent
  - Agent Loop
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-03/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 3 章，共 8 章 · [动手验证](#run-example)

## 这一章要做什么，为什么要做
{:#goal}

前两章我们分别做好了两块零件：第 1 章写好了终端多轮聊天和 `Model` 函数签名，第 2 章写好了 `Registry`、Schema 校验、人工审批和四个工作区工具。但到现在为止，它们还是各自孤立的——`Ask` 只会发一次请求拿回纯文本，还不知道工具的存在。

这一章要做的事情很聚焦：**把模型和工具接进同一个 `for` 循环，写出真正能自己“跑测试 → 读报错 → 查文件 → 改代码”的 35 行 Agent Loop（对应提交 `976434445ad9`）。**

![Claude Code 在耗时任务中展示状态与工具调用](/assets/img/coding-agent/claude-code-session.png)
*图 1：Claude Code 处理真实任务时的终端画面（截取自 [claude.com/product/claude-code](https://claude.com/product/claude-code)）。一轮用户输入背后，其实触发了多次模型与工具的往返。*

## 消息结构只加了两个字段
{:#protocol}

为了让模型能提出工具调用、宿主能把执行结果贴回去，第 1 章里极简的 `Message` 和 `Request` 只需要补上几个字段（见 [go/model.go](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/model.go)）：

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

含义非常直白：
- 发出请求时，把第 2 章 `a.Tools.Definitions()` 生成的工具清单塞进 `Request.Tools`，告诉模型外面有哪些工具可用。
- 模型返回时，如果它觉得需要调工具，`Message.Calls` 里就会带上一组 `Call`（每个都有唯一 `ID`、函数名和参数 JSON）；如果它觉得信息够了、`Calls` 为空，说明它准备直接回答用户。
- 宿主执行完某个 `Call`，就构造一条 `Message{Role: "tool", ID: c.ID, Text: result}` 追加到历史里，下一轮再发给模型。

同时 `Online` 的校验条件也微调了一行：以前要求 `m.Text` 不能为空，现在只要 `m.Text` 不为空**或者** `len(m.Calls) > 0` 就放行——因为很多模型在发起工具调用时，正文 `content` 字段本身就是空的。

## 顺着代码走一遍：35 行 `Agent.Ask`
{:#loop}

把第 1 章 18 行的 `agent.go` 升级成完整的闭环，整个文件也才 59 行，核心 `Ask` 方法只有 35 行（[go/agent.go](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/agent.go)）：

~~~go
type Agent struct {
	Model   Model
	History []Message
	Tools   Registry
	Approve func(string) bool
	Out     io.Writer
	Limit   int
	Root    string
}

func New() *Agent {
	d, _ := os.Getwd()
	a := &Agent{Model: Online, Tools: Registry{}, Out: io.Discard, Limit: 20, Root: d}
	Workspace(a.Tools, d)
	return a
}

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

看着这段代码，你会发现一个很有意思的事实：**宿主程序里一行“修 Bug 逻辑”都没写。** 它不知道测试挂了该先搜什么、也不知道改完代码该不该重跑，它只忠实地转着这个圈：

```mermaid
flowchart LR
    U["用户输入 s"] --> Q["草稿切片 q = History + user"]
    Q --> M["调用 a.Model(ctx, Request)"]
    M -->|"出错"| E["直接返回错误<br/>History 不变"]
    M --> V{"每个 c.ID 非空且未重复？"}
    V -->|"不合法"| E2["拒绝并中止<br/>History 不变"]
    V -->|"通过"| C["提交 History = append(q, m)"]
    C --> T{"len(m.Calls) == 0 ?"}
    T -->|"是"| R["返回 m.Text，结束本轮"]
    T -->|"否"| X["逐个执行 a.Tools.Exec<br/>追加 tool 结果到 History"]
    X -->|"step + 1 < Limit"| Q2["q = History"] --> M
    X -->|"跑满 Limit"| L["返回 stopped: model step limit"]
```

*图 2：`Agent.Ask` 的主循环流转。*

拿一次“修好失败的测试”走一遍，能清楚看到 `a.History` 怎么一步步变长：

1. **step 0 发请求前**：先抄一份草稿 `q = [user("修好失败的测试")]`，正式 `a.History` 还没动。
2. **step 0 模型回包**：模型没有直接答复，而是返回 `assistant(calls: [c1: run_command])`。校验通过后，`user` 和这条 `assistant` 一起写入 `a.History`。
3. **step 0 执行工具**：`a.Tools.Exec` 经用户审批后跑完 `go test`，拿到退出码 1 和报错，把 `tool(id: c1, "exit=1...")` 追在末尾，再把 `q` 指向最新的 `a.History`。
4. **step 1 模型回包**：模型看到报错指向 `add.go`，提出 `c2: read_file("add.go")`，宿主读完文件把源码和哈希贴回 `a.History`。
5. **step 2 模型回包**：模型看明白问题后不再附带 `Calls`，直接给出文字结论。循环命中 `len(m.Calls) == 0`，把 `m.Text` 返回，结束。

> **对照正式代码**
> 上述单包版来自提交 [`976434445ad9`](https://github.com/AraceaeDai/e-agent/commit/976434445ad98ee5007d5cff0986a1ff3100661c)。最新版 `e-agent` 将这套通用循环抽离到了 [`go/sdk/core/loop.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/core/loop.go) 的 `core.Loop`，在同样骨架上扩展了 `BeforeTool`/`AfterTool` 钩子、挂起恢复（`ErrYield`）、只读并发批次和运行中插话（`NextInput`）。

## 主循环里新出现的 3 个坑
{:#traps}

相比第 1 章的单轮 `Ask`，加上工具循环后多了三个必须防住的翻车点。

### 1. 工具调用落账后，每一条都必须有回音

第 1 章我们说过，发请求前用草稿 `q` 是为了“失败不污染历史”。但在主循环里，一旦过了 `a.History = append(q, m)` 这一行，且 `m.Calls` 非空，规则就反过来了：

模型在 `m.Calls` 里可能一口气提出 2 个或 3 个工具调用（比如同时读两个文件）。既然带 `Calls` 的 `assistant` 消息已经进了 `a.History`，接下来 `for _, c := range m.Calls` 里的**每一个 `c`** 都必须往 `a.History` 里补一条对应 `ID` 的 `tool` 结果。就算第 2 章里参数校验没过、用户点了拒绝，或者命令跑失败了，`Tools.Exec` 也一样会返回带 `ID: c.ID` 的错误消息写进历史，绝不能半途漏掉某一条——否则下一轮把历史发给模型接口，服务端一看有个 `tool_call_id` 悬在半空没结果，直接把整段会话拒收。

### 2. 模型抽风时：`seen[c.ID]` 防重和 `a.Limit` 保险丝

大模型不是确定性程序，有时会返回空字符串的 `call ID`，或者在同一批调用、甚至跨轮对话里重复使用前面已经用过的编号。如果宿主程序照单全收，工具结果和调用记录就会彻底错位。

所以 `Ask` 进入循环前先收集历史里出现过的 `ID` 放进 `seen`，每轮收到 `m.Calls` 后先全量校验一遍——只要有一条为空或重复，整条 `m` 都不入 `a.History`，直接返回 `"invalid or duplicate call ID"`。（教学版扫描了历史里已完成工具结果的 `m.ID`；最新工程版 [`sdk/core/loop.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/core/loop.go) 会同时扫描 `m.ID` 和 `m.Calls`，以覆盖从中断历史恢复的场景。）

`a.Limit`（默认 20）则是防止模型陷入死循环的保险丝。遇到执拗的模型，改一次代码报错、再改回去又报错，来回打转能把 token 烧干。设了硬上限，跑满 `Limit` 轮就停在 `"stopped: model step limit"`，并且最后一步执行完的工具结果已经留在 `a.History` 里，方便回头复盘它到底卡在哪。

### 3. 终端里多了审批提示，为什么绝对不能随手 `go a.Ask()`

接上工具之后，[go/cli.go](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/cli.go) 里给 `a.Approve` 挂上了终端确认回调：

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

注意看：`a.Approve` 复用了外层 REPL 循环里**同一个 `bufio.Reader`（`r`）**！

这就解释了为什么不能图省事把 `a.Ask` 写成 `go a.Ask(ctx, s)` 丢到后台跑、让主循环继续在前面等用户输入。试想一下：后台的 `Ask` 正停在终端上问你 `Approve? [y/N] `，你敲了一个 `y` 回车，如果主循环也在同时读 `os.Stdin`，根本说不清这个 `y` 到底算同意改文件，还是被主循环一把抢走，当成一句叫 `y` 的新提问发给了大模型。真要支持运行中插话，得像后来 TUI 版本那样把终端输入权统一收归一个所有者再按状态路由；在简单 CLI 里老老实实串行执行，反而最干净。

## 不连真模型，把闭环和上限测透
{:#test}

仓库里的 [go/day06_test.go](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/day06_test.go) 用 12 行代码验证了步数上限触发后会正确停止，且工具结果已经写进了 `a.History[2]`：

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

沿着同一个方式，可以再补两条离线测试，把“两轮闭环正常收尾”和“重复 call ID 不污染历史”一起验证：

~~~go
func TestLoopFlowAndDupID(t *testing.T) {
	t.Run("two-step loop", func(t *testing.T) {
		a := New()
		step := 0
		a.Model = func(_ context.Context, req Request) (Message, error) {
			step++
			if step == 1 {
				return Message{Role: "assistant", Calls: []Call{call("c1", "missing", "{}")}}, nil
			}
			if last := req.Messages[len(req.Messages)-1]; last.Role != "tool" || last.ID != "c1" {
				t.Fatalf("unexpected last message: %+v", last)
			}
			return Message{Role: "assistant", Text: "done"}, nil
		}
		if got := a.Ask(context.Background(), "check"); got != "done" || len(a.History) != 4 {
			t.Fatalf("got=%q len=%d", got, len(a.History))
		}
	})

	t.Run("duplicate call id rejected", func(t *testing.T) {
		a := New()
		a.Model = func(context.Context, Request) (Message, error) {
			return Message{
				Role:  "assistant",
				Calls: []Call{call("dup", "missing", "{}"), call("dup", "missing", "{}")},
			}, nil
		}
		if got := a.Ask(context.Background(), "hi"); got != "invalid or duplicate call ID" || len(a.History) != 0 {
			t.Fatalf("got=%q history=%+v", got, a.History)
		}
	})
}
~~~

## 动手跑一遍
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录切出本章提交并跑测试：

~~~sh
git worktree add --detach ../e-agent-ch03 976434445ad9
cd ../e-agent-ch03/go
go test -count=1 -v -run '^TestLoop$' .
~~~

[查看本章完整源码（`976434445ad9`）](https://github.com/AraceaeDai/e-agent/tree/976434445ad98ee5007d5cff0986a1ff3100661c/go) · [正式多包循环实现（`sdk/core/loop.go`）](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/core/loop.go) · 参考资料：[Pi 的工作原理](https://docs.pi.dev/latest/how-pi-works)

> Go 实现见提交 [`976434445ad9`](https://github.com/AraceaeDai/e-agent/commit/976434445ad98ee5007d5cff0986a1ff3100661c)。

到这一章为止，一个能读代码、经审批改文件、跑测试再把结果喂回模型的 Coding Agent 已经能跑起来了。但它有个很现实的短板：所有历史都躺在内存里，关掉终端就没了；更棘手的是，如果 Agent 正在跑一个改文件或执行脚本的工具，进程突然崩了或者被强杀了，重新打开以后怎么知道那个工具到底执行完没有？下一章我们给它加上持久化会话与崩溃恢复。

---

[第 2 章 · 工具、审批与工作区操作](/posts/coding-agent/ch-02/) · [系列目录](/posts/coding-agent/) · [第 4 章 · 持久化会话与崩溃恢复](/posts/coding-agent/ch-04/)
