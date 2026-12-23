---
title: "从零写一个 Coding Agent（1/8）· 先跑通一个终端多轮聊天程序"
date: 2026-12-15 10:01:00
description: "从零写 Go Coding Agent 的第 1 步：先把终端 REPL、大模型 HTTP 调用和多轮历史管理跑通，不提前塞工具概念，讲清超时、安全脱敏、延迟提交 q 与离线测试。"
categories:
  - 从零写一个 Coding Agent
  - 1 · 搭出最小闭环
tags:
  - Go
  - Coding Agent
  - REPL
  - LLM
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-01/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 1 章，共 8 章 · [动手验证](#run-example)

## 为什么想自己写一个 Coding Agent

平时在终端里用 Claude Code 这类工具时，经常会看到这样一幕：你只敲了一句“帮我修好这个失败的测试”，它就自己跑起 `go test`，盯着报错打开 `add.go`，发现有人把 `a + b` 写成了 `a - b`，问你一句要不要改；你回了个 `y`，它改完文件、再重跑一遍测试，最后告诉你测试过了。

看着像屏幕对面坐着一个工程师在帮你敲键盘。但想真正弄懂它背后的设计思想，光看概念文章或者只当用户去用，很多地方始终隔着一层纱。最扎实的学法，还是自己动手从零写一个。

这个 8 章系列，就是我用 Go 从零实现 [e-agent](https://github.com/AraceaeDai/e-agent) 的学习笔记。代码仓库记录了每一行改动，这里的文章则把写代码时的思考过程留下来：每一层为什么要这样设计、哪些看似不起眼的边界不拦住就会出事故、怎么不花一分钱 API 费把逻辑测稳。整套代码严格按依赖一层层往上搭，每章只用前面已经写出来的东西，文末附对应的 Git 提交，你可以边看边切出代码跑一跑。

## 这一章要做什么，为什么要先做它
{:#goal}

第 1 章完全不碰工具，也不讲 Agent Loop。我们的目标很单纯：**先用大约 130 行 Go 代码，跑通一个真正能连上大模型、支持多轮上下文、能用 `Ctrl+C` 随时打断、还能离线写单元测试的终端聊天程序。**

为什么要从这里起步？因为不管后面的 Coding Agent 加上多少工具、审批、压缩或插件，它最底层始终要解决三件基本事：

1. **怎么从终端读输入、优雅退出和响应 `Ctrl+C`**（交互外壳 `cli.go`）。
2. **怎么把请求发给大模型 HTTP 接口，并安全地拿回一条干净的回答**（模型适配 `model.go`）。
3. **怎么记住之前聊过什么，同时保证某一次网络失败不会把历史记录弄脏**（会话核心 `agent.go`）。

![Claude Code 终端 REPL 界面](/assets/img/coding-agent/claude-code-repl.png)
*图 1：Claude Code 的终端界面（截取自 [anthropics/claude-code](https://github.com/anthropics/claude-code) README）。即便产品形态做成了全屏 TUI，最基础的交互依然是底部提示符、本地斜杠命令（如 `/ide`、`/help`、`/exit`）和运行中随时打断。*

先把这三块地基打牢，下一章我们再给这个会聊天的程序装上“手”（工具和审批），第 3 章再把它们串成真正的 Agent Loop。

## 第一块：用 65 行 Go 接通大模型 HTTP 接口
{:#model}

环境要求 Go 1.25.4 或更高版本（与仓库 `go/go.mod` 一致）。我们先看模型调用层 [go/model.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/model.go)（提交 `a77b82f43ab6`）：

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

这段代码不长，但刻意绕开了写 HTTP 客户端时最容易栽跟头的 4 个坑：

- **把 `Model` 抽象成函数签名 `func(context.Context, Request) (Message, error)`**：这样上层完全不关心底层是连 OpenAI、本地 Ollama，还是单元测试里写死的假函数。
- **禁止自动跟随重定向（`CheckRedirect` 返回 `http.ErrUseLastResponse`）**：如果有人把 `OPENAI_BASE_URL` 配成了一个会 302 跳转的地址，默认 `http.Client` 跟着跳过去，很容易把带 `Authorization: Bearer ...` 头的请求意外发到别处；直接拒绝重定向，当非 200 状态码报错最安全。
- **区分用户取消与连接失败，且给单次请求加 90 秒超时**：`http.NewRequestWithContext` 把外层 `Ctrl+C` 的取消信号和 90 秒超时绑在一起；出错时优先看 `ctx.Err()`，让调用方知道这次是因为取消/超时停的，而不是笼统报连接失败。
- **校验回包内容并对密钥脱敏**：就算 HTTP 返回了 `200`，`choices` 依然可能是空的，或者模型回了纯空白字符，甚至因为某些代理错误把原样请求里的 `key` 回显了出来。最后两行把非 `assistant`、空文本拦在外面，再把正文里可能出现的 `key` 替换成 `[redacted]`。

## 第二块：18 行实现多轮对话，以及为什么先拷贝 `q`
{:#history}

模型服务端本身是不记账的（无状态），想让它记得你上一句说过什么，每次请求都必须把之前的对话历史整段带过去。这一层的实现在 [go/agent.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/agent.go)，只有 18 行：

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

看到 `Ask` 第一行，很多人会纳闷：直接 `a.History = append(a.History, userMsg)` 发给模型不就完了吗，干嘛多此一举先拷个临时切片 `q`？

举个很具体的例子。假设前两轮对话很顺利，此时 `a.History` 里干干净净，一问一答：

~~~text
[1] user:      把 add.go 里的减法改成加法
[2] assistant: 可以，把 return a - b 改成 return a + b 就行。
~~~

接着你随手敲了一句“顺便把测试文件也删了吧”，刚敲完回车，要么网络超时报错，要么你突然反悔赶紧按了 `Ctrl+C` 取消。

如果程序在发请求之前就把你这句话写进了 `a.History`，账本里就会留下一条没人回复、也没生效的“幽灵提问”。几秒钟后你打消了删文件的念头，正常发一句“帮我写一条边界测试”，程序把历史一打包发给模型，模型看到的上下文就变成了这样：

~~~text
[1] user:      把 add.go 里的减法改成加法
[2] assistant: 可以，把 return a - b 改成 return a + b 就行。
[3] user:      顺便把测试文件也删了吧   <-- 上次失败/取消留下的幽灵提问
[4] user:      帮我写一条边界测试
~~~

这下麻烦就来了：一方面，连续两条 `user` 消息没有 `assistant` 隔开，很多模型接口会直接拒收报错；更要命的是，等后面章节给 Agent 配上删改文件的工具后，模型看到第 3 条还躺在上下文里，真有可能以为你依然想删测试文件。

所以 `Ask` 的思路很像数据库事务——**没收到合法回包前，绝不改正式账本**。发请求时先把历史抄到草稿 `q` 上，加上当前问题去问模型；等 `a.Model` 正常返回，才在 `a.History = append(q, m)` 这一行把这一问一答一起落账。中途超时、报错或者取消，草稿直接扔掉，`a.History` 原封不动，就像刚才什么都没发生过。

至于代码里写成 `append(append([]Message{}, a.History...), ...)` 而不是 `append(a.History, ...)`，只是 Go 切片的一点防呆习惯：强制分配一块新内存来放 `q`，避免 `q` 和 `a.History` 共享同一块底层数组，防止后续修改草稿时把原历史带脏。

## 第三块：50 行终端 REPL 外壳与 3 个容易踩的坑
{:#repl}

有了能多轮聊天的 `Agent`，外面再包一层终端循环 [go/cli.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/cli.go) 和 8 行启动入口 [go/cmd/eagent/main.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/cmd/eagent/main.go)（`func main() { agent.Run(os.Stdin, os.Stdout) }`），程序就能在终端里跑起来了：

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

注意 `Run` 的参数接收的是抽象的 `io.Reader` 和 `io.Writer`，不写死 `os.Stdin`/`os.Stdout`，这样写测试时直接塞一个 `strings.NewReader` 和 `bytes.Buffer` 就能把整个死循环跑完。

另外，写这段循环时有三个贴着 Go 标准库和终端行为的坑，不留意很容易中招：

1. **`bufio.NewReader(in)` 必须写在 `for` 外面**。如果你把它放进循环体内，自己在终端里敲一行等一行，测五六轮全正常；可一旦用管道一次喂两行（`printf 'one\ntwo\n' | go run ./cmd/eagent`），第二行就莫名消失了。因为管道把 8 个字节一次送进来，第一次读取时 `bufio.Reader` 会把整段全预读进内部缓冲、只返回 `"one\n"`；下一轮重建读取器时，旧缓冲里剩下的 `"two\n"` 就跟着扔掉了。同时这里刻意避开了 `bufio.Scanner`，因为 `Scanner` 默认单行上限只有 `64 KiB`，粘贴大段编译报错时很容易直接报错中断。
2. **`if e != nil` 要放在 `switch` 后面**。Go 的 `ReadString('\n')` 读到末尾没有换行符的最后一行时，会同时把文本和 `io.EOF` 一起返回。如果习惯性紧跟着 `ReadString` 写 `if e != nil { return }`，最后一行就会被吞掉。同样，`case s == "":` 里绝不能写 `continue`（否则空文件返回 `("", io.EOF)` 时会绕过末尾的错误判断，无限打印 `> ` 占满 CPU），`case s == "/exit":` 也得写 `return` 而不是 `break`（无标签 `break` 只跳出内层 `switch`）。
3. **`Ctrl+C` 的两种时机与资源释放**。在空闲等输入时按 `Ctrl+C`，信号进入容量为 1 的 `sig` 通道；在等大模型回复时按 `Ctrl+C`，则通过 `signal.NotifyContext` 取消传入 `a.Ask` 的 `ctx`，让 HTTP 请求立刻中断。每轮调用完必须马上执行 `cancel()` 并排空 `sig`（千万别在长循环里写 `defer cancel()`，否则信号监听会一直累积到程序退出），防止这次的中断信号串到下一轮。

```mermaid
sequenceDiagram
    actor User as 用户键盘
    participant OS as 终端 / OS
    participant RunLoop as Run 主循环
    participant Ask as a.Ask(ctx, s)

    Note over User,Ask: 空闲等待时按 Ctrl+C
    RunLoop->>OS: 阻塞在 r.ReadString
    User->>OS: 按下 Ctrl+C
    OS-->>RunLoop: 投递 os.Interrupt 到 sig
    Note over RunLoop: ReadString 返回后<br/>select <-sig 打印 cancelled

    Note over User,Ask: 等待模型回复时按 Ctrl+C
    RunLoop->>Ask: 创建 signal.NotifyContext 调用 Ask
    User->>OS: 按下 Ctrl+C
    OS-->>Ask: 关闭 ctx.Done()，中断 HTTP 请求
    Ask-->>RunLoop: 返回 context canceled（History 不变）
    RunLoop->>RunLoop: 立刻 cancel() 并排空 sig
```

*图 2：空闲期与请求期两种 `Ctrl+C` 中断路径。*

## 不花 API 费，怎么把这三层都测稳
{:#test}

把 `Model` 抽象成函数、把 `Run` 抽象成 `io.Reader`/`io.Writer` 之后，这三块代码全部可以在完全离线的情况下做自动化测试。

测试 HTTP 协议解析（[go/day02_test.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/day02_test.go)）时，临时替换 `http.DefaultTransport`，不用真正发外网请求就能验证 JSON 拆包和错误分支：

~~~go
type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTP(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "secret")
	t.Setenv("OPENAI_MODEL", "demo")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)),
			Header:     http.Header{},
		}, nil
	})
	m, e := Online(context.Background(), Request{})
	if e != nil || m.Text != "ok" {
		t.Fatal(m, e)
	}
}
~~~

测试多轮历史的“延迟提交”规则（[go/day03_test.go](https://github.com/AraceaeDai/e-agent/blob/a77b82f43ab699648e4fc1bc5e523e1350fea202/go/day03_test.go)）就更简单了：连发三次提问 `first`、`fail`、`again`，中间让 `fail` 返回 `context.Canceled`，最后断言 `a.History` 里只留下成功的 4 条消息（两问两答），失败那次不留痕迹：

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

## 动手跑一遍
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录切出本章对应的提交（使用独立 worktree，不影响当前分支），先跑离线测试：

~~~sh
git worktree add --detach ../e-agent-ch01 a77b82f43ab6
cd ../e-agent-ch01/go
go test -count=1 -v .
~~~

如果你手头有 OpenAI 兼容接口的 Key，配好环境变量就能直接启动多轮对话（注意根目录 `go/` 是库包 `agent`，要跑 `./cmd/eagent` 而不是 `.`）：

~~~sh
export OPENAI_API_KEY="your-key"
export OPENAI_MODEL="gpt-4o-mini"
go run ./cmd/eagent
~~~

[查看本章完整源码（`a77b82f43ab6`）](https://github.com/AraceaeDai/e-agent/tree/a77b82f43ab699648e4fc1bc5e523e1350fea202/go) · [最新工程版 OpenAI 适配（含 SSE 流式）](https://github.com/AraceaeDai/e-agent/tree/main/go/providers/openai)

> 对应渐进提交：REPL 外壳 [`c421b6e0e5f5`](https://github.com/AraceaeDai/e-agent/commit/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308)、单轮模型接入 [`5fdae66addd7`](https://github.com/AraceaeDai/e-agent/commit/5fdae66addd70c036d1dc3af6714b299f7d9e140)、多轮对话 [`a77b82f43ab6`](https://github.com/AraceaeDai/e-agent/commit/a77b82f43ab699648e4fc1bc5e523e1350fea202)。

现在我们手里已经有了一个干净的终端多轮聊天程序。但它还只是个“只能动嘴不能动手”的顾问：问它项目里哪个测试挂了，它看不见你的硬盘，也没法替你跑 `go test`。下一章，我们就给它装上手——设计工具注册表、参数校验、人工审批门控，以及安全的文件读写和命令执行工具。

---

[系列目录](/posts/coding-agent/) · [第 2 章 · 给程序装上手：工具、审批与工作区操作](/posts/coding-agent/ch-02/)
