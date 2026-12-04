// 第 11 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"strings"
	"testing"
)

func TestCompactAfterRestart(t *testing.T) {
	a := New()
	a.Dir = t.TempDir()
	a.Root = t.TempDir()
	pair := func(q, r string) []Message { return []Message{{Role: "user", Text: q}, {Role: "assistant", Text: r}} }
	a.History = append(pair("第一轮", strings.Repeat("旧长输出", 400)), pair("第二轮", strings.Repeat("中段", 300))...)
	a.Model = func(context.Context, Request) (Message, error) {
		return Message{Role: "assistant", Text: "摘要甲"}, nil
	}
	if e := a.compact(context.Background()); e != nil {
		t.Fatal(e)
	}
	b := New()
	b.Root = a.Root
	b.Dir = a.Dir
	if !strings.HasPrefix(b.resume(a.ID), "resumed") {
		t.Fatal("resume failed")
	}
	b.History = append(b.History, pair("第三轮", "保留原文")...)
	b.Model = func(_ context.Context, q Request) (Message, error) {
		s := q.Messages[len(q.Messages)-1].Text
		if !strings.Contains(s, "摘要甲") || !strings.Contains(s, "中段") || strings.Contains(s, "旧长输出") || strings.Contains(s, "第三轮") {
			t.Fatal("wrong coverage")
		}
		return Message{Role: "assistant", Text: "摘要乙"}, nil
	}
	if e := b.compact(context.Background()); e != nil {
		t.Fatal(e)
	}
	if b.Cut != 4 || len(b.History) != 6 || len(b.view(b.History)) != 3 {
		t.Fatal("wrong boundary")
	}
	t.Logf("cut=%d archive=%d view=%d", b.Cut, len(b.History), len(b.view(b.History)))
}
