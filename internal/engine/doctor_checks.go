// Doctor checks: the checks that need cross-referencing meta.json, the repo
// tree, ledger.json and every tool directory. Verify alone only knows about
// ledger entries, so a repo can be broken in ways it cannot see: metadata for
// a folder someone deleted, a folder nobody registered, a skill that is not
// actually readable by the model because its frontmatter is malformed, or a
// tool directory that already contains a folder skillm does not own.
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// doctorFinding is one concrete problem, addressed at a path or a skill.
type doctorFinding struct {
	Code   codes.Code `json:"code"`
	Level  string     `json:"level"` // "error" breaks a tool; "warn" is hygiene
	Target string     `json:"target,omitempty"`
	Tool   string     `json:"tool,omitempty"`
	Msg    string     `json:"msg"`
	Hint   string     `json:"hint,omitempty"`
}

type findingSpec struct {
	Level  string
	Detail string // %d is the number of findings of this code
}

// doctorCodes is the single list of what doctor reports. Order is the order
// shown in the UI: what breaks a tool first, hygiene afterwards.
var doctorCodes = []struct {
	Code   codes.Code
	Level  string
	Detail string
}{
	{codes.WMetaGhost, "error", "%d 个 skill 在 meta 里有登记，但仓库里没有对应目录"},
	{codes.WSkillNoManifest, "error", "%d 个 skill 目录里没有 SKILL.md，工具读不到它"},
	{codes.WFrontmatter, "warn", "%d 处 frontmatter 不合法（缺 name/description 或块未闭合）"},
	{codes.WOrphanDir, "warn", "%d 个目录在仓库里但 meta 没有登记（孤儿目录）"},
	{codes.WLedgerOrphan, "warn", "%d 条账本条目指向的 skill 已不在 meta 里"},
	{codes.WLinkKindMismatch, "warn", "%d 条账本投影的类型与本机不符（仓库来自另一套系统），需重新接入"},
	{codes.WForeignEntry, "warn", "%d 个工具目录条目不属于本仓库（外部条目，不会被改动）"},
	{codes.WUntrackedLink, "warn", "%d 条链接指向本仓库却没有账本记录（无法纳管）"},
}

// DoctorFindings enumerates every problem of the classes listed in doctorCodes.
// It is read-only: nothing is healed, only reported.
func (e *Engine) DoctorFindings() ([]doctorFinding, error) {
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
	managed := map[string]bool{}
	var managedByPath []string
	for _, en := range l.Entries {
		// DirKey is the physical answer (volume serial + file index) and needs
		// no help with junctions, 8.3 names or subst drives. The spelling is
		// only kept for entries whose folder is gone, where there is no
		// directory left to ask about.
		if k, ok := util.DirKey(en.Path); ok {
			managed[k] = true
			continue
		}
		managedByPath = append(managedByPath, en.Path)
	}

	var out []doctorFinding

	// --- 1) meta → disk ------------------------------------------------
	for name := range meta.Skills {
		dir := filepath.Join(p, name)
		if fi, statErr := os.Stat(dir); statErr != nil || !fi.IsDir() {
			out = append(out, doctorFinding{
				Code: codes.WMetaGhost, Level: "error", Target: name,
				Msg:  "meta 里有这个 skill，但仓库里没有目录 " + dir,
				Hint: "把目录放回仓库，或者删除这条元数据（skillm skill remove 需要目录存在）",
			})
			continue
		}
		manifest := filepath.Join(dir, "SKILL.md")
		if _, statErr := os.Stat(manifest); statErr != nil {
			out = append(out, doctorFinding{
				Code: codes.WSkillNoManifest, Level: "error", Target: name,
				Msg:  dir + " 里没有 SKILL.md",
				Hint: "补一个带 frontmatter 的 SKILL.md，否则任何工具都读不到它",
			})
			continue
		}
		warns := readFrontmatter(manifest, adapter.Frontmatter{Required: []string{"name", "description"}}).Warnings
		for _, w := range warns {
			out = append(out, doctorFinding{
				Code: codes.WFrontmatter, Level: "warn", Target: name + "/SKILL.md",
				Msg:  w.Msg,
				Hint: "frontmatter 需要以 --- 开头并闭合，且包含 name 与 description",
			})
		}
	}

	// --- 2) disk → meta ------------------------------------------------
	if items, readErr := os.ReadDir(p); readErr == nil {
		for _, de := range items {
			if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			if _, ok := meta.Skills[de.Name()]; ok {
				continue
			}
			out = append(out, doctorFinding{
				Code: codes.WOrphanDir, Level: "warn", Target: de.Name(),
				Msg:  "仓库里有目录 " + de.Name() + "，但 meta 没有登记",
				Hint: "用「放入仓库」重新导入（会登记元数据），或把它移出仓库",
			})
		}
	}

	// --- 3) ledger 指向的 skill 是否还在 meta --------------------------
	for _, en := range l.Entries {
		if _, ok := meta.Skills[en.Skill]; !ok {
			out = append(out, doctorFinding{
				Code: codes.WLedgerOrphan, Level: "warn", Target: en.ID, Tool: en.Tool,
				Msg:  "账本条目 " + en.ID + " 指向的 skill 不在 meta 里",
				Hint: "跑 `skillm unbind` 断掉它，然后重新接入",
			})
		}
	}

	// --- 3b) 投影类型是否属于本机 --------------------------------------
	// kind 是平台事实（junction/symlink），仓库从 Windows 搬到 macOS 或反向
	// 时会与当前平台不符。按方案 §6 只提示、不自动改、不报错：账本是唯一的
	// 所有权证明，读到不符就改写等于让程序替用户下结论；重建走既有的
	// 「断开 → 接入」两次操作。空 kind 是早期账本遗留，跳过以免误报。
	localKind := wop.LinkKind()
	for _, en := range l.Entries {
		if en.Kind == "" || en.Kind == localKind {
			continue
		}
		out = append(out, doctorFinding{
			Code: codes.WLinkKindMismatch, Level: "warn", Target: en.ID, Tool: en.Tool,
			Msg:  "账本条目 " + en.ID + " 的投影类型 " + en.Kind + " 与本机 " + localKind + " 不符",
			Hint: "断开后重新接入，重建本机投影；doctor 不会自动改账本",
		})
	}

	// --- 4) 工具目录里的外部条目 ---------------------------------------
	for _, id := range adapter.All() {
		a, loadErr := adapter.Load(id)
		if loadErr != nil {
			continue
		}
		if probeErr := a.Probe(); probeErr != nil {
			continue // 目录不存在就没法检查，不算问题
		}
		items, readErr := os.ReadDir(a.SkillsDir)
		if readErr != nil {
			continue
		}
		for _, de := range items {
			full := filepath.Join(a.SkillsDir, de.Name())
			if isManaged(managed, managedByPath, full) {
				continue
			}
			if wop.IsJunction(full) {
				t, terr := wop.ReadTarget(full)
				if terr == nil && insideDir(t, p) {
					out = append(out, doctorFinding{
						Code: codes.WUntrackedLink, Level: "warn", Target: full, Tool: a.Name,
						Msg:  "链接指向本仓库，但账本里没有这条记录",
						Hint: "重新「接入」一次即可纳管（幂等），或手工删除这个链接",
					})
					continue
				}
				out = append(out, doctorFinding{
					Code: codes.WForeignEntry, Level: "warn", Target: full, Tool: a.Name,
					Msg:  "指向仓库之外的链接，" + a.Name + " 会读它，但 skillm 不接管",
					Hint: "如果它是手工放的，保持原样；如果要纳管，先删掉再用「接入」重建",
				})
				continue
			}
			out = append(out, doctorFinding{
				Code: codes.WForeignEntry, Level: "warn", Target: full, Tool: a.Name,
				Msg:  a.Name + " 的目录里有一个 skillm 不接管的目录（外部条目）",
				Hint: "skillm 不会改动它；把它放进仓库才能真正做到「一份内容」",
			})
		}
	}

	// Stable order: by code (as declared), then target, so repeated runs and
	// the UI list do not shuffle.
	rank := map[codes.Code]int{}
	for i, c := range doctorCodes {
		rank[c.Code] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Code != out[j].Code {
			return rank[out[i].Code] < rank[out[j].Code]
		}
		return out[i].Target < out[j].Target
	})
	return out, nil
}

// doctorWarnings aggregates findings into one warning per class, so the alert
// list stays readable while the detail list keeps every path.
func doctorWarnings(findings []doctorFinding) []model.Warning {
	if len(findings) == 0 {
		return nil
	}
	counts := map[codes.Code]int{}
	for _, f := range findings {
		counts[f.Code]++
	}
	var warns []model.Warning
	for _, c := range doctorCodes {
		if n := counts[c.Code]; n > 0 {
			// The aggregation keeps one line per class; the code already says
			// whether it breaks a tool.
			warns = append(warns, model.Warning{Code: c.Code, Msg: fmt.Sprintf(c.Detail, n)})
		}
	}
	return warns
}

// isManaged answers "does the ledger already own this directory" without caring
// how either side spells it. Two spellings of one directory (link vs target, 8.3
// vs long, subst vs real drive) produce the same DirKey; the string list is the
// fallback for a ledger entry whose folder has been deleted, where there is no
// directory handle to compare.
func isManaged(keys map[string]bool, paths []string, full string) bool {
	if k, ok := util.DirKey(full); ok && keys[k] {
		return true
	}
	for _, p := range paths {
		if util.SamePath(p, full) {
			return true
		}
	}
	return false
}

// insideDir reports whether child lives inside dir (not equal). Both sides go
// through util.Canonical first: the repo path and a link target reach the same
// directory through a junction, an 8.3 short name or a subst drive, and a
// lowercased string prefix then answers "no" for entries that plainly do live
// in the repo — which turns every link into a foreign entry.
//
// The comparison is by path component rather than raw string prefix so that a
// drive root works: "c:" carries no trailing separator to match against, yet
// it contains every directory on C:.
//
// A path that no longer exists keeps the spelling it was given (Canonical
// reports ok=false there): that can only miss a match, never invent one.
func insideDir(child, dir string) bool {
	c, _ := util.Canonical(child)
	d, _ := util.Canonical(dir)
	return hasSegmentPrefix(splitSegments(c), splitSegments(d))
}

// splitSegments is the component view of a path, lowercased and slash-normalized.
func splitSegments(p string) []string {
	p = util.Norm(p)
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// hasSegmentPrefix reports whether d is a proper prefix of c, component by
// component, so "c:/repo2" is not inside "c:/repo".
func hasSegmentPrefix(c, d []string) bool {
	if len(d) == 0 || len(c) <= len(d) {
		return false
	}
	for i := range d {
		if c[i] != d[i] {
			return false
		}
	}
	return true
}
