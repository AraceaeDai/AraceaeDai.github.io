---
layout: post
title: "从零写一个 Coding Agent（14/14）· 回到开场，修好一条失败的测试"
description: "在临时模块中复现失败、核对真实差异并重跑，最后恢复会话追问修改原因。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-14/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 14 章，共 14 章 · [运行本章代码](#run-example)

现在回到开场那句话。「帮我修好这条失败的测试。」准备一个独立的 Python 练习项目，里面有个 `add` 函数，把 2 和 3 相加时却返回 −1。我们把测试的预期设成 5。先在本地确认它会失败，再把任务交给 Agent，观察它怎样从「失败」一路走到「确实修好」。

## 跟着一次任务走完

Agent 接收任务，读项目说明，找到测试断言和具体实现。第一次读到的证据是实际结果 −1、预期结果 5。接着找到实现里用了减号，提出将它改成加号。你在终端能看到目标和待修改内容，确认后才执行。随后 Agent 请求运行测试，工具返回真实退出码和输出。终端显示的是运行事实，最后的回复引用这些事实，说清修改内容和测试结果。

如果想把后半程也串起来，可以提前准备一份审查 Skill、一个查询测试编号的 MCP 服务和一个用于查看验证计划的插件。让 Agent 按需使用其中合适的能力，然后手动执行 `/compact`，试着继续问「刚才改了哪一行」。最后关掉程序，恢复会话并查阅最近一次测试记录。这样会话、上下文和扩展都在同一个任务里出现，读者可以沿着每一条信息回想它是哪一天做出来的。

```mermaid
flowchart TB
    F["运行测试，记录失败"] --> R["读断言和实现"]
    R --> E["核对并修改文件"]
    E --> T["重新运行测试"]
    T --> S["保存测试结果和文件差异"]
    S --> N{"目标测试通过了吗？"}
    N -->|通过| A["根据证据汇报"]
    N -->|仍然失败| R
```

*图 15 · 用真实文件变化和测试结果验证一次修复*

## 终端在展示什么

终端需要让人看清当前在等模型、等确认、正在运行工具还是已经结束。可以给重要状态加上容易识别的样式，把普通文本输出留给管道和日志。两种显示方式都用同一份运行结果。无确认入口时，遇到需要批准的操作就停下来报告原因。即使终端没有颜色，你也应该看到工具名、失败发生的位置、真实退出码和最终状态。

最后说清任务完成时我们希望看到什么。练习项目留下一处可对照的改动，终端记录一条新的测试结果，让读者有办法验证最终总结。

## 用三份证据验收一次修复

进入最终版本的 go 目录。练习模块放在 testdata/calculator 中，故意保留减号。先单独运行失败用例，再回到主模块跑端到端测试。后者会把练习文件复制到临时目录，因此原始练习仍可重复使用。

~~~sh
cd testdata/calculator
go test -run TestAdd .
cd ../..
go test -count=1 -v -run '^TestRepair$' .
go test -count=1 -v -run '^TestEditAndResume$' .
~~~

第一条测试预期失败，Add(2,3) 实际返回 -1，断言期望 5。下面的脚本模型预先排好动作，但编辑使用的版本必须从刚才读取的结果取得。这样即使模型回复固定，文件是否真的改变、子进程是否真的通过，仍由实际运行决定。

这段代码摘自当天的 [day14_test.go 第 37–61 行](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/day14_test.go#L37-L61)。

~~~go
a := fixture(t)
ctx := context.Background()
argv := encode(Args{"argv": []string{"go", "test", "./..."}})
var steps []Call
if native {
    steps = append(steps, call("fail", "run_command", argv), call("find", "search", encode(Args{"query": "func Add"})))
}
steps = append(steps, call("read", "read_file", encode(Args{"path": "add.go"})), call("edit", "edit_file", ""))
if native {
    steps = append(steps, call("pass", "run_command", argv))
}
i := 0
a.Model = func(_ context.Context, q Request) (Message, error) {
    if i == len(steps) {
        return Message{Role: "assistant", Text: "finished"}, nil
    }
    c := steps[i]
    i++
    if c.ID == "edit" {
        parts := strings.Fields(q.Messages[len(q.Messages)-1].Text)
        if len(parts) < 2 || parts[0] != "version" {
            t.Fatal(parts)
        }
        c.Fn.Arguments = encode(Args{"path": "add.go", "version": parts[1], "old": "a - b", "new": "a + b"})
    }
~~~

### 为什么练习目录里还是减号

`TestRepair` 修改的是副本。核对日志里的首次非零退出码、仅将 a - b 换成 a + b 的差异、同一副本上最后一次退出码 0。只改断言也能让测试变绿，所以三份证据缺一不可。`TestEditAndResume` 可以独立检查真实文件修改和恢复追问，它没有运行测试子进程。最后换成真实模型时，请另复制一份练习目录，从那里启动编译好的 CLI，逐次核对批准内容，并单独记录结果。

## 动手验收

先用固定模型完整走一次定位、编辑和重跑。检查原始失败结果、实际文件差异、最后的测试退出码以及存档。接着复验一个反例，比如在批准前改变文件，观察工具是否要求 Agent 重读。让测试仍然失败则应该继续查，或者如实说明还没解决。最后，在有凭据时把同样的任务交给真实模型。固定模型能告诉我们程序按设计工作，真实模型则展示它能不能根据项目现场选出合适的操作。分别记下两次结果。

下次你再看见一个 Coding Agent 在终端里先搜文件、再改代码、再跑测试，可以停下来认一认这几步。模型负责提出下一步，循环负责发起和记录工具调用，工具返回现场结果，会话给下一次启动留下证据。你也可以拿自己的小项目试试，把同样一条任务交给 Agent，再顺着这些记录一路查到它得出结论的地方。

参考资料：[Pi 的交互与集成方式](https://docs.pi.dev/latest/cli-integration)

## 本次验证范围

- Go 1.25.4 下，Windows 编译和 `go vet ./...` 通过。Windows 应用控制策略阻止运行临时测试程序。改用 Go 的 js/wasm 目标运行，19 项通过，1 项跳过。这些测试只覆盖部分验收场景。
- 固定模型驱动的测试实际编辑了临时文件，恢复会话后仍能查到修改内容。另在独立副本运行练习测试，修改前 `Add(2,3)` 返回 -1，将减法改为加法后通过。
- 跳过的 `TestRepair` 需要由 Agent 启动原生 Go 子进程。在允许执行测试程序的环境中，进入 Go 模块运行 `go test -v -run '^TestRepair$'`，核对首次失败、修改差异和末次退出码。真实模型、MCP 子进程及交互终端的 Ctrl+C 仍待实测。

运行方法见 [Go 版使用说明](https://github.com/AraceaeDai/e-agent/blob/main/go/README.md)，各天的验收场景见[分日规格](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/README.md)。

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-14 0f25934be177
cd ../e-agent-day-14/go
go test -count=1 -v -run '^TestRepair$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go/day14_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/0f25934be1772e77dbcd2e03d25b9931189ceb2b/go)

> Go 实现见提交 [`0f25934be177`](https://github.com/AraceaeDai/e-agent/commit/0f25934be1772e77dbcd2e03d25b9931189ceb2b)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-14.md)。

---

[第 13 章 · 想定制你的 Agent？试试插件](/posts/coding-agent-14-days/day-13/) · [系列目录](/posts/coding-agent-14-days/)
