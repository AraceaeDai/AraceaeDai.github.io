---
title: "从零写一个 Coding Agent（7/8）· 扩展机制：MCP 外部工具与 Plugin 钩子"
date: 2026-12-15 10:07:00
description: "在不改动主循环的前提下扩展 Coding Agent：用 Go 实现基于 stdio JSON-RPC 2.0 的 MCP 客户端（发现、分页、超时退役）以及 Plugin 自定义命令与 Before/After 钩子。"
categories:
  - 从零写一个 Coding Agent
  - 3 · 扩展与工程化
tags:
  - Go
  - Coding Agent
  - MCP
  - Plugin
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-07/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 7 章，共 8 章 · [动手验证](#run-example)

## 这一章要做什么，为什么要做
{:#goal}

前六章写完，Agent 的内核已经相当完整了。但目前它能调用的工具还只限于 `workspace.go` 里写死的那四个，本地斜杠命令也都是固定的。

真放到日常开发里，扩展需求很快就会冒出来：你想接一个用 Python 或 Node 写的外部服务（比如查数据库、查工单、搜内部文档），或者想给自己的项目加一条 `/test-plan` 快捷命令、在工具执行前加一条自定义拦截规则、在执行后打一份审计日志。

如果每次加一个新能力都要去改 `agent.go` 的主循环，代码很快就会糊成一团。这一章（对应提交 `50c4664b9aee` 与 `e9ad9a735b37`）在不改动主循环骨架的前提下，打开两道扩展口子：

1. **MCP（Model Context Protocol）客户端（`mcp.go`）**：通过标准输入输出（stdio）启动外部进程，自动发现远端工具并挂进第 2 章的 `Registry`。
2. **Plugin 插件机制（`plugin.go`）**：允许注册自定义斜杠命令、附加工具，以及工具执行前后的 `Before` / `After` 钩子。

## 接入 MCP 外部工具：进程握手、发现与断线退役
{:#mcp}

MCP 的核心思路其实很简单：外部工具跑在一个独立子进程里，宿主程序通过它的 `stdin` / `stdout` 用 **JSON-RPC 2.0** 一行一条 JSON 地对话。对 `e-agent` 的主循环来说，MCP 发现回来的工具跟本地 `read_file` 没什么两样——全都被包装成普通的 `Tool` 注册进 `a.Tools`。

一次完整的外部服务接入（`connect` 与 `discover`，见 [go/mcp.go](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/mcp.go)）走四步：

```mermaid
sequenceDiagram
    participant Agent as e-agent（MCP 客户端）
    participant Proc as 外部 MCP 子进程（stdio）

    Agent->>Proc: 1. initialize（protocolVersion: "2024-11-05"）
    Proc-->>Agent: 返回版本确认（版本不匹配直接报错退出）
    Agent->>Proc: 2. notifications/initialized（无 id 通知）
    loop 最多 100 页，直到 nextCursor 为空
        Agent->>Proc: 3. tools/list（带 cursor）
        Proc-->>Agent: 返回工具列表 + inputSchema + nextCursor
    end
    Note over Agent: 全部校验通过后，批量以 "<server>__<tool>"<br/>且 Risk=true 注册进 a.Tools
    Agent->>Proc: 4. 运行期 tools/call（经审批后发起）
    Proc-->>Agent: 返回执行结果（超 30s 或断线则直接标记退役）
```

*图 1：MCP stdio 客户端从启动握手到运行期调用的完整生命周期。*

先看工具发现 `discover` 是怎么把远端工具安全接进本地 `Registry` 的：

~~~go
func discover(ctx context.Context, r Registry, name string, send rpc) error {
	p := Args{}
	batch := Registry{}
	for page := 0; page < 100; page++ {
		v, e := send(ctx, "tools/list", p)
		if e != nil {
			return e
		}
		xs, ok := v["tools"].([]any)
		if !ok {
			return errors.New("invalid tools list")
		}
		for _, x := range xs {
			t, _ := x.(Args)
			n, _ := t["name"].(string)
			s, _ := t["inputSchema"].(Args)
			if n == "" || s == nil {
				return errors.New("invalid MCP tool")
			}
			key := name + "__" + n
			if _, ok := r[key]; ok {
				return errors.New("duplicate " + key)
			}
			e = batch.Add(key, Tool{
				Source: name, Description: fmt.Sprint(t["description"]),
				Schema: s, Risk: true,
				Run: func(ctx context.Context, args Args) (string, error) {
					v, e := send(ctx, "tools/call", Args{"name": n, "arguments": args})
					if e != nil {
						return "", e
					}
					if v["isError"] == true {
						return "", errors.New(clip(encode(v)))
					}
					return clip(encode(v)), nil
				},
			})
			if e != nil {
				return e
			}
		}
		cursor, _ := v["nextCursor"].(string)
		if cursor == "" {
			for k, t := range batch {
				r[k] = t
			}
			return nil
		}
		p["cursor"] = cursor
	}
	return errors.New("too many pages")
}
~~~

这段 50 行代码里有四处专门防翻车的设计：

1. **命名空间隔离（`name + "__" + n`）**：如果同时连了两个外部服务，两边都有一个叫 `search` 的工具，加上服务名前缀变成 `docs__search` 和 `jira__search`，绝不会和内置 `search` 或彼此冲突。
2. **所有外部工具一律强制 `Risk: true`**：外部进程里的代码不受宿主控制，哪怕它自称只是只读查询，宿主也统一要求经过人工审批，而且返回结果同样过一遍 `clip()` 防撑爆上下文。
3. **整批原子提交（`batch`）**：拉取分页列表时先暂存在临时 `batch` 里，万一翻到第 2 页时遇到一个格式残缺的工具定义或网络断开，直接报错返回，不会把第 1 页的半成品工具留在 `a.Tools` 里。
4. **分清两种编号，且通道断了绝不重试**：在底层的 `wire()` 函数里，JSON-RPC 传输层自己维护递增的 `seq`（`1, 2, 3...`），它和模型发来的 `call ID`（比如 `"c1"`）是两套完全独立的编号；读响应时会跳过服务端主动推过来的无 `id` 通知（`resp.Method != "" && resp.ID == 0`），并给每次调用设 30 秒超时。一旦发生断线、取消或超时，`wire()` 会立刻把 `dead = true`、调用 `stop()` 杀掉子进程，并返回 `"MCP disconnected, cancelled or timed out; outcome unknown"`——和第 4 章的崩溃恢复原则一致，**结果未知的外部调用，绝不静默重试**。

## Plugin 钩子：自定义命令、收紧策略与只读观察
{:#plugin}

除了外部进程工具，有时我们还想在 Go 进程内部直接扩展能力。看 [go/plugin.go](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/plugin.go)，整个插件模型只暴露四个扩展点：

~~~go
type Plugin struct {
	Commands map[string]func() string
	Tools    Registry
	Before   func(Call) error
	After    func(Message) error
}
~~~

一个自带的示例插件 `plan()` 只注册了一条快捷命令 `/test-plan`，敲下去就会返回固定的测试排查步骤。真正体现工程边界的，是插件注册 `Enable(p)` 和工具执行包装 `execute(ctx, c)`：

~~~go
func (a *Agent) Enable(p Plugin) error {
	names := map[string]bool{}
	for _, n := range strings.Fields(builtins) {
		names[n] = true
	}
	for _, old := range a.plugins {
		for n := range old.Commands {
			names[n] = true
		}
	}
	for n, f := range p.Commands {
		if names[n] || f == nil || !strings.HasPrefix(n, "/") || strings.ContainsAny(n, " \t\n") {
			return errors.New("invalid or duplicate command " + n)
		}
	}
	next := maps.Clone(a.Tools)
	for n, t := range p.Tools {
		t.Risk = true
		if e := next.Add(n, t); e != nil {
			return e
		}
	}
	p.Commands = maps.Clone(p.Commands)
	a.Tools = next
	a.plugins = append(a.plugins, p)
	return nil
}

func (a *Agent) execute(ctx context.Context, c Call) Message {
	if ctx.Err() != nil {
		return Message{Role: "tool", ID: c.ID, Text: ctx.Err().Error()}
	}
	for _, p := range a.plugins {
		if p.Before != nil {
			if e := p.Before(c); e != nil {
				return Message{Role: "tool", ID: c.ID, Text: "denied: " + e.Error()}
			}
		}
	}
	m := a.Tools.Exec(ctx, c, a.Approve)
	for _, p := range a.plugins {
		if p.After != nil {
			if e := p.After(m); e != nil {
				fmt.Fprintln(a.Out, "observer:", e)
			}
		}
	}
	return m
}
~~~

这两段代码守住了三条非常清晰的规矩：

- **插件不能劫持内置命令，也不能半路注册失败污染状态**：`Enable` 会拒绝和 `/help`、`/exit`、`/compact` 等内置命令或已有插件重名的命令；添加插件工具时先 `maps.Clone(a.Tools)` 并在克隆体上逐个加上 `t.Risk = true`，全部校验通过后才切换 `a.Tools = next`。
- **`Before` 只能收紧，不能放水**：如果某个插件的 `Before(c)` 返回错误，调用立刻被拦下来变成 `denied: ...`；即便所有 `Before` 都返回 `nil`，后面依然要老老实实走 `a.Tools.Exec` 的 Schema 校验和人工审批，插件没有办法替用户绕过安全门。
- **`After` 是只读观察者，失败绝不吃掉真实结果**：假设你写了一个 `After` 钩子把工具结果发去监控平台，结果监控平台挂了或者钩子返回了错误。注意 `After(m)` 拿的是值拷贝的 `Message`，而且就算它返回错误，程序也只是往 `a.Out` 打一行 `observer: ...`，最终返回给主循环和模型的依然是原封不动的真实工具结果 `m`。

> **对照正式代码**
> 上述单包实现来自提交 [`e9ad9a735b37`](https://github.com/AraceaeDai/e-agent/commit/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f)。在最新工程版中，这两块分别独立成了 [`go/extensions/mcp/`](https://github.com/AraceaeDai/e-agent/tree/main/go/extensions/mcp) 和 [`go/extensions/plugin/`](https://github.com/AraceaeDai/e-agent/tree/main/go/extensions/plugin)。

## 用离线测试验证 MCP 发现与 Plugin 隔离
{:#test}

测试 MCP 根本不需要起真实外部子进程——把 `discover` 里的 `send` 替换成匿名函数，[go/day10_test.go](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/day10_test.go) 用 20 行测完了工具发现、命名空间 `demo__lookup`、未审批默认拒绝，以及审批后才真正触发远端调用（`n == 1`）：

~~~go
func TestDiscover(t *testing.T) {
	r := Registry{}
	n := 0
	e := discover(context.Background(), r, "demo", func(_ context.Context, m string, p Args) (Args, error) {
		if m == "tools/list" {
			return Args{"tools": []any{Args{"name": "lookup", "inputSchema": schema("")}}}, nil
		}
		n++
		return nil, errors.New("disconnect")
	})
	if e != nil {
		t.Fatal(e)
	}
	c := call("x", "demo__lookup", "{}")
	r.Exec(context.Background(), c, nil)
	v := r.Exec(context.Background(), c, yes)
	if n != 1 || v.ID != "x" {
		t.Fatal(n, v)
	}
}
~~~

[go/day13_test.go](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/day13_test.go) 则专门测试了重复启用插件被拒、以及 `After` 观察钩子故意改写 `m.Text` 并报错时，返回的依然是原始的 `error: unknown tool`：

~~~go
func TestPlugin(t *testing.T) {
	a := New()
	if a.local("/test-plan") != "unknown command" {
		t.Fatal()
	}
	p := plan()
	p.After = func(m Message) error { m.Text = "changed"; return errors.New("observer") }
	if a.Enable(p) != nil || a.Enable(p) == nil || a.local("/test-plan") == "unknown command" {
		t.Fatal()
	}
	m := a.execute(context.Background(), call("id", "missing", "{}"))
	if m.Text != "error: unknown tool" {
		t.Fatal(m)
	}
}
~~~

## 动手跑一遍
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录切出本章提交并跑扩展测试：

~~~sh
git worktree add --detach ../e-agent-ch07 e9ad9a735b37
cd ../e-agent-ch07/go
go test -count=1 -v -run '^(TestDiscover|TestPlugin)$' .
~~~

[查看本章完整源码（`e9ad9a735b37`）](https://github.com/AraceaeDai/e-agent/tree/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go)

> 对应渐进提交：MCP 外部工具接入 [`50c4664b9aee`](https://github.com/AraceaeDai/e-agent/commit/50c4664b9aee1e50ab2eb0e81095eb8250dbd0c1)、Plugin 钩子与自定义命令 [`e9ad9a735b37`](https://github.com/AraceaeDai/e-agent/commit/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f)。

七章下来，从终端输入、模型调用、安全工具、主循环、会话恢复、提示词分层、上下文压缩到外部扩展，所有零件都已经就位。最后一章，我们回到第 1 章开头那个“修好失败的测试”场景，做一次端到端验收——顺便堵上最后一个很隐蔽的漏洞：模型嘴上说“已经修好了”，我们凭什么相信它？

---

[第 6 章 · 上下文压缩与自动预算](/posts/coding-agent/ch-06/) · [系列目录](/posts/coding-agent/) · [第 8 章 · 端到端修好一条测试与工程化演进](/posts/coding-agent/ch-08/)
