---
layout: post
title: "从零写一个 Coding Agent（12/14）· 对话又太长了，这次让 Agent 自己压缩"
description: "用阈值附近的两次请求区分本地估算与服务超限，并检查重试有没有重复执行工具。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-12/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 12 章，共 14 章 · [运行本章代码](#run-example)

昨天由我们输入 `/compact`，今天程序要自己判断什么时候整理。可以把模型输入想成一张有容量的桌子。桌上除了历史消息，还有系统提示词、项目说明、工具定义和这次的新问题。模型还得有空间写回复。算容量时，要把这些也放进账里。

## 在准备发出请求时检查空间

模型通常按 token 计量。Token 是模型处理文本的小单位，同样数量的中文字符、英文单词和代码符号，所占 token 数可能不同。有可靠的计数办法就直接用，只有粗略估算时就提前留出余量。我们在即将向模型发送请求时检查预算，如果内容已经逼近上限，就尝试把旧历史压缩一次。预算正常时直接发送，省掉一次额外请求。

给压缩留好发生的时机。发新任务前可以检查，整批工具结果已经记录后也可以检查。如果还有一条调用结果正在路上，等这批结束再做判断。压缩和手动 `/compact` 共用同一套摘要、保存和失败回退。变化只在于开始方式，一个来自命令，一个来自程序对预算的判断。

```mermaid
flowchart TB
    P["准备发送模型请求"] --> C{"预算够用吗？"}
    C -->|够| S["发送"]
    C -->|不够| A["尝试压缩一次"]
    A --> D{"重新判断是否够用"}
    D -->|够| S
    D -->|仍然不够| F["说明超限原因"]
```

*图 13 · 发送前检查预算，自动压缩有次数限制*

## 服务仍说超限怎么办

估算是一种预判，最终服务也可能返回超限。把这种错误和普通网络失败分开处理。如果这次准备发送的请求此前还没压缩，可以尝试一次压缩，再构造请求。如果已经试过，或者缩完仍太大，就停下来说清卡在哪里。一次请求有明确的尝试上限，摘要请求也不能递归触发摘要。这样不会出现程序为了腾空间一直问模型、却一直发不出去的情况。

有时占空间最大的东西是一直存在的项目说明或工具定义。旧历史已经很短，再压缩也腾不出地方。此时可以报告固定内容过大，让人知道该缩哪一部分。前面已经完成的编辑和命令有记录，重试模型请求不需要再执行这些动作。恢复时依然从保存的事实开始。

还可以试一个容易误解的情况。工具刚返回一大段输出，历史一下增长很多。程序应先把完整的事实记录好，再从可整理的旧消息里节省空间。近期那条失败结果若仍然太大，可以在工具层限制输出并清楚标出截断。自动压缩和工具输出控制解决的是两个不同的位置。

## 给自动压缩算一笔预算

Go 示例默认窗口是 32768，预留 2048 给输出。先把它们缩小，便于观察边界。假设窗口是 4096，预留仍为 2048，下面的数字表示整个请求的估算值，已经包含系统规则和工具描述。

~~~text
2047 + 2048 = 4095   直接请求
2048 + 2048 = 4096   先尝试压缩
压缩后仍达到阈值       停止并提示缩小输入
~~~

设置 `EAGENT_WINDOW` 可以调整窗口。估算器结合 UTF-8 字节数和字符数，和服务使用的分词器可能有偏差。因此还要处理服务明确返回 `context_length_exceeded` 的情况。普通鉴权失败或网络中断不会走这条分支。

这段代码摘自当天的 [budget.go 第 23–45 行](https://github.com/AraceaeDai/e-agent/blob/b31affe8efa573253d6f688605510f0093cd655f/go/budget.go#L23-L45)。

~~~go
if full(r) {
    fmt.Fprintln(a.Out, "compact: local budget")
    if e := a.compact(ctx); e != nil {
        return Message{}, fmt.Errorf("%w: %v", ErrWindow, e)
    }
    r = build()
    if full(r) {
        return Message{}, ErrWindow
    }
}
m, e := a.Model(ctx, r)
if !errors.Is(e, ErrWindow) {
    return m, e
}
fmt.Fprintln(a.Out, "compact: provider limit")
if e = a.compact(ctx); e != nil {
    return Message{}, fmt.Errorf("%w: %v", ErrWindow, e)
}
r = build()
if full(r) {
    return Message{}, ErrWindow
}
return a.Model(ctx, r)
~~~

### 把模型次数和编辑次数分别记下来

让一次编辑成功，随后让模型服务连续两次报告上下文超限。单独数普通请求、摘要请求和文件写入。若有可压缩历史，服务超限分支最多重发一次普通请求，摘要请求另计，写入次数仍应是 1。若当前消息本身过大，删减附件或缩小搜索范围更有效。反复压缩同一段历史解决不了这个问题。

## 动手验收

给测试用的模型配一个较小的上下文预算，依次模拟预算充足、接近上限、压缩失败和服务返回超限。检查自动压缩何时发生，最多试了几次，结果保存后才切换了视图。再让一个已经完成的工具调用出现在旧历史中，触发自动整理前后数一下调用次数。它应该只发生一次。至于模型能否在摘要里找到任务目标，可以另用一段带明确待办的历史来验证。

参考资料：[Pi 的自动触发与溢出处理](https://docs.pi.dev/latest/compaction)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-12 b31affe8efa5
cd ../e-agent-day-12/go
go test -count=1 -v -run '^TestOverflow$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/b31affe8efa573253d6f688605510f0093cd655f/go/day12_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/b31affe8efa573253d6f688605510f0093cd655f/go)

> Go 实现见提交 [`b31affe8efa5`](https://github.com/AraceaeDai/e-agent/commit/b31affe8efa573253d6f688605510f0093cd655f)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-12.md)。

---

[第 11 章 · 对话太长了，试试 `/compact`](/posts/coding-agent-14-days/day-11/) · [系列目录](/posts/coding-agent-14-days/) · [第 13 章 · 想定制你的 Agent？试试插件](/posts/coding-agent-14-days/day-13/)
