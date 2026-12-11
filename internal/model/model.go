// Package model defines every on-disk structure shared by the core commands.
package model

import (
	"encoding/json"

	"skillm/internal/codes"
)

// Repo is .skillm/repo.json — repository identity that travels with the repo.
type Repo struct {
	Schema    int    `json:"schema"`
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
}

// Config is %LOCALAPPDATA%/skillm/config.json — machine-local settings.
type Config struct {
	Schema   int            `json:"schema"`
	RepoPath string         `json:"repoPath"`
	UI       map[string]any `json:"ui,omitempty"`
	Policy   Policy         `json:"policy"`
}

// Policy mirrors the "一份内容" rule: copy-based tools are rejected by default.
type Policy struct {
	ForbidCopy        bool `json:"forbidCopy"`
	AutoVerifyOnStart bool `json:"autoVerifyOnStart"`
}

// Meta is .skillm/meta.json — the single source of truth for skill metadata.
type Meta struct {
	Schema int                  `json:"schema"`
	Skills map[string]SkillMeta `json:"skills"`
	Groups []Group              `json:"groups"`
}

// SkillMeta is one skill's metadata. Group is a pointer so null is meaningful.
type SkillMeta struct {
	Group   *string  `json:"group"`
	Tags    []string `json:"tags"`
	Enabled bool     `json:"enabled"`
	Source  Source   `json:"source"`
	AddedAt string   `json:"addedAt"`
	// PausedTools remembers which tools projected this skill when it was
	// disabled. Disabling is a real stop (the junctions are removed), so the
	// intent to re-project has to live somewhere: meta keeps the intent while
	// ledger.json keeps only what actually exists on disk. Enable rebuilds
	// exactly these projections.
	PausedTools []string `json:"pausedTools,omitempty"`
}

// Source records where a skill came from (import / manual / git).
type Source struct {
	Type       string `json:"type"`
	From       string `json:"from,omitempty"`
	At         string `json:"at"`
	Commit     string `json:"commit,omitempty"`
	Ref        string `json:"ref,omitempty"`
	ImportHash string `json:"importHash,omitempty"`
}

// Group is a user-defined, single-valued classification axis.
type Group struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	Order int    `json:"order"`
}

// Ledger is %LOCALAPPDATA%/skillm/ledger.json — the only proof of ownership.
type Ledger struct {
	Schema  int     `json:"schema"`
	RepoID  string  `json:"repoId"`
	Entries []Entry `json:"entries"`
}

// Entry is one projected skill directory. Path is absolute and normalized.
type Entry struct {
	ID          string   `json:"id"`
	Skill       string   `json:"skill"`
	Tool        string   `json:"tool"`
	Path        string   `json:"path"`
	Kind        string   `json:"kind"`
	Target      string   `json:"target"`
	ContentHash string   `json:"contentHash"`
	Ignore      []string `json:"ignore,omitempty"`
	CreatedAt   string   `json:"createdAt"`
	Checkpoint  string   `json:"checkpoint"`
}

// Precheck is re-validated immediately before every op executes.
type Precheck struct {
	NotExists       bool   `json:"notExists,omitempty"`
	TargetNotExists bool   `json:"targetNotExists,omitempty"`
	IsJunction      bool   `json:"isJunction,omitempty"`
	Target          string `json:"target,omitempty"`
}

// BackupInfo points at the saved original when an op overwrites something.
type BackupInfo struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// WriteOp is the serializable unit of every write transaction.
type WriteOp struct {
	Op       string      `json:"op"`
	Path     string      `json:"path"`
	Target   string      `json:"target,omitempty"`
	Kind     string      `json:"kind,omitempty"`
	Content  string      `json:"content,omitempty"`
	Precheck Precheck    `json:"precheck"`
	Backup   *BackupInfo `json:"backup,omitempty"`
	Note     string      `json:"note,omitempty"`
	// Created is set by ExecuteTracked when a file.write created a new file.
	// It is runtime-only: rollback may delete such a file but must never
	// delete a file that existed before an unbacked write.
	Created bool `json:"-"`
}

// Checkpoint records forward ops and the post-commit ledger hash.
type Checkpoint struct {
	ID        string            `json:"id"`
	At        string            `json:"at"`
	Summary   string            `json:"summary"`
	Forward   []WriteOp         `json:"forward"`
	BackupDir string            `json:"backupDir,omitempty"`
	PostState PostState         `json:"postState"`
	Payload   map[string]string `json:"payload,omitempty"`
}

// PostState is used by restore to detect later operations or external drift.
type PostState struct {
	LedgerHash string `json:"ledgerHash"`
}

// Plan is persisted so apply and plan can run in separate processes.
type Plan struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	CreatedAt string    `json:"createdAt"`
	Summary   string    `json:"summary"`
	Ops       []WriteOp `json:"ops"`
	// Payload carries command-specific data (entry to append, checkpoint, etc.).
	Payload map[string]string `json:"payload,omitempty"`
}

// ConsumedPlan is the receipt kept after a successful apply. Re-applying the
// same plan returns this result instead of E_PLAN_STALE.
//
// Result holds whatever the command produced, which is a concrete typed struct
// at write time and a generic map after a restart: a receipt has to stay
// readable across builds, so the writer must not assume today's shape survives.
type ConsumedPlan struct {
	Plan     Plan            `json:"plan"`
	Result   json.RawMessage `json:"result,omitempty"`
	Warnings []Warning       `json:"warnings,omitempty"`
	At       string          `json:"at"`
}

// Result is the unified CLI response envelope. Data is the command's own typed
// result; it is `any` only because each command has its own shape, not because
// the shape is unknown at the point it is produced.
type Result struct {
	OK       bool       `json:"ok"`
	Data     any        `json:"data,omitempty"`
	Warnings []Warning  `json:"warnings,omitempty"`
	PlanID   string     `json:"planId,omitempty"`
	TaskID   string     `json:"taskId,omitempty"`
	Error    *ErrorInfo `json:"error,omitempty"`
}

// Warning is non-blocking; it never triggers a rollback.
type Warning struct {
	Code codes.Code `json:"code"`
	Msg  string     `json:"msg"`
}

// ErrorInfo is blocking and includes an actionable hint.
type ErrorInfo struct {
	Code codes.Code `json:"code"`
	Msg  string     `json:"msg"`
	Path string     `json:"path,omitempty"`
	Hint string     `json:"hint,omitempty"`
}
