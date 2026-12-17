---
layout: post
title: "从零写一个 Coding Agent（1/8）· 对话基座：终端交互、模型适配与事务化历史"
date: 2026-12-04 18:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, repl]
description: "构建 Coding Agent 的三层基础底座：通过 I/O 抽象与函数式模型接口隔离外部依赖，用草稿切片延迟提交保证多轮历史事务一致性，并建立双路径终端信号取消模型。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-01/
---

[← 返回系列总览](/posts/coding-agent/) · 第 1 / 8 章 · [架构分层](#architecture) · [模型适配](#model) · [事务化历史](#history) · [思想小结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：全系统的交互入口与模型通信底座（对应五层架构中的**交互控制层**、**模型适配层**与最简**状态内核**）。
> - **解决的问题**：在不引入工具调用复杂度的前提下，先用约 130 行 Go 代码跑通可中断、多轮记忆不脏、且能 100% 离线单测的终端对话骨架。
> - **核心设计思想**：外部依赖接口化（`io.Reader` / `io.Writer` 与函数式 `Model`）；无状态服务之上的**草稿延迟提交（事务化历史）**；空闲期与请求期分离的**双路径信号取消**。
> - **源码落点**：`cmd/eagent/main.go`、`cli.go`、`agent.go`、`model.go`（教学提交 [`a77b82f43ab6`](https://github.com/AraceaeDai/e-agent/tree/a77b82f43ab699648e4fc1bc5e523e1350fea202/go)）。
{: .chapter-guide }

## 为什么要先立住纯对话基座
{:#architecture}

不管一个 Coding Agent 后续接入多少文件工具、审批策略、上下文压缩或外部 MCP 服务，它最底层始终绕不开三件基础职责：接收终端输入与中断信号、维护跨轮次的对话上下文、以及跨越不可靠网络与大模型推理服务通信。

观察 Claude Code 的真实终端界面，即使交互层演进为全屏 TUI，底层的骨架依然由提示符循环、本地斜杠命令路由（如 `/help`、`/compact`、`/exit`）与运行期中断控制构成：

![Claude Code 终端 REPL 界面](/assets/img/coding-agent/claude-code-repl.png)
*图 1：Claude Code 终端界面（截取自 [anthropics/claude-code](https://github.com/anthropics/claude-code) README）。剥去流式渲染与折叠面板，底层核心依然是本地命令与模型任务的双路分派循环。*
{: .fig-caption }

如果在第一天就把终端信号、网络请求和工具执行揉进同一个函数，一旦出现状态错乱，很难判断问题出在网络层、会话层还是终端层。因此第 1 章刻意不碰工具，先把底座清晰地拆成**单向依赖的三层结构**，并在两个外部边界留出可替换接口：

```mermaid
flowchart TB
    subgraph IO["1. 交互控制层（cli.go）"]
        IN["抽象输入输出 io.Reader / io.Writer<br/>生产注入 Stdin/Stdout · 测试注入内存 Buffer"]
        ROUTE["REPL 循环与输入分派<br/>空行忽略 / 本地斜杠命令 / 普通任务"]
        SIG["双路径信号管理<br/>空闲期 sig 通道 · 请求期 NotifyContext"]
        IN --> ROUTE
        SIG -.->|"取消传播"| ROUTE
    end

    subgraph CORE["2. 会话状态层（agent.go）"]
        HIST["正式账本 a.History"]
        DRAFT["候选草稿 q = History + user<br/>收到合法回复后才原子提交"]
        DRAFT -->|"成功回包"| HIST
    end

    subgraph LLM["3. 模型适配层（model.go）"]
        FUNC["函数类型抽象 type Model func(ctx, Request) (Message, error)"]
        ONLINE["Online HTTP 适配器<br/>90s 超时 · 禁重定向 · 校验与密钥脱敏"]
        MOCK["测试固定替身<br/>零网络开销模拟超时与异常回包"]
        FUNC --> ONLINE
        FUNC --> MOCK
    end

    ROUTE -->|"普通任务 Ask(ctx, s)"| DRAFT
    DRAFT -->|"标准 Request"| FUNC
```

*图 2：第 1 章对话基座的三层解耦架构与离线测试注入边界*

这三层各司其职：`cli.go` 只认文本流和信号，不关心大模型协议；`agent.go` 只维护消息账本的一致性，不关心底层走 HTTP 还是内存函数；`model.go` 把所有网络超时、状态码与 JSON 拆包细节封死在适配层内部。

## 模型适配层：用函数类型隔离外部协议与不确定性
{:#model}

环境要求 **Go 1.25.4 或更高版本**。先看最底层的模型适配实现 [`go/model.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/model.go)：

~~~go
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type Message struct {
	Role string `json:"role"`
	Text string `json:"content"`
}
type Request struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}
type Model func(context.Context, Request) (Message, error)

func Online(ctx context.Context, q Request) (Message, error) {
	q.Model = os.Getenv("OPENAI_MODEL")
	key := os.Getenv("OPENAI_API_KEY")
	base := os.Getenv("OPENAI_BASE_URL")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	fail := func(s string) (Message, error) { return Message{}, errors.New(s) }
	if key == "" || q.Model == "" {
		return fail("set OPENAI_MODEL and OPENAI_API_KEY")
	}
	b, e := json.Marshal(q)
	if e != nil {
		return fail("invalid request")
	}
	ctx, c := context.WithTimeout(ctx, 90*time.Second)
	defer c()
	r, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(b))
	if e != nil {
		return fail("invalid endpoint")
	}
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	resp, e := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return Message{}, ctx.Err()
		}
		return fail("model connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fail(fmt.Sprintf("model HTTP %d", resp.StatusCode))
	}
	var data struct{ Choices []struct{ Message Message } }
	if json.NewDecoder(resp.Body).Decode(&data) != nil || len(data.Choices) == 0 {
		return fail("invalid response")
	}
	m := data.Choices[0].Message
	if m.Role != "assistant" || strings.TrimSpace(m.Text) == "" {
		return fail("empty or invalid assistant message")
	}
	m.Text = strings.ReplaceAll(m.Text, key, "[redacted]")
	return m, nil
}
~~~

这段 65 行代码体现了适配层的三条边界设计思想：

1. **用一等函数替代重型接口**：`type Model func(context.Context, Request) (Message, error)` 把模型抽象到最简本质——输入上下文与消息列表，输出一条回复或错误。生产环境挂载 `Online`，离线测试只需传入一个十行匿名函数，无需定义繁琐的 Mock 结构体。
2. **严控凭据边界与错误归因**：`CheckRedirect` 显式禁止跟随 HTTP 重定向，防止网关配置错误时将带有 `Authorization` 头的请求转发至第三方域名；请求失败时优先透出 `ctx.Err()`，其余统一收敛为干净的错误提示，避免底层网络库在报错字符串中意外回显请求头或凭据。
3. **区分“传输成功”与“语义有效”**：网关返回 HTTP `200` 并不代表拿到了可用回答（可能返回空 `choices`、纯空白内容，或异常代理原样回显了密钥）。适配层在出口处统一拦截空消息并对 `key` 做 `[redacted]` 脱敏，保证交给上层状态机的一定是干净合法的 `assistant` 消息。

## 会话状态层：无状态协议之上的“事务化历史提交”
{:#history}

大模型 HTTP 接口本身不保存会话状态，多轮记忆完全依赖客户端在每次请求时携带完整上下文。这一层在 [`go/agent.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/agent.go) 中只有 18 行：

~~~go
package agent

import (
	"context"
	"fmt"
)

type Agent struct {
	Model   Model
	History []Message
}

func New() *Agent { return &Agent{Model: Online} }
func (a *Agent) Ask(ctx context.Context, s string) string {
	q := append(append([]Message{}, a.History...), Message{Role: "user", Text: s})
	m, e := a.Model(ctx, Request{Messages: q})
	if e != nil {
		return fmt.Sprint(e)
	}
	a.History = append(q, m)
	return m.Text
}
~~~

这里最核心的架构决定，是**不直接向 `a.History` 追加用户提问，而是先在独立内存切片 `q` 上构造候选上下文**：

```mermaid
flowchart LR
    H0["初始正式账本<br/>History = [U1, A1]"] --> COPY["深拷贝构造候选草稿<br/>q = [U1, A1, U2]"]
    COPY --> REQ["调用 a.Model(ctx, q)"]
    REQ -->|"收到合法回复 A2"| COMMIT["事务提交<br/>History = [U1, A1, U2, A2]"]
    REQ -->|"网络超时 / 用户 Ctrl+C / 空回复"| ABORT["丢弃草稿 q<br/>History 仍保持 [U1, A1]"]
```

*图 3：多轮对话历史的草稿延迟提交（Transactional History）机制*

为什么必须把一问一答当作不可拆分的原子事务？设想用户输入了一句带破坏性的指令（例如“顺便把测试文件也删了”），随后立刻按下 `Ctrl+C` 取消，或者恰好遇到网络超时。如果在请求发出前就把这句话写进了 `a.History`：

- **协议层面**：下一轮用户正常提问时，账本中会出现连续两条没有 `assistant` 隔开的 `user` 消息，违反许多模型服务商严格交替的对话格式校验。
- **语义安全层面**：那条已被取消的“幽灵指令”会一直残留在后续请求的历史里。等下一章接入文件修改工具后，模型读到残留上下文，极易误以为用户依然希望执行那次已被取消的操作。

先在全新底层数组的草稿 `q` 上试探，拿到合法回包后再通过 `a.History = append(q, m)` 一次性落账，任何中途异常都自动等效于无副作用回滚。这套“草稿先行、原子切换”的模式，后面还会复用于会话新建、上下文压缩与插件注册。

## 交互控制层：I/O 抽象与双路径信号取消
{:#repl}

最外层的 [`go/cli.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/cli.go) 与 8 行启动入口 [`cmd/eagent/main.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/cmd/eagent/main.go) 负责把 `Agent` 暴露到终端：

~~~go
func Run(in io.Reader, out io.Writer) {
	a := New()
	r := bufio.NewReader(in)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	for {
		fmt.Fprint(out, "> ")
		s, e := r.ReadString('\n')
		select {
		case <-sig:
			fmt.Fprintln(out, "cancelled")
			continue
		default:
		}
		s = strings.TrimSpace(s)
		switch {
		case s == "":
		case s == "/exit":
			return
		case s == "/help":
			fmt.Fprintln(out, "/help /exit")
		case strings.HasPrefix(s, "/"):
			fmt.Fprintln(out, "unknown command")
		default:
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
			fmt.Fprintln(out, a.Ask(ctx, s))
			cancel()
			select {
			case <-sig:
			default:
			}
		}
		if e != nil {
			if e != io.EOF {
				fmt.Fprintln(out, e)
			}
			return
		}
	}
}
~~~

交互层围绕**确定性控制流**做了两项关键设计：

1. **输入分派前置，读结束判断后置**：在循环外持有单一 `bufio.Reader` 承接缓冲流，把所有输入严格分为四路（空行忽略、已知斜杠命令本地执行、未知斜杠命令原地报错不发往模型、普通文本进入 `a.Ask`），处理完当前行文本后再统一响应 `io.EOF`，保证管道输入中无末尾换行的最后一条指令也能被完整消费。
2. **按生命周期隔离信号作用域**：用户在终端按下 `Ctrl+C` 时，不应该直接杀掉整个 Agent 进程，而只应取消“当前正在做的事”。代码区分了两种时刻的信号路径：

```mermaid
sequenceDiagram
    actor User as 用户键盘
    participant OS as 操作系统信号
    participant REPL as cli.go :: Run
    participant Agent as agent.go :: Ask

    Note over User,Agent: 路径 A：空闲等待输入时按 Ctrl+C
    REPL->>OS: 阻塞等待 r.ReadString('\n')
    User->>OS: 按下 Ctrl+C
    OS-->>REPL: 投递信号至容量为 1 的 sig 通道
    Note over REPL: ReadString 返回后消费 <-sig<br/>打印 cancelled，进入下一轮提示符

    Note over User,Agent: 路径 B：模型请求执行期按 Ctrl+C
    REPL->>Agent: 创建单轮 signal.NotifyContext 传入 Ask(ctx, s)
    User->>OS: 按下 Ctrl+C
    OS-->>Agent: 触发 ctx.Done()，立即中断底层 HTTP 请求
    Agent-->>REPL: 返回 context canceled（草稿丢弃，History 不变）
    REPL->>REPL: 立即调用 cancel() 释放监听并排空 sig，防串扰下一轮
```

*图 4：空闲期与请求期分离的双路径 `Ctrl+C` 信号取消时序*

## 本章核心设计思想小结
{:#summary}

> **设计思想沉淀**
>
> - **边界抽象优先于功能堆叠**：将终端流抽象为 `io.Reader` / `io.Writer`，将大模型抽象为纯函数签名 `Model`。两个外部不确定源被隔离后，核心会话逻辑无需启动真实终端、也无需消耗任何 API 额度即可做确定性验证。
> - **客户端状态必须具备事务语义**：在无状态的推理 API 之上维护多轮记忆时，把“用户提问 + 模型有效响应”视为最小提交单元。用草稿切片隔离在途请求，从根源上消除半截失败请求对后续上下文的污染。
> - **中断只取消当前任务，不摧毁宿主会话**：通过单轮作用域的 `context.Context` 将键盘中断转化为可预期的取消错误，与事务化历史配合实现“随时打断、状态归零”。
{: .thought-box }

仓库中的 [`day02_test.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/day02_test.go) 与 [`day03_test.go`](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/day03_test.go) 正是利用这两处抽象边界完成离线验证的——前者替换 HTTP `RoundTripper` 验证状态码与 JSON 拆包，后者用 `first`、`fail`（模拟取消）、`again` 三轮连续调用断言 `len(a.History) == 4`，直接证明失败轮次不留任何痕迹：

~~~go
func TestRetry(t *testing.T) {
	a := New()
	a.Model = func(_ context.Context, q Request) (Message, error) {
		if len(q.Messages) != len(a.History)+1 {
			t.Fatal(q)
		}
		if q.Messages[len(q.Messages)-1].Text == "fail" {
			return Message{}, context.Canceled
		}
		return Message{Role: "assistant", Text: "ok"}, nil
	}
	for _, s := range []string{"first", "fail", "again"} {
		a.Ask(context.Background(), s)
	}
	if len(a.History) != 4 {
		t.Fatal(a.History)
	}
}
~~~

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出本章对应的单包教学提交，运行离线测试套件：

~~~sh
git worktree add --detach ../e-agent-ch01 a77b82f43ab6
cd ../e-agent-ch01/go
go test -count=1 -v .
~~~

如需连接真实 OpenAI 兼容接口体验终端多轮对话，配置环境变量后启动 `./cmd/eagent` 即可：

~~~sh
export OPENAI_API_KEY="your-key"
export OPENAI_MODEL="gpt-4o-mini"
go run ./cmd/eagent
~~~

[查看本章完整源码（`a77b82f43ab6`）](https://github.com/AraceaeDai/e-agent/tree/a77b82f43ab699648e4fc1bc5e523e1350fea202/go) · [对照主分支工程版 OpenAI 适配层](https://github.com/AraceaeDai/e-agent/tree/main/go/providers/openai)

- [← 返回系列总览](/posts/coding-agent/)
- [下一章（2/8）：工具与安全边界 →](/posts/coding-agent/ch-02/)
{: .chapter-nav }
