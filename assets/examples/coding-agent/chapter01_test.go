// 第 1 章练习。请放在本章对应提交的 go 模块根目录。
package agent

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestBufferedLine(t *testing.T) {
	src := strings.NewReader("one\ntwo\n")
	r := bufio.NewReader(src)
	first, err := r.ReadString('\n')
	if err != nil || first != "one\n" {
		t.Fatalf("first=%q err=%v", first, err)
	}
	t.Logf("buffered=%d source_remaining=%d", r.Buffered(), src.Len())
	second, err := r.ReadString('\n')
	if err != nil || second != "two\n" {
		t.Fatalf("second=%q err=%v", second, err)
	}
}

func TestExitStopsDispatch(t *testing.T) {
	input := "第一条任务\n/help\n/exit\n不应出现的任务\n"
	var out bytes.Buffer
	Run(strings.NewReader(input), &out)
	got := out.String()
	if strings.Count(got, "第一条任务") != 1 {
		t.Fatalf("第一条任务的次数不对，输出为 %q", got)
	}
	if !strings.Contains(got, "/help /exit") {
		t.Fatalf("缺少帮助，输出为 %q", got)
	}
	if strings.Contains(got, "不应出现的任务") {
		t.Fatalf("退出后仍分发了任务，输出为 %q", got)
	}
}

func TestTranscript(t *testing.T) {
	cases := []struct {
		name, input, want string
	}{
		{"empty", "", "> "},
		{"blank", "\n", "> > "},
		{"last", "x", "> x\n"},
		{"newline", "x\n", "> x\n> "},
		{"crlf", "x\r\n/exit\r\n", "> x\n> "},
		{"unknown", "/oops\n/exit", "> unknown command\n> "},
		{"stop", "/exit\nx", "> "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			Run(strings.NewReader(tc.input), &out)
			if got := out.String(); got != tc.want {
				t.Fatalf("input=%q got=%q want=%q", tc.input, got, tc.want)
			}
		})
	}
}

type brokenInput struct{}

func (brokenInput) Read([]byte) (int, error) {
	return 0, errors.New("exercise: input unavailable")
}

func TestInputFailure(t *testing.T) {
	var out bytes.Buffer
	Run(brokenInput{}, &out)
	if !strings.Contains(out.String(), "input unavailable") {
		t.Fatalf("missing read error: %q", out.String())
	}
}

func TestLongLine(t *testing.T) {
	input := strings.Repeat("x", 4096) + "\nnext\n"
	sc := bufio.NewScanner(strings.NewReader(input))
	sc.Buffer(make([]byte, 32), 128)
	if sc.Scan() || sc.Err() == nil {
		t.Fatal("expected a scanner size error")
	}
	r := bufio.NewReaderSize(strings.NewReader(input), 32)
	line, err := r.ReadString('\n')
	if err != nil || len(line) != 4097 {
		t.Fatalf("len=%d err=%v", len(line), err)
	}
	next, err := r.ReadString('\n')
	if err != nil || next != "next\n" {
		t.Fatalf("next=%q err=%v", next, err)
	}
}

func TestChunkBoundaries(t *testing.T) {
	const input = "甲\r\n中文问题\n/help\n最后一行"
	run := func(r io.Reader) string {
		var b bytes.Buffer
		Run(r, &b)
		return b.String()
	}
	want := run(strings.NewReader(input))
	readers := []io.Reader{
		iotest.OneByteReader(strings.NewReader(input)),
		iotest.HalfReader(strings.NewReader(input)),
		iotest.DataErrReader(strings.NewReader(input)),
	}
	for i, r := range readers {
		if got := run(r); got != want {
			t.Errorf("reader %d got %q want %q", i, got, want)
		}
	}
}

func TestObservePrompt(t *testing.T) {
	for _, input := range []string{"最后一条", "最后一条\n"} {
		var b bytes.Buffer
		Run(strings.NewReader(input), &b)
		t.Logf("in=%q out=%q", input, b.String())
	}
}
