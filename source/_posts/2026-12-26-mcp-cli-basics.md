---
title: "MCP 和 CLI 入门（1/2）· 用两种方式查 GitHub PR"
date: 2026-12-26 14:00:00
description: "用 GitHub CLI 和 Codex 各查一次开放的 PR，读懂命令参数、MCP 工具定义和调用记录，找出配置成功却查不到数据的原因。"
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

MCP 和 CLI · 入门篇 · [进阶篇：远端 Agent 的安全边界与选型](/posts/mcp-cli/selection/)

在终端里启动 Codex，让它“用 GitHub MCP 查一下开放的 PR”。这里已经同时用到了 CLI 和 MCP。那怎么判断 Codex 最后走的是哪条路？

做一次对照实验。我们查 GitHub CLI 自己的公开仓库 `cli/cli`，取最多 5 个仍然开放的合并请求（Pull Request，简称 PR），只看编号、标题和链接。先手动运行一条命令，再让 Codex 调用一个只读工具。最后，用执行记录核对两次查询。

<!-- more -->

## 先认清谁在调用谁

**CLI（Command Line Interface，命令行接口）** 让人或程序用命令和参数操作软件。PowerShell、Bash 负责解释命令，`gh` 是接收这些参数的 GitHub 命令行程序。即使没有 AI，下面的第一条路径也能跑通。

**MCP（Model Context Protocol，模型上下文协议）** 约定应用怎样发现和调用外部工具、读取资源、获取提示模板。Codex 在这里充当宿主（Host），宿主里的 MCP 客户端（Client）负责发消息，GitHub 的 MCP 服务端（Server）负责提供工具。

```mermaid
flowchart TD
    U["查 5 个开放的 PR"] --> A["终端里的你或命令执行器"]
    U --> B["Codex 宿主中的 MCP 客户端"]
    A -->|"命令与参数"| C["gh 进程"]
    B -->|"tools/call"| D["GitHub MCP Server"]
    C --> G["GitHub API"]
    D --> G
```

图中画的是两条常见路径。Codex 也可以启动 `gh`，MCP Server 内部也可以调用 CLI。判断一条路径时，先指出你在观察哪两个组件之间的交互。

## 第一次查询，直接运行 gh

### 1. 检查安装和登录状态

按 [GitHub CLI 安装说明](https://cli.github.com/) 安装 `gh`，重新打开终端后执行下面两行。本文的单行命令可以在 PowerShell 或 Bash 里运行，涉及环境变量的示例会单独标出。

```sh
gh --version
gh auth status --hostname github.com
```

能看到版本号，说明当前终端找得到程序。若尚未登录，在自己信任的电脑上执行 `gh auth login --hostname github.com --web`，按提示完成浏览器登录。已经登录就检查当前账号，尤其要留意工作账号和个人账号是否切换正确。

### 2. 从帮助里找出四个参数

```sh
gh pr list --help
```

把 `gh pr list` 从左到右读一遍。用 GitHub 的程序 `gh`，操作合并请求 `pr`，执行列举操作 `list`。下面这四个选项就足够完成任务。

| 要回答的问题 | 命令选项 | 为什么这里要写 |
| --- | --- | --- |
| 查哪个仓库？ | `--repo cli/cli` | 显式指定所有者和仓库名，在空目录也能查 |
| 什么状态？ | `--state open` | 只看仍开放的 PR，可能包含草稿 |
| 取多少条？ | `--limit 5` | 设定返回上限，匹配项不足时会更少 |
| 每条要什么？ | `--json number,title,url` | 选择字段，方便脚本继续处理 |

```sh
gh pr list --repo cli/cli --state open --limit 5 --json number,title,url
```

结果是一个 JSON 数组。下面用虚构仓库展示单条记录的形状，实际编号和标题会随时间变化。

```json
[
  {
    "number": 42,
    "title": "修正文档里的拼写",
    "url": "https://github.com/example/demo/pull/42"
  }
]
```

去掉 `--json number,title,url` 再执行一次，观察终端里的表格。**同一个 CLI 可以同时照顾人和程序。** 写脚本时优先选择文档承诺的字段，按屏幕列宽截取标题很容易出错。

### 3. 让程序先处理结果

现在把问题改成“这次取回了几条？” `gh` 自带 `--jq` 过滤能力，可以直接处理 JSON。

```sh
gh pr list --repo cli/cli --state open --limit 5 --json number --jq 'length'
```

结果若为 `5`，只能说明这一批有 5 条。仓库里可能还有几百条。若要统计全部开放的 PR，得换用能返回总数的查询，或正确处理分页。

程序通常把结果写到标准输出（stdout），把诊断信息写到标准错误（stderr），再用退出码报告状态。对 `gh` 来说，成功通常是 `0`，需要登录通常是 `4`。PowerShell 里紧接着查看 `$LASTEXITCODE`，Bash 里用 `echo $?`。空数组加退出码 0 和登录失败需要完全不同的处理。

命令细节见 [gh pr list](https://cli.github.com/manual/gh_pr_list)、[输出过滤](https://cli.github.com/manual/gh_help_formatting) 和 [gh 退出码](https://cli.github.com/manual/gh_help_exit-codes)。

## 第二次查询，让 Codex 调 GitHub MCP

这次保留完全相同的查询目标，只换调用方式。下面演示 Codex CLI 接入 GitHub 托管的远程 MCP，限制为只读的 PR 工具集。已有可用连接的读者可以跳到第 3 步，并把提示里的服务名换成自己的。

### 1. 检查客户端，准备只读凭证

```sh
codex --version
codex mcp add --help
codex mcp list
```

确认当前版本支持 `--url` 和 `--bearer-token-env-var`，并检查 `gh-pr-read` 这个示例名有没有被占用。已存在同名服务时请换一个名字，后续命令也要同步修改。

这条路径使用 GitHub 个人访问令牌（PAT）。`gh auth login` 登录成功，只能证明前一条路径已配置好。Codex 要从指定的环境变量读取自己的凭证。

按 [GitHub 的令牌管理说明](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens) 创建短期、细粒度令牌。查公开仓库先用公开资源的只读访问。查私有仓库时仅选择目标仓库，按需授予 Pull requests 读取权限，并遵循组织审批规则。

在可信的本机终端里选择下面一种方式输入令牌。输入时内容会隐藏，命令历史里只保留读取命令。不要把令牌粘贴到对话、脚本、仓库或截图里。

**PowerShell 7.1 及以上**

```powershell
$env:GITHUB_PAT_TOKEN = Read-Host "GitHub PAT" -MaskInput
```

**Bash**

```bash
read -rs -p 'GitHub PAT: ' GITHUB_PAT_TOKEN
echo
export GITHUB_PAT_TOKEN
```

隐藏输入只能避免屏幕回显。当前终端启动的子进程仍可能继承这个变量。请用单独的可信会话完成实验，期间不要在这里运行陌生项目的安装、构建或测试脚本。

### 2. 注册只读服务

在刚才的终端里执行下面的命令。第一行会写入 Codex 的 MCP 配置，最后一个参数是变量名。

```sh
codex mcp add gh-pr-read --url https://api.githubcopilot.com/mcp/x/pull_requests/readonly --bearer-token-env-var GITHUB_PAT_TOKEN
codex mcp get gh-pr-read
codex mcp list
```

检查地址结尾是否为 `/x/pull_requests/readonly`，认证变量名是否为 `GITHUB_PAT_TOKEN`。前者限定这条服务入口暴露的工具，后者对应凭证本身。两层限制都值得保留。

`list` 里出现服务名，说明配置已经登记。接下来还要验证网络、认证和实际读取权限。参见 [Codex 的 MCP 配置](https://developers.openai.com/codex/mcp/)、[GitHub 的 Codex 接入指南](https://github.com/github/github-mcp-server/blob/main/docs/installation-guides/install-codex.md)和[只读工具集路径](https://github.com/github/github-mcp-server/blob/main/docs/remote-server.md)。

### 3. 让 Agent 执行一次可核对的查询

从同一终端运行 `codex`，在新会话里输入下面这段话。

> 只使用 gh-pr-read 的 list_pull_requests 工具，查询 cli/cli 仓库中状态为 open 的 PR。取第 1 页，每页 5 条，只展示编号、标题、链接。不要运行终端命令或改用网页。若工具不可用，请说明失败发生在哪一步。

展开工具调用记录，查看服务名、工具名、参数和返回状态。限定调用路径是为了做对照实验。日常使用时可以让 Agent 自己选择。

客户端通过 `tools/list` 发现工具，读到名称、说明和输入结构（`inputSchema`），再用 `tools/call` 调用。下面截取调用参数，省略外层 JSON-RPC 消息和版本元数据。读者无须把这段 JSON 输入终端。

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

对照第一次命令，有两个容易漏掉的差异。

- `--limit 5` 限制 CLI 返回总量。这里的 `perPage: 5` 设置单页大小，继续翻页还能获得更多结果。
- `--json number,title,url` 控制 CLI 的输出字段。“只展示三列”约束的是 Agent 的最终回答。MCP 工具可能已经返回了更多字段，检查工具结果才能知道模型前面处理了多少数据。

两边的状态、仓库、数量上限和链接格式都要符合目标。若编号不同，检查排序、分页和两次查询之间新增或关闭的 PR。能看到一张漂亮的表格，仍需查看调用记录才能确认走了哪条路径。

### 4. 结束实验

退出 Codex。若只为本次实验添加了服务，执行 `codex mcp remove gh-pr-read`。准备继续使用时可以保留配置，下次启动前仍需安全提供凭证。

PowerShell 用 `Remove-Item Env:GITHUB_PAT_TOKEN` 清理当前会话的变量，Bash 用 `unset GITHUB_PAT_TOKEN`。临时令牌用完后到 GitHub 的令牌管理页撤销。移除客户端配置、清理会话变量、撤销服务端凭证是三个独立动作。

## 配好了却没查到，先看哪一步

| 现象 | 先检查什么 |
| --- | --- |
| 终端找不到 `gh` | 在实际执行命令的机器上检查安装和 PATH，新开终端重试 |
| `gh` 能查，MCP 报未认证 | 检查启动 Codex 的进程能否读取指定变量，只验证是否存在，避免打印值 |
| 能看到服务，看不到工具 | 查连接状态、服务地址、工具集、宿主过滤和组织策略 |
| 看到工具却无权访问仓库 | 对照登录账号、令牌的资源范围、有效期和组织审批状态 |
| 返回成功却只有空列表 | 先核对仓库和筛选条件，再判断是否确实没有匹配结果 |
| 本机能用，远端任务找不到 | 分别检查远端的程序、配置、凭证和网络，远端通常有独立的执行环境 |

## 再往下一层，哪些东西可以互换

MCP 使用 JSON-RPC 2.0 传递消息。常见的本地方式是 `stdio`，由客户端启动子进程，通过标准输入输出交换协议消息。本文用的是 Streamable HTTP，客户端把请求发到远端地址。用命令启动了一个 MCP Server，启动后双方仍按 MCP 交换消息。

工具（Tools）之外，服务还可以提供资源（Resources，例如可读取的仓库说明）和提示模板（Prompts，例如代码审查模板）。客户端和服务端支持哪些功能要分别确认。模型通过函数调用表达“我想用哪个工具”，宿主再决定执行命令、调用 MCP，还是直接使用 SDK。Skill 可以把“先查开放的 PR，再核对检查结果”这类工作步骤保存下来。

如果想自己写一个客户端，可以接着读[从零写一个 Coding Agent · 第 7 章](/posts/coding-agent/ch-07/)以及 [MCP 架构](https://modelcontextprotocol.io/docs/learn/architecture)、[工具](https://modelcontextprotocol.io/specification/latest/server/tools)和[传输方式](https://modelcontextprotocol.io/specification/latest/basic/transports)。

下一步把任务搬到云端。假设 Agent 还要拉取陌生贡献者的代码、运行测试，并把结果发回 GitHub。**哪一个进程能拿到发评论的凭证？** [进阶篇](/posts/mcp-cli/selection/)从这个问题开始。
