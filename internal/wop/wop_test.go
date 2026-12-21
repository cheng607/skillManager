package wop

import (
	"os"
	"path/filepath"
	"testing"

	"skillm/internal/model"
)

func TestExecuteRollbackCompensatesInReverse(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	file := filepath.Join(dir, "f.txt")
	missing := filepath.Join(root, "missing.txt")
	ops := []model.WriteOp{
		{Op: "mkdir", Path: dir},
		{Op: "file.write", Path: file, Content: "hello"},
		{Op: "file.remove", Path: missing}, // deliberately fails
	}
	done, err := Execute(ops, func(string) {})
	if err == nil {
		t.Fatal("expected the last op to fail")
	}
	if len(done) != 2 {
		t.Fatalf("expected 2 completed ops for compensation, got %d", len(done))
	}
	Rollback(done, func(string) {})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("compensation left file behind: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("compensation left directory behind: %v", err)
	}
}

func TestExecuteTrackedReportsBothPhases(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a.txt")
	var phases []string
	_, err := ExecuteTracked([]model.WriteOp{{Op: "file.write", Path: file, Content: "x"}},
		func(string) {}, func(i, total int, op model.WriteOp, phase string) {
			phases = append(phases, phase)
			if total != 1 || i != 0 {
				t.Errorf("bad hook indices: %d/%d", i, total)
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(phases) != 2 || phases[0] != "begin" || phases[1] != "done" {
		t.Fatalf("expected begin/done, got %v", phases)
	}
}

// The op layer must create whichever link this platform has and, on rollback,
// remove the link itself without walking into the target. That pair of
// guarantees is the same on both platforms now that link.create is a seam; the
// junction-era skip only hid the unix half.
func TestLinkCreateAndRollback(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("# x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	op := model.WriteOp{Op: "link.create", Path: link, Target: target}
	done, err := Execute([]model.WriteOp{op}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if !IsLink(link) {
		t.Fatalf("created link is not a %s", LinkKind())
	}
	got, err := ReadTarget(link)
	if err != nil || !samePath(got, target) {
		t.Fatalf("wrong target: %q (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(link, "SKILL.md")); err != nil {
		t.Fatalf("cannot read through link: %v", err)
	}
	Rollback(done, func(string) {})
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("link not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		t.Fatalf("rollback damaged target: %v", err)
	}
}

func samePath(a, b string) bool {
	return filepath.ToSlash(a) == filepath.ToSlash(b)
}

func TestRollbackKeepsPreexistingFileWithoutBackup(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "config.json")
	original := "original content"
	if err := os.WriteFile(file, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	// An unbacked write over an existing file must not turn rollback into a
	// deletion: the original bytes are gone and cannot be recreated.
	op := model.WriteOp{Op: "file.write", Path: file, Content: "changed"}
	done, err := Execute([]model.WriteOp{op}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	errs := Rollback(done, func(string) {})
	if len(errs) == 0 {
		t.Fatal("expected an explicit compensation error")
	}
	b, err := os.ReadFile(file)
	if err != nil || string(b) != "changed" {
		t.Fatalf("file was modified during unsafe rollback: %q (%v)", string(b), err)
	}
}
