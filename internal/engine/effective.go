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
	for _, id := range ids {
		out.Tools = append(out.Tools, e.effectiveTool(id, repoPath, meta, ledger, lk, out.RepoReady))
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

func (e *Engine) effectiveTool(id, repoPath string, meta *model.Meta, l *model.Ledger, lk ledgerLookup, repoReady bool) EffectiveTool {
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
	blk.Dirs = effectiveDirs(a)
	if probeErr != nil {
		blk.Status, blk.Error = "notDetected", probeErr.Error()
		return finishEffectiveTool(blk)
	}
	blk.SkillsDir = a.SkillsDir

	items, readErr := os.ReadDir(a.SkillsDir)
	if readErr != nil {
		blk.Error = "无法读取工具目录：" + readErr.Error()
		return finishEffectiveTool(blk)
	}
	for _, de := range items {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(a.SkillsDir, name)
		junc := wop.IsJunction(full)
		if !junc {
			// Ordinary files (BUILD_INFO.json, thumbnails, .DS_Store) are not
			// skills; a real directory is, even when it is missing its manifest —
			// that is exactly the case worth reporting.
			fi, statErr := os.Stat(full)
			if statErr != nil || !fi.IsDir() {
				continue
			}
		}
		blk.Entries = append(blk.Entries, e.effectiveEntry(a, full, name, junc, meta, lk, repoPath, repoReady))
	}
	blk.NotLoaded = effectiveGaps(a, blk.Entries, meta, l, repoPath, repoReady)
	return finishEffectiveTool(blk)
}

// effectiveDirs lists the candidate directories in adapter order, collapsing
// spellings of the same directory. The one Probe chose is the only one scanned;
// the rest say so rather than pretending to be part of the view.
func effectiveDirs(a *adapter.Adapter) []EffectiveDir {
	out := make([]EffectiveDir, 0, len(a.Detect.Dirs))
	seen := map[string]bool{}
	for _, c := range a.Candidates() {
		k := c.Resolved
		if k == "" {
			k = c.Dir
		}
		key := physKey(k)
		if seen[key] {
			continue
		}
		seen[key] = true
		d := EffectiveDir{Dir: c.Dir, Resolved: c.Resolved, Exists: c.Exists, Error: c.Error}
		if c.Exists && a.SkillsDir != "" {
			if util.SameDir(c.Resolved, a.SkillsDir) {
				d.Active = true
			} else {
				d.Note = "按适配器顺序，工具读取的是 " + a.SkillsDir + "；这个目录未扫描"
			}
		}
		out = append(out, d)
	}
	return out
}

// effectiveEntry classifies one directory the tool can see. The order of the
// checks matters: a dangling junction is broken no matter what its frontmatter
// says, so it returns before the manifest is even looked for.
func (e *Engine) effectiveEntry(a *adapter.Adapter, full, name string, junc bool, meta *model.Meta, lk ledgerLookup, repoPath string, repoReady bool) EffectiveEntry {
	en := EffectiveEntry{Skill: name, Path: full, Dir: a.SkillsDir, Kind: "dir", Status: effEffective}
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
