// 第 6 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"strings"
	"testing"
)

func TestBatchRejectedAsAWhole(t *testing.T) {
	a := New()
	runs := 0
	if e := a.Tools.Add("probe", Tool{Schema: schema(""), Run: func(context.Context, Args) (string, error) { runs++; return "ok", nil }}); e != nil {
		t.Fatal(e)
	}
	a.Model = func(context.Context, Request) (Message, error) {
		return Message{Role: "assistant", Calls: []Call{call("same", "probe", "{}"), call("same", "probe", "{}")}}, nil
	}
	answer := a.Ask(context.Background(), "练习")
	if !strings.Contains(answer, "duplicate") || runs != 0 {
		t.Fatal(answer, runs)
	}
	t.Log(answer, runs)
}
