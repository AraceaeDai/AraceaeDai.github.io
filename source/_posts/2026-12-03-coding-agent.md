---
title: "从零写一个 Coding Agent（Go 实战 · 8 章完结）"
date: 2026-12-15 10:00:00
description: "通过用 Go 从零实现 e-agent 来彻底弄懂 Coding Agent 的设计思想：从终端多轮对话、安全工具与 35 行主循环，到会话恢复、Skills、上下文压缩、MCP/Plugin 与多包工程演进。"
sticky: 100
categories:
  - 从零写一个 Coding Agent
tags:
  - Go
  - Coding Agent
  - LLM
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/
---

平时在终端里用 Claude Code 这类工具时，敲一句“帮我修好这个失败的测试”，它就能自己跑 `go test`、读报错、翻源码、问你同意后改文件，再重跑验证。想真正摸透这套东西背后的设计思想，光看概念文章或者只当用户去用，很多边界细节始终隔着一层纱。最扎实的学法，还是自己动手从零写一个。

这个 8 章系列是我用 Go 从零实现 [e-agent](https://github.com/AraceaeDai/e-agent) 的学习笔记。整套代码严格按依赖从底层一层层往上搭：**第 1 章完全不碰工具，先把终端多轮聊天跑通；第 2 章再造安全工具箱；第 3 章用 35 行代码串成真正的 Agent Loop；后面依次补齐崩溃恢复、提示词与 Skills、上下文压缩、MCP/Plugin 扩展和客观证据核验。**

全程围绕一个极小但真实的故障展开：一个把加法写成减法的 Go 模块（`Add(2, 3)` 错误返回 `-1`，测试期望 `5`）。题目足够小，注意力可以全放在 Agent 本身的机制上。

## 8 章学习路线

```mermaid
flowchart LR
    subgraph P1["一 · 搭出最小闭环"]
        C1["第 1 章<br/>终端多轮聊天"] --> C2["第 2 章<br/>工具与审批"] --> C3["第 3 章<br/>35 行 Agent Loop"]
    end

    subgraph P2["二 · 稳住状态与上下文"]
        C4["第 4 章<br/>会话存档与恢复"] --> C5["第 5 章<br/>AGENTS.md 与 Skills"] --> C6["第 6 章<br/>上下文压缩与预算"]
    end

    subgraph P3["三 · 扩展与工程化"]
        C7["第 7 章<br/>MCP 与 Plugin"] --> C8["第 8 章<br/>端到端修 Bug 与多包 SDK"]
    end

    P1 --> P2 --> P3
```

*图 1：8 章递进路线，每一章都只依赖前面已经写出来的代码。*

## 按章阅读

### 一、搭出最小闭环

1. **[第 1 章 · 先跑通一个终端多轮聊天程序](/posts/coding-agent/ch-01/)**
   不提前塞工具概念。用约 130 行 Go 代码跑通终端 REPL、大模型 HTTP 接口（禁重定向、90s 超时、密钥脱敏）和多轮 `History`（用草稿 `q` 延迟提交，避免失败/取消留下幽灵提问）。
2. **[第 2 章 · 给程序装上手：工具、审批与工作区操作](/posts/coding-agent/ch-02/)**
   实现工具 `Registry`、严格 JSON Schema 校验、高风险操作人工审批（Fail-Closed），以及用 `os.OpenRoot` 锁路径、靠内容哈希防覆盖的 `search` / `read_file` / `edit_file` / `run_command`。
3. **[第 3 章 · 把模型和工具串成闭环：35 行 Agent Loop](/posts/coding-agent/ch-03/)**
   把第 1 章的模型接口和第 2 章的工具箱接进同一个 `for` 循环，讲清工具调用强制配对、`seen[c.ID]` 防重、`a.Limit` 步数上限，以及为什么简单 CLI 阶段要保持串行审批。

### 二、稳住状态与上下文

4. **[第 4 章 · 持久化会话与崩溃恢复](/posts/coding-agent/ch-04/)**
   给会话加上原子落盘和 `/new`、`/sessions`、`/resume`；用 `Started` 双次落盘区分 `unknown outcome` 和 `not started`，解释为什么结果未知时绝不能自动重试。
5. **[第 5 章 · 提示词分层：`AGENTS.md` 与 Skills 渐进加载](/posts/coding-agent/ch-05/)**
   把角色底线、项目规约和运行时权限彻底切开；用目录索引 + `/skill <name>` 一次性加载机制实现 `SKILL.md` 渐进加载，避免几十份手册同时塞爆上下文。
6. **[第 6 章 · 上下文压缩：手动 `/compact` 与自动预算控制](/posts/coding-agent/ch-06/)**
   不删原历史，只移动视图切点 `a.Cut`；切点强制落在 `user` 边界以保护工具调用配对，带收益校验与落盘失败回滚，并用“本地估算 + 服务端 `ErrWindow` 兜底”实现不重复执行工具的自动压缩。

### 三、扩展与工程化

7. **[第 7 章 · 扩展机制：MCP 外部工具与 Plugin 钩子](/posts/coding-agent/ch-07/)**
   不改主循环接入跨语言外部工具（stdio JSON-RPC 2.0 握手、分页发现、命名空间隔离与超时退役），并用 Plugin 注册自定义斜杠命令、`Before` 收紧策略与只读 `After` 观察回调。
8. **[第 8 章 · 端到端修好一条测试与工程化演进](/posts/coding-agent/ch-08/)**
   加上 `report.go` 客观证据核验防止模型虚报修复成功，在 `testdata/calculator` 上走完复现 → 修改 → 重跑 → 恢复追问全链路；最后对照拆解仓库如何从单包教学原型演进到多包 SDK、SSE 流式与全屏 TUI（支持 `/steer` 与 `/follow`）。

## 怎么跟着代码跑

环境需要 **Go 1.25.4 或更高版本**和 Git。克隆仓库后，可以先在主分支跑一遍全量离线测试：

~~~sh
git clone https://github.com/AraceaeDai/e-agent.git
cd e-agent/go
go test ./...
~~~

仓库里保留了按阶段切分的单包教学提交（`c421b6e` 至 `0f25934`，所有代码平铺在 `go/` 根目录，方便逐章阅读），也保留了最新演进出的多包工程版（`sdk/`、`providers/openai/`、`internal/tui/`、`extensions/`）。每章末尾都附了对应的 `git worktree` 命令和离线测试命令，切到独立目录即可边读边跑，不会弄乱主分支。

如果你打算连真实在线模型做交互实验，请参考仓库里的[运行说明](https://github.com/AraceaeDai/e-agent/blob/main/go/README.md)，并尽量在不含敏感文件的独立目录里试用；涉及命令执行和外部 MCP 服务时，批准前记得核对参数和工作目录。

## 相关链接

[Go 源码仓库（e-agent）](https://github.com/AraceaeDai/e-agent) · [多包工程架构文档](https://github.com/AraceaeDai/e-agent/blob/main/docs/architecture.md) · [Pi 的工作原理参考](https://docs.pi.dev/latest/how-pi-works)
