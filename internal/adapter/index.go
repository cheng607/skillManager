package adapter

import "skillm/internal/util"

// Index answers one question for the scan: which adapter already covers this
// directory. Identity is physical, not textual — every existing candidate
// directory is registered under its canonical spelling (junctions followed, 8.3
// names expanded, subst drives resolved) and, on Windows, under its volume +
// file-id key. Matching on the string alone is what made a tool reached through
// a junction, or named through a short path, look like a second tool.
type Index struct {
	byID  map[string]*Adapter
	byKey map[string]*Adapter
	ids   []string
}

// BuildIndex loads every adapter, probes it, and registers all of its existing
// candidate directories — not just the active one, so a tool that keeps skills
// in two places still matches either of them.
func BuildIndex() *Index {
	ix := &Index{byID: map[string]*Adapter{}, byKey: map[string]*Adapter{}}
	for _, id := range All() {
		a, err := Load(id)
		if err != nil {
			continue
		}
		_ = a.Probe()
		ix.byID[a.ID] = a
		ix.ids = append(ix.ids, a.ID)
		ix.register(a)
	}
	return ix
}

func (ix *Index) register(a *Adapter) {
	for _, raw := range a.Detect.Dirs {
		p, err := util.Abs(expandPath(raw))
		if err != nil || !util.IsDirFollow(p) {
			continue
		}
		ix.put(p, a)
	}
	if a.SkillsDir != "" {
		ix.put(a.SkillsDir, a)
	}
}

// put records every identity a path can be recognized by. The first adapter to
// claim a key keeps it: All() lists custom adapters before built-ins, so a user
// override wins.
func (ix *Index) put(p string, a *Adapter) {
	for _, k := range identityKeys(p) {
		if _, taken := ix.byKey[k]; !taken {
			ix.byKey[k] = a
		}
	}
}

// identityKeys lists every string a path can be recognized by: its own spelling,
// the canonical spelling of that path, and the physical file id. Lookup mirrors
// this list in the same order.
func identityKeys(p string) []string {
	keys := make([]string, 0, 3)
	keys = append(keys, util.Norm(p))
	if c, ok := util.Canonical(p); ok {
		keys = append(keys, util.Norm(c))
	}
	if k, ok := util.DirKey(p); ok {
		keys = append(keys, k)
	}
	return keys
}

// dirKey is the identity used wherever discovery deduplicates rows. DirKey answers
// it for a directory that exists (volume serial + file index, which no spelling
// can disturb); Canonical covers the rest; the raw spelling is the last resort,
// for a path nothing can be resolved on.
func dirKey(p string) string {
	if k, ok := util.DirKey(p); ok {
		return k
	}
	if c, ok := util.Canonical(p); ok {
		return util.Norm(c)
	}
	return util.Norm(p)
}

// Lookup finds the adapter that already points at dir. The second result says
// how it matched — "path" or "fileid" — which the UI can surface when two paths
// look different but are the same directory.
func (ix *Index) Lookup(dir string) (*Adapter, string) {
	if dir == "" {
		return nil, ""
	}
	if a, ok := ix.byKey[util.Norm(dir)]; ok {
		return a, "path"
	}
	if c, ok := util.Canonical(dir); ok {
		if a, ok := ix.byKey[util.Norm(c)]; ok {
			return a, "path"
		}
	}
	if k, ok := util.DirKey(dir); ok {
		if a, ok := ix.byKey[k]; ok {
			return a, "fileid"
		}
	}
	return nil, ""
}

// ByID returns a loaded adapter by its own id.
func (ix *Index) ByID(id string) (*Adapter, bool) {
	a, ok := ix.byID[id]
	return a, ok
}

// All lists adapter ids in load order (custom first, then built-in).
func (ix *Index) All() []string { return ix.ids }

// Missing reports adapters the scan did not cover, so a tool configured at a
// location outside the scan roots (another drive, a repo) still reaches the UI.
func (ix *Index) Missing(covered map[string]bool) []Discovery {
	out := make([]Discovery, 0, len(ix.ids))
	for _, id := range ix.ids {
		if covered[id] {
			continue
		}
		a := ix.byID[id]
		out = append(out, Discovery{
			ID: a.ID, Name: a.Name, Dirs: a.Detect.Dirs, ActiveDir: a.SkillsDir,
			SkillCount: CountSkills(a.SkillsDir), Known: a.Source == "builtin",
			Source: "adapter", AdapterID: a.ID, AdapterSource: a.Source,
			AdapterPath: a.Path, SkillsDir: a.SkillsDir, Configured: true,
		})
	}
	return out
}
