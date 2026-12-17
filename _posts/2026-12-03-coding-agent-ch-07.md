---
layout: post
title: "从零写一个 Coding Agent（7/8）· 开放扩展架构：MCP 跨进程协议与 Plugin 钩子"
date: 2026-12-04 12:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, mcp, plugin]
description: "践行对修改封闭、对扩展开放的内核设计：通过 stdio JSON-RPC 2.0 接入跨语言 MCP 外部工具服务，并用单向收紧的 Before 门控与故障隔离的 After 观察钩子构建进程内 Plugin 体系。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-07/
---

[← 返回系列总览](/posts/coding-agent/) · 第 7 / 8 章 · [开闭扩展架构](#architecture) · [MCP 跨进程适配](#mcp) · [Plugin 洋葱钩子](#plugin) · [思想小结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：环绕在工具注册表与执行入口外围的**开放扩展层（`mcp.go` + `plugin.go`）**。
> - **解决的问题**：前六章塑造了稳定紧凑的 Agent 内核。当团队需要接入 Python / Node 编写的外部业务工具（如查工单、读数据库），或定制斜杠命令、企业安全审计钩子时，如何在**不修改 35 行核心主循环**的前提下安全扩展？
> - **核心设计思想**：内核对修改封闭、对扩展开放（一切外部能力收敛为统一 `Tool` 契约）；外部工具强制高危纳管与断线退役；**权限单调收紧原则**（`Before` 只能否决不能豁免，`After` 值拷贝只读隔离）。
> - **源码落点**：`mcp.go`、`plugin.go`（教学提交 [`e9ad9a735b37`](https://github.com/AraceaeDai/e-agent/tree/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go)）。
{: .chapter-guide }

## 内核封闭、边缘开放的双通道扩展架构
{:#architecture}

检验一个内核抽象是否成功，最好的试金石就是接入扩展能力时需不需要去改主循环的 `if-else`。

在真实工程场景中，Agent 的扩展诉求通常来自两个正交方向：
1. **跨进程、跨语言生态接入（MCP）**：复用社区或团队现成的 Python、TypeScript 外部工具服务，通过标准协议发现并调用能力。
2. **同进程策略定制与可观测性（Plugin）**：在宿主内部增加快捷斜杠命令（如 `/test-plan`）、注入自定义拦截策略或将执行记录上报审计系统。

`e-agent` 将这两类扩展全部收敛到既有的命令路由表、第 2 章的 `Registry` 以及一层薄薄的执行包装器 `a.execute()` 上，使 35 行主循环对扩展来源完全无感：

```mermaid
flowchart TB
    subgraph EXT_OUT["跨进程扩展通道（mcp.go）"]
        PROC["外部 MCP 子进程（Python / Node / Go）<br/>stdio JSON-RPC 2.0 通信"]
        DISC["握手与分页原子发现 discover()<br/>注入 server__tool 前缀且强制 Risk = true"]
        PROC <--> DISC
    end

    subgraph EXT_IN["同进程扩展通道（plugin.go）"]
        PCMD["自定义斜杠命令<br/>禁止覆盖内置命令"]
        PTOOL["插件附加工具<br/>克隆注册表原子切换 · 强制 Risk = true"]
        PHOOK["Before 前置策略 / After 后置观察"]
    end

    subgraph CORE["既有封闭内核（零业务侵入）"]
        CLI["cli.go 斜杠命令分派"]
        LOOP["Agent.Ask 35 行主循环"]
        REG["Registry.Exec<br/>Schema 校验 + Approve 人工审批 + 执行"]
    end

    DISC -->|"包装为标准 Tool"| REG
    PTOOL -->|"合并至克隆表"| REG
    PCMD --> CLI
    LOOP -->|"统一调用 a.execute(ctx, c)"| PHOOK
    PHOOK -->|"未否决则进入核心门控"| REG
```

*图 1：MCP 跨进程协议与 Plugin 进程内钩子统一收敛至封闭内核的扩展架构*

## MCP 跨进程协议适配：原子发现、命名空间与故障退役
{:#mcp}

MCP（Model Context Protocol）的本质是用标准化的 **JSON-RPC 2.0** 消息跨越进程边界。宿主拉起外部子进程后，通过其 `stdin` 与 `stdout` 按四步生命周期交互（[`go/mcp.go`](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/mcp.go)）：

```mermaid
sequenceDiagram
    participant Host as e-agent (MCP 客户端)
    participant Sub as 外部 MCP 服务子进程 (stdio)
    participant Reg as 本地 Registry

    Host->>Sub: 1. initialize (protocolVersion: "2024-11-05")
    Sub-->>Host: 校验确认协议版本（不兼容则立即终止清理）
    Host->>Sub: 2. notifications/initialized（单向无 ID 通知）
    loop 分页拉取（上限 100 页，暂存于临时 batch 表）
        Host->>Sub: 3. tools/list (携带 cursor)
        Sub-->>Host: 返回 tools 元数据 + inputSchema + nextCursor
    end
    Host->>Reg: 整批校验通过，以 server__tool 前缀原子合并至 Registry
    Note over Host,Sub: 运行期：与本地工具走同一套 Schema 校验与人工审批
    Host->>Sub: 4. tools/call (单次 30s 超时保护)
    alt 正常响应
        Sub-->>Host: 返回结果，经 16KB clip() 截断后回传模型
    else 超时 / 管道断开 / 用户取消
        Note over Host,Sub: 标记通道 dead = true 并终止子进程<br/>返回 "outcome unknown"，绝不静默重连重试
    end
```

*图 2：MCP 客户端从握手、分页暂存发现到故障退役的全生命周期时序*

看工具发现层 `discover` 的核心实现：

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

这段跨进程适配代码贯彻了四条分布式防御思想：

1. **命名空间硬隔离（`<server>__<tool>`）**：多个外部服务可能同时暴露名为 `search` 或 `query` 的工具。统一冠以服务名前缀（如 `docs__search` 与 `ticket__search`），既消除了与宿主内置工具的命名冲突，也让用户在审批提示中一眼看清请求即将发往哪个外部系统。
2. **外部进程一律按高危纳管（`Risk: true`）**：宿主无法静态验证外部子进程内部有没有写库或发网络请求，因此所有 MCP 工具无条件纳入人工审批与 `16 KB` 输出裁剪保护。
3. **跨页事务暂存（`batch`）**：分页拉取工具定义时先写入临时 `batch`，直到最后一页全部合法才一次性合入正式 `Registry`，防止第 2 页解析失败时在系统里留下一半残缺工具。
4. **双层编号解耦与断线即退役**：底层 `wire()` 自增维护 JSON-RPC 传输序号 `seq`，与大模型生成的 `call ID` 完全解耦，并自动滤除服务端异步推送的无 ID 通知；一旦发生 30 秒超时或管道断裂，立即标记连接退役（`dead = true`）并杀掉失控子进程，返回 `outcome unknown`——与第 4 章一脉相承，对状态不明的跨进程副作用绝不自动重发。

## Plugin 洋葱拦截模型：权限单调收紧与观察者隔离
{:#plugin}

如果说 MCP 解决的是“横向接更多外部工具”，[`go/plugin.go`](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/plugin.go) 解决的就是“纵向切入执行生命周期”。插件结构体仅暴露四个极简扩展点：

~~~go
type Plugin struct {
	Commands map[string]func() string
	Tools    Registry
	Before   func(Call) error
	After    func(Message) error
}
~~~

在工具执行路径上，`a.execute(ctx, c)` 将插件钩子与核心 `Registry.Exec` 编排成一个职责分明的**洋葱模型**：

```mermaid
flowchart LR
    CALL["进入 a.execute(ctx, c)"] --> B{"外层前置环：Plugin.Before(c)<br/>（权限单调收紧门控）"}
    B -->|"任一插件返回 error"| DENY["立即拦截<br/>返回 tool: denied: 具体原因"]
    B -->|"全部放行（无法跳过内层校验）"| CORE["核心安全环：Registry.Exec<br/>Schema 校验 → Approve 人工审批 → 执行"]
    CORE --> A["外层后置环：Plugin.After(m)<br/>（值拷贝传入 · 只读观察）"]
    A -->|"观察器报错仅记日志<br/>绝不覆盖真实结果 m"| RET["向主循环返回真实 Message m"]
```

*图 3：`execute()` 洋葱拦截架构——前置只收紧不放水，后置只观察不篡改*

对照 `Enable` 注册校验与 `execute` 运行拦截的源码：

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

这套插件模型守住了三条至关重要的宿主治理边界：

- **禁止劫持内置命令 + 克隆写时复制注册**：`Enable` 严格阻止插件覆盖 `/exit`、`/resume`、`/compact` 等宿主控制命令；注册附加工具时先在 `maps.Clone(a.Tools)` 副本上校验并统一打上 `Risk = true`，全部无误后才原子替换 `a.Tools`，杜绝半截注册污染。
- **权限单调收紧（Monotonic Tightening）**：`Before` 钩子只拥有“一票否决权”（例如企业安全插件禁止在特定分支调用 `edit_file`），却没有任何接口能替用户豁免内层的 JSON Schema 校验或终端人工审批。扩展只能让系统更严，不能给安全底线开后门。
- **旁路观察者故障隔离**：`After(m)` 接收的是 `Message` 的值拷贝（且当前 `Message.Calls` 为空），插件即便在内部修改 `m.Text` 或因日志服务超时返回错误，也只会在终端留下一行 `observer:` 诊断提示，绝不会篡改或吞没已经实际发生的工具结果。

> **对照主分支多包架构**：最新工程版将这两个扩展子系统独立封装在 [`go/extensions/mcp/`](https://github.com/AraceaeDai/e-agent/tree/main/go/extensions/mcp) 与 [`go/extensions/plugin/`](https://github.com/AraceaeDai/e-agent/tree/main/go/extensions/plugin) 包中，核心 `sdk/core` 循环无需导入任何具体扩展协议。

## 本章核心设计思想小结
{:#summary}

> **设计思想沉淀**
>
> - **用统一抽象消化异构生态（开闭原则）**：无论是本地 Go 函数、插件注入动作还是跨语言 stdio 子进程，只要在边缘适配为统一的 `Tool` 契约，核心调度循环就能永远保持 35 行的纯粹。
> - **扩展权限单调收紧，绝不下放安全豁免权**：良好的插件体系允许外部代码增加限制或采集遥测，但核心沙箱与用户审批门控必须处于洋葱最内层，不受任何扩展绕过。
> - **旁路可观测性与主干执行解耦**：审计、监控类后置钩子必须采用值隔离与错误降级策略，确保辅助系统的抖动永远不会掩盖主干工具的真实执行事实。
{: .thought-box }

仓库中的 [`day10_test.go`](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/day10_test.go)（注入内存 RPC 函数验证 `demo__lookup` 命名空间与审批门控）与 [`day13_test.go`](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/day13_test.go)（验证重复启用拦截，以及 `After` 钩子故意篡改文本并报错时主干结果丝毫不受影响）在纯内存环境下即可跑完全部扩展边界：

~~~go
func TestPlugin(t *testing.T) {
	a := New()
	p := plan()
	p.After = func(m Message) error { m.Text = "changed"; return errors.New("observer") }
	if a.Enable(p) != nil || a.Enable(p) == nil || a.local("/test-plan") == "unknown command" {
		t.Fatal()
	}
	m := a.execute(context.Background(), call("id", "missing", "{}"))
	if m.Text != "error: unknown tool" { // After 的篡改与报错不影响真实工具结果
		t.Fatal(m)
	}
}
~~~

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出本章教学提交，运行 MCP 发现与 Plugin 隔离测试：

~~~sh
git worktree add --detach ../e-agent-ch07 e9ad9a735b37
cd ../e-agent-ch07/go
go test -count=1 -v -run '^(TestDiscover|TestPlugin)$' .
~~~

[查看本章完整源码（`e9ad9a735b37`）](https://github.com/AraceaeDai/e-agent/tree/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go)

- [← 上一章（6/8）：上下文窗口治理与压缩](/posts/coding-agent/ch-06/)
- [返回系列总览](/posts/coding-agent/)
- [下一章（8/8）：客观证据核验与多包 SDK 演进 →](/posts/coding-agent/ch-08/)
{: .chapter-nav }
