---
layout: post
title: "从零写一个 Coding Agent（13/14）· 想定制你的 Agent？试试插件"
description: "从 /test-plan 看插件如何注册命令、收紧授权，并在观察回调失败时保留真实结果。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-13/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 13 章，共 14 章 · [运行本章代码](#run-example)

你可能想在终端多一个 `/test-plan` 命令，把当前任务建议的验证步骤列出来。同事可能想多一个工具，用来查某类项目的固定信息。两个人用同一个 Agent，也可以各自加上需要的东西。插件就是一段由宿主加载的代码，通过约定的接口增加命令、工具或观察执行过程。

## 给插件能用的接口

想给程序多一个命令，最先想到的办法往往是去改主循环。我们把命令和工具的注册开放成接口。写一个插件时，可以说「新增名字叫 `test-plan` 的命令，执行时返回验证建议」。宿主确认接口版本和名字可用，再把它放进命令表。请求同名的内置命令时，注册阶段应当报冲突，避免改变旧行为。Pi 的扩展也能通过接口注册工具、命令和事件处理器。我们的插件先做这几个容易观察的动作。

插件也可以在工具执行前后收到通知。执行前可以拒绝某个不合适的操作，但批准仍由宿主负责。执行后适合格式化记录或统计次数，观察函数报错时，实际执行的结果仍然按原样保存。这样，显示或记录上的附加功能出问题，用户还能知道文件已经写入，测试究竟有没有跑。

```mermaid
flowchart TB
    C["显式启用本地插件"] --> H["宿主加载插件"]
    H --> V["检查接口版本和注册冲突"]
    V --> T["注册工具与命令"]
    V --> L["接入工具执行前后的回调"]
```

*图 14 · 本地插件如何向宿主注册功能*

## 让 Agent 先帮你写一份

可以直接把自己的需求交给 Agent，例如「参考现有接口，给我写一个只显示测试计划的 `/test-plan` 插件」。它生成一份文件，先查看它注册了什么，加载时会不会读写文件、启动进程或访问网络，再在练习目录启用。插件和宿主运行在同一个进程时，可以使用宿主代码具备的能力，因此只加载信任的本地文件。就算它由 Agent 生成，检查和是否启用仍掌握在你手里。课上先用一个没有外部副作用的示例，方便看清注册流程。

如果一项需求只需要提醒模型「先看测试，再写说明」，写成 Skill 就能派上用场。如果你想新增一个用户能主动触发的终端命令，插件接口更合适。例如 `/test-plan` 可以先返回当前项目的测试建议，点开建议后再由用户选择要不要运行。把第一版插件做小一点，也方便你看懂 Agent 写的每一段代码。

## 一个插件注册失败，原命令还能用吗

先不启用插件，输入 `/test`-plan，程序应提示未知命令。退出后在 Go 模块目录用下面的 PowerShell 命令重新启动，再输入 `/help` 和 `/test`-plan。这个例子只返回测试计划，不会运行测试。

~~~powershell
$env:EAGENT_PLUGIN = "test-plan"
go run ./cmd/eagent
# 退出后撤销当前 PowerShell 会话里的设置
Remove-Item Env:EAGENT_PLUGIN
~~~

试着在同一个插件里同时注册一个新工具和已经存在的 `/help`。即使命令冲突发生在检查的最后一步，新工具也不该出现在目录。下面的实现先检查命令，再把工具加到注册表副本，全部成功后才切换。

这段代码摘自当天的 [plugin.go 第 23–49 行](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/plugin.go#L23-L49)。

~~~go
func (a *Agent) Enable(p Plugin) error {
    names := map[string]bool{}
    for _, n := range strings.Fields(builtins) {
        names[n] = true
    }
    for _, old := range a.plugins {
        for n := range old.Commands {
            names[n] = true
        }
    }
    for n, f := range p.Commands {
        if names[n] || f == nil || !strings.HasPrefix(n, "/") || strings.ContainsAny(n, " \t\n") {
            return errors.New("invalid or duplicate command " + n)
        }
    }
    next := maps.Clone(a.Tools)
    for n, t := range p.Tools {
        t.Risk = true
        if e := next.Add(n, t); e != nil {
            return e
        }
    }
    p.Commands = maps.Clone(p.Commands)
    a.Tools = next
    a.plugins = append(a.plugins, p)
    return nil
}
~~~

### 观察回调报错时，以哪份结果为准

让测试命令返回退出码 1，再让 `After` 回调返回“写日志失败”。终端应能看到两个问题，模型收到的工具结果仍然包含退出码 1。修复日志不会让测试通过。这里的插件随 Go 程序编译，回调接口限制了正常扩展方式，无法隔离不可信的本机代码。只启用你信任的插件。

## 动手验收

准备一个独立的小插件，注册一个返回文字的新命令。跳过配置启动时，终端应该找不到该命令。显式启用后，执行它应看到约定输出。再试着让插件注册重复名字，确认注册失败且旧命令仍然可用。最后让观察函数报告错误，查看之前的真实工具结果有没有被改写。通过这几项，就能区分插件加载、注册成功、执行成功这三种状态。

参考资料：[Pi Extensions 文档](https://docs.pi.dev/latest/extensions)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-13 e9ad9a735b37
cd ../e-agent-day-13/go
go test -count=1 -v -run '^TestPlugin$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go/day13_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f/go)

> Go 实现见提交 [`e9ad9a735b37`](https://github.com/AraceaeDai/e-agent/commit/e9ad9a735b37bd16c6e83a1ab53ca0a95d34c46f)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-13.md)。

---

[第 12 章 · 对话又太长了，这次让 Agent 自己压缩](/posts/coding-agent-14-days/day-12/) · [系列目录](/posts/coding-agent-14-days/) · [第 14 章 · 回到开场，修好一条失败的测试](/posts/coding-agent-14-days/day-14/)
