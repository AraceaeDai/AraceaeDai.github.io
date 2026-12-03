---
layout: post
title: "从零写一个 Coding Agent（1/14）· 写一个 REPL 循环"
description: "用一段管道输入拆开提示符、命令分派和 EOF，看看最后一条消息为什么容易丢。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-01/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 1 章，共 14 章 · [运行本章代码](#run-example)

想象我们在终端输入「看看这个项目」，程序把这句话原样打印出来，又等着接收下一句。今天就从这里开始。等后面接通模型，我们把回显换成模型回复。至于输入怎么提交、输入结束后怎么办、什么时候退出，今天就可以决定。

## 一次只处理一条输入

REPL 这个缩写来自 Read、Eval、Print、Loop。放到这里，就是读入一条输入，处理它，显示结果，然后再等下一条。第一个版本里，处理的动作几乎和复述一样简单。连续输入「先找测试」和「再看实现」，应该先后看到两段回显，程序一直保留在提示符里。这个实验让我们看到，终端程序已经能独立跑起来。

收到输入后，先判断它是哪一类。只有空格或换行，就回到等待。普通文字交给任务处理入口。以斜杠开头的内置命令直接在本地处理。输入 `/help`，程序显示有哪些命令，输入 `/exit`，程序结束。遇到拼错的 `/hepl`，给出一条能读懂的提示，再让用户继续输入。以后开发 Agent 时，排查「我敲的这句话究竟走到哪里」就从这几个分支开始。

```mermaid
flowchart LR
    READ["读取一行"] --> KIND{"哪种输入？"}
    KIND -->|普通任务或本地命令| HANDLE["处理并显示"]
    KIND -->|空白行或取消输入| READ
    HANDLE --> READ
    KIND -->|退出命令或输入结束| EXIT["结束程序"]
```

*图 2 · 读入、分发和回到提示符*

## 给输入和退出各留一个位置

按回车提交空白行、输入流结束和人在输入到一半时按 `Ctrl+C`，是三件不同的事。空白行可以跳过。输入流结束，意味着没有下一行可以读了，程序应当收尾。空闲时按 `Ctrl+C`，可以取消正在编辑的这一行，再回到提示符。等第 6 天加入正在运行的任务，还要处理模型请求和命令的取消。现在先把空闲行为做稳，后面的区别就容易讲。

把终端输入和任务处理放在两个位置也有实际好处。我们可以把几行固定文本交给任务处理入口，独立观察它返回了什么。终端这一侧只管显示和交互，将来换成多行编辑器时，原有的命令和任务仍能复用。Pi 支持多种交互入口，背后使用同一套 Agent 和会话机制。今天搭的边界，就是这件事的最小版本。

还有一个值得现在想清楚的小细节。识别命令之前可以看去掉首尾空白后的形式，交给任务入口的普通输入可以保留原文。这样以后粘贴带缩进的例子，终端层不会顺手改动读者的内容。

## 让最后一行也能送达

先按章末命令进入第 1 天的 go 目录。把三行文字送给程序，故意不给最后一行加换行符。第一行是普通文本，第二行是拼错的命令，第三行又回到普通文本。程序应该分别回显、报错、再回显，随后自行退出。

~~~sh
printf 'hello\n/hepl\nworld' | go run ./cmd/eagent
~~~

这里用的是支持 `printf` 的 shell。Go 的 `ReadString` 可以同时返回内容和 EOF。如果在检查内容之前就因错误返回，world 会消失。把下面代码末尾的错误检查移到读取之后、处理文本之前，重跑同一条管道，就能复现这个问题。

这段代码摘自当天的 [cli.go 第 18–51 行](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/cli.go#L18-L51)。

~~~go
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
~~~

### 怎样测试一个一直在等输入的程序

把输入换成 `strings.NewReader`，把输出换成 `bytes.Buffer`，循环就有了确定的终点。测试可以检查三条反馈的相对顺序。再加一组输入，在 `/exit` 后放一个特殊单词，断言输出中没有它。这样既检查了该处理的末行，也检查了该丢弃的后续输入。管道不能模拟终端行编辑，`Ctrl+C` 要另外手测。

## 动手验收

先离线运行程序，用两条普通输入确认循环持续工作。再输入空行、`/help` 和拼错的命令，观察程序能不能继续接收消息。最后分别用 `/exit` 和输入流结束关闭程序。若在交互终端里测试 `Ctrl+C`，先在提示符里留一段未提交的文字，确认取消后下一条输入仍然能送进去。每一步有看得见的反馈，排查问题时就知道从哪一段开始。

想想第 14 天的使用场景。用户会在这个提示符输入「修复失败的测试」，工具运行结束后还会追加一句「再把改动讲一下」。今天的输入循环负责把这两次提交都接住。只要输入、命令和退出已经分清，明天就能在同一入口里接上模型。

参考资料：[Pi 的交互入口](https://docs.pi.dev/latest/how-pi-works#interfaces)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-01 c421b6e0e5f5
cd ../e-agent-day-01/go
go test -count=1 -v -run '^TestCLI$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go/day01_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308/go)

> Go 实现见提交 [`c421b6e0e5f5`](https://github.com/AraceaeDai/e-agent/commit/c421b6e0e5f5aa3c1ef5e5ce814dfdbfe11f3308)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-01.md)。

---

[系列目录](/posts/coding-agent-14-days/) · [第 2 章 · 接通第一个模型](/posts/coding-agent-14-days/day-02/)
