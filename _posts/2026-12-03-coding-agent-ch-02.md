---
layout: post
title: "从零写一个 Coding Agent（2/8）· 工具与安全边界：注册表契约、审批门控与工作区沙箱"
date: 2026-12-04 17:00:00 +0800
categories: [Coding Agent]
tags: [go, coding-agent, architecture, security, sandbox]
description: "将大模型的工具调用视为不可信输入，构建四层安全执行架构：统一注册表契约、JSON Schema 严格校验、Fail-Closed 人工审批门控，以及基于 os.OpenRoot 与内容哈希乐观锁的工作区沙箱。"
mermaid: true
render_with_liquid: false
permalink: /posts/coding-agent/ch-02/
---

[← 返回系列总览](/posts/coding-agent/) · 第 2 / 8 章 · [分层架构](#architecture) · [注册表管线](#registry) · [工作区沙箱](#workspace) · [思想小结](#summary) · [动手验证](#run-example)
{: .series-bar }

> **本章导读**
>
> - **架构位置**：位于调度内核与本地操作系统之间的**工具契约与工作区沙箱层**。
> - **解决的问题**：第 1 章的程序只会对话，无法触碰代码库。在把执行权限开放给大模型之前，如何防止幻觉参数、目录穿越越界、并发覆盖他人修改以及未经授权的危险命令？
> - **核心设计思想**：模型参数零信任；专用工具优于万能 `bash`；高危操作默认拒绝（Fail-Closed）；用 `os.OpenRoot` 做内核级路径隔离，用 SHA-256 内容哈希做跨审批窗口的乐观并发控制。
> - **源码落点**：`tools.go`、`workspace.go`（教学提交 [`e19541a95365`](https://github.com/AraceaeDai/e-agent/tree/e19541a953651d93217215c6699dbc769e114675/go)）。
{: .chapter-guide }

## 零信任前提下的工具子系统架构
{:#architecture}

赋予大模型操作本地机器的能力时，最根本的架构前提只有一句话：**模型发来的每一条工具调用，本质上都是不可信的外部输入。**

模型可能编造不存在的字段、把路径拼成 `../../.ssh/id_rsa`、在多处相同代码片段中模糊替换，甚至在你盯着屏幕思考是否批准的那十秒钟里，目标文件已经被你在 IDE 中顺手改过了。因此，在把工具接入第 3 章的自动循环之前，必须先建立一套独立封闭的**四层防御执行架构**：

```mermaid
flowchart TB
    CALL["模型输出不可信调用<br/>Call(ID, Name, JSON Arguments)"]

    subgraph L1["1. 注册表与契约校验层（tools.go）"]
        REG["Registry 工具字典<br/>防重名注册 · 字典序稳定导出 Definitions()"]
        SCHEMA["严格 JSON Schema 校验<br/>必填检查 · 类型匹配 · 禁止多余字段"]
        REG --> SCHEMA
    end

    subgraph L2["2. 风险分级与人工门控层（tools.go）"]
        RISK{"Risk == true ?"}
        PREV["Preview 变更预览器<br/>生成可读 Diff 替代原始 JSON"]
        GATE["Approve 人工确认门控<br/>无回调或拒绝一律 Fail-Closed"]
        RISK -->|"高危写/执行"| PREV --> GATE
    end

    subgraph L3["3. 内核级沙箱与并发控制层（workspace.go）"]
        ROOT["os.OpenRoot(dir) 操作系统级目录锁<br/>阻断 ../ 穿越与外部软链接逃逸"]
        OCC["SHA-256 版本哈希乐观锁 + 唯一匹配<br/>原子临时文件 Sync + Rename 替换"]
        CLIP["16 KB 输出截断器 clip()<br/>防止超大日志撑爆模型上下文"]
    end

    subgraph L4["4. 四个正交专用工具（workspace.go）"]
        T1["search（只读）<br/>跳过隐藏目录与 .env*"]
        T2["read_file（只读）<br/>行段读取 + 输出内容哈希"]
        T3["edit_file（高危）<br/>双重哈希复查 + 精确替换"]
        T4["run_command（高危）<br/>argv 直传禁 Shell + 2m 超时"]
    end

    CALL --> REG
    SCHEMA --> RISK
    RISK -->|"只读低危"| L4
    GATE -->|"用户批准"| L4
    L4 --> L3
```

*图 1：从不可信模型参数到本地文件系统的四层工具安全架构*

### 为什么拆出专用工具，而不只给一个万能 `bash`

初学者写 Agent 时常有一个诱人的想法：只注册一个 `run_command` 跑任意 Shell，让模型自己调 `grep`、`cat` 和 `sed`，代码量岂不是省了一大半？

在工程实践中，把所有操作塞进 `bash` 会同时破坏**安全性、可观测性与上下文经济性**：

| 对比维度 | 只给一个万能 `bash` | 拆分为 `search` / `read_file` / `edit_file` / `run_command` |
| --- | --- | --- |
| **风险边界与审批成本** | 读文件（`cat`）和删库走同一个高危入口，要么步步弹窗烦死用户，要么放开白名单埋下注入隐患 | 读写彻底分流：`search` 与 `read_file` 免审批顺畅探查，只有 `edit_file` 与 `run_command` 触发人工门控 |
| **代码修改可靠性** | 用 `sed` 或多行重定向修改含引号、反斜杠、缩进的源码极易因转义错误损坏文件，且无并发保护 | 直接在内存做精确字符串匹配，强制要求 `version` 哈希一致且唯一命中，杜绝盲改与转义事故 |
| **人类审批可读性** | 终端只显示一长串夹杂管道与转义符的 Shell 命令，人眼难以迅速判断影响范围 | `edit_file` 通过 `Preview` 直接渲染清晰的 `- 旧代码 / + 新代码` Diff |
| **防注入与输出保护** | 拼接 `sh -c` 天然暴露于分号、反引号命令注入；`cat` 大文件瞬间打爆窗口 | `run_command` 直接传 `argv` 数组不经 Shell 解释；文件限制 `<= 4 MiB` 且输出统一 `16 KB` 封顶 |

## 工具契约与默认拒绝管线：`tools.go`
{:#registry}

先看 [`go/tools.go`](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/tools.go) 中的核心契约定义与 `Registry.Exec` 管线：

~~~go
type Args = map[string]any
type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}
type Call struct {
	ID   string   `json:"id"`
	Type string   `json:"type"`
	Fn   Function `json:"function"`
}
type Tool struct {
	Source, Description string
	Schema              Args
	Risk                bool
	Run                 func(context.Context, Args) (string, error)
	Preview             func(Args) (string, error)
}
type Registry map[string]Tool
~~~

每当收到一条 `Call`，`Registry.Exec` 都严格按五步顺序通关，任何一步被拦截都会返回绑定了原 `c.ID` 的结构化错误消息：

```mermaid
flowchart LR
    C["Call(ID, Name, Args)"] --> S1{"1. 工具已注册？"}
    S1 -->|"否"| E1["tool 消息: error: unknown tool"]
    S1 -->|"是"| S2{"2. ID 非空且通过<br/>严格 Schema 校验？"}
    S2 -->|"否"| E2["tool 消息: error: invalid arguments"]
    S2 -->|"是"| S3{"3. Risk == true ?"}
    S3 -->|"是"| S4{"4. Preview 生成成功<br/>且 Approve 返回 true？"}
    S4 -->|"否 / 无回调"| E3["tool 消息: error: denied"]
    S4 -->|"是"| S5["5. 检查 ctx.Err()<br/>执行 Tool.Run"]
    S3 -->|"否"| S5
    S5 -->|"失败"| E4["tool 消息: error: 具体原因"]
    S5 -->|"成功"| OK["tool 消息: 正常输出文本"]
```

*图 2：`Registry.Exec` 的五步防御管线与错误语义分流*

对应源码只有 35 行，却把安全策略收得滴水不漏：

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

注意三个面向大模型交互的设计巧思：

- **高危默认拒绝（Fail-Closed）**：只要 `t.Risk` 为 `true`，当调用方未注入 `approve` 回调（`approve == nil`）时一律拒绝，防止测试代码或新接入的 SDK 宿主因漏配回调而静默放行高危动作。
- **把失败原因转化成模型可理解的纠错信号**：参数校验不通过返回 `invalid arguments`（提示模型修正 JSON 重试），用户拒绝返回 `denied`（提示模型放弃该动作并另寻方案），避免模型在已被用户否决的操作上盲目死磕。
- **契约严苛输入、稳定导出**：内部 `schema()` 统一开启 `additionalProperties: false` 拦截模型臆造字段；`Definitions()` 导出工具列表前先按名称字典序排序，确保每次请求的 Prompt 前缀字节完全一致，最大化命中推理服务的 **Prompt Cache**。

## 工作区沙箱与乐观并发控制：`workspace.go`
{:#workspace}

在 [`go/workspace.go`](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/workspace.go) 中，文件与进程操作围绕三条系统级安全机制落地。

### 1. 内核级目录隔离与原子落盘

传统基于字符串前缀（`filepath.Clean`）的路径检查很难彻底防住工作区内指向外部敏感目录的符号链接逃逸。这里直接使用 Go 1.24 标准库引入的 `os.OpenRoot(d)`，在操作系统句柄层将所有读写死死锁在工作区根目录 `d` 内部：

~~~go
func read(d, p string) (string, error) {
	r, e := os.OpenRoot(d)
	if e != nil {
		return "", e
	}
	defer r.Close()
	i, e := r.Lstat(p)
	if e != nil {
		return "", e
	}
	if !i.Mode().IsRegular() || i.Size() > 4<<20 {
		return "", errors.New("expected regular file <=4 MiB")
	}
	b, e := r.ReadFile(p)
	return string(b), e
}
~~~

写入函数 `replace` 同样基于 `os.OpenRoot`，采用经典的**同目录临时文件 → `Sync()` 刷盘 → `Rename()` 原子替换**三步法，保证进程在任意时刻崩溃都不会在磁盘上留下写了一半的损坏源码。

### 2. 跨人工审批窗口的双重乐观锁（Optimistic Concurrency Control）

`edit_file` 需要人工审批，这在时间线上引入了一个长达数秒甚至数分钟的并发窗口：模型先读文件，终端挂起等用户敲 `y`，期间用户完全可能在外部编辑器里修改了同一个文件。

为此，`read_file` 返回文本时会在首行附上整份文件的 SHA-256 摘要（`version <sha256>`）；而 `edit_file` 将同一个校验闭包分别挂载到审批前的 `Preview`（`write=false`）和审批后的 `Run`（`write=true`）两个阶段：

```mermaid
sequenceDiagram
    participant LLM as 模型
    participant Tool as read_file / edit_file
    participant User as 用户（终端 + IDE）
    participant Disk as 工作区磁盘文件

    LLM->>Tool: 1. read_file("add.go")
    Tool->>Disk: 读取内容，计算哈希 V1
    Tool-->>LLM: 返回源码 + "version V1"
    LLM->>Tool: 2. edit_file(path, version=V1, old, new)
    Tool->>Disk: [Preview 阶段] 首次核对 hash == V1 且 old 唯一出现
    Tool->>User: 展示 Diff，挂起等待 Approve? [y/N]
    Note over User,Disk: 并发窗口：用户在 IDE 中修改并保存了 add.go（磁盘变为 V2）
    User-->>Tool: 切回终端输入 y 批准
    Tool->>Disk: [Run 阶段] 落盘前二次重读并复查 hash == V1
    Disk-->>Tool: 发现当前哈希为 V2 != V1
    Tool-->>LLM: 拒绝覆盖，返回 "error: version or match conflict, reread"
```

*图 3：`edit_file` 在预览与落盘两阶段的双重哈希乐观锁校验*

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

同时要求 `strings.Count(s, old) == 1`（待替换片段在全文精确出现一次），逼迫模型在遇到重复代码时主动补充上下文行，彻底消除了“改错同名分支”的隐患。

### 3. 命令执行：把“测试未通过”与“工具故障”分开建模

对于 Coding Agent 来说，`go test` 返回退出码 `1` 并非工具异常，而是定位 Bug 最核心的观测证据。因此 `run_command` 只要确认子进程已经正常启动并结束（`cmd.ProcessState != nil`），就会将非零 `exit`、`stdout` 和 `stderr` 一并封装为正常的 JSON 数据返回给模型；只有命令二进制不存在或触发 2 分钟上下文超时，才作为执行错误上报。

> **对照主分支多包架构**：在最新工程版中，上述能力已按职责解耦为 [`go/sdk/tool/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/tool)（工具契约）、[`go/sdk/policy/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/policy)（细粒度审批策略）、[`go/tools/file/`](https://github.com/AraceaeDai/e-agent/tree/main/go/tools/file)、[`go/tools/shell/`](https://github.com/AraceaeDai/e-agent/tree/main/go/tools/shell) 与 [`go/workspace/local/`](https://github.com/AraceaeDai/e-agent/tree/main/go/workspace/local)（补齐了 `.gitignore` 感知过滤）。

## 本章核心设计思想小结
{:#summary}

> **设计思想沉淀**
>
> - **对模型零信任，把安全约束下沉到确定性代码**：永远假设模型会传错类型、越界读路径或在歧义位置盲目替换。把 Schema 门禁、`os.OpenRoot` 目录句柄锁和唯一匹配校验封在工具层内部，上层循环就无需背负安全心智负担。
> - **按风险粒度拆分原语，默认拒绝（Fail-Closed）**：把高频只读探查与低频高危写入拆成独立原语，既赋予模型顺畅阅读代码库的自由，又确保每一次外部副作用都在人类可读的 Diff 预览下显式放行。
> - **跨交互等待的操作必须带乐观锁**：凡是中间穿插了人工审批或异步等待的写操作，“读取时的世界”与“落盘时的世界”都可能已经不一致。用内容哈希在落盘前最后一刻做二次复查，是防止静默覆盖用户代码的最低成本方案。
{: .thought-box }

仓库中的 [`day05_test.go`](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/day05_test.go) 用一个极简回调直接在内存里验证了上述并发窗口——在 `approve` 审批函数内部偷偷改写磁盘文件，`edit_file` 立即捕获版本失配并拒绝落盘，同时验证了 `../x` 路径穿越拦截：

~~~go
func TestEdit(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "x")
	os.WriteFile(p, []byte("bad"), 0600)
	r := Registry{}
	Workspace(r, d)
	c := call("a", "edit_file", encode(Args{
		"path": "x", "version": hash("bad"), "old": "bad", "new": "good",
	}))
	m := r.Exec(context.Background(), c, func(string) bool {
		os.WriteFile(p, []byte("other"), 0600) // 模拟用户审批期间外部修改了文件
		return true
	})
	if !strings.Contains(m.Text, "reread") {
		t.Fatal(m)
	}
	if _, e := read(d, "../x"); e == nil {
		t.Fatal()
	}
}
~~~

## 动手验证
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录检出本章教学提交，运行注册表契约与工作区并发冲突测试：

~~~sh
git worktree add --detach ../e-agent-ch02 e19541a95365
cd ../e-agent-ch02/go
go test -count=1 -v -run '^(TestRegistry|TestEdit)$' .
~~~

[查看本章完整源码（`e19541a95365`）](https://github.com/AraceaeDai/e-agent/tree/e19541a953651d93217215c6699dbc769e114675/go)

- [← 上一章（1/8）：对话基座](/posts/coding-agent/ch-01/)
- [返回系列总览](/posts/coding-agent/)
- [下一章（3/8）：35 行调度内核 →](/posts/coding-agent/ch-03/)
{: .chapter-nav }
