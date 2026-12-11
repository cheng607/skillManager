package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// AppendLog is the only writer of the audit trail that crash recovery reads
// back, so a failed write must be visible to the caller. Pointing LogsDir at a
// path whose parent is a regular file makes every open fail for a reason that
// has nothing to do with the event itself — exactly the case a silent `return`
// used to hide.
func TestAppendLogReportsFailure(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.LogsDir = filepath.Join(blocked, "logs")

	if err := s.AppendLog(map[string]string{"event": "txn.start"}); err == nil {
		t.Fatal("AppendLog 在目录不可写时必须返回错误，否则事务日志会静默丢行")
	}
}

func TestAppendLogWritesOneLinePerEvent(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range []string{"txn.start", "txn.op", "txn.done"} {
		if err := s.AppendLog(map[string]string{"event": ev}); err != nil {
			t.Fatalf("append %s: %v", ev, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(s.LogsDir, time.Now().Format("2006-01-02")+".log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("期望 3 行，实际 %d 行：%q", len(lines), string(b))
	}
	for i, ev := range []string{"txn.start", "txn.op", "txn.done"} {
		if !strings.Contains(lines[i], `"`+ev+`"`) {
			t.Fatalf("第 %d 行不是 %s：%q", i+1, ev, lines[i])
		}
	}
}
