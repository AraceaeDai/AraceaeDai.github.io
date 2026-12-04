// 第 13 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"strings"
	"testing"
)

func TestHookComposition(t *testing.T) {
	a := New()
	var trace []string
	note := func(s string) { trace = append(trace, s) }
	p := Plugin{Tools: Registry{"probe": {Schema: schema(""), Run: func(context.Context, Args) (string, error) { note("run"); return "ok", nil }}}}
	p.Before = func(Call) error { note("before1"); return nil }
	p.After = func(Message) error { note("after1"); return nil }
	q := Plugin{Before: func(Call) error { note("before2"); return nil }, After: func(Message) error { note("after2"); return nil }}
	for _, v := range []Plugin{p, q} {
		if e := a.Enable(v); e != nil {
			t.Fatal(e)
		}
	}
	a.Approve = func(string) bool { note("approve"); return true }
	m := a.execute(context.Background(), call("x", "probe", "{}"))
	got := strings.Join(trace, " ")
	if m.Text != "ok" || got != "before1 before2 approve run after1 after2" {
		t.Fatal(got, m)
	}
	t.Log(got)
}
