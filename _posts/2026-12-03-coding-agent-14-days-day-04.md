---
layout: post
title: "从零写一个 Coding Agent（4/14）· 定义工具的调用规则"
description: "跟踪一条带编号的调用，区分参数不合法、用户拒绝和执行失败。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-04/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 4 章，共 14 章 · [运行本章代码](#run-example)

如果问模型「看看 `calculator.py` 写了什么」，它大概知道我们想读文件。接下来我们需要一种程序能检查的表达方式。比如模型给出一个工具名 `read_file`，一个文件参数 `calculator.py`，再带一个调用编号。程序拿着这些信息去查工具，有了定义，才知道这个请求能不能执行。

## 给每个工具一份说明

想象一下你要别人替你找测试文件。你得说清楚要找什么样的名字，从哪个目录开始。工具定义也是这样，它有名字、一段用途说明，以及一份规定参数形状的表。工程里常用 JSON Schema 写这张表。比如 `path` 必须是字符串，`start_line` 可以是大于零的整数。参数写成负数，程序就有了明确理由拒绝，模型下一轮也能据此调整。

工具定义和执行函数放在同一个注册表里。Agent 发请求给模型的时候，从注册表取出工具的描述和参数规则。模型请求调用工具时，程序还是查这个注册表，既能找到定义，也能找到真正处理请求的函数。这样加一个新工具，通常只需注册它，循环不必加一个新的判断分支。注册时就处理重复名字，避免模型不清楚同一个名字到底会叫到哪个工具。

```mermaid
flowchart TB
    R["工具注册表"] --> D["把定义发给模型"]
    D --> C["模型提出带编号的调用"]
    C --> V["查找执行入口，校验参数和权限"]
    R -->|提供校验规则和执行入口| V
    V --> E["执行并返回同编号结果"]
```

*图 5 · 工具描述和实际执行共用一张注册表*

## 参数格式和权限都要过关

当参数符合规则时，程序仍然要判断这次操作是否能做。比如 `read_file` 确实收到了字符串路径，路径也可能指向项目外部。又比如 `edit_file` 的参数全都合格，修改仍然需要用户确认。我们把「模型想做什么」「参数够不够用」「这次允许做吗」交给不同的判断。实际执行前，再核对最终目标和授权是否匹配。

调用编号可以帮我们把请求和结果配成对。如果模型一口气请求找文件和读文件，结果返回时，每个结果都带上自己的调用编号。成功了说明拿到什么，失败了说明哪个环节挡住，输出太长还要标记截断。以后看到模型执意判断某个测试通过时，可以往下查到它依赖的具体命令结果。

写工具说明时也可以做个小比较。把 `read_file` 的描述写成「处理文件」，再换成「读取指定文件和行段，返回内容和版本」。后一种给模型的信息够明确，它知道什么时候找读取工具，什么时候另走搜索或编辑。描述是提供给模型的选择依据，校验器依然负责看参数。

## 一次加法调用怎样通过检查

先让模型只会请求加法。下面是适配器收到的调用形状。外层 ID 负责把结果送回正确的位置。arguments 在这里是一段 JSON 字符串，进入工具之前还要解码一次。

~~~json
{"id":"sum-7","type":"function","function":{"name":"add","arguments":"{\"a\":2,\"b\":3}"}}
~~~

把 a 改成字符串“2”，肉眼看上去仍像一次正常加法，类型检查却应该拒绝它。再把参数改回整数，设置需要确认并拒绝。两次都没有算出 5，但返回原因不同，调用方才知道该修参数还是停下来。

这段代码摘自当天的 [tools.go 第 111–144 行](https://github.com/AraceaeDai/e-agent/blob/87b15639c084fe37905df23d8ae52ef07ebda43d/go/tools.go#L111-L144)。

~~~go
func (r Registry) Exec(ctx context.Context, c Call, approve func(string) bool) Message {
    m := Message{Role: "tool", ID: c.ID}
    bad := func(e any) Message { m.Text = fmt.Sprint("error: ", e); return m }
    t, ok := r[c.Fn.Name]
    if !ok {
        return bad("unknown tool")
    }
    var p Args
    if c.ID == "" || json.Unmarshal([]byte(c.Fn.Arguments), &p) != nil || !valid(t.Schema, p) {
        return bad("invalid arguments")
    }
    if t.Risk {
        detail := c.Fn.Arguments
        if t.Preview != nil {
            var e error
            detail, e = t.Preview(p)
            if e != nil {
                return bad(e)
            }
        }
        if approve == nil || !approve(t.Source+" "+c.Fn.Name+" "+detail) {
            return bad("denied")
        }
    }
    if ctx.Err() != nil {
        return bad(ctx.Err())
    }
    v, e := t.Run(ctx, p)
    if e != nil {
        return bad(e)
    }
    m.Text = v
    return m
}
~~~

### 给处理函数装一个计数器

在函数入口加一次计数。依次送入未知名称、缺少 b、合法但拒绝、合法且批准四种请求，计数应依次为 0、0、0、1。再用不同 ID 连续提交相同参数，结果都可以是 5，但返回 ID 必须分别匹配。Go 示例只实现了所需的 schema 类型，接外部工具时要核对对方使用的约束。

## 动手验收

先注册一个不会碰项目文件的测试工具。它可以把两个数相加，方便看清调用发生没有。分别送入合法参数、缺失参数、未知工具名和重复注册的名字，观察只有合法调用进入执行函数。再给这个工具加一条明确的拒绝策略，确认参数再完整也不会触发函数。最后给两次调用使用不同编号，核对返回结果是否各自对应。有了这套规则，明天就能往同一个入口放进真正会碰代码的工具。

参考资料：[Pi Agent Core 的工具调用接口](https://github.com/earendil-works/pi/tree/main/packages/agent)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-04 87b15639c084
cd ../e-agent-day-04/go
go test -count=1 -v -run '^TestRegistry$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/87b15639c084fe37905df23d8ae52ef07ebda43d/go/day04_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/87b15639c084fe37905df23d8ae52ef07ebda43d/go)

> Go 实现见提交 [`87b15639c084`](https://github.com/AraceaeDai/e-agent/commit/87b15639c084fe37905df23d8ae52ef07ebda43d)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-04.md)。

---

[第 3 章 · 从单轮问答到多轮对话](/posts/coding-agent-14-days/day-03/) · [系列目录](/posts/coding-agent-14-days/) · [第 5 章 · 给 Agent 配上工具](/posts/coding-agent-14-days/day-05/)
