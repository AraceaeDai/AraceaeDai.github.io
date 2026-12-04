// 第 4 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"strings"
	"testing"
)

func TestRejectBeforeApproval(t *testing.T) {
	r := Registry{}
	var trace []string
	err := r.Add("count", Tool{Risk: true, Schema: schema("n:integer"), Run: func(context.Context, Args) (string, error) { trace = append(trace, "run"); return "ok", nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args  string
		allow bool
		want  string
	}{{"{}", true, ""}, {`{"n":1.5}`, true, ""}, {`{"n":2}`, false, "approve"}, {`{"n":2}`, true, "approve run"}} {
		trace = nil
		m := r.Exec(context.Background(), call("x", "count", tc.args), func(string) bool { trace = append(trace, "approve"); return tc.allow })
		if m.ID != "x" || strings.Join(trace, " ") != tc.want {
			t.Fatal(tc, m, trace)
		}
		t.Log(tc.args, m.Text, trace)
	}
}
