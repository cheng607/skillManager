package wop

import (
	"strings"
	"testing"

	"skillm/internal/model"
)

func TestGitCloneRejectsOptionInjection(t *testing.T) {
	cases := []struct {
		op   model.WriteOp
		want string
	}{
		{model.WriteOp{Op: "git.clone", Path: "--upload-pack=evil", Target: "x"}, "invalid repository URL"},
		{model.WriteOp{Op: "git.clone", Path: "https://x/y", Target: "x", Kind: "--upload-pack=evil"}, "invalid ref"},
		{model.WriteOp{Op: "git.clone", Path: "relative/path", Target: "x"}, "absolute path"},
	}
	for _, c := range cases {
		err := gitClone(c.op)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("op %+v: expected %q error, got %v", c.op, c.want, err)
		}
	}
}
