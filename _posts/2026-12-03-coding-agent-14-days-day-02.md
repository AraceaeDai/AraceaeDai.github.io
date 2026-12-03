---
layout: post
title: "从零写一个 Coding Agent（2/14）· 接通第一个模型"
description: "从一次 HTTP 回包看清角色、正文和错误的边界，用本地替身测试超时与空回答。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-02/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 2 章，共 14 章 · [运行本章代码](#run-example)

昨天输入「这个项目怎么跑测试」，程序会照着念一遍。今天它可以给出回答了。我们在终端和模型服务之间加一个模型适配器。你可以把它理解成负责收发消息的一层。终端交给它一条任务，它按服务需要的格式发出请求，再把回复整理成程序认识的样子。

## 终端只认识消息

第一版只接一个服务和一个文本模型。启动时，配置里需要知道服务地址、模型名和用于鉴权的凭据。真正提交普通任务时再检查这些东西是否齐全。这样即使你还在找密钥，也可以打开程序，输入 `/help` 看看有哪些命令。提示缺少配置时，告诉用户缺的是哪一项。凭据由模型适配器读取，终端、报错和会话没有理由把它打印出来。

把这层单独放好，是因为两个方向的数据长得不一定一样。程序里可以只用「角色和内容」表示一条文字消息。对方服务可能还要求模型名、鉴权信息，回复也可能套了几层结构。由适配器转换这些格式，以后换供应商时，终端和 Agent 循环就能继续使用原来的消息结构。Pi 的 `pi-ai` 负责统一多个模型服务的调用入口。我们的第一版只有一个服务，但把同样的边界留出来。

```mermaid
sequenceDiagram
    participant UI as 终端
    participant A as 模型适配器
    participant M as 模型服务
    UI->>A: 用户消息
    A->>M: 组装请求并发送
    M-->>A: 返回服务响应
    A-->>UI: 整理后的回复或错误
```

*图 3 · 终端经由模型适配器收发消息*

## 看看失败发生在哪一侧

试着想象三种情况。地址没填，我们在发送前就能发现。连接超时，说明这次没有拿到可用回复，可以回到提示符，让用户决定是否再试。服务返回了响应，却找不到有效文字，就记录为无效回复。它们最终都会在终端显示一句提示，但是定位问题时各有用处。尤其是连接出错时，诊断信息可能包含请求地址或头部，显示前应处理其中的已知凭据。

第一次接模型容易把「终端有输出」当成「真实服务能用」。我们拆成两个实验。先使用固定回复，检查收到文本后，程序会按预期显示。再使用实际配置，提交一句能立刻核对的问题，例如「只回复 hello」。固定回复验证程序内的收发路径。真实调用还额外验证了服务地址、鉴权和模型名，这两种结果各自记录。

先把适配器的输出约定得很小，成功时给文本，失败时给可描述的问题。等模型开始返回工具请求，再扩展这个约定。

## 把网络错误留在模型适配层

先固定一个最小回复。把下面这段 JSON 当作服务返回的响应体，终端最终只需要显示“先看失败断言”。choices 是服务的包装，后续保存历史时真正需要的是里面那条消息。

~~~json
{"choices":[{"message":{"role":"assistant","content":"先看失败断言"}}]}
~~~

试着把 content 改成三个空格，或者把 choices 改成空数组。两者都可能伴随 HTTP 200。下面的检查把“收到了响应”和“有一条可用的回答”分开，后面一层就可以放心决定是否把消息写进历史。第 6 章接入工具后，只有工具调用的回答也会成为合法消息。

这段代码摘自当天的 [model.go 第 56–69 行](https://github.com/AraceaeDai/e-agent/blob/5fdae66addd70c036d1dc3af6714b299f7d9e140/go/model.go#L56-L69)。

~~~go
    if resp.StatusCode != 200 {
        return fail(fmt.Sprintf("model HTTP %d", resp.StatusCode))
    }
    var data struct{ Choices []struct{ Message Message } }
    if json.NewDecoder(resp.Body).Decode(&data) != nil || len(data.Choices) == 0 {
        return fail("invalid response")
    }
    m := data.Choices[0].Message
    if m.Role != "assistant" || strings.TrimSpace(m.Text) == "" {
        return fail("empty or invalid assistant message")
    }
    m.Text = strings.ReplaceAll(m.Text, key, "[redacted]")
    return m, nil
}
~~~

### 不用真实额度做故障练习

当天测试替换了 HTTP 传输层。沿用它，依次返回 401、损坏的 JSON 和正常回复，检查最后一次请求能否恢复。再用一个醒目的假密钥，断言错误文本里找不到它。联机时从环境读取 `OPENAI_MODEL` 和 `OPENAI_API_KEY`，兼容服务另设 `OPENAI_BASE_URL`，地址应止于版本路径，程序会追加 `/chat`/completions。

## 动手验收

在没有模型配置时启动程序，确认 `/help` 和 `/exit` 正常。用固定回复跑一句输入，检查角色、文本和输出。然后模拟一次超时和一次无有效内容的回复，两种情况都应显示清楚原因，并回到提示符。最后，在凭据可用时做一次真实调用。需要检查的是请求确实有回应，终端、日志和错误文本里都没有泄漏密钥。

第二次打开同一个程序，问「把刚才的回答再说短一点」。如果当前只发送这条新消息，模型手里缺少「刚才」指的内容。明天要改的是我们每次送进去的那份消息列表。

参考资料：[Pi 模型适配层 pi-ai](https://github.com/earendil-works/pi/tree/main/packages/ai)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-02 5fdae66addd7
cd ../e-agent-day-02/go
go test -count=1 -v -run '^TestHTTP$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/5fdae66addd70c036d1dc3af6714b299f7d9e140/go/day02_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/5fdae66addd70c036d1dc3af6714b299f7d9e140/go)

> Go 实现见提交 [`5fdae66addd7`](https://github.com/AraceaeDai/e-agent/commit/5fdae66addd70c036d1dc3af6714b299f7d9e140)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-02.md)。

---

[第 1 章 · 写一个 REPL 循环](/posts/coding-agent-14-days/day-01/) · [系列目录](/posts/coding-agent-14-days/) · [第 3 章 · 从单轮问答到多轮对话](/posts/coding-agent-14-days/day-03/)
