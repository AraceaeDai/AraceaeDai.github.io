---
layout: post
title: "从零写一个 Coding Agent（1/14）· 写一个 REPL 循环"
description: "拆开 Claude Code 的终端外壳：它的最底层也是一个 REPL 循环。用 60 行 Go 源码、架构图和真实踩坑对话，讲清输入分派、EOF 末行和 Ctrl+C 中断。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-01/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 1 章，共 14 章 · [运行本章代码](#run-example)

**章内跳转**

- [Claude Code 底层也是个 REPL 循环](#claude-code-repl)
- [拆开 Day 01 全部 61 行 Go 源码](#day01-source)
- [写 REPL 必踩的 3 个工程坑](#three-traps)
- [不用真键盘，怎么测一个死循环](#test-repl)
- [运行本章代码](#run-example)

打开终端，敲一句「帮我修好这条失败的测试」，程序读进去、处理完、吐出结果，再亮出 `> ` 等你敲下一句——第 1 天我们就只写这个外壳。先不接大模型，普通输入暂时原样回显；明天把回显换成模型调用，整个骨架一行都不用推倒重来。

> **读者**：第 1 天连大模型都不接，写个只会复读的终端程序，会不会太绕弯了？
>
> **作者**：恰好相反。如果明天直接接上模型，结果敲 `/exit` 退不出去、管道最后一行丢了、按完 `Ctrl+C` 下一轮输入莫名消失，你得在网络、接口和终端代码里来回猜。今天先把交互外壳完全离线测稳，后面 13 天每次出怪现象，排查范围直接砍一半。

## Claude Code 底层也是个 REPL 循环
{:#claude-code-repl}

很多人用 Claude Code 或 Pi 时，容易被流式输出、工具折叠面板和代码高亮晃花眼，觉得它和普通命令行工具是两个物种。其实把 UI 装饰和模型调用全剥掉，它最核心的交互模型就是一个标准的 **REPL（Read-Eval-Print-Loop）**：读入用户的一条输入、执行处理、把结果打印出来，然后循环回到提示符。

看一眼 Claude Code 的真实终端界面，就能把这几块一一对上号：

![Claude Code 终端 REPL 界面](/assets/img/coding-agent/claude-code-repl.png)
*图 1 · Claude Code 终端 REPL 界面（截取自官方仓库 [anthropics/claude-code](https://github.com/anthropics/claude-code) README 演示）*

盯住图里最关键的 4 个位置：

1. **已提交的普通输入**：`> audit and improve test coverage`——走「普通任务」分支，交给模型与工具链执行。
2. **运行态反馈与中断提示**：`* Grooving... (esc to interrupt)`——任务执行期间，允许用户随时打断，而不是把整个进程杀掉。
3. **底部 `> ` 输入提示符**：等待下一条用户输入，构成了 Loop 的起点。
4. **斜杠命令入口**：右下角的 `/ide`（以及日常常用的 `/help`、`/compact`、`/clear`、`/exit`）——以 `/` 开头的指令不发给大模型，直接在本地处理。

无论前端长成单行提示符还是全屏 TUI，背后都要先把每条输入干净地分成 4 路：**空白行忽略、内置斜杠命令本地执行、未知斜杠命令报错但不退出、普通文本交给任务入口**。

### 把界面和核心拆成三层

为了既能接真键盘、又能用内存字符串跑自动化测试，第 1 天就把程序拆成三层边界：

```mermaid
flowchart TB
    subgraph ENTRY["入口层（决定 I/O 从哪来）"]
        MAIN["cmd/eagent/main.go<br/>注入 os.Stdin / os.Stdout"]
        TEST["day01_test.go<br/>注入 strings.NewReader / bytes.Buffer"]
    end

    subgraph REPL["交互循环层 · cli.go :: Run(in, out)"]
        BUF["bufio.NewReader(in)<br/>按行缓冲读取"]
        SIG["signal.Notify(sig, os.Interrupt)<br/>监听空闲期 Ctrl+C"]
        ROUTE{"输入分派 switch"}
        LOCAL["本地分支<br/>空行 / /help / /exit / 未知命令"]
    end

    subgraph TASK["任务处理层（后面 13 天不断升级这里）"]
        REPLY["reply(ctx, s)<br/>Day 01 原样回显 → Day 02 换模型 → Day 06 换 Agent Loop"]
    end

    MAIN --> BUF
    TEST --> BUF
    BUF --> ROUTE
    SIG -.->|"检查中断信号"| ROUTE
    ROUTE -->|"空白或斜杠命令"| LOCAL
    ROUTE -->|"普通任务文本"| REPLY
    REPLY -->|"结果写入 out"| BUF
```

*图 2 · Day 01 三层模块架构与测试替换边界*

这层边界的价值会一直延续到项目最后：最新版 `e-agent` 已经把交互界面升级成了全屏 TUI（`internal/tui`），但命令分派和核心循环依然是同一套思路。

## 拆开 Day 01 全部 61 行 Go 源码
{:#day01-source}

环境使用 **Go 1.25.4 或更高版本**（与仓库 `go/go.mod` 一致）。第 1 天提交 `c421b6e0e5f5` 只有两个核心代码文件，加起来 61 行。

先看启动入口 [cmd/eagent/main.go](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/cmd/eagent/main.go)（8 行）：

~~~go
package main

import (
	agent "eagent"
	"os"
)

func main() { agent.Run(os.Stdin, os.Stdout) }
~~~

`main` 函数故意保持极薄：它不认识斜杠命令，也不知道工作区在哪，只负责把进程的标准输入输出交给 `agent.Run`。注意根目录 `go/` 的包名是库包 `agent`，所以运行程序时要敲 `go run ./cmd/eagent`，而不是 `go run .`。

再看核心循环 [cli.go 第 13–53 行](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/cli.go#L13-L53)（全部实现都在这里）：

~~~go
func Run(in io.Reader, out io.Writer) {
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
			fmt.Fprintln(out, reply(ctx, s))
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
func reply(_ context.Context, s string) string { return s }
~~~

把 `Run` 单轮循环画成控制流图，每一行的先后顺序都有明确原因：

```mermaid
flowchart TD
    PROMPT["输出提示符 >"] --> READ["s, e := r.ReadString（读到换行为止）"]
    READ --> SIG{"sig 通道有中断？"}
    SIG -->|"是"| CANCEL["打印 cancelled"] --> PROMPT
    SIG -->|"否"| TRIM["s = strings.TrimSpace(s)"]
    TRIM --> DISP{"switch 分派 s"}
    DISP -->|"/exit"| RET1["直接 return（丢弃后续未分发输入）"]
    DISP -->|"空白行"| ERRCHK
    DISP -->|"/help"| HELP["打印 /help /exit"] --> ERRCHK
    DISP -->|"其他 / 开头"| UNK["打印 unknown command"] --> ERRCHK
    DISP -->|"普通任务"| TASK["带 NotifyContext 调 reply(ctx, s)<br/>打印结果 → cancel() → 排空 sig"] --> ERRCHK
    ERRCHK{"e != nil ?"}
    ERRCHK -->|"否"| PROMPT
    ERRCHK -->|"e == io.EOF"| RET2["静默 return"]
    ERRCHK -->|"其他读取错误"| PRERR["打印错误 e"] --> RET3["return"]
```

*图 3 · `Run` 单轮读取、命令分派与 EOF 收尾控制流*

这里顺手记两条细节约定：
- **命令必须精确匹配**：只对 `"/help"` 和 `"/exit"` 做全等判断，绝不用 `HasPrefix(s, "/exit")`——否则用户输入 `/exitlater` 会意外关掉整个会话。
- **首尾空白与缩进**：当天最小实现为了简洁，直接对整行做了 `strings.TrimSpace(s)`；如果后续希望粘贴代码时保留普通文本缩进，只需用修剪后的副本判命令、把去掉 `\r\n` 后的原文交给 `reply`。

## 写 REPL 必踩的 3 个工程坑
{:#three-traps}

上面那 40 行循环看着简单，真自己从空文件手写一遍，绝大多数人都会踩中下面这 3 个坑。

### 坑 1：无换行末行消失 & 空白行打满 CPU

按章末命令进入第 1 天的 `go/` 目录，用管道喂给程序 3 行文本，故意不给最后一行加换行符：

~~~sh
printf 'hello\n/hepl\nworld' | go run ./cmd/eagent
~~~

正常输出会依次回显 `hello`、报 `unknown command`、回显 `world`，然后干净退出。

为什么 `if e != nil` 必须放在 `switch` **后面**？因为 Go 的 `r.ReadString('\n')` 读到没有末尾换行的 `"world"` 时，会**同时返回 `"world"` 和 `io.EOF`**。只要习惯性把 `if e != nil { return }` 写在 `ReadString` 紧后面，`"world"` 立刻凭空消失。

再看循环里另外两处极易手滑的地方：
- **在 `case s == "":` 里加 `continue`**：遇到空文件时，`ReadString` 返回 `("", io.EOF)`。一旦空白分支直接 `continue`，就彻底绕过了末尾的 `if e != nil`，循环会以 100% CPU 疯狂刷 `> `。
- **在 `case s == "/exit":` 里写 `break`**：Go 里无标签的 `break` 只跳出最近的 `switch`，不会跳出外层 `for`，结果 `/exit` 完全失效。

对照下面 6 种最小输入，能一口气核对完所有读结束边界：

| 输入字节 | 第一次返回内容 | 第一次错误 | 循环结果 |
| --- | --- | --- | --- |
| `""`（空文件） | `""` | `io.EOF` | 输出 1 枚 `> ` 后正常退出 |
| `"\n"` | `"\n"` | `nil` | 忽略空行，下一轮读到 `io.EOF` 退出（2 枚 `> `） |
| `"a"` | `"a"` | `io.EOF` | 处理 `"a"` 后立即退出（1 枚 `> `） |
| `"a\n"` | `"a\n"` | `nil` | 处理 `"a"`，下一轮打印 `> ` 后见 `io.EOF` 退出（2 枚 `> `） |
| `"a\nb"` | `"a\n"` | `nil` | 两轮分别处理 `"a"` 和 `"b"` 后退出 |
| `"/exit\nb"` | `"/exit\n"` | `nil` | 立即返回，绝不分发 `"b"` |

### 坑 2：`bufio.NewReader` 放进循环，手敲正常、管道丢行

> **读者**：我刚自己写时把 `bufio.NewReader(in)` 放进 `for` 循环里了，手敲五六轮全正常，为什么一定要提到循环外？
>
> **作者**：你现在用管道一次送两行试试：`printf 'one\ntwo\n' | go run ./cmd/eagent`。
>
> **读者**：咦，第二行 `two` 没了！
>
> **作者**：手敲时你总等回显出来才敲第二行，底层当时只有一行；用管道时 `"one\ntwo\n"` 共 8 个字节一次到位，`bufio.Reader` 第一次读就顺手全吞进了内部缓存，只交回 `"one\n"`。下一轮重建读取器，旧缓存连着 `"two\n"` 直接被扔掉，而底层 `in` 已经空了。

这就是为什么 `r := bufio.NewReader(in)` 必须写在 `for` 外面。另外，相比默认单行上限 `64 KiB`、超长即报错停读的 `bufio.Scanner`，`bufio.Reader.ReadString('\n')` 不会在粘贴大段编译日志时突然截断整个会话。

### 坑 3：`Ctrl+C` 的两条路径，以及为什么不能随手 `go reply()`

真实终端里，用户在「空闲等输入」和「任务跑了一半」两个时刻按 `Ctrl+C`，代码走的是两条完全不同的路径：

```mermaid
sequenceDiagram
    actor User as 用户键盘
    participant OS as 终端 / OS
    participant Loop as Run 主循环
    participant Reply as reply(ctx, s)

    Note over User,Reply: 路径 A · 空闲等待时按 Ctrl+C
    Loop->>OS: 阻塞在 r.ReadString（等待回车）
    User->>OS: 按下 Ctrl+C
    OS-->>Loop: 投递 os.Interrupt 到 sig 通道（容量=1）
    Note over Loop: 仅当 ReadString 返回后<br/>select <-sig 才会执行并打印 cancelled

    Note over User,Reply: 路径 B · 任务执行中按 Ctrl+C
    Loop->>Reply: 创建 signal.NotifyContext 调用 reply(ctx, s)
    User->>OS: 按下 Ctrl+C
    OS-->>Reply: 关闭 ctx.Done()
    Reply-->>Loop: 感知取消，提前返回
    Loop->>Loop: 立刻调用 cancel() 并排空 sig，防止污染下一轮
```

*图 4 · 空闲中断与运行中取消的两条 `Ctrl+C` 信号路径*

盯住这 3 个关键设计点：
1. **容量为 1 + `defer signal.Stop(sig)`**：容量为 1 保证至少接住一次中断信号不丢；函数退出时停止注册，避免测试进程里跑几十个用例时残留全局信号监听。
2. **每轮立刻 `cancel()`，绝不在长循环里写 `defer cancel()`**：`defer` 要等整个 `Run` 返回才执行，放循环里会一直泄漏监听直到程序退出。
3. **`context.Context` 只传通知，不强杀函数**：第 1 天的 `reply` 瞬间返回，练习时可以临时换成一个 5 秒定时器验证——用 `select { case <-ctx.Done(): ... case <-timer.C: ... }` 能在按 `Ctrl+C` 时立刻停下，换成 `time.Sleep` 则完全无视取消。后面接 HTTP 模型请求和子进程，靠的都是同一套机制。

至于有人想在任务耗时 5 秒时顺手加并发，先看下面这段对话：

> **读者**：等模型 5 秒不能敲下一句话太憋屈了，我直接 `go reply(ctx, s)` 扔后台跑，主循环继续读输入不就行了吗？
>
> **作者**：想一下第 5 天加上「修改文件前人工审批」之后：后台 goroutine 正停在终端上问你「允许把 `add.go` 里的减号改成加号吗？(y/n)」，主循环同时也在读新任务，这时候你敲了一个 `y` 回车。
>
> **读者**：两个 goroutine 抢同一个 `os.Stdin`？那我加把互斥锁呢？
>
> **作者**：互斥锁只决定同一时刻谁能读，回答不了「这个 `y` 是批准修改文件，还是提交一条叫 `y` 的新任务」。更别说你连发两句「查报错」和「按刚才结论改」，并发跑起来上下文顺序和输出都会彻底乱套。

真正要做并发交互（例如最新版 `e-agent` 的 `/steer` 运行中插话和 `/follow` 排队），必须由**单一输入所有者**统一掌管终端状态，再把审批结果按请求 ID 路由给后台。第 1 天守住严格串行，才是最干净的基线。

## 不用真键盘，怎么测一个死循环
{:#test-repl}

因为 `Run(in io.Reader, out io.Writer)` 不硬编码 `os.Stdin`/`os.Stdout`，测试只要塞进 `strings.NewReader` 和 `&bytes.Buffer`，死循环就有了确定终点。先看当天仓库里的 [day01_test.go](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/day01_test.go)（17 行）：

~~~go
package agent

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	var b bytes.Buffer
	Run(strings.NewReader("a\n\n/bad\n/help\nb"), &b)
	for _, s := range []string{"a", "unknown", "/exit", "b"} {
		if !strings.Contains(b.String(), s) {
			t.Fatal(b.String())
		}
	}
}
~~~

这条冒烟测试很轻，但藏着一个经典盲区：它断言输出里包含单字母 `"a"` 和 `"b"`。万一哪天有人把未知命令提示改成 `"bad command"`（同时含 `a` 和 `b`），哪怕普通回显全坏了，测试依然会亮绿灯。

更稳妥的做法是写一组**表驱动逐字节测试**，把空文件、空行、无换行末行、Windows `\r\n`、未知命令和 `/exit` 截断一口气盯死：

~~~go
func TestTranscript(t *testing.T) {
	cases := []struct {
		name, input, want string
	}{
		{"empty", "", "> "},
		{"blank", "\n", "> > "},
		{"last", "x", "> x\n"},
		{"newline", "x\n", "> x\n> "},
		{"crlf", "x\r\n/exit\r\n", "> x\n> "},
		{"unknown", "/oops\n/exit", "> unknown command\n> "},
		{"stop", "/exit\nx", "> "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			Run(strings.NewReader(tc.input), &out)
			if got := out.String(); got != tc.want {
				t.Fatalf("input=%q got=%q want=%q", tc.input, got, tc.want)
			}
		})
	}
}
~~~

注意 `stop` 用例：输入 `"/exit\nx"`，输出只有 `"> "`，连 `"/exit"` 自己都不在 `out` 里——真实终端里你能看见自己敲的字，是终端本地回显帮的忙；内存测试把「键盘回显」和「程序输出」彻底分开了。

至于真实键盘上的 `Ctrl+C` 和行编辑行为，受不同操作系统和终端驱动影响，内存测试替代不了，需在真实终端里单独手测：输入半行文字不回车按 `Ctrl+C`，再敲下一行回车确认能正常回显，最后 `/exit` 退出。

## 从第 1 天的复读机，到真正的 Coding Agent

等后面接通模型、工具和会话，这枚 `> ` 提示符背后的体验就会长成 Claude Code 演示里的样子——你提一个问题，它先说明意图、显式打印每一步工具调用，再给出结构化结果：

![Claude Code 在耗时任务中展示状态与工具调用](/assets/img/coding-agent/claude-code-session.png)
*图 5 · Claude Code 在长任务中逐段展示状态与工具调用（截取自 [claude.com/product/claude-code](https://claude.com/product/claude-code) 官方交互演示）*

把第 1 天和第 14 天在同一个提示符下的对话放一起对照，整套教程的路线就很清楚了：

~~~text
# 第 1 天：离线验证输入、命令与退出
> 帮我修好这条失败的测试
帮我修好这条失败的测试
> /hepl
unknown command
> /exit

# 第 14 天：同一个 REPL 入口，背后接通模型、工具与会话
> 帮我修好这条失败的测试
tool c1 run_command  -> exit=1 (TestAdd: got -1, want 5)
tool c2 read_file    -> add.go (return a - b)
tool c3 edit_file    -> 已批准将 a - b 改为 a + b
tool c4 run_command  -> exit=0 (PASS)
Model: 已将 add.go 中的减法改为加法，重跑测试通过。
> 刚才改了哪一行？
Model: 修改了 add.go 中的 return a - b 为 return a + b。
> /exit
~~~

今天的外壳已经立稳。明天我们不动这套命令和退出规则，只把 `reply` 里的原样回显换成第一次真实的 HTTP 模型调用。

参考资料：[Pi 的交互入口](https://docs.pi.dev/latest/how-pi-works#interfaces)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录执行以下命令，把 **Day 01 单包教学提交**检出到独立目录并运行测试（不影响你当前分支）：

~~~sh
git worktree add --detach ../e-agent-day-01 c421b6e0e5f5
cd ../e-agent-day-01/go
go test -count=1 -v -run '^TestCLI$' .
~~~

想继续练习更多边界用例（含缓冲预读、错误流、超长行、逐字节分片等 7 个完整测试），可下载[本章补充测试文件](/assets/examples/coding-agent/chapter01_test.go)，放到上述 `../e-agent-day-01/go` 目录中，保持 `_test.go` 后缀并执行 `go test -count=1 -v .`。（注：最新版 `e-agent` 工程仓库已将终端拆分为 `cmd/eagent`、`internal/cli` 与 `internal/tui`，配套练习文件仅对应当天单包提交。）

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/day01_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go)

> Go 实现见提交 [`c421b6e0e5f5`](https://github.com/AraceaeDai/e-agent/commit/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-01.md)。

---

[系列目录](/posts/coding-agent-14-days/) · [第 2 章 · 接通第一个模型](/posts/coding-agent-14-days/day-02/)
