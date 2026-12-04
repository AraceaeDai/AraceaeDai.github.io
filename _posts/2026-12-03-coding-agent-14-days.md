---
layout: post
title: 14 天，从零写一个 Coding Agent
description: 从终端输入循环开始，用 Go 实现工具调用、会话恢复、Skills、MCP 和上下文压缩，最后让 Agent 修复一条失败的测试。每章附代码提交和验收规格。
pin: true
mermaid: true
permalink: /posts/coding-agent-14-days/
---

你有没有好奇过，Claude Code 和 Pi 这样的 Coding Agent，收到你的一句指令之后，到底做了什么？

比如你输入「帮我修好这条失败的测试」。它可能先读报错，再找测试和实现代码，改完之后重新跑一次。如果测试还是失败，它会拿着新的结果继续查。第一次见到这个过程时，最值得问的几个问题都很具体。谁决定去读哪个文件？谁真的写了文件？测试已经跑完，新的结果又是怎么回到模型手里的？

接下来的 14 天，我们从一条能在终端里回显的输入开始，逐步写出一个本地 Coding Agent。全程用同一个练习，修好一个把加法写成减法的小项目。这个 bug 很小，正好能把注意力留给 Agent 本身。我们要看清每一轮用了什么信息，采取了什么操作，又凭什么说任务完成了。

我们参考 Pi 的分工。Pi 用 `pi-ai` 对接模型服务，用 `pi-agent-core` 管理模型与工具之间的循环，编码应用再把会话、项目说明、扩展和终端接进来。源码讲解和可运行的练习使用 Go，部分场景沿用 Python 项目举例。每章都可以单独阅读，章末附当天的代码提交和验收规格。比如 Pi 采用可分支的 JSONL 会话，练习采用更容易上手的本地快照。动手时可以先用事先写好回复的模型替身检查流程，准备好模型配置后，再观察真实模型怎样选择下一步。

```mermaid
flowchart TB
    UI["终端界面"] --> APP["编码应用"]
    APP --> SESSION["会话与项目说明"]
    APP --> LOOP["Agent 运行时"]
    LOOP --> REG["工具注册与执行"]
    LOOP --> ADAPTER["模型适配器"]
    ADAPTER --> MODEL["模型服务"]
```

*图 1 · 教程总体架构*

参考资料：[Pi 的工作原理](https://docs.pi.dev/latest/how-pi-works)

参考资料：[Pi 上游仓库与包分工](https://github.com/earendil-works/pi#packages)

## 从哪里开始

第一次写 Agent，可以从[第 1 章 · 写一个 REPL 循环](/posts/coding-agent-14-days/day-01/)开始。想先看看它能做什么，直接读[第 14 章 · 回到开场，修好一条失败的测试](/posts/coding-agent-14-days/day-14/)，再沿着测试里的调用顺序回看工具和会话。已经写过聊天程序，可以从[第 4 章 · 定义工具的调用规则](/posts/coding-agent-14-days/day-04/)接着做。

准备 Go 1.25 或更高版本和 Git。下面的命令会运行最终版本的离线测试。要复现某一天的行为，请在仓库根目录执行该章末尾的命令，它会把当天版本放进单独的工作目录，保留当前代码。

~~~sh
git clone https://github.com/AraceaeDai/e-agent.git
cd e-agent/go
go test ./...
cd ..
~~~

真实模型配置见[运行说明](https://github.com/AraceaeDai/e-agent/blob/main/go/README.md)。练习时请使用不含敏感文件的独立目录。命令和外部服务拥有本机进程权限，批准前请检查参数和工作目录。

## 怎样用这套长篇教程

每章约两万字。想跟着写代码，可以先点章首的“运行本章代码”，取出当天版本。想排查具体问题，可以从章内跳转直接看实验。每章末尾保留了当日提交和验收规格，方便对照哪些行为已经实现，哪些属于扩展练习。

每章附一份可下载的 Go 测试文件。前 3 章把文中的完整测试放在一起，第 4 章起每章另选一个边界情况做补充实验。请把文件放在对应版本的 Go 模块根目录，保留文件名末尾的 `_test.go`。不同章节依赖的类型会变化，混放到最新版本可能无法编译。

这 14 份配套文件均已在对应提交上编译，并用 Go 的 js/wasm 目标运行通过。它们只覆盖选定的行为。真实模型、原生终端按键、外部进程等仍需按各章说明在合适的环境中验证。

## 按章阅读

### 第 1 章 · 写一个 REPL 循环
{:#day-01}

用一段管道输入拆开提示符、命令分派和 EOF，看看最后一条消息为什么容易丢。 [阅读第 1 章](/posts/coding-agent-14-days/day-01/)

### 第 2 章 · 接通第一个模型
{:#day-02}

从一次 HTTP 回包看清角色、正文和错误的边界，用本地替身测试超时与空回答。 [阅读第 2 章](/posts/coding-agent-14-days/day-02/)

### 第 3 章 · 从单轮问答到多轮对话
{:#day-03}

用两次成功和一次超时推演历史变化，理解候选请求什么时候才能写入会话。 [阅读第 3 章](/posts/coding-agent-14-days/day-03/)

### 第 4 章 · 定义工具的调用规则
{:#day-04}

跟踪一条带编号的调用，区分参数不合法、用户拒绝和执行失败。 [阅读第 4 章](/posts/coding-agent-14-days/day-04/)

### 第 5 章 · 给 Agent 配上工具
{:#day-05}

沿着文件版本、精确匹配和写入前复查，复现一次不会覆盖他人修改的编辑冲突。 [阅读第 5 章](/posts/coding-agent-14-days/day-05/)

### 第 6 章 · 从一次工具调用到 Agent Loop
{:#day-06}

把助手调用和工具结果逐条排开，找到循环继续、停止和避免重复执行的条件。 [阅读第 6 章](/posts/coding-agent-14-days/day-06/)

### 第 7 章 · 从临时对话到会话存档
{:#day-07}

从两种落盘顺序推演中断恢复，解释为什么结果未知时不能自动重试。 [阅读第 7 章](/posts/coding-agent-14-days/day-07/)

### 第 8 章 · 给 Agent 设定角色和行为准则
{:#day-08}

把角色、项目约定和执行权限分开，用两次请求检查规则是否真的更新。 [阅读第 8 章](/posts/coding-agent-14-days/day-08/)

### 第 9 章 · 用 Skills 教 Agent 做具体任务
{:#day-09}

亲手写一份 SKILL.md，追踪目录、正文和历史快照分别在什么时候出现。 [阅读第 9 章](/posts/coding-agent-14-days/day-09/)

### 第 10 章 · 用 MCP 接入外部工具
{:#day-10}

从启动、发现到调用，区分模型调用编号与 JSON-RPC 请求编号，并处理断线。 [阅读第 10 章](/posts/coding-agent-14-days/day-10/)

### 第 11 章 · 对话太长了，试试 `/compact`
{:#day-11}

画出压缩前后的消息序列，检查调用配对、摘要收益和保存失败后的回退。 [阅读第 11 章](/posts/coding-agent-14-days/day-11/)

### 第 12 章 · 对话又太长了，这次让 Agent 自己压缩
{:#day-12}

用阈值附近的两次请求区分本地估算与服务超限，并检查重试有没有重复执行工具。 [阅读第 12 章](/posts/coding-agent-14-days/day-12/)

### 第 13 章 · 想定制你的 Agent？试试插件
{:#day-13}

从 /test-plan 看插件如何注册命令、收紧授权，并在观察回调失败时保留真实结果。 [阅读第 13 章](/posts/coding-agent-14-days/day-13/)

### 第 14 章 · 回到开场，修好一条失败的测试
{:#day-14}

在临时模块中复现失败、核对真实差异并重跑，最后恢复会话追问修改原因。 [阅读第 14 章](/posts/coding-agent-14-days/day-14/)

## 配套项目

[Go 源码](https://github.com/AraceaeDai/e-agent) · [每日规格与验收](https://github.com/AraceaeDai/e-agent/tree/main/docs/tutorial/go-14-days) · [完整修复练习](/posts/coding-agent-14-days/day-14/)
