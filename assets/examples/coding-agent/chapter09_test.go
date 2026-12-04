// 第 9 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"strings"
	"testing"
)

func TestSkillOnFailedAttempt(t *testing.T) {
	a := New()
	a.Dir = t.TempDir()
	a.Root = t.TempDir()
	a.Pending = &Skill{Name: "review", Body: "独有标记甲", Version: "v1"}
	var seen []string
	a.Model = func(_ context.Context, q Request) (Message, error) {
		seen = append(seen, q.Messages[0].Text)
		return Message{}, context.DeadlineExceeded
	}
	a.Ask(context.Background(), "请审查")
	if a.Pending != nil || len(a.Used) != 1 || len(a.History) != 0 {
		t.Fatal(a.Session)
	}
	a.Ask(context.Background(), "请审查")
	if len(seen) != 2 || !strings.Contains(seen[0], "独有标记甲") || strings.Contains(seen[1], "独有标记甲") {
		t.Fatal(seen)
	}
	t.Logf("attempts=%d used=%d history=%d", len(seen), len(a.Used), len(a.History))
}
