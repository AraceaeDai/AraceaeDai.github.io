---
layout: post
title: "从零写一个 Coding Agent（6/14）· 从一次工具调用到 Agent Loop"
description: "把助手调用和工具结果逐条排开，找到循环继续、停止和避免重复执行的条件。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-06/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 6 章，共 14 章 · [运行本章代码](#run-example)

现在我们有了模型，也有了一套代码工具。还差一件事。模型要求读文件，程序把内容读出来之后，接下来该谁继续？答案是再问一轮模型，把读到的内容当作本次调用的结果送回去。Agent Loop 就是让这件事重复发生，直到这一轮任务走到结束条件。

## 一次调用如何带出下一次

假设用户说「看看测试为什么挂了」。模型能先提出读取测试文件，程序校验并执行，再把带有调用编号的结果放进历史。第二次请求时，模型看见测试期望 5 却拿到 −1，决定去读实现。它随后可以提出精确编辑和运行测试。每一个实际操作都由程序执行，模型再根据拿到的结果选择下一步。Pi 的工作原理也是由运行时把模型回复、工具执行和结果记录接成一轮。

当模型只返回最终文字，且当前没有待处理的工具调用时，这一轮可以结束。要是它同时写了「我先看看文件」并发来一个工具调用，文字可以显示，任务仍要继续。判断依据是回复里有没有完整的工具请求和待处理工作。一次回复请求多个工具时，教程先顺序执行。这样记录里能清楚看到哪个已经开始、哪个还在等批准。

```mermaid
flowchart TB
    H["组装当前消息"] --> M["请求模型"]
    M --> C{"有待执行的工具调用？"}
    C -->|有| T["校验并执行工具"]
    T --> R["把工具结果写入历史"]
    R --> H
    C -->|无，收到最终回复| F["输出最终回答"]
    C -->|取消、失败或达到上限| X["说明停止原因"]
```

*图 7 · 工具结果如何进入下一轮 Agent Loop*

## 跑到一半怎样停

先给循环一个步数上限。比如模型总是在查同一个文件，到了上限就停，让用户知道做过哪些事。再处理用户取消。如果正在等待模型回复，取消请求并停止后续分发。如果正运行命令，就由宿主结束受管进程，再记录能确认的结果。遇到进程状态无法确认时，显示结果未知。完成、取消、失败和达到上限各自有含义，终端提示也应不同。

工具报错可以进入下一轮，前提是错误本身已经明确。比如读到一个不存在的路径，模型可以用搜索找正确的位置。用户拒绝写入也是一个结果，程序将拒绝交回模型，然后由用户决定下一步。任何后来提出的新动作仍经过同样的规则，原来的批准也只能用于当时那次调用。

可以把循环想成两张轮着填的纸。模型写下一步要做的事，程序写实际发生的结果。要是模型跳过运行测试，直接写「应该修好了」，程序可以显示这句话，但完成摘要仍应标明测试尚未运行。循环停下说明没有待执行动作，测试记录才回答代码验没验证。

## 一条用户消息怎样触发三次模型请求

假设用户只说了一次“查一下加法失败”。第一次模型回复要读文件，第二次要跑测试，第三次才给结论。下面把返回给模型的工具消息也列出来。可以用它检查自己组装的下一次请求有没有缺项。

~~~text
user       查一下加法失败
assistant  请求 read_file，编号 r1
tool       r1 对应的文件内容
assistant  请求 run_command，编号 t1
tool       t1 对应的退出码和输出
assistant  断言期望 5，实际得到 -1
~~~

如果同一条助手消息同时申请两次读取，程序会顺序执行，再把两个结果一起送回。模型请求次数与工具执行次数因此可能不同。当天的 `Limit` 限制模型轮次，单轮仍可能包含多个工具。

这段代码摘自当天的 [agent.go 第 34–60 行](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/agent.go#L34-L60)。

~~~go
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
~~~

### 把上限调到 1 试一次

让固定模型第一轮请求一个不存在的工具。历史中应留下请求和带原编号的错误结果，随后程序因轮次用完而停止。把上限调到 2，再让模型根据错误换成有效工具。对照两次历史，就能看出哪些错误适合反馈给模型，以及停止后为什么不能擅自再发一次请求。

## 动手验收

用固定模型写好一组回复，依次请求读文件、编辑和运行测试，最后返回一段结论。检查每一步是否真的执行、每个调用和结果是否匹配、测试退出码是否有记录。再让模型提出一项非法编辑；这一轮可以收到明确的工具失败，并在之后提出合理的读取。最后分别试取消和步数上限，核对停止后没有额外工具运行。验证通过，你就做出了最小的 Coding Agent 执行循环。

参考资料：[Pi 的 Agent Loop](https://docs.pi.dev/latest/how-pi-works#agent-loop)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-06 976434445ad9
cd ../e-agent-day-06/go
go test -count=1 -v -run '^TestLoop$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/976434445ad98ee5007d5cff0986a1ff3100661c/go/day06_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/976434445ad98ee5007d5cff0986a1ff3100661c/go)

> Go 实现见提交 [`976434445ad9`](https://github.com/AraceaeDai/e-agent/commit/976434445ad98ee5007d5cff0986a1ff3100661c)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-06.md)。

---

[第 5 章 · 给 Agent 配上工具](/posts/coding-agent-14-days/day-05/) · [系列目录](/posts/coding-agent-14-days/) · [第 7 章 · 从临时对话到会话存档](/posts/coding-agent-14-days/day-07/)
