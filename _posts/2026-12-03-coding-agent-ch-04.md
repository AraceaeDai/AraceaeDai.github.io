---
layout: post
title: "从零写一个 Coding Agent（4/8）· 状态持久化：会话落盘与崩溃恢复状态机"
date: 2026-12-04 15:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, session-recovery]
description: "解决非幂等工具执行途中的进程崩溃难题：通过预写意图（Started 双阶段原子落盘）与恢复校验管线，精确区分未启动与结果未知状态，践行“未知副作用绝不静默重试”的系统设计原则。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-04/
---

[← 返回系列总览](/posts/coding-agent/) · 第 4 / 8 章 · [恢复状态机](#architecture) · [双阶段落盘](#checkpoint) · [恢复校验管线](#resume) · [思想小结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：跨越进程生命周期的**会话持久化与故障恢复层（`session.go`）**。
> - **解决的问题**：前三章的最小闭环把状态全放在内存里。一旦工具正在修改文件或执行外部脚本时遭遇断电、闪退或 `kill -9`，重启后如何恢复合法的对话上下文，同时避免盲目重跑工具破坏工作区？
> - **核心设计思想**：预写意图日志（Write-Ahead Intent，工具执行前后双次原子落盘）；精确区分 `not started` 与 `unknown outcome`；**非幂等副作用结果未知时绝不自动重试**；会话与工作区强绑定。
> - **源码落点**：`session.go`、`agent.go`（教学提交 [`1caa07603f6d`](https://github.com/AraceaeDai/e-agent/tree/1caa07603f6d872c39fc2036bd688633065ace6b/go)）。
{: .chapter-guide }

## 为什么有副作用的 Agent 不能只做简单 JSON 存取
{:#architecture}

对于纯聊天机器人，会话持久化只需要在每轮回复结束后把 `History` 序列化写盘。但 Coding Agent 完全不同——它的工具调用会真实地改写磁盘源码、执行构建脚本甚至操作 Git。

设想模型在一轮回复中同时提出了两个工具调用：`c1: edit_file` 与 `c2: run_command`。当宿主刚启动 `c1`、结果还没写回历史时进程突然崩溃。重启后用户敲下 `/resume`，系统面临一个经典的分布式一致性难题：

- **外部动作与本地记账无法合并成单步硬件原子操作**：`c1` 可能在崩溃前刚刚改完磁盘文件，也可能在审批阶段就被掐断；而排在后面的 `c2` 则压根还没轮到。
- **非幂等操作绝不能静默重放**：如果恢复逻辑看到 `c1` 缺少结果就自作聪明地自动重跑一遍，轻则报错冲突，重则把非幂等脚本（如追加写入、外部接口调用）重复执行两次。
- **悬空调用必须缝合才能继续对话**：大模型协议要求每条 `assistant.Calls` 后必须紧跟完整配对的 `tool` 消息；不把残缺尾巴补齐，整个历史会话就成了无法继续提问的废档。

为解开这组矛盾，`e-agent` 为批次中的每一个工具调用设计了明确的**崩溃恢复状态机**：

```mermaid
stateDiagram-v2
    [*] --> Queued: assistant 消息（含 c1, c2）随批次进入循环
    Queued --> IntentLogged: 执行前首次落盘（记录 Started = c.ID）
    IntentLogged --> Completed: 工具返回结果，二次落盘（追加 tool 消息并清空 Started）
    Completed --> [*]

    Queued --> NotStarted: 前序调用期间崩溃（c.ID != Started）
    IntentLogged --> UnknownOutcome: 执行途中崩溃（c.ID == Started）

    NotStarted --> ResumedHistory: /resume 补写 tool 结果 not started
    UnknownOutcome --> ResumedHistory: /resume 补写 tool 结果 unknown outcome
    ResumedHistory --> [*]: 交由下一轮模型与用户核实现场，绝不自动重跑
```

*图 1：单个工具调用的生命周期与崩溃恢复状态转移图*

只要把“正准备动手（`IntentLogged`）”和“还没轮到（`Queued`）”在磁盘上区分开，重启后的系统就能给出诚实、精确且协议合法的现场报告。

## 预写意图（Write-Ahead Intent）与双阶段原子落盘
{:#checkpoint}

先看 [`go/session.go`](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/session.go) 中的会话结构与原子保存实现：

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

`save()` 直接复用了第 2 章基于 `os.OpenRoot` 的原子替换原语 `replace`（临时文件刷盘后 `Rename`），配合 `0700` 目录权限、`0600` 文件权限与 Go 1.24 加密安全的 26 位 Base32 随机标识 `rand.Text()`，确保会话文件本身绝不会在断电时写出一半损坏的 JSON。

在此之上，[`go/agent.go`](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/agent.go) 在每次调用 `a.Tools.Exec` 前后执行**双阶段落盘**：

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

将这两次写盘与外部副作用放在同一条时间轴上，就能看清“预写意图”的保护逻辑：

```mermaid
sequenceDiagram
    participant Loop as Agent.Ask
    participant Disk as session.json（原子替换）
    participant Sandbox as 工具沙箱 (Tools.Exec)

    Loop->>Disk: 阶段 1：写入 History(含 Calls) + Started = "c1"
    alt 首次写盘失败（如磁盘满/权限错误）
        Disk-->>Loop: 返回 I/O 错误
        Note over Loop,Sandbox: Fail-Stop：立即中止，绝不启动工具产生无记录副作用
    else 首次写盘成功
        Loop->>Sandbox: 启动执行 c1（可能改写工作区文件或跑命令）
        Note over Loop,Sandbox: 若在此窗口崩溃：磁盘精确留存 Started = "c1"
        Sandbox-->>Loop: 返回结果 v
        Loop->>Disk: 阶段 2：追加 tool(c1, v) 并清空 Started = ""，二次原子落盘
    end
```

*图 2：预写意图（Write-Ahead Intent）双阶段原子落盘时序*

这套顺序守住了两条底线：其一，**写不下意图就绝不动手**（Fail-Stop），杜绝了“文件其实改了但日志没记上”的黑盒现场；其二，崩溃窗口被严格夹在两次原子写盘之间，任何时刻磁盘上的快照都是自洽可解释的。

## `/resume` 四道校验与历史缝合管线
{:#resume}

从磁盘恢复会话并不是把 JSON 反序列化进内存就完事了。外部存档可能被人为改坏，用户也可能在错误的仓库目录下敲下 `/resume`。因此 [`go/session.go`](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/session.go) 中的 `resume(id)` 设计了一条四阶段防御管线，全部通关后才原子替换内存中的 `a.Session`：

```mermaid
flowchart LR
    ID["输入 /resume sessionID"] --> G1{"1. ID 白名单<br/>^[A-Z2-7]{26}$"}
    G1 -->|"非法（如 ../）"| R1["拒绝：invalid session ID"]
    G1 -->|"通过"| G2{"2. 作用域校验<br/>JSON 合法且 Project == Root"}
    G2 -->|"跨项目或损坏"| R2["拒绝：invalid session or workspace"]
    G2 -->|"通过"| G3{"3. 配对状态机重放<br/>历史 Calls 与 tool 顺序严格吻合？"}
    G3 -->|"顺序错乱"| R3["拒绝：invalid tool history"]
    G3 -->|"通过"| G4["4. 缝合尾部悬空 pending 调用<br/>补写 unknown outcome / not started"]
    G4 --> OK["清空 Started，原子切换 a.Session"]
```

*图 3：`/resume` 恢复时的四道校验与悬空调用缝合管线*

对应源码实现干净利落：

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

重点体会这里的两处架构细节：

- **工作区强绑定（`s.Project != a.Root`）**：Coding Agent 的历史里全是对具体相对路径（如 `main.go`、`go.mod`）的记忆与文件版本哈希。禁止跨目录恢复会话，从源头上杜绝了模型带着 A 项目的上下文误改 B 项目同名文件的跨库污染。
- **保守降级与显式移交**：当历史末尾留有未配对的 `pending` 调用时，匹配 `s.Started`（或因异常缺失 `Started` 字段）的那一条统一补写为 `"unknown outcome"`，后续尚未轮到的调用补写为 `"not started"`。下一轮对话开始时，模型一眼就能在历史里读到“上一次 `edit_file` 结果未知”，从而自然地先调只读的 `read_file` 核实现场，而不是蒙着眼睛瞎改。

配套的 `/new`（新建会话，写盘失败自动回滚旧会话）与 `/sessions`（按 `Project == a.Root` 过滤展示当前仓库的历史会话列表与 `Stop` 摘要）也遵循同样的无副作用回退原则。

> **对照主分支多包架构**：最新工程版将会话存储与恢复独立为 [`go/sdk/session/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/session) 与 [`go/sdk/runtime/recovery_test.go`](https://github.com/AraceaeDai/e-agent/blob/main/go/sdk/runtime/recovery_test.go)，在崩溃恢复之外还扩展了主动挂起（`ErrYield`）后的精确断点续跑能力。

## 本章核心设计思想小结
{:#summary}

> **设计思想沉淀**
>
> - **副作用操作遵循“预写意图（Write-Ahead Intent）”**：在无法对外部世界做事务回滚的场景下，动手前先把意图原子落盘。宁可在写日志失败时拒绝执行，也绝不允许出现未留痕的隐式副作用。
> - **把“结果未知”当作一等状态，绝不静默重试**：崩溃恢复的目标不是掩盖故障假装无事发生，而是精确划分“肯定没跑（`not started`）”与“可能跑了一半（`unknown outcome`）”，在修复协议配对后把真实状态透明地交给下一轮决策。
> - **外部状态加载前必须校验不变量与作用域**：磁盘文件也是不可信输入边界。先在局部变量中完成格式、工作区归属与消息配对状态机重放，全部合法后再切换内存状态，保证失败零污染。
{: .thought-box }

仓库中的 [`day07_test.go`](https://github.com/AraceaeDai/e-agent/blob/1caa07603f6d872c39fc2036bd688633065ace6b/go/day07_test.go) 直接构造了一份停在 `edit_file` 调用却没有回执的崩溃现场，验证 `/resume` 能准确缝合出 `unknown outcome` 的配对消息，且后续传入非法路径 `../x` 不会破坏已恢复的内存会话：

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

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出本章教学提交，运行崩溃恢复测试：

~~~sh
git worktree add --detach ../e-agent-ch04 1caa07603f6d
cd ../e-agent-ch04/go
go test -count=1 -v -run '^TestResume$' .
~~~

[查看本章完整源码（`1caa07603f6d`）](https://github.com/AraceaeDai/e-agent/tree/1caa07603f6d872c39fc2036bd688633065ace6b/go)

- [← 上一章（3/8）：35 行调度内核](/posts/coding-agent/ch-03/)
- [返回系列总览](/posts/coding-agent/)
- [下一章（5/8）：提示词分层与 Skills →](/posts/coding-agent/ch-05/)
{: .chapter-nav }
