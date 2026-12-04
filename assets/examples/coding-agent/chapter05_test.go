// 第 5 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTwoEditors(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "note.txt")
	if e := os.WriteFile(p, []byte("alpha beta"), 0600); e != nil {
		t.Fatal(e)
	}
	r := Registry{}
	Workspace(r, d)
	ctx := context.Background()
	edit := func(id, version, old, next string) Message {
		return r.Exec(ctx, call(id, "edit_file", encode(Args{"path": "note.txt", "version": version, "old": old, "new": next})), yes)
	}
	original := hash("alpha beta")
	first := edit("a", original, "alpha", "A")
	stale := edit("b", original, "beta", "B")
	now, e := read(d, "note.txt")
	if e != nil || now != "A beta" || !strings.Contains(stale.Text, "reread") {
		t.Fatal(first, stale, now, e)
	}
	last := edit("c", hash(now), "beta", "B")
	got, e := read(d, "note.txt")
	if e != nil || got != "A B" {
		t.Fatal(last, got, e)
	}
	t.Log(first.Text, stale.Text, last.Text)
}
