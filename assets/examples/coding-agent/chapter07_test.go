// 第 7 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"strings"
	"testing"
)

func TestTwoWriters(t *testing.T) {
	a, b := New(), New()
	a.Dir = t.TempDir()
	b.Dir = a.Dir
	a.History = []Message{{Role: "user", Text: "共同起点"}, {Role: "assistant", Text: "收到"}}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(b.resume(a.ID), "resumed") {
		t.Fatal("resume failed")
	}
	a.History = append(a.History, Message{Role: "user", Text: "甲"}, Message{Role: "assistant", Text: "甲答"})
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	b.History = append(b.History, Message{Role: "user", Text: "乙"}, Message{Role: "assistant", Text: "乙答"})
	if err := b.save(); err != nil {
		t.Fatal(err)
	}
	c := New()
	c.Dir = a.Dir
	if !strings.HasPrefix(c.resume(a.ID), "resumed") || len(c.History) != 4 || c.History[2].Text != "乙" {
		t.Fatal(c.History)
	}
	t.Logf("disk=%+v first=%+v", c.History, a.History)
}
