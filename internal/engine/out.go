// Command results. Every command answers with one of the structs below instead
// of a map[string]any, so the JSON the CLI documents and the JSON the code
// builds are the same list of fields: a typo in a key is now a compile error
// rather than a silently missing field in the UI.
//
// Rules that keep the wire format honest:
//   - a field without omitempty is always emitted, even when empty. Use that
//     only where the key's presence itself is part of the contract;
//   - pointers mark "this key only exists on some branches" (a pointer to the
//     zero value still emits the key, a nil pointer omits it);
//   - slices that are built with make(...) always emit [] rather than null.
package engine

import (
	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/model"
)

// ApplyMark is embedded by every apply result. The shell adds planId/applied
// when it applies a plan on the spot, and alreadyApplied when the same plan is
// applied twice; keeping those three fields in one embedding means no caller
// has to remember them.
type ApplyMark struct {
	PlanID         string `json:"planId,omitempty"`
	Applied        bool   `json:"applied,omitempty"`
	AlreadyApplied bool   `json:"alreadyApplied,omitempty"`
}

// MarkApplied records that this result came from applying planID just now.
func (m *ApplyMark) MarkApplied(planID string) {
	m.PlanID, m.Applied = planID, true
}

// MarkReplay records that the plan had already been applied and this is its
// recorded receipt.
func (m *ApplyMark) MarkReplay() { m.AlreadyApplied = true }

// IsAlreadyApplied tells a caller (batch aggregation) whether this result is a
// replayed receipt rather than a fresh apply.
func (m *ApplyMark) IsAlreadyApplied() bool { return m.AlreadyApplied }

// Replayed is what planForApply needs from a receipt destination.
type Replayed interface{ MarkReplay() }

// ---------------------------------------------------------------- repo

// RepoInitOut is the answer to `repo init`.
type RepoInitOut struct {
	Path               string `json:"path"`
	ID                 string `json:"id"`
	AlreadyInitialized bool   `json:"alreadyInitialized"`
	// Switched only exists when an existing repository was made the active
	// one; a fresh initialization has nothing to switch to.
	Switched *bool `json:"switched,omitempty"`
}

// RepoInfoOut is the answer to `repo info`.
type RepoInfoOut struct {
	Path       string `json:"path"`
	ID         string `json:"id"`
	CreatedAt  string `json:"createdAt"`
	SkillCount int    `json:"skillCount"`
	Bytes      int64  `json:"bytes"`
	Git        bool   `json:"git"`
	Bindings   int    `json:"bindings"`
}

// ---------------------------------------------------------------- skill

// SkillRow is one row of `skill list`.
type SkillRow struct {
	ID          string   `json:"id"`
	Group       *string  `json:"group"`
	Tags        []string `json:"tags"`
	Enabled     bool     `json:"enabled"`
	Source      string   `json:"source"`
	Manifest    bool     `json:"manifest"`
	AddedAt     string   `json:"addedAt"`
	Description string   `json:"description"`
	Bindings    []string `json:"bindings"`
	From        string   `json:"from"`
}

// SkillListFilters echoes the filters a listing was produced with, so a UI can
// tell "empty because filtered" from "empty repository".
type SkillListFilters struct {
	Group string `json:"group"`
	State string `json:"state"`
	Q     string `json:"q"`
}

// SkillListOut is the answer to `skill list`.
type SkillListOut struct {
	Skills  []SkillRow        `json:"skills"`
	Count   int               `json:"count"`
	Total   int               `json:"total"`
	Filters *SkillListFilters `json:"filters,omitempty"`
}

// SkillShowOut is the answer to `skill show`.
type SkillShowOut struct {
	ID              string            `json:"id"`
	Meta            model.SkillMeta   `json:"meta"`
	Frontmatter     map[string]string `json:"frontmatter"`
	FrontmatterTree map[string]any    `json:"frontmatterTree"`
	Files           []string          `json:"files"`
	ContentHash     string            `json:"contentHash"`
	Bindings        []model.Entry     `json:"bindings"`
	Warnings        []model.Warning   `json:"warnings"`
}

// SkillNewOut is the answer to `skill new`.
type SkillNewOut struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// SkillAddOut is the answer to `skill add --yes`.
type SkillAddOut struct {
	ApplyMark
	Skill  string `json:"skill"`
	Path   string `json:"path"`
	From   string `json:"from"`
	Source string `json:"source"`
	Mode   string `json:"mode"`
	// Linked reports that 收编 also rebuilt the projection into the tool the
	// folder came from. LinkNote explains, in Chinese, why it did not.
	Linked     bool   `json:"linked"`
	LinkPath   string `json:"linkPath,omitempty"`
	LinkNote   string `json:"linkNote,omitempty"`
	ReplacedTo string `json:"replacedTo,omitempty"`
	// Checkpoint is set only when 并入 replaced a same-name skill, because
	// that is the only import that overwrites content.
	Checkpoint string `json:"checkpoint,omitempty"`
}

// SkillRemoveOut is the answer to `skill remove --yes`.
type SkillRemoveOut struct {
	ApplyMark
	Skill      string `json:"skill"`
	MovedTo    string `json:"movedTo"`
	Checkpoint string `json:"checkpoint"`
}

// SkillSetGroupOut is the answer to `skill set-group`.
type SkillSetGroupOut struct {
	ID    string  `json:"id"`
	Group *string `json:"group"`
}

// SkipEntry explains why one tool was left out of an enable.
type SkipEntry struct {
	Tool   string `json:"tool"`
	Reason string `json:"reason"`
}

// SkillEnableOut is the answer to `skill enable` and `skill disable`. The two
// directions report different things — disable lists what it removed, enable
// lists what it restored and what it had to skip — so the enable-only fields
// are pointers: absent for disable, present (even as []) for enable.
type SkillEnableOut struct {
	ApplyMark
	ID               string       `json:"id"`
	Enabled          bool         `json:"enabled"`
	Projections      []string     `json:"projections"`
	AlreadyProjected *[]string    `json:"alreadyProjected,omitempty"`
	Skipped          *[]SkipEntry `json:"skipped,omitempty"`
	Checkpoint       string       `json:"checkpoint"`
}

// ---------------------------------------------------------------- group

// GroupRow is one row of `group list`.
type GroupRow struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Order int    `json:"order"`
	Count int    `json:"count"`
}

// GroupListOut is the answer to every group mutation as well: they all report
// the resulting list.
type GroupListOut struct {
	Groups    []GroupRow `json:"groups"`
	Ungrouped int        `json:"ungrouped"`
}

// ---------------------------------------------------------------- tool

// ToolRow is one row of `tool list`. Adapter-only fields are omitted when the
// adapter could not even be loaded, which is why the presence flags are
// pointers: "false" and "empty" are real answers, "absent" is a different one.
type ToolRow struct {
	ID          string              `json:"id"`
	Name        string              `json:"name,omitempty"`
	Source      string              `json:"source,omitempty"`
	AdapterPath *string             `json:"adapterPath,omitempty"`
	Editable    *bool               `json:"editable,omitempty"`
	Method      string              `json:"method,omitempty"`
	Marker      string              `json:"marker,omitempty"`
	Manifest    string              `json:"manifest,omitempty"`
	Bindings    *int                `json:"bindings,omitempty"`
	Status      string              `json:"status"`
	Candidates  []adapter.Candidate `json:"candidates,omitempty"`
	Error       string              `json:"error,omitempty"`
	SkillsDir   string              `json:"skillsDir,omitempty"`
	InUse       *bool               `json:"inUse,omitempty"`
	Rescan      *bool               `json:"rescan,omitempty"`
	// Declared shape of the adapter: the parts a user needs in order to trust
	// (or doubt) what the tool table claims about a tool.
	Modes              []string          `json:"modes,omitempty"`
	Precedence         []string          `json:"precedence,omitempty"`
	MaxDepth           int               `json:"maxDepth,omitempty"`
	DedupeKey          string            `json:"dedupeKey,omitempty"`
	ManifestMustBeReal bool              `json:"manifestMustBeReal,omitempty"`
	ProjectDirs        []string          `json:"projectDirs,omitempty"`
	SharedDirs         []string          `json:"sharedDirs,omitempty"`
	Verified           *adapter.Verified `json:"verified,omitempty"`
	DisableMode        string            `json:"disableMode,omitempty"`
	DisableNote        string            `json:"disableNote,omitempty"`
}

// HiddenToolRow is one retired built-in adapter in `tool list`.
type HiddenToolRow struct {
	ID   string   `json:"id"`
	Name string   `json:"name,omitempty"`
	Dirs []string `json:"dirs,omitempty"`
}

// ToolListOut is the answer to `tool list` / `tool detect`.
type ToolListOut struct {
	Tools  []ToolRow       `json:"tools"`
	Hidden []HiddenToolRow `json:"hidden"`
}

// ScanDiff is the content difference between a tool-dir skill and the repo's
// copy of the same name. Same is true when nothing would change on 并入.
type ScanDiff struct {
	Same    bool     `json:"same"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Changed int      `json:"changed"`
	Files   []string `json:"files"` // samples: "+ a.md" / "- b.md" / "~ c.md"
}

// ScanItem is one skill-looking directory inside a tool's skills dir.
type ScanItem struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	InRepo   bool      `json:"inRepo"`
	Junction bool      `json:"junction"`
	Target   string    `json:"target"`
	RepoPath string    `json:"repoPath,omitempty"`
	Diff     *ScanDiff `json:"diff,omitempty"`
}

// ToolScanOut is the answer to `tool scan`.
type ToolScanOut struct {
	Tool      string     `json:"tool"`
	SkillsDir string     `json:"skillsDir"`
	Items     []ScanItem `json:"items"`
}

// IntakeRow is one skill that exists in at least one tool directory, merged
// across tools so the refresh list answers per skill rather than per directory.
//
// Verdict is the whole point of the row: it says what clicking 纳入 would mean.
//
//	new      — 仓库里没有它；纳入 ＝ 移进仓库并在原目录就地建回投影
//	diff     — 仓库有同名但内容不同；纳入 ＝ 用工具目录这份更新仓库（旧版进备份区）
//	same     — 仓库有同名且内容一致；纳入 ＝ 只把工具目录那份换成链接
//	managed  — 已经是本仓库的投影，不用处理
//	blocked  — 是链接但不指向本仓库（别人的目录，不能搬）
type IntakeRow struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"` // 真目录优先：链接那份纳管后指向同一处
	Tools     []string  `json:"tools"`
	ToolNames []string  `json:"toolNames,omitempty"`
	Verdict   string    `json:"verdict"`
	InRepo    bool      `json:"inRepo"`
	Junction  bool      `json:"junction"`
	Target    string    `json:"target,omitempty"`
	RepoPath  string    `json:"repoPath,omitempty"`
	Diff      *ScanDiff `json:"diff,omitempty"`
}

// IntakeSummary is the counting line above the list.
type IntakeSummary struct {
	Tools      int `json:"tools"`
	Rows       int `json:"rows"`
	New        int `json:"new"`
	Diff       int `json:"diff"`
	Same       int `json:"same"`
	Managed    int `json:"managed"`
	Blocked    int `json:"blocked"`
	Actionable int `json:"actionable"` // new + diff：角标与「待纳入 N 项」用它
}

// IntakeOut is the answer to `intake scan`.
type IntakeOut struct {
	Repo    string        `json:"repo"`
	Rows    []IntakeRow   `json:"rows"`
	Summary IntakeSummary `json:"summary"`
	// Unreadable names the tools whose directory could not be read, so an empty
	// list is never mistaken for "everything is in the repo".
	Unreadable []string `json:"unreadable,omitempty"`
}

// IntakeConflict is one path that could not be planned at all (missing
// SKILL.md, already inside the repo, a link, a same-name skill without
// --replace). The batch keeps going and reports it instead of failing whole.
type IntakeConflict struct {
	Path string `json:"path"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
}

// IntakePlanPre view is what `intake plan` returns for review.
type IntakePlanPreview struct {
	Op        string           `json:"op"`
	Paths     []string         `json:"paths"`
	Items     int              `json:"items"`
	Conflicts []IntakeConflict `json:"conflicts,omitempty"`
	Summary   string           `json:"summary,omitempty"`
	Ops       []model.WriteOp  `json:"ops,omitempty"`
	PlanID    string           `json:"planId,omitempty"`
	DryRun    bool             `json:"dryRun,omitempty"`
}

// IntakeItem is one row's apply result: its own sub-plan and its own checkpoint.
type IntakeItem struct {
	Path           string `json:"path"`
	Skill          string `json:"skill,omitempty"`
	Plan           string `json:"plan"`
	OK             bool   `json:"ok"`
	Error          string `json:"error,omitempty"`
	AlreadyApplied bool   `json:"alreadyApplied,omitempty"`
	Linked         bool   `json:"linked,omitempty"`
	LinkNote       string `json:"linkNote,omitempty"`
	Checkpoint     string `json:"checkpoint,omitempty"`
}

// IntakeApplyOut is the answer to `intake apply`.
type IntakeApplyOut struct {
	Requested int              `json:"requested"`
	Executed  int              `json:"executed"`
	Failed    int              `json:"failed"`
	Conflicts []IntakeConflict `json:"conflicts,omitempty"`
	Results   []IntakeItem     `json:"results"`
	Retryable *bool            `json:"retryable,omitempty"`
	Hint      string           `json:"hint,omitempty"`
}

// ---------------------------------------------------------------- adapter

// AdapterInfo is one adapter as the UI sees it: what it is, where it looks and
// whether it currently detects anything.
type AdapterInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Source    string   `json:"source"`
	Path      string   `json:"path"`
	Editable  bool     `json:"editable"`
	Dirs      []string `json:"dirs"`
	Marker    string   `json:"marker"`
	Manifest  string   `json:"manifest"`
	Method    string   `json:"method"`
	Version   int      `json:"version"`
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
	SkillsDir string   `json:"skillsDir,omitempty"`
	InUse     *bool    `json:"inUse,omitempty"`
	// Bindings is only filled in by the list view, which knows the ledger.
	Bindings   *int                `json:"bindings,omitempty"`
	Candidates []adapter.Candidate `json:"candidates"`
}

// AdapterBroken is the row reported for a custom adapter whose file does not
// parse: there is an id and a reason, but no usable adapter behind them.
type AdapterBroken struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

// HiddenAdapterRow is one retired built-in adapter in `tool adapter list`, with
// its claim on the ledger so the UI can warn before restoring it.
type HiddenAdapterRow struct {
	ID       string   `json:"id"`
	Bindings int      `json:"bindings"`
	Name     string   `json:"name,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
}

// AdapterListOut is the answer to `tool adapter list`.
type AdapterListOut struct {
	Dir      string             `json:"dir"`
	Adapters []any              `json:"adapters"` // AdapterInfo | AdapterBroken
	Hidden   []HiddenAdapterRow `json:"hidden"`
}

// AdapterSaveOut is the answer to `tool adapter save`.
type AdapterSaveOut struct {
	Adapter AdapterInfo `json:"adapter"`
	File    string      `json:"file"`
	Status  string      `json:"status"`
}

// AdapterRemoveOut is the answer to `tool adapter remove`.
type AdapterRemoveOut struct {
	Removed     string `json:"removed"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Projections int    `json:"projections"`
	Checkpoint  string `json:"checkpoint"`
	Restorable  bool   `json:"restorable"`
}

// AdapterRestoreOut is the answer to `tool adapter restore`.
type AdapterRestoreOut struct {
	Restored   string `json:"restored"`
	Checkpoint string `json:"checkpoint"`
}

// DiscoverOut is the answer to `tool discover`.
type DiscoverOut struct {
	Tools   []adapter.Discovery `json:"tools"`
	Catalog []adapter.KnownTool `json:"catalog"`
}

// ---------------------------------------------------------------- bind

// BindApplyOut is the answer to `bind plan --yes` / `bind apply`.
type BindApplyOut struct {
	ApplyMark
	Entry        model.Entry `json:"entry"`
	Checkpoint   string      `json:"checkpoint"`
	Verified     bool        `json:"verified"`
	ReadBackHash string      `json:"readBackHash"`
	Junction     string      `json:"junction"`
}

// UnbindApplyOut is the answer to `unbind plan --yes` / `unbind apply`.
type UnbindApplyOut struct {
	ApplyMark
	ID         string `json:"id"`
	Path       string `json:"path"`
	Checkpoint string `json:"checkpoint"`
	Verified   bool   `json:"verified"`
}

// ---------------------------------------------------------------- verify

// VerifyRow is one ledger entry's reconciliation result.
type VerifyRow struct {
	ID     string `json:"id"`
	Skill  string `json:"skill"`
	Tool   string `json:"tool"`
	Path   string `json:"path"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// VerifyOut is the answer to `verify`.
type VerifyOut struct {
	Entries   []VerifyRow `json:"entries"`
	Total     int         `json:"total"`
	OK        int         `json:"ok"`
	Bad       int         `json:"bad"`
	RepoReady bool        `json:"repoReady"`
	// Notice explains an empty or partial report instead of letting "total:0"
	// read as "all clear".
	Notice string `json:"notice,omitempty"`
}

// ---------------------------------------------------------------- effective

// EffectiveDir is one candidate directory of a tool. Active marks the directory
// the adapter actually reads; a later candidate that also exists is reported
// with Note saying it was not scanned, because the adapter has no precedence
// model to say which one the tool would win with.
type EffectiveDir struct {
	Dir      string   `json:"dir"`
	Resolved string   `json:"resolved,omitempty"`
	Exists   bool     `json:"exists"`
	Active   bool     `json:"active"`
	Role     string   `json:"role,omitempty"`    // global | project | shared
	Readers  []string `json:"readers,omitempty"` // other tools that read this directory too
	Pending  bool     `json:"pending,omitempty"` // declared, but this version does not evaluate it
	Note     string   `json:"note,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// EffectiveEntry is one directory inside the tool's skills dir, classified by
// what the tool can do with it right now.
//
//	status  effective — the tool can read it and it is the repository's content
//	        broken    — it is in the directory but unreadable (dead link, no
//	                    manifest, unparsable frontmatter)
//	        foreign   — readable, but not the repository's content
type EffectiveEntry struct {
	Skill   string `json:"skill"`
	Path    string `json:"path"`
	Dir     string `json:"dir"`
	Status  string `json:"status"`
	Kind    string `json:"kind"` // link | link-external | dir | nested-dir
	Target  string `json:"target,omitempty"`
	Depth   int    `json:"depth,omitempty"`
	Managed bool   `json:"managed"`
	Reason  string `json:"reason,omitempty"`
	Warn    string `json:"warn,omitempty"`
}

// EffectiveGap is something the tool cannot see: a projection the ledger claims
// but the directory lacks, or an enabled skill that was never projected here.
type EffectiveGap struct {
	Skill  string `json:"skill"`
	Reason string `json:"reason"`
	Hint   string `json:"hint,omitempty"`
}

// EffectiveCounts is the arithmetic the page and the tests agree on. Visible is
// every entry in the directory; the three statuses add up to it.
type EffectiveCounts struct {
	Visible   int `json:"visible"`
	Effective int `json:"effective"`
	Broken    int `json:"broken"`
	Foreign   int `json:"foreign"`
	NotLoaded int `json:"notLoaded"`
}

// EffectiveTool is one tool's slice of the view.
type EffectiveTool struct {
	Tool      string           `json:"tool"`
	Name      string           `json:"name,omitempty"`
	Status    string           `json:"status"` // detected | notDetected | unsupported
	SkillsDir string           `json:"skillsDir,omitempty"`
	Dirs      []EffectiveDir   `json:"dirs"`
	Counts    EffectiveCounts  `json:"counts"`
	Entries   []EffectiveEntry `json:"entries"`
	NotLoaded []EffectiveGap   `json:"notLoaded"`
	Error     string           `json:"error,omitempty"`
	// Adapter facts the page states instead of implying: how the tool walks its
	// directory, which scope wins, whether a real install was ever measured, and
	// what the tool's own switch would be.
	MaxDepth    int              `json:"maxDepth"`
	NestedSkill string           `json:"nestedSkill,omitempty"`
	DedupeKey   string           `json:"dedupeKey,omitempty"`
	Modes       []string         `json:"modes,omitempty"`
	Precedence  []string         `json:"precedence,omitempty"`
	ProjectDirs []string         `json:"projectDirs,omitempty"`
	SharedDirs  []string         `json:"sharedDirs,omitempty"`
	Verified    adapter.Verified `json:"verified"`
	DisableMode string           `json:"disableMode,omitempty"`
	DisableNote string           `json:"disableNote,omitempty"`
	// Deferred explains what this adapter declares but this version does not
	// scan or write. Empty means nothing was deferred.
	Deferred []string `json:"deferred,omitempty"`
}

// EffectiveOut is the answer to `effective`.
type EffectiveOut struct {
	Tools     []EffectiveTool `json:"tools"`
	Summary   EffectiveCounts `json:"summary"`
	RepoReady bool            `json:"repoReady"`
	Notice    string          `json:"notice,omitempty"`
}

// ---------------------------------------------------------------- doctor

// DoctorOut is the answer to `doctor`.
type DoctorOut struct {
	Repo     *RepoInfoOut       `json:"repo"`
	Tools    []ToolRow          `json:"tools"`
	Verify   *VerifyOut         `json:"verify"`
	Recovery *RecoveryStatusOut `json:"recovery"`
	Warnings []model.Warning    `json:"warnings"`
	Checks   []doctorFinding    `json:"checks"`
	Issues   int                `json:"issues"`
}

// ---------------------------------------------------------------- checkpoint

// CheckpointRow is one row of `checkpoint list`.
type CheckpointRow struct {
	ID           string `json:"id"`
	At           string `json:"at"`
	Summary      string `json:"summary"`
	Action       string `json:"action"`
	Ops          int    `json:"ops"`
	RestoredFrom string `json:"restoredFrom"`
}

// CheckpointListOut is the answer to `checkpoint list`.
type CheckpointListOut struct {
	Checkpoints []string        `json:"checkpoints"`
	Items       []CheckpointRow `json:"items"`
	Count       int             `json:"count"`
}

// CheckpointShowOut is the answer to `checkpoint show`.
type CheckpointShowOut struct {
	Checkpoint *model.Checkpoint `json:"checkpoint"`
}

// OpChange is one op in a checkpoint rendered for a diff view.
type OpChange struct {
	Op     string `json:"op"`
	Path   string `json:"path"`
	Target string `json:"target"`
	Note   string `json:"note"`
	Label  string `json:"label"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// LedgerMatch compares the ledger a checkpoint claims with the current one.
type LedgerMatch struct {
	Current  string `json:"current"`
	Expected string `json:"expected"`
	Match    bool   `json:"match"`
}

// CheckpointDiffOut is the answer to `checkpoint diff`.
type CheckpointDiffOut struct {
	ID         string          `json:"id"`
	At         string          `json:"at"`
	Summary    string          `json:"summary"`
	Action     string          `json:"action"`
	Changes    []OpChange      `json:"changes"`
	RestoreOps []model.WriteOp `json:"restoreOps"`
	Conflicts  []cpConflict    `json:"conflicts"`
	Restorable bool            `json:"restorable"`
	Ledger     LedgerMatch     `json:"ledger"`
}

// CheckpointApplyOut is the answer to `checkpoint restore --yes` / `apply`.
type CheckpointApplyOut struct {
	ApplyMark
	RestoredFrom string `json:"restoredFrom"`
	Checkpoint   string `json:"checkpoint"`
	LedgerHash   string `json:"ledgerHash"`
}

// ---------------------------------------------------------------- plan

// PlanListOut is the answer to `plan list`.
type PlanListOut struct {
	Plans []string `json:"plans"`
	Count int      `json:"count"`
}

// PlanCancelOut is the answer to `plan cancel`.
type PlanCancelOut struct {
	Cancelled string `json:"cancelled"`
	Removed   int    `json:"removed"`
}

// PlanPreview is the answer to a plan-producing command: the exact ops it would
// run, plus the details that command wants shown. With --dry-run the same
// struct carries the marker, so the preview and the plan never diverge.
type PlanPreview struct {
	Summary   string          `json:"summary"`
	Ops       []model.WriteOp `json:"ops"`
	From      string          `json:"from,omitempty"`
	To        string          `json:"to,omitempty"`
	Skill     string          `json:"skill,omitempty"`
	Tool      string          `json:"tool,omitempty"`
	PlanID    string          `json:"planId,omitempty"`
	Conflicts string          `json:"conflicts,omitempty"`
	DryRun    bool            `json:"dryRun,omitempty"`
}

// ---------------------------------------------------------------- recovery

// RecoveryStatusOut is the answer to `recover status`.
type RecoveryStatusOut struct {
	Pending       []PendingTxn `json:"pending"`
	Count         int          `json:"count"`
	Lock          *LockInfo    `json:"lock"`
	CorruptLines  int          `json:"corruptLines"`
	NeedsRecovery bool         `json:"needsRecovery"`
}

// RecoveryApplyOut is the answer to `recover plan --yes` / `recover apply`.
type RecoveryApplyOut struct {
	ApplyMark
	RecoveredTxn string `json:"recoveredTxn"`
	Checkpoint   string `json:"checkpoint"`
	Ops          int    `json:"ops"`
	Verified     bool   `json:"verified"`
}

// RecoveryKeepOut is the answer to `recover keep`.
type RecoveryKeepOut struct {
	KeptTxn     string `json:"keptTxn"`
	LockCleared bool   `json:"lockCleared"`
	Note        string `json:"note,omitempty"`
}

// ---------------------------------------------------------------- batch

// BatchConflict is one skill the batch had to refuse.
type BatchConflict struct {
	Skill string     `json:"skill"`
	Code  codes.Code `json:"code"`
	Msg   string     `json:"msg"`
}

// BatchItem is one sub-plan's outcome. Result is any because a batch of bind,
// unbind or remove steps legitimately produces three different shapes.
type BatchItem struct {
	Plan           string `json:"plan"`
	OK             bool   `json:"ok"`
	Error          string `json:"error,omitempty"`
	AlreadyApplied bool   `json:"alreadyApplied,omitempty"`
	Result         any    `json:"result,omitempty"`
}

// BatchApplyOut is the answer to `batch apply`.
type BatchApplyOut struct {
	Op        string          `json:"op"`
	Requested int             `json:"requested"`
	Executed  int             `json:"executed"`
	Failed    int             `json:"failed"`
	Conflicts []BatchConflict `json:"conflicts"`
	Results   []BatchItem     `json:"results"`
	Retryable *bool           `json:"retryable,omitempty"`
	Hint      string          `json:"hint,omitempty"`
}

// ---------------------------------------------------------------- repo move

// RepoMoveOut is the answer to `repo move --yes` / `repo apply`.
type RepoMoveOut struct {
	ApplyMark
	From            string `json:"from"`
	To              string `json:"to"`
	Checkpoint      string `json:"checkpoint"`
	Verified        bool   `json:"verified"`
	Projections     int    `json:"projections"`
	Bytes           string `json:"bytes"`
	ContentHash     string `json:"contentHash"`
	OldRepo         string `json:"oldRepo"`
	OldRepoRemoved  bool   `json:"oldRepoRemoved"`
	OldRepoArchived string `json:"oldRepoArchived"`
	Undo            string `json:"undo"`
}

// SkillUpstreamOut is the answer to `skill upstream`. Status is the machine
// state (up-to-date, upstream-changed, ref-mismatch, local-missing,
// unavailable); the rest is the evidence behind it.
type SkillUpstreamOut struct {
	ID            string `json:"id"`
	From          string `json:"from"`
	Ref           string `json:"ref"`
	LocalRef      string `json:"localRef"`
	RemoteRef     string `json:"remoteRef"`
	RefMismatch   bool   `json:"refMismatch"`
	LocalCommit   string `json:"localCommit"`
	RemoteCommit  string `json:"remoteCommit"`
	ImportCommit  string `json:"importCommit"`
	Status        string `json:"status"`
	LocalModified bool   `json:"localModified"`
	CurrentHash   string `json:"currentHash"`
	ImportHash    string `json:"importHash"`
	RemoteError   string `json:"remoteError"`
}
