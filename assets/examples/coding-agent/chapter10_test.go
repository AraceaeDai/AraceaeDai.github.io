// 第 10 章补充实验。在对应提交的 go 模块根目录运行。
package agent

import (
	"context"
	"errors"
	"testing"
)

func TestLaterPageConflict(t *testing.T) {
	r := Registry{}
	if err := r.Add("demo__taken", Tool{Schema: schema(""), Run: func(context.Context, Args) (string, error) { return "original", nil }}); err != nil {
		t.Fatal(err)
	}
	pages := 0
	ctx := context.Background()
	err := discover(ctx, r, "demo", func(_ context.Context, method string, p Args) (Args, error) {
		if method != "tools/list" {
			return nil, errors.New("unexpected call")
		}
		pages++
		name := "first"
		v := Args{}
		if pages == 1 {
			v["nextCursor"] = "more"
		} else {
			name = "taken"
		}
		v["tools"] = []any{Args{"name": name, "inputSchema": schema("")}}
		return v, nil
	})
	if err == nil || pages != 2 || len(r) != 1 {
		t.Fatal(err, pages, len(r))
	}
	if got := r.Exec(ctx, call("x", "demo__taken", "{}"), nil); got.Text != "original" {
		t.Fatal(got)
	}
	t.Log(err)
}
