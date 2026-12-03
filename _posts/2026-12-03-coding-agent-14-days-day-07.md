---
layout: post
title: "从零写一个 Coding Agent（7/14）· 从临时对话到会话存档"
description: "从两种落盘顺序推演中断恢复，解释为什么结果未知时不能自动重试。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-07/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 7 章，共 14 章 · [运行本章代码](#run-example)

假设 Agent 已经读到了失败的断言，你临时要关掉终端。明天再打开时，希望它知道上次已经查到哪儿。第 3 天里，历史还放在程序的内存中，进程一结束就丢了。今天给每段对话一个可保存和重新打开的记录，这就是 Session，也叫会话。

## 存哪些东西，下次才接得上

一份存档要记录是哪段会话、属于哪个项目，以及发生过的消息和工具操作。比如用户要求调查失败的测试、模型请求读取 `tests/test_calculator.py`、工具读到了什么、最后停在哪个状态。把这些材料保留下来，下次打开时就能重建聊天记录，让模型接着处理。模型密钥只用于访问服务，它和会话内容分开保存。工具输出中出现的已知凭据信息也要在写入前处理。

工具执行前后各保存一次很有用。想象我们刚向系统提交一次编辑，程序就关闭了。如果存档显示调用还没开始，可以标成未执行。如果已留下开始记录，结果却没写下来，就标成结果未知。重新打开会话时，应当先查看文件或其他现场证据。直接再做一次，可能重复修改。这个区别只有当初记录了起止状态才能判断。

```mermaid
flowchart LR
    M["对话和工具记录"] --> S["保存会话快照"]
    S --> O["重启后打开会话"]
    O --> H["重建历史和待核对状态"]
```

*图 8 · 会话存档让重启后的程序重建上下文*

## 把存档写完整再切换

我们先用版本化的 JSON 快照。保存新内容时，先写一份完整文件，再替换旧文件。这样中途写失败时，之前能打开的快照还有机会保留下来。会话只在所属项目下恢复，避免两个练习仓库碰巧有同名文件，就把旧的上下文带了过去。Pi 按顺序写入带父节点的 JSONL 条目，可以从旧位置继续并形成分支。本章先用一段线性历史理解存档、恢复和工具状态。

终端里需要三条命令配合。`/new` 开一段新会话，`/sessions` 列出该项目的已有记录，`/resume <id>` 打开其中一段。切换前等当前任务结束。教材里的「保存」有两个读者能分辨的结果。退出后能看到从前说过的话，和恢复后模型能用这些话接着回答。两种效果建议都做一次。

想确认存档真的写到了磁盘，可以在重启前记下会话 ID，再用另一个进程打开对应项目。对话看起来一样还不够，重点看一条已经完成的工具结果能否原样读回。若快照损坏，提示需要检查文件，保留它给用户排查。

## 程序在写完文件后退出了怎么办

考虑一次操作最难判断的时间段。程序已经记下调用编号，文件也改好了，却在把成功结果写回磁盘前退出。重启后只能读到开始记录。此时把它记成成功或失败都会误导下一轮。

~~~text
磁盘记录   已开始 edit-7
实际文件   可能已修改
结束记录   缺失
恢复动作   标记 unknown outcome，重新读取并核对差异
~~~

恢复代码给未配对调用补一条带编号的状态消息。这样下一次请求能解释上次为什么停住，也不会为了补齐记录再执行一次写入。遇到一批调用时，还要区分已开始的那一项和排在后面尚未开始的项。

这段代码摘自当天的 [session.go 第 56–70 行](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/session.go#L56-L70)。

~~~go
notice := "resumed " + id
for _, c := range pending {
    status := "not started"
    if c.ID == s.Started {
        status = "unknown outcome"
    }
    if s.Started == "" {
        status = "unknown outcome"
    }
    s.History = append(s.History, Message{Role: "tool", ID: c.ID, Text: status})
    notice += " " + c.ID + " " + status
}
s.Started = ""
a.Session = s
return notice
~~~

### 实际做一次会话切换

在 A 中查一个独特文件名，记下 `/sessions` 显示的 ID。执行 `/new` 创建 B，检查 B 的请求里没有这个文件名。退出后在同一工作目录重启，用 `/resume` 加 A 的 ID 恢复。换到另一个目录找不到它时，先检查启动路径。Go 示例按工作目录区分存档，内容是明文，练习完成后按需清理。

## 动手验收

在第一个会话里查出一个文件名，启动第二个会话并询问它是否知道刚才的文件，当前上下文里应该没有那条记录。退出程序，重新启动并打开第一个会话，再问「刚才查到哪个文件」。然后用固定模型构造一次工具开始后没有结果的记录，恢复时观察是否明确显示结果未知，同时检查工具调用次数没有增加。这样就验证了会话既能续上，也能说清上一次在哪一步失去了证据。

参考资料：[Pi 会话文件格式](https://docs.pi.dev/latest/session-format)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-07 1caa07603f6d
cd ../e-agent-day-07/go
go test -count=1 -v -run '^TestResume$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/day07_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/1caa07603f6d872c39fc2036bd688633065ace6b/go)

> Go 实现见提交 [`1caa07603f6d`](https://github.com/AraceaeDai/e-agent/commit/1caa07603f6d872c39fc2036bd688633065ace6b)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-07.md)。

---

[第 6 章 · 从一次工具调用到 Agent Loop](/posts/coding-agent-14-days/day-06/) · [系列目录](/posts/coding-agent-14-days/) · [第 8 章 · 给 Agent 设定角色和行为准则](/posts/coding-agent-14-days/day-08/)
