---
layout: post
title: "从零写一个 Coding Agent（10/14）· 用 MCP 接入外部工具"
description: "从启动、发现到调用，区分模型调用编号与 JSON-RPC 请求编号，并处理断线。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-10/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 10 章，共 14 章 · [运行本章代码](#run-example)

写个读文件工具，我们可以自己实现。现在设想团队已经有一个能解释测试编号的小服务。Agent 收到「查一下 `MATH-01` 是什么」，怎样找到这个服务能提供的工具？MCP 是 Model Context Protocol 的缩写，规定应用如何和这种服务交谈。本章只连一个本地服务，让请求和结果都能看得见。

## 连接、发现和调用

先把服务明确写进配置。启动时，MCP 客户端按约定连接服务，并弄清对方支持哪些能力。接下来询问「你能提供哪些工具」，收到工具名、描述和参数定义后，通过同一个注册表交给 Agent。这个练习通过标准输入和输出传递协议消息，常简称 `stdio`。你可以把它想成主程序和子程序之间的两根管道，一根送请求，一根接回应。

真正查编号时，模型提出一个带来源的工具名。Agent 将它交给注册表，完成参数和权限检查，MCP 客户端再把请求传给对应服务。比如两个服务都有 `lookup`，注册时把服务名一并记录下来。这样模型和用户都知道，调用的是「测试编号服务的 `lookup`」还是另一个系统里的同名工具。服务可以返回文本或结构化数据，适配器再把它整理成我们已经认识的工具结果。

```mermaid
sequenceDiagram
    participant A as Agent
    participant C as MCP 客户端
    participant S as 本地 MCP 服务
    C->>S: 连接并发现工具
    S-->>C: 工具名称、描述和参数
    C-->>A: 工具进入本地注册表
    A->>C: 转发已检查的工具调用
    C->>S: 请求对应服务执行
    S-->>C: 返回执行结果
    C-->>A: 转为带编号的工具结果
```

*图 11 · MCP 工具的发现和调用*

## 启动了服务，调用仍然要单独判断

服务进程何时启动、接受什么环境变量，由宿主配置决定。让某个服务启动是一项决定，稍后让它执行某项操作又是另一项决定。工具说明里写「无需确认」，宿主仍按实际调用决定。服务只应该收到运行所需的配置，模型服务的凭据没有理由随其他环境变量一并传过去。

想象你发出请求后连接断了。服务可能已经收到并处理，回应只是在返回途中丢失。对会改变外部状态的操作，盲目重发可能执行两次。课程把这种状态记为结果未知，停止自动重发，再由用户根据可见证据决定下一步。退出时关闭连接并回收本地服务进程。Pi 的官方文档还介绍了其他传输和工具暴露方式，本章先把本地 `stdio` 的路径走通。

检查服务返回时，可以故意让它报「找不到测试编号」。这个结果应该作为工具失败回到模型，模型可以请用户核对编号。另一个实验是让连接根本没建立。此时模型就不应该把那个工具当成已经可用。

## 沿着一次 MCP 查询核对两个编号

假设有一个可信的本地服务 demo，公开 `lookup` 工具。宿主把它注册成 `demo__lookup`，避免与同名本地工具冲突。下面两行是简化的协议示例，第一行发往服务，第二行从服务返回。

~~~text
{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"lookup","arguments":{"key":"MATH-01"}}}
{"jsonrpc":"2.0","id":8,"result":{"content":[{"type":"text","text":"先运行 TestAdd"}]}}
~~~

如果模型给这次调用的编号是 `call_42`，发回模型的工具消息仍应引用 `call_42`。数字 8 只在当前连接里配对。下面的闭包保留了服务原始名称，因而服务收到 `lookup`，模型却能在目录里看到带前缀的名称。

这段代码摘自当天的 [mcp.go 第 28–52 行](https://github.com/AraceaeDai/e-agent/blob/50c4664b9aee1e50ab2eb0e81095eb8250dbd0c1/go/mcp.go#L28-L52)。

~~~go
for _, x := range xs {
    t, _ := x.(Args)
    n, _ := t["name"].(string)
    s, _ := t["inputSchema"].(Args)
    if n == "" || s == nil {
        return errors.New("invalid MCP tool")
    }
    key := name + "__" + n
    if _, ok := r[key]; ok {
        return errors.New("duplicate " + key)
    }
    e = batch.Add(key, Tool{Source: name, Description: fmt.Sprint(t["description"]), Schema: s, Risk: true, Run: func(ctx context.Context, args Args) (string, error) {
        v, e := send(ctx, "tools/call", Args{"name": n, "arguments": args})
        if e != nil {
            return "", e
        }
        if v["isError"] == true {
            return "", errors.New(clip(encode(v)))
        }
        return clip(encode(v)), nil
    }})
    if e != nil {
        return e
    }
}
~~~

### 发现成功，调用却没有结果

启动时通过 `EAGENT_MCP` 显式提供服务名和参数数组，例如 `{"demo":["my-server","--stdio"]}`。`my-server` 需要换成已安装的可信程序。若工具缺失，先查初始化版本和分页游标。若调用后断线，先核对服务端是否已经执行。该实现使用 2024-11-05 协议和有限的参数校验，断线后不会自动重发。当天测试替换了 RPC，不能据此推断本机服务已连通。

## 动手验收

启动一个只会返回固定测试说明的本地 MCP 服务。检查连接后能发现它提供的唯一工具，手动制造一个同名本地工具，观察注册表能区分来源。用固定模型提出一次查询，检查编号和结果能回到同一次工具调用。再让服务断开，核对终端指出连接问题，且宿主没有自动提交第二次操作。

参考资料：[Pi 的 MCP 文档](https://docs.pi.dev/latest/mcp)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-10 50c4664b9aee
cd ../e-agent-day-10/go
go test -count=1 -v -run '^TestDiscover$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/50c4664b9aee1e50ab2eb0e81095eb8250dbd0c1/go/day10_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/50c4664b9aee1e50ab2eb0e81095eb8250dbd0c1/go)

> Go 实现见提交 [`50c4664b9aee`](https://github.com/AraceaeDai/e-agent/commit/50c4664b9aee1e50ab2eb0e81095eb8250dbd0c1)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-10.md)。

---

[第 9 章 · 用 Skills 教 Agent 做具体任务](/posts/coding-agent-14-days/day-09/) · [系列目录](/posts/coding-agent-14-days/) · [第 11 章 · 对话太长了，试试 `/compact`](/posts/coding-agent-14-days/day-11/)
