---
layout: post
title: "从零写一个 Coding Agent（9/14）· 用 Skills 教 Agent 做具体任务"
description: "亲手写一份 SKILL.md，追踪目录、正文和历史快照分别在什么时候出现。"
mermaid: true
permalink: /posts/coding-agent-14-days/day-09/
---

[从零写一个 Coding Agent](/posts/coding-agent-14-days/) · 第 9 章，共 14 章 · [运行本章代码](#run-example)

系统提示词说过「先查证据，再改代码」。但换成代码审查，做事步骤会有点不同。审查时需要先看任务要求和差异，再找行为可能出错的地方，最后说清怎么复现。可以给这种经常重复的任务写一份 Skill。把它想成做某件事时翻开的说明书。

## 让 Agent 先看到目录

Skill 文件通常叫 `SKILL.md`。开头有名字和简短描述，正文才写步骤、示例和参考材料。程序启动后先发现有哪些 Skill，把名称、描述和来源组成目录，告诉模型有哪些可用的说明书。用户说「审查这次改动」，模型看到 review 的描述，才去加载它的正文。用户也可以明确指定用哪份 Skill，本教程给了 `/skills` 和 `/skill <name>` 两条命令。

这样做的好处很容易看到。假如当前任务只修一个加法函数，你不需要每轮都把代码审查、发版和写文档的详细说明发给模型。只有用到对应做法，才把内容放进上下文。Pi 的 Skills 同样采用按需加载，模型能先看到简介，再在相关任务中读到完整说明。

```mermaid
flowchart LR
    S["发现 SKILL.md"] --> D["提供技能简介"]
    D --> T["遇到相关任务"]
    T --> R["按需读正文"]
```

*图 10 · 先提供技能简介，用到时再读取正文*

## 把用过的版本记下来

你在下午更新了 review 的步骤，上午那次审查还是按旧说明做的。要解释上午发生了什么，最好能从会话里看到当时加载的内容和版本。恢复旧会话也能知道模型读过什么。重复加载同一个版本的时候，可以继续使用已读内容，减少上下文里的重复。改过正文后，用户如果要采用新版本，可以明确重新加载。

Skill 里写的主要是流程。它可以教模型去核对测试、列出风险、看看某个参考文件。加载 Skill 只读取说明，实际工具调用仍经宿主处理。即使说明里建议运行命令，也要像普通任务一样检查当前的工具和权限。想增加一种做事方式，先试着写成 Skill。真要新增可执行能力，第 13 天再写插件。

写第一份 Skill 时，可以少写几个泛用目标，直接写什么时候打开这份说明。比如「审查一个已经给出 diff 的改动时使用」。再给结论定一个读者能检查的格式，指出文件、说明触发条件、写出后果。这样它有明确的适用范围，也能和「修复这个 bug」的普通任务区分开。

## 写一个只在审查时加载的 Skill

在项目中建立 `.agents/skills/review/SKILL.md`，写入下面的内容。把“最小反例”当作追踪标记，确保它只出现在正文里。这样查看请求时很容易判断加载到了哪一步。

~~~markdown
---
name: review
description: 检查改动是否改变已有行为
---

先读差异，再找一个能触发错误的最小反例。
报告输入、预期结果、实际结果和对应代码位置。
没有证据时，列出还需要运行的测试。
~~~

运行 `/skills` 应该只看到名称和简介。输入 `/skill review` 后再提交审查任务，系统消息才带上正文。这里的按需加载指控制发给模型的内容。构建目录时本地仍会读取文件。示例解析器只接受简单的单行元数据，目录名也必须与 name 一致。

这段代码摘自当天的 [skills.go 第 37–53 行](https://github.com/AraceaeDai/e-agent/blob/7924edc0b22566ac74ef32be85727e1a401f093d/go/skills.go#L37-L53)。

~~~go
parts := strings.SplitN(strings.ReplaceAll(raw, "\r\n", "\n"), "---\n", 3)
meta := map[string]string{}
if len(parts) == 3 && parts[0] == "" {
    for _, l := range strings.Split(parts[1], "\n") {
        k, v, _ := strings.Cut(l, ":")
        meta[k] = strings.Trim(strings.TrimSpace(v), "\"'")
    }
}
if meta["name"] != x.Name() || meta["description"] == "" || strings.TrimSpace(parts[2]) == "" {
    fmt.Fprintln(a.Out, "invalid skill", p)
    continue
}
v := Skill{x.Name(), meta["description"], p, hash(raw), parts[2]}
fmt.Fprintln(&b, v.Name, v.Description)
if visit != nil {
    visit(v)
}
~~~

### 旧会话里为什么还有旧指令

把“最小反例”改成“边界用例”，再查看已保存的 `Used` 记录。里面保存了路径、版本摘要和当时的正文，解释的是上一次任务。下一次普通请求不会自动再次注入整份说明，但历史回答里可能还引用旧句子。检查是否重复加载时，请看本轮系统消息，别在整段历史里简单搜索。

## 动手验收

准备一个很短的 review Skill，写上「读差异，用一个用例解释确定会出错的行为」。输入 `/skills`，确认只展示摘要信息。提交普通修复请求时检查正文没有被塞进模型输入。再发一个审查任务，显式加载这份 Skill，确认正文此时才出现。改其中一句话并保存，再查看旧的会话记录。它仍应能说明当时用的是哪一版。最后检查加载操作本身没有启动任何脚本。

参考资料：[Pi Skills 文档](https://docs.pi.dev/latest/skills)

## 运行本章代码
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)的根目录执行下面的命令。第一次运行会新建独立目录。已经建过的读者可以直接进入该目录的 `go` 子目录运行测试。

~~~sh
git worktree add --detach ../e-agent-day-09 7924edc0b225
cd ../e-agent-day-09/go
go test -count=1 -v -run '^TestSkill$' .
~~~

[阅读测试用例](https://github.com/AraceaeDai/e-agent/blob/7924edc0b22566ac74ef32be85727e1a401f093d/go/day09_test.go) · [查看当天完整源码](https://github.com/AraceaeDai/e-agent/tree/7924edc0b22566ac74ef32be85727e1a401f093d/go)

> Go 实现见提交 [`7924edc0b225`](https://github.com/AraceaeDai/e-agent/commit/7924edc0b22566ac74ef32be85727e1a401f093d)，对应[当天规格与验收](https://github.com/AraceaeDai/e-agent/blob/main/docs/tutorial/go-14-days/day-09.md)。

---

[第 8 章 · 给 Agent 设定角色和行为准则](/posts/coding-agent-14-days/day-08/) · [系列目录](/posts/coding-agent-14-days/) · [第 10 章 · 用 MCP 接入外部工具](/posts/coding-agent-14-days/day-10/)
