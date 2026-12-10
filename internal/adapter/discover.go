package adapter

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"skillm/internal/util"
)

// KnownTool is a tool we can name in advance and whose skills directory has a
// predictable location. Catalog entries are only *candidates*: a tool is shown
// in discovery only when one of its directories actually exists on this machine.
type KnownTool struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Dirs []string `json:"dirs"`
}

// Catalog lists common agentic tools that keep a skills/ directory. Paths use
// %VAR% so they expand on any machine. A tool's own environment override comes
// first: users who moved the install off C: (CODEX_HOME, PI_CODING_AGENT_DIR,
// CLAUDE_CONFIG_DIR) keep their skills there, not under the default dot-dir.
// The heuristic scan below is the safety net for tools missing here.
var Catalog = []KnownTool{
	{ID: "claude-code", Name: "Claude Code", Dirs: []string{"%CLAUDE_CONFIG_DIR%/skills", "%USERPROFILE%/.claude/skills"}},
	{ID: "codex", Name: "Codex CLI", Dirs: []string{"%CODEX_HOME%/skills", "%USERPROFILE%/.codex/skills"}},
	{ID: "pi", Name: "Pi", Dirs: []string{"%PI_CODING_AGENT_DIR%/skills", "%USERPROFILE%/.pi/agent/skills", "%USERPROFILE%/.pi/skills"}},
	{ID: "cursor", Name: "Cursor", Dirs: []string{"%USERPROFILE%/.cursor/skills", "%USERPROFILE%/.cursor/skills-cursor", "%APPDATA%/Cursor/skills"}},
	{ID: "windsurf", Name: "Windsurf", Dirs: []string{"%USERPROFILE%/.codeium/windsurf/skills", "%USERPROFILE%/.windsurf/skills"}},
	{ID: "gemini-cli", Name: "Gemini CLI", Dirs: []string{"%USERPROFILE%/.gemini/skills"}},
	{ID: "qwen-code", Name: "Qwen Code", Dirs: []string{"%USERPROFILE%/.qwen/skills"}},
	{ID: "opencode", Name: "opencode", Dirs: []string{"%USERPROFILE%/.config/opencode/skills", "%USERPROFILE%/.opencode/skills"}},
	{ID: "amp", Name: "Amp", Dirs: []string{"%USERPROFILE%/.config/amp/skills"}},
	{ID: "goose", Name: "Goose", Dirs: []string{"%USERPROFILE%/.config/goose/skills"}},
	{ID: "crush", Name: "Crush", Dirs: []string{"%USERPROFILE%/.config/crush/skills"}},
	{ID: "roo-code", Name: "Roo Code", Dirs: []string{"%USERPROFILE%/.roo/skills"}},
	{ID: "kilo-code", Name: "Kilo Code", Dirs: []string{"%USERPROFILE%/.kilocode/skills"}},
	{ID: "trae", Name: "Trae", Dirs: []string{
		"%USERPROFILE%/.trae/skills", "%USERPROFILE%/.trae/builtin/global/skills",
		"%USERPROFILE%/.trae-cn/skills", "%USERPROFILE%/.trae-cn/builtin/global/skills",
	}},
	{ID: "qoder", Name: "Qoder", Dirs: []string{"%USERPROFILE%/.qoder/skills"}},
	{ID: "codebuddy", Name: "CodeBuddy", Dirs: []string{"%USERPROFILE%/.codebuddy/skills"}},
	{ID: "continue", Name: "Continue", Dirs: []string{"%USERPROFILE%/.continue/skills"}},
	{ID: "copilot", Name: "GitHub Copilot", Dirs: []string{"%USERPROFILE%/.copilot/skills"}},
	{ID: "zed", Name: "Zed", Dirs: []string{"%USERPROFILE%/.config/zed/skills"}},
	{ID: "factory", Name: "Factory Droid", Dirs: []string{"%USERPROFILE%/.factory/skills"}},
	{ID: "openhands", Name: "OpenHands", Dirs: []string{"%USERPROFILE%/.openhands/skills"}},
}

// CatalogForUI returns the catalog with candidates whose environment variable is
// undefined removed, so a form prefill never writes a literal "%CODEX_HOME%".
func CatalogForUI() []KnownTool {
	out := make([]KnownTool, 0, len(Catalog))
	for _, k := range Catalog {
		dirs := make([]string, 0, len(k.Dirs))
		for _, tpl := range k.Dirs {
			if _, ok := tmplPath(tpl); ok {
				dirs = append(dirs, tpl)
			}
		}
		if len(dirs) == 0 {
			continue
		}
		k.Dirs = dirs
		out = append(out, k)
	}
	return out
}

// Discovery is one tool found on this machine, already joined with the adapter
// that points at it. The join happens here rather than in the engine, so that
// "are these the same directory" has exactly one implementation.
type Discovery struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Dirs       []string `json:"dirs"` // templates for catalog hits, absolute for scanned hits
	ActiveDir  string   `json:"activeDir"`
	SkillCount int      `json:"skillCount"`
	Known      bool     `json:"known"`
	Source     string   `json:"source"` // catalog | scan | adapter

	// Adapter fields are filled in when an existing adapter covers this dir.
	AdapterID     string `json:"adapterId,omitempty"`
	AdapterSource string `json:"adapterSource,omitempty"`
	AdapterPath   string `json:"adapterPath,omitempty"`
	SkillsDir     string `json:"skillsDir,omitempty"`
	Configured    bool   `json:"configured"`
	// MatchedBy explains the join: "path" or "fileid". Empty when nothing matched.
	MatchedBy string `json:"matchedBy,omitempty"`
	// Conflict marks a directory that carries a known tool's name but is not the
	// directory its adapter uses. It stays connectable as a separate tool instead
	// of being silently merged into the existing one.
	Conflict bool `json:"conflict,omitempty"`
}

// skipDir keeps the heuristic scan away from caches, editor extensions and
// huge trees. "extensions"/"builtin" matter most: editor plugins ship their own
// skills folder, which is not a tool the user connects.
var skipDir = map[string]bool{
	"node_modules": true, ".git": true, "Cache": true, "cache": true,
	"Code Cache": true, "GPUCache": true, "Temp": true, "temp": true, "tmp": true,
	"Logs": true, "logs": true, "Crashpad": true, "Service Worker": true,
	"Packages": true, "Docker": true, "Microsoft": true, "Google": true,
	"extensions": true, "builtin": true, "dist": true, "vendor": true,
	"resources": true, "out": true, "lib": true, "CachedData": true,
}

// genericDir names carry no tool identity: "agent/skills" is Pi, "home/skills"
// is Codex. idFromDir walks past them to find the directory that names the tool.
var genericDir = map[string]bool{
	"agent": true, "agents": true, "global": true, "data": true, "config": true,
	"home": true, "user": true, "app": true, "bin": true, "current": true,
	"skills": true, "builtin": true, "dist": true, "core": true,
}

const scanBudget = 6000

// DiscoverAll returns every tool worth listing: the ones found on disk, plus
// adapters whose directory sits outside the scan roots. Rows are deduplicated
// by physical directory, so a tool reached through a junction appears once.
func DiscoverAll(ix *Index) []Discovery {
	out, covered := discover(ix)
	out = append(out, ix.Missing(covered)...)
	sortDiscoveries(out)
	return out
}

// Discover returns only what was found on disk. Kept for tests and for callers
// that do not want the configured-but-elsewhere rows.
func Discover(ix *Index) []Discovery {
	out, _ := discover(ix)
	sortDiscoveries(out)
	return out
}

func discover(ix *Index) ([]Discovery, map[string]bool) {
	var out []Discovery
	byDir := map[string]int{}     // normalized real path → row
	byAdapter := map[string]int{} // adapter id → row
	covered := map[string]bool{}

	add := func(d Discovery) int {
		key := util.Norm(d.ActiveDir)
		if i, ok := byDir[key]; ok {
			out[i].Dirs = mergeDirs(out[i].Dirs, d.Dirs)
			return i
		}
		byDir[key] = len(out)
		if d.Configured && d.AdapterID != "" {
			if _, ok := byAdapter[d.AdapterID]; !ok {
				byAdapter[d.AdapterID] = len(out)
			}
			covered[d.AdapterID] = true
		}
		out = append(out, d)
		return len(out) - 1
	}

	// 1. Known tools: report only the ones that exist here.
	for _, k := range Catalog {
		dirs := make([]string, 0, len(k.Dirs))
		active := ""
		for _, tpl := range k.Dirs {
			p, ok := tmplPath(tpl)
			if !ok {
				continue
			}
			dirs = append(dirs, tpl)
			if active == "" && util.IsDirFollow(p) {
				// Report the real target: a tool reached through a junction
				// (Pi's ~/.pi) should show where its skills actually live.
				active = util.RealDir(p)
			}
		}
		if active == "" {
			continue
		}
		d := Discovery{ID: k.ID, Name: k.Name, Dirs: dirs, ActiveDir: active,
			SkillCount: CountSkills(active), Known: true, Source: "catalog"}
		if a, how := ix.Lookup(active); a != nil {
			d.ID, d.Name = a.ID, a.Name
			d.AdapterID, d.AdapterSource, d.AdapterPath = a.ID, a.Source, a.Path
			d.SkillsDir, d.Configured, d.MatchedBy = a.SkillsDir, true, how
		}
		row := add(d)
		// The other candidates that exist are the same tool, not extra tools: a
		// tool can ship two skills dirs (Pi has D:\pi-agent\skills and
		// ~/.pi/agent/skills). Claim them for this row so the scan does not
		// report a second copy as a separate tool.
		for _, tpl := range dirs {
			p, ok := tmplPath(tpl)
			if !ok || !util.IsDirFollow(p) {
				continue
			}
			key := util.Norm(util.RealDir(p))
			if _, taken := byDir[key]; !taken {
				byDir[key] = row
			}
		}
	}

	// 2. Heuristic scan: any dot-directory under HOME, plus APPDATA/LOCALAPPDATA.
	// Links and junctions are followed (Pi keeps ~/.pi → D:\pi\.pi), with a
	// resolved-path guard so a cycle cannot re-walk the same tree.
	budget := scanBudget
	seen := map[string]bool{}
	var hits []string
	if home := os.Getenv("USERPROFILE"); home != "" {
		scanHome(home, &budget, seen, &hits)
	}
	for _, root := range []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
		if root != "" {
			scanAppData(root, &budget, seen, &hits)
		}
	}

	used := map[string]bool{}
	for _, k := range Catalog {
		used[k.ID] = true
	}
	for _, id := range ix.All() {
		used[id] = true
	}

	for _, p := range hits {
		key := util.Norm(p)
		if _, dup := byDir[key]; dup {
			continue
		}
		if a, how := ix.Lookup(p); a != nil {
			// The adapter already claims this directory: keep one row for it. If
			// it is not on screen yet (found through a candidate that is not the
			// active one) show it as connected.
			if _, parked := byAdapter[a.ID]; parked {
				continue
			}
			add(Discovery{
				ID: a.ID, Name: a.Name, Dirs: []string{p}, ActiveDir: p,
				SkillCount: CountSkills(p), Source: "scan", Known: false,
				AdapterID: a.ID, AdapterSource: a.Source, AdapterPath: a.Path,
				SkillsDir: a.SkillsDir, Configured: true, MatchedBy: how,
			})
			continue
		}

		base := idFromDir(p)
		name := prettyName(base)
		if k, ok := catalogByID(base); ok {
			name = k.Name
		}
		d := Discovery{ID: uniqueID(base, used), Name: name, Dirs: []string{p},
			ActiveDir: p, SkillCount: CountSkills(p), Source: "scan"}
		used[d.ID] = true
		// Same name, different physical directory: a second copy of the tool.
		// Keep it connectable, but flag it so the UI can say so.
		if a, ok := ix.ByID(base); ok && !util.SameDir(a.SkillsDir, p) {
			d.Conflict = true
		}
		add(d)
	}

	return out, covered
}

func sortDiscoveries(out []Discovery) {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SkillCount != out[j].SkillCount {
			return out[i].SkillCount > out[j].SkillCount
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
}

// mergeDirs appends the entries of extra that are not already listed.
func mergeDirs(dirs, extra []string) []string {
	for _, e := range extra {
		dup := false
		for _, d := range dirs {
			if strings.EqualFold(d, e) {
				dup = true
				break
			}
		}
		if !dup {
			dirs = append(dirs, e)
		}
	}
	return dirs
}

// tmplPath expands one candidate path. ok is false when a %VAR% inside it is
// undefined, so callers skip it instead of probing a literal "%CODEX_HOME%".
func tmplPath(tpl string) (string, bool) {
	p := expandPath(tpl)
	if p == "" || strings.Contains(p, "%") {
		return "", false
	}
	a, err := util.Abs(p)
	if err != nil || a == "" {
		return "", false
	}
	return a, true
}

func catalogByID(id string) (KnownTool, bool) {
	for _, k := range Catalog {
		if k.ID == id {
			return k, true
		}
	}
	return KnownTool{}, false
}

// CountSkills counts direct children that contain a SKILL.md.
func CountSkills(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
			n++
		}
	}
	return n
}

// isDirEntry reports whether an entry behaves like a directory. A Windows
// junction or a symlink to a directory reports a non-dir DirEntry.Type(), so a
// stat is needed before giving up on it — that is exactly how ~/.pi is set up.
func isDirEntry(p string, e os.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return false
	}
	return util.IsDirFollow(p)
}

// isSkillsName accepts the naming variants tools actually use: skills,
// skills-cursor (Cursor), my-skills, builtin_skills.
func isSkillsName(n string) bool {
	l := strings.ToLower(n)
	return l == "skills" || strings.HasPrefix(l, "skills-") || strings.HasPrefix(l, "skills_") ||
		strings.HasSuffix(l, "-skills") || strings.HasSuffix(l, "_skills")
}

func scanHome(home string, budget *int, seen map[string]bool, out *[]string) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if skipDir[name] {
			continue
		}
		// Only dot-directories here: .claude, .cursor, .pi, .config, ...
		if !strings.HasPrefix(name, ".") {
			continue
		}
		p := filepath.Join(home, name)
		if !isDirEntry(p, e) {
			continue
		}
		scanTree(p, realOf(p, e), 3, budget, seen, out)
	}
}

func scanAppData(root string, budget *int, seen map[string]bool, out *[]string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if skipDir[e.Name()] {
			continue
		}
		p := filepath.Join(root, e.Name())
		if !isDirEntry(p, e) {
			continue
		}
		scanTree(p, realOf(p, e), 2, budget, seen, out)
	}
}

// realOf returns the path used for cycle detection. A plain directory needs no
// syscall (the caller derives it from the parent), only a link is resolved.
func realOf(p string, e os.DirEntry) string {
	if e.IsDir() {
		return p
	}
	return util.RealDir(p)
}

func scanTree(dir, real string, depth int, budget *int, seen map[string]bool, out *[]string) {
	if depth <= 0 || *budget <= 0 {
		return
	}
	key := util.Norm(real)
	if seen[key] {
		return
	}
	seen[key] = true
	*budget--
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if skipDir[e.Name()] {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if !isDirEntry(p, e) {
			continue
		}
		if isSkillsName(e.Name()) {
			// Record the resolved target so a path reached through a link is
			// reported as the directory the tool actually reads.
			r := util.RealDir(p)
			if CountSkills(r) > 0 {
				*out = append(*out, r)
			}
			continue
		}
		childReal := filepath.Join(real, e.Name())
		if !e.IsDir() {
			childReal = util.RealDir(p)
		}
		scanTree(p, childReal, depth-1, budget, seen, out)
	}
}

// idFromDir turns ".../.cursor/skills-cursor" into "cursor" and
// "D:/pi/.pi/agent/skills" into "pi", skipping generic parent names.
func idFromDir(skillsDir string) string {
	dir := filepath.Dir(skillsDir)
	for i := 0; i < 3; i++ {
		base := strings.ToLower(strings.TrimPrefix(filepath.Base(dir), "."))
		if base != "" && !genericDir[base] {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir || len(parent) <= 3 {
			break
		}
		dir = parent
	}

	name := strings.TrimPrefix(filepath.Base(dir), ".")
	name = strings.ToLower(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	id := strings.Trim(b.String(), "-.")
	if id == "" {
		return "tool"
	}
	if len(id) > 32 {
		id = id[:32]
	}
	if id[0] < 'a' || id[0] > 'z' {
		id = "tool-" + id
	}
	return id
}

func uniqueID(base string, used map[string]bool) string {
	if !used[base] {
		return base
	}
	for i := 2; i < 100; i++ {
		c := base + "-" + itoa(i)
		if !used[c] {
			return c
		}
	}
	return base + "-x"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// prettyName turns "claude-code" into "Claude Code" for scanned-only hits.
func prettyName(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}
