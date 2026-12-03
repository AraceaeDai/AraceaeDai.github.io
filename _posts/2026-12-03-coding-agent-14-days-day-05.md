---
layout: post
title: "从零写一个 Coding Agent（5/14）· 给 Agent 配上工具"
description: "沿着文件版本、精确匹配和写入前复查，复现一次不会覆盖他人修改的编辑冲突。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-05/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 5 章，共 14 章 · [运行本章代码](#run-example)

为了修好一条测试，我们平时会做几件小事。先找文件、查文字，接着读几行代码，确认该改哪一处，最后跑测试。今天我们就把这些动作各自做成工具。这样 Agent 以后读了一行报错，能用搜索把它变成一个具体位置，再用读取工具查看附近代码。

## 让模型看到足够多的信息

搜索工具适合先缩小范围，结果里给出相对路径和行号。读取工具再返回指定行段，顺手带上文件版本。比如在测试里搜到 `add` 的调用后，先读测试的断言，再读实现中 `add` 那几行。一个大目录可能有很多匹配，工具把结果限制在一批，在返回结果里标记还有内容。下次可以换更准确的关键字或把搜索范围缩小。

新建和编辑也适合分成两个动作。新建只在目标不存在时写入。编辑要让程序先知道你看的是哪一版文件，再描述改动前后的内容。如果旧内容找不到、同时有两处匹配，或者文件版本变了，先停下来让 Agent 重读。假设另一个人把 `calculator.py` 的加法修好了，随后留下第二个类似的函数。此时按旧位置盲目替换，可能把正确代码改坏。检查版本和唯一匹配能让这种误改在写入前露出来。

```mermaid
flowchart LR
    S["搜索：定位文件和行号"] --> R["读取：拿到内容和版本"]
    R --> E["编辑：核对版本后写入"]
    E --> T["运行测试：获取退出码"]
```

*图 6 · 修复测试时怎样搭配代码工具*

## 执行测试时拿到机器的结果

命令工具返回退出码、标准输出、错误输出以及是否超时。终端看见「测试通过」和拿到实际的零退出码，是两条不同的信息。好的工具结果会把退出码明确带回，并保留必要的报错。如果进程超时，就说明超时。命令用参数列表传入，工作目录由宿主指定，避免模型把任意字符串交给 shell 解释。

文件工具从项目目录查找，限制敏感文件和越界路径。命令工具使用启动它的进程权限，固定工作目录仍可能访问项目外文件。所以课程里让写入和命令经过逐次确认，动手时把练习放进单独目录。用户批准编辑前，可以看到目标文件和准备改的内容。真正写入之前，再检查目标还是刚才看的那一版。

回想第一次看到报错时，我们只能知道某个断言失败。读写工具分开以后，Agent 可以先取两段很小的证据，再提出一个范围明确的修改。跑测试则是最后一次独立检验，编辑工具报告写入成功，只能说明文件变了。在实验里，故意用一个仍会失败的改法，观察两种结果能否同时说清楚。

## 批准编辑期间，文件又变了

在临时项目里，假设读取工具返回了下面的片段。行号方便定位，真正提交给编辑工具的是旧文本、替换文本和读取时的全文件版本。复制代码时别把左边的行号一起带进去。

~~~text
version <全文件摘要>
3 func Add(a, b int) int { return a - b }

old = a - b
new = a + b
~~~

现在停在批准提示上，用另一个编辑器只改文件顶部的一行注释。虽然目标表达式仍然只出现一次，整份文件的摘要已经变了。批准后应收到重新读取的提示。这个保守选择让用户有机会重新检查刚才批准的上下文。

这段代码摘自当天的 [workspace.go 第 129–148 行](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/workspace.go#L129-L148)。

~~~go
edit := func(p Args, write bool) (string, error) {
    path := p["path"].(string)
    s, e := read(d, path)
    if e != nil {
        return "", e
    }
    old, next := p["old"].(string), p["new"].(string)
    if hash(s) != p["version"] || old == "" || strings.Count(s, old) != 1 {
        return "", errors.New("version or match conflict, reread")
    }
    diff := fmt.Sprintf("%q\n- %q\n+ %q", path, old, next)
    if write {
        i, e := os.Stat(filepath.Join(d, path))
        if e != nil {
            return "", e
        }
        return diff, replace(d, path, strings.Replace(s, old, next, 1), i.Mode().Perm())
    }
    return diff, nil
}
~~~

### 版本检查能保证到哪一步

预览和执行都要检查版本。临时文件替换能减少写到一半留下残缺文件的风险，但最后一次检查与替换之间仍有竞争窗口。多人同时写同一文件时需要额外协调。运行命令也有独立的风险，工作目录只决定从哪里启动，进程仍有当前用户的权限。练习时请选择不含敏感数据的临时目录。

## 动手验收

在练习目录先建立一条失败的测试，分别试搜索、分段读取、精确编辑和运行测试。看搜索有无行号、读到的版本在编辑前是否有效、命令是否给出真实退出码。再故意改掉文件后交回旧版本，确认编辑工具要求重读。今天可以从测试用例直接调用工具。明天才让模型把这些动作按任务需要串起来。

参考资料：[Pi 运行权限与隔离说明](https://docs.pi.dev/latest/security)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-05 e19541a95365
cd ../e-agent-day-05/go
go test -count=1 -v -run '^TestEdit$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/day05_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/e19541a953651d93217215c6699dbc769e114675/go)

> Go 实现见提交 [`e19541a95365`](https://github.com/AraceaeDai/e-agent/commit/e19541a953651d93217215c6699dbc769e114675)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-05.md)。

---

[第 4 章 · 定义工具的调用规则](/posts/coding-agent-14-days/day-04/) · [系列目录](/posts/coding-agent-14-days/) · [第 6 章 · 从一次工具调用到 Agent Loop](/posts/coding-agent-14-days/day-06/)
