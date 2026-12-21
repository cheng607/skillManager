// M1 commands: grouping, metadata editing and explicit skill removal.
// All writes go through Meta (atomic) or a persisted plan + WriteOp.
package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/frontmatter"
	"skillm/internal/hash"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// GroupList returns user-defined groups with live member counts.
func (e *Engine) GroupList() (*GroupListOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return nil, err
	}
	return groupListOf(meta), nil
}

func groupListOf(meta *model.Meta) *GroupListOut {
	counts := map[string]int{}
	for _, m := range meta.Skills {
		if m.Group != nil {
			counts[*m.Group]++
		}
	}
	items := make([]GroupRow, 0, len(meta.Groups))
	for _, g := range meta.Groups {
		items = append(items, GroupRow{
			Name: g.Name, Color: g.Color, Order: g.Order,
			Count: counts[g.Name],
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Order < items[j].Order })
	return &GroupListOut{Groups: items, Ungrouped: countUngrouped(meta)}
}

func countUngrouped(meta *model.Meta) int {
	n := 0
	for _, m := range meta.Skills {
		if m.Group == nil {
			n++
		}
	}
	return n
}

func (e *Engine) mutateGroups(fn func(*model.Meta) error) (*GroupListOut, error) {
	// Keep the mutated copy so a dry-run can report the groups it would have
	// produced instead of re-reading the (untouched) file.
	var after *model.Meta
	if _, err := e.mutateMeta("group.mutate", "更新分组元数据", func(meta *model.Meta) error {
		if err := fn(meta); err != nil {
			return err
		}
		cp := *meta
		after = &cp
		return nil
	}); err != nil {
		return nil, err
	}
	if e.DryRun && after != nil {
		return groupListOf(after), nil
	}
	return e.GroupList()
}

// GroupCreate adds a group; empty/duplicate/reserved names are rejected.
func (e *Engine) GroupCreate(name, color string) (*GroupListOut, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "未分组" {
		return nil, errf(codes.Usage, "group name is empty or reserved")
	}
	return e.mutateGroups(func(meta *model.Meta) error {
		for _, g := range meta.Groups {
			if g.Name == name {
				return errf(codes.Usage, "group %q already exists", name)
			}
		}
		order := len(meta.Groups)
		for _, g := range meta.Groups {
			if g.Order >= order {
				order = g.Order + 1
			}
		}
		if color == "" {
			color = "#007AFF"
		}
		meta.Groups = append(meta.Groups, model.Group{Name: name, Color: color, Order: order})
		return nil
	})
}

// GroupRename updates a group and migrates every member's group field.
func (e *Engine) GroupRename(oldName, newName, color string) (*GroupListOut, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" || newName == "未分组" {
		return nil, errf(codes.Usage, "group name is empty or reserved")
	}
	return e.mutateGroups(func(meta *model.Meta) error {
		var target *model.Group
		for i := range meta.Groups {
			if meta.Groups[i].Name == oldName {
				target = &meta.Groups[i]
			} else if meta.Groups[i].Name == newName {
				return errf(codes.Usage, "group %q already exists", newName)
			}
		}
		if target == nil {
			return errf(codes.NotFound, "group %q not found", oldName)
		}
		target.Name = newName
		if color != "" {
			target.Color = color
		}
		for id, m := range meta.Skills {
			if m.Group != nil && *m.Group == oldName {
				g := newName
				m.Group = &g
				meta.Skills[id] = m
			}
		}
		return nil
	})
}

// GroupDelete removes a group; members return to 未分组 without data loss.
func (e *Engine) GroupDelete(name string) (*GroupListOut, error) {
	res, err := e.mutateGroups(func(meta *model.Meta) error {
		kept := meta.Groups[:0]
		found := false
		for _, g := range meta.Groups {
			if g.Name == name {
				found = true
				continue
			}
			kept = append(kept, g)
		}
		if !found {
			return errf(codes.NotFound, "group %q not found", name)
		}
		meta.Groups = kept
		for id, m := range meta.Skills {
			if m.Group != nil && *m.Group == name {
				m.Group = nil
				meta.Skills[id] = m
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// GroupReorder accepts an ordered list of group names.
func (e *Engine) GroupReorder(names []string) (*GroupListOut, error) {
	return e.mutateGroups(func(meta *model.Meta) error {
		pos := map[string]int{}
		for i, n := range names {
			pos[n] = i
		}
		for i := range meta.Groups {
			if p, ok := pos[meta.Groups[i].Name]; ok {
				meta.Groups[i].Order = p
			}
		}
		sort.Slice(meta.Groups, func(i, j int) bool {
			return meta.Groups[i].Order < meta.Groups[j].Order
		})
		return nil
	})
}

// SkillSetGroup assigns one skill to a group (nil = 未分组).
func (e *Engine) SkillSetGroup(id string, group *string) (*SkillSetGroupOut, error) {
	if _, err := e.mutateMeta("skill.set-group", "设置 "+id+" 的分组", func(meta *model.Meta) error {
		m, ok := meta.Skills[id]
		if !ok {
			return errf(codes.NotFound, "skill %q not found", id)
		}
		if group != nil {
			valid := false
			for _, g := range meta.Groups {
				if g.Name == *group {
					valid = true
				}
			}
			if !valid {
				return errf(codes.NotFound, "group %q not found", *group)
			}
		}
		m.Group = group
		meta.Skills[id] = m
		return nil
	}); err != nil {
		return nil, err
	}
	return &SkillSetGroupOut{ID: id, Group: group}, nil
}

// SkillEnable toggles the global enabled flag. Both directions change the disk,
// so both go through the write protocol:
//   - disable is a real stop: every projection is unbound in one audited
//     transaction, and the set of tools is remembered in meta so the intent
//     survives the removed ledger rows.
//   - enable rebuilds exactly those projections and verifies them read-back,
//     because "enabled" with no junction means the tools still cannot see it.
func (e *Engine) SkillEnable(id string, enabled bool) (*SkillEnableOut, error) {
	if enabled {
		return e.skillRestoreProjections(id)
	}

	bindings := []string{}
	checkpoint, err := e.applyImmediate("skill.disable", "停用 "+id+" 并断开所有投影", func(backupDir string) ([]model.WriteOp, error) {
		p, err := e.Store.RepoPath()
		if err != nil {
			return nil, err
		}
		meta, err := e.Store.LoadMeta(p)
		if err != nil {
			return nil, err
		}
		m, ok := meta.Skills[id]
		if !ok {
			return nil, errf(codes.NotFound, "skill %q not found", id)
		}
		l, err := e.Store.LoadLedger()
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, en := range bindingsOf(l, id) {
			if !seen[en.Tool] {
				seen[en.Tool] = true
				bindings = append(bindings, en.Tool)
			}
		}
		m.Enabled = false
		// Keep the previous list when a disabled skill is disabled again, so a
		// second `skill disable` cannot erase the projections enable should
		// restore.
		if len(bindings) > 0 {
			m.PausedTools = append([]string{}, bindings...)
		}
		meta.Skills[id] = m
		metaBytes, err := jsonBytes(meta)
		if err != nil {
			return nil, err
		}
		ops := []model.WriteOp{}
		for _, en := range bindingsOf(l, id) {
			// A projection someone already deleted needs no removal op: the
			// precheck would fail and block disable, which is how a hand-deleted
			// link used to make a skill impossible to turn off. Dropping the
			// ledger row below is enough.
			if !pathExists(en.Path) {
				continue
			}
			// Remove whatever link is actually there (it may have been re-pointed
			// by hand) and record that target, so a rollback restores it as-is.
			actual, terr := wop.ReadTarget(en.Path)
			if terr != nil {
				actual = en.Target
			}
			ops = append(ops, model.WriteOp{
				Op: "link.remove", Path: en.Path, Target: actual, Kind: wop.LinkKind(),
				Precheck: model.Precheck{IsJunction: true, Target: actual},
				Note:     "停用断开投影 " + en.ID,
			})
		}
		kept := l.Entries[:0]
		for _, en := range l.Entries {
			if en.Skill != id {
				kept = append(kept, en)
			}
		}
		l.Entries = kept
		ledgerBytes, err := jsonBytes(l)
		if err != nil {
			return nil, err
		}
		metaPath := filepath.Join(p, ".skillm", "meta.json")
		ops = append(ops,
			model.WriteOp{
				Op: "file.write", Path: metaPath, Content: string(metaBytes),
				Backup: &model.BackupInfo{From: metaPath, To: filepath.Join(backupDir, "meta.json")},
				Note:   "标记 " + id + " 为已停用",
			},
			model.WriteOp{
				Op: "file.write", Path: e.Store.LedgerPath, Content: string(ledgerBytes),
				Backup: &model.BackupInfo{From: e.Store.LedgerPath, To: filepath.Join(backupDir, "ledger.json")},
				Note:   "移除 " + id + " 的账本条目",
			},
		)
		return ops, nil
	}, func() error {
		l, err := e.Store.LoadLedger()
		if err != nil {
			return err
		}
		for _, en := range bindingsOf(l, id) {
			return errf(codes.VerifyFailed, "projection %s survived disable", en.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &SkillEnableOut{ID: id, Enabled: false, Projections: bindings, Checkpoint: checkpoint}, nil
}

// skillRestoreProjections re-creates the junctions recorded in
// meta.PausedTools. Tools that no longer resolve are reported instead of
// failing the whole restore: a deleted adapter must not make a skill
// permanently unenablable.
func (e *Engine) skillRestoreProjections(id string) (*SkillEnableOut, error) {
	restored := []string{}
	skipped := []SkipEntry{}
	already := []string{}
	checkpoint, err := e.applyImmediate("skill.enable", "启用 "+id+" 并重建投影", func(backupDir string) ([]model.WriteOp, error) {
		p, err := e.Store.RepoPath()
		if err != nil {
			return nil, err
		}
		meta, err := e.Store.LoadMeta(p)
		if err != nil {
			return nil, err
		}
		m, ok := meta.Skills[id]
		if !ok {
			return nil, errf(codes.NotFound, "skill %q not found", id)
		}
		dir := filepath.Join(p, id)
		if fi, serr := os.Stat(dir); serr != nil || !fi.IsDir() {
			return nil, errf(codes.NotFound, "skill %q has no directory in the repo", id)
		}
		l, err := e.Store.LoadLedger()
		if err != nil {
			return nil, err
		}
		// The checkpoint id is the transaction id; deriving it from the backup
		// dir keeps applyImmediate's signature unchanged.
		cpID := filepath.Base(backupDir)
		ops := []model.WriteOp{}
		for _, tool := range m.PausedTools {
			a, aerr := e.loadTool(tool)
			if aerr != nil {
				skipped = append(skipped, SkipEntry{Tool: tool, Reason: aerr.Error()})
				continue
			}
			linkPath := filepath.Join(a.SkillsDir, id)
			ch, herr := hash.ContentHash(dir, a.Skill.Ignore)
			if herr != nil {
				return nil, herr
			}
			if _, serr := os.Lstat(linkPath); serr == nil {
				// Something is already there. Only a junction that points at
				// this very skill can be adopted; anything else is a conflict
				// the user has to resolve, never something we delete.
				t, terr := wop.ReadTarget(linkPath)
				if wop.IsJunction(linkPath) && terr == nil && util.SamePath(t, dir) {
					already = append(already, tool)
				} else {
					skipped = append(skipped, SkipEntry{
						Tool: tool, Reason: linkPath + " 已被占用，未改动",
					})
					continue
				}
			} else {
				ops = append(ops, model.WriteOp{
					Op: "link.create", Path: linkPath, Target: dir, Kind: wop.LinkKind(),
					Precheck: model.Precheck{NotExists: true},
					Note:     "重建投影 " + id + " → " + tool,
				})
			}
			entry := model.Entry{
				ID: id + "@" + tool, Skill: id, Tool: tool,
				Path: linkPath, Kind: wop.LinkKind(), Target: dir,
				ContentHash: ch, Ignore: a.Skill.Ignore,
				CreatedAt: util.Now(), Checkpoint: cpID,
			}
			replaced := false
			for i := range l.Entries {
				if l.Entries[i].ID == entry.ID {
					l.Entries[i], replaced = entry, true
				}
			}
			if !replaced {
				l.Entries = append(l.Entries, entry)
			}
			restored = append(restored, tool)
		}
		m.Enabled = true
		// Keep whatever could not be rebuilt, so a later enable retries it
		// instead of silently forgetting those tools.
		pending := make([]string, 0, len(skipped))
		for _, s := range skipped {
			pending = append(pending, s.Tool)
		}
		if len(pending) == 0 {
			m.PausedTools = nil
		} else {
			m.PausedTools = pending
		}
		meta.Skills[id] = m
		metaBytes, merr := jsonBytes(meta)
		if merr != nil {
			return nil, merr
		}
		ledgerBytes, lerr := jsonBytes(l)
		if lerr != nil {
			return nil, lerr
		}
		ops = append(ops,
			model.WriteOp{
				Op: "file.write", Path: e.Store.LedgerPath, Content: string(ledgerBytes),
				Backup: &model.BackupInfo{From: e.Store.LedgerPath, To: filepath.Join(backupDir, "ledger.json")},
				Note:   "登记 " + id + " 的投影",
			},
			model.WriteOp{
				Op: "file.write", Path: filepath.Join(p, ".skillm", "meta.json"), Content: string(metaBytes),
				Backup: &model.BackupInfo{From: filepath.Join(p, ".skillm", "meta.json"), To: filepath.Join(backupDir, "meta.json")},
				Note:   "标记 " + id + " 为已启用",
			},
		)
		return ops, nil
	}, func() error {
		l, err := e.Store.LoadLedger()
		if err != nil {
			return err
		}
		for _, en := range bindingsOf(l, id) {
			if !wop.IsJunction(en.Path) {
				return errf(codes.VerifyFailed, "projection %s was not restored", en.ID)
			}
			t, terr := wop.ReadTarget(en.Path)
			if terr != nil || !util.SamePath(t, en.Target) {
				return errf(codes.VerifyFailed, "projection %s points at %q, want %q", en.ID, t, en.Target)
			}
			ch, herr := hash.ContentHash(en.Path, en.Ignore)
			if herr != nil || ch != en.ContentHash {
				return errf(codes.VerifyFailed, "projection %s is not readable through the junction", en.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, s := range skipped {
		e.log("warn: 投影跳过 " + s.Tool + ": " + s.Reason)
	}
	return &SkillEnableOut{
		ID: id, Enabled: true, Projections: restored,
		AlreadyProjected: &already, Skipped: &skipped,
		Checkpoint: checkpoint,
	}, nil
}

// SkillShow returns frontmatter, a shallow file tree and the content hash.
func (e *Engine) SkillShow(id string) (*SkillShowOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(p, id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil, errf(codes.NotFound, "skill %q not found", id)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return nil, err
	}
	m := meta.Skills[id]
	fm := readFrontmatter(filepath.Join(dir, "SKILL.md"), adapter.Frontmatter{
		Required: []string{"name", "description"},
	})
	ignore := []string{"BUILD_INFO.json", ".DS_Store", "Thumbs.db"}
	ch, err := hash.ContentHash(dir, ignore)
	if err != nil {
		return nil, err
	}
	var files []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(files)
	l, _ := e.Store.LoadLedger()
	bindings := []model.Entry{}
	for _, en := range bindingsOf(l, id) {
		bindings = append(bindings, en)
	}
	return &SkillShowOut{
		ID: id, Meta: m, Frontmatter: fm.Flat, FrontmatterTree: fm.Tree,
		Files: files, ContentHash: ch, Bindings: bindings,
		Warnings: fm.Warnings,
	}, nil
}

// validSkillName rejects names that cannot be a folder name or would not
// survive a round trip through the SKILL.md header.
func validSkillName(name string) error {
	switch {
	case name == "" || name == ".skillm":
		return errf(codes.Usage, "invalid skill name %q", name)
	case strings.ContainsAny(name, `/\:*?"<>|`):
		return errf(codes.Usage, "invalid skill name %q: must not contain path or shell separators", name)
	case strings.HasPrefix(name, ".") || strings.HasSuffix(name, "."):
		return errf(codes.Usage, "invalid skill name %q: must not start or end with a dot", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return errf(codes.Usage, "invalid skill name %q: control characters are not allowed", name)
		}
	}
	return nil
}

// SkillNew creates an empty skill folder with a valid SKILL.md template.
//
// name and desc are user input, so both are emitted through frontmatter.Scalar:
// a desc containing a newline (or a "---" line) must stay a description instead
// of re-declaring frontmatter keys.
func (e *Engine) SkillNew(name, desc string) (*SkillNewOut, error) {
	name = frontmatter.Clean(strings.TrimSpace(name))
	if err := validSkillName(name); err != nil {
		return nil, err
	}
	desc = frontmatter.Clean(strings.TrimSpace(desc))
	if desc == "" {
		desc = "Describe when this skill should be used."
	}
	var dir string
	_, err := e.applyImmediate("skill.new", "新建技能 "+name, func(backupDir string) ([]model.WriteOp, error) {
		p, err := e.Store.RepoPath()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(p, name)
		if _, err := os.Lstat(dir); err == nil {
			return nil, errf(codes.PrecheckFailed, "skill %q already exists", name)
		}
		meta, err := e.Store.LoadMeta(p)
		if err != nil {
			return nil, err
		}
		meta.Skills[name] = model.SkillMeta{
			Group: nil, Tags: []string{}, Enabled: true,
			Source: model.Source{Type: "manual", At: util.Now()}, AddedAt: util.Now(),
		}
		metaBytes, err := jsonBytes(meta)
		if err != nil {
			return nil, err
		}
		manifest := filepath.Join(dir, "SKILL.md")
		content := "---\nname: " + frontmatter.Scalar(name) +
			"\ndescription: " + frontmatter.Scalar(desc) +
			"\n---\n\n# " + name + "\n\n"
		metaPath := filepath.Join(p, ".skillm", "meta.json")
		return []model.WriteOp{
			{Op: "mkdir", Path: dir, Precheck: model.Precheck{NotExists: true}, Note: "创建 " + dir},
			{Op: "file.write", Path: manifest, Content: content,
				Precheck: model.Precheck{NotExists: true}, Note: "新建 SKILL.md"},
			{Op: "file.write", Path: metaPath, Content: string(metaBytes),
				Backup: &model.BackupInfo{From: metaPath, To: filepath.Join(backupDir, "meta.json")},
				Note:   "登记 " + name},
		}, nil
	}, func() error {
		// Read back what actually landed on disk: the header must still name
		// this skill. If escaping ever regresses, the transaction rolls back
		// instead of leaving a skill every tool will reject.
		doc, err := frontmatter.ParseFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			return errf(codes.Frontmatter, "SKILL.md 无法回读: %v", err)
		}
		if got := doc.Flat["name"]; got != name {
			return errf(codes.Frontmatter, "SKILL.md 的 name 回读为 %q，应为 %q", got, name)
		}
		if got := doc.Flat["description"]; got != desc {
			return errf(codes.Frontmatter, "SKILL.md 的 description 未能原样回读")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &SkillNewOut{ID: name, Path: dir}, nil
}

// SkillRemovePlan moves the folder into a backup directory instead of deleting
// it, so the operation is reversible from a checkpoint.
func (e *Engine) SkillRemovePlan(id string) (*model.Plan, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	src := filepath.Join(p, id)
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return nil, errf(codes.NotFound, "skill %q not found", id)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	if bs := bindingsOf(l, id); len(bs) > 0 {
		be := errf(codes.PrecheckFailed, "%s still has %d projection(s); unbind first", id, len(bs))
		be.Hint = "run unbind plan/apply for each projection first"
		return nil, be
	}
	cpID := util.CheckpointID()
	dst := filepath.Join(e.Store.BackupsDir, cpID, "removed", id)
	op := model.WriteOp{
		Op: "dir.move", Path: src, Target: dst,
		Precheck: model.Precheck{TargetNotExists: true},
		Note:     fmt.Sprintf("move %q to backup %q", src, dst),
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "skill.remove",
		CreatedAt: util.Now(), Summary: "移出仓库：" + id, Ops: []model.WriteOp{op},
		Payload: map[string]string{"skill": id, "checkpoint": cpID, "from": src, "to": dst},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// SkillRemoveApply executes the move and records the checkpoint.
func (e *Engine) SkillRemoveApply(planID string) (*SkillRemoveOut, error) {
	out := &SkillRemoveOut{}
	plan, _, err := e.planForApply(planID, "skill.remove", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	lock, err := e.Store.AcquireLock("skill.remove " + plan.Payload["skill"])
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(plan.Ops[0].Target), 0o755); err != nil {
		return nil, err
	}
	t, err := e.beginTxn("skill.remove", planID, len(plan.Ops))
	if err != nil {
		return nil, err
	}
	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	fail := func(stage string, cause error) (*SkillRemoveOut, error) {
		return nil, e.failTxn(t, done, stage, cause)
	}
	if execErr != nil {
		return fail("skill.remove.execute", execErr)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return fail("skill.remove.loadMeta", err)
	}
	entryBytes, _ := json.Marshal(meta.Skills[plan.Payload["skill"]])
	delete(meta.Skills, plan.Payload["skill"])
	if err := e.Store.SaveMeta(p, meta); err != nil {
		return fail("skill.remove.saveMeta", err)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return fail("skill.remove.loadLedger", err)
	}
	lh, _ := util.HashJSON(l)
	cp := model.Checkpoint{
		ID: plan.Payload["checkpoint"], At: util.Now(),
		Summary:   "移出仓库 " + plan.Payload["skill"],
		Forward:   plan.Ops,
		BackupDir: filepath.Dir(plan.Ops[0].Target),
		PostState: model.PostState{LedgerHash: lh},
		Payload: map[string]string{
			"action": "skill.remove", "skill": plan.Payload["skill"],
			"meta": string(entryBytes),
		},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return fail("skill.remove.saveCheckpoint", err)
	}
	t.Done(cp.ID)
	out.Skill, out.MovedTo, out.Checkpoint = plan.Payload["skill"], plan.Ops[0].Target, cp.ID
	e.finishApply(planID, out, nil)
	return out, nil
}

// SkillApply dispatches a skill.* plan to its matching executor.
func (e *Engine) SkillApply(planID string) (any, error) {
	// A live plan is not there; a receipt knows which kind it was, so ask it
	// instead of replaying the same id as skill.add first and skill.remove
	// second (which decoded the same receipt into two different shapes).
	if c, cerr := e.Store.LoadConsumedPlan(planID); cerr == nil {
		switch c.Plan.Kind {
		case "skill.add":
			return e.SkillAddApply(planID)
		case "skill.remove":
			return e.SkillRemoveApply(planID)
		}
	}
	live, err := e.Store.LoadPlan(planID)
	if err != nil {
		return nil, err
	}
	switch live.Kind {
	case "skill.add":
		return e.SkillAddApply(planID)
	case "skill.remove":
		return e.SkillRemoveApply(planID)
	default:
		return nil, errf(codes.PlanStale, "plan %s is not a skill plan", planID)
	}
}

// ToolScan lists skill-looking directories inside a tool's skills dir and
// marks which ones already exist in the repo. Used by the 收编 entry.
//
// When the repo already has a skill of the same name, the item carries a file
// level diff instead of a bare "已在仓库" tag: 并入 overwrites nothing (the repo
// copy is the surviving one), so the user has to see what that decision throws
// away before clicking.
func (e *Engine) ToolScan(tool string) (*ToolScanOut, error) {
	a, err := e.loadTool(tool)
	if err != nil {
		return nil, err
	}
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(a.SkillsDir)
	if err != nil {
		return nil, err
	}
	items := make([]ScanItem, 0)
	for _, en := range entries {
		name := en.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		dir := filepath.Join(a.SkillsDir, name)
		if _, err := os.Stat(filepath.Join(dir, a.Skill.Manifest)); err != nil {
			continue
		}
		repoDir := filepath.Join(p, name)
		_, inRepoErr := os.Stat(repoDir)
		link := wop.IsJunction(dir)
		item := ScanItem{
			Name: name, Path: dir,
			InRepo: inRepoErr == nil, Junction: link,
		}
		if link {
			item.Target, _ = wop.ReadTarget(dir)
		}
		if item.InRepo {
			item.RepoPath = repoDir
			item.Diff = diffTrees(dir, repoDir, a.Skill.Ignore)
		}
		items = append(items, item)
	}
	return &ToolScanOut{Tool: tool, SkillsDir: a.SkillsDir, Items: items}, nil
}

// diffTrees compares the tool-directory copy against the repo copy with the
// adapter's ignore list, so volatile files (workbuddy's BUILD_INFO.json) do not
// show up as differences on every scan. A read failure degrades to no diff
// rather than hiding the row: the scan is a listing first, a diff second.
func diffTrees(toolDir, repoDir string, ignore []string) *ScanDiff {
	toolTree, err := hash.Tree(toolDir, ignore)
	if err != nil {
		return nil
	}
	repoTree, err := hash.Tree(repoDir, ignore)
	if err != nil {
		return nil
	}
	d := &ScanDiff{Files: []string{}}
	// Sorted iteration keeps the sample list stable between scans; map order
	// would make the same difference look like a new one every time.
	keys := make([]string, 0, len(toolTree)+len(repoTree))
	for k := range toolTree {
		keys = append(keys, k)
	}
	for k := range repoTree {
		if _, dup := toolTree[k]; !dup {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		h, inTool := toolTree[k]
		r, inRepo := repoTree[k]
		mark := ""
		switch {
		case inTool && !inRepo:
			mark = "+"
			d.Added++
		case !inTool && inRepo:
			mark = "-"
			d.Removed++
		case h != r:
			mark = "~"
			d.Changed++
		default:
			continue
		}
		if len(d.Files) < 6 {
			d.Files = append(d.Files, mark+" "+k)
		}
	}
	d.Same = d.Added == 0 && d.Removed == 0 && d.Changed == 0
	return d
}
