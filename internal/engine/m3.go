// M3: checkpoint diff view, restore conflict detection and git entry points.
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"skillm/internal/codes"
	"skillm/internal/hash"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// cpConflict is one reason a checkpoint cannot be restored automatically.
type cpConflict struct {
	Code codes.Code `json:"code"`
	Msg  string     `json:"msg"`
	Hint string     `json:"hint,omitempty"`
}

// checkpointConflicts compares the checkpoint's claimed post-state with both
// the ledger hash and the actual on-disk projections. A clean ledger hash is
// not enough: a junction can be removed or retargeted behind our back.
func (e *Engine) checkpointConflicts(cp *model.Checkpoint, l *model.Ledger) []cpConflict {
	out := []cpConflict{}
	current, _ := util.HashJSON(l)
	if current != cp.PostState.LedgerHash {
		out = append(out, cpConflict{
			Code: codes.LedgerDrift, Msg: "账本自该检查点后发生变化",
			Hint: "先处理较新的检查点，或手动消除账本漂移后再恢复",
		})
	}
	for _, op := range cp.Forward {
		switch op.Op {
		case "link.create":
			if !wop.IsJunction(op.Path) {
				out = append(out, cpConflict{Code: codes.LinkMissing, Msg: "链接已不存在：" + op.Path, Hint: "手动恢复该链接后再试"})
				break
			}
			if t, err := wop.ReadTarget(op.Path); err != nil || !util.SamePath(t, op.Target) {
				out = append(out, cpConflict{Code: codes.LinkDrift, Msg: "链接指向已改变：" + op.Path, Hint: "链接当前指向与检查点记录不一致"})
			}
		case "link.remove":
			if wop.IsJunction(op.Path) {
				out = append(out, cpConflict{Code: codes.LinkOccupied, Msg: "该位置已有新链接：" + op.Path, Hint: "先断开新链接"})
			}
		case "rename", "dir.move":
			if _, err := os.Lstat(op.Target); err != nil {
				out = append(out, cpConflict{Code: codes.PathMissing, Msg: "移动目标不存在：" + op.Target, Hint: "原目录可能已被手动删除"})
			}
		case "dir.copy":
			if _, err := os.Stat(op.Target); err != nil {
				out = append(out, cpConflict{Code: codes.PathMissing, Msg: "副本不存在：" + op.Target})
			}
		case "file.write":
			b, err := os.ReadFile(op.Path)
			if err != nil || string(b) != op.Content {
				out = append(out, cpConflict{Code: codes.FileDrift, Msg: "文件内容已变化：" + op.Path, Hint: "配置被其他进程改写"})
			}
		case "dir.remove":
			if pathExists(op.Path) {
				out = append(out, cpConflict{Code: codes.PathOccupied, Msg: "已删除的目录又出现：" + op.Path})
			}
		}
	}
	return out
}

// inverseOps derives the compensating writes that restore a checkpoint.
func (e *Engine) inverseOps(cp *model.Checkpoint) ([]model.WriteOp, error) {
	inverse := make([]model.WriteOp, 0, len(cp.Forward))
	for i := len(cp.Forward) - 1; i >= 0; i-- {
		op := cp.Forward[i]
		switch op.Op {
		case "link.create":
			inverse = append(inverse, model.WriteOp{
				Op: "link.remove", Path: op.Path, Kind: "junction",
				Precheck: model.Precheck{IsJunction: true, Target: op.Target},
			})
		case "link.remove":
			target := op.Target
			if target == "" && cp.Payload["entry"] != "" {
				var en model.Entry
				if json.Unmarshal([]byte(cp.Payload["entry"]), &en) == nil {
					target = en.Target
				}
			}
			if target == "" {
				return nil, errf(codes.PlanStale, "checkpoint %s has no target for link.remove; cannot restore", cp.ID)
			}
			inverse = append(inverse, model.WriteOp{
				Op: "link.create", Path: op.Path, Target: target, Kind: "junction",
				Precheck: model.Precheck{NotExists: true},
			})
		case "rename", "dir.move":
			inverse = append(inverse, model.WriteOp{
				Op: "dir.move", Path: op.Target, Target: op.Path,
				Precheck: model.Precheck{TargetNotExists: true},
			})
		case "dir.copy", "git.clone":
			// A copy/clone target did not exist before the forward op, so
			// removing it is a faithful inverse even if the copy was partial.
			inverse = append(inverse, model.WriteOp{
				Op: "dir.remove", Path: op.Target, Kind: "dir",
				Note: "remove replica created by " + op.Op,
			})
		case "file.write":
			if op.Backup != nil {
				if b, err := os.ReadFile(op.Backup.To); err == nil {
					backupDir := filepath.Join(e.Store.BackupsDir, util.CheckpointID())
					inverse = append(inverse, model.WriteOp{
						Op: "file.write", Path: op.Path, Content: string(b),
						Backup: &model.BackupInfo{From: op.Path, To: filepath.Join(backupDir, filepath.Base(op.Path))},
						Note:   "restore from backup " + op.Backup.To,
					})
					break
				}
			}
			// No backup means the original content is gone. Never guess by
			// deleting the file: that would turn a half-written state into a
			// data-loss state. If the write clearly never landed, no inverse
			// is needed at all.
			if b, err := os.ReadFile(op.Path); err == nil && string(b) != op.Content {
				break
			}
			return nil, errf(codes.PlanStale, "checkpoint %s has no backup for %s; restore manually", cp.ID, op.Path)
		case "file.remove":
			if op.Backup == nil {
				return nil, errf(codes.UnsupportedOp, "checkpoint %s removed %s without a backup; cannot restore", cp.ID, op.Path)
			}
			b, err := os.ReadFile(op.Backup.To)
			if err != nil {
				return nil, errf(codes.PlanStale, "backup for %s is missing: %v", op.Path, err)
			}
			backupDir := filepath.Join(e.Store.BackupsDir, util.CheckpointID())
			inverse = append(inverse, model.WriteOp{
				Op: "file.write", Path: op.Path, Content: string(b),
				Backup: &model.BackupInfo{From: op.Path, To: filepath.Join(backupDir, filepath.Base(op.Path))},
			})
		case "mkdir":
			inverse = append(inverse, model.WriteOp{Op: "dir.remove.empty", Path: op.Path})
		case "dir.remove.empty":
			inverse = append(inverse, model.WriteOp{Op: "mkdir", Path: op.Path})
		case "dir.remove":
			return nil, errf(codes.UnsupportedOp, "checkpoint %s contains a destructive dir.remove; restore manually", cp.ID)
		default:
			return nil, errf(codes.UnsupportedOp, "checkpoint %s contains op %s that cannot be restored", cp.ID, op.Op)
		}
	}
	return inverse, nil
}

func describeOp(op model.WriteOp) map[string]any {
	c := map[string]any{"op": op.Op, "path": op.Path, "target": op.Target, "note": op.Note}
	switch op.Op {
	case "link.create":
		c["label"], c["before"], c["after"] = "建立链接", "（无链接）", op.Path+"  →  "+op.Target
	case "link.remove":
		c["label"], c["before"], c["after"] = "断开链接", op.Path+"  →  "+op.Target, "（无链接）"
	case "rename", "dir.move":
		c["label"], c["before"], c["after"] = "移动目录", op.Path, op.Target
	case "dir.copy":
		c["label"], c["before"], c["after"] = "复制目录", op.Path, op.Target
	case "mkdir":
		c["label"], c["before"], c["after"] = "创建目录", "（不存在）", op.Path
	case "file.remove":
		c["label"], c["before"], c["after"] = "删除文件", op.Path, "（已删除）"
	case "dir.remove.empty":
		c["label"], c["before"], c["after"] = "删除空目录", op.Path, "（已删除）"
	case "file.write":
		c["label"], c["before"], c["after"] = "写入文件", "（原内容已备份）", op.Note
	default:
		c["label"] = op.Op
	}
	return c
}

// CheckpointItems returns checkpoints newest first with enough metadata for a
// history view, without making the GUI load every file separately.
func (e *Engine) CheckpointItems() (map[string]any, error) {
	ids, err := e.Store.CheckpointPaths()
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		cp, err := e.Store.LoadCheckpoint(id)
		if err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id": cp.ID, "at": cp.At, "summary": cp.Summary,
			"action": cp.Payload["action"], "ops": len(cp.Forward),
			"restoredFrom": cp.Payload["restoredFrom"],
		})
	}
	return map[string]any{"checkpoints": ids, "items": items, "count": len(items)}, nil
}

// CheckpointDiff shows what a checkpoint did and whether it can be restored
// right now. Both the ledger and the disk are checked; reasons are returned
// instead of an error so the GUI can render a conflict panel.
func (e *Engine) CheckpointDiff(id string) (map[string]any, error) {
	cp, err := e.Store.LoadCheckpoint(id)
	if err != nil {
		return nil, err
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	current, _ := util.HashJSON(l)
	conflicts := e.checkpointConflicts(cp, l)
	changes := make([]map[string]any, 0, len(cp.Forward))
	for _, op := range cp.Forward {
		changes = append(changes, describeOp(op))
	}
	restoreOps := []model.WriteOp{}
	if len(conflicts) == 0 {
		restoreOps, err = e.inverseOps(cp)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"id": cp.ID, "at": cp.At, "summary": cp.Summary,
		"action":  cp.Payload["action"],
		"changes": changes, "restoreOps": restoreOps,
		"conflicts": conflicts, "restorable": len(conflicts) == 0,
		"ledger": map[string]any{
			"current": current, "expected": cp.PostState.LedgerHash,
			"match": current == cp.PostState.LedgerHash,
		},
	}, nil
}

// skillIgnore is the content fingerprint exclusion list shared by import and
// upstream comparison. .git is metadata, not skill content.
func skillIgnore() []string {
	return []string{"BUILD_INFO.json", ".DS_Store", "Thumbs.db", ".git"}
}

// ---------------------------------------------------------------- git entry

// gitRun runs a local git command (rev-parse and friends). Anything that talks
// to a remote must go through wop.GitRun with GitRemoteTimeout directly: a
// uniform bound is what keeps an unreachable host from hanging apply forever.
func gitRun(dir string, args ...string) (string, error) {
	out, _, err := wop.GitRun(wop.GitLocalTimeout, dir, args...)
	return out, err
}

// gitCheckTimeout bounds the plan-time remote probe: a plan must not hang for
// minutes because a host is unreachable.
const gitCheckTimeout = 20 * time.Second

// firstLine keeps a hint on one line: git's fatal messages are multi-line and
// bury the actual cause in boilerplate.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// checkGitSource proves the URL is a cloneable repository and, when ref is set,
// that the branch or tag exists. Without this the plan said ok:true and the
// clone only failed at apply time, which makes the preview a lie.
func (e *Engine) checkGitSource(url, ref string) error {
	return e.checkGitSourceWithin(gitCheckTimeout, url, ref)
}

// checkGitSourceWithin is checkGitSource with an explicit budget. The timeout
// branch is otherwise only observable after a real 20s stall, so the deadline
// is a parameter instead of a constant read inside.
func (e *Engine) checkGitSourceWithin(d time.Duration, url, ref string) error {
	args := []string{"ls-remote", "--exit-code"}
	if ref != "" {
		// A ref is either a branch or a tag; check both the way clone --branch
		// resolves them.
		args = append(args, "--heads", "--tags")
	} else {
		args = append(args, "--heads")
	}
	args = append(args, "--", url)
	if ref != "" {
		args = append(args, ref)
	}
	out, code, err := wop.GitRun(d, "", args...)
	fail := func(c codes.Code, msg string, hint string) error {
		be := errf(c, "%s", msg)
		be.Hint = hint
		return be
	}
	switch {
	case err != nil && code == 2 && ref != "":
		return fail(codes.GitRefNotFound, fmt.Sprintf("远端 %s 没有分支或标签 %q", url, ref),
			"用 `git ls-remote --heads "+url+"` 查看分支，标签加 --tags；分支名区分大小写")
	case err != nil && code == 2:
		return fail(codes.GitSource, fmt.Sprintf("%s 没有可克隆的分支", url),
			"空仓库无法 clone；确认这是代码仓库而不是普通目录")
	case err != nil && errors.Is(err, wop.ErrGitTimeout):
		// Distinct from "git said no": the host never answered in time, so
		// blaming the URL or the ref would send the user down the wrong path.
		return fail(codes.GitSource, fmt.Sprintf("访问 %s 超时（%s）", url, d),
			"网络不可达或站点响应过慢；确认地址在浏览器能打开，或换用可达的镜像后再试")
	case err != nil:
		detail := firstLine(out)
		if detail == "" {
			detail = firstLine(err.Error())
		}
		return fail(codes.GitSource, fmt.Sprintf("无法访问仓库 %s", url), "git 输出："+detail)
	case strings.TrimSpace(out) == "":
		return fail(codes.GitSource, fmt.Sprintf("%s 没有可克隆的引用", url), "空仓库无法 clone")
	}
	return nil
}

// SkillGitPlan prepares a shallow clone of a git repository into the repo.
// The clone lands directly in the final directory; apply writes metadata with
// the source commit so upstream comparison stays possible.
func (e *Engine) SkillGitPlan(rawURL, as, ref string) (*model.Plan, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errf(codes.GitMissing, "git executable not found in PATH")
	}
	url := strings.TrimSpace(rawURL)
	if url == "" || strings.ContainsAny(url, "\r\n") {
		return nil, errf(codes.Usage, "git URL is empty or invalid")
	}
	// Only network URLs and local absolute paths are accepted. A bare local
	// name could be resolved to a different cwd by git than by us.
	if !strings.Contains(url, "://") && !strings.HasPrefix(url, "git@") && !filepath.IsAbs(url) {
		return nil, errf(codes.Usage, "git URL must be http(s)://, git@… or an absolute local path")
	}
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	name := as
	if name == "" {
		name = filepath.Base(strings.TrimSuffix(strings.TrimRight(url, "/"), ".git"))
		name = strings.TrimPrefix(name, "git@") // git@host:org/name → name
	}
	if name == "" || name == "." || strings.ContainsAny(name, `/\:`) || name == ".skillm" {
		return nil, errf(codes.Usage, "invalid skill name %q from git URL", name)
	}
	dst := filepath.Join(p, name)
	if _, err := os.Lstat(dst); err == nil {
		return nil, errf(codes.PrecheckFailed, "repo already has %s", dst)
	}
	// Ask the remote before promising anything: a plain folder or a mistyped
	// branch has to fail here, while the user is still looking at the preview.
	if err := e.checkGitSource(url, ref); err != nil {
		return nil, err
	}
	args := []string{"clone", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, url, dst)
	// Kind carries the branch/tag the executor passes to `git clone --branch`.
	// It used to be the literal "git" (a leftover marker), which made gitClone
	// treat every ref as empty: the preview promised --branch feature while the
	// actual clone took the default branch.
	op := model.WriteOp{
		Op: "git.clone", Path: url, Target: dst, Kind: ref,
		Note:     "git " + strings.Join(args, " "),
		Precheck: model.Precheck{TargetNotExists: true},
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "skill.add",
		CreatedAt: util.Now(), Summary: "从 Git 放入：" + name,
		Ops: []model.WriteOp{op},
		Payload: map[string]string{
			"skill": name, "source": url, "target": dst, "git": "true",
			"ref": ref,
		},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// SkillUpstream compares the recorded source commit with the current remote
// HEAD and reports local content changes since import.
func (e *Engine) SkillUpstream(id string) (map[string]any, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errf(codes.GitMissing, "git executable not found in PATH")
	}
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return nil, err
	}
	m, ok := meta.Skills[id]
	if !ok || m.Source.Type != "git" || m.Source.From == "" {
		return nil, errf(codes.Unsupported, "%s is not a git-sourced skill", id)
	}
	dir := filepath.Join(p, id)
	localCommit, localErr := gitRun(dir, "rev-parse", "HEAD")
	// The checked-out branch is what the clone actually took. Comparing it with
	// the recorded ref exposes a mismatched import instead of silently calling
	// the default branch "upstream-changed".
	localRef, _ := gitRun(dir, "rev-parse", "--abbrev-ref", "HEAD")
	ref := m.Source.Ref
	remoteArgs := []string{"ls-remote", m.Source.From, "HEAD"}
	if ref != "" {
		// A ref may be a branch or a tag; ask for both and prefer the branch.
		remoteArgs = []string{"ls-remote", m.Source.From, "refs/heads/" + ref, "refs/tags/" + ref}
	}
	// Talks to the remote, so it gets the remote budget rather than the local
	// one. The exit code is ignored here: any failure just means "unavailable".
	remoteOut, _, remoteErr := wop.GitRun(wop.GitRemoteTimeout, dir, remoteArgs...)
	remoteCommit, remoteRef := "", ""
	if remoteErr == nil {
		for _, line := range strings.Split(remoteOut, "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 || len(fields[0]) < 40 {
				continue
			}
			name := fields[1]
			if strings.HasPrefix(name, "refs/heads/") || (remoteCommit == "" && strings.HasPrefix(name, "refs/tags/")) {
				remoteCommit, remoteRef = fields[0][:40], name
			}
			if strings.HasPrefix(name, "refs/heads/") {
				break
			}
		}
	}
	curHash, hashErr := hash.ContentHash(dir, skillIgnore())

	status := "unavailable"
	// A ref that the clone did not actually check out (the pre-fix --ref bug)
	// is a mismatch of its own: the commit comparison would be meaningless.
	refMismatch := ref != "" && localRef != "" && localRef != "HEAD" && localRef != ref
	switch {
	case refMismatch:
		status = "ref-mismatch"
	case remoteCommit == "":
		status = "unavailable"
	case localErr != nil:
		status = "local-missing"
	case remoteCommit == localCommit:
		status = "up-to-date"
	default:
		status = "upstream-changed"
	}
	return map[string]any{
		"id": id, "from": m.Source.From, "ref": ref, "localRef": localRef,
		"remoteRef":   remoteRef,
		"refMismatch": refMismatch,
		"localCommit": localCommit, "remoteCommit": remoteCommit,
		"importCommit":  m.Source.Commit,
		"status":        status,
		"localModified": hashErr == nil && m.Source.ImportHash != "" && curHash != m.Source.ImportHash,
		"currentHash":   curHash, "importHash": m.Source.ImportHash,
		"remoteError": func() string {
			if remoteErr != nil {
				return remoteErr.Error()
			}
			return ""
		}(),
	}, nil
}
