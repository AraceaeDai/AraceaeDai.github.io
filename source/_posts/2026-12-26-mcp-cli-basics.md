---
title: "Harness 系列（01）· 一次讲清楚 MCP 和 CLI 的区别"
date: 2026-12-26 14:00:00
description: "CLI 是一种操作软件的方式，MCP 是一种让 AI 应用连接外部工具和数据的标准协议。它们存在大量功能重叠，也可以相互组合。"
categories:
  - Harness
tags:
  - MCP
  - CLI
  - Coding Agent
  - GitHub
category_bar: true
disableNunjucks: true
permalink: /posts/mcp-cli/basics/
---

如果你最近在用 Codex、Claude Code、Cursor 等 AI 编程工具，可能经常看到两种观点。

- 有人认为 MCP 是 AI 时代的标准接口，以后所有软件都应该支持 MCP。
- 有人认为 CLI 已经足够好用，MCP 浪费 Token，增加了不必要的复杂度。

这两种观点都有一定道理，但要理解它们，需要先弄清楚 MCP 和 CLI 分别解决了什么问题。

**CLI 是一种操作软件的方式，MCP 是一种让 AI 应用连接外部工具和数据的标准协议。**

它们存在大量功能重叠，也可以相互组合。

下面我从基本原理、底层架构、AI 调用过程、Token 消耗、性能、安全、开发成本、实际使用场景、技术选型等方面，尽可能完整地讲清楚。

<!-- more -->

---

## 一、先用最通俗的方式理解

假设你是一个老板，AI 是你的助理，你希望助理帮你操作公司的各种软件。

### 1. CLI —— 给助理一本操作手册

你告诉助理，可以通过下面这些命令操作公司的系统。

```bash
company employee list
company employee search --name 张三
company report export --format excel
company email send --to xxx
```

助理需要知道：

- 有哪些命令可以使用。
- 每个命令是什么意思。
- 参数应该怎么写。
- 如何组合多个命令。
- 如何理解执行结果。
- 出现错误后如何处理。

如果助理不懂，可以查看帮助。

```bash
company --help
company employee --help
company report export --help
```

这就是 CLI 的基本思路。

### 2. MCP —— 给助理一份统一格式的功能清单

公司系统主动提供一份机器能够理解的功能说明。

| 功能名称 | 功能描述 | 需要提供的参数 |
|---|---|---|
| `list_employees` | 获取员工列表 | 部门、页码 |
| `search_employee` | 搜索员工 | 姓名 |
| `export_report` | 导出报表 | 格式、日期 |
| `send_email` | 发送邮件 | 收件人、标题、正文 |

AI 应用可以通过统一的协议获取这份清单，再根据需要调用对应功能。

例如，查找张三。

```json
{
  "name": "search_employee",
  "arguments": {
    "name": "张三"
  }
}
```

AI 应用不需要针对每一种软件，重新设计一套获取功能清单和调用功能的通信机制。

这就是 MCP 的核心价值。

### 一句话记忆

> **CLI 让软件可以通过命令被操作，MCP 让软件的能力可以被 AI 应用以统一的方式发现和调用。**

---

## 二、MCP 和 CLI 分别是什么

### 2.1 CLI 是什么

CLI 全称是 **Command Line Interface**，即命令行接口。

它已经存在几十年了，远早于大语言模型。

你平时使用的这些工具都属于 CLI。

| CLI 工具 | 用途 |
|---|---|
| `git` | 代码版本管理 |
| `npm` | JavaScript 包管理 |
| `pip` | Python 包管理 |
| `docker` | 容器管理 |
| `kubectl` | Kubernetes 管理 |
| `gh` | 操作 GitHub |
| `ffmpeg` | 音视频处理 |
| `curl` | 发起网络请求 |
| `rg` | 搜索文本和代码 |
| `codex` | 使用 Codex AI 编程助手 |

例如：

```bash
git status
git log -5
git diff
git branch
```

CLI 的基本组成包括：

```text
程序名称 + 子命令 + 参数 + 选项
```

以 GitHub CLI 为例。

```bash
gh pr list --state open --limit 10
```

拆开来看：

| 部分 | 含义 |
|---|---|
| `gh` | GitHub CLI 程序 |
| `pr` | 操作 Pull Request |
| `list` | 获取列表 |
| `--state open` | 只获取开放状态 |
| `--limit 10` | 最多返回 10 条 |

人类可以使用 CLI，脚本可以使用 CLI，AI 同样可以使用 CLI。

这也是为什么 CLI 在 AI Agent 时代重新受到重视。

---

### 2.2 MCP 是什么

MCP 全称是 **Model Context Protocol**，即模型上下文协议。

它是一种开放协议，用于标准化 AI 应用与外部工具、数据源之间的交互。

例如，你希望 AI 能够：

- 读取 GitHub 仓库。
- 查询数据库。
- 搜索企业知识库。
- 操作浏览器。
- 读取 Figma 设计稿。
- 查询公司的订单系统。
- 操作项目管理软件。
- 获取实时业务数据。

这些系统原本可能有完全不同的接口和调用方式。

MCP 为它们提供了一套共同的通信规则。

#### MCP 的三个主要角色

```text
┌─────────────────────────────────┐
│          MCP Host               │
│       Codex / Cursor 等          │
│                                 │
│    ┌─────────┐  ┌─────────┐     │
│    │ Client A│  │ Client B│     │
│    └────┬────┘  └────┬────┘     │
└─────────┼────────────┼──────────┘
          │            │
       MCP 协议      MCP 协议
          │            │
    ┌─────▼─────┐ ┌────▼──────┐
    │  GitHub   │ │ Database  │
    │MCP Server │ │MCP Server │
    └─────┬─────┘ └────┬──────┘
          │            │
       GitHub        数据库
```

| 角色 | 含义 | 负责什么 |
|---|---|---|
| Host | 宿主应用 | 管理 AI、上下文、权限和工具调用 |
| Client | MCP 客户端 | 负责与 MCP Server 通信 |
| Server | MCP 服务端 | 提供工具、资源和提示模板 |

需要注意，MCP Server 这个名字容易产生误解。

**它完全可以是运行在你电脑上的一个普通程序，不一定需要部署到云服务器。**

详细定义可以查看 [MCP 官方架构文档](https://modelcontextprotocol.io/docs/learn/architecture)。

---

## 三、核心区别全景对比

建议先看这张表建立整体认识，后面再逐项深入。

| 对比维度 | CLI | MCP |
|---|---|---|
| 全称 | Command Line Interface | Model Context Protocol |
| 中文名 | 命令行接口 | 模型上下文协议 |
| 技术本质 | 用户与程序交互的接口形式 | 应用之间的标准通信协议 |
| 主要使用者 | 人类、脚本、AI | AI 应用、其他 MCP 客户端 |
| 设计初衷 | 通过命令操作软件 | 统一 AI 接入工具和数据的方式 |
| 调用形式 | 命令及参数 | 结构化协议消息 |
| 能力发现 | `--help`、文档、已有知识 | 标准化工具发现机制 |
| 参数定义 | 各工具自行设计 | JSON Schema 等标准描述 |
| 输入形式 | 命令参数、标准输入、文件等 | 结构化参数和协议消息 |
| 输出形式 | 文本、JSON、文件、二进制等 | 文本、结构化数据、图片、资源等 |
| 错误处理 | 退出码、标准错误输出等 | 协议错误、工具执行错误等 |
| 通信方式 | 常见为进程调用和标准流 | stdio、Streamable HTTP 等 |
| 是否需要网络 | 不一定 | 不一定 |
| 是否需要 AI | 不需要 | 协议本身也不强制需要 |
| 是否需要常驻进程 | 通常不需要 | 本地服务通常会持续运行一段时间 |
| 自动化能力 | 非常适合脚本和流水线 | 适合 AI 动态选择和调用工具 |
| 工具组合 | 管道、脚本、编程语言 | Agent 编排、应用代码、组合工具 |
| 权限管理 | 操作系统、凭证、沙箱等 | 服务授权、工具范围、宿主审批等 |
| Token 消耗 | 受命令、帮助、输出影响 | 受工具定义、参数、返回结果影响 |
| 调试方式 | 终端直接执行 | 协议检查器、客户端、日志 |
| 跨应用复用 | 需要应用能执行相应命令 | 兼容 MCP 的应用可以复用服务 |
| 开发复杂度 | 简单工具通常较低 | 需要处理协议和接入逻辑 |
| 典型优势 | 灵活、组合方便、生态成熟 | 标准化、自描述、接入统一 |

这些是典型实现的区别，并非每一项都是绝对限制。

---

## 四、用同一个真实任务，看两者到底怎么工作

假设你对 Codex 说：

> 帮我查询 GitHub 上 cli/cli 仓库中 5 个处于开放状态的 PR。

PR 是 Pull Request，也就是代码合并请求。

下面使用真实的 GitHub CLI 和 GitHub MCP Server 功能进行对比。可以分别查看了解用法、发起调用、读取结果和遇到错误这四个环节，返回内容为模拟数据。

<div id="gh-mcp-cli"></div>
<script src="/assets/mcp-cli/comparison.js" defer></script>

两种方式最终都可以访问 GitHub，真正发生变化的是 AI 应用如何表达操作，以及如何与工具通信。

### 4.1 使用 CLI 的完整过程

AI 首先决定使用 GitHub CLI。

如果不确定命令语法，可以执行：

```bash
gh pr list --help
```

然后生成命令。

```bash
gh pr list --repo cli/cli --state open --limit 5
```

如果希望得到更方便程序处理的数据，还可以指定 JSON 输出。

```bash
gh pr list --repo cli/cli --state open --limit 5 --json number,title,url
```

整个调用链如下。

```text
用户提出需求
      ↓
大语言模型理解需求
      ↓
生成 CLI 命令
      ↓
AI 应用的命令执行器
      ↓
启动 gh 程序
      ↓
访问 GitHub API
      ↓
读取标准输出和退出码
      ↓
AI 分析结果
      ↓
回答用户
```

对应的命令和参数可以在 [GitHub CLI 官方文档](https://cli.github.com/manual/gh_pr_list) 中查到。

### 4.2 使用 MCP 的完整过程

AI 应用首先通过 MCP 获取工具定义。

MCP 定义了一个用于列出工具的方法。

```text
tools/list
```

GitHub MCP Server 会提供类似下面的工具描述。这里省略了部分字段。

```json
{
  "name": "list_pull_requests",
  "description": "列出仓库中的 Pull Requests",
  "inputSchema": {
    "type": "object",
    "properties": {
      "owner": {
        "type": "string"
      },
      "repo": {
        "type": "string"
      },
      "state": {
        "type": "string"
      },
      "perPage": {
        "type": "number"
      }
    },
    "required": ["owner", "repo"]
  }
}
```

随后 AI 选择该工具，填写参数。

```json
{
  "name": "list_pull_requests",
  "arguments": {
    "owner": "cli",
    "repo": "cli",
    "state": "open",
    "perPage": 5
  }
}
```

MCP 客户端通过 `tools/call` 发起调用。

整个调用链如下。

```text
用户提出需求
      ↓
大语言模型理解需求
      ↓
选择 MCP 工具并填写参数
      ↓
MCP Client
      ↓
MCP Server
      ↓
访问 GitHub API
      ↓
返回工具执行结果
      ↓
AI 分析结果
      ↓
回答用户
```

上面的工具名称和参数来自 [GitHub 官方 MCP Server](https://github.com/github/github-mcp-server)，协议机制来自 [MCP Tools 规范](https://modelcontextprotocol.io/specification/latest/server/tools)。

### 4.3 最值得注意的地方

两个调用过程有相同的起点，也可以有相同的终点。

```text
                    用户需求
                       │
                      AI
                       │
           ┌───────────┴───────────┐
           │                       │
         CLI                       MCP
           │                       │
      gh pr list          list_pull_requests
           │                       │
           └───────────┬───────────┘
                       │
                  GitHub API
                       │
                   GitHub 数据
```

所以你会发现，**很多时候，CLI 和 MCP 操作的是同一套底层业务系统，只是入口不同。**

---

## 五、从底层技术原理理解区别

这一部分稍微深入一些。

### 5.1 CLI 底层靠什么通信

以一个普通的命令行程序为例。

```bash
git status
```

操作系统启动 Git 程序，程序通过以下几种方式与外界交互。

```text
               命令行参数
                   ↓
标准输入 stdin → 程序 → 标准输出 stdout
                   ├→ 标准错误 stderr
                   └→ 退出码 exit code
```

其中：

- `stdin` 可以接收输入数据。
- `stdout` 用于输出主要结果。
- `stderr` 通常用于错误信息和诊断信息。
- `exit code` 用于表示执行状态。

例如，一条命令成功时，通常返回退出码 `0`。

失败时，通常返回非零退出码。

不过具体含义由每个程序自行定义，有的程序还会使用非零退出码表达正常的业务状态。

这些机制非常适合操作系统、脚本和自动化程序。

相关设计惯例可以参考 [Command Line Interface Guidelines](https://clig.dev/)。

### 5.2 MCP 底层靠什么通信

MCP 使用 JSON-RPC 2.0 形式的消息进行通信。

以一个查询天气的工具为例，简化后的协议消息可能是：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "get_weather",
    "arguments": {
      "city": "上海"
    }
  }
}
```

服务端返回：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "content": [
      {
        "type": "text",
        "text": "上海，晴，25℃"
      }
    ]
  }
}
```

这是用于说明结构的简化示例，省略了版本相关的协议元数据。

MCP 目前主要有两种标准传输方式。

#### stdio，本地进程通信

```text
Codex
   │
   │ 标准输入 / 标准输出
   │ JSON-RPC 消息
   ↓
本地 MCP Server
   │
   ↓
本地文件、数据库或其他服务
```

例如某个本地 MCP Server 可能通过下面这样的命令启动。

```bash
node server.js
```

它启动后持续等待 MCP 客户端发送消息。

#### Streamable HTTP，网络通信

```text
Codex
   │
   │ HTTP / HTTPS
   │ JSON-RPC 消息
   ↓
远程 MCP Server
   │
   ↓
企业系统、云服务、业务数据库
```

详见 [MCP 官方传输层规范](https://modelcontextprotocol.io/specification/latest/basic/transports)。

### 5.3 一个容易被忽略的事实

CLI 和本地 MCP Server 都可以使用标准输入和标准输出。

于是就有人会问，既然底层都一样，区别到底在哪里？

区别在于双方对数据含义的约定。

普通 CLI 可能接收：

```text
weather --city 上海
```

而 MCP Server 接收符合 MCP 规范的协议消息。

```json
{
  "name": "get_weather",
  "arguments": {
    "city": "上海"
  }
}
```

前者的语法由天气工具自己定义。

后者的工具发现、调用、参数描述和结果表达遵循共同的协议。

**传输通道可以相同，通信规则依然可以完全不同。**

---

## 六、MCP 真正多提供了哪些能力

如果 MCP 仅仅是把命令行换成 JSON，那么它的价值确实非常有限。

MCP 更重要的价值体现在以下几个方面。

### 6.1 工具发现（Tool Discovery）

假设你安装了一个完全陌生的 CLI。

```bash
mycompany
```

AI 可能需要依次执行：

```bash
mycompany --help
mycompany order --help
mycompany order search --help
```

才能知道如何搜索订单。

MCP 则提供了标准化的工具发现机制。

```text
tools/list
```

客户端可以获取：

- 工具名称。
- 工具用途。
- 可用参数。
- 参数类型。
- 必填参数。
- 参数约束。
- 可选的输出结构。

这对于 AI 没有见过的企业内部系统特别有价值。

当然，实际应用可以按需加载这些定义，也可以缓存它们。

### 6.2 参数结构化（Schema）

例如，一个查询订单的 CLI 可能长这样。

```bash
order search --status paid --limit 10
```

AI 需要知道 `--status` 允许哪些值，`--limit` 应该传什么类型。

MCP 可以明确地描述这些限制。

```json
{
  "type": "object",
  "properties": {
    "status": {
      "type": "string",
      "enum": ["paid", "pending", "cancelled"]
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "maximum": 100
    }
  }
}
```

这样客户端和服务端就有机会在执行前检查参数。

例如：

```json
{
  "status": "unknown",
  "limit": -10
}
```

这组参数明显不符合定义，可以提前发现错误。

CLI 同样可以实现严格的参数校验。MCP 的优势在于，这些约束可以通过协议统一提供给调用者。

### 6.3 MCP 不只有 Tools

MCP 服务端主要可以提供三类能力。

#### Tools，工具

用于执行操作。

```text
search_orders
create_issue
query_database
send_email
```

你可以把它理解为可调用的函数。

#### Resources，资源

用于提供上下文和数据。

例如：

```text
company://documents/employee-handbook
database://schema/orders
project://architecture
```

这些是示意性的资源地址。

AI 应用可以读取资源，获取完成任务所需的上下文。

#### Prompts，提示模板

用于提供可复用的提示词或工作流程模板。

例如：

```text
review_code
analyze_sales
generate_weekly_report
```

开发者可以预先定义某类任务的提示结构，让用户在支持的应用中使用。

此外，MCP 还定义了进度通知、取消、分页等机制，并通过可选扩展支持更多能力。具体能用哪些，取决于客户端和服务端的实现。

详见 [MCP 官方协议规范](https://modelcontextprotocol.io/specification/latest)。

---

## 七、站在 AI Agent 的角度，究竟有什么区别

这可能是你最关心的部分。

人类使用 CLI 时，需要自己记住命令。

但对 AI 而言，它已经通过训练接触了大量命令和代码。

例如，你让 AI 查看当前 Git 仓库最近的修改。

它通常很容易想到：

```bash
git status
git diff
git log -5
```

这些常见命令，AI 可能已经非常熟悉，无需额外学习工具定义。

这正是 CLI 在 AI 编程领域非常有竞争力的原因。

### 7.1 AI 使用 CLI 的思维方式

可以理解为：

```text
我要完成什么任务？
        ↓
哪些现有程序能完成？
        ↓
应该使用什么命令？
        ↓
能否通过脚本组合起来？
        ↓
执行并检查结果
```

AI 通常能够自由组合各种现有工具。

例如：

```bash
git log --oneline -20
```

```bash
rg "TODO" src
```

```bash
npm test
```

甚至可以直接编写 Python 脚本处理复杂任务。

### 7.2 AI 使用 MCP 的思维方式

可以理解为：

```text
我要完成什么任务？
        ↓
当前有哪些可用工具？
        ↓
哪个工具最符合需求？
        ↓
按照工具定义填写参数
        ↓
调用并检查结果
```

这种方式更依赖工具提供者设计的能力边界。

例如某个订单 MCP 只提供：

```text
search_orders
get_order
get_customer
```

那么 AI 可以通过这个 MCP 查询订单和客户。

如果没有提供退款工具，AI 就无法通过这一组工具直接退款。

### 7.3 两者最本质的使用体验差异

**CLI 通常给 AI 更多自由组合操作的空间，MCP 通常让 AI 更容易理解一个陌生系统允许它做什么。**

举个例子。

你给 AI 一台装有 Python、Git 和各种开发工具的电脑，并允许它执行命令。

它可能完成大量你事先没有预料到的任务。

你给 AI 一个只包含 10 个业务工具的 MCP Server。

它能做什么会更加明确，也更容易针对这些操作实施管理。

当然，你也可以给 MCP 提供一个通用代码执行工具，或者把 CLI 严格限制在少数几个命令内。最终能力仍然取决于具体授权和接口设计。

---

## 八、为什么很多人说 CLI 比 MCP 更省 Token

这是目前讨论 MCP 和 CLI 时最常见的问题之一。

先说结论。

**在常见的编程任务和批量数据处理场景中，CLI 确实有机会显著节省 Token，但并不存在 CLI 一定比 MCP 省 Token 的规律。**

### 8.1 MCP 的工具定义可能占用上下文

假设你配置了以下 MCP。

```text
GitHub MCP
Notion MCP
浏览器 MCP
文件系统 MCP
数据库 MCP
Figma MCP
项目管理 MCP
```

每个 MCP 都提供大量工具。

如果某个 AI 客户端将所有工具定义一次性放入模型上下文，就可能产生明显的额外消耗。

举一个假设性的计算例子。

| 项目 | 假设数量 |
|---|---:|
| MCP Server 数量 | 10 |
| 每个 Server 的工具数量 | 20 |
| 每个工具定义平均 Token | 250 |
| 工具总数 | 200 |
| 完整工具定义占用 | 50,000 Token |

即使你只想让 AI 查看一个文件，也可能已经加载了大量无关工具信息。

这里的数字用于演示计算方式，并非对具体产品的实测。

现在一些 AI 应用会使用工具搜索、延迟加载、缓存等机制来减轻这个问题，因此配置了 200 个工具，并不意味着每次调用都一定消耗 50,000 Token。

### 8.2 CLI 可以共用一个通用执行工具

假设 AI 只需要一个命令执行能力。

```text
execute_command(command)
```

它就可能通过这个入口操作：

```text
git
npm
python
docker
gh
curl
ffmpeg
rg
```

对于 AI 已经熟悉的命令，不需要为每一个子命令额外提供完整的参数定义。

这也是 CLI 的一个重要优势。

不过，如果 AI 遇到陌生工具，需要反复阅读几千行帮助文档，那么这个优势也会缩小。

### 8.3 更大的差异来自中间数据

假设有一个包含 10 万条订单的文件。

你问 AI：

> 统计所有订单的销售总额。

#### 一种低效的 MCP 实现

```text
AI 调用 get_all_orders
          ↓
返回 100000 条订单
          ↓
大量数据进入模型上下文
          ↓
AI 尝试统计
```

这会大量消耗上下文，也可能超过模型限制。

#### 使用 CLI 或脚本处理

AI 可以编写一个简单的 Python 程序。

```python
import json
from decimal import Decimal

with open("orders.json", encoding="utf-8") as f:
    orders = json.load(f)

total = sum(
    Decimal(str(order["amount"]))
    for order in orders
)

print(total)
```

程序在本地完成计算，最后只返回一个数字。

```text
1286500.50
```

模型不需要阅读全部 10 万条订单。

#### 设计良好的 MCP 同样可以做到

如果 MCP 本身提供了聚合工具：

```json
{
  "name": "calculate_sales_total",
  "arguments": {
    "period": "2026-01"
  }
}
```

它同样可以只返回：

```json
{
  "total": 1286500.50
}
```

甚至可能比临时编写脚本更节省 Token。

Anthropic 也专门讨论过工具定义过多、中间结果反复进入模型上下文的问题，以及通过代码执行优化 MCP 使用效率的方法。参见 [Code execution with MCP](https://www.anthropic.com/engineering/code-execution-with-mcp)。

### 8.4 Token 消耗应该怎么理解

一次 Agent 任务的模型上下文消耗，大致可以拆成：

```text
工具定义
+ 帮助文档
+ 模型生成的命令或参数
+ 工具返回结果
+ 中间交互
+ 最终回答
```

还有一个细节需要注意，MCP 在线路上传输的完整 JSON-RPC 消息，并不一定全部进入模型上下文。宿主应用可以进行转换、过滤、压缩和缓存。

真正决定 Token 消耗的关键是：

> 有多少信息需要交给模型阅读和生成，有多少工作可以由外部程序直接完成。

---

## 九、性能和速度，哪个更快

也不能简单地说 CLI 一定更快。

### 场景一：执行一次简单本地操作

例如：

```bash
git status
```

CLI 启动进程，读取状态，返回结果。

这种场景直接使用 CLI 通常非常方便，额外接入 MCP 的收益有限。

### 场景二：连续执行大量重复操作

假设需要连续查询数据库 100 次。

如果每次执行 CLI 都需要：

```text
启动程序
建立数据库连接
完成身份认证
执行查询
关闭连接
退出程序
```

重复开销就可能比较明显。

一个持续运行的 MCP Server 则可以复用数据库连接池，减少重复初始化。

当然，CLI 也可以通过批处理、后台服务或者长连接实现类似效果。

### 场景三：批量处理复杂任务

例如，要依次处理 500 个文件。

如果 AI 每处理一个文件就进行一次模型调用、一次工具调用，整体速度通常会非常慢。

使用脚本：

```python
for file in files:
    process(file)
```

或者使用提供批处理能力的 MCP 工具：

```text
batch_process_files
```

都能大幅减少模型参与的次数。

#### 性能方面最值得记住的结论

影响一个 AI Agent 速度的主要因素通常包括：

- 大模型推理次数。
- 网络往返次数。
- 外部 API 响应时间。
- 返回数据量。
- 能否并行执行。
- 能否批量处理。
- 是否重复启动进程和建立连接。

实际工作中，一次额外的模型推理往往比本地解析一条命令或 JSON 消息更加值得关注。

---

## 十、安全性和权限管理，哪个更好

这也是企业使用 AI Agent 时非常重要的问题。

### 10.1 CLI 的安全特点

如果你允许 AI 不受限制地执行终端命令，那么它可能有机会：

- 读取当前用户有权访问的文件。
- 修改和删除文件。
- 启动其他程序。
- 使用已经登录的 CLI 凭证。
- 访问网络。
- 修改代码仓库。
- 操作云资源。

这些能力带来了极强的灵活性，也扩大了错误操作可能造成的影响。

但 CLI 完全可以通过以下方式限制：

- 操作系统权限。
- 沙箱环境。
- 容器隔离。
- 命令白名单。
- 只读凭证。
- 文件目录限制。
- 网络访问限制。
- 高风险操作审批。

### 10.2 MCP 的安全特点

假设你希望 AI 只能查询订单，不能修改订单。

可以专门提供这三个 MCP 工具。

```text
search_orders
get_order
get_order_status
```

并且在后端使用只读数据库账号，限制用户可查询的订单范围。

这时，即使 AI 想修改订单，也无法通过这些工具完成。

例如 GitHub 官方 MCP Server 就提供了只读模式和按工具集启用能力的配置方式。参见 [GitHub MCP Server 配置说明](https://github.com/github/github-mcp-server/blob/main/docs/remote-server.md)。

### 10.3 MCP 并不天然安全

假设某个 MCP Server 提供了下面这些能力。

```text
execute_any_command
execute_any_sql
read_any_file
write_any_file
```

那么它依然可能拥有非常大的权限。

另外，本地 MCP Server 本身就是一个可执行程序。如果安装来源不可信的 MCP Server，它也可能给电脑带来风险。

远程 MCP Server 还涉及数据传输、身份认证和第三方服务的可信度。

MCP 针对 HTTP 传输提供了基于 OAuth 的授权规范，但授权能力需要实际实现和配置。[MCP 授权规范](https://modelcontextprotocol.io/specification/latest/basic/authorization) 和 [MCP 安全最佳实践](https://modelcontextprotocol.io/specification/latest/basic/security_best_practices) 对此有详细说明。

### 10.4 两者都需要防范提示注入

例如 AI 从网页、GitHub Issue、邮件或数据库中读取了一段恶意文字，试图诱导 AI 执行不相关的操作。

无论 AI 使用 MCP 还是 CLI，都可能受到影响。

所以安全的关键在于：

**最小权限、可信工具、数据隔离、后端校验、敏感操作确认，以及可追溯的执行记录。**

MCP 更方便表达细粒度的业务操作，CLI 也可以通过严格的执行环境达到很好的安全效果。

---

## 十一、灵活性与工具组合能力

这是 CLI 非常突出的一个优势。

### 11.1 CLI 可以自由组合

假设你想完成以下任务。

> 统计 Git 仓库中最近 100 次提交里，每个人分别提交了多少次代码。

在 Bash 等环境中，一条命令就能完成。

```bash
git log -100 --format='%an' | sort | uniq -c | sort -nr
```

它的过程是：

```text
git log
  ↓ 获取提交作者
sort
  ↓ 排序
uniq -c
  ↓ 统计次数
sort -nr
  ↓ 按次数降序排列
最终结果
```

多个独立的小工具可以组成一个全新的功能。

在 Windows PowerShell 中也可以实现：

```powershell
git log -100 --format='%an' |
    Group-Object |
    Sort-Object Count -Descending |
    Select-Object Count, Name
```

这个任务不需要 Git 专门为你开发一个“统计最近 100 次提交作者”的功能。

### 11.2 MCP 的组合方式

假设 GitHub MCP 提供：

```text
list_commits
```

AI 可以获取提交信息，再执行统计。

如果提交数据量很大，AI 可以通过代码运行环境进行聚合。

也可以由 MCP Server 专门提供：

```text
get_contributor_statistics
```

两者的区别在于：

- CLI 经常将组合逻辑交给 Shell、脚本或者编程语言。
- MCP 经常将组合逻辑交给 Agent、宿主应用或者服务端。

对于临时、复杂、难以提前预测的任务，CLI 和代码执行环境往往非常灵活。

对于规则固定、反复执行的业务任务，封装好的 MCP 工具通常更加方便。

---

## 十二、MCP、CLI、API、SDK、Function Calling、Skill 到底是什么关系

这几个概念非常容易混淆，建议放在一起理解。

假设你有一个公司的订单管理系统。

### 12.1 GUI —— 图形界面

你打开网页，点击按钮。

```text
订单管理 → 搜索 → 输入订单编号 → 查询
```

适合人类直接操作。

### 12.2 CLI —— 命令行接口

你在终端输入：

```bash
order get --id 12345
```

适合人类、脚本和 AI 操作。

### 12.3 API —— 应用程序接口

程序可以发起请求：

```http
GET /api/orders/12345
```

服务端返回订单数据。

API 是一个广义概念，这里以常见的 HTTP API 为例。

### 12.4 SDK —— 软件开发工具包

开发者可以在程序中调用：

```python
order = client.orders.get(12345)
```

SDK 通常帮你封装底层 API 请求、数据类型、认证和错误处理等逻辑。

### 12.5 Function Calling —— 模型工具调用

模型根据提供的工具定义，生成一个结构化调用意图。

```json
{
  "name": "get_order",
  "arguments": {
    "id": 12345
  }
}
```

应用程序负责实际执行。

Function Calling 解决的是模型如何表达自己想调用哪个工具、传递什么参数。

### 12.6 MCP —— 工具接入协议

MCP 解决 AI 应用如何与外部工具提供方建立标准化的交互关系，包括发现工具、调用工具和获取结果等。

模型的 Function Calling 和 MCP 经常配合使用。

```text
大语言模型
    ↓
Function Calling
    ↓
AI 宿主应用
    ↓
MCP Client
    ↓
MCP Server
    ↓
业务 API
```

### 12.7 Skill —— 技能和工作方法

以一个订单分析 Skill 为例，它可能告诉 AI：

```text
1. 先确认统计时间范围。
2. 查询有效订单。
3. 排除已取消订单。
4. 按部门汇总。
5. 计算同比和环比。
6. 生成分析报告。
```

Skill 用来传递工作方法、领域知识、操作步骤，也可以附带脚本和资源。

它可以指导 AI 使用 CLI，也可以指导 AI 使用 MCP。

#### 放在一起记忆

- **GUI** —— 怎么用鼠标和界面操作。
- **CLI** —— 怎么用命令操作。
- **API** —— 程序之间怎么调用功能。
- **SDK** —— 怎么让开发者更方便地调用功能。
- **Function Calling** —— 模型怎么表达工具调用意图。
- **MCP** —— AI 应用怎么统一接入外部能力。
- **Skill** —— AI 应该按照什么方法完成工作。
- **Agent** —— 谁负责理解目标、制定计划、调用工具并检查结果。

这些概念可以在同一个系统中同时存在。

---

## 十三、MCP 和 CLI 能不能互相转换

完全可以，而且这是非常实用的一种架构设计。

### 13.1 把 CLI 包装成 MCP

假设一个软件已经有成熟的 CLI。

```bash
company order get --id 123
```

你可以开发一个 MCP Server，在内部调用这个 CLI。

```text
AI
 ↓
MCP Client
 ↓
MCP Server
 ↓
已有 CLI
 ↓
公司业务系统
```

简化后的 Python 逻辑如下。

```python
import json
import subprocess

def get_order(order_id: int):
    if order_id <= 0:
        raise ValueError("订单编号必须大于零")

    result = subprocess.run(
        [
            "company",
            "order",
            "get",
            "--id",
            str(order_id),
            "--json"
        ],
        capture_output=True,
        text=True,
        check=True,
        timeout=30
    )

    return json.loads(result.stdout)
```

把这个函数注册为 MCP 工具后，AI 应用就可以通过 MCP 使用已有 CLI。

这里的 `company` 是假设的示例程序。实际开发还需处理授权、错误映射等问题。

这种架构特别适合已经有 CLI 的老系统。

### 13.2 把 MCP 包装成 CLI

也可以开发一个命令行程序，在内部使用 MCP Client。

假设这个程序叫 `mcpctl`，它可以提供如下形式的命令。

```bash
mcpctl tools list
```

```bash
mcpctl call get_order --id 123
```

调用链就变成：

```text
人类 / AI
    ↓
CLI
    ↓
MCP Client
    ↓
MCP Server
    ↓
业务系统
```

这样人类和脚本也能方便地使用 MCP 工具。

### 13.3 一个软件同时提供 CLI 和 MCP

如果让我设计一个长期维护的软件，我通常更推荐这种架构。

```text
       人类 / 脚本             AI 应用
            │                    │
            ▼                    ▼
          CLI                MCP Server
            │                    │
            └─────────┬──────────┘
                      │
                共享核心业务逻辑
                      │
                 API / SDK
                      │
                  业务系统
```

CLI 和 MCP 共享同一套核心逻辑，分别负责不同的入口。

好处包括：

- 不需要重复开发业务功能。
- 不需要维护两套完全独立的业务规则。
- 人类可以直接调试。
- 脚本可以直接自动化。
- AI 应用可以通过 MCP 接入。
- 可以统一实施权限和数据校验。

---

## 十四、结合 Codex，理解你平时实际在使用什么

这里有一个很容易绕晕的地方。

**Codex CLI 本身是一个 CLI，同时它又可以是一个 MCP Host，还可以调用其他 CLI。**

例如你在终端中输入：

```bash
codex
```

你通过 CLI 的方式使用 Codex。

然后对 Codex 说：

> 帮我分析当前项目的代码质量，再看看 GitHub 上有哪些没有解决的问题。

Codex 可以采用这样的工作方式。

```text
你
 │
 ▼
Codex CLI
 │
 ▼
大语言模型 / Agent
 │
 ├── 命令执行工具
 │     ├── git
 │     ├── rg
 │     ├── npm
 │     └── python
 │
 ├── GitHub MCP
 │     ├── 搜索 Issue
 │     └── 获取 PR
 │
 ├── 数据库 MCP
 │     └── 查询业务数据
 │
 └── 浏览器 MCP
       └── 操作网页
```

所以即使你正在使用 Codex CLI，也完全可能同时使用很多 MCP。

例如，Codex 提供了管理 MCP 的命令。

```bash
codex mcp list
```

查看当前配置的 MCP Server。

```bash
codex mcp --help
```

查看 MCP 管理命令。

这件事本身就非常直观地说明了二者的关系。

**你可以通过 CLI 管理 MCP，也可以通过 MCP 调用 CLI。**

具体可以参考 [OpenAI Codex MCP 官方文档](https://developers.openai.com/codex/mcp/)。

---

## 十五、实际场景应该怎么选

下面直接给出我的选择建议。

### 场景一：本地编程开发

包括：

- 修改代码。
- 搜索文件。
- 查看 Git 历史。
- 安装依赖。
- 编译项目。
- 执行测试。
- 格式化代码。
- 分析日志。

**优先使用 CLI。**

这些领域已经拥有成熟的命令行生态。

```bash
git diff
rg "error"
npm test
python -m pytest
```

如果 AI 已经能够执行这些命令，通常没有必要为每个命令单独安装 MCP。

### 场景二：GitHub 操作

CLI 和 MCP 都非常合适。

如果你已经安装并登录了 `gh`，需要完成常见操作：

```bash
gh issue list
gh pr list
gh pr view 123
```

直接使用 CLI 就很方便。

如果你希望多个 AI 应用共享 GitHub 接入能力，或者集中管理允许使用的 GitHub 工具，MCP 会比较有吸引力。

### 场景三：数据库

个人开发环境下，使用数据库 CLI 往往非常方便。

例如：

```bash
psql
mysql
sqlite3
```

如果涉及生产数据库，我会倾向于提供经过授权和限制的业务工具。

```text
get_daily_sales
get_customer_summary
get_inventory_status
```

可以通过 MCP 暴露这些能力，并在后端限制数据范围。

尤其涉及客户隐私和敏感业务数据时，应避免给 AI 超出任务需要的数据库权限。

### 场景四：批量文件和数据处理

包括：

- 批量重命名文件。
- 处理几十万个 CSV 数据行。
- 转换视频。
- 批量压缩图片。
- 合并日志。
- 统计代码。

**优先考虑 CLI 和脚本。**

这些任务通常具有明确的执行逻辑，让计算机直接完成计算非常合适。

### 场景五：Notion、飞书、企业知识库等系统

如果这些系统存在成熟的 MCP 接入，并且你主要通过对话使用它们，我会优先考虑 MCP。

因为这类操作往往涉及：

- 用户身份。
- 云端数据。
- 复杂权限。
- 特定业务对象。
- 内容检索。
- 多个应用之间的协作。

标准化接入可以减少每个 AI 应用单独集成的工作量。

### 场景六：浏览器自动化

两种都值得使用。

如果是固定流程、重复测试、自动化回归，可以使用 Playwright 脚本和命令行。

如果是让 AI 自己观察网页、判断下一步点击哪里、探索陌生页面，那么浏览器 MCP 或宿主内置浏览器工具通常很方便。

### 场景七：CI/CD 和定时自动化

例如：

```text
每天凌晨执行备份
每次提交自动运行测试
每周生成统计报表
代码合并后自动部署
```

对于明确、重复、确定性的任务，我会优先选择 CLI、脚本、SDK 和自动化平台。

只在需要语义分析和动态决策的环节引入 AI。

### 场景八：给多个 AI 产品提供自研软件能力

如果你开发了一个企业内部系统，希望 Codex、Cursor 和其他支持 MCP 的应用都能使用它。

**这正是 MCP 非常擅长的场景。**

你可以实现一套 MCP Server，让兼容相应协议和功能的宿主复用。

---

## 十六、为什么已经有 CLI 了，还需要发明 MCP

这是整个问题中最值得深入思考的一点。

假设你有 5 个 AI 应用，想连接 10 个外部业务系统。

如果每个 AI 应用都为每个系统开发一套独立的专用集成，理论上可能需要维护：

```text
5 × 10 = 50 套集成关系
```

使用共同协议后，可以变成：

```text
5 个 AI 应用支持 MCP
+
10 个业务系统提供 MCP Server
=
15 个主要接入实现
```

这是一个简化的架构示例，实际工作仍然需要处理兼容性、授权、业务语义和部署配置。

那么 CLI 难道不能解决这个问题吗？

某种程度上也可以。

因为操作系统已经提供了相对统一的程序执行机制。

但不同 CLI 的命令语法、参数、帮助文档、输出格式和认证方式仍然可能各不相同。

例如：

```bash
git log -n 10
```

```bash
gh pr list --limit 10
```

```bash
docker ps -n 10
```

它们可以表达类似的数量限制，却使用不同的具体规则。

MCP 希望进一步统一工具发现、参数描述、调用和结果传递。

它并不会消除所有业务差异，但可以减少重复的协议适配工作。

---

## 十七、为什么现在又有人主张 CLI 优先

因为 AI Agent 的能力已经发生了变化。

早期的工具调用系统通常需要开发者提前定义：

```text
读取文件工具
写入文件工具
搜索文件工具
创建目录工具
复制文件工具
移动文件工具
```

而一个能够执行代码的 Agent，可以自己编写脚本，组合现有程序完成这些工作。

这带来了几个优势。

### 1. 现有软件生态极其庞大

大量成熟软件早就支持 CLI。

无需等待每一个软件都开发 MCP Server。

### 2. AI 已经掌握大量命令知识

对于 Git、Python、Docker 等常见工具，模型通常已经具备较强的使用能力。

### 3. 可以按需学习

AI 可以在需要时查看：

```bash
tool --help
```

减少提前加载大量无关工具定义的需要。

### 4. 可以执行复杂控制逻辑

例如：

```python
for item in items:
    if item.needs_processing:
        process(item)
```

循环、条件判断、异常处理和数据转换，都可以交给程序。

### 5. 更容易复现

AI 执行过的命令可以保存成脚本。

下一次可以直接运行，无需重新经过大模型决策。

### 6. 适合大规模数据处理

可以将中间结果保存在本地文件或程序内存中，只向模型返回必要结果。

不过，这些优势主要体现在拥有合适执行环境的 Agent 上。

如果一个 AI 应用运行在受限环境中，无法访问你的本地终端、文件和软件，那么远程 MCP 的价值就会更加突出。

---

## 十八、几个常见误区

### 误区一：MCP 是新版 CLI

两者属于不同层面的概念。

CLI 是接口形式，MCP 是通信协议，完全可以同时存在。

### 误区二：MCP 只能给 AI 用

普通程序也可以实现 MCP Client，直接调用 MCP Server，整个过程可以不经过大语言模型。

### 误区三：CLI 只能给人类用

脚本、自动化流水线和 AI 都可以使用 CLI。

### 误区四：CLI 只能输出文本，MCP 才能输出 JSON

大量 CLI 已经支持 JSON。

例如：

```bash
gh pr list --json number,title
```

MCP 工具同样可以只返回普通文本。MCP 的结构化输出 Schema 也是可选的。

### 误区五：MCP 必须联网

本地 MCP Server 可以完全离线运行。

CLI 也可能需要访问互联网，例如 GitHub CLI 和云服务 CLI。

### 误区六：MCP 一定比 CLI 更准确

MCP 的参数定义能够减少部分语法错误，但 AI 仍然可能选错工具、理解错业务含义或者提供错误的数据。

### 误区七：MCP 一定更安全

一个权限过大的 MCP Server 可能比一个严格受限的 CLI 环境更加危险。

### 误区八：CLI 一定更省 Token

如果 AI 反复阅读帮助文档、输出大量日志，CLI 也可能消耗很多 Token。

### 误区九：安装的 MCP 越多，AI 越厉害

过多的工具可能增加工具选择难度、上下文负担、维护成本以及安全风险。

工具的质量、描述、权限和实际用途更加重要。

### 误区十：有了 MCP 就不需要 API

大量 MCP Server 内部仍然依赖原有 API、SDK、数据库或者 CLI。

MCP 并不会自动创造底层软件尚未提供的业务能力。

---

## 十九、如果你是个人开发者，我建议怎么配置

如果是我自己使用 Codex 或其他编程 Agent，我会采用下面的分层方式。

```text
┌─────────────────────────────────────┐
│                AI Agent             │
│       理解需求、规划、检查结果         │
├─────────────────────────────────────┤
│                Skills               │
│       工作方法、项目规范、领域知识     │
├──────────────────┬──────────────────┤
│       CLI        │       MCP        │
│                  │                  │
│  Git             │  企业知识库       │
│  Python          │  设计平台         │
│  npm             │  业务系统         │
│  Docker          │  受限数据库       │
│  ripgrep         │  项目管理平台      │
│  FFmpeg          │  外部数据服务      │
├──────────────────┴──────────────────┤
│          操作系统 / API / SDK        │
└─────────────────────────────────────┘
```

#### 第一层，优先利用已有 CLI

尤其是：

- Git
- GitHub CLI
- Python
- Node.js
- Docker
- ripgrep
- FFmpeg

#### 第二层，针对确有需要的系统接入 MCP

优先考虑：

- AI 无法直接访问的远程服务。
- 没有成熟 CLI 的软件。
- 需要统一认证和权限管理的业务系统。
- 需要多种 AI 应用共享的能力。
- 能提供高质量语义操作的工具。

#### 第三层，使用 Skill 沉淀工作经验

例如，一个代码审查 Skill 可以告诉 Agent：

```text
先通过 Git 获取修改内容。
再执行项目测试。
检查潜在兼容性问题。
通过 GitHub 获取相关 Issue。
最后按照指定格式输出审查报告。
```

Git 操作可以通过 CLI，GitHub 数据可以通过 MCP 获取。

Skill 负责告诉 AI 如何把这些能力组织起来。

#### 第四层，将重复任务固化成脚本

如果同一种任务已经执行了很多次，操作流程也已经稳定，就可以将其保存为脚本，减少重复推理和执行成本。

---

## 二十、最后总结

如果只记住下面五点，就已经抓住了 MCP 和 CLI 的核心区别。

**第一，CLI 提供命令行操作能力，MCP 提供标准化的 AI 工具接入能力。**

**第二，CLI 的核心优势是自由组合、成熟生态、脚本自动化和复杂数据处理。**

**第三，MCP 的核心优势是工具发现、结构化描述、跨应用复用，以及统一接入外部业务系统。**

**第四，Token、速度、安全性都取决于具体实现，没有哪一种技术天然全面占优。**

**第五，CLI 和 MCP 可以长期共存，并且组合起来往往效果更好。**

如果从实际选型角度，我的建议是：

> **本地开发优先 CLI，外部业务系统优先考虑 MCP，复杂计算交给代码，工作方法交给 Skill，理解需求和动态决策交给 Agent。**

这套思路可以充分利用现有软件生态，同时发挥 MCP 在 AI 集成方面的价值。
