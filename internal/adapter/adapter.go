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
	"sort"
	"strings"

	"skillm/internal/codes"
	"skillm/internal/frontmatter"
	"skillm/internal/util"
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
		if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok {
			return v
		}
		return m
	})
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
	Disable   Disable           `json:"disable"`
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
type Detect struct {
	Dirs    []string `json:"dirs"`
	Resolve string   `json:"resolve"`
	Marker  string   `json:"marker"`
}

// Link declares how a skill enters the tool directory. Atomic is a tri-state
// pointer: omitted defaults to true (safe), explicit false is rejected.
type Link struct {
	Preferred string   `json:"preferred"`
	Fallback  []string `json:"fallback"`
	EntryKind string   `json:"entryKind"`
	Atomic    *bool    `json:"atomic,omitempty"`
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

// Disable declares the MVP stop mechanism.
type Disable struct {
	Mode string `json:"mode"`
	Note string `json:"note,omitempty"`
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
	out := make([]Candidate, 0, len(a.Detect.Dirs))
	for _, raw := range a.Detect.Dirs {
		c := Candidate{Dir: raw}
		p, err := util.Abs(expandPath(raw))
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
		a.Link.Preferred = "junction"
	}
	if a.Link.EntryKind == "" {
		a.Link.EntryKind = "dir"
	}
	if a.Verify.ReadBack == nil {
		t := true
		a.Verify.ReadBack = &t
	}
	if a.Link.Atomic == nil {
		t := true
		a.Link.Atomic = &t
	}
	if a.Disable.Mode == "" {
		a.Disable.Mode = "unlink"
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

func validate(a *Adapter) error {
	normalize(a)
	if !idPattern.MatchString(a.ID) {
		return codes.Errorf(codes.AdapterInvalid, "id %q must match %s", a.ID, idPattern.String())
	}
	clean := make([]string, 0, len(a.Detect.Dirs))
	for _, d := range a.Detect.Dirs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "\r\n") {
			return codes.Errorf(codes.AdapterInvalid, "detect.dirs entry contains a newline")
		}
		if unsafeDetectDir(d) {
			return codes.Errorf(codes.AdapterInvalid, "detect.dirs points at a disallowed location: %s", d)
		}
		clean = append(clean, strings.ReplaceAll(d, "\\", "/"))
	}
	if len(clean) == 0 {
		return codes.Errorf(codes.AdapterInvalid, "detect.dirs is required (one skills directory per line)")
	}
	a.Detect.Dirs = clean
	if a.Link.Preferred != "junction" {
		return codes.Errorf(codes.UnsupportedTool, "%s only supports junction, got %q", a.ID, a.Link.Preferred)
	}
	// Copy is forbidden by policy, so a fallback list may only name junction;
	// atomic creation is mandatory to avoid half-created projections.
	for _, fb := range a.Link.Fallback {
		if fb != "junction" {
			return codes.Errorf(codes.UnsupportedTool, "%s fallback %q is not supported", a.ID, fb)
		}
	}
	if a.Link.Atomic != nil && !*a.Link.Atomic {
		return codes.Errorf(codes.AdapterInvalid, "%s must declare link.atomic=true", a.ID)
	}
	switch a.Disable.Mode {
	case "unlink":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s disable.mode %q is not supported", a.ID, a.Disable.Mode)
	}
	switch a.Detect.Resolve {
	case "realpath", "none":
	default:
		return codes.Errorf(codes.AdapterInvalid, "%s detect.resolve %q is not supported", a.ID, a.Detect.Resolve)
	}
	return nil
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
