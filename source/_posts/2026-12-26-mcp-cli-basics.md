---
title: "一次讲清楚 MCP 和 CLI（上）· 它们是什么，怎么用？"
date: 2026-12-26 14:00:00
description: "假设你是老板，AI 是你的助理。给它一本命令手册，和给它一份能直接调用的功能清单，有什么区别？从查员工讲到用 Codex 查 GitHub。"
categories:
  - MCP 和 CLI
tags:
  - MCP
  - CLI
  - Coding Agent
  - GitHub
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/mcp-cli/basics/
---

如果你最近在用 Codex、Claude Code、Cursor 等 AI 编程工具，可能经常看到两种观点。

- 有人认为 MCP 是 AI 时代的标准接口，以后所有软件都应该支持 MCP。
- 有人认为 CLI 已经足够好用，MCP 浪费 Token，还增加了不必要的复杂度。

这两种观点都有一定道理。但要理解它们，需要先弄清楚 MCP 和 CLI 分别解决了什么问题。

**CLI 是一种操作软件的方式，MCP 是一种让 AI 应用连接外部工具和数据的标准协议。**

它们有大量功能重叠，也可以相互组合。

<!-- more -->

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

助理需要知道有哪些命令、每个命令是什么意思、参数应该怎么写、如何组合多个命令，以及如何理解执行结果。

如果助理不懂，可以查看帮助。

```bash
company --help
company employee --help
company report export --help
```

这就是 CLI 的基本思路。

### 2. MCP —— 给助理一份统一格式的功能清单

还是刚才那套公司系统。现在它提供了一份机器能够理解的功能说明。

| 功能名称 | 功能描述 | 需要提供的参数 |
| --- | --- | --- |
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

明天公司又买了一套财务软件。只要它也支持 MCP，AI 应用就可以用同样的方式问它“你有哪些功能？每个功能需要提供什么参数？”

至于财务软件里到底有哪些功能，当然和员工系统不一样。

上面是个假设的例子。你可以先记住一句话。

> **CLI 让软件可以通过命令被操作，MCP 让软件的能力可以被 AI 应用以统一的方式发现和调用。**

## 二、MCP 和 CLI 分别是什么

### 2.1 CLI 是什么

CLI 全称是 **Command Line Interface**，即命令行接口。

它已经存在几十年了，远早于大语言模型。你平时使用的这些工具都提供了 CLI。

| CLI 工具 | 用途 |
| --- | --- |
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

例如，平时你在终端里输入下面这些命令，就是在用 Git 的 CLI。

```bash
git status
git log -5
git diff
git branch
```

很多 CLI 命令都可以拆成“程序名称 + 子命令 + 参数和选项”。

以 GitHub CLI 为例。

```bash
gh pr list --state open --limit 10
```

| 部分 | 含义 |
| --- | --- |
| `gh` | GitHub CLI 程序 |
| `pr` | 操作 Pull Request，也就是代码合并请求 |
| `list` | 获取列表 |
| `--state open` | 只获取开放状态的 PR |
| `--limit 10` | 最多返回 10 条 |

人类可以使用 CLI，脚本可以使用 CLI，AI 同样可以使用 CLI。

这也是为什么 CLI 在 AI Agent 时代重新受到重视。

### 2.2 MCP 是什么

MCP 全称是 **Model Context Protocol**，即模型上下文协议。

例如，你希望 AI 能够读取 GitHub 仓库、查询数据库、搜索企业知识库、操作浏览器、读取 Figma 设计稿，还能查询公司的订单系统。

这些系统原本可能有完全不同的接口和调用方式。MCP 为它们提供了一套共同的通信规则。

```mermaid
flowchart TD
    subgraph Host["MCP Host · 例如 Codex"]
        A["MCP Client A"]
        B["MCP Client B"]
    end
    A -->|MCP| C["GitHub MCP Server"]
    B -->|MCP| D["数据库 MCP Server"]
    C --> E["GitHub"]
    D --> F["数据库"]
```

| 角色 | 含义 | 负责什么 |
| --- | --- | --- |
| Host | 宿主应用 | 管理 AI、上下文、权限和工具调用 |
| Client | MCP 客户端 | 负责与对应的 MCP Server 通信 |
| Server | MCP 服务端 | 提供工具、资源和提示模板 |

MCP Server 这个名字很容易让人误解。

**它完全可以是运行在你电脑上的一个普通程序，不一定需要部署到云服务器。**

详细定义可以查看 [MCP 官方架构文档](https://modelcontextprotocol.io/docs/learn/architecture)。

## 三、用同一个真实任务，看两者到底怎么工作

假设你对 Codex 说：

> 帮我查询 GitHub 上 cli/cli 仓库中 5 个处于开放状态的 PR。

这里的 `cli/cli` 是 GitHub CLI 自己的公开仓库。前一个 `cli` 是组织名，后一个是仓库名。

### 3.1 使用 CLI

AI 首先决定使用 GitHub CLI。如果不确定命令语法，可以执行：

```bash
gh pr list --help
```

然后生成命令：

```bash
gh pr list --repo cli/cli --state open --limit 5
```

如果你也想试一下，先[安装 GitHub CLI](https://cli.github.com/)，用 `gh auth status` 看看是否已经登录。还没登录的话，运行 `gh auth login`，按提示操作即可。

如果希望得到更方便程序处理的数据，还可以指定 JSON 输出。

```bash
gh pr list --repo cli/cli --state open --limit 5 --json number,title,url
```

这次你只会拿到每条 PR 的编号、标题和链接。去掉最后的 `--json number,title,url` 再试一次，看看两次输出有什么区别。

所以，**CLI 完全可以输出 JSON。** 如果有人跟你说“CLI 只能返回一堆给人看的文字，MCP 才能返回结构化数据”，你现在就有一个现成的反例了。

命令和参数可以在 [GitHub CLI 官方文档](https://cli.github.com/manual/gh_pr_list) 中查到。

### 3.2 使用 MCP

如果 Codex 已经连接了 GitHub MCP Server，你直接告诉它：

> 用 GitHub MCP 帮我查一下 cli/cli 仓库里处于开放状态的 PR，取前 5 条，只给我编号、标题和链接。

那 AI 是怎么知道 GitHub MCP 里有一个“查询 PR”的功能的？

还记得前面给助理的那份功能清单吗？MCP 定义了一个列出工具的方法，叫 `tools/list`。

GitHub MCP Server 会提供类似下面的工具描述。这里省略了部分字段。

```json
{
  "name": "list_pull_requests",
  "description": "列出仓库中的 Pull Requests",
  "inputSchema": {
    "type": "object",
    "properties": {
      "owner": { "type": "string" },
      "repo": { "type": "string" },
      "state": { "type": "string" },
      "perPage": { "type": "number" }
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
    "page": 1,
    "perPage": 5
  }
}
```

MCP 客户端通过 `tools/call` 发起调用。

**作为用户，你不用手写这些 JSON。** 上面展示的是你说完那句话之后，AI 应用和工具之间发生的事情。

这里还有个小区别。`--limit 5` 表示最多取 5 条，`perPage: 5` 表示每页 5 条。你让 AI 继续翻到第 2 页，它就能再取一批。

工具名称和参数可以查看 [GitHub 官方 MCP Server](https://github.com/github/github-mcp-server)，调用过程可以查看 [MCP Tools 规范](https://modelcontextprotocol.io/specification/latest/server/tools)。

### 3.3 最值得注意的地方

两个调用过程有相同的起点，也可以有相同的终点。

```mermaid
flowchart TD
    U["你想查看 5 个 PR"] --> A["AI 理解需求"]
    A --> B["命令执行器"]
    A --> C["MCP Client"]
    B -->|"gh pr list"| D["GitHub CLI"]
    C -->|"list_pull_requests"| E["GitHub MCP Server"]
    D --> F["GitHub API"]
    E --> F
    F --> G["AI 整理结果，回答你"]
```

所以你会发现，**很多时候，CLI 和 MCP 操作的是同一套底层业务系统，只是入口不同。**

如果你想知道 Codex 这一次到底用了哪种方式，展开工具调用记录。看到它执行了 `gh pr list`，就知道它用了 CLI。看到它调用 GitHub MCP 的 `list_pull_requests`，就知道它走了 MCP。只看最终那张表格，你可能完全看不出来。

## 四、从底层技术原理理解区别

这一部分稍微深入一些。

### 4.1 CLI 底层靠什么通信

以一条普通命令为例。

```bash
git status
```

操作系统启动 Git 程序，程序通过下面几种方式与外界交互。

```text
                命令行参数
                    ↓
标准输入 stdin →  程序  → 标准输出 stdout
                    ├──→ 标准错误 stderr
                    └──→ 退出码 exit code
```

- `stdin` 可以接收输入数据。
- `stdout` 用于输出主要结果。
- `stderr` 通常用于错误信息和诊断信息。
- 退出码用于表示执行状态。

比如你写了一个脚本，让它每天查询一次 PR。如果今天一条 PR 都没有，和今天 GitHub 登录失效了，都可能让你看不到 PR 列表。

脚本怎么区分这两种情况？

看[退出码](https://cli.github.com/manual/gh_help_exit-codes)。对 `gh` 来说，查询成功通常返回 `0`，需要登录通常返回 `4`。前者可以正常生成一份空报表，后者应该提醒你检查登录状态。

### 4.2 MCP 底层靠什么通信

MCP 使用 JSON-RPC 2.0 形式的消息进行通信。以一个查询天气的工具为例，简化后的消息可能长这样。这里省略了版本相关的协议元数据。

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "get_weather",
    "arguments": { "city": "上海" }
  }
}
```

服务端返回一条对应的消息，例如：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "content": [
      { "type": "text", "text": "上海，晴，25℃" }
    ]
  }
}
```

至于这些消息怎么传过去，常见的方式有两种。

**第一种是 stdio，本地进程通信。** 比如 Codex 在你电脑上启动一个程序 `node server.js`，然后通过这个程序的标准输入和标准输出收发消息。只要工具本身不需要联网，就可以完全离线使用。

**第二种是 Streamable HTTP，网络通信。** 比如公司把 MCP Server 部署在自己的服务器上。你和同事的 AI 应用都通过 HTTPS 连接它，各自使用自己的账号。

### 4.3 等等，CLI 和本地 MCP 都用了标准输入输出？

对。这也是很多人第一次理解 MCP 时容易卡住的地方。

假设同一个天气程序提供两种用法。你平时在终端里输入：

```bash
weather --city 上海
```

另一次，AI 应用先启动了这个天气程序，接着往程序的标准输入里发送刚才那条 `tools/call` 消息。

前者的命令语法由天气程序自己定义。后者的工具发现、调用、参数描述和结果传递有一套大家都遵守的规则。

**传输通道可以相同，通信规则依然可以完全不同。** 详见 [MCP 官方传输规范](https://modelcontextprotocol.io/specification/latest/basic/transports)。

## 五、MCP 真正多提供了哪些能力

如果 MCP 仅仅是把命令行换成 JSON，那么它的价值确实非常有限。

### 5.1 工具发现

假设你安装了一个完全陌生的公司内部 CLI，叫 `mycompany`。

AI 可能需要依次执行：

```bash
mycompany --help
mycompany order --help
mycompany order search --help
```

才能知道如何搜索订单。

MCP 提供了标准化的工具发现机制。客户端可以通过 `tools/list` 获取工具名称、用途、可用参数、必填项和参数约束。

对于 Git 这种 AI 已经很熟悉的工具，你可能感觉不到多大区别。但对于你们公司昨天刚上线、AI 从来没见过的订单系统，这就很有用了。

### 5.2 参数结构化（Schema）

例如，一个查询订单的 CLI 可能长这样。

```bash
order search --status paid --limit 10
```

AI 需要知道 `--status` 允许哪些值，`--limit` 能填多大的数字。MCP 可以明确地描述这些限制。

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

就算你不熟悉 JSON，也能看出来，订单状态只能在三个值里选，一次能取 1 到 100 条。

CLI 同样可以实现严格的参数校验。MCP 的优势在于，这些约束可以通过协议统一提供给调用者。

### 5.3 MCP 不只有 Tools

MCP 服务端可以提供三类主要能力。

| 能力 | 通俗理解 | 订单系统里的例子 |
| --- | --- | --- |
| Tools，工具 | 可以调用的函数 | 查询订单、导出报表 |
| Resources，资源 | 可以读取的资料 | 订单表结构、退款规则 |
| Prompts，提示模板 | 可以重复使用的工作步骤和提示词 | 按公司要求生成销售周报 |

具体有哪些能力可用，取决于客户端和服务端的实现。详见 [MCP 官方协议规范](https://modelcontextprotocol.io/specification/latest)。

## 六、MCP、CLI、API、SDK、Function Calling、Skill 到底是什么关系

这几个概念非常容易混淆，放在一起就好理解了。

假设你有一个公司的订单管理系统，现在想查询 12345 号订单。

| 方式 | 你会怎么做 |
| --- | --- |
| GUI，图形界面 | 打开网页，点击“订单管理”，输入编号，点击“查询” |
| CLI，命令行接口 | 在终端输入 `order get --id 12345` |
| API，应用程序接口 | 程序向服务器发送请求，例如 `GET /api/orders/12345` |
| SDK，软件开发工具包 | 在代码中调用 `client.orders.get(12345)` |
| Function Calling，模型工具调用 | 模型表达“我要调用 `get_order`，参数是 `12345`” |
| MCP，模型上下文协议 | AI 应用按统一规则找到订单工具、发出调用、获取结果 |
| Skill，技能 | 告诉 AI 查完订单后，还要按哪些规则检查、分析和生成报告 |

再加上一个 **Agent**，它负责理解你的目标、制定计划、选择工具并检查结果。

这些概念可以在同一个系统里同时存在。举个例子，你对 AI 说“帮我看看这笔订单为什么还没退款”。

Skill 里写着先查订单，再查支付记录。模型通过 Function Calling 选择查询工具。AI 应用通过 MCP 找到订单服务。服务端内部用 SDK 调用了公司的订单 API。最后 Agent 把两份结果放在一起，告诉你退款卡在哪一步。

## 七、结合 Codex，看看你平时实际在用什么

这里有一个很容易绕晕的地方。

**Codex CLI 本身是一个 CLI，同时它又可以是一个 MCP Host，还可以调用其他 CLI。**

例如你在终端中输入：

```bash
codex
```

你通过 CLI 的方式使用 Codex。

然后对 Codex 说：

> 帮我分析当前项目的代码质量，再看看 GitHub 上有哪些没有解决的问题。

Codex 可以用 `git` 查看修改，用 `rg` 搜索代码，用 `npm test` 运行测试，再通过 GitHub MCP 查询 Issue。

甚至连管理 MCP 这件事，都能通过 CLI 完成。

```bash
codex mcp list
codex mcp --help
```

第一条查看当前配置的 MCP Server，第二条查看 MCP 管理命令。

<details>
<summary>想亲手试一次？展开查看 Codex 怎么接入只读的 GitHub MCP</summary>

下面以 [GitHub 官方托管服务](https://github.com/github/github-mcp-server/blob/main/docs/remote-server.md)为例，使用只读的 PR 工具集。已经有可用连接的话，直接用已有连接就行。

1. 运行 `codex mcp add --help`，确认支持 `--url` 和 `--bearer-token-env-var`。用 `codex mcp list` 检查示例名称 `gh-pr-read` 是否空闲。
2. 按 [GitHub 的说明](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)准备短期、细粒度个人访问令牌。查询公开仓库，先用公开资源只读权限即可。`gh` 已经登录，Codex 的这个连接仍需要单独配置凭证。
3. 在可信终端中输入令牌。PowerShell 7.1 及以上可用 `$env:GITHUB_PAT_TOKEN = Read-Host "GitHub PAT" -MaskInput`。Bash 可用 `read -rs GITHUB_PAT_TOKEN`，输入完成后执行 `export GITHUB_PAT_TOKEN`。不要把令牌粘贴到聊天或代码里。子进程可能继承这个变量，实验期间别在该会话里运行陌生项目。
4. 在同一个终端执行下面三行。第一行会添加服务配置，命令末尾写的是环境变量名。

```sh
codex mcp add gh-pr-read --url https://api.githubcopilot.com/mcp/x/pull_requests/readonly --bearer-token-env-var GITHUB_PAT_TOKEN
codex mcp get gh-pr-read
codex
```

在新会话里说“请只用 gh-pr-read 的 list_pull_requests 查 cli/cli 仓库中 5 个开放的 PR”。看到服务名说明配置已经登记，实际查到数据才能确认连接和权限正常。

退出后，如果这个连接只用于本次实验，可以运行 `codex mcp remove gh-pr-read`。PowerShell 用 `Remove-Item Env:GITHUB_PAT_TOKEN` 清理变量，Bash 用 `unset GITHUB_PAT_TOKEN`。最后到 GitHub 撤销临时令牌。

参考 [Codex MCP 文档](https://developers.openai.com/codex/mcp/)和 [GitHub 的 Codex 接入指南](https://github.com/github/github-mcp-server/blob/main/docs/installation-guides/install-codex.md)。

</details>

现在你可能已经想到一个问题了。

**既然 AI 自己就会用 Git、Python、Docker，还会写脚本，那我到底为什么要装 MCP？**

[下篇继续聊这个问题。顺便算算 Token，看看把 Agent 放到远端之后，哪些事情会发生变化。](/posts/mcp-cli/selection/)
