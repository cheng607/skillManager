// Package engine implements the core commands. Every filesystem mutation goes
// through plan -> apply -> verify -> commit with a checkpoint.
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
	"skillm/internal/store"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// BizError is a blocking, coded error. Warnings never use this type.
type BizError struct {
	Code codes.Code
	Msg  string
	Path string
	Hint string
}

func (e *BizError) Error() string { return string(e.Code) + ": " + e.Msg }

func errf(code codes.Code, format string, args ...any) *BizError {
	return &BizError{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Engine is the stateless command dispatcher; state lives in Store.
type Engine struct {
	Store     *store.Store
	Emit      func(string)
	EmitEvent func(model.Event)
	TaskID    string

	// DryRun makes every command run its real validation and operation
	// building but stop before the first byte reaches the disk. Preview holds
	// what would have been done, so the CLI can show it.
	DryRun  bool
	Preview *model.Plan
}

// New opens machine state and wires progress logging to stderr by default.
func New(emit func(string)) (*Engine, error) {
	s, err := store.Open()
	if err != nil {
		return nil, err
	}
	if emit == nil {
		emit = func(string) {}
	}
	return &Engine{Store: s, Emit: emit, EmitEvent: func(model.Event) {}}, nil
}

func (e *Engine) log(msg string) {
	e.Emit(msg)
}

// emitEvent sends a structured NDJSON event to the shell. Shells may ignore
// it; the single JSON result on stdout is always authoritative.
func (e *Engine) emitEvent(ev model.Event) {
	if e.EmitEvent == nil {
		return
	}
	if ev.TaskID == "" {
		ev.TaskID = e.TaskID
	}
	e.EmitEvent(ev)
}

// ---------------------------------------------------------------- repo

// RepoInit initializes D:/skills (or --path) without touching existing content.
func (e *Engine) RepoInit(path string, force bool) (*RepoInitOut, error) {
	if strings.TrimSpace(path) == "" {
		// Never fall back to the working directory: running this by accident in
		// a project folder used to turn it into a repository with no prompt.
		be := errf(codes.Usage, "repo init 需要显式路径")
		be.Hint = "传 --path <目录>；要在当前目录初始化请加 --here"
		return nil, be
	}
	p, err := util.Abs(path)
	if err != nil {
		return nil, errf(codes.Usage, "invalid path %q: %v", path, err)
	}
	identity := filepath.Join(p, ".skillm", "repo.json")
	if _, err := os.Stat(identity); err == nil && !force {
		r, _ := e.Store.LoadRepo(p)
		// Already a repository: the only thing `repo init --path` can still mean
		// is "make it the active one". Silently keeping the old config was how a
		// later `skill add` ended up writing into a different repo than the path
		// the operator just passed in.
		switched, err := e.activateRepo(p)
		if err != nil {
			return nil, err
		}
		return &RepoInitOut{Path: p, ID: r.ID, AlreadyInitialized: true, Switched: &switched}, nil
	}
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return nil, errf(codes.Usage, "%s exists but is not a directory", p)
	}

	r := model.Repo{Schema: 1, ID: util.ShortID(), CreatedAt: util.Now()}
	m := model.Meta{Schema: 1, Skills: map[string]model.SkillMeta{}, Groups: []model.Group{}}
	c, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	c.RepoPath = p
	repoBytes, _ := jsonBytes(&r)
	metaBytes, _ := jsonBytes(&m)
	cfgBytes, _ := jsonBytes(c)

	_, err = e.applyImmediate("repo.init", "初始化仓库 "+p, func(backupDir string) ([]model.WriteOp, error) {
		stateDir := filepath.Join(p, ".skillm")
		write := func(path, content, name string, newFile bool) model.WriteOp {
			op := model.WriteOp{Op: "file.write", Path: path, Content: content, Note: name}
			if newFile {
				op.Precheck.NotExists = true
			} else {
				op.Backup = &model.BackupInfo{From: path, To: filepath.Join(backupDir, name+".bak")}
			}
			return op
		}
		ops := []model.WriteOp{{Op: "mkdir", Path: stateDir}}
		ops = append(ops,
			write(identity, string(repoBytes), "repo.json", !force),
			write(filepath.Join(stateDir, "meta.json"), string(metaBytes), "meta.json", !force),
			write(filepath.Join(stateDir, ".gitignore"), "*.tmp\n*.log\n", "gitignore", !force),
		)
		if _, statErr := os.Stat(e.Store.ConfigPath); statErr == nil {
			ops = append(ops, write(e.Store.ConfigPath, string(cfgBytes), "config.json", false))
		} else {
			ops = append(ops, write(e.Store.ConfigPath, string(cfgBytes), "config.json", true))
		}
		return ops, nil
	}, func() error {
		got, err := e.Store.LoadConfig()
		if err != nil || !util.SamePath(got.RepoPath, p) {
			return errf(codes.VerifyFailed, "config does not point at the new repository")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &RepoInitOut{Path: p, ID: r.ID, AlreadyInitialized: false}, nil
}

// activateRepo points config.json at an existing repository. It is a no-op when
// the config already points there, and goes through the write protocol (backup
// + checkpoint) when it does not.
func (e *Engine) activateRepo(p string) (bool, error) {
	c, err := e.Store.LoadConfig()
	if err != nil {
		return false, err
	}
	if util.SamePath(c.RepoPath, p) {
		return false, nil
	}
	c.RepoPath = p
	cfgBytes, err := jsonBytes(c)
	if err != nil {
		return false, err
	}
	_, err = e.applyImmediate("repo.activate", "切换活动仓库 "+p, func(backupDir string) ([]model.WriteOp, error) {
		op := model.WriteOp{Op: "file.write", Path: e.Store.ConfigPath, Content: string(cfgBytes), Note: "config.json → " + p}
		if _, statErr := os.Stat(e.Store.ConfigPath); statErr == nil {
			op.Backup = &model.BackupInfo{From: e.Store.ConfigPath, To: filepath.Join(backupDir, "config.json")}
		} else {
			op.Precheck.NotExists = true
		}
		return []model.WriteOp{op}, nil
	}, func() error {
		got, err := e.Store.LoadConfig()
		if err != nil || !util.SamePath(got.RepoPath, p) {
			return errf(codes.VerifyFailed, "config does not point at %s", p)
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

// RepoInfo reports path, skill count, byte size and ledger count.
func (e *Engine) RepoInfo() (*RepoInfoOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	r, err := e.Store.LoadRepo(p)
	if err != nil {
		return nil, err
	}
	skills, _ := e.skillDirs(p)
	var bytes int64
	for _, s := range skills {
		filepath.WalkDir(filepath.Join(p, s), func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, e2 := d.Info(); e2 == nil {
					bytes += fi.Size()
				}
			}
			return nil
		})
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	_, gitErr := os.Stat(filepath.Join(p, ".git"))
	return &RepoInfoOut{
		Path: p, ID: r.ID, CreatedAt: r.CreatedAt,
		SkillCount: len(skills), Bytes: bytes,
		Git: gitErr == nil, Bindings: len(l.Entries),
	}, nil
}

func (e *Engine) skillDirs(repoPath string) ([]string, error) {
	entries, err := os.ReadDir(repoPath)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, en := range entries {
		if !en.IsDir() || strings.HasPrefix(en.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(repoPath, en.Name(), ".skillm-skip")); err == nil {
			continue
		}
		out = append(out, en.Name())
	}
	sort.Strings(out)
	return out, nil
}

// ---------------------------------------------------------------- skill

// SkillListFilter mirrors the documented `skill list` flags. An empty filter
// lists everything.
type SkillListFilter struct {
	Group string // exact group name; "未分组"/"ungrouped"/"null" selects ungrouped
	State string // on|off|"" (enabled / disabled / both)
	Query string // case-insensitive match on id, description or tags
}

// SkillList merges the filesystem (truth of existence) with meta.json (truth
// of metadata), auto-healing missing metadata entries.
func (e *Engine) SkillList() (*SkillListOut, error) {
	return e.SkillListFiltered(SkillListFilter{})
}

// SkillListFiltered is SkillList with the CLI/UI filters applied. Filtering
// happens after the join so `total` still reports the repo size.
func (e *Engine) SkillListFiltered(f SkillListFilter) (*SkillListOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return nil, err
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	dirs, err := e.skillDirs(p)
	if err != nil {
		return nil, err
	}
	// Heal missing metadata in memory only. SkillList is a read command: a
	// read-modify-write here used to clobber concurrent real writes (group
	// rename, set-group, disable) that had updated meta.json in between.
	// The heal becomes durable on the next genuine write transaction.
	items := make([]SkillRow, 0, len(dirs))
	for _, name := range dirs {
		m, ok := meta.Skills[name]
		if !ok {
			m = model.SkillMeta{
				Group: nil, Tags: []string{}, Enabled: true,
				Source:  model.Source{Type: "manual", At: util.Now()},
				AddedAt: util.Now(),
			}
			meta.Skills[name] = m
		}
		manifest := filepath.Join(p, name, "SKILL.md")
		_, hasManifest := os.Stat(manifest)
		fm := readFrontmatter(manifest, adapter.Frontmatter{})
		bindings := []string{}
		for _, en := range bindingsOf(l, name) {
			bindings = append(bindings, en.Tool)
		}
		items = append(items, SkillRow{
			ID: name, Group: m.Group, Tags: m.Tags,
			Enabled: m.Enabled, Source: m.Source.Type,
			Manifest: hasManifest == nil, AddedAt: m.AddedAt,
			Description: fm.Flat["description"], Bindings: bindings,
			From: m.Source.From,
		})
	}
	for name, m := range meta.Skills {
		if _, err := os.Stat(filepath.Join(p, name)); os.IsNotExist(err) {
			m.Enabled = false
			meta.Skills[name] = m
		}
	}
	state, err := normalizeState(f.State)
	if err != nil {
		return nil, err
	}
	total := len(items)
	kept := make([]SkillRow, 0, len(items))
	for _, it := range items {
		if matchesSkillFilter(it, f, state) {
			kept = append(kept, it)
		}
	}
	res := &SkillListOut{Skills: kept, Count: len(kept), Total: total}
	if f.Group != "" || f.State != "" || f.Query != "" {
		res.Filters = &SkillListFilters{Group: f.Group, State: f.State, Q: f.Query}
	}
	return res, nil
}

// normalizeState turns the documented --state values into a tri-state, and
// rejects anything else instead of quietly returning an empty list.
func normalizeState(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all", "any":
		return "", nil
	case "on", "true", "enabled", "enable":
		return "on", nil
	case "off", "false", "disabled", "disable":
		return "off", nil
	}
	return "", errf(codes.Usage, "invalid --state %q: expected on or off", raw)
}

// matchSkillFilter applies group, state and free-text filters to one row.
func matchesSkillFilter(it SkillRow, f SkillListFilter, state string) bool {
	if f.Group != "" {
		group := it.Group
		switch strings.ToLower(strings.TrimSpace(f.Group)) {
		case "null", "ungrouped", "", "未分组":
			if group != nil {
				return false
			}
		default:
			if group == nil || *group != f.Group {
				return false
			}
		}
	}
	switch state {
	case "":
	case "on":
		if !it.Enabled {
			return false
		}
	case "off":
		if it.Enabled {
			return false
		}
	default:
		return false
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(it.ID), q) {
		return true
	}
	if strings.Contains(strings.ToLower(it.Description), q) {
		return true
	}
	for _, t := range it.Tags {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

// SkillAddPlan prepares a 收编 (move) of an existing skill folder into the repo.
func (e *Engine) SkillAddPlan(srcRaw, as string, move, replace bool) (*model.Plan, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	src, err := util.Abs(srcRaw)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(src)
	if err != nil || !fi.IsDir() {
		return nil, errf(codes.Usage, "source folder not found: %s", src)
	}
	name := as
	if name == "" {
		name = filepath.Base(src)
	}
	if name == "" || name == "." || strings.ContainsAny(name, `/\:`) || name == ".skillm" {
		return nil, errf(codes.Usage, "invalid skill name %q", name)
	}
	if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
		return nil, errf(codes.Frontmatter, "%s has no SKILL.md", src)
	}
	dst := filepath.Join(p, name)
	// Importing a folder that already lives inside the repo would copy the
	// repo into itself. Refuse before anything touches the disk.
	if util.SamePath(src, p) || strings.HasPrefix(strings.ToLower(src)+string(filepath.Separator), strings.ToLower(p)+string(filepath.Separator)) {
		return nil, errf(codes.Usage, "%s is already inside the repo (%s)", src, p)
	}
	// Moving a junction would put a link into the repo instead of content: the
	// folder the user sees is not a folder. Copy mode reads through it fine, so
	// only --move is refused.
	if move && wop.IsJunction(src) {
		t, _ := wop.ReadTarget(src)
		return nil, errf(codes.PrecheckFailed,
			"%s 是链接（指向 %s），并入只接管真实目录；先决定那个目录的去留，再用复制方式放入", src, t)
	}
	// 收编一步到位：源就在某个工具的技能目录里时，移走目录会让那个工具立刻
	// 读不到它。「并入」的语义是接管并继续可用，所以同一事务里补一条投影。
	// 建不了投影的两种情形（该工具要求 copy、frontmatter 过不了它的规则）在
	// 摘要里写明理由，不让「并入」悄悄变成「从工具里消失」；源本身是链接的
	// 情况更早就拒绝了。
	var back *adoptBack
	if move {
		back = e.adoptBacklink(src, name)
	}
	// 仓库已有同名是「要不要换掉」的决定，不是错误：批量接入时逐条给差异，
	// 选「并入」就等于让工具目录里的这份接管。旧版不删，移进备份区，路径写进
	// 预演摘要——替换必须是可回退的，否则「并入」就成了数据丢失的委婉说法。
	replaceDir, cpStamp := "", ""
	if pathExists(dst) {
		if !move || !replace || back == nil || back.Path == "" {
			be := errf(codes.PrecheckFailed, "repo already has %s", dst)
			switch {
			case !move:
				be.Hint = "要保留仓库版就换一个 --as 名字；要让工具目录里的版本接管，用 --move --replace（旧版移入备份区）"
			case back == nil:
				be.Hint = "源不在任何工具的技能目录里；先移走仓库里的同名 skill，或换一个 --as 名字"
			case back.Path == "":
				be.Hint = back.Note
			default:
				be.Hint = "加 --replace 让工具目录里的版本替换仓库里的同名版本（旧版移入备份区）"
			}
			return nil, be
		}
		if wop.IsJunction(dst) {
			return nil, errf(codes.PrecheckFailed, "仓库里的 %s 是链接，替换会拆掉它指向的内容；先处理那条链接", dst)
		}
		cpStamp = util.Stamp(time.Now()) + "-" + util.ShortID()
		replaceDir = filepath.Join(e.Store.BackupsDir, cpStamp, "replaced-"+name)
	}
	// Two import modes, both transactional:
	//   copy (default) — the repo takes a snapshot; the source folder stays put
	//                    and is recorded as the origin. Nothing is destroyed.
	//   move (--move)  — the folder itself becomes the repo copy (ownership
	//                    transfer): same content, one location afterwards.
	var op model.WriteOp
	ops := []model.WriteOp{}
	summary := "复制进仓库：" + name
	if replaceDir != "" {
		// 先腾位置再搬进来：dir.move 的 TargetNotExists 只有在旧版离开后才成立。
		ops = append(ops, model.WriteOp{
			Op: "dir.move", Path: dst, Target: replaceDir,
			Precheck: model.Precheck{TargetNotExists: true},
			Note:     fmt.Sprintf(`move "%s" "%s"`, dst, replaceDir),
		})
	}
	if move {
		op = model.WriteOp{
			Op: "dir.move", Path: src, Target: dst,
			Precheck: model.Precheck{TargetNotExists: true},
			Note:     fmt.Sprintf(`move "%s" "%s"`, src, dst),
		}
		summary = "收编进仓库（移动）：" + name
		if replaceDir != "" {
			summary = "替换仓库里的同名版本（旧版移入备份）"
		}
		if back != nil {
			if back.Path != "" {
				summary += "并接回 " + back.ToolName + "：" + name
			} else {
				summary += "；未接回 " + back.ToolName + "（" + back.Note + "）"
			}
		}
	} else {
		op = model.WriteOp{
			Op: "dir.copy", Path: src, Target: dst,
			Precheck: model.Precheck{TargetNotExists: true},
			Note:     fmt.Sprintf(`copy "%s" "%s"`, src, dst),
		}
	}
	ops = append(ops, op)
	payload := map[string]string{
		"skill": name, "source": src, "target": dst,
		"mode": map[bool]string{true: "move", false: "copy"}[move],
	}
	if replaceDir != "" {
		payload["replace"], payload["replacedDir"], payload["checkpoint"] = "true", replaceDir, cpStamp
	}
	if back != nil {
		// link.create runs after dir.move: the precheck NotExists is only true
		// once the folder has left, and rollback compensates in reverse order
		// (remove the link, then move the folder back).
		if back.Path != "" {
			ops = append(ops, model.WriteOp{
				Op: "link.create", Path: back.Path, Target: dst, Kind: wop.LinkKind(),
				Precheck: model.Precheck{NotExists: true},
				Note:     fmt.Sprintf(`mklink /J "%s" "%s"`, back.Path, dst),
			})
			payload["backLink"], payload["backTool"] = back.Path, back.Tool
			payload["backHash"], payload["backIgnore"] = back.Hash, encodeIgnore(back.Ignore)
		} else {
			// Still worth carrying: the UI says why the tool lost sight of it
			// instead of reporting a plain "收编成功".
			payload["backTool"], payload["backNote"] = back.Tool, back.Note
		}
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "skill.add",
		CreatedAt: util.Now(), Summary: summary, Ops: ops,
		Payload: payload,
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// adoptBack describes the projection 收编 has to rebuild: a folder taken out of
// a tool's skills dir stops being visible to that tool the moment it moves.
type adoptBack struct {
	Tool     string
	ToolName string
	Path     string   // empty when the projection cannot be rebuilt
	Hash     string   // content hash the projection must read back as
	Ignore   []string // adapter-declared volatile files
	Note     string   // why Path is empty (Chinese, shown in the plan summary)
}

// adoptBacklink finds the tool whose skills dir directly contains src. Only the
// immediate parent counts: a folder nested deeper is not something this tool
// loads as a skill, so claiming ownership of it would be a guess.
func (e *Engine) adoptBacklink(src, name string) *adoptBack {
	parent := filepath.Dir(src)
	for _, id := range adapter.All() {
		a, err := adapter.Load(id)
		if err != nil {
			continue
		}
		if err := a.Probe(); err != nil {
			continue
		}
		if !sameDir(parent, a.SkillsDir) {
			continue
		}
		back := &adoptBack{Tool: a.ID, ToolName: a.Name}
		if a.CopyOnly() {
			// Saying "接不回去" without the reason reads like a bug; the reason
			// is that this tool wants copies, and this version only makes links.
			back.Note = "该工具要求 copy 部署，本版本只会建链接"
			return back
		}
		if err := a.CheckFrontmatter(src, name); err != nil {
			back.Note = "SKILL.md 过不了 " + a.Name + " 的规则：" + err.Error()
			return back
		}
		h, herr := hash.ContentHash(src, a.Skill.Ignore)
		if herr != nil {
			back.Note = "读不到内容：" + herr.Error()
			return back
		}
		back.Path, back.Hash, back.Ignore = filepath.Join(a.SkillsDir, name), h, a.Skill.Ignore
		return back
	}
	return nil
}

// sameDir compares directory identity, not spelling: %TEMP% is a short name on
// this machine and adapters may spell a path with forward slashes, so a string
// comparison would miss the very folder the tool actually reads.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ka, ok := util.DirKey(a)
	if ok {
		if kb, ok := util.DirKey(b); ok {
			return ka == kb
		}
	}
	ca, _ := util.Canonical(a)
	cb, _ := util.Canonical(b)
	return ca == cb
}

// SkillAddApply executes a 收编 plan and records its metadata.
func (e *Engine) SkillAddApply(planID string) (*SkillAddOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	out := &SkillAddOut{}
	plan, _, err := e.planForApply(planID, "skill.add", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	name, src := plan.Payload["skill"], plan.Payload["source"]
	lock, err := e.Store.AcquireLock("skill.add " + name)
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	// Check recovery state under the lock: a concurrent writer's txn.start is
	// not a crashed transaction.
	if err := e.guardRecovery(); err != nil {
		return nil, err
	}
	t, err := e.beginTxn("skill.add", planID, len(plan.Ops))
	if err != nil {
		return nil, err
	}
	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	if execErr != nil {
		return nil, e.failTxn(t, done, "skill.add.execute", execErr)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		return nil, e.failTxn(t, done, "skill.add.loadMeta", err)
	}
	srcMeta := model.Source{Type: "import", From: src, At: util.Now()}
	if plan.Payload["git"] == "true" {
		srcMeta.Type = "git"
		srcMeta.Ref = plan.Payload["ref"]
		if commit, gerr := gitRun(plan.Payload["target"], "rev-parse", "HEAD"); gerr == nil {
			srcMeta.Commit = commit
		}
	}
	// Record the imported content so later drift between the origin folder and
	// the repo copy is observable instead of silently accepted.
	if ch, herr := hash.ContentHash(plan.Payload["target"], skillIgnore()); herr == nil {
		srcMeta.ImportHash = ch
	}
	prevMeta, hadMeta := meta.Skills[name]
	sm := model.SkillMeta{
		Group: nil, Tags: []string{}, Enabled: true,
		Source: srcMeta, AddedAt: util.Now(),
	}
	if hadMeta && plan.Payload["replace"] == "true" {
		// 替换换的是内容，不是它在库里的位置：分组与标签留着，否则「并入」
		// 顺手把这个 skill 从它所在的分组里踢出去。
		sm.Group, sm.Tags = prevMeta.Group, prevMeta.Tags
	}
	meta.Skills[name] = sm
	if err := e.Store.SaveMeta(p, meta); err != nil {
		return nil, e.failTxn(t, done, "skill.add.saveMeta", err)
	}
	// The projection 收编 rebuilt is only ours if the ledger says so: a junction
	// without a row is exactly the "untracked link" doctor warns about, and
	// neither bind nor unbind would ever touch it again.
	if linkPath := plan.Payload["backLink"]; linkPath != "" {
		backHash, backIgnore := plan.Payload["backHash"], decodeIgnore(plan.Payload["backIgnore"])
		got, terr := wop.ReadTarget(linkPath)
		if !wop.IsJunction(linkPath) || terr != nil || !util.SamePath(got, plan.Payload["target"]) {
			return nil, e.failTxn(t, done, "skill.add.verifyLink", errf(codes.VerifyFailed,
				"%s 没有指向仓库里的 %s（got %q）", linkPath, plan.Payload["target"], got))
		}
		if backHash != "" {
			if read, herr := hash.ContentHash(linkPath, backIgnore); herr != nil || read != backHash {
				return nil, e.failTxn(t, done, "skill.add.verifyReadBack", errf(codes.VerifyFailed,
					"通过投影读回的内容与计划不符：%v", herr))
			}
		}
		repoID := ""
		if r, rerr := e.Store.LoadRepo(p); rerr == nil {
			repoID = r.ID
		}
		l, lerr := e.Store.LoadLedger()
		if lerr != nil {
			return nil, e.failTxn(t, done, "skill.add.loadLedger", lerr)
		}
		if l.RepoID != "" && repoID != "" && l.RepoID != repoID {
			return nil, e.failTxn(t, done, "skill.add.repoMismatch",
				errf(codes.RepoMismatch, "ledger belongs to another repo (%s != %s)", l.RepoID, repoID))
		}
		l.RepoID = repoID
		entry := model.Entry{
			ID: name + "@" + plan.Payload["backTool"], Skill: name, Tool: plan.Payload["backTool"],
			Path: linkPath, Kind: wop.LinkKind(), Target: plan.Payload["target"],
			ContentHash: backHash, Ignore: backIgnore, CreatedAt: util.Now(), Checkpoint: planID,
		}
		replaced, prevEntry, hadEntry := false, model.Entry{}, false
		for i, en := range l.Entries {
			if en.ID == entry.ID {
				prevEntry, hadEntry = en, true
				l.Entries[i], replaced = entry, true
			}
		}
		if !replaced {
			l.Entries = append(l.Entries, entry)
		}
		if serr := e.Store.SaveLedger(l); serr != nil {
			// Roll the metadata entry back too: a skill record whose folder was
			// just moved back into the tool dir is a phantom in the library.
			// On a replace the previous record must come back, not disappear.
			if hadMeta {
				meta.Skills[name] = prevMeta
			} else {
				delete(meta.Skills, name)
			}
			_ = e.Store.SaveMeta(p, meta)
			return nil, e.failTxn(t, done, "skill.add.saveLedger", serr)
		}
		// 替换是这里唯一会覆盖已有内容的收编：留一个检查点，恢复时按逆操作把
		// 文件夹换回去（inverseOps 支持 dir.move 与 link.create），旧版本来就在
		// 备份区里没动过。
		if cpID := plan.Payload["checkpoint"]; cpID != "" {
			lh, _ := util.HashJSON(l)
			entryJSON, _ := json.Marshal(entry)
			prevJSON, metaJSON := "", ""
			if hadEntry {
				b, _ := json.Marshal(prevEntry)
				prevJSON = string(b)
			}
			if b, merr := json.Marshal(prevMeta); merr == nil {
				metaJSON = string(b)
			}
			cp := model.Checkpoint{
				ID: cpID, At: util.Now(),
				Summary:   "替换仓库里的 " + name + "（工具目录版本接管）",
				Forward:   plan.Ops,
				BackupDir: filepath.Dir(plan.Payload["replacedDir"]),
				PostState: model.PostState{LedgerHash: lh},
				Payload: map[string]string{
					"action": "skill.add.replace", "skill": name,
					"entry": string(entryJSON), "prevEntry": prevJSON, "meta": metaJSON,
				},
			}
			if serr := e.Store.SaveCheckpoint(&cp); serr != nil {
				return nil, e.failTxn(t, done, "skill.add.saveCheckpoint", serr)
			}
			out.Checkpoint = cpID
		}
		out.Linked, out.LinkPath = true, linkPath
		e.audit(txnEvent{Event: "skill.add.link", ID: planID, Entry: entry.ID, From: linkPath})
	}
	out.LinkNote = plan.Payload["backNote"]
	if dir := plan.Payload["replacedDir"]; dir != "" {
		out.ReplacedTo = dir
		e.audit(txnEvent{Event: "skill.add.replace", ID: planID, Entry: name, From: dir, To: plan.Payload["target"]})
	}
	t.Done("")
	mode := plan.Payload["mode"]
	if mode == "" {
		mode = "move" // plans written before copy mode existed were always moves
	}
	out.Skill = name
	out.Path = plan.Payload["target"]
	out.From = src
	out.Source = srcMeta.Type
	out.Mode = mode
	e.finishApply(planID, out, nil)
	return out, nil
}

// ---------------------------------------------------------------- tool

// ToolList reports detection status for every adapter: custom files in the
// user dir first, then the embedded set. A custom file overrides a built-in
// with the same id, so "editable" tells the UI which cards it may modify.
func (e *Engine) ToolList(rescan bool) (*ToolListOut, error) {
	bindings := map[string]int{}
	if l, err := e.Store.LoadLedger(); err == nil {
		for _, en := range l.Entries {
			bindings[en.Tool]++
		}
	}
	items := make([]ToolRow, 0)
	for _, id := range adapter.All() {
		a, err := adapter.Load(id)
		if err != nil {
			items = append(items, ToolRow{ID: id, Status: "unsupported", Error: err.Error()})
			continue
		}
		editable := a.Source == "custom"
		n := bindings[a.ID]
		path := a.Path
		row := ToolRow{
			ID: a.ID, Name: a.Name, Source: a.Source, AdapterPath: &path,
			Editable: &editable, Method: a.Link.Preferred,
			Marker: a.Detect.Marker, Manifest: a.Skill.Manifest,
			Bindings: &n,
			Modes:    linkModes(a), Precedence: a.Scope.Precedence,
			MaxDepth: a.Scan.MaxDepth, DedupeKey: a.Scan.DedupeKey,
			ManifestMustBeReal: a.Link.ManifestMustBeReal,
			ProjectDirs:        a.Detect.ProjectDirs, SharedDirs: a.Detect.SharedDirs,
			Verified: &a.Verified, DisableMode: a.Disable.Mode, DisableNote: a.Disable.Note,
		}
		if err := a.Probe(); err != nil {
			row.Status = "notDetected"
			row.Candidates = a.Candidates()
			row.Error = err.Error()
			items = append(items, row)
			continue
		}
		inUse, rescanFlag := a.InUse, rescan
		row.Status = "detected"
		row.SkillsDir = a.SkillsDir
		row.InUse = &inUse
		row.Candidates = a.Candidates()
		row.Rescan = &rescanFlag
		items = append(items, row)
	}
	hidden := make([]HiddenToolRow, 0)
	for _, id := range adapter.HiddenIDs() {
		it := HiddenToolRow{ID: id}
		if a, err := adapter.Builtin(id); err == nil {
			it.Name = a.Name
			it.Dirs = a.Dirs()
		}
		hidden = append(hidden, it)
	}
	return &ToolListOut{Tools: items, Hidden: hidden}, nil
}

func (e *Engine) loadTool(id string) (*adapter.Adapter, error) {
	a, err := adapter.Load(id)
	if err != nil {
		return nil, err
	}
	if err := a.Probe(); err != nil {
		return nil, err
	}
	if a.CopyOnly() {
		// Declared is not implemented. Saying "copy is forbidden" would misstate
		// the reason: the schema allows it precisely so an adapter can describe a
		// tool honestly, and the missing half is our executor, not the tool.
		return nil, errf(codes.UnsupportedTool,
			"%s 要求 copy 部署，本版本只会建链接；该工具按「不支持接入」处理，除非把 link.preferred 改成 %s", id, wop.LinkKind())
	}
	return a, nil
}

// linkModes lists the deployment modes an adapter declares, preferred first and
// deduplicated. The UI shows all of them, so "junction" alone no longer implies
// the adapter promised only junctions.
func linkModes(a *adapter.Adapter) []string {
	out := make([]string, 0, 1+len(a.Link.Fallback))
	seen := map[string]bool{}
	for _, m := range append([]string{a.Link.Preferred}, a.Link.Fallback...) {
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

// ---------------------------------------------------------------- bind

// BindPlan produces the exact WriteOps needed to project one skill directory.
func (e *Engine) BindPlan(skill, tool string) (*model.Plan, []model.Warning, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, nil, err
	}
	skillDir := filepath.Join(p, skill)
	if fi, err := os.Stat(skillDir); err != nil || !fi.IsDir() {
		return nil, nil, errf(codes.Usage, "skill %q not found in repo", skill)
	}
	if meta, mErr := e.Store.LoadMeta(p); mErr == nil {
		if sm, ok := meta.Skills[skill]; ok && !sm.Enabled {
			return nil, nil, errf(codes.PrecheckFailed, "skill %q is disabled; enable it before binding", skill)
		}
	}
	a, err := e.loadTool(tool)
	if err != nil {
		return nil, nil, err
	}
	linkPath := filepath.Join(a.SkillsDir, skill)
	target := skillDir
	ch, err := hash.ContentHash(skillDir, a.Skill.Ignore)
	if err != nil {
		return nil, nil, err
	}
	// Enforce the adapter's frontmatter policy as a hard precheck, not an
	// advisory warning, when the adapter declares it required.
	if err := a.CheckFrontmatter(skillDir, skill); err != nil {
		return nil, nil, err
	}

	fm := readFrontmatter(filepath.Join(skillDir, a.Skill.Manifest), a.Skill.Frontmatter)
	fmWarnings := fm.Warnings

	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, nil, err
	}
	// A ledger row whose projection is gone is not a conflict: someone deleted
	// the link (Explorer, another tool, a cleanup script), and the honest repair
	// is to create it again. Reporting "occupied" here used to make the row
	// permanently stuck — unbind refused it too — so neither the link nor the
	// ledger could ever be brought back in line.
	//
	// A junction that points somewhere else is the same story with a link still
	// in place (the repository was moved by hand, the link was re-created): the
	// path is ours per the ledger, so re-pointing it is a repair, not a conflict.
	repair := ""
	for _, en := range l.Entries {
		if util.SamePath(en.Path, linkPath) {
			if wop.IsJunction(linkPath) {
				t, _ := wop.ReadTarget(linkPath)
				if util.SamePath(t, target) {
					plan := &model.Plan{
						ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "bind",
						CreatedAt: util.Now(), Summary: "已接入，幂等：" + skill,
						Ops: []model.WriteOp{}, Payload: map[string]string{
							"skill": skill, "tool": tool, "path": linkPath,
							"target": target, "contentHash": ch, "entry": en.ID,
							"ignore":         encodeIgnore(a.Skill.Ignore),
							"verifyReadBack": fmt.Sprintf("%t", a.VerifyReadBack()),
						},
					}
					if err := e.savePlan(plan); err != nil {
						return nil, nil, err
					}
					return plan, fmWarnings, nil
				}
				repair = "retarget"
				break
			}
			if !pathExists(linkPath) {
				repair = "missing"
				break
			}
			be := errf(codes.PrecheckFailed, "%s is occupied by a foreign entry", linkPath)
			be.Hint = "先移走或改名这个目录；若它就是工具目录里的同名 skill，去「放入仓库 → 从工具目录收编」用工具版替换"
			return nil, nil, be
		}
	}

	// A plan must never promise an op that apply is going to refuse (IR-02:
	// 预演须列冲突). Anything sitting at the destination that is not a healthy
	// ledger-owned projection is a conflict, so refuse here instead of letting
	// the user confirm a plan that cannot run. A retargeted junction is the
	// exception: the ledger owns that path, and the plan starts by removing it.
	if repair != "retarget" {
		if _, err := os.Lstat(linkPath); err == nil {
			be := errf(codes.PrecheckFailed, "%s already exists but is not a projection of this repo", linkPath)
			be.Hint = "remove or rename that folder; if it looks like a stale projection of skillm's own, run `skillm verify` first"
			be.Path = linkPath
			return nil, nil, be
		}
	}

	op := model.WriteOp{
		Op: "link.create", Path: linkPath, Target: target, Kind: wop.LinkKind(),
		Precheck: model.Precheck{NotExists: true},
		Note:     fmt.Sprintf(`mklink /J "%s" "%s"`, linkPath, target),
	}
	ops := []model.WriteOp{}
	summary := fmt.Sprintf("接入 %s → %s", skill, a.Name)
	switch repair {
	case "missing":
		// Say what it is, so the confirm prompt does not read like a first-time
		// bind: the ledger row is being healed, not added.
		summary = fmt.Sprintf("重建 %s → %s（投影曾被外部删除）", skill, a.Name)
	case "retarget":
		// Re-point it: the old link is removed first (rollback restores it to the
		// target it actually had), then the correct one is created.
		old, _ := wop.ReadTarget(linkPath)
		ops = append(ops, model.WriteOp{
			Op: "link.remove", Path: linkPath, Target: old, Kind: wop.LinkKind(),
			Precheck: model.Precheck{IsJunction: true, Target: old},
			Note:     fmt.Sprintf(`rmdir "%s"`, linkPath),
		})
		summary = fmt.Sprintf("重建 %s → %s（链接曾指向别处）", skill, a.Name)
	}
	ops = append(ops, op)
	// Two facts the plan cannot fix but the user has to know before confirming:
	// an adapter nobody measured, and a tool that skips a symlinked manifest.
	if !a.Verified.Adapter && a.Source != "custom" {
		note := a.Verified.Note
		if note == "" {
			note = "该适配器的规则未经实测"
		}
		fmWarnings = append(fmWarnings, model.Warning{Code: codes.WAdapterUnverified,
			Msg: fmt.Sprintf("%s：%s。接入后请确认工具真的加载了它", a.Name, note)})
	}
	if a.Link.ManifestMustBeReal {
		mf := filepath.Join(skillDir, a.Skill.Manifest)
		if fi, err := os.Lstat(mf); err == nil && fi.Mode()&os.ModeSymlink != 0 || wop.IsJunction(mf) {
			fmWarnings = append(fmWarnings, model.Warning{Code: codes.WManifestIsLink,
				Msg: fmt.Sprintf("%s 会跳过 symlink 形式的 %s，而 %s 的 manifest 本身就是链接：很可能读不到",
					a.Name, a.Skill.Manifest, skill)})
		}
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "bind",
		CreatedAt: util.Now(), Summary: summary,
		Ops: ops,
		Payload: map[string]string{
			"skill": skill, "tool": tool, "path": linkPath,
			"target": target, "contentHash": ch, "name": fm.Flat["name"],
			"ignore":         encodeIgnore(a.Skill.Ignore),
			"verifyReadBack": fmt.Sprintf("%t", a.VerifyReadBack()),
		},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, nil, err
	}
	return plan, fmWarnings, nil
}

// encodeIgnore/decodeIgnore persist the exact exclusion list used to compute
// a plan's content hash. Apply and Verify then reuse it verbatim instead of
// re-loading the adapter, whose file may have been edited or removed between
// plan and apply — which used to produce a false E_VERIFY_FAILED.
func encodeIgnore(ignore []string) string {
	b, _ := json.Marshal(ignore)
	return string(b)
}

func decodeIgnore(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// BindApply executes a bind plan, reads back through the junction and commits
// ledger + checkpoint only after verification passes.
func (e *Engine) BindApply(planID string) (*BindApplyOut, []model.Warning, error) {
	out := &BindApplyOut{}
	plan, warns, err := e.planForApply(planID, "bind", out)
	if err != nil {
		return nil, nil, err
	}
	if plan == nil {
		return out, warns, nil
	}
	repoID := ""
	if r, err := e.Store.LoadRepo(e.mustRepoPath()); err == nil {
		repoID = r.ID
	}
	lock, err := e.Store.AcquireLock("bind.apply " + planID)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return nil, nil, err
	}
	t, err := e.beginTxn("bind", planID, len(plan.Ops))
	if err != nil {
		return nil, nil, err
	}

	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	fail := func(stage string, cause error) (*BindApplyOut, []model.Warning, error) {
		return nil, nil, e.failTxn(t, done, stage, cause)
	}
	if execErr != nil {
		return fail("bind.execute", execErr)
	}
	path, target := plan.Payload["path"], plan.Payload["target"]
	ch := plan.Payload["contentHash"]
	// Use the ignore list frozen into the plan. Reading the adapter here made
	// verification depend on a file that can be edited/deleted at any time;
	// if it failed to load, the nil-ignore hash could never match ch and a
	// successful bind was falsely reported as drift and rolled back.
	ignore := decodeIgnore(plan.Payload["ignore"])
	var warnings []model.Warning
	if !wop.IsJunction(path) {
		return fail("verify.junction", errf(codes.VerifyFailed, "%s is not a junction after apply", path))
	}
	gotTarget, err := wop.ReadTarget(path)
	if err != nil || !util.SamePath(gotTarget, target) {
		return fail("verify.target", errf(codes.VerifyFailed, "junction target mismatch: got %q want %q", gotTarget, target))
	}
	readBack := ""
	verifyReadBack := plan.Payload["verifyReadBack"] != "false" // default true for older plans
	if verifyReadBack {
		var err error
		readBack, err = hash.ContentHash(path, ignore)
		if err != nil {
			return fail("verify.readBack", errf(codes.VerifyFailed, "cannot read back through junction: %v", err))
		}
		if readBack != ch {
			return fail("verify.contentHash", errf(codes.VerifyFailed, "content hash mismatch through junction: got %s want %s", readBack, ch))
		}
	}

	cpID := util.CheckpointID()
	cpDir := filepath.Join(e.Store.BackupsDir, cpID)
	if err := os.MkdirAll(cpDir, 0o755); err != nil {
		return fail("bind.prepareCheckpoint", err)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return fail("bind.loadLedger", err)
	}
	if l.RepoID != "" && repoID != "" && l.RepoID != repoID {
		return fail("bind.repoMismatch", errf(codes.RepoMismatch, "ledger belongs to another repo (%s != %s)", l.RepoID, repoID))
	}
	l.RepoID = repoID
	entry := model.Entry{
		ID:    plan.Payload["skill"] + "@" + plan.Payload["tool"],
		Skill: plan.Payload["skill"], Tool: plan.Payload["tool"],
		Path: path, Kind: wop.LinkKind(), Target: target,
		ContentHash: ch, Ignore: ignore, CreatedAt: util.Now(), Checkpoint: cpID,
	}
	entryBytes, _ := json.Marshal(entry)
	replaced := false
	for i, en := range l.Entries {
		if en.ID == entry.ID {
			l.Entries[i] = entry
			replaced = true
		}
	}
	if !replaced {
		l.Entries = append(l.Entries, entry)
	}
	if err := e.Store.SaveLedger(l); err != nil {
		return fail("bind.saveLedger", err)
	}
	lh, _ := util.HashJSON(l)
	cp := model.Checkpoint{
		ID: cpID, At: util.Now(),
		Summary: "接入 " + entry.Skill + " → " + entry.Tool,
		Forward: plan.Ops, BackupDir: cpDir,
		PostState: model.PostState{LedgerHash: lh},
		Payload:   map[string]string{"action": "bind", "entry": string(entryBytes)},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return fail("bind.saveCheckpoint", err)
	}
	t.Done(cpID)
	out.Entry = entry
	out.Checkpoint = cpID
	out.Verified = true
	out.ReadBackHash = readBack
	out.Junction = path
	e.finishApply(planID, out, warnings)
	e.audit(txnEvent{
		Event: "bind.apply", ID: planID, Entry: entry.ID, Checkpoint: cpID,
	})
	return out, warnings, nil
}

// ---------------------------------------------------------------- unbind

// UnbindPlan prepares removal of a ledger-owned projection only.
func (e *Engine) UnbindPlan(skill, tool string) (*model.Plan, error) {
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	id := skill + "@" + tool
	var found *model.Entry
	for i := range l.Entries {
		if l.Entries[i].ID == id {
			found = &l.Entries[i]
			break
		}
	}
	if found == nil {
		return nil, errf(codes.NotInLedger, "no ledger entry %s; refusing to touch foreign paths", id)
	}
	// A projection that is already gone needs no removal, but the ledger row
	// still has to go: without this branch the row could never be cleared
	// (bind refused it as "occupied", unbind refused it here), which made
	// deleting a link by hand a permanent dead end.
	//
	// A junction pointing elsewhere is removable too — it is a link at a path
	// the ledger owns, and removing a link never touches the content behind it.
	// The op records the target it actually has, so rollback can put it back.
	missing := !pathExists(found.Path)
	if !missing && !wop.IsJunction(found.Path) {
		be := errf(codes.PrecheckFailed, "%s is no longer a junction (externally replaced)", found.Path)
		be.Hint = "那个路径现在是别的内容，skillm 不会删它；把它移走后重试"
		return nil, be
	}
	var op model.WriteOp
	retargeted := false
	if !missing {
		actual, err := wop.ReadTarget(found.Path)
		if err != nil {
			return nil, errf(codes.PrecheckFailed, "cannot read the link at %s: %v", found.Path, err)
		}
		retargeted = !util.SamePath(actual, found.Target)
		op = model.WriteOp{
			Op: "link.remove", Path: found.Path, Target: actual, Kind: wop.LinkKind(),
			Precheck: model.Precheck{IsJunction: true, Target: actual},
			Note:     fmt.Sprintf(`rmdir "%s"`, found.Path),
		}
	}
	entryBytes, _ := json.Marshal(found)
	ops := []model.WriteOp{}
	summary := "断开 " + id
	switch {
	case missing:
		summary = "销账 " + id + "（投影已不存在）"
	case retargeted:
		summary = "断开 " + id + "（链接曾指向别处）"
	}
	if !missing {
		ops = append(ops, op)
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "unbind",
		CreatedAt: util.Now(), Summary: summary, Ops: ops,
		Payload: map[string]string{"id": id, "entry": string(entryBytes), "path": found.Path},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// UnbindApply removes the projection, verifies it is gone and commits.
func (e *Engine) UnbindApply(planID string) (*UnbindApplyOut, error) {
	out := &UnbindApplyOut{}
	plan, _, err := e.planForApply(planID, "unbind", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	lock, err := e.Store.AcquireLock("unbind.apply " + planID)
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return nil, err
	}
	t, err := e.beginTxn("unbind", planID, len(plan.Ops))
	if err != nil {
		return nil, err
	}
	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	fail := func(stage string, cause error) (*UnbindApplyOut, error) {
		return nil, e.failTxn(t, done, stage, cause)
	}
	if execErr != nil {
		return fail("unbind.execute", execErr)
	}
	// The path comes from the payload: a "write-off" plan (projection already
	// gone) has no ops to read it from, and older plans predate the field.
	path := plan.Payload["path"]
	if path == "" && len(plan.Ops) > 0 {
		path = plan.Ops[0].Path
	}
	if _, err := os.Lstat(path); err == nil {
		return fail("verify.unbind", errf(codes.VerifyFailed, "%s still exists after unbind", path))
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return fail("unbind.loadLedger", err)
	}
	id := plan.Payload["id"]
	kept := l.Entries[:0]
	for _, en := range l.Entries {
		if en.ID != id {
			kept = append(kept, en)
		}
	}
	l.Entries = kept
	if err := e.Store.SaveLedger(l); err != nil {
		return fail("unbind.saveLedger", err)
	}
	lh, _ := util.HashJSON(l)
	cpID := util.CheckpointID()
	cpDir := filepath.Join(e.Store.BackupsDir, cpID)
	if err := os.MkdirAll(cpDir, 0o755); err != nil {
		return fail("unbind.prepareCheckpoint", err)
	}
	cp := model.Checkpoint{
		ID: cpID, At: util.Now(), Summary: "断开 " + id,
		Forward: plan.Ops, BackupDir: cpDir,
		PostState: model.PostState{LedgerHash: lh},
		Payload:   map[string]string{"action": "unbind", "entry": plan.Payload["entry"]},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return fail("unbind.saveCheckpoint", err)
	}
	t.Done(cpID)
	out.ID, out.Path, out.Checkpoint, out.Verified = id, path, cpID, true
	e.finishApply(planID, out, nil)
	e.audit(txnEvent{Event: "unbind.apply", ID: id, Checkpoint: cpID})
	return out, nil
}

// ---------------------------------------------------------------- verify

// Verify reconciles the ledger against the disk, entry by entry. It answers
// "what state is every registered projection in right now", never "is this
// repository healthy" — that is Doctor's job (meta vs dirs vs adapters vs
// frontmatter). Verify is therefore read-only, needs no running tool, and does
// not require an initialized repository: with no repo nothing is registered, so
// the scope is simply empty.
//
// A tool that exists nowhere is rejected instead of returning an empty report:
// "0 entries, ok:true" made a typo look like a clean bill of health.
func (e *Engine) Verify(tool string) (*VerifyOut, error) {
	tool = strings.TrimSpace(tool)
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	if tool != "" {
		if err := e.checkToolKnown(tool, l); err != nil {
			return nil, err
		}
	}
	reports := make([]VerifyRow, 0)
	okCount := 0
	for _, en := range l.Entries {
		if tool != "" && en.Tool != tool {
			continue
		}
		status, reason := "ok", ""
		switch {
		case !pathExists(en.Path):
			status, reason = "missing", "projection path does not exist"
		case !wop.IsJunction(en.Path):
			status, reason = "replaced", "path is no longer a junction"
		default:
			t, tErr := wop.ReadTarget(en.Path)
			if tErr != nil || !util.SamePath(t, en.Target) {
				status, reason = "retargeted", fmt.Sprintf("target is %q, ledger says %q", t, en.Target)
			} else {
				// Read back through the junction the way the tool does, using
				// the exact ignore list frozen at bind time. Fall back to the
				// adapter/default list only for legacy entries without one, so
				// editing or deleting an adapter cannot manufacture drift.
				ignore := en.Ignore
				if ignore == nil {
					ignore = adapterIgnore(en.Tool)
				}
				h, hErr := hash.ContentHash(en.Path, ignore)
				if hErr != nil {
					status, reason = "unreadable", hErr.Error()
				} else if h != en.ContentHash {
					status, reason = "contentChanged", fmt.Sprintf("hash %s != %s", h, en.ContentHash)
				}
			}
		}
		if status == "ok" {
			okCount++
		}
		reports = append(reports, VerifyRow{
			ID: en.ID, Skill: en.Skill, Tool: en.Tool,
			Path: en.Path, Status: status, Reason: reason,
		})
	}
	// Verify works off the ledger, which lives in machine state, so it can still
	// report on a repository that was moved or whose config was lost. What it
	// must not do is let "total:0" imply "all clear" in that situation: say out
	// loud that the scope was empty because there is no repo to read, not
	// because everything checks out.
	repoReady := true
	if _, repoErr := e.Store.RepoPath(); repoErr != nil {
		repoReady = false
	}
	out := &VerifyOut{
		Entries: reports, Total: len(reports),
		OK: okCount, Bad: len(reports) - okCount,
		RepoReady: repoReady,
	}
	if !repoReady {
		if len(reports) == 0 {
			out.Notice = "无法定位仓库（未初始化、已移动或配置损坏）：账本为空，本次没有可核对的记录。" +
				"这不代表仓库健康，健康检查请用 skillm doctor。"
		} else {
			out.Notice = fmt.Sprintf("无法定位仓库（未初始化、已移动或配置损坏）：仍按账本核对了 %d 条记录，"+
				"结果只反映磁盘现状，不代表仓库可写入。", len(reports))
		}
	}
	return out, nil
}

func pathExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// checkToolKnown rejects a tool id that has no adapter and no ledger entry.
// Ledger entries alone are enough: an adapter may be deleted or hidden while
// its projections still exist, and verify must keep reporting on those.
func (e *Engine) checkToolKnown(tool string, l *model.Ledger) error {
	if _, err := adapter.Load(tool); err == nil {
		return nil
	}
	for _, en := range l.Entries {
		if en.Tool == tool {
			return nil
		}
	}
	be := errf(codes.UnsupportedTool, "没有名为 %q 的工具", tool)
	switch {
	case adapter.Hidden(tool):
		be.Hint = "该内置工具已被移除，`skillm tool adapter restore --tool " + tool + "` 可恢复"
	default:
		ids := adapter.All()
		if len(ids) > 0 {
			be.Hint = "可用工具：" + strings.Join(ids, ", ") + "；`skillm tool list` 查看详情"
		} else {
			be.Hint = "`skillm tool list` 查看已安装工具，`skillm tool adapter save` 可导入自定义适配器"
		}
	}
	return be
}

// bindingsOf returns every ledger entry projecting the given skill.
func bindingsOf(l *model.Ledger, skill string) []model.Entry {
	var out []model.Entry
	for _, en := range l.Entries {
		if en.Skill == skill {
			out = append(out, en)
		}
	}
	return out
}

func adapterIgnore(tool string) []string {
	if a, err := adapter.Load(tool); err == nil {
		return a.Skill.Ignore
	}
	return nil
}

// Doctor is the read-only summary used on startup and by the health screen.
func (e *Engine) Doctor() (*DoctorOut, error) {
	var warnings []model.Warning
	repo, err := e.RepoInfo()
	if err != nil {
		return nil, err
	}
	tools, err := e.ToolList(true)
	if err != nil {
		return nil, err
	}
	ver, err := e.Verify("")
	if err != nil {
		return nil, err
	}
	if ver.Bad > 0 {
		warnings = append(warnings, model.Warning{Code: codes.WDrift, Msg: fmt.Sprintf("%d binding(s) drifted; run verify", ver.Bad)})
	}
	// Cross-reference checks (meta vs disk vs tool dirs vs frontmatter). These
	// are the ones verify cannot see, and their absence used to make a broken
	// repo look healthy.
	findings, fErr := e.DoctorFindings()
	if fErr == nil {
		warnings = append(warnings, doctorWarnings(findings)...)
	}
	issues := 0
	for _, f := range findings {
		if f.Level == "error" {
			issues++
		}
	}
	if len(findings) > 200 {
		findings = findings[:200]
	}
	rec, recErr := e.RecoveryStatus()
	if recErr == nil {
		if rec.Count > 0 {
			warnings = append(warnings, model.Warning{Code: codes.WRecoveryPending, Msg: fmt.Sprintf("%d unfinished transaction(s); run recover status", rec.Count)})
		} else if rec.Lock != nil && !rec.Lock.Alive {
			warnings = append(warnings, model.Warning{Code: codes.WStaleLock, Msg: fmt.Sprintf("stale lock from dead pid %d; run recover status", rec.Lock.PID)})
		}
		if rec.CorruptLines > 0 {
			warnings = append(warnings, model.Warning{Code: codes.WLogCorrupt, Msg: fmt.Sprintf("%d unreadable audit line(s); recovery view may be incomplete", rec.CorruptLines)})
		}
	}
	return &DoctorOut{
		Repo: repo, Tools: tools.Tools, Verify: ver,
		Recovery: rec, Warnings: warnings,
		// checks is the per-item detail behind warnings; issues counts only the
		// ones that break a tool, so the UI can show "N 项待处理" honestly.
		Checks: findings, Issues: issues + ver.Bad,
	}, nil
}

// ---------------------------------------------------------------- checkpoint

// CheckpointList returns checkpoint ids newest first.
func (e *Engine) CheckpointList() (*CheckpointListOut, error) {
	return e.CheckpointItems()
}

// CheckpointShow loads one checkpoint.
func (e *Engine) CheckpointShow(id string) (*CheckpointShowOut, error) {
	cp, err := e.Store.LoadCheckpoint(id)
	if err != nil {
		return nil, err
	}
	return &CheckpointShowOut{Checkpoint: cp}, nil
}

// CheckpointRestorePlan refuses restore when the checkpoint conflicts with
// the current ledger or disk state, then prepares inverse ops.
func (e *Engine) CheckpointRestorePlan(id string) (*model.Plan, error) {
	cp, err := e.Store.LoadCheckpoint(id)
	if err != nil {
		return nil, err
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	conflicts := e.checkpointConflicts(cp, l)
	if len(conflicts) > 0 {
		be := errf(conflicts[0].Code, "%s", conflicts[0].Msg)
		be.Hint = conflicts[0].Hint
		return nil, be
	}
	inverse, err := e.inverseOps(cp)
	if err != nil {
		return nil, err
	}
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "restore",
		CreatedAt: util.Now(), Summary: "回到检查点 " + id,
		Ops: inverse,
		Payload: map[string]string{
			"checkpoint": id, "action": cp.Payload["action"],
			"entry": cp.Payload["entry"], "meta": cp.Payload["meta"],
			"skill": cp.Payload["skill"],
		},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// CheckpointApply executes a restore plan and writes a new checkpoint.
func (e *Engine) CheckpointApply(planID string) (*CheckpointApplyOut, error) {
	out := &CheckpointApplyOut{}
	plan, _, err := e.planForApply(planID, "restore", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	cp, err := e.Store.LoadCheckpoint(plan.Payload["checkpoint"])
	if err != nil {
		return nil, err
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, err
	}
	current, _ := util.HashJSON(l)
	if current != cp.PostState.LedgerHash {
		return nil, errf(codes.PlanStale, "ledger drifted since restore plan was made")
	}
	lock, err := e.Store.AcquireLock("checkpoint.apply " + planID)
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return nil, err
	}
	t, err := e.beginTxn("restore", planID, len(plan.Ops))
	if err != nil {
		return nil, err
	}
	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	fail := func(stage string, cause error) (*CheckpointApplyOut, error) {
		return nil, e.failTxn(t, done, stage, cause)
	}
	if execErr != nil {
		return fail("restore.execute", execErr)
	}
	var entry model.Entry
	_ = json.Unmarshal([]byte(plan.Payload["entry"]), &entry)
	switch plan.Payload["action"] {
	case "skill.add.replace":
		// 收编的替换撤掉：把这个新投影的账本行删掉，并把替换前的 meta 放回去
		// （文件夹与内容已由逆操作的 dir.move 换回原处）。
		kept := l.Entries[:0]
		for _, en := range l.Entries {
			if en.ID != entry.ID {
				kept = append(kept, en)
			}
		}
		l.Entries = kept
		if prev := cp.Payload["prevEntry"]; prev != "" {
			var pe model.Entry
			if json.Unmarshal([]byte(prev), &pe) == nil {
				l.Entries = append(l.Entries, pe)
			}
		}
		if rp, e2 := e.Store.RepoPath(); e2 == nil {
			if mt, e3 := e.Store.LoadMeta(rp); e3 == nil {
				var sm model.SkillMeta
				if json.Unmarshal([]byte(cp.Payload["meta"]), &sm) == nil {
					mt.Skills[cp.Payload["skill"]] = sm
					_ = e.Store.SaveMeta(rp, mt)
				}
			}
		}
	case "bind":
		kept := l.Entries[:0]
		for _, en := range l.Entries {
			if en.ID != entry.ID {
				kept = append(kept, en)
			}
		}
		l.Entries = kept
	case "unbind":
		exists := false
		for _, en := range l.Entries {
			if en.ID == entry.ID {
				exists = true
			}
		}
		if !exists {
			l.Entries = append(l.Entries, entry)
		}
	case "skill.remove":
		// The folder was moved back by the inverse rename; restore its meta.
		if rp, e2 := e.Store.RepoPath(); e2 == nil {
			if mt, e3 := e.Store.LoadMeta(rp); e3 == nil {
				var sm model.SkillMeta
				if json.Unmarshal([]byte(cp.Payload["meta"]), &sm) == nil {
					mt.Skills[cp.Payload["skill"]] = sm
					_ = e.Store.SaveMeta(rp, mt)
				}
			}
		}
	case "repo.move":
		// The inverse file.write ops already restored config.json and
		// ledger.json from their backups. Rewriting the new-state ledger
		// here would silently undo the restore.
		l = nil
	default:
		// Meta-only and disable checkpoints carry their own ledger/meta
		// backups in Forward. inverseOps restores those files directly;
		// saving the pre-restore ledger here would undo that work.
		for _, op := range cp.Forward {
			if op.Op == "file.write" && util.SamePath(op.Path, e.Store.LedgerPath) {
				l = nil
				break
			}
		}
	}
	if l != nil {
		if err := e.Store.SaveLedger(l); err != nil {
			return fail("restore.saveLedger", err)
		}
	}
	lh := ""
	if l == nil {
		restored, err := e.Store.LoadLedger()
		if err != nil {
			return fail("restore.loadLedger", err)
		}
		lh, _ = util.HashJSON(restored)
	} else {
		lh, _ = util.HashJSON(l)
	}
	newID := util.CheckpointID()
	newCP := model.Checkpoint{
		ID: newID, At: util.Now(), Summary: "恢复检查点 " + cp.ID,
		Forward: plan.Ops, PostState: model.PostState{LedgerHash: lh},
		Payload: map[string]string{
			"action": "restore", "restoredFrom": cp.ID,
			"entry": plan.Payload["entry"],
		},
	}
	if err := e.Store.SaveCheckpoint(&newCP); err != nil {
		return fail("restore.saveCheckpoint", err)
	}
	t.Done(newID)
	out.RestoredFrom, out.Checkpoint, out.LedgerHash = cp.ID, newID, lh
	e.finishApply(planID, out, nil)
	e.audit(txnEvent{Event: "checkpoint.restore", From: cp.ID, Checkpoint: newID})
	return out, nil
}

func (e *Engine) mustRepoPath() string {
	p, err := e.Store.RepoPath()
	if err != nil {
		return ""
	}
	return p
}

// frontmatterDoc is one parsed SKILL.md header plus any policy warnings.
// Tree keeps nested structures; Flat holds top-level scalars as display text.
type frontmatterDoc struct {
	Flat     map[string]string
	Tree     map[string]any
	Warnings []model.Warning
}

// readFrontmatter parses a header with the real YAML subset parser (block
// scalars, nesting, sequences) instead of a line regex, so a value written as
//
//	description: >-
//	  …
//
// reads as its text and never as the indicator ">-".
func readFrontmatter(path string, spec adapter.Frontmatter) frontmatterDoc {
	out := frontmatterDoc{Flat: map[string]string{}, Tree: map[string]any{}}
	doc, err := frontmatter.ParseFile(path)
	if err != nil {
		msg := err.Error()
		if os.IsNotExist(err) {
			msg = "SKILL.md not found: " + path
		}
		out.Warnings = append(out.Warnings, model.Warning{Code: codes.WFrontmatter, Msg: msg})
		return out
	}
	out.Flat, out.Tree = doc.Flat, doc.Tree
	for _, key := range spec.Required {
		if strings.TrimSpace(out.Flat[key]) == "" {
			out.Warnings = append(out.Warnings, model.Warning{
				Code: codes.Frontmatter, Msg: fmt.Sprintf("required frontmatter key %q is missing", key),
			})
		}
	}
	return out
}
