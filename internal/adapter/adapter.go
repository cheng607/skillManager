// Package adapter loads schema-driven tool definitions. Adding a tool is data,
// not code: a built-in adapter lives in data/, a custom one in
// %LOCALAPPDATA%/skillm/adapters/<id>.json. A custom file wins over a built-in
// with the same id, so a wrong detection path can be fixed without a rebuild.
package adapter

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"skillm/internal/codes"
	"skillm/internal/frontmatter"
	"skillm/internal/util"
	"skillm/internal/wop"
)

//go:embed data/*.json
var files embed.FS

// idPattern keeps ids safe as file names and CLI arguments.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// winEnv matches Windows-style %VAR% references. os.ExpandEnv only knows the
// $VAR form, so adapter dirs written by hand as %LOCALAPPDATA%/... need this.
var winEnv = regexp.MustCompile(`%([^%]+)%`)

func expandPath(p string) string {
	p = os.ExpandEnv(p)
	return winEnv.ReplaceAllStringFunc(p, func(m string) string {
		name := m[1 : len(m)-1]
		if v, ok := os.LookupEnv(name); ok {
			return v
		}
		if v, ok := aliasEnv(name); ok {
			return v
		}
		return m
	})
}

// aliasEnv translates the Windows variable names that built-in adapters are
// written with into the macOS directory playing the same role.
//
// The point is not to guess a different layout — a tool that keeps skills in
// %USERPROFILE%/.claude/skills keeps them in ~/.claude/skills on a Mac, so the
// translation is only about the root. Names with no equivalent are left alone:
// %CODEX_HOME% and %PI_CODING_AGENT_DIR% are defined by the tool itself, and
// unresolvedEnv already reports that as "the variable is not set" instead of
// inventing a path.
func aliasEnv(name string) (string, bool) {
	if runtime.GOOS == "windows" {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	switch name {
	case "USERPROFILE":
		return home, true
	case "APPDATA", "LOCALAPPDATA":
		return filepath.Join(home, "Library", "Application Support"), true
	case "PROGRAMDATA", "ALLUSERSPROFILE":
		return "/Library/Application Support", true
	case "TEMP", "TMP":
		if dir := os.Getenv("TMPDIR"); dir != "" {
			return dir, true
		}
		return "/tmp", true
	}
	return "", false
}

// unresolvedEnv returns the name of the first %VAR% still standing after
// expansion, or "". A path that still contains one cannot be resolved on this
// machine, and the reason is the variable, not the directory.
func unresolvedEnv(p string) string {
	if m := winEnv.FindStringSubmatch(p); m != nil {
		return m[1]
	}
	return ""
}

// Adapter is the runtime form of an adapter JSON file.
type Adapter struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Version   int               `json:"version"`
	Detect    Detect            `json:"detect"`
	SkillsDir string            `json:"skillsDir"`
	Link      Link              `json:"link"`
	Skill     SkillSpec         `json:"skill"`
	Verify    Verify            `json:"verify"`
	Scan      Scan              `json:"scan"`
	Scope     Scope             `json:"scope"`
	Disable   Disable           `json:"disable"`
	Verified  Verified          `json:"verified"`
	Notes     map[string]string `json:"notes,omitempty"`
	// InUse is runtime-only: true when at least one child has the marker file.
	// An empty but existing skills dir is still detected (needed when taking
	// the last skill into the repo before its junction is created).
	InUse bool `json:"-"`
	// Source is runtime-only: "builtin" (embedded) or "custom" (user file).
	Source string `json:"-"`
	// Path is runtime-only: the JSON file a custom adapter was read from.
	Path string `json:"-"`
}

// Detect describes ordered candidate directories and the "in use" marker.
//
// Dirs are absolute (env templates allowed) and scanned in order; the first one
// that exists is where links are created. ProjectDirs are relative to a project
// root and SharedDirs are absolute directories the tool reads but does not own —
// both exist so an adapter can describe the real layout of a tool instead of
// being constrained to "one global skills dir".
type Detect struct {
	Dirs []string `json:"dirs"`
	// DirsDarwin replaces Dirs on macOS. It exists for adapters that ship one
	// file to both platforms but whose macOS layout is not the home-relative
	// twin of the Windows one — today that means a tool whose Windows dir is
	// under %APPDATA% while its macOS dir is a dot-directory (~/.cursor), which
	// no alias can derive. Built-ins that only use %USERPROFILE% need nothing
	// here: the alias table already turns it into $HOME.
	DirsDarwin  []string `json:"dirsDarwin,omitempty"`
	ProjectDirs []string `json:"projectDirs,omitempty"`
	SharedDirs  []string `json:"sharedDirs,omitempty"`
	Resolve     string   `json:"resolve"`
	Marker      string   `json:"marker"`
}

// Dirs returns the detection directories that apply to this platform, in
// probing order. Every caller must use it instead of reading Detect.Dirs: on
// macOS the two lists are not interchangeable.
func (a *Adapter) Dirs() []string {
	return dirsFor(runtime.GOOS, a.Detect.Dirs, a.Detect.DirsDarwin)
}

// dirsFor is the pure form, so the choice is testable on any host (the logic is
// trivial and the value is in it being the only place the choice is made).
func dirsFor(goos string, dirs, darwin []string) []string {
	if goos == "darwin" && len(darwin) > 0 {
		return darwin
	}
	return dirs
}

// Link declares how a skill enters the tool directory. Atomic is a tri-state
// pointer: omitted defaults to true (safe), explicit false is rejected.
//
// ManifestMustBeReal records a tool that follows directory links but skips a
// symlinked manifest — the link still works, the skill silently does not load,
// which is worth a precheck warning rather than a surprise.
type Link struct {
	Preferred          string   `json:"preferred"`
	Fallback           []string `json:"fallback"`
	EntryKind          string   `json:"entryKind"`
	ManifestMustBeReal bool     `json:"manifestMustBeReal,omitempty"`
	Atomic             *bool    `json:"atomic,omitempty"`
}

// Deployment modes. junction and symlink are one intent — a native directory
// link, zero copy — spelled with the name the running platform actually has;
// copy is for a tool that cannot follow a link at all (Codex skips a symlinked
// manifest). The schema accepts all three so an adapter can describe a tool
// honestly; which one executes is a separate question (see CopyOnly).
const (
	ModeJunction = "junction"
	ModeSymlink  = "symlink"
	ModeCopy     = "copy"
)

// NativeLinkMode rewrites a declared link mode to this platform's spelling, so
// Link.Preferred — and every ledger `kind` derived from it — says what will
// actually be on disk rather than what the adapter's author typed. Everything
// else (copy, or a future mode) passes through untouched.
func NativeLinkMode(m string) string {
	if m == ModeJunction || m == ModeSymlink {
		return wop.LinkKind()
	}
	return m
}

// CopyOnly reports whether this adapter wants copies instead of links. This
// version cannot execute that; callers say so with their own code rather than
// reporting the adapter as invalid, because the declaration is accurate.
func (a *Adapter) CopyOnly() bool { return a.Link.Preferred == ModeCopy }

// Scan declares how a tool walks its skills directory. MaxDepth is how many
// levels below the skills root the tool looks (1 = only direct children);
// NestedSkill says whether a SKILL.md found deeper is an independent skill
// ("independent", Codex) or just a resource inside one ("resource", the rest).
// DedupeKey is the identity the tool uses when two roots offer the same skill.
type Scan struct {
	MaxDepth    int    `json:"maxDepth,omitempty"`
	NestedSkill string `json:"nestedSkill,omitempty"`
	DedupeKey   string `json:"dedupeKey,omitempty"`
}

// Scope declares the precedence model: scopes earlier in the list win when two
// directories offer the same skill name. Most tools rank project over personal;
// Claude Code is the documented exception and says so in its own adapter.
type Scope struct {
	Precedence []string `json:"precedence,omitempty"`
}

// Verified separates two claims that used to be conflated: that skillm's own
// scan/link logic works against this directory (Adapter), and that the real
// tool loaded the result (Tool, a date or ""). An adapter may ship with only the
// first, but then the UI must not claim the tool really loads it.
type Verified struct {
	Adapter bool   `json:"adapter"`
	Tool    string `json:"tool,omitempty"`
	Note    string `json:"note,omitempty"`
}

// SkillSpec declares manifest and frontmatter expectations.
type SkillSpec struct {
	Manifest    string      `json:"manifest"`
	Frontmatter Frontmatter `json:"frontmatter"`
	Ignore      []string    `json:"ignore"`
}

// Frontmatter lists required/optional keys and the directory-name rule.
type Frontmatter struct {
	Required         []string `json:"required"`
	Optional         []string `json:"optional"`
	NameMustMatchDir bool     `json:"nameMustMatchDir"`
}

// Verify declares the read-back requirement after apply. ReadBack is a
// tri-state pointer so an omitted field defaults to true (safe) while an
// explicit false is honored.
type Verify struct {
	ReadBack                   *bool `json:"readBack"`
	RequireParsableFrontmatter bool  `json:"requireParsableFrontmatter"`
}

// Disable declares how a tool stops loading one skill. Mode is the mechanism,
// not a promise: "unlink" is removing the projection (always available),
// "config" is the tool's own switch and needs file/format/key to be actionable,
// "unsupported" is the honest answer for a tool with no per-skill switch.
//
// The executor does not implement "config" in this version (see README's
// 已知限制). 停用 is global by design — v0.3 removed per-tool on/off — so this
// field is read-only knowledge: 生效视图 uses it to explain why a skill is
// missing inside a tool, never as a switch the UI can flip.
type Disable struct {
	Mode   string `json:"mode"`
	File   string `json:"file,omitempty"`
	Format string `json:"format,omitempty"`
	Key    string `json:"key,omitempty"`
	Note   string `json:"note,omitempty"`
}

// UserDir is %LOCALAPPDATA%/skillm/adapters, where custom adapters live.
func UserDir() (string, error) {
	root, err := util.LocalDir()
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join(root, "adapters")), nil
}

func userFile(id string) (string, bool) {
	p, ok := UserPath(id)
	if !ok {
		return "", false
	}
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// UserPath is the target path of a custom adapter. It returns whether the
// state directory could be resolved; existence is checked separately.
func UserPath(id string) (string, bool) {
	dir, err := UserDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(filepath.FromSlash(dir), id+".json"), true
}

// Builtin returns a fresh copy of an embedded adapter by id.
func Builtin(id string) (*Adapter, error) {
	b, err := files.ReadFile("data/" + id + ".json")
	if err != nil {
		return nil, codes.Errorf(codes.UnsupportedTool, "no adapter named %s", id)
	}
	a, err := decode(b, id)
	if err != nil {
		return nil, err
	}
	a.Source = "builtin"
	return a, nil
}

// Load resolves an adapter id: a custom file first, then the embedded set.
func Load(id string) (*Adapter, error) {
	if p, ok := userFile(id); ok {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, codes.Errorf(codes.AdapterInvalid, "cannot read %s: %w", p, err)
		}
		a, err := decode(b, id)
		if err != nil {
			return nil, err
		}
		a.Source = "custom"
		a.Path = filepath.ToSlash(p)
		return a, nil
	}
	return Builtin(id)
}

// TombstonePath is where the removal marker of a built-in adapter lives.
// Built-ins are embedded in the binary and cannot be deleted, so removing one
// writes a marker that hides it from every listing until it is restored.
func TombstonePath(id string) (string, bool) {
	dir, err := UserDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(filepath.FromSlash(dir), id+".off"), true
}

// Hidden reports whether a built-in adapter is currently hidden by a marker.
func Hidden(id string) bool {
	p, ok := TombstonePath(id)
	if !ok {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// HiddenIDs returns every hidden built-in id, sorted, so the UI can offer a
// restore entry. A custom file with the same id always wins and is not hidden.
func HiddenIDs() []string {
	dir, err := UserDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(filepath.FromSlash(dir))
	if err != nil {
		return nil
	}
	out := make([]string, 0)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".off") {
			continue
		}
		id := strings.TrimSuffix(name, ".off")
		if !idPattern.MatchString(id) {
			continue
		}
		if HasCustom(id) || !BuiltinExists(id) {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// HasCustom reports whether a user-level adapter file exists for id.
func HasCustom(id string) bool {
	_, ok := userFile(id)
	return ok
}

// BuiltinExists reports whether an embedded adapter answers to id.
func BuiltinExists(id string) bool {
	_, err := files.ReadFile("data/" + id + ".json")
	return err == nil
}

// All returns every adapter id: custom first, then embedded, each group sorted
// so the UI order stays stable. A hidden built-in is omitted: hiding is how a
// shipped tool is removed without rebuilding the binary.
func All() []string {
	seen := map[string]bool{}
	var custom, builtin []string
	if dir, err := UserDir(); err == nil {
		if entries, err := os.ReadDir(filepath.FromSlash(dir)); err == nil {
			for _, e := range entries {
				name := e.Name()
				if !strings.HasSuffix(name, ".json") {
					continue
				}
				id := strings.TrimSuffix(name, ".json")
				if !idPattern.MatchString(id) || seen[id] {
					continue
				}
				seen[id] = true
				custom = append(custom, id)
			}
		}
	}
	if entries, err := files.ReadDir("data"); err == nil {
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			id := strings.TrimSuffix(e.Name(), ".json")
			if seen[id] {
				continue
			}
			seen[id] = true
			if Hidden(id) {
				continue
			}
			builtin = append(builtin, id)
		}
	}
	sort.Strings(custom)
	sort.Strings(builtin)
	return append(custom, builtin...)
}

// Parse decodes and validates a user-supplied adapter JSON payload.
func Parse(b []byte) (*Adapter, error) {
	var probe struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return nil, codes.Errorf(codes.AdapterInvalid, "invalid JSON: %w", err)
	}
	if strings.TrimSpace(probe.ID) == "" {
		return nil, codes.Errorf(codes.AdapterInvalid, "id is required")
	}
	return decode(b, probe.ID)
}

// Save writes a validated adapter to the user directory. Built-in ids may be
// shadowed on purpose, so a stale path can be corrected without a rebuild.
func Save(a *Adapter) (string, error) {
	if err := validate(a); err != nil {
		return "", err
	}
	dir, err := UserDir()
	if err != nil {
		return "", err
	}
	fsDir := filepath.FromSlash(dir)
	if err := os.MkdirAll(fsDir, 0o755); err != nil {
		return "", codes.Errorf(codes.AdapterInvalid, "cannot create %s: %w", dir, err)
	}
	p := filepath.Join(fsDir, a.ID+".json")
	if err := util.WriteJSONAtomic(p, a); err != nil {
		return "", err
	}
	return filepath.ToSlash(p), nil
}

// Candidate is one detection path with its diagnosis.
type Candidate struct {
	Dir      string `json:"dir"`
	Resolved string `json:"resolved,omitempty"`
	Exists   bool   `json:"exists"`
	Marker   bool   `json:"marker"`
	Error    string `json:"error,omitempty"`
}

// Candidates reports why each detection path did or did not match.
func (a *Adapter) Candidates() []Candidate {
	return a.diagnose(a.Dirs())
}

// SharedCandidates diagnoses the directories this tool reads but does not own.
// They are never where a projection is created; they exist to predict the
// coupling "linking here also feeds three other tools".
func (a *Adapter) SharedCandidates() []Candidate {
	return a.diagnose(a.Detect.SharedDirs)
}

func (a *Adapter) diagnose(raws []string) []Candidate {
	out := make([]Candidate, 0, len(raws))
	for _, raw := range raws {
		c := Candidate{Dir: raw}
		expanded := expandPath(raw)
		// An unresolved %VAR% means the tool's home is not configured here. That
		// is a different fix from "the directory is missing", and reporting it as
		// missing sends the user hunting in the wrong place.
		if v := unresolvedEnv(expanded); v != "" {
			c.Error = "环境变量未设置: " + v
			out = append(out, c)
			continue
		}
		p, err := util.Abs(expanded)
		if err != nil {
			c.Error = err.Error()
			out = append(out, c)
			continue
		}
		r := p
		// Canonical follows junctions and expands 8.3 short names in one call, so
		// the diagnostic shows the directory the tool actually reads. When part of
		// the path is missing — a dangling link, a deleted tail — RealPath still
		// reports where it pointed, which is the answer the user needs.
		if a.Detect.Resolve == "realpath" {
			s, ok := util.Canonical(p)
			if !ok {
				s, _ = util.RealPath(p)
			}
			r = s
		}
		c.Resolved = r
		fi, err := os.Stat(r)
		if err != nil {
			// A denied directory is not a missing one: the fix is different.
			if os.IsNotExist(err) {
				c.Error = "目录不存在"
			} else {
				c.Error = "无法访问: " + err.Error()
			}
			out = append(out, c)
			continue
		}
		if !fi.IsDir() {
			c.Error = "不是目录"
			out = append(out, c)
			continue
		}
		c.Exists = true
		if entries, err := os.ReadDir(r); err == nil {
			for _, en := range entries {
				// A junction child may report an irregular DirEntry.Type(), so
				// test the marker path directly instead of trusting IsDir().
				if _, e2 := os.Stat(filepath.Join(r, en.Name(), a.Detect.Marker)); e2 == nil {
					c.Marker = true
					break
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// Probe walks detect.dirs in order and takes the first existing directory. An
// empty dir still counts as detected; InUse reports whether a marker child is
// present.
func (a *Adapter) Probe() error {
	for _, c := range a.Candidates() {
		if !c.Exists {
			continue
		}
		a.SkillsDir = c.Resolved
		a.InUse = c.Marker
		return nil
	}
	return codes.Errorf(codes.ToolNotDetected, "%s skills directory not found", a.ID)
}

func decode(b []byte, want string) (*Adapter, error) {
	var a Adapter
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, codes.Errorf(codes.AdapterInvalid, "invalid adapter %s: %w", want, err)
	}
	if a.ID == "" {
		a.ID = want
	}
	if err := validate(&a); err != nil {
		return nil, err
	}
	return &a, nil
}

// normalize fills the defaults that keep the schema small for new adapters.
func normalize(a *Adapter) {
	a.ID = strings.ToLower(strings.TrimSpace(a.ID))
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		a.Name = a.ID
	}
	if a.Version == 0 {
		a.Version = 1
	}
	if a.Detect.Resolve == "" {
		a.Detect.Resolve = "realpath"
	}
	if a.Detect.Marker == "" {
		a.Detect.Marker = "SKILL.md"
	}
	if a.Skill.Manifest == "" {
		a.Skill.Manifest = a.Detect.Marker
	}
	if a.Link.Preferred == "" {
		a.Link.Preferred = wop.LinkKind()
	}
	// Normalize before validate judges it: a built-in adapter is written once,
	// in Windows spelling, and must read as symlink on a Mac. Doing it here
	// means every reader (engine, UI, ledger) sees the platform fact and no
	// caller has to remember the mapping.
	a.Link.Preferred = NativeLinkMode(a.Link.Preferred)
	for i, fb := range a.Link.Fallback {
		a.Link.Fallback[i] = NativeLinkMode(fb)
	}
	if a.Link.EntryKind == "" {
		a.Link.EntryKind = "dir"
	}
	if a.Scan.MaxDepth == 0 {
		a.Scan.MaxDepth = 1
	}
	if a.Scan.NestedSkill == "" {
		a.Scan.NestedSkill = "resource"
	}
	if a.Scan.DedupeKey == "" {
		a.Scan.DedupeKey = "path"
	}
	// Default precedence matches the majority of the tools in the matrix: a
	// project skill beats a personal one with the same name. Claude Code inverts
	// this deliberately, so the default must be declared, not assumed.
	if len(a.Scope.Precedence) == 0 {
		a.Scope.Precedence = []string{"enterprise", "project", "user"}
	}
	if a.Disable.Mode == "" {
		a.Disable.Mode = "unlink"
	}
	if a.Verify.ReadBack == nil {
		t := true
		a.Verify.ReadBack = &t
	}
	if a.Link.Atomic == nil {
		t := true
		a.Link.Atomic = &t
	}
	if len(a.Skill.Ignore) == 0 {
		a.Skill.Ignore = []string{"BUILD_INFO.json", ".DS_Store", "Thumbs.db"}
	}
	a.SkillsDir = ""
	a.InUse = false
}

// unsafeDetectDir rejects detection paths that would let a crafted adapter
// place junctions in system or state locations. The repo skills directory is
// always the junction *target*; detect.dirs is where links are *created*, so
// an unchecked value is a real write primitive.
func unsafeDetectDir(raw string) bool {
	p, err := util.Abs(expandPath(raw))
	if err != nil {
		return true
	}
	norm := util.Norm(p)
	// A bare drive root, UNC share or filesystem root is never a skills dir.
	if norm == "" || norm == "/" || strings.HasPrefix(norm, "//") || strings.Count(norm, "/") <= 1 {
		return true
	}
	lower := strings.ToLower(norm)
	// Ban only the first path segment (system locations). Substring matching
	// would reject legitimate user-level skills dirs under AppData, which the
	// built-in adapters rely on.
	if m := regexp.MustCompile(`^[a-z]:/([^/]+)`).FindStringSubmatch(lower); m != nil {
		top := m[1]
		for _, sys := range []string{
			"windows", "program files", "program files (x86)",
			"programdata", "system32", "$recycle.bin",
		} {
			if top == sys {
				return true
			}
		}
	} else if strings.HasPrefix(norm, "/") {
		// macOS has no drive letter, but the same rule applies: an adapter must
		// never create links in an OS-owned directory. /private is deliberately
		// absent: TMPDIR and t.TempDir() live under /private/var on a Mac.
		top := strings.Split(strings.TrimPrefix(norm, "/"), "/")[0]
		for _, sys := range []string{
			"system", "library", "applications", "usr", "bin", "sbin", "opt", "dev",
		} {
			if top == sys {
				return true
			}
		}
	}
	// Never let an adapter write into skillm's own state.
	if root, err := util.LocalDir(); err == nil {
		state := util.Norm(root) + "/"
		if strings.HasPrefix(lower, state) {
			return true
		}
	}
	return false
}

// cleanDirs trims, checks and normalizes one detection-path list. field is the
// schema key ("detect.dirs" / "detect.dirsDarwin") so the error names the line
// the user actually wrote — with two lists, a generic message would be a guess.
func cleanDirs(field string, dirs []string) ([]string, error) {
	clean := make([]string, 0, len(dirs))
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "\r\n") {
			return nil, codes.Errorf(codes.AdapterInvalid, "%s entry contains a newline", field)
		}
		// With an unresolved variable there is no value to judge, so only the
		// checks that do not need it still apply: no absolute tail, no "..".
		if v := unresolvedEnv(expandPath(d)); v != "" {
			dir := strings.ReplaceAll(d, "\\", "/")
			if !validProjectDir(strings.ReplaceAll(dir, "%"+v+"%", "x")) {
				return nil, codes.Errorf(codes.AdapterInvalid, "%s must not climb out of its root: %s", field, d)
			}
			clean = append(clean, dir)
			continue
		}
		if unsafeDetectDir(d) {
			return nil, codes.Errorf(codes.AdapterInvalid, "%s points at a disallowed location: %s", field, d)
		}
		clean = append(clean, strings.ReplaceAll(d, "\\", "/"))
	}
	return clean, nil
}

func validate(a *Adapter) error {
	normalize(a)
	if !idPattern.MatchString(a.ID) {
		return codes.Errorf(codes.AdapterInvalid, "id %q must match %s", a.ID, idPattern.String())
	}
	clean, err := cleanDirs("detect.dirs", a.Detect.Dirs)
	if err != nil {
		return err
	}
	if len(clean) == 0 {
		return codes.Errorf(codes.AdapterInvalid, "detect.dirs is required (one skills directory per line)")
	}
	a.Detect.Dirs = clean
	// dirsDarwin is optional, but when present it must pass the same structural
	// rules: a path that climbs out of its root is a bad path on either system,
	// and validating it only on a Mac would let a broken file ship unnoticed.
	if len(a.Detect.DirsDarwin) > 0 {
		darwin, err := cleanDirs("detect.dirsDarwin", a.Detect.DirsDarwin)
		if err != nil {
			return err
		}
		if len(darwin) == 0 {
			return codes.Errorf(codes.AdapterInvalid, "detect.dirsDarwin is present but empty; drop the key instead")
		}
		a.Detect.DirsDarwin = darwin
	}
	// A declared deployment mode is not the same as an implemented one: copy is
	// accepted by the schema so real adapters can describe the tool accurately
	// (Codex skips a symlinked manifest), and execution refuses it with its own
	// message instead of pretending the adapter is invalid.
	if !linkModeOK(a.Link.Preferred) {
		return codes.Errorf(codes.AdapterInvalid, "%s link.preferred %q must be junction, symlink or copy", a.ID, a.Link.Preferred)
	}
	for _, fb := range a.Link.Fallback {
		if !linkModeOK(fb) {
			return codes.Errorf(codes.AdapterInvalid, "%s link.fallback %q must be junction, symlink or copy", a.ID, fb)
		}
	}
	if a.Link.Atomic != nil && !*a.Link.Atomic {
		return codes.Errorf(codes.AdapterInvalid, "%s must declare link.atomic=true", a.ID)
	}
	switch a.Detect.Resolve {
	case "realpath", "none":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s detect.resolve %q is not supported", a.ID, a.Detect.Resolve)
	}

	// Project dirs are patterns relative to a project root. An absolute path or
	// a ".." segment would let an adapter escape that root, so both are refused
	// rather than silently normalised.
	pdirs := make([]string, 0, len(a.Detect.ProjectDirs))
	for _, d := range a.Detect.ProjectDirs {
		d = strings.ReplaceAll(strings.TrimSpace(d), "\\", "/")
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "\r\n") {
			return codes.Errorf(codes.AdapterInvalid, "detect.projectDirs entry contains a newline")
		}
		if !validProjectDir(d) {
			return codes.Errorf(codes.AdapterInvalid,
				"detect.projectDirs must be relative and stay inside the project root: %s", d)
		}
		pdirs = append(pdirs, d)
	}
	a.Detect.ProjectDirs = pdirs

	sdirs := make([]string, 0, len(a.Detect.SharedDirs))
	for _, d := range a.Detect.SharedDirs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		// A value containing an env template is checked after expansion, which
		// unsafeDetectDir already does; a literal one is checked here so the
		// error names the field instead of failing later during probing.
		if !strings.Contains(d, "%") && unsafeDetectDir(d) {
			return codes.Errorf(codes.AdapterInvalid, "detect.sharedDirs points at a disallowed location: %s", d)
		}
		sdirs = append(sdirs, strings.ReplaceAll(d, "\\", "/"))
	}
	a.Detect.SharedDirs = sdirs

	if a.Scan.MaxDepth < 1 || a.Scan.MaxDepth > 8 {
		return codes.Errorf(codes.AdapterInvalid, "%s scan.maxDepth %d must be between 1 and 8", a.ID, a.Scan.MaxDepth)
	}
	switch a.Scan.NestedSkill {
	case "independent", "resource":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s scan.nestedSkill %q must be independent or resource", a.ID, a.Scan.NestedSkill)
	}
	switch a.Scan.DedupeKey {
	case "path", "name":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s scan.dedupeKey %q must be path or name", a.ID, a.Scan.DedupeKey)
	}

	seenScope := map[string]bool{}
	scopes := make([]string, 0, len(a.Scope.Precedence))
	for _, s := range a.Scope.Precedence {
		s = strings.ToLower(strings.TrimSpace(s))
		switch s {
		case "enterprise", "user", "project":
		default:
			return codes.Errorf(codes.AdapterInvalid,
				"%s scope.precedence entry %q must be enterprise, user or project", a.ID, s)
		}
		if seenScope[s] {
			return codes.Errorf(codes.AdapterInvalid, "%s scope.precedence repeats %q", a.ID, s)
		}
		seenScope[s] = true
		scopes = append(scopes, s)
	}
	a.Scope.Precedence = scopes

	switch a.Disable.Mode {
	case "unlink":
	case "config":
		// Without a target the mode is a promise nobody can keep, so the three
		// fields that make it actionable are required together.
		if a.Disable.File == "" || a.Disable.Format == "" || a.Disable.Key == "" {
			return codes.Errorf(codes.AdapterInvalid,
				"%s disable.mode=config needs disable.file, disable.format and disable.key", a.ID)
		}
		switch a.Disable.Format {
		case "toml", "json":
		default:
			return codes.Errorf(codes.AdapterInvalid, "%s disable.format %q must be toml or json", a.ID, a.Disable.Format)
		}
	case "unsupported":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s disable.mode %q must be unlink, config or unsupported", a.ID, a.Disable.Mode)
	}
	// Verified.tool is a date or empty. A free-form string would let an adapter
	// claim "tested" without saying when, which is the thing worth checking.
	if v := a.Verified.Tool; v != "" {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return codes.Errorf(codes.AdapterInvalid, "%s verified.tool %q must be a YYYY-MM-DD date", a.ID, v)
		}
	}
	return nil
}

// linkModeOK reports whether a deployment mode is part of the declared schema.
// Both link spellings are accepted on every platform: normalize has already
// rewritten them to this platform's name, so a surviving junction-vs-symlink
// mismatch means the author used the other platform's word, not a typo worth
// rejecting.
func linkModeOK(m string) bool {
	return m == ModeJunction || m == ModeSymlink || m == ModeCopy
}

// validProjectDir accepts only a relative path that cannot climb out of the
// project root: no drive letter, no UNC prefix, no "..", no leading slash.
func validProjectDir(d string) bool {
	if strings.HasPrefix(d, "/") || strings.HasPrefix(d, "%") {
		return false
	}
	if len(d) > 1 && d[1] == ':' {
		return false
	}
	for _, seg := range strings.Split(d, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// VerifyReadBack reports whether this adapter requires a content read-back
// after linking. It defaults to true when the field is absent for safety.
func (a *Adapter) VerifyReadBack() bool {
	if a.Verify.ReadBack == nil {
		return true // safe default; normalize also fills this in
	}
	return *a.Verify.ReadBack
}

// CheckFrontmatter applies the adapter's parsability and name-match rules to
// a skill directory, returning blocking errors (not just advisory warnings).
func (a *Adapter) CheckFrontmatter(skillDir, skillName string) error {
	if !a.Verify.RequireParsableFrontmatter && !a.Skill.Frontmatter.NameMustMatchDir {
		return nil
	}
	doc, err := frontmatter.ParseFile(filepath.Join(skillDir, a.Skill.Manifest))
	if err != nil {
		return codes.Errorf(codes.Frontmatter, "%s/%s: %v", skillName, a.Skill.Manifest, err)
	}
	if a.Skill.Frontmatter.NameMustMatchDir {
		name := strings.TrimSpace(doc.Flat["name"])
		if name != skillName {
			return codes.Errorf(codes.Frontmatter, "frontmatter name %q must match directory %q", name, skillName)
		}
	}
	return nil
}
