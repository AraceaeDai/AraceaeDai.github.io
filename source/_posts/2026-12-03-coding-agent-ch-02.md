---
title: "从零写一个 Coding Agent（2/8）· 给程序装上手：工具、审批与工作区操作"
date: 2026-12-15 10:02:00
description: "给终端聊天程序补齐工具执行层：用 Go 实现工具注册表、JSON Schema 参数校验、高风险操作人工审批，以及防越界读取、防覆盖编辑和带超时的命令执行。"
categories:
  - 从零写一个 Coding Agent
  - 1 · 搭出最小闭环
tags:
  - Go
  - Coding Agent
  - Tool Calling
category_bar: true
mermaid: true
disableNunjucks: true
permalink: /posts/coding-agent/ch-02/
---

[从零写一个 Coding Agent](/posts/coding-agent/) · 第 2 章，共 8 章 · [动手验证](#run-example)

## 这一章要做什么，为什么要先做它
{:#goal}

上一章写完的程序已经能和模型多轮聊天了，但它还只能动嘴、不能动手：它看不到你的代码目录，改不了文件，也跑不了 `go test`。

这一章我们还不急着把它接进自动循环，而是先把**工具执行层**独立建好并测稳（对应提交 `e19541a95365`）。具体要做两件事：

1. **立规矩（`tools.go`）**：定义工具怎么注册、怎么生成发给模型的参数清单、收到模型传来的 JSON 参数后怎么校验，以及有风险的操作怎么经过人工审批才放行。
2. **造工具（`workspace.go`）**：实现 Coding Agent 最常用的四个本地工作区工具——`search`、`read_file`、`edit_file` 和 `run_command`。

之所以先把工具层单独写扎实，是因为**模型传过来的参数永远是不可信的**。模型可能漏传必填字段、把整数传成字符串、把路径拼成 `../../.ssh/id_rsa`，或者在你审批的几秒钟里文件刚好被别人改过了。把这些防线全锁在工具层内部，下一章接入主循环时，循环本身就能保持干净。

## 工具注册表与执行管线：`tools.go`
{:#registry}

先看一个工具调用长什么样。当模型想调用本地工具时，它发回来的不是函数指针，而是一段带编号的 JSON——名字是什么、参数字符串长什么样（见 [go/tools.go](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/tools.go)）：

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

注意 `Tool` 里的两个关键字段：`Risk` 标明这个工具是否会改动外部世界（读文件和搜索是 `false`，改文件和跑命令是 `true`）；`Preview` 则是可选的预览函数——比如 `edit_file` 在问你同不同意之前，会先生成一段带 `- 旧代码 / + 新代码` 的 diff，让你看清到底要改哪一行，而不是盯着一坨转义后的 JSON 猜。

每次收到一条 `Call`，`Registry.Exec` 都严格按同一条五步管线执行，任何一步没过就立刻返回一条带对应 `c.ID` 的错误消息，绝不跳过检查：

```mermaid
flowchart LR
    C["收到 Call(ID, Name, Arguments)"] --> F{"工具是否存在？"}
    F -->|"否"| E1["error: unknown tool"]
    F -->|"是"| V{"ID 非空、JSON 合法<br/>且通过 Schema 校验？"}
    V -->|"否"| E2["error: invalid arguments"]
    V -->|"是"| R{"Risk == true ?"}
    R -->|"是"| P["生成 Preview（如有）<br/>调用 approve 询问用户"]
    P -->|"拒绝或无回调"| E3["error: denied"]
    P -->|"同意"| X["检查 ctx.Err() 后<br/>执行 Tool.Run"]
    R -->|"否"| X
    X -->|"执行失败"| E4["error: err"]
    X -->|"成功"| OK["返回 Message{Role: tool, ID: c.ID, Text: v}"]
```

*图 1：`Registry.Exec` 的执行管线。无论失败还是拒绝，都会回传绑定了 `c.ID` 的 `tool` 消息。*

看 [go/tools.go](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/tools.go) 里的核心实现：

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

这段 30 来行的代码里藏着三个很讲究的设计细节：

- **默认拒绝（Fail-Closed）**：只要 `t.Risk` 为 `true`，如果调用方忘了传 `approve` 回调（`approve == nil`），直接返回 `error: denied`，绝不会因为没配审批函数就偷偷放行。
- **区分三种失败语义**：参数没过校验报 `invalid arguments`，用户点了拒绝报 `denied`，真跑起来挂了报具体错误。因为这些文本后面都会原封不动回传给模型，把原因说清楚，模型才知道“参数错了该重传”，还是“用户不让改，应该停下来换方案”。
- **Schema 校验拒绝多余字段，且定义顺序稳定**：`schema()` 生成的 JSON Schema 默认带 `additionalProperties: false`，模型瞎编不存在的参数会被 `valid()` 拦下来；`Definitions()` 生成工具清单前先按名称 `sort.Strings`，保证每次发给模型的工具顺序完全一致（这对稳定测试和利用模型 Prompt Cache 都很有帮助）。

## 为什么不只给一个 `bash`，还要拆出专用文件工具
{:#workspace}

不少人写第一个 Agent 时会想：给模型一个 `run_command` 跑 shell 命令，读文件用 `cat`，搜代码用 `grep`，改文件用 `sed`，不就全搞定了吗？

真用起来就会发现 `bash` 当万能工具非常脆弱：一个 `cat` 碰到大文件能瞬间把上下文撑爆；用 `sed` 或 shell 重定向改带引号、换行符的 Go 代码，极易因为转义出错把整份源文件写坏；而且光看一条复杂的 shell 命令，审批时人眼很难一眼看清它到底改了哪几行。

所以 [go/workspace.go](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/workspace.go) 把本地操作拆成了四个职责分明的工具：

- **`search`（只读，`Risk: false`）**：按字面量搜索工作区文本，跳过隐藏目录（如 `.git`）和 `.env*` 敏感文件。
- **`read_file`（只读，`Risk: false`）**：按行号范围读文件，并把整份内容的 SHA-256 哈希写在第一行（`version <sha256>`）。
- **`edit_file`（写入，`Risk: true`）**：必须拿着 `read_file` 拿到的 `version` 来做**精确唯一替换**，审批前先展示 diff，写入前再复查一次版本。
- **`run_command`（执行，`Risk: true`）**：直接传 `argv` 字符串数组执行命令（不套 `sh -c`，避免 shell 注入），带 2 分钟超时和退出码回传。

### 细节 1：用 Go 1.24+ 的 `os.OpenRoot` 关住路径越界

以前在 Go 里防路径穿越（比如模型传一个 `../../../etc/passwd` 或者目录里藏了指向工作区外的软链接），通常要手写 `filepath.Clean` 再判断前缀，既繁琐又防不住符号链接绕过。

Go 1.24 标准库新增了 `os.OpenRoot`，正好派上用场。看 `read` 和原子写入 `replace` 的写法：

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

`os.OpenRoot(d)` 直接在操作系统层面把访问范围锁死在工作区根目录 `d` 内，任何 `../` 或跨出根目录的符号链接都会被底层拒绝；`Lstat` 再拦掉目录、设备文件和超过 4 MiB 的大文件。写入时 `replace` 则先在同一目录下建临时文件、写完 `f.Sync()` 刷盘后再 `r.Rename` 原子替换，哪怕写到一半断电，原文件也不会变成写了一半的残骸。

另外，所有工具输出最后都过一遍 `clip(s)`，超过 `16000` 字节自动截断并标上 `[truncated]`，防止一个庞大的测试日志把上下文瞬间撑爆。

### 细节 2：审批等待期间文件被别人改了怎么办？（乐观锁复查）

想象这样一个真实场景：Agent 读了 `add.go`，算好要把 `a - b` 改成 `a + b`，终端弹出 `Approve? [y/N]` 等你确认。你先切到 IDE 里顺手改了点别的东西并保存，过了十秒回来敲了个 `y`。

如果 `edit_file` 傻傻地照旧内容覆盖写入，你刚才在 IDE 里的改动就被无声无息冲掉了。

看 `workspace.go` 里 `edit` 是怎么防住这件事的：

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

这里把 `edit(p, false)` 挂在 `Preview` 上，把 `edit(p, true)` 挂在 `Run` 上——也就是说，**审批前检查一次，用户点了 `y` 真正落盘前还会重新读盘再检查一次！**

而且检查条件有两条：
1. `hash(s) != p["version"]`：只要文件内容在 `read_file` 之后发生过任何变化，哈希立刻对不上，直接报错让模型重读。
2. `strings.Count(s, old) != 1`：待替换的片段在文件里必须**精确出现且仅出现一次**。如果文件里有三处 `return 0`，模型只传了个 `"return 0"`，程序绝不瞎猜该改哪一处，逼着模型带足上下文再提一次修改。

### 细节 3：`run_command` 怎么区分“命令跑失败”和“命令根本没跑起来”

跑测试时，`go test` 返回退出码 `1` 不是工具崩溃，而是极有价值的正常观测结果——模型正需要看这坨报错去修代码。所以 `run_command` 专门判断了 `cmd.ProcessState`：

~~~go
e := cmd.Run()
if ctx.Err() != nil {
	return "", ctx.Err()
}
if e != nil && cmd.ProcessState == nil {
	return "", e
}
return encode(Args{
	"exit":   cmd.ProcessState.ExitCode(),
	"stdout": clip(out.String()),
	"stderr": clip(errout.String()),
}), nil
~~~

只要进程真的启动并退出了（`cmd.ProcessState != nil`），哪怕退出码是非零，也把 `exit`、`stdout`、`stderr` 打包成 JSON 正常返回；只有像超时取消（`ctx.Err() != nil`）或命令二进制压根找不到（`ProcessState == nil`）时，才作为工具执行错误返回。

> **对照正式代码**
> 上述单包实现来自提交 [`e19541a95365`](https://github.com/AraceaeDai/e-agent/commit/e19541a953651d93217215c6699dbc769e114675)。在最新多包工程版中，这部分拆成了 [`go/sdk/tool/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/tool)、[`go/sdk/policy/`](https://github.com/AraceaeDai/e-agent/tree/main/go/sdk/policy)、[`go/tools/file/`](https://github.com/AraceaeDai/e-agent/tree/main/go/tools/file)、[`go/tools/shell/`](https://github.com/AraceaeDai/e-agent/tree/main/go/tools/shell) 和 [`go/workspace/local/`](https://github.com/AraceaeDai/e-agent/tree/main/go/workspace/local)，还补上了 `.gitignore` 规则过滤和更细的审批策略。

## 用测试复现“审批期间文件被改”和“路径越界”
{:#test}

仓库里的 [go/day04_test.go](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/day04_test.go) 验证了重名注册拦截、缺参数拦截和无审批回调默认拒绝；[go/day05_test.go](https://github.com/AraceaeDai/e-agent/blob/e19541a953651d93217215c6699dbc769e114675/go/day05_test.go) 则用不到 15 行代码，精准复现了刚才说的“审批途中文件被外部修改”冲突：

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
	// 模拟用户在审批回调执行期间，外部把文件内容改成了 "other"
	m := r.Exec(context.Background(), c, func(string) bool {
		os.WriteFile(p, []byte("other"), 0600)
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

注意 `approve` 回调里那句 `os.WriteFile(p, []byte("other"), 0600)`：它在 `Preview` 通过之后、真正的 `Run` 写入之前把文件悄悄改掉了，最终 `Run` 复查哈希立刻抓现行并返回 `reread`，后面还顺手测了一把 `read(d, "../x")` 越界拦截。

## 动手跑一遍
{:#run-example}

在 [e-agent 仓库](https://github.com/AraceaeDai/e-agent)根目录切出本章提交，运行工具注册与工作区编辑测试：

~~~sh
git worktree add --detach ../e-agent-ch02 e19541a95365
cd ../e-agent-ch02/go
go test -count=1 -v -run '^(TestRegistry|TestEdit)$' .
~~~

[查看本章完整源码（`e19541a95365`）](https://github.com/AraceaeDai/e-agent/tree/e19541a953651d93217215c6699dbc769e114675/go)

> 对应渐进提交：工具契约与审批 [`87b15639c084`](https://github.com/AraceaeDai/e-agent/commit/87b15639c084fe37905df23d8ae52ef07ebda43d)、工作区工具集 [`e19541a95365`](https://github.com/AraceaeDai/e-agent/commit/e19541a953651d93217215c6699dbc769e114675)。

到现在，我们左手有第 1 章写好的多轮对话模型接口，右手有第 2 章写好的安全工具箱，但两边还没连起来。下一章，我们只加 35 行代码，把它们串成真正的 Agent Loop。

---

[第 1 章 · 终端多轮聊天程序](/posts/coding-agent/ch-01/) · [系列目录](/posts/coding-agent/) · [第 3 章 · 35 行 Agent Loop](/posts/coding-agent/ch-03/)
