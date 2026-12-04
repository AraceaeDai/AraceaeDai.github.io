// 第 8 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesAcrossResume(t *testing.T) {
	a := New()
	a.Root = t.TempDir()
	a.Dir = t.TempDir()
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(a.Root, "AGENTS.md"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	capture := func(x *Agent, s string) []Message {
		var seen []Message
		x.Model = func(_ context.Context, q Request) (Message, error) {
			seen = q.Messages
			return Message{Role: "assistant", Text: "先前选择 TestOld"}, nil
		}
		x.Ask(context.Background(), s)
		return seen
	}
	write("规则甲 使用 TestOld")
	first := capture(a, "如何验证")
	b := New()
	b.Root = a.Root
	b.Dir = a.Dir
	if !strings.HasPrefix(b.resume(a.ID), "resumed") {
		t.Fatal("resume failed")
	}
	write("规则乙 使用 TestNew")
	next := capture(b, "继续")
	if len(first) < 1 || len(next) != 4 || !strings.Contains(first[0].Text, "规则甲") || !strings.Contains(next[0].Text, "规则乙") || strings.Contains(next[0].Text, "规则甲") || !strings.Contains(next[2].Text, "TestOld") {
		t.Fatal(first, next)
	}
	for _, m := range next {
		t.Log(m.Role, m.Text)
	}
}
