// 第 2 章练习。请放在本章对应提交的 go 模块根目录。
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMessageEncoding(t *testing.T) {
	q := Request{
		Model: "lesson",
		Messages: []Message{
			{Role: "user", Text: "先看哪条测试？"},
		},
	}
	data, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
}

func lessonModel(ctx context.Context, q Request) (Message, error) {
	if err := ctx.Err(); err != nil {
		return Message{}, err
	}
	if len(q.Messages) != 1 {
		return Message{}, errors.New("expected one message")
	}
	in := q.Messages[0]
	if in.Role != "user" || in.Text != "先看哪里" {
		return Message{}, errors.New("unexpected input")
	}
	return Message{Role: "assistant", Text: "先看失败断言"}, nil
}

func TestFixedAnswer(t *testing.T) {
	var model Model = lessonModel
	q := Request{Messages: []Message{
		{Role: "user", Text: "先看哪里"},
	}}
	m, err := model(context.Background(), q)
	if err != nil || m.Role != "assistant" || m.Text != "先看失败断言" {
		t.Fatalf("reply=%+v err=%v", m, err)
	}
}

func TestOutgoingRequest(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1/")
	t.Setenv("OPENAI_MODEL", "lesson-model")
	t.Setenv("OPENAI_API_KEY", "lesson-placeholder")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	calls := 0
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		defer r.Body.Close()
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected method or path")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected content type")
		}
		if r.Header.Get("Authorization") != "Bearer lesson-placeholder" {
			t.Error("unexpected authorization header")
		}
		var q Request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		if q.Model != "lesson-model" || len(q.Messages) != 1 {
			t.Fatal("unexpected request shape")
		}
		if q.Messages[0].Role != "user" || q.Messages[0].Text != "先看哪里" {
			t.Fatal("unexpected user message")
		}
		return lessonResponse(200, "先看断言"), nil
	})

	text := reply(context.Background(), "先看哪里")
	if text != "先看断言" || calls != 1 {
		t.Fatalf("text=%q calls=%d", text, calls)
	}
}

func lessonResponse(status int, text string) *http.Response {
	b, err := json.Marshal(map[string]any{
		"choices": []any{
			map[string]any{
				"message": Message{Role: "assistant", Text: text},
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(string(b))),
	}
}

type observedBody struct {
	io.Reader
	closed int
}

func (b *observedBody) Close() error {
	b.closed++
	return nil
}

func TestBodyClosed(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "lesson-placeholder")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	for _, tc := range []struct {
		status int
		body   string
	}{
		{200, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`},
		{503, "unavailable"},
		{200, "incomplete"},
	} {
		b := &observedBody{Reader: strings.NewReader(tc.body)}
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			r.Body.Close()
			return &http.Response{
				StatusCode: tc.status,
				Header:     make(http.Header),
				Body:       b,
			}, nil
		})
		_, _ = Online(context.Background(), Request{})
		if b.closed != 1 {
			t.Errorf("status=%d closed=%d", tc.status, b.closed)
		}
	}
}

func TestResponseCases(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "lesson-placeholder")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	cases := []struct {
		name                string
		status              int
		body, want, problem string
	}{
		{"ok", 200, `{"choices":[{"message":{"role":"assistant","content":"  x"}}]}`, "  x", ""},
		{"empty", 200, `{"choices":[]}`, "", "invalid response"},
		{"blank", 200, `{"choices":[{"message":{"role":"assistant","content":" "}}]}`, "", "empty"},
		{"role", 200, `{"choices":[{"message":{"role":"user","content":"x"}}]}`, "", "invalid assistant"},
		{"array", 200, `{"choices":[{"message":{"role":"assistant","content":[]}}]}`, "", "invalid response"},
		{"busy", 429, "slow down", "", "429"},
		{"broken", 200, "{", "", "invalid response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
				r.Body.Close()
				return &http.Response{
					StatusCode: tc.status,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})
			m, err := Online(context.Background(), Request{})
			if tc.problem == "" {
				if err != nil || m.Text != tc.want {
					t.Fatalf("message=%+v err=%v", m, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("want error containing %q, got %v", tc.problem, err)
			}
		})
	}
}

func TestCancelInFlight(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "lesson-placeholder")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	started := make(chan struct{})
	done := make(chan error, 1)
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, err := Online(ctx, Request{})
		done <- err
	}()

	select {
	case <-started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("request never started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected result: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not stop")
	}
}

func TestPublicText(t *testing.T) {
	const marker = "lesson-private-marker"
	t.Setenv("OPENAI_API_KEY", marker)
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })

	for _, fail := range []bool{false, true} {
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			r.Body.Close()
			if fail {
				return nil, errors.New("synthetic failure " + marker)
			}
			return lessonResponse(200, "answer "+marker), nil
		})
		got := reply(context.Background(), "test")
		if strings.Contains(got, marker) {
			t.Fatal("private marker appeared in terminal text")
		}
		if !fail && !strings.Contains(got, "[redacted]") {
			t.Fatal("expected replacement marker")
		}
	}
}

func TestRedirectStops(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "lesson-placeholder")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid/v1")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	calls := 0
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		r.Body.Close()
		calls++
		if calls > 1 {
			return lessonResponse(200, "unexpected follow"), nil
		}
		resp := lessonResponse(http.StatusTemporaryRedirect, "")
		resp.Header.Set("Location", "https://other.invalid/v1/chat/completions")
		return resp, nil
	})
	got := reply(context.Background(), "test")
	if calls != 1 || !strings.Contains(got, "307") {
		t.Fatalf("calls=%d result=%q", calls, got)
	}
}

func TestLocalServer(t *testing.T) {
	seen := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"本机回答"}}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OPENAI_API_KEY", "local-placeholder")
	t.Setenv("OPENAI_MODEL", "lesson")
	t.Setenv("OPENAI_BASE_URL", srv.URL+"/v1")

	got := reply(context.Background(), "hello")
	if got != "本机回答" {
		t.Fatalf("unexpected reply %q", got)
	}
	if path := <-seen; path != "POST /v1/chat/completions" {
		t.Fatalf("unexpected request %q", path)
	}
}

func simpleAdapter(send func(context.Context, string) (string, error)) Model {
	return func(ctx context.Context, q Request) (Message, error) {
		if len(q.Messages) != 1 || q.Messages[0].Role != "user" {
			return Message{}, errors.New("one user message required")
		}
		text, err := send(ctx, q.Messages[0].Text)
		if err != nil {
			return Message{}, err
		}
		if strings.TrimSpace(text) == "" {
			return Message{}, errors.New("empty answer")
		}
		return Message{Role: "assistant", Text: text}, nil
	}
}

func TestSimpleAdapter(t *testing.T) {
	calls := 0
	m := simpleAdapter(func(ctx context.Context, question string) (string, error) {
		calls++
		return "收到 " + question, nil
	})
	q := Request{Messages: []Message{
		{Role: "user", Text: "甲"},
	}}
	got, err := m(context.Background(), q)
	if err != nil || got.Text != "收到 甲" || got.Role != "assistant" {
		t.Fatal(got, err)
	}
	q.Messages = append(q.Messages, got)
	if _, err = m(context.Background(), q); err == nil || calls != 1 {
		t.Fatal("unsupported history was forwarded")
	}
}
