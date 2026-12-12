package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// 收编一步到位：源在某个工具的技能目录里时，move 之后必须在同一事务里把投影
// 建回去。否则「并入」的字面结果就是那个工具立刻读不到它，用户还得再点一次
// 接入——这正是 v0.3「接入时逐条决定」只做了一半的地方。

// adoptAdapter registers a throwaway adapter whose skills dir is toolSkills.
func adoptAdapter(t *testing.T, e *Engine, id, toolSkills, preferred string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id": id, "name": strings.ToUpper(id), "version": 1,
		"detect":    map[string]any{"dirs": []string{toolSkills}, "resolve": "none", "marker": "SKILL.md"},
		"skillsDir": "",
		"link":      map[string]any{"preferred": preferred, "fallback": []string{}, "entryKind": "dir", "atomic": true},
		"skill": map[string]any{
			"manifest":    "SKILL.md",
			"frontmatter": map[string]any{"required": []string{"name", "description"}, "optional": []string{}, "nameMustMatchDir": true},
			"ignore":      []string{"BUILD_INFO.json"},
		},
		"verify":  map[string]any{"readBack": true, "requireParsableFrontmatter": true},
		"disable": map[string]any{"mode": "unlink"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.AdapterSave(raw); err != nil {
		t.Fatalf("adapter save: %v", err)
	}
}

// adoptProbe lays out <tool>/demo as a real skill directory.
func adoptProbe(t *testing.T, preferred string) (*Engine, string, string) {
	t.Helper()
	e, _ := testEngine(t)
	toolSkills := filepath.Join(t.TempDir(), "skills")
	skill := filepath.Join(toolSkills, "demo")
	writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: demo\ndescription: parked in a tool dir\n---\n# demo\n")
	adoptAdapter(t, e, "probe", toolSkills, preferred)
	return e, toolSkills, skill
}

func TestAdoptPlansProjectionBackIntoTheTool(t *testing.T) {
	e, _, skill := adoptProbe(t, "junction")

	p, err := e.SkillAddPlan(skill, "demo", true, false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Ops) != 2 || p.Ops[0].Op != "dir.move" || p.Ops[1].Op != "link.create" {
		t.Fatalf("plan must move then re-link, got %+v", p.Ops)
	}
	// The link has to be created after the move: Precheck.NotExists can only
	// pass once the folder has left, and rollback compensates in reverse.
	if !util.SamePath(p.Ops[1].Path, skill) {
		t.Fatalf("link path %s should be the vacated tool slot %s", p.Ops[1].Path, skill)
	}
	if !strings.Contains(p.Summary, "接回") {
		t.Fatalf("summary should say 接回, got %q", p.Summary)
	}

	out, err := e.SkillAddApply(p.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !out.Linked || !util.SamePath(out.LinkPath, skill) {
		t.Fatalf("apply should report the rebuilt projection, got %+v", out)
	}
	if !wop.IsJunction(skill) {
		t.Fatal("the tool slot must be a junction after 收编")
	}
	target, err := wop.ReadTarget(skill)
	if err != nil || !util.SamePath(target, out.Path) {
		t.Fatalf("junction points at %q, want the repo copy %q", target, out.Path)
	}
	// The tool still loads it, and the ledger owns the link — a junction without
	// a row is exactly the "untracked link" doctor complains about.
	meta, err := e.Store.LoadMeta(filepath.Dir(out.Path))
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := meta.Skills["demo"]; !ok || !m.Enabled {
		t.Fatalf("meta should carry demo as enabled, got %+v", meta.Skills)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, en := range l.Entries {
		if en.ID == "demo@probe" {
			found = true
			if !util.SamePath(en.Path, skill) || !util.SamePath(en.Target, out.Path) {
				t.Fatalf("ledger row mismatch: %+v", en)
			}
		}
	}
	if !found {
		t.Fatalf("ledger has no demo@probe row: %+v", l.Entries)
	}
	// 生效视图 must see it as 会加载, not as 未接入.
	eff, err := e.Effective("probe")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if len(eff.Tools) != 1 {
		t.Fatalf("expected one tool row, got %+v", eff.Tools)
	}
	seen := false
	for _, en := range eff.Tools[0].Entries {
		if en.Skill == "demo" {
			seen = true
			if en.Status != effEffective || !en.Managed {
				t.Fatalf("demo should read as a managed, effective entry, got %+v", en)
			}
		}
	}
	if !seen {
		t.Fatalf("effective view does not list demo: %+v", eff.Tools[0].Entries)
	}
}

func TestAdoptRollsBackWhenTheSlotIsTakenAgain(t *testing.T) {
	e, _, skill := adoptProbe(t, "junction")
	p, err := e.SkillAddPlan(skill, "demo", true, false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	// Something lands in the vacated slot between preview and apply: the link
	// precheck fails, and the already-executed move has to be undone. Leaving
	// the folder in the repo without a ledger row would be a half-write.
	writeFile(t, filepath.Join(skill, "ghost.txt"), "x")
	if _, err := e.SkillAddApply(p.ID); err == nil {
		t.Fatal("apply must fail when the slot is occupied again")
	}
	if _, err := os.Stat(filepath.Join(skill, "SKILL.md")); err != nil {
		t.Fatalf("the folder must be back in the tool dir: %v", err)
	}
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "demo")); err == nil {
		t.Fatal("repo still holds the folder after rollback")
	}
}

func TestAdoptRefusesAJunctionAsSource(t *testing.T) {
	e, toolSkills, _ := adoptProbe(t, "junction")
	// A second slot that is itself a link: moving it would put a link into the
	// repo instead of content, so the plan must refuse before touching disk.
	outside := filepath.Join(t.TempDir(), "elsewhere")
	writeFile(t, filepath.Join(outside, "SKILL.md"), "---\nname: linked\ndescription: d\n---\n")
	link := filepath.Join(toolSkills, "linked")
	if err := wop.CreateJunction(link, outside); err != nil {
		t.Skipf("junction not available here: %v", err)
	}
	if _, err := e.SkillAddPlan(link, "linked", true, false); err == nil || !strings.Contains(err.Error(), "链接") {
		t.Fatalf("expected a 链接 refusal, got %v", err)
	}
}

func TestAdoptExplainsWhyItCannotRelink(t *testing.T) {
	e, _, skill := adoptProbe(t, "copy")
	p, err := e.SkillAddPlan(skill, "demo", true, false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Ops) != 1 || p.Ops[0].Op != "dir.move" {
		t.Fatalf("a copy-only tool cannot get a link back, got %+v", p.Ops)
	}
	if p.Payload["backNote"] == "" {
		t.Fatal("plan must carry the reason: a missing link reads like a bug")
	}
	if !strings.Contains(p.Summary, "未接回") {
		t.Fatalf("summary should say 未接回, got %q", p.Summary)
	}
	out, err := e.SkillAddApply(p.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if out.Linked || out.LinkNote == "" {
		t.Fatalf("apply should report 未接回 plus the reason, got %+v", out)
	}
}

func TestToolScanDiffsTheRepoCopy(t *testing.T) {
	e, _, skill := adoptProbe(t, "junction")
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	// Same name in the repo, with one extra, one missing and one changed file.
	repoDir := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(repoDir, "SKILL.md"), "---\nname: demo\ndescription: repo version\n---\n")
	writeFile(t, filepath.Join(repoDir, "only-in-repo.md"), "gone elsewhere\n")
	writeFile(t, filepath.Join(skill, "only-in-tool.md"), "new here\n")

	scan, err := e.ToolScan("probe")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	var item *ScanItem
	for i := range scan.Items {
		if scan.Items[i].Name == "demo" {
			item = &scan.Items[i]
		}
	}
	if item == nil || item.Diff == nil {
		t.Fatalf("demo should carry a diff, got %+v", scan.Items)
	}
	if item.Diff.Same || item.Diff.Added != 1 || item.Diff.Removed != 1 || item.Diff.Changed != 1 {
		t.Fatalf("diff counts wrong: %+v", item.Diff)
	}
	joined := strings.Join(item.Diff.Files, " ")
	for _, want := range []string{"+ only-in-tool.md", "- only-in-repo.md", "~ SKILL.md"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("diff samples missing %q: %v", want, item.Diff.Files)
		}
	}
	if !util.SamePath(item.RepoPath, repoDir) {
		t.Fatalf("repoPath should point at %s, got %s", repoDir, item.RepoPath)
	}

	// Identical content is a diff too — the UI says "并入只换位置" instead of
	// showing a bare 已在仓库 tag with no information about what would change.
	if err := os.Remove(filepath.Join(skill, "only-in-tool.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: demo\ndescription: repo version\n---\n")
	if err := os.Remove(filepath.Join(repoDir, "only-in-repo.md")); err != nil {
		t.Fatal(err)
	}
	scan, err = e.ToolScan("probe")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, it := range scan.Items {
		if it.Name == "demo" && (it.Diff == nil || !it.Diff.Same) {
			t.Fatalf("identical copies must report same, got %+v", it.Diff)
		}
	}
}

// 同名不是死路：仓库里已经有一份、内容又不同，用户看完差异选「并入」时，
// 工具里的这份接管，旧版移进备份区。替换必须可回退，且不能顺手把 skill
// 从它所在的分组里踢出去。
func TestAdoptReplacesASameNameSkill(t *testing.T) {
	e, _, skill := adoptProbe(t, "junction")
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(repoDir, "SKILL.md"), "---\nname: demo\ndescription: repo version\n---\n")
	writeFile(t, filepath.Join(repoDir, "only-in-repo.md"), "repo only\n")
	group := "文档"
	meta, err := e.Store.LoadMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	meta.Groups = append(meta.Groups, model.Group{Name: group})
	meta.Skills["demo"] = model.SkillMeta{Group: &group, Tags: []string{"旧标签"}, Enabled: true}
	if err := e.Store.SaveMeta(repo, meta); err != nil {
		t.Fatal(err)
	}

	// 没有 --replace 时仍旧是拒绝，并且提示里给出这个开关的名字。
	_, err = e.SkillAddPlan(skill, "demo", true, false)
	be, ok := err.(*BizError)
	if !ok || be.Code != codes.PrecheckFailed || !strings.Contains(be.Hint, "--replace") {
		t.Fatalf("expected a refusal naming --replace, got %v", err)
	}

	p, err := e.SkillAddPlan(skill, "demo", true, true)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(p.Ops) != 3 || p.Ops[0].Op != "dir.move" || p.Ops[1].Op != "dir.move" || p.Ops[2].Op != "link.create" {
		t.Fatalf("replace must vacate, move in, then re-link: %+v", p.Ops)
	}
	out, err := e.SkillAddApply(p.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if out.ReplacedTo == "" {
		t.Fatal("apply must report where the old copy went")
	}
	// 旧版一字不动地留在备份里：这是「可回退」的全部含义。
	old, err := os.ReadFile(filepath.Join(out.ReplacedTo, "SKILL.md"))
	if err != nil || !strings.Contains(string(old), "repo version") {
		t.Fatalf("backup should keep the repo version, got %q err=%v", old, err)
	}
	if _, err := os.Stat(filepath.Join(out.ReplacedTo, "only-in-repo.md")); err != nil {
		t.Fatalf("backup must be the whole folder, not just the manifest: %v", err)
	}
	now, err := os.ReadFile(filepath.Join(repoDir, "SKILL.md"))
	if err != nil || !strings.Contains(string(now), "parked in a tool dir") {
		t.Fatalf("repo should now hold the tool version, got %q err=%v", now, err)
	}
	meta, err = e.Store.LoadMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	if m := meta.Skills["demo"]; m.Group == nil || *m.Group != group || len(m.Tags) != 1 {
		t.Fatalf("replace must keep the group and tags, got %+v", m)
	}
	if m := meta.Skills["demo"]; !util.SamePath(m.Source.From, skill) {
		t.Fatalf("replace must record the new source, got %q", m.Source.From)
	}
	if !wop.IsJunction(skill) {
		t.Fatal("the tool slot must be re-linked after replace")
	}
}

// --replace 只在「源在工具目录里」时有意义：没有可接回的投影，替换只会把
// 内容搬来搬去，用户还得自己接一次。
func TestAdoptReplaceNeedsAToolSlot(t *testing.T) {
	e, _ := testEngine(t)
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: repo\n---\n")
	outside := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(outside, "SKILL.md"), "---\nname: demo\ndescription: elsewhere\n---\n")
	if _, err := e.SkillAddPlan(outside, "demo", true, true); err == nil {
		t.Fatal("replace without a tool slot must be refused")
	}
}

// 替换要能回到替换前：检查点的逆操作把仓库版从备份换回去、工具目录里的那份
// 变回真实目录。不能回到「旧版还在备份里、仓库里是工具版」那种半吊子状态。
func TestReplaceCheckpointRestoresTheOldCopy(t *testing.T) {
	e, _, skill := adoptProbe(t, "junction")
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(repoDir, "SKILL.md"), "---\nname: demo\ndescription: repo version\n---\n")
	group := "文档"
	meta, err := e.Store.LoadMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	meta.Groups = append(meta.Groups, model.Group{Name: group})
	meta.Skills["demo"] = model.SkillMeta{Group: &group, Tags: []string{"旧标签"}, Enabled: true}
	if err := e.Store.SaveMeta(repo, meta); err != nil {
		t.Fatal(err)
	}
	p, err := e.SkillAddPlan(skill, "demo", true, true)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	out, err := e.SkillAddApply(p.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if out.Checkpoint == "" {
		t.Fatal("replace must leave a checkpoint; otherwise the overwritten copy has no undo")
	}
	rp, err := e.CheckpointRestorePlan(out.Checkpoint)
	if err != nil {
		t.Fatalf("restore plan: %v", err)
	}
	if _, err := e.CheckpointApply(rp.ID); err != nil {
		t.Fatalf("restore apply: %v", err)
	}
	now, err := os.ReadFile(filepath.Join(repoDir, "SKILL.md"))
	if err != nil || !strings.Contains(string(now), "repo version") {
		t.Fatalf("repo should hold the old version again, got %q err=%v", now, err)
	}
	if wop.IsJunction(skill) {
		t.Fatal("the tool slot must be a real directory again, not the projection")
	}
	back, err := os.ReadFile(filepath.Join(skill, "SKILL.md"))
	if err != nil || !strings.Contains(string(back), "parked in a tool dir") {
		t.Fatalf("the tool dir should keep its own version, got %q err=%v", back, err)
	}
	meta, err = e.Store.LoadMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	if m := meta.Skills["demo"]; m.Group == nil || *m.Group != group || len(m.Tags) != 1 {
		t.Fatalf("restore must bring the old meta back, got %+v", m)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range l.Entries {
		if en.ID == "demo@probe" {
			t.Fatal("restore must drop the projection row this 收编 added")
		}
	}
}
