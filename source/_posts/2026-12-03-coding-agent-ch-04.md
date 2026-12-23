---
title: "从零写一个 Coding Agent（4/8）· 持久化会话与崩溃恢复"
date: 2026-12-15 10:04:00
description: "给 Coding Agent 加上本地会话存档与 /resume 恢复：拆解 Started 双次落盘机制、为什么结果未知时绝不能自动重试，以及恢复时的工作区与历史校验。"
categories:
  - 从零写一个 Coding Agent
  - 2 · 稳住状态与上下文
tags:
  - Go
  - Coding Agent
  - 会话持久化
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-04/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 4 章，共 8 章 · [动手验证](#run-example)

## 这一章要做什么，为什么要做
{:#goal}

第 3 章跑通了 Agent Loop，但现在的对话全存在内存的 `a.History` 里：关掉终端，聊了半小时的排错上下文就没了。

如果只是想“重启后接着聊”，把 `a.History` 序列化成一个 JSON 文件似乎几行代码就能搞定。可一旦牵涉到**会改动外部世界的工具**，真正棘手的问题就冒出来了：

想象 Agent 刚收到模型发来的两个调用——`c1: edit_file` 和 `c2: run_command`。`c1` 正在往磁盘写文件（或者刚写完还没来得及记结果），这时候电脑断电了、终端闪退了，或者进程被 `kill -9` 强杀了。你重启程序、敲下 `/resume`，程序怎么回答这三个问题？

1. `c1` 到底开始执行了吗？有没有可能已经改了一半磁盘？
2. `c2` 压根还没轮到，还是也跑了？
3. 恢复之后，能不能偷偷帮用户把 `c1` 自动重跑一遍？

答案很明确：**结果未知时绝不能自动重试**（重复执行一次改文件或 `git commit` / 外部脚本可能把现场越搞越乱）。这一章我们用大约 90 行 Go 代码（提交 `1caa07603f6d`），实现本地会话持久化、`/new`、`/sessions`、`/resume`，以及用 `Started` 标记处理半路崩溃的恢复逻辑。

## 给会话加上 `Started` 字段，并做双次落盘
{:#checkpoint}

先看 [go/session.go](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/session.go) 里的会话数据结构和落盘方法：

~~~go
type Session struct {
	ID, Project, Started, Stop string
	History                    []Message
}

func (a *Agent) save() error {
	if a.Dir == "" {
		return nil
	}
	if a.ID == "" {
		a.ID = rand.Text()
	}
	a.Project = a.Root
	if e := os.MkdirAll(a.Dir, 0700); e != nil {
		return e
	}
	return replace(a.Dir, a.ID+".json", encode(a.Session), 0600)
}
~~~

`save()` 直接复用了第 2 章写好的原子写入函数 `replace`（临时文件写完 `Sync()` 再 `Rename`），并把目录权限锁成 `0700`、文件权限锁成 `0600`，避免同一台机器上的其他用户翻看对话记录。`rand.Text()` 是 Go 1.24 标准库新增的加密安全随机串，生成的正好是 26 位 Base32 大写字母和数字。

真正让崩溃现场“说得清”的，是 [go/agent.go](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/agent.go) 执行工具时的**双次落盘**：

~~~go
for _, c := range m.Calls {
	fmt.Fprintln(a.Out, "tool", c.ID, c.Fn.Name)
	a.Started = c.ID
	if e := a.save(); e != nil {
		return e.Error()
	}
	v := a.Tools.Exec(ctx, c, a.Approve)
	a.History = append(a.History, v)
	a.Started = ""
	if e := a.save(); e != nil {
		return e.Error()
	}
	fmt.Fprintln(a.Out, c.ID, v.Text)
}
~~~

把时间线拉出来看，为什么非要“执行前存一次、执行完再存一次”：

```mermaid
sequenceDiagram
    participant Ask as Agent.Ask
    participant Disk as session.json（原子写）
    participant Tool as a.Tools.Exec

    Ask->>Disk: 1. 写入 History(含 assistant calls) + Started="c1"
    Note over Ask,Disk: 如果写盘失败，立刻停止，根本不启动工具
    Ask->>Tool: 2. 执行 c1（可能修改磁盘或跑外部命令）
    Note over Ask,Tool: 若此时进程崩溃：<br/>磁盘上保留着 Started="c1"，且没有 c1 的 tool 结果
    Tool-->>Ask: 3. 返回结果 v
    Ask->>Disk: 4. 追加 v 到 History，清空 Started=""，再次落盘
```

*图 1：工具执行前后的双次落盘（先记意图，再做副作用，最后记结果）。*

对比两种崩溃时刻，你就能看出这个 `Started` 标记有多值钱：

- **假设本轮模型一口气提了 `c1` 和 `c2` 两个调用**。程序先落盘 `Started = "c1"`，然后开始跑 `c1`。就在这时候进程挂了。
- 等你重启后执行 `/resume`，程序从磁盘读回 `session.json`，一眼就能还原出刚才发生了什么：
  - `c1` 正好等于 `Started` → 说明它已经启动了，但没走到第二次落盘，副作用可能已经发生也可能没有，因此如实标记为 **`unknown outcome`**。
  - `c2` 排在后面、不等于 `Started` → 说明程序压根还没轮到它就挂了，因此可以放心标记为 **`not started`**。
- 反之，如果第一次落盘本身就失败了（比如磁盘满了），`Ask` 直接返回错误，根本不会去调 `a.Tools.Exec`，避免了“工具其实跑了但没留下记录”的黑盒状态。

另外，`Ask` 开头还挂了一个 `defer`，在函数无论正常结束还是报错退出时把最终回复记进 `a.Stop` 并再存一次盘，这样后面敲 `/sessions` 列历史会话时，一眼就能看到每个会话上次停在哪句话。

## `/resume` 恢复时要做哪些校验与修补
{:#resume}

从磁盘读回一个 JSON 文件，不能闭着眼睛直接塞进 `a.Session`。看 [go/session.go](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/session.go) 里的 `resume` 做了哪几道把关：

~~~go
func (a *Agent) resume(id string) string {
	if !regexp.MustCompile("^[A-Z2-7]{26}$").MatchString(id) {
		return "invalid session ID"
	}
	b, e := read(a.Dir, id+".json")
	if e != nil {
		return e.Error()
	}
	var s Session
	if json.Unmarshal([]byte(b), &s) != nil || s.Project != a.Root || s.ID != id {
		return "invalid session or workspace"
	}
	pending := []Call{}
	for _, m := range s.History {
		if len(pending) > 0 {
			if m.Role != "tool" || m.ID != pending[0].ID {
				return "invalid tool history"
			}
			pending = pending[1:]
		} else {
			if m.Role == "tool" {
				return "unexpected result"
			}
			pending = m.Calls
		}
	}
	notice := "resumed " + id
	for _, c := range pending {
		status := "not started"
		if c.ID == s.Started || s.Started == "" {
			status = "unknown outcome"
		}
		s.History = append(s.History, Message{Role: "tool", ID: c.ID, Text: status})
		notice += " " + c.ID + " " + status
	}
	s.Started = ""
	a.Session = s
	return notice
}
~~~

四步逻辑环环相扣：

1. **ID 白名单校验**：只允许 `^[A-Z2-7]{26}$`（正好对应 `rand.Text()` 的格式），像 `/resume ../other` 这种路径穿越输入第一步就会被挡在门外。
2. **绑定工作区（`s.Project != a.Root`）**：如果你在项目 A 里开过一个会话，切到项目 B 的目录里试图 `/resume` 它，程序会直接拒绝。否则模型带着项目 A 的历史上下文去改项目 B 的同名文件（比如两边都有 `main.go`），极易酿成事故。
3. **重放检查配对合法性**：沿着 `s.History` 从头扫到尾，验证每一条 `assistant.Calls` 后面紧跟着的 `tool` 结果是否按顺序一一对得上号。如果中间出现断层或莫名多出一条无主 `tool` 消息，说明文件被改坏了，直接拒载，不覆盖当前内存里正在用的 `a.Session`。
4. **给悬空调用补齐状态结果，绝不静默重试**：扫完整个历史后，留在 `pending` 里的就是崩溃时还没来得及写回结果的尾巴。`resume` 不会自动重新执行它们，而是按上面说的规则分别补上 `"unknown outcome"` 或 `"not started"` 的 `tool` 消息，既让对话历史重新恢复成模型接口认可的合法序列，又把真实的中断情况原原本本告诉模型和用户——接下来要不要重新检查文件、要不要重跑命令，交给下一轮对话来决定。

细心的读者可能会留意 `if c.ID == s.Started || s.Started == ""` 里的后半句：如果磁盘上居然存在未配对的调用，但 `s.Started` 却是空的（例如旧版本留下的文件或人工改过状态），宁可保守地标成 `"unknown outcome"`，也绝不轻率假设它 `"not started"`。

## 本地会话命令：`/new`、`/sessions`、`/resume`
{:#commands}

有了 `save` 和 `resume`，在 `session.go` 里补上三个本地斜杠命令，整个会话生命周期就闭环了：

- **`/new`**：开一条新会话。这里也用了跟第 1 章一样的防脏技巧——先暂存 `old := a.Session`，清空后再调用 `a.save()`；万一磁盘权限出错保存失败，立刻把 `a.Session = old` 滚回去，不会把用户当前聊到一半的上下文平白弄丢。
- **`/sessions`**：扫描 `a.Dir` 下的 `.json` 文件，只过滤出 `ss.Project == a.Root` 的当前项目会话，列出 ID、消息条数和上次的 `Stop` 摘要。
- **`/resume <id>`**：切回指定会话，并打印是否有未完成工具被标记了中断状态。

> **对照正式代码**
> 上述单包实现来自提交 [`1caa07603f6d`](https://github.com/AraceaeDai/e-agent/commit/1caa07603f6d872c39fc2036bd688633065ace6b)。最新版 `e-agent` 将会话读写与恢复逻辑抽到了 [`go/sdk/session/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/session) 和 [`go/sdk/runtime/recovery_test.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/runtime/recovery_test.go)，进一步支持从挂起（`ErrYield`）的精确位置继续执行剩余批次。

## 用测试验证崩溃恢复与非法 ID 拦截
{:#test}

仓库里的 [go/day07_test.go](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/day07_test.go) 直接模拟了“磁盘上留了一条带 `edit_file` 调用、却没有对应结果的残缺会话”，验证恢复后不仅自动补出了 `ID == "x"` 且内容含 `unknown` 的结果，而且随后传入非法路径 `../x` 时不会破坏刚刚恢复好的 `a.ID`：

~~~go
func TestResume(t *testing.T) {
	a := New()
	a.Dir = t.TempDir()
	a.History = []Message{{Role: "assistant", Calls: []Call{call("x", "edit_file", "{}")}}}
	if e := a.save(); e != nil {
		t.Fatal(e)
	}
	id := a.ID
	a.Session = Session{}
	if !strings.Contains(a.resume(id), "unknown") || a.History[1].ID != "x" {
		t.Fatal()
	}
	if a.resume("../x") == "" || a.ID != id {
		t.Fatal()
	}
}
~~~

## 动手跑一遍
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录切出本章提交并运行恢复测试：

~~~sh
git worktree add --detach ../e-agent-ch04 1caa07603f6d
cd ../e-agent-ch04/go
go test -count=1 -v -run '^TestResume$' .
~~~

[查看本章完整源码（`1caa07603f6d`）](https://github.com/AraceaeDai/e-agent/tree/1caa07603f6d872c39fc2036bd688633065ace6b/go)

> Go 实现见提交 [`1caa07603f6d`](https://github.com/AraceaeDai/e-agent/commit/1caa07603f6d872c39fc2036bd688633065ace6b)。

现在我们的 Agent 能聊天、能用工具、能循环排错，断电重启也能把现场解释清楚。不过到现在为止，它还完全没有“角色认知”和“项目规矩”——每次打开新仓库，你都要反复叮嘱它怎么跑测试、代码风格是什么、遇到某种任务该按什么流程做。下一章，我们给它加上 `AGENTS.md` 提示词分层和按需加载的 `SKILL.md`。

---

[第 3 章 · 35 行 Agent Loop](/posts/coding-agent/ch-03/) · [系列目录](/posts/coding-agent/) · [第 5 章 · 提示词分层：`AGENTS.md` 与 Skills](/posts/coding-agent/ch-05/)
