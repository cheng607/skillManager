// Package store owns every on-disk state file and the global write lock.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
)

// Store is a handle to the machine-level state directory.
type Store struct {
	LocalDir       string
	ConfigPath     string
	LedgerPath     string
	PlansDir       string
	ConsumedDir    string
	CheckpointsDir string
	BackupsDir     string
	LogsDir        string
	LockPath       string
}

// Open creates the state layout if needed and returns a handle.
func Open() (*Store, error) {
	root, err := util.LocalDir()
	if err != nil {
		return nil, err
	}
	s := &Store{
		LocalDir:       root,
		ConfigPath:     filepath.Join(root, "config.json"),
		LedgerPath:     filepath.Join(root, "ledger.json"),
		PlansDir:       filepath.Join(root, "plans"),
		ConsumedDir:    filepath.Join(root, "plans", "consumed"),
		CheckpointsDir: filepath.Join(root, "checkpoints"),
		BackupsDir:     filepath.Join(root, "backups"),
		LogsDir:        filepath.Join(root, "logs"),
		LockPath:       filepath.Join(root, "lock"),
	}
	for _, d := range []string{root, s.PlansDir, s.ConsumedDir, s.CheckpointsDir, s.BackupsDir, s.LogsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// LoadConfig returns the saved config, or an in-memory default on first run.
// A read must not create files: the UI issues several doctor/read calls in
// parallel, and each one opening its own core process must not race to write
// config.json. The default becomes durable on the first real SaveConfig.
func (s *Store) LoadConfig() (*model.Config, error) {
	var c model.Config
	err := util.ReadJSON(s.ConfigPath, &c)
	if os.IsNotExist(err) {
		c = model.Config{
			Schema: 1,
			UI:     map[string]any{"view": "grid", "lastGroup": nil},
			Policy: model.Policy{ForbidCopy: true, AutoVerifyOnStart: true},
		}
		return &c, nil
	}
	if err != nil {
		return nil, err
	}
	if c.Policy.ForbidCopy == false && c.Schema == 0 {
		c.Policy.ForbidCopy = true
	}
	return &c, nil
}

// SaveConfig writes config atomically.
func (s *Store) SaveConfig(c *model.Config) error { return util.WriteJSONAtomic(s.ConfigPath, c) }

// LoadLedger returns an empty ledger on first run.
func (s *Store) LoadLedger() (*model.Ledger, error) {
	var l model.Ledger
	err := util.ReadJSON(s.LedgerPath, &l)
	if os.IsNotExist(err) {
		l = model.Ledger{Schema: 1, Entries: []model.Entry{}}
		return &l, nil
	}
	if err != nil {
		return nil, err
	}
	if l.Entries == nil {
		l.Entries = []model.Entry{}
	}
	return &l, nil
}

// SaveLedger writes ledger atomically.
func (s *Store) SaveLedger(l *model.Ledger) error { return util.WriteJSONAtomic(s.LedgerPath, l) }

// RepoPath resolves the configured repository and validates its identity file.
func (s *Store) RepoPath() (string, error) {
	c, err := s.LoadConfig()
	if err != nil {
		return "", err
	}
	if c.RepoPath == "" {
		return "", codes.Errorf(codes.RepoMissing, "repository is not configured; run repo init")
	}
	p, err := util.Abs(c.RepoPath)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(p, ".skillm", "repo.json")); err != nil {
		return "", codes.Errorf(codes.RepoMissing, "%s is not an initialized repository", p)
	}
	return p, nil
}

// LoadRepo loads .skillm/repo.json.
func (s *Store) LoadRepo(repoPath string) (*model.Repo, error) {
	var r model.Repo
	err := util.ReadJSON(filepath.Join(repoPath, ".skillm", "repo.json"), &r)
	if err != nil {
		return nil, codes.Errorf(codes.RepoMissing, "%w", err)
	}
	return &r, nil
}

// LoadMeta auto-heals missing meta.json with an empty structure.
func (s *Store) LoadMeta(repoPath string) (*model.Meta, error) {
	p := filepath.Join(repoPath, ".skillm", "meta.json")
	var m model.Meta
	err := util.ReadJSON(p, &m)
	if os.IsNotExist(err) {
		m = model.Meta{Schema: 1, Skills: map[string]model.SkillMeta{}, Groups: []model.Group{}}
		return &m, nil
	}
	if err != nil {
		return nil, err
	}
	if m.Skills == nil {
		m.Skills = map[string]model.SkillMeta{}
	}
	return &m, nil
}

// SaveMeta writes meta.json atomically.
func (s *Store) SaveMeta(repoPath string, m *model.Meta) error {
	return util.WriteJSONAtomic(filepath.Join(repoPath, ".skillm", "meta.json"), m)
}

// SavePlan persists a plan so a later process can apply exactly what was reviewed.
func (s *Store) SavePlan(p *model.Plan) error {
	return util.WriteJSONAtomic(filepath.Join(s.PlansDir, p.ID+".json"), p)
}

// LoadPlan loads a persisted plan.
// LoadPlan reads a live plan by id.
//
// A missing id is a usage error, not a stale plan: `apply` without `--plan`
// used to build the path plans/.json, fail on the OS error and surface the raw
// Windows message as E_PLAN_STALE (exit 3). Ids are also restricted to the
// stamp-shortid shape so "../../meta" cannot be read as a plan.
func (s *Store) LoadPlan(id string) (*model.Plan, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, codes.Errorf(codes.Usage, "--plan <id> is required (run the matching plan command first)")
	}
	if !validPlanID(id) {
		return nil, codes.Errorf(codes.Usage, "invalid plan id %q", id)
	}
	path := filepath.Join(s.PlansDir, id+".json")
	if _, err := os.Stat(path); err != nil {
		return nil, codes.Errorf(codes.PlanStale, "plan %s not found; run `skillm plan list`", id)
	}
	var p model.Plan
	if err := util.ReadJSON(path, &p); err != nil {
		return nil, codes.Errorf(codes.PlanStale, "plan %s cannot be read: %v", id, err)
	}
	return &p, nil
}

// validPlanID accepts the ids stamps produce (20261210T111500-ab12cd34) and
// rejects anything that could escape the plans directory.
func validPlanID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 96 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// LoadConsumedPlan returns the receipt of a successfully applied plan, if any.
// A receipt makes repeated apply idempotent instead of E_PLAN_STALE.
func (s *Store) LoadConsumedPlan(id string) (*model.ConsumedPlan, error) {
	var c model.ConsumedPlan
	if err := util.ReadJSON(filepath.Join(s.ConsumedDir, id+".json"), &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// ConsumePlan atomically records the apply result and retires the live plan.
// The receipt is written first so a crash between the two steps can still
// report "already applied" rather than losing the outcome.
//
// The result is a typed command result here and is stored as raw JSON: a
// receipt has to stay readable by a later build, so the store never assumes it
// knows the shape.
func (s *Store) ConsumePlan(id string, result any, warnings []model.Warning) error {
	planPath := filepath.Join(s.PlansDir, id+".json")
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return err
	}
	var p model.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	c := model.ConsumedPlan{Plan: p, Result: body, Warnings: warnings, At: util.Now()}
	if err := util.WriteJSONAtomic(filepath.Join(s.ConsumedDir, id+".json"), &c); err != nil {
		return err
	}
	return os.Remove(planPath)
}

// DropPlan removes a plan that will never be applied (preview cancelled).
func (s *Store) DropPlan(id string) error {
	return os.Remove(filepath.Join(s.PlansDir, id+".json"))
}

// SaveCheckpoint writes one checkpoint file.
func (s *Store) SaveCheckpoint(c *model.Checkpoint) error {
	return util.WriteJSONAtomic(filepath.Join(s.CheckpointsDir, c.ID+".json"), c)
}

// CheckpointPaths returns checkpoint ids, newest first.
func (s *Store) CheckpointPaths() ([]string, error) {
	entries, err := os.ReadDir(s.CheckpointsDir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sortDesc(ids)
	return ids, nil
}

// LoadCheckpoint loads a checkpoint by id.
func (s *Store) LoadCheckpoint(id string) (*model.Checkpoint, error) {
	var c model.Checkpoint
	err := util.ReadJSON(filepath.Join(s.CheckpointsDir, id+".json"), &c)
	if err != nil {
		return nil, codes.Errorf(codes.NotFound, "checkpoint %s not found", id)
	}
	return &c, nil
}

func sortDesc(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] > a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// Lock is a coarse global write mutex. Exclusion comes from an OS lock on the
// lock file; owner info lives in a separate JSON file because Windows denies
// reads of a locked file even from a second handle in the same process.
type Lock struct {
	store *Store
	held  *osLock
	pid   int
	at    time.Time
}

type lockFile struct {
	PID    int    `json:"pid"`
	At     string `json:"at"`
	Reason string `json:"reason"`
}

func (s *Store) lockMetaPath() string { return s.LockPath + ".json" }

// AcquireLock is atomic: the kernel grants the lock to exactly one process.
// A crashed process releases it automatically, so there is no stale-lock
// timeout and no read-then-write race to take over somebody else's lock.
func (s *Store) AcquireLock(reason string) (*Lock, error) {
	held, err := acquireOSLock(s.LockPath)
	if err != nil {
		if errors.Is(err, errOSLocked) {
			if owner := s.lockMetadata(); owner != nil {
				return nil, codes.Errorf(codes.Locked, "another skillm instance is writing (pid %d, since %s)", owner.PID, owner.At)
			}
			return nil, codes.Errorf(codes.Locked, "another skillm instance is writing")
		}
		return nil, err
	}
	now := time.Now()
	owner := lockFile{PID: os.Getpid(), At: now.Format(time.RFC3339), Reason: reason}
	if err := util.WriteJSONAtomic(s.lockMetaPath(), &owner); err != nil {
		_ = held.release()
		return nil, err
	}
	return &Lock{store: s, held: held, pid: os.Getpid(), at: now}, nil
}

// Release drops the owner info and releases the kernel lock. It never deletes
// the lock file: deleting it would let a second process lock a different inode.
func (l *Lock) Release() error {
	if l == nil || l.held == nil {
		return nil
	}
	_ = os.Remove(l.store.lockMetaPath())
	return l.held.release()
}

func (s *Store) lockMetadata() *lockFile {
	b, err := os.ReadFile(s.lockMetaPath())
	if err != nil || len(b) == 0 {
		return nil
	}
	var lf lockFile
	if json.Unmarshal(b, &lf) != nil {
		return nil
	}
	return &lf
}

// LockOwner returns the readable owner info (which may be stale after a crash).
func (s *Store) LockOwner() (pid int, at, reason string, ok bool) {
	lf := s.lockMetadata()
	if lf == nil {
		return 0, "", "", false
	}
	return lf.PID, lf.At, lf.Reason, true
}

// LockHeld reports whether another process currently owns the global lock.
func (s *Store) LockHeld() bool { return lockHeld(s.LockPath) }

// ClearLockMetadata removes owner info left by a crashed process. It is
// refused while the lock is actively held, so recovery cannot steal a lock.
func (s *Store) ClearLockMetadata() error {
	if err := clearOSLock(s.LockPath); err != nil {
		return err
	}
	if err := os.Remove(s.lockMetaPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// AppendLog writes one NDJSON audit line and reports the failure.
//
// The error is returned rather than swallowed because recovery rebuilds
// in-flight transactions from these very lines: a lost "txn.start" means a
// crash leaves no trace to recover from, so the caller must be able to abort
// before it touches the filesystem. Callers that only lose an audit record
// (events written after the write has committed) downgrade it to a warning.
func (s *Store) AppendLog(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal audit event: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(s.LogsDir, time.Now().Format("2006-01-02")+".log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	// Closing an append handle is where a buffered write actually surfaces its
	// error, so this one is checked too.
	return f.Close()
}
