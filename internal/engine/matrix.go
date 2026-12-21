// Matrix: skills as rows, tools as columns. This is the shape the product has
// been promising — one skill, many tools — and it is built by folding the
// effective view, not by scanning again. Two views computed from two code paths
// would eventually disagree about the same directory, and the user would have no
// way to tell which one lied.
package engine

import (
	"os"
	"path/filepath"
	"sort"

	"skillm/internal/model"
	"skillm/internal/wop"
)

// Cell states. They are the effective statuses plus the two answers that only
// exist in a cross-tool view: a skill the tool could load but was never bound
// here, and a column that could not be evaluated at all.
const (
	cellEffective = "effective"
	cellBroken    = "broken"
	cellForeign   = "foreign"
	cellMissing   = "missing"   // in the repo, not projected to this tool
	cellDisabled  = "disabled"  // disabled in the repo, so absence is the point
	cellUnknown   = "unknown"   // tool not detected; nothing to say about it
	cellUntracked = "untracked" // ledger says projected, directory disagrees
)

// MatrixTool is one column.
type MatrixTool struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Detected    bool     `json:"detected"`
	Verified    bool     `json:"verified"`
	ToolTested  string   `json:"toolTested,omitempty"`
	Modes       []string `json:"modes,omitempty"`
	DisableMode string   `json:"disableMode,omitempty"`
	Precedence  []string `json:"precedence,omitempty"`
}

// MatrixRow is one skill across every column; Cells is parallel to Tools.
type MatrixRow struct {
	Skill   string   `json:"skill"`
	Group   string   `json:"group,omitempty"`
	Enabled bool     `json:"enabled"`
	InRepo  bool     `json:"inRepo"`
	Cells   []string `json:"cells"`
	Notes   []string `json:"notes,omitempty"` // parallel to Cells, sparse
}

// MatrixOut is the answer to `matrix`.
type MatrixOut struct {
	Tools     []MatrixTool `json:"tools"`
	Rows      []MatrixRow  `json:"rows"`
	RepoReady bool         `json:"repoReady"`
	Notice    string       `json:"notice,omitempty"`
}

// Matrix folds the effective view into a skill × tool table.
//
// A row exists for every skill the repository knows and for every entry any
// detected tool can see, so a foreign skill that only lives in one tool's
// directory still shows up — that is the duplicate the product is supposed to
// expose, not hide.
func (e *Engine) Matrix() (*MatrixOut, error) {
	eff, err := e.Effective("")
	if err != nil {
		return nil, err
	}
	out := &MatrixOut{Tools: make([]MatrixTool, 0, len(eff.Tools)), RepoReady: eff.RepoReady, Notice: eff.Notice}

	col := map[string]int{}
	for _, t := range eff.Tools {
		// Not-detected tools are columns too: "Claude Code 未安装" is an answer,
		// and dropping the column would hide that the skill is not shared there.
		col[t.Tool] = len(out.Tools)
		out.Tools = append(out.Tools, MatrixTool{
			ID: t.Tool, Name: t.Name, Detected: t.Status == "detected",
			Verified: t.Verified.Adapter, ToolTested: t.Verified.Tool,
			Modes: matrixModes(t), DisableMode: t.DisableMode, Precedence: t.Precedence,
		})
	}

	repoPath, repoErr := e.Store.RepoPath()
	meta := &model.Meta{Skills: map[string]model.SkillMeta{}}
	if repoErr == nil {
		if m, err := e.Store.LoadMeta(repoPath); err == nil {
			meta = m
		}
	}

	rows := map[string]*MatrixRow{}
	row := func(skill string) *MatrixRow {
		if r, ok := rows[skill]; ok {
			return r
		}
		// Enabled is a repository fact, so a row discovered only inside a tool
		// directory starts as false: it has no repo state to be enabled in.
		r := &MatrixRow{Skill: skill, Cells: make([]string, len(out.Tools))}
		for i := range r.Cells {
			r.Cells[i] = cellUnknown
		}
		rows[skill] = r
		return r
	}
	// Repository skills first: they own the enabled flag and the group.
	for name, sm := range meta.Skills {
		if fi, err := os.Stat(filepath.Join(repoPath, name)); err != nil || !fi.IsDir() {
			continue // a metadata ghost is doctor's finding, not a matrix row
		}
		r := row(name)
		r.InRepo, r.Enabled = true, sm.Enabled
		if sm.Group != nil {
			r.Group = *sm.Group
		}
	}

	for _, t := range eff.Tools {
		ci := col[t.Tool]
		for _, en := range t.Entries {
			r := row(en.Skill)
			if en.Status == effEffective {
				r.Cells[ci] = cellEffective
			} else {
				r.Cells[ci] = en.Status
			}
			if en.Warn != "" {
				ensureNotes(r, len(out.Tools))[ci] = en.Warn
			}
		}
		for _, g := range t.NotLoaded {
			r := row(g.Skill)
			if r.Cells[ci] != cellUnknown {
				continue // an entry wins over a gap for the same cell
			}
			switch g.Reason {
			case "未接入这个工具":
				if r.Enabled {
					r.Cells[ci] = cellMissing
				} else {
					r.Cells[ci] = cellDisabled
				}
			default:
				r.Cells[ci] = cellUntracked
			}
		}
	}
	// A disabled repo skill is absent by design in every column that never saw
	// it; saying "missing" there would read as a to-do list of things to bind.
	for _, r := range rows {
		if r.InRepo && !r.Enabled {
			for i := range r.Cells {
				if r.Cells[i] == cellMissing || r.Cells[i] == cellUnknown {
					r.Cells[i] = cellDisabled
				}
			}
		}
	}

	out.Rows = make([]MatrixRow, 0, len(rows))
	for _, r := range rows {
		out.Rows = append(out.Rows, *r)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		// A row nobody can see (all columns unknown) sinks; everything else is
		// alphabetical, because a matrix is read by name.
		if len(a.Cells) > 0 {
			if blind := a.Cells[0] == cellUnknown; blind != (b.Cells[0] == cellUnknown) {
				return !blind
			}
		}
		return a.Skill < b.Skill
	})
	if len(out.Tools) == 0 {
		out.Notice = "没有任何适配器；先用 tool adapter save 定义一个工具。"
	}
	return out, nil
}

// ensureNotes grows the sparse notes slice to the column count so callers can
// index it without a second bounds check.
func ensureNotes(r *MatrixRow, n int) []string {
	if len(r.Notes) == n {
		return r.Notes
	}
	notes := make([]string, n)
	copy(notes, r.Notes)
	r.Notes = notes
	return notes
}

func matrixModes(t EffectiveTool) []string {
	if len(t.Modes) > 0 {
		return t.Modes
	}
	return []string{wop.LinkKind()}
}
