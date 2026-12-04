// 第 3 章练习。请放在本章对应提交的 go 模块根目录。
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type lessonStep struct {
	message Message
	err     error
}

type recorder struct {
	seen  [][]Message
	steps []lessonStep
}

func (r *recorder) complete(ctx context.Context, q Request) (Message, error) {
	r.seen = append(r.seen, slices.Clone(q.Messages))
	if err := ctx.Err(); err != nil {
		return Message{}, err
	}
	if len(r.steps) == 0 {
		return Message{}, errors.New("unexpected model call")
	}
	step := r.steps[0]
	r.steps = r.steps[1:]
	return step.message, step.err
}

func user(text string) Message {
	return Message{Role: "user", Text: text}
}

func assistant(text string) Message {
	return Message{Role: "assistant", Text: text}
}

func answer(text string) lessonStep {
	return lessonStep{message: assistant(text)}
}

func TestTwoTurns(t *testing.T) {
	ctx := context.Background()
	a := New()
	r := &recorder{steps: []lessonStep{
		answer("收到"),
		answer("青柠七号"),
	}}
	a.Model = r.complete

	first := "练习项目叫青柠七号"
	next := "项目叫什么"
	a.Ask(ctx, first)
	a.Ask(ctx, next)

	if len(r.seen) != 2 {
		t.Fatalf("calls=%d", len(r.seen))
	}
	if !slices.Equal(r.seen[0], []Message{user(first)}) {
		t.Fatalf("first request=%+v", r.seen[0])
	}
	want := []Message{user(first), assistant("收到"), user(next)}
	if !slices.Equal(r.seen[1], want) {
		t.Fatalf("second request=%+v", r.seen[1])
	}
	want = append(want, assistant("青柠七号"))
	if !slices.Equal(a.History, want) {
		t.Fatalf("history=%+v", a.History)
	}
}

func checkMessages(t *testing.T, got, want []Message) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("length=%d want=%d, got=%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("message[%d]=%+v want=%+v", i, got[i], want[i])
		}
	}
}

func TestRetrySameQuestion(t *testing.T) {
	ctx := context.Background()
	a := New()
	r := &recorder{steps: []lessonStep{
		answer("先看断言"),
		{err: context.DeadlineExceeded},
		answer("看 TestAdd 的期望值"),
	}}
	a.Model = r.complete
	a.Ask(ctx, "加法测试失败")
	before := slices.Clone(a.History)
	checkMessages(t, before, []Message{
		user("加法测试失败"), assistant("先看断言"),
	})

	q := "具体看哪里"
	got := a.Ask(ctx, q)
	if got != context.DeadlineExceeded.Error() {
		t.Fatalf("unexpected failure text %q", got)
	}
	checkMessages(t, a.History, before)

	a.Ask(ctx, q)
	if len(r.seen) != 3 {
		t.Fatalf("calls=%d", len(r.seen))
	}
	expected := append(slices.Clone(before), user(q))
	checkMessages(t, r.seen[1], expected)
	checkMessages(t, r.seen[2], expected)
	checkMessages(t, a.History, append(expected, assistant("看 TestAdd 的期望值")))
}

func TestFirstFailureThenDifferentQuestion(t *testing.T) {
	a := New()
	r := &recorder{steps: []lessonStep{
		{err: errors.New("offline")},
		answer("运行 go test"),
	}}
	a.Model = r.complete
	ctx := context.Background()

	a.Ask(ctx, "刚才的问题先不用管")
	if len(a.History) != 0 {
		t.Fatal("first failure left history")
	}
	a.Ask(ctx, "如何运行测试")
	checkMessages(t, r.seen[1], []Message{user("如何运行测试")})
	checkMessages(t, a.History, []Message{
		user("如何运行测试"), assistant("运行 go test"),
	})
}

func TestIntentionalRepeat(t *testing.T) {
	a := New()
	r := &recorder{steps: []lessonStep{
		answer("先检查输入"),
		answer("再检查期望值"),
	}}
	a.Model = r.complete
	ctx := context.Background()
	a.Ask(ctx, "还有吗")
	a.Ask(ctx, "还有吗")

	checkMessages(t, a.History, []Message{
		user("还有吗"), assistant("先检查输入"),
		user("还有吗"), assistant("再检查期望值"),
	})
}

func TestSliceAssignment(t *testing.T) {
	left := []Message{user("原问题"), assistant("原回答")}
	right := left
	right[0].Text = "从另一个变量改写"
	if left[0].Text != "从另一个变量改写" {
		t.Fatal("expected shared elements")
	}

	right = right[:1]
	if len(left) != 2 || len(right) != 1 {
		t.Fatal("slice lengths should be independent")
	}
}

func TestSharedSpareCapacity(t *testing.T) {
	base := make([]Message, 2, 4)
	base[0], base[1] = user("开始"), assistant("收到")
	first := append(base, user("候选甲"))
	second := append(base, user("候选乙"))

	if len(base) != 2 {
		t.Fatal("base length changed")
	}
	if first[2].Text != "候选乙" || second[2].Text != "候选乙" {
		t.Fatal("expected both appends to use the same spare slot")
	}
}

func TestCandidateMutation(t *testing.T) {
	a := New()
	a.History = []Message{user("原问题"), assistant("原回答")}
	a.Model = func(_ context.Context, q Request) (Message, error) {
		q.Messages[0].Text = "修改候选"
		return Message{}, errors.New("refused")
	}
	a.Ask(context.Background(), "追问")
	if a.History[0].Text != "原问题" {
		t.Fatal("failed candidate changed history")
	}

	a.Model = func(_ context.Context, q Request) (Message, error) {
		q.Messages[0].Text = "修改候选"
		return assistant("完成"), nil
	}
	a.Ask(context.Background(), "追问")
	if a.History[0].Text != "修改候选" {
		t.Fatal("this experiment describes the day-three implementation")
	}
}

func TestNestedCopy(t *testing.T) {
	type note struct {
		Text string
		Tags []string
	}
	old := []note{
		{Text: "测试失败", Tags: []string{"待查"}},
	}
	shallow := slices.Clone(old)
	shallow[0].Tags[0] = "已查"
	if old[0].Tags[0] != "已查" {
		t.Fatal("expected shared nested slice")
	}

	independent := slices.Clone(old)
	for i := range independent {
		independent[i].Tags = slices.Clone(independent[i].Tags)
	}
	independent[0].Tags[0] = "已解决"
	if old[0].Tags[0] != "已查" {
		t.Fatal("nested copy still shares tags")
	}
}

func TestSameVisibleText(t *testing.T) {
	a := New()
	r := &recorder{steps: []lessonStep{
		{err: errors.New("连接失败")},
		answer("连接失败"),
	}}
	a.Model = r.complete
	ctx := context.Background()
	x := a.Ask(ctx, "测试连接")
	if len(a.History) != 0 {
		t.Fatal("error entered history")
	}
	y := a.Ask(ctx, "请原样输出连接失败四个字")
	if x != y {
		t.Fatal("the two visible strings should be identical")
	}
	checkMessages(t, a.History, []Message{
		user("请原样输出连接失败四个字"), assistant("连接失败"),
	})
}

func TestUncheckedModelResult(t *testing.T) {
	a := New()
	a.Model = func(context.Context, Request) (Message, error) {
		return Message{}, nil
	}
	a.Ask(context.Background(), "你好")
	checkMessages(t, a.History, []Message{user("你好"), Message{}})
}

func TestIndependentAgents(t *testing.T) {
	ctx := context.Background()
	a, b := New(), New()
	ra := &recorder{steps: []lessonStep{answer("记住甲"), answer("继续甲")}}
	rb := &recorder{steps: []lessonStep{answer("记住乙")}}
	a.Model, b.Model = ra.complete, rb.complete

	a.Ask(ctx, "甲的代号是青柠")
	b.Ask(ctx, "乙的代号是松石")
	a.Ask(ctx, "继续上次任务")

	checkMessages(t, rb.seen[0], []Message{
		user("乙的代号是松石"),
	})
	checkMessages(t, ra.seen[1], []Message{
		user("甲的代号是青柠"), assistant("记住甲"),
		user("继续上次任务"),
	})
}

func TestForkConversation(t *testing.T) {
	ctx := context.Background()
	a := New()
	a.History = []Message{user("加法测试失败"), assistant("先看断言")}
	b := New()
	b.History = slices.Clone(a.History)

	left := &recorder{steps: []lessonStep{answer("检查实现")}}
	right := &recorder{steps: []lessonStep{answer("检查测试输入")}}
	a.Model, b.Model = left.complete, right.complete
	a.Ask(ctx, "假设期望值正确")
	b.Ask(ctx, "假设实现正确")

	checkMessages(t, a.History[:2], b.History[:2])
	if a.History[3].Text == b.History[3].Text {
		t.Fatal("branches did not diverge")
	}
	b.History[0].Text = "只改乙"
	if a.History[0].Text != "加法测试失败" {
		t.Fatal("branches share mutable history")
	}
}

func TestTurnSequence(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	a := New()
	var accepted []Message
	ctx := context.Background()
	for i := 0; i < 80; i++ {
		text := []string{"继续", "再解释一下", "继续查"}[rng.Intn(3)]
		fail := rng.Intn(4) == 0
		response := assistant(fmt.Sprintf("回答-%d", i))
		calls := 0
		a.Model = func(_ context.Context, q Request) (Message, error) {
			calls++
			checkMessages(t, q.Messages, append(slices.Clone(accepted), user(text)))
			if fail {
				return Message{}, context.DeadlineExceeded
			}
			return response, nil
		}
		a.Ask(ctx, text)
		if calls != 1 {
			t.Fatalf("turn=%d calls=%d", i, calls)
		}
		if !fail {
			accepted = append(accepted, user(text), response)
		}
		checkMessages(t, a.History, accepted)
	}
}

func TestPositionChangesTraffic(t *testing.T) {
	measure := func(longAt int) (int, int) {
		a := New()
		sent := 0
		a.Model = func(_ context.Context, q Request) (Message, error) {
			data, err := json.Marshal(q)
			if err != nil {
				t.Fatal(err)
			}
			sent += len(data)
			return assistant("收到"), nil
		}
		for i := 0; i < 6; i++ {
			text := "继续"
			if i == longAt {
				text = strings.Repeat("一条测试输出\n", 200)
			}
			a.Ask(context.Background(), text)
		}
		history, err := json.Marshal(a.History)
		if err != nil {
			t.Fatal(err)
		}
		return sent, len(history)
	}
	early, a := measure(0)
	late, b := measure(5)
	t.Logf("early=%d late=%d history=%d/%d", early, late, a, b)
	if a != b || early <= late {
		t.Fatal("expected equal final size and higher early traffic")
	}
}

var measuredMessages []Message

func BenchmarkCandidate(b *testing.B) {
	history := make([]Message, 200)
	for i := range history {
		history[i] = Message{Role: "user", Text: "固定长度的练习文字"}
	}
	current := Message{Role: "user", Text: "继续"}
	last := Message{Role: "assistant", Text: "收到"}

	b.Run("two-appends", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			q := append(append([]Message{}, history...), current)
			measuredMessages = append(q, last)
		}
	})
	b.Run("reserve", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			q := make([]Message, 0, len(history)+2)
			q = append(q, history...)
			q = append(q, current)
			measuredMessages = append(q, last)
		}
	})
}

func recentPairs(history []Message, turns int) ([]Message, error) {
	if turns < 0 || len(history)%2 != 0 {
		return nil, errors.New("invalid turn count or incomplete pair")
	}
	for i, m := range history {
		want := "user"
		if i%2 == 1 {
			want = "assistant"
		}
		if m.Role != want {
			return nil, fmt.Errorf("unexpected role at %d", i)
		}
	}
	if turns >= len(history)/2 {
		return slices.Clone(history), nil
	}
	return slices.Clone(history[len(history)-2*turns:]), nil
}

func TestRecentPairs(t *testing.T) {
	h := []Message{user("甲"), assistant("一"), user("乙"), assistant("二")}
	got, err := recentPairs(h, 1)
	if err != nil {
		t.Fatal(err)
	}
	checkMessages(t, got, []Message{user("乙"), assistant("二")})
	got[0].Text = "修改视图"
	if h[2].Text != "乙" {
		t.Fatal("view modified history")
	}
	if _, err := recentPairs(h[:3], 1); err == nil {
		t.Fatal("accepted an incomplete pair")
	}
}

func TestHistoryAtHTTPBoundary(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_API_KEY", "placeholder")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	var requests []Request
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var q Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		requests = append(requests, q)
		body := `{"choices":[{"message":{"role":"assistant","content":"收到"}}]}`
		return &http.Response{
			StatusCode: 200,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	a := New()
	a.Ask(context.Background(), "项目叫青柠七号")
	a.Ask(context.Background(), "项目叫什么")
	if len(requests) != 2 {
		t.Fatalf("requests=%d", len(requests))
	}
	checkMessages(t, requests[1].Messages, []Message{
		user("项目叫青柠七号"),
		assistant("收到"),
		user("项目叫什么"),
	})
}
