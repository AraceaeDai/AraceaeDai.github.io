// 第 14 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"strings"
	"testing"
)

func TestEvidenceAfterSecondEdit(t *testing.T) {
	a := New()
	edit := call("a", "edit_file", "{}")
	run := call("b", "run_command", `{"argv":["go","test","./..."]}`)
	a.record(edit, Message{Text: "first diff"})
	a.record(run, Message{Text: `{"exit":0}`})
	if !strings.Contains(a.report("done"), "exit=0") {
		t.Fatal("missing first exit")
	}
	a.record(call("c", "edit_file", "{}"), Message{Text: "second diff"})
	s := a.report("done")
	if strings.Contains(s, "exit=0") || !strings.Contains(s, "unverified") {
		t.Fatal(s)
	}
	t.Log(s)
}
