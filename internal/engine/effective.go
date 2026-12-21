// Effective view: what each tool will actually load right now, and why the rest
// is missing.
//
// The view has to be honest about what it can and cannot know. It can prove, by
// looking at the tool's own skills directory, that an entry exists, that its
// junction still resolves, that SKILL.md is readable and that its frontmatter
// satisfies the adapter. It cannot know which of two candidate directories the
// tool reads first, or whether the tool has its own enable/disable switch — the
// adapter schema has no precedence model, so this file does not invent one.
// Only the directory the adapter calls active is scanned; any other existing
// candidate is reported as "not scanned, and here is why".
package engine

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"skillm/internal/adapter"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// Entry states. They describe what the tool would do with this directory, not
// what skillm intended: "effective" means the tool can read it, "broken" means
// it is in the directory but unreadable, "foreign" means readable but not the
// repository's content.
const (
	effEffective = "effective"
	effBroken    = "broken"
	effForeign   = "foreign"
)

// ledgerLookup answers "does the ledger own this directory" by physical
// identity first, spelling second. Two spellings of one directory (link vs
// target, 8.3 vs long, subst vs real drive) produce the same DirKey; the
// spelling list is the fallback for entries whose folder is gone.
type ledgerLookup struct {
	byKey  map[string]int // physKey -> index into paths
	byPath []string
	skills []string
}

func newLedgerLookup(l *model.Ledger) ledgerLookup {
	x := ledgerLookup{byKey: map[string]int{}}
	if l == nil {
		return x
	}
	for _, en := range l.Entries {
		x.byPath = append(x.byPath, en.Path)
		x.skills = append(x.skills, en.Skill)
		if k, ok := util.DirKey(en.Path); ok {
			if _, taken := x.byKey[k]; !taken {
				x.byKey[k] = len(x.byPath) - 1
			}
		}
	}
	return x
}

// find returns the ledger row owning path, if any.
func (x ledgerLookup) find(path string) (string, bool) {
	if k, ok := util.DirKey(path); ok {
		if i, hit := x.byKey[k]; hit {
			return x.skills[i], true
		}
	}
	for i, p := range x.byPath {
		if util.SamePath(p, path) {
			return x.skills[i], true
		}
	}
	return "", false
}

// physKey is the identity used to compare directories here: physical first
// (volume serial + file index, which no spelling can disturb), canonical
// spelling next, raw spelling last for a path nothing can be resolved on.
func physKey(p string) string {
	if k, ok := util.DirKey(p); ok {
		return k
	}
	if c, ok := util.Canonical(p); ok {
		return util.Norm(c)
	}
	return util.Norm(p)
}

// Effective builds the view for every adapter, or for one tool.
//
// It is read-only and, like verify, it does not require the repository: an
// uninitialised repo still has tool directories with foreign entries worth
// showing. The notice explains the missing half instead of letting zero counts
// read as "nothing here".
func (e *Engine) Effective(tool string) (*EffectiveOut, error) {
	out := &EffectiveOut{Tools: make([]EffectiveTool, 0, 1)}

	repoPath, repoErr := e.Store.RepoPath()
	meta := &model.Meta{Skills: map[string]model.SkillMeta{}}
	if repoErr == nil {
		m, err := e.Store.LoadMeta(repoPath)
		if err != nil {
			return nil, err
		}
		meta = m
	} else {
		out.Notice = "仓库不可用（未初始化、已移动或配置损坏）：只列出工具目录里实际存在的内容，" +
			"无法说明哪些 skill 属于仓库。"
	}
	out.RepoReady = repoErr == nil

	ledger := &model.Ledger{}
	if l, err := e.Store.LoadLedger(); err == nil {
		ledger = l
	}

	ids := adapter.All()
	if tool != "" {
		// checkToolKnown explains an unknown or removed tool and lists what is
		// available — the same answer verify gives, so two read-only commands
		// cannot disagree about whether a tool exists.
		if err := e.checkToolKnown(tool, ledger); err != nil {
			return nil, err
		}
		ids = []string{tool}
	}

	lk := newLedgerLookup(ledger)
	readers := sharedReaders()
	for _, id := range ids {
		out.Tools = append(out.Tools, e.effectiveTool(id, repoPath, meta, ledger, lk, out.RepoReady, readers))
	}
	sort.SliceStable(out.Tools, func(i, j int) bool {
		ri, rj := toolStatusRank(out.Tools[i].Status), toolStatusRank(out.Tools[j].Status)
		if ri != rj {
			return ri < rj
		}
		return out.Tools[i].Tool < out.Tools[j].Tool
	})

	for _, t := range out.Tools {
		out.Summary.Visible += t.Counts.Visible
		out.Summary.Effective += t.Counts.Effective
		out.Summary.Broken += t.Counts.Broken
		out.Summary.Foreign += t.Counts.Foreign
		out.Summary.NotLoaded += t.Counts.NotLoaded
	}
	if len(out.Tools) == 0 {
		out.Notice = "没有任何适配器；先用 tool adapter save 定义一个工具。"
	}
	return out, nil
}

// toolStatusRank puts tools that can be read first: a not-detected tool is
// still listed (with its candidates) but does not lead the page.
func toolStatusRank(status string) int {
	switch status {
	case "detected":
		return 0
	case "notDetected":
		return 1
	default:
		return 2
	}
}

func (e *Engine) effectiveTool(id, repoPath string, meta *model.Meta, l *model.Ledger, lk ledgerLookup, repoReady bool, readers map[string][]string) EffectiveTool {
	blk := EffectiveTool{
		Tool: id, Status: "detected",
		Entries:   make([]EffectiveEntry, 0),
		NotLoaded: make([]EffectiveGap, 0),
		Dirs:      make([]EffectiveDir, 0),
	}
	a, err := adapter.Load(id)
	if err != nil {
		blk.Status, blk.Error = "unsupported", err.Error()
		return blk
	}
	// Probe first: it is what decides which candidate directory is the active
	// one, and effectiveDirs marks that directory by comparing against it.
	probeErr := a.Probe()
	blk.Name = a.Name
	blk.MaxDepth, blk.NestedSkill, blk.DedupeKey = a.Scan.MaxDepth, a.Scan.NestedSkill, a.Scan.DedupeKey
	blk.Modes = linkModes(a)
	blk.Precedence, blk.ProjectDirs, blk.SharedDirs = a.Scope.Precedence, a.Detect.ProjectDirs, a.Detect.SharedDirs
	blk.Verified = a.Verified
	blk.DisableMode, blk.DisableNote = a.Disable.Mode, a.Disable.Note
	blk.Deferred = deferredByThisVersion(a)
	blk.Dirs = effectiveDirs(a, readers)
	if probeErr != nil {
		blk.Status, blk.Error = "notDetected", probeErr.Error()
		return finishEffectiveTool(blk)
	}
	blk.SkillsDir = a.SkillsDir

	found, readErr := scanToolSkills(a)
	if readErr != nil {
		blk.Error = "无法读取工具目录：" + readErr.Error()
		return finishEffectiveTool(blk)
	}
	for _, f := range found {
		junc := f.depth == 1 && wop.IsJunction(f.path)
		blk.Entries = append(blk.Entries, e.effectiveEntry(a, f.path, f.name, f.depth, junc, meta, lk, repoPath, repoReady))
	}
	blk.NotLoaded = effectiveGaps(a, blk.Entries, meta, l, repoPath, repoReady)
	return finishEffectiveTool(blk)
}

// deferredByThisVersion lists what an adapter declares but this build does not
// act on. Saying it out loud is the difference between a schema and a promise:
// project-level dirs and config-file disables are declared in every adapter that
// needs them, and hiding that would make the view look more complete than it is.
func deferredByThisVersion(a *adapter.Adapter) []string {
	out := make([]string, 0, 3)
	if len(a.Detect.ProjectDirs) > 0 {
		out = append(out, "项目级目录（"+strings.Join(a.Detect.ProjectDirs, "、")+"）尚未扫描：项目级接入在 v0.4")
	}
	if a.Disable.Mode == "config" {
		out = append(out, "单点禁用（写 "+a.Disable.File+"）尚未实现：当前停用只能移除投影")
	}
	for _, m := range append([]string{a.Link.Preferred}, a.Link.Fallback...) {
		if m == adapter.ModeCopy {
			out = append(out, "copy 部署尚未实现：现在只会建链接，要求副本的工具按「不支持接入」处理")
			break
		}
	}
	return out
}

// sharedReaders maps a shared directory to every tool that reads it. This is the
// "invisible coupling" the design doc warns about: dropping content into
// ~/.agents/skills feeds Codex, Cursor and Copilot at once, and a tool that
// declares it must be able to say who else is looking.
func sharedReaders() map[string][]string {
	out := map[string][]string{}
	for _, id := range adapter.All() {
		a, err := adapter.Load(id)
		if err != nil {
			continue
		}
		for _, c := range a.SharedCandidates() {
			if !c.Exists {
				continue
			}
			k := physKey(c.Resolved)
			out[k] = append(out[k], a.ID)
		}
	}
	return out
}

// scanToolSkills lists what the tool would look at, honoring its declared depth.
// Depth 1 is the ordinary case and keeps the old behaviour: every immediate
// child directory counts, marker or not, because a directory missing its
// SKILL.md is exactly the thing worth reporting. Deeper levels only produce
// entries when the tool treats a nested manifest as its own skill.
type effFound struct {
	name  string
	path  string
	depth int
}

func scanToolSkills(a *adapter.Adapter) ([]effFound, error) {
	out := make([]effFound, 0)
	maxDepth := a.Scan.MaxDepth
	if maxDepth < 1 {
		maxDepth = 1
	}
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		items, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, de := range items {
			name := de.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(dir, name)
			junc := wop.IsJunction(full)
			if !junc {
				if fi, statErr := os.Stat(full); statErr != nil || !fi.IsDir() {
					continue
				}
			}
			switch {
			case depth == 1:
				out = append(out, effFound{name: name, path: full, depth: 1})
			case a.Scan.NestedSkill == "independent":
				if _, err := os.Stat(filepath.Join(full, a.Skill.Manifest)); err == nil {
					rel, relErr := filepath.Rel(a.SkillsDir, full)
					if relErr != nil {
						rel = name
					}
					out = append(out, effFound{name: filepath.ToSlash(rel), path: full, depth: depth})
				}
			}
			// A junction points at the repository; descending through it would
			// scan the same content twice. Depth is also a hard stop.
			if junc || depth >= maxDepth {
				continue
			}
			if err := walk(full, depth+1); err != nil {
				continue
			}
		}
		return nil
	}
	if err := walk(a.SkillsDir, 1); err != nil {
		return nil, err
	}
	return out, nil
}

// effectiveDirs lists every directory that matters to this tool: the candidates
// it might read, the shared dirs it borrows, and the project-level patterns it
// declares. Only the probed one is scanned; the rest say what they are instead
// of pretending to be part of the view.
func effectiveDirs(a *adapter.Adapter, readers map[string][]string) []EffectiveDir {
	out := make([]EffectiveDir, 0, len(a.Dirs()))
	seen := map[string]bool{}
	add := func(d EffectiveDir) {
		key := physKey(d.Resolved)
		if d.Resolved == "" {
			key = util.Norm(d.Dir)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, d)
	}
	for _, c := range a.Candidates() {
		d := EffectiveDir{Dir: c.Dir, Resolved: c.Resolved, Exists: c.Exists, Error: c.Error, Role: "global"}
		if c.Exists && a.SkillsDir != "" {
			if util.SameDir(c.Resolved, a.SkillsDir) {
				d.Active = true
			} else {
				d.Note = "按适配器顺序，工具读取的是 " + a.SkillsDir + "；这个目录未扫描"
			}
		}
		// The invisible coupling runs the other way too: a directory this tool
		// owns may be read by adapters that declare it as shared (Cursor reads
		// ~/.claude/skills). Only the owner's page can say "changing this also
		// changes those", so the coupling is reported from both ends.
		if c.Exists {
			if others := othersReading(readers, physKey(c.Resolved), a.ID); len(others) > 0 {
				d.Readers = others
				note := "这个目录也被 " + strings.Join(others, "、") + " 读：往这里投放会连带影响它们"
				if d.Note != "" {
					d.Note += "；" + note
				} else {
					d.Note = note
				}
			}
		}
		add(d)
	}
	for _, c := range a.SharedCandidates() {
		d := EffectiveDir{Dir: c.Dir, Resolved: c.Resolved, Exists: c.Exists, Error: c.Error, Role: "shared"}
		if c.Exists {
			if others := othersReading(readers, physKey(c.Resolved), a.ID); len(others) > 0 {
				d.Readers = others
				d.Note = "共享目录：往这里投放内容，" + strings.Join(others, "、") + " 也会读到"
			} else {
				d.Note = "共享目录：该工具读取它，但当前没有别的适配器声明同一个目录"
			}
		}
		add(d)
	}
	for _, p := range a.Detect.ProjectDirs {
		// Exists stays false on purpose: nothing was evaluated, and a false that
		// means "not looked at" must not read as "not there".
		add(EffectiveDir{Dir: p, Role: "project", Pending: true})
	}
	return out
}

func othersReading(readers map[string][]string, key, self string) []string {
	out := make([]string, 0, len(readers[key]))
	for _, id := range readers[key] {
		if id != self {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// effectiveEntry classifies one directory the tool can see. The order of the
// checks matters: a dangling junction is broken no matter what its frontmatter
// says, so it returns before the manifest is even looked for.
func (e *Engine) effectiveEntry(a *adapter.Adapter, full, name string, depth int, junc bool, meta *model.Meta, lk ledgerLookup, repoPath string, repoReady bool) EffectiveEntry {
	en := EffectiveEntry{Skill: name, Path: full, Dir: a.SkillsDir, Kind: "dir", Status: effEffective, Depth: depth}
	ledSkill, managed := lk.find(full)
	en.Managed = managed

	if junc {
		en.Kind = "link"
		target, terr := wop.ReadTarget(full)
		if terr != nil {
			en.Status = effBroken
			en.Reason = "读不出链接目标：" + terr.Error()
			return en
		}
		en.Target = target
		if _, statErr := os.Stat(target); statErr != nil {
			en.Status = effBroken
			en.Reason = "链接断了：目标不存在 " + target
			return en
		}
		switch {
		case managed:
			en.Skill = ledSkill
		case repoReady && insideDir(target, repoPath):
			en.Warn = "指向仓库，但账本里没有这条记录；重新接入一次即可纳管"
		default:
			en.Status = effForeign
			en.Kind = "link-external"
			en.Reason = "指向仓库之外的链接：会加载，但不是仓库的内容"
		}
	} else {
		if _, statErr := os.Stat(filepath.Join(full, a.Skill.Manifest)); statErr != nil {
			en.Status = effBroken
			en.Reason = "目录里没有 " + a.Skill.Manifest + "，工具扫不到它"
			return en
		}
		if managed {
			en.Skill = ledSkill
			en.Warn = "账本记录的是链接，但这里是真实目录：可能被外部替换过"
		} else if depth > 1 {
			// Codex counts a nested SKILL.md as its own skill; every other tool
			// treats it as a resource. Either way it is not the repository's row,
			// so it is foreign — but the reason has to name the nesting.
			en.Status = effForeign
			en.Kind = "nested-dir"
			en.Reason = "嵌套目录里的 " + a.Skill.Manifest + "：该工具按深度 " +
				strconv.Itoa(depth) + " 把它当成独立 skill，skillm 只管理顶层"
		} else {
			en.Status = effForeign
			en.Reason = "独立的真实目录（不是仓库的投影）：改它不会同步到仓库"
		}
	}

	doc := readFrontmatter(filepath.Join(full, a.Skill.Manifest), a.Skill.Frontmatter)
	if len(doc.Warnings) > 0 {
		en.Status = effBroken
		en.Reason = "frontmatter 不合法：" + doc.Warnings[0].Msg
		return en
	}
	if a.Skill.Frontmatter.NameMustMatchDir {
		if nm := strings.TrimSpace(doc.Flat["name"]); nm != "" && nm != name {
			en.Warn = appendWarn(en.Warn, "frontmatter 的 name 是 "+nm+"，与目录名不一致")
		}
	}
	if managed && meta != nil {
		if sm, ok := meta.Skills[en.Skill]; ok && !sm.Enabled {
			en.Warn = appendWarn(en.Warn, "仓库里已停用，这条投影应被断开")
		}
	}
	return en
}

// effectiveGaps lists what the tool cannot see, in the two ways that happen:
// a ledger row whose projection is gone, and an enabled repo skill that was
// never projected to this tool. A disabled skill is not a gap — absence is the
// point of disabling.
func effectiveGaps(a *adapter.Adapter, entries []EffectiveEntry, meta *model.Meta, l *model.Ledger, repoPath string, repoReady bool) []EffectiveGap {
	visibleKeys := make(map[string]bool, len(entries))
	visibleNames := make(map[string]bool, len(entries))
	for _, en := range entries {
		visibleKeys[physKey(en.Path)] = true
		visibleNames[en.Skill] = true
	}
	gaps := make([]EffectiveGap, 0)
	taken := map[string]bool{}
	if l != nil {
		for _, led := range l.Entries {
			if led.Tool != a.ID || taken[led.Skill] {
				continue
			}
			if visibleKeys[physKey(led.Path)] {
				continue
			}
			taken[led.Skill] = true
			gaps = append(gaps, EffectiveGap{
				Skill:  led.Skill,
				Reason: "账本里有这条投影，但工具目录里找不到它",
				Hint:   "链接可能被外部删除；重新接入一次即可重建",
			})
		}
	}
	if repoReady {
		names := make([]string, 0, len(meta.Skills))
		for name := range meta.Skills {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !meta.Skills[name].Enabled || visibleNames[name] || taken[name] {
				continue
			}
			// Metadata without a directory is doctor's finding, not a gap of
			// this tool: there is nothing to project.
			if _, err := os.Stat(filepath.Join(repoPath, name)); err != nil {
				continue
			}
			taken[name] = true
			gaps = append(gaps, EffectiveGap{
				Skill:  name,
				Reason: "未接入这个工具",
				Hint:   "接入后工具目录里只多一个链接，内容仍是仓库那一份",
			})
		}
	}
	sort.SliceStable(gaps, func(i, j int) bool {
		if gaps[i].Reason != gaps[j].Reason {
			return gaps[i].Reason < gaps[j].Reason
		}
		return gaps[i].Skill < gaps[j].Skill
	})
	return gaps
}

// finishEffectiveTool computes the counts and a stable order for the entries.
// Broken first, then foreign, then effective: the page is read top-down and the
// things that need a decision should be where the eye lands.
func finishEffectiveTool(blk EffectiveTool) EffectiveTool {
	sort.SliceStable(blk.Entries, func(i, j int) bool {
		ri, rj := entryStatusRank(blk.Entries[i].Status), entryStatusRank(blk.Entries[j].Status)
		if ri != rj {
			return ri < rj
		}
		return blk.Entries[i].Skill < blk.Entries[j].Skill
	})
	blk.Counts = EffectiveCounts{Visible: len(blk.Entries), NotLoaded: len(blk.NotLoaded)}
	for _, en := range blk.Entries {
		switch en.Status {
		case effEffective:
			blk.Counts.Effective++
		case effBroken:
			blk.Counts.Broken++
		case effForeign:
			blk.Counts.Foreign++
		}
	}
	return blk
}

func entryStatusRank(status string) int {
	switch status {
	case effBroken:
		return 0
	case effForeign:
		return 1
	default:
		return 2
	}
}

// appendWarn joins advisory notes without dropping the earlier one; the UI
// shows the whole string, so a second finding must not overwrite the first.
func appendWarn(cur, next string) string {
	if cur == "" {
		return next
	}
	return cur + "；" + next
}
