// 第 12 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTwoPressureSignals(t *testing.T) {
	a := New()
	a.Window = 4000
	a.Reserve = 100
	a.History = []Message{{Role: "user", Text: strings.Repeat("早期日志", 8000)}, {Role: "assistant", Text: "查过了"}, {Role: "user", Text: "最近问题"}, {Role: "assistant", Text: "继续"}}
	ordinary, summaries := 0, 0
	a.Model = func(_ context.Context, q Request) (Message, error) {
		if len(q.Tools) == 0 {
			summaries++
			return Message{Role: "assistant", Text: "旧日志已核对"}, nil
		}
		ordinary++
		return Message{}, ErrWindow
	}
	q := append(append([]Message{}, a.History...), Message{Role: "user", Text: "下一步"})
	_, err := a.complete(context.Background(), Message{Role: "system", Text: "练习"}, q)
	if !errors.Is(err, ErrWindow) || ordinary != 1 || summaries != 1 || a.Cut != 2 {
		t.Fatalf("ordinary=%d summaries=%d cut=%d err=%v", ordinary, summaries, a.Cut, err)
	}
	t.Log(err)
}
