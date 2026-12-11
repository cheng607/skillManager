// Package wop executes serializable WriteOps with prechecks, backups and
// reverse-order compensation. No business layer is allowed to bypass it.
package wop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
)

const reparsePoint = 0x400

// IsJunction reports whether path is a Windows directory junction. A plain
// reparse-point bit is not enough: symlinks are reparse points too, and a
// symlink to a directory must not be mistaken for a junction (its target can
// be a file, and policy forbids symlink-based projections). os.Lstat marks
// symlinks with ModeSymlink but leaves junctions as ordinary directories.
func IsJunction(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return false
	}
	return attrs.FileAttributes&reparsePoint != 0
}

// ReadTarget returns the resolved target of a junction (or symlink).
func ReadTarget(path string) (string, error) {
	t, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	return util.Abs(t)
}

// CreateJunction creates a directory junction atomically via a temporary name
// followed by rename. mklink itself is a cmd builtin, so cmd.exe is required.
func CreateJunction(linkPath, target string) error {
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(linkPath), "."+filepath.Base(linkPath)+".skillm-tmp")
	_ = removeAny(tmp)
	cmd := exec.Command("cmd", "/c", "mklink", "/J", tmp, filepath.FromSlash(target))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return codes.Errorf(codes.LinkFailed, "mklink /J %s -> %s: %v: %s", linkPath, target, err, strings.TrimSpace(string(out)))
	}
	if !IsJunction(tmp) {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "temporary link %s is not a junction", tmp)
	}
	if err = os.Rename(tmp, linkPath); err != nil {
		_ = removeAny(tmp)
		return codes.Errorf(codes.LinkFailed, "rename temp link to %s: %w", linkPath, err)
	}
	return nil
}

// RemoveLink deletes a junction/reparse point itself, never its target.
func RemoveLink(path string) error {
	if !IsJunction(path) {
		return codes.Errorf(codes.PrecheckFailed, "%s is not a junction", path)
	}
	return os.Remove(path)
}

func removeAny(path string) error {
	if IsJunction(path) {
		return os.Remove(path)
	}
	return os.RemoveAll(path)
}

// Precheck re-validates the on-disk state immediately before an op executes.
func Precheck(op model.WriteOp) error {
	if op.Precheck.NotExists {
		if _, err := os.Lstat(op.Path); err == nil {
			return codes.Errorf(codes.PrecheckFailed, "target already exists: %s", op.Path)
		}
	}
	if op.Precheck.TargetNotExists {
		if _, err := os.Lstat(op.Target); err == nil {
			return codes.Errorf(codes.PrecheckFailed, "rename target already exists: %s", op.Target)
		}
	}
	if op.Precheck.IsJunction {
		if !IsJunction(op.Path) {
			return codes.Errorf(codes.PrecheckFailed, "expected a junction at %s", op.Path)
		}
		if op.Precheck.Target != "" {
			t, err := ReadTarget(op.Path)
			if err != nil || !util.SamePath(t, op.Precheck.Target) {
				return codes.Errorf(codes.PrecheckFailed, "junction %s points elsewhere (got %q, want %q)", op.Path, t, op.Precheck.Target)
			}
		}
	}
	return nil
}

// Execute runs ops in order. On failure it returns the successfully executed
// ops so the caller can compensate in reverse order.
func Execute(ops []model.WriteOp, log func(string)) ([]model.WriteOp, error) {
	return ExecuteTracked(ops, log, nil)
}

// ExecuteTracked is Execute with a per-op hook used for progress events and
// the transaction audit log. phase is "begin" before an op and "done" after.
// A nil hook keeps the original behaviour.
func ExecuteTracked(ops []model.WriteOp, log func(string), hook func(index int, total int, op model.WriteOp, phase string)) ([]model.WriteOp, error) {
	done := make([]model.WriteOp, 0, len(ops))
	for i, op := range ops {
		if hook != nil {
			hook(i, len(ops), op, "begin")
		}
		if err := Precheck(op); err != nil {
			return done, err
		}
		if op.Backup != nil {
			if _, err := os.Lstat(op.Backup.From); err == nil {
				if err = os.MkdirAll(filepath.Dir(op.Backup.To), 0o755); err != nil {
					return done, err
				}
				if err = copyPath(op.Backup.From, op.Backup.To); err != nil {
					return done, codes.Errorf(codes.BackupFailed, "%w", err)
				}
			}
		}
		// Remember whether an unbacked file.write created a new file. Rollback
		// may delete new files but must never delete a pre-existing one whose
		// original content was never saved.
		if op.Op == "file.write" && op.Backup == nil {
			_, statErr := os.Lstat(op.Path)
			op.Created = os.IsNotExist(statErr)
		}
		var err error
		switch op.Op {
		case "link.create":
			err = CreateJunction(op.Path, op.Target)
		case "link.remove":
			err = RemoveLink(op.Path)
		case "mkdir":
			err = os.MkdirAll(op.Path, 0o755)
		case "dir.copy":
			err = copyDir(op.Path, op.Target)
		case "dir.remove":
			err = removeAny(op.Path)
		case "file.write":
			err = util.WriteTextAtomic(op.Path, op.Content)
		case "file.remove":
			err = os.Remove(op.Path)
		case "rename":
			err = os.Rename(op.Path, op.Target)
		case "git.clone":
			err = gitClone(op)
		case "dir.move":
			err = moveDir(op.Path, op.Target)
		case "dir.remove.empty":
			err = os.Remove(op.Path)
		default:
			err = codes.Errorf(codes.UnsupportedOp, "%s", op.Op)
		}
		log(fmt.Sprintf("op=%s path=%s err=%v", op.Op, op.Path, err))
		if err != nil {
			return done, err
		}
		done = append(done, op)
		if hook != nil {
			hook(i, len(ops), op, "done")
		}
	}
	return done, nil
}

// Rollback compensates executed ops in reverse order.
func Rollback(done []model.WriteOp, log func(string)) []error {
	return RollbackTracked(done, log, nil)
}

// RollbackTracked is Rollback with a hook reporting which original indices were
// compensated successfully. The engine uses it to keep an accurate undo list
// when a partial compensation leaves the transaction pending.
func RollbackTracked(done []model.WriteOp, log func(string), hook func(index int, err error)) []error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		op := done[i]
		var err error
		switch op.Op {
		case "link.create":
			if IsJunction(op.Path) {
				err = os.Remove(op.Path)
			}
		case "link.remove":
			if _, e := os.Lstat(op.Path); e != nil {
				err = CreateJunction(op.Path, op.Target)
			}
		case "mkdir":
			if _, e := os.ReadDir(op.Path); e == nil {
				err = os.Remove(op.Path)
			}
		case "dir.copy":
			err = removeAny(op.Target)
		case "dir.remove":
			// Destructive by design; restore only when a backup was supplied.
			if op.Backup != nil {
				if _, e := os.Stat(op.Backup.To); e == nil {
					err = copyPath(op.Backup.To, op.Path)
				}
			}
		case "file.write":
			if op.Backup != nil {
				if _, e := os.Stat(op.Backup.To); e == nil {
					b, re := os.ReadFile(op.Backup.To)
					if re == nil {
						err = util.WriteTextAtomic(op.Path, string(b))
					}
				}
			} else if op.Created || op.Precheck.NotExists {
				// Only a file we know did not exist before is safe to delete.
				// Without that knowledge the file may have had content we
				// never saved: leave it alone and let recovery decide rather
				// than destroying user data.
				err = os.Remove(op.Path)
			} else {
				err = codes.Errorf(codes.NoBackup, "%s was written without a backup; cannot undo safely", op.Path)
			}
		case "file.remove":
			if op.Backup != nil {
				if b, re := os.ReadFile(op.Backup.To); re == nil {
					err = util.WriteTextAtomic(op.Path, string(b))
				}
			}
		case "rename":
			if _, e := os.Lstat(op.Path); e != nil {
				err = os.Rename(op.Target, op.Path)
			}
		case "git.clone":
			err = removeAny(op.Target)
		case "dir.move":
			if _, e := os.Lstat(op.Path); e != nil {
				err = moveDir(op.Target, op.Path)
			}
		case "dir.remove.empty":
			err = os.MkdirAll(op.Path, 0o755)
		}
		log(fmt.Sprintf("rollback op=%s path=%s err=%v", op.Op, op.Path, err))
		if hook != nil {
			hook(i, err)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// moveDir moves a directory even across volumes: try rename first, then
// copy+remove. The source is removed only after the copy succeeds.
func moveDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyDir(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// gitClone performs a shallow clone into op.Target (op.Path holds the URL,
// op.Kind holds an optional branch/tag). A failed clone leaves no partial dir.
func gitClone(op model.WriteOp) error {
	url, ref, target := op.Path, op.Kind, op.Target
	// Plans live on disk and may be edited by hand. Re-validate the arguments
	// at execution time so a crafted plan cannot turn `git clone` options into
	// arbitrary git behaviour (e.g. --upload-pack, --config, or a leading '-').
	if url == "" || strings.HasPrefix(url, "-") || strings.ContainsAny(url, "\r\n") {
		_ = removeAny(target)
		return codes.Errorf(codes.GitCloneFailed, "invalid repository URL %q", url)
	}
	if !strings.Contains(url, "://") && !strings.HasPrefix(url, "git@") && !filepath.IsAbs(url) {
		_ = removeAny(target)
		return codes.Errorf(codes.GitCloneFailed, "URL must be http(s)://, git@… or an absolute path")
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\r\n") {
		_ = removeAny(target)
		return codes.Errorf(codes.GitCloneFailed, "invalid ref %q", ref)
	}
	args := []string{"clone", "--depth", "1"}
	// "git" is the legacy marker older plans stored in Kind instead of the ref;
	// treat it as "no ref" so those plans still clone the default branch.
	if ref != "" && ref != "git" {
		args = append(args, "--branch", ref)
	}
	// `--` terminates option parsing so even an unexpected URL cannot be
	// interpreted as a git flag.
	args = append(args, "--", url, target)
	// Bounded on purpose: a dead host must fail the plan instead of freezing
	// the window on "执行中" until the user kills the process.
	if _, _, err := GitRun(GitCloneTimeout, "", args...); err != nil {
		_ = removeAny(target)
		return codes.Errorf(codes.GitCloneFailed, "%v", err)
	}
	if _, err := os.Stat(filepath.Join(op.Target, "SKILL.md")); err != nil {
		_ = removeAny(op.Target)
		return codes.Errorf(codes.Frontmatter, "cloned repository has no SKILL.md at root")
	}
	return nil
}

func copyPath(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return copyDir(src, dst)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return util.WriteTextAtomic(dst, string(b))
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDir(s, d); err != nil {
				return err
			}
		} else {
			if err := copyPath(s, d); err != nil {
				return err
			}
		}
	}
	return nil
}
