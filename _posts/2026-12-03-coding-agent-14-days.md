---
layout: post
title: 14 天，从零写一个 Coding Agent
description: 从终端输入循环开始，用 Go 实现工具调用、会话恢复、Skills、MCP 和上下文压缩，最后让 Agent 修复一条失败的测试。每章附代码提交、核心源码与验收规格。
pin: true
mermaid: true
permalink: /posts/coding-agent-14-days/
---

你在终端里给 Claude Code 或 Pi 发一句「帮我修好这条失败的测试」，接下来它可能先跑测试、读报错、查实现文件、提出修改，改完再重跑一次；如果测试依然失败，它会带着新的报错继续排查。

第一次看这个过程，最值得弄清的其实是 4 个具体问题：

1. 谁决定去读哪个文件？
2. 谁真的改了磁盘上的代码、跑了命令？
3. 测试跑完后，新的输出和退出码怎样回到模型手里？
4. 中途断电、上下文超限或用户拒绝授权时，状态怎么不乱？

接下来的 14 天，我们从一条只会把输入原样回显的终端循环出发，用 Go 一步步写出一个本地 Coding Agent。全程围绕同一个极小故障展开：一个把加法写成减法的计算器模块（`Add(2, 3)` 错误返回 `-1`，测试期望 `5`）。题目本身足够小，注意力可以全部留给 Agent 的机制——每一轮发给模型什么上下文、工具怎样校验和审批、失败怎样留痕、凭什么判断任务真的修好了。

## 整体架构与分工

教程参考了 Pi 的模块分工：模型适配层负责对接外部推理服务，Agent 循环层负责调度模型与工具，编码应用层把会话存档、项目说明、扩展和终端交互接进来。核心源码与可运行实验全部使用 Go（仅第 10 章提供一个极简 Python 脚本演示跨语言 MCP stdio 服务）。每章都可独立阅读，章末附当天 Git 提交、源码链接和验收规格。

```mermaid
flowchart TB
    subgraph IO["交互与入口层"]
        CLI["终端 CLI / REPL<br/>命令分发、审批提示、中断处理"]
    end

    subgraph CORE["编码运行时与状态层"]
        LOOP["Agent.Ask 主循环<br/>轮次上限、Call ID 去重、证据记录"]
        PROMPT["提示词与预算控制<br/>AGENTS.md、Skills、自动/手动压缩"]
        SESSION["Session 持久化<br/>历史消息、摘要切点、Started 标记"]
    end

    subgraph EXT["工具与扩展层"]
        REG["Registry 工具表<br/>Schema 校验、风险分级、审批门控"]
        WS["工作区工具<br/>search / read_file / edit_file / run_command"]
        MCP["MCP 客户端<br/>stdio JSON-RPC 2.0 外部工具"]
        PLUGIN["Plugin 插件钩子<br/>自定义命令、Before / After 拦截"]
    end

    subgraph LLM["模型服务层"]
        ADAPTER["Model 适配器<br/>Online HTTP / 本地固定替身"]
        API["Chat Completions API"]
    end

    CLI -->|"普通任务"| LOOP
    CLI -->|"本地命令 /resume /compact"| SESSION
    LOOP --> PROMPT
    LOOP --> SESSION
    PROMPT --> ADAPTER
    ADAPTER --> API
    LOOP --> PLUGIN
    PLUGIN --> REG
    REG --> WS
    REG --> MCP
    REG -->|"工具结果写回历史"| LOOP
```

*图 1 · 14 天教程整体分层架构*

## 14 天能力演进路线

全系列按「先跑通单轮，再接上工具，再守住状态，最后接入扩展」的节奏推进，每一天只新增一层可独立验收的能力：

```mermaid
flowchart LR
    subgraph P1["阶段一 · 对话骨架（Day 1–3）"]
        D1["Day 1<br/>REPL 与命令分发"] --> D2["Day 2<br/>模型 HTTP 适配"] --> D3["Day 3<br/>多轮历史与失败隔离"]
    end

    subgraph P2["阶段二 · 工具与循环（Day 4–6）"]
        D4["Day 4<br/>工具契约与审批"] --> D5["Day 5<br/>工作区读写与命令"] --> D6["Day 6<br/>模型—工具循环"]
    end

    subgraph P3["阶段三 · 持久与上下文（Day 7–12）"]
        D7["Day 7<br/>会话存档与恢复"] --> D8["Day 8–9<br/>AGENTS.md 与 Skills"] --> D10["Day 10<br/>MCP 外部工具"] --> D11["Day 11–12<br/>手动与自动压缩"]
    end

    subgraph P4["阶段四 · 扩展与验收（Day 13–14）"]
        D13["Day 13<br/>插件钩子与命令"] --> D14["Day 14<br/>端到端修复与复核"]
    end

    P1 --> P2 --> P3 --> P4
```

*图 2 · 14 天能力演进路线*

## 核心代码速览：一个 Coding Agent 的主循环长什么样

很多人把 Agent 想象得很神秘，其实核心主循环不到 40 行 Go 代码。下面这段代码摘自第 14 天最终教学版的 [agent.go 第 41–85 行](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/agent.go#L41-L85)，把整套教程最关键的骨架都串在了一起：

~~~go
q := append(append([]Message{}, a.History...), Message{Role: "user", Text: s})
rules := a.prompt()
for step := 0; step < a.Limit; step++ {
    if ctx.Err() != nil {
        return ctx.Err().Error()
    }
    m, e := a.complete(ctx, rules, q) // 组装可见历史、检查预算、必要时自动压缩并请求模型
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
        return a.report(m.Text) // 无工具调用：结合最近编辑与命令退出码输出最终报告
    }
    for _, c := range m.Calls {
        a.Started = c.ID
        if e := a.save(); e != nil { // 执行前先落盘 Started 标记，防崩溃后状态不明
            return e.Error()
        }
        v := a.execute(ctx, c)       // 经过插件 Before、Schema 校验、审批门控、执行与 After 观察
        a.History = append(a.History, v)
        a.record(c, v)               // 记录 edit_file / run_command 证据
        a.Started = ""
        if e := a.save(); e != nil {
            return e.Error()
        }
    }
    q = a.History
}
return "stopped: model step limit"
~~~

这段循环里的每一行，背后都对应着教程里的某一天：`prompt()`（第 8–9 天）、`complete()` 与预算压缩（第 11–12 天）、`seen[c.ID]` 防重放（第 6 天）、`Started` 双次存档（第 7 天）、`execute()` 审批与插件钩子（第 4、10、13 天）、`record()`/`report()` 证据核验（第 14 天）。

参考资料：[Pi 的工作原理](https://docs.pi.dev/latest/how-pi-works) · [Pi 上游仓库与包分工](https://github.com/earendil-works/pi#packages)

## 从教学单包版到最新 `e-agent` 工程版

本系列 14 篇教程精准对应 [e-agent](https://github.com/AraceaeDai/e-agent) 仓库中按天切分的 **14 个单包教学提交**（`package agent`，提交 `c421b6e` 至 `0f25934`）。在这个版本里，所有代码平铺在 `go/` 根目录，方便逐天 `git show` 和阅读。

完成第 14 天之后，`e-agent` 仓库继续演进为可嵌入、可部署的多包 Go 工程版本：拆出了独立的 `sdk` 与通用 `sdk/core` 循环，增加了全屏终端界面（`internal/tui`）、流式响应（`EAGENT_STREAM=1`）、运行中插话与排队（`/steer`、`/follow`、`/cancel`）以及 Docker Compose 部署与原生测试脚本。两者的结构对应如下：

```mermaid
flowchart LR
    subgraph TUT["14 天教学版（Day 14 提交 0f25934 · 单包 go/）"]
        T1["cli.go / report.go"]
        T2["agent.go / compact.go / budget.go"]
        T3["tools.go / workspace.go / session.go"]
        T4["model.go / prompt.go / skills.go / mcp.go / plugin.go"]
    end

    subgraph ENG["最新工程版（多包 SDK + TUI）"]
        E1["cmd/eagent + internal/cli + internal/tui + internal/output"]
        E2["sdk + sdk/runtime + sdk/core（通用循环与事件流）"]
        E3["tools/file + tools/shell + workspace/local + sdk/session"]
        E4["providers/openai（流式）+ extensions/skill,mcp,plugin"]
    end

    T1 -->|"拆离展示，新增全屏 TUI"| E1
    T2 -->|"抽取通用 Loop 与运行控制"| E2
    T3 -->|"抽象 Workspace 与公开契约"| E3
    T4 -->|"独立扩展包与 SSE 适配"| E4
```

*图 3 · 从教学单包版到最新多包工程版的演进对照*

在最新工程版中，外部 Go 程序可以直接导入 `eagent/sdk` 嵌入 Agent（完整示例见仓库 `examples/sdk/main.go`）：

~~~go
a := agent.NewAt(projectDir)
a.OnEvent = func(e agent.Event) {
    fmt.Println(e.Sequence, e.Kind)
}
// 不替换 a.Model 时默认调用已配置的在线模型；离线测试可注入固定模型函数
result, err := a.Run(ctx, "检查项目的测试入口")
~~~

| 你想做什么 | 使用的版本 | 推荐入口 |
| --- | --- | --- |
| 跟着教程逐天看源码、跑每章练习测试 | 14 天教学提交（`c421b6e`–`0f25934`） | 用各章末尾的 `git worktree` 命令切出当天版本 |
| 直接体验完整终端、全屏 TUI 或 Docker 运行 | 仓库最新工程版 | 仓库根目录 `README.md` 与 `go/README.md` |
| 在自己的 Go 程序中复用 Agent 循环 | 仓库最新工程版 | `docs/architecture.md` 与 `examples/sdk/main.go` |

## 从哪里开始

- **第一次写 Agent**：从[第 1 章 · 写一个 REPL 循环](/posts/coding-agent-14-days/day-01/)按顺序读。
- **想先看完整效果**：直接跳到[第 14 章 · 回到开场，修好一条失败的测试](/posts/coding-agent-14-days/day-14/)，沿着完整调用链回查前面章节。
- **已经写过聊天程序**：从[第 4 章 · 定义工具的调用规则](/posts/coding-agent-14-days/day-04/)直接进入工具契约与审批。

环境准备 **Go 1.25.4 或更高版本**和 Git。克隆仓库后，在 `go/` 目录运行 `go test ./...` 即可执行离线回归测试：

~~~sh
git clone https://github.com/AraceaeDai/e-agent.git
cd e-agent/go
go test ./...
cd ..
~~~

如果你要复现某一天的单包教学代码，在仓库根目录执行对应章节末尾的 `git worktree` 命令即可，它会把当天提交检出到独立目录，不影响当前分支。

真实模型配置见[运行说明](https://github.com/AraceaeDai/e-agent/blob/main/go/README.md)。练习时请使用不含敏感文件的独立可信目录；命令执行和外部 MCP 服务拥有当前用户的本机进程权限，批准前请核对参数与工作目录。

## 怎样用这套教程

每章包含核心原理、架构图、源码拆解、关键踩坑与验收清单：

- **跟着敲代码**：先点击章首的「运行本章代码」，用 `git worktree` 取出当天提交再边跑边看。
- **排查具体问题**：通过「章内跳转」直达对应实验小节。
- **运行配套练习文件**：每章附一份可下载的 `_test.go` 文件（前 3 章收录文中完整测试，第 4 章起提供边界补充实验）。请放入**当天教学提交**的 `go/` 目录并保留 `_test.go` 后缀；不同章节的类型定义会演进，不能混放到最新多包版本中编译。

这 14 份配套练习文件均已在对应教学提交上完成编译，并在 Go 的 `js/wasm` 目标下运行通过。它们覆盖的是可离线验证的逻辑行为；真实在线模型、交互终端按键（如 `Ctrl+C`）和原生外部子进程仍需按各章说明在对应环境中单独验证。

## 按章阅读

### 第 1 章 · 写一个 REPL 循环
{:#day-01}

用一段管道输入拆开提示符、命令分派和 EOF，看看最后一条没有换行的消息为什么容易丢。 [阅读第 1 章](/posts/coding-agent-14-days/day-01/)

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

亲手写一份 `SKILL.md`，追踪目录、正文和历史快照分别在什么时候进入提示词。 [阅读第 9 章](/posts/coding-agent-14-days/day-09/)

### 第 10 章 · 用 MCP 接入外部工具
{:#day-10}

从启动、发现到调用，区分模型调用编号与 JSON-RPC 请求编号，并处理断线与超时。 [阅读第 10 章](/posts/coding-agent-14-days/day-10/)

### 第 11 章 · 对话太长了，试试 `/compact`
{:#day-11}

画出压缩前后的消息序列，检查调用配对、摘要收益和保存失败后的回退。 [阅读第 11 章](/posts/coding-agent-14-days/day-11/)

### 第 12 章 · 对话又太长了，这次让 Agent 自己压缩
{:#day-12}

用阈值附近的两次请求区分本地估算与服务超限，并检查重试有没有重复执行工具。 [阅读第 12 章](/posts/coding-agent-14-days/day-12/)

### 第 13 章 · 想定制你的 Agent？试试插件
{:#day-13}

从 `/test-plan` 看插件如何注册命令、收紧授权，并在观察回调失败时保留真实结果。 [阅读第 13 章](/posts/coding-agent-14-days/day-13/)

### 第 14 章 · 回到开场，修好一条失败的测试
{:#day-14}

在临时模块中复现失败、核对真实差异并重跑，最后恢复会话追问修改原因。 [阅读第 14 章](/posts/coding-agent-14-days/day-14/)

## 配套项目

[Go 源码仓库](https://github.com/AraceaeDai/e-agent) · [每日规格与验收](https://github.com/AraceaeDai/e-agent/tree/main/docs/tutorial/go-14-days) · [完整修复练习](/posts/coding-agent-14-days/day-14/)
