// Command gate runs the M0′ gate for the macOS port on the target machine.
//
// Windows shipped as "only Windows" because the projection is an NTFS junction,
// and that was verified by hand on a real box. A macOS port needs the same
// proof before packaging work is worth doing, and the proof has to come from
// the shipping code rather than from a reimplementation: this program calls
// internal/wop, internal/util and internal/store, so a pass here means the
// product's own link, identity and lock paths work on this machine.
//
// It also builds and runs on Windows, where the same checks must pass against
// junctions and LockFileEx. That is deliberate: the instrument gets verified on
// the platform we can run today, so a failure on the Mac points at macOS rather
// than at the harness. `go run ./tools/mac/gate` on Windows is a legitimate
// self-check of the shipping platform.
//
// The one thing this program cannot answer is the gate that actually matters:
// whether a third-party tool follows a directory symlink when it scans its
// skills folder. That is a property of the tool, so the last section prints the
// exact manual step, plus which scanning styles would and would not see the
// projection — a tool that decides "is this a directory" with lstat/d_type
// answers no, one that stats answers yes.
//
// Run from the repository root on the Mac:
//
//	go run ./tools/mac/gate
//	./skillm-gate-darwin-arm64          # prebuilt, no toolchain needed
//
// Exit status: 0 every automatic check passed, 2 something failed, 1 usage.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"skillm/internal/adapter"
	"skillm/internal/store"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// verdict is how one check turned out. Only fail flips the exit status: warn
// means "look at this on this machine", manual means "a human still has to do
// it", skip means the check does not apply here.
type verdict int

const (
	pass verdict = iota
	warn
	fail
	manual
	skip
)

func (v verdict) String() string {
	switch v {
	case pass:
		return "PASS"
	case warn:
		return "WARN"
	case fail:
		return "FAIL"
	case manual:
		return "手工"
	default:
		return "跳过"
	}
}

type row struct {
	name   string
	v      verdict
	detail string
	// notes are printed under the table, in full width, so long explanations
	// do not get squeezed into a column.
	note string
}

type report struct{ rows []row }

func (r *report) add(name string, v verdict, detail string) *row {
	r.rows = append(r.rows, row{name: name, v: v, detail: detail})
	return &r.rows[len(r.rows)-1]
}

func (r *report) failed() bool {
	for _, x := range r.rows {
		if x.v == fail {
			return true
		}
	}
	return false
}

func main() {
	// Child mode: hold the global write lock until killed. Spawned by
	// checkLock, which then SIGKILLs this process and proves the kernel
	// released the lock — the whole reason flock replaced the O_EXCL file.
	if len(os.Args) >= 3 && os.Args[1] == "--hold-lock" {
		holdLock(os.Args[2])
		return
	}
	if len(os.Args) > 1 {
		fmt.Fprintf(os.Stderr, "用法: %s（无参数）\n", filepath.Base(os.Args[0]))
		os.Exit(1)
	}

	fmt.Println("SkillM macOS 门禁（M0′）")
	fmt.Println(strings.Repeat("=", 72))

	r := &report{}
	r.add("运行平台", pass, fmt.Sprintf("%s/%s，内核 %s", runtime.GOOS, runtime.GOARCH, kernelRelease()))
	r.add("投影机制", pass, wop.LinkKind()+"（本平台建链接用的机制）")
	if runtime.GOOS != "darwin" {
		r.add("目标平台", warn, "本工具为 macOS 门禁而写；当前不是 darwin，结论只作参考")
	}

	sb, err := os.MkdirTemp("", "skillm-gate-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "无法创建临时目录：%v\n", err)
		os.Exit(2)
	}
	defer os.RemoveAll(sb)

	link, target, ok := checkLink(r, sb)
	if ok {
		checkCensus(r, link, target)
		checkTeardown(r, link, target)
	}
	checkIdentity(r, sb)
	checkStateDir(r)
	checkLock(r, sb)
	checkTools(r)
	checkEnvironment(r)

	printReport(r)
	if r.failed() {
		// os.Exit skips deferred calls, and a failed run is exactly when the
		// sandbox is most likely to be left behind — with a repository, a
		// tool folder and a state directory in it.
		os.RemoveAll(sb)
		os.Exit(2)
	}
}

// ---------------------------------------------------------------- 链接

// checkLink creates a projection the way `skillm bind` does and reads through
// it. Returns the live link and its target so the census can look at it before
// it is removed.
func checkLink(r *report, sb string) (link, target string, ok bool) {
	target = filepath.Join(sb, "repo", "probe-skill")
	if err := os.MkdirAll(target, 0o755); err != nil {
		r.add("建目录", fail, err.Error())
		return "", "", false
	}
	manifest := "---\nname: probe-skill\ndescription: gate probe\n---\n\n# probe\n"
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte(manifest), 0o644); err != nil {
		r.add("写 SKILL.md", fail, err.Error())
		return "", "", false
	}

	link = filepath.Join(sb, "tool", "skills", "probe-skill")
	if err := wop.CreateLink(link, target); err != nil {
		r.add("建投影", fail, err.Error())
		return "", "", false
	}
	r.add("建投影", pass, "已建 "+link)

	if !wop.IsLink(link) {
		r.add("识别投影", fail, "IsLink 认不出刚建好的链接")
		return "", "", false
	}
	r.add("识别投影", pass, "IsLink 为真")

	got, err := wop.ReadTarget(link)
	if err != nil {
		r.add("回读目标", fail, err.Error())
		return "", "", false
	}
	want, _ := util.Canonical(target)
	have, _ := util.Canonical(got)
	if util.Norm(want) != util.Norm(have) {
		r.add("回读目标", fail, fmt.Sprintf("读到 %q，期望 %q", got, target))
		return "", "", false
	}
	r.add("回读目标", pass, "指回仓库")

	// The point of a projection: the tool reads the repository's content
	// through it, and edits land in the repository, not in a copy.
	if b, err := os.ReadFile(filepath.Join(link, "SKILL.md")); err != nil {
		r.add("透过投影读文件", fail, err.Error())
		return "", "", false
	} else if !strings.Contains(string(b), "probe-skill") {
		r.add("透过投影读文件", fail, "读到的内容不是仓库里那份")
		return "", "", false
	}
	extra := filepath.Join(link, "note.txt")
	if err := os.WriteFile(extra, []byte("written through the link"), 0o644); err != nil {
		r.add("透过投影写文件", fail, err.Error())
		return "", "", false
	}
	if _, err := os.Stat(filepath.Join(target, "note.txt")); err != nil {
		r.add("透过投影写文件", fail, "写入没有落到仓库里："+err.Error())
		return "", "", false
	}
	if err := os.Remove(extra); err != nil {
		r.add("透过投影写文件", fail, err.Error())
		return "", "", false
	}
	r.add("透过投影读写", pass, "读与写都落在仓库")

	// RemoveLink must refuse a real directory. On unix the alternative
	// (RemoveAll) walks into the user's own folder and deletes the content.
	decoy := filepath.Join(sb, "tool", "skills", "real-dir")
	if err := os.MkdirAll(filepath.Join(decoy, "keep"), 0o755); err != nil {
		r.add("拒绝真目录", fail, err.Error())
		return link, target, true
	}
	if err := wop.RemoveLink(decoy); err == nil {
		r.add("拒绝真目录", fail, "RemoveLink 对真目录返回成功——真机上会删用户的东西")
		return link, target, true
	}
	if _, err := os.Stat(filepath.Join(decoy, "keep")); err != nil {
		r.add("拒绝真目录", fail, "真目录的内容被删了")
		return link, target, true
	}
	r.add("拒绝真目录", pass, "只删链接，不删真目录")
	return link, target, true
}

// checkCensus reports which way of scanning a skills folder sees the
// projection. This is the half of M0′ that can be answered without the tool.
func checkCensus(r *report, link, target string) {
	dir := filepath.Dir(link)
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.add("扫描普查", fail, err.Error())
		return
	}
	var entry os.DirEntry
	for _, e := range entries {
		if e.Name() == filepath.Base(link) {
			entry = e
		}
	}
	if entry == nil {
		r.add("扫描普查", fail, "ReadDir 里看不到投影")
		return
	}

	dirEntrySaysDir := entry.IsDir()
	statSaysDir := util.IsDirFollow(link)
	linkAware := util.IsDirFollow(link) && (entry.IsDir() || entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0)

	descended := false
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(p, link+string(os.PathSeparator)) {
			descended = true
		}
		return nil
	})
	// CountSkills takes a skills *root* and counts the children that carry a
	// SKILL.md, so it is asked about the tool's folder, not about the
	// projection itself. Asking it about the projection answers 0 for a
	// perfectly good link and looks like a product bug.
	skillFiles := adapter.CountSkills(dir)

	skillRow := r.add("扫描普查 · CountSkills", pass, fmt.Sprintf("数到 %d 个（产品自己的判定）", skillFiles))
	if !linkAware || skillFiles == 0 {
		skillRow.v = fail
		skillRow.detail = "产品自己都觉得这个投影不像 skill 目录"
	}

	r.add("扫描普查 · DirEntry.IsDir()", pass, fmt.Sprintf("%v（false：按 d_type 判目录的扫描器会漏）", dirEntrySaysDir))
	r.add("扫描普查 · os.Stat", pass, fmt.Sprintf("%v（stat 判目录的扫描器能看见）", statSaysDir))
	r.add("扫描普查 · WalkDir 下钻", pass, fmt.Sprintf("%v（filepath.Walk 系默认不跟随目录链接）", descended))

	if linkAware && skillFiles > 0 {
		r.add("扫描普查 · 结论", warn, "产品侧一致；工具侧仍须手工确认（见最后一节）")
	} else {
		r.add("扫描普查 · 结论", fail, "产品侧就不认为这是一个 skill 目录")
	}
}

// checkTeardown removes the projection and proves the repository survived.
func checkTeardown(r *report, link, target string) {
	if err := wop.RemoveLink(link); err != nil {
		r.add("断开投影", fail, err.Error())
		return
	}
	if wop.IsLink(link) {
		r.add("断开投影", fail, "链接还在")
		return
	}
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		r.add("断开投影", fail, "断开后仓库里的内容没了："+err.Error())
		return
	}
	r.add("断开投影", pass, "链接消失，仓库完好")
}

// ---------------------------------------------------------------- 路径身份

// checkIdentity covers the two macOS aliases that make string comparison wrong:
// /tmp is /private/tmp, and $TMPDIR is under /private/var. Both reach one
// directory, so both must produce one identity key.
func checkIdentity(r *report, sb string) {
	repo := filepath.Join(sb, "repo")
	alias := filepath.Join(sb, "alias")
	if err := os.Symlink(repo, alias); err != nil {
		r.add("别名折叠", fail, "建符号链接失败："+err.Error())
	} else {
		ca, oka := util.Canonical(alias)
		cb, okb := util.Canonical(repo)
		switch {
		case !oka || !okb:
			r.add("别名折叠", fail, "Canonical 对存在的目录报了不精确")
		case util.Norm(ca) != util.Norm(cb):
			r.add("别名折叠", fail, fmt.Sprintf("两种写法没折叠成一个键：%q vs %q", ca, cb))
		default:
			r.add("别名折叠", pass, "Canonical 把 symlink 与目标折成同一个键")
		}

		ka, okka := util.DirKey(alias)
		kb, okkb := util.DirKey(repo)
		if !okka || !okkb || ka != kb {
			r.add("身份键", fail, fmt.Sprintf("DirKey 不一致：%q(%v) vs %q(%v)", ka, okka, kb, okkb))
		} else if !util.SameDir(alias, repo) {
			r.add("身份键", fail, "DirKey 相同但 SameDir 说不是同一个目录")
		} else {
			r.add("身份键", pass, "DirKey（dev+inode）与 SameDir 都认为是一处")
		}
	}

	// /tmp -> private/tmp is the alias every macOS box has. When it is a real
	// directory (container, unusual volume) there is nothing to check.
	if fi, err := os.Lstat("/tmp"); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if util.SameDir("/tmp", "/private/tmp") {
			r.add("系统别名 /tmp", pass, "与 /private/tmp 判等")
		} else {
			r.add("系统别名 /tmp", fail, "/tmp 与 /private/tmp 没有判成同一个目录")
		}
	} else {
		r.add("系统别名 /tmp", skip, "本机 /tmp 不是符号链接，无从检验")
	}

	// $TMPDIR on macOS is /var/folders/…, where /var is itself a symlink, so
	// the canonical form must start with /private/var.
	tmp := os.TempDir()
	if c, ok := util.Canonical(tmp); ok && runtime.GOOS == "darwin" {
		if strings.HasPrefix(c, "/private/var/") {
			r.add("系统别名 $TMPDIR", pass, "已展开到 "+c)
		} else {
			r.add("系统别名 $TMPDIR", warn, "Canonical 没展开 /var → /private/var："+c)
		}
	}
}

// ---------------------------------------------------------------- 状态目录

// checkStateDir answers the startup question: if LocalDir fails, the app exits
// with E_STATE before drawing a window, which is exactly what a naive port does
// on macOS.
func checkStateDir(r *report) {
	dir, err := util.LocalDir()
	if err != nil {
		r.add("状态目录", fail, "LocalDir 失败，程序会在启动时退到 E_STATE："+err.Error())
		return
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" && runtime.GOOS == "darwin" {
		// On Windows LOCALAPPDATA is simply how the state root is defined; on
		// macOS it means something cross-platform leaked into the window's
		// environment and the app silently left Apple's convention.
		r.add("状态目录", warn, dir+"（注意：环境里设了 LOCALAPPDATA，它优先于系统约定）")
		return
	}
	if runtime.GOOS == "darwin" {
		want := filepath.Join("Library", "Application Support", "skillm")
		if strings.HasSuffix(filepath.ToSlash(dir), "/"+filepath.ToSlash(want)) {
			r.add("状态目录", pass, dir)
			return
		}
		r.add("状态目录", fail, fmt.Sprintf("落在 %q，期望以 %q 结尾", dir, want))
		return
	}
	r.add("状态目录", pass, dir)
}

// ---------------------------------------------------------------- 写锁

// checkLock proves the guarantee that made flock replace the old O_EXCL file:
// a writer that is killed leaves no lock behind. A child process takes the real
// lock, the parent confirms it is taken, SIGKILLs the child, and must be able
// to take the lock immediately afterwards.
func checkLock(r *report, sb string) {
	root := filepath.Join(sb, "state")
	// The state root is redirected through the same hook the test suite uses,
	// so the gate never touches the real Application Support directory.
	prev, hadPrev := os.LookupEnv("LOCALAPPDATA")
	if err := os.Setenv("LOCALAPPDATA", root); err != nil {
		r.add("写锁 · 隔离", fail, err.Error())
		return
	}
	defer func() {
		if hadPrev {
			os.Setenv("LOCALAPPDATA", prev)
		} else {
			os.Unsetenv("LOCALAPPDATA")
		}
	}()
	s, err := store.Open()
	if err != nil {
		r.add("写锁 · 打开", fail, err.Error())
		return
	}
	l, err := s.AcquireLock("gate-parent")
	if err != nil {
		r.add("写锁 · 首次获取", fail, err.Error())
		return
	}
	if err := l.Release(); err != nil {
		r.add("写锁 · 释放", fail, err.Error())
		return
	}
	r.add("写锁 · 基本", pass, "获取与释放都正常（含状态文件原子写 + 目录 fsync）")

	self, err := os.Executable()
	if err != nil {
		r.add("写锁 · 崩溃释放", skip, "取不到自身路径："+err.Error())
		return
	}
	cmd := exec.Command(self, "--hold-lock", root)
	// os.Environ already carries the redirected LOCALAPPDATA set above; adding
	// a second copy would leave the child's answer up to getenv's tie-break.
	cmd.Env = os.Environ()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		r.add("写锁 · 崩溃释放", skip, err.Error())
		return
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		r.add("写锁 · 崩溃释放", skip, "起不了子进程："+err.Error())
		return
	}
	done := make(chan string, 1)
	go func() {
		buf := make([]byte, 64)
		n, _ := stdout.Read(buf)
		done <- strings.TrimSpace(string(buf[:n]))
	}()
	select {
	case got := <-done:
		if got != "READY" {
			_ = cmd.Process.Kill()
			r.add("写锁 · 崩溃释放", fail, "子进程没能持锁："+got)
			return
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		r.add("写锁 · 崩溃释放", fail, "子进程 10 秒内没拿到锁")
		return
	}

	s2, err := store.Open()
	if err != nil {
		_ = cmd.Process.Kill()
		r.add("写锁 · 崩溃释放", fail, err.Error())
		return
	}
	if _, err := s2.AcquireLock("gate-should-fail"); err == nil {
		_ = cmd.Process.Kill()
		r.add("写锁 · 互斥", fail, "别人持锁时又拿到了锁——互斥没生效")
		return
	}
	r.add("写锁 · 互斥", pass, "第二个进程被挡住")

	hardKill(cmd.Process)
	_, _ = cmd.Process.Wait()

	start := time.Now()
	deadline := start.Add(5 * time.Second)
	for {
		err = s2.ClearLockMetadata()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			r.add("写锁 · 崩溃释放", fail, "持有者被 SIGKILL 后 5 秒仍拿不到锁："+err.Error())
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	l2, err := s2.AcquireLock("gate-after-crash")
	if err != nil {
		r.add("写锁 · 崩溃释放", fail, err.Error())
		return
	}
	_ = l2.Release()
	r.add("写锁 · 崩溃释放", pass, fmt.Sprintf("SIGKILL 后 %dms 即拿到锁，无残留死锁", time.Since(start).Milliseconds()))
}

// holdLock is the child side of checkLock: take the lock, say so, then block
// until the parent kills this process.
func holdLock(root string) {
	if err := os.Setenv("LOCALAPPDATA", root); err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	s, err := store.Open()
	if err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	if _, err := s.AcquireLock("gate-child"); err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	fmt.Println("READY")
	// Must not wait on stdin: exec.Command hands a child /dev/null when Stdin is
	// unset, so an io.Copy read returns EOF at once, the child exits, releases
	// the lock, and the parent's "second acquire must fail" check then passes
	// for the wrong reason. A timer blocks without needing a file descriptor,
	// and the ceiling stops a leaked child from outliving an aborted run.
	select {
	case <-time.After(60 * time.Second):
	}
	os.Exit(0)
}

// ---------------------------------------------------------------- 工具侧

// checkTools lists what the product itself discovers here, then states the one
// step no program can do for you.
func checkTools(r *report) {
	found := 0
	var seen []string
	for _, id := range adapter.All() {
		a, err := adapter.Load(id)
		if err != nil {
			continue
		}
		if err := a.Probe(); err != nil {
			continue
		}
		n := adapter.CountSkills(a.SkillsDir)
		seen = append(seen, fmt.Sprintf("%s → %s（%d 个）", a.Name, a.SkillsDir, n))
		found++
	}
	if found == 0 {
		r.add("已装工具", warn, "本机没有探测到任何支持的工具目录")
	} else {
		r.add("已装工具", pass, fmt.Sprintf("探测到 %d 个："+strings.Join(seen, "；"), found))
	}

	row := r.add("工具是否跟随 symlink", manual, "必须在真实工具里加载并调用一次")
	row.note = "  这一步是整个 M0′ 的判决点，脚本无法代替：\n" +
		"    1) 用 skillm 把任意 skill 接入目标工具（或手工 ln -s）；\n" +
		"    2) 在该工具里让它加载这个 skill；\n" +
		"    3) 真正调用一次，确认读到的是仓库里的内容。\n" +
		"  工具用 lstat/d_type 判目录时会看不到链接（见上面的扫描普查），\n" +
		"  那种情况方案 A 作废，只能转 copy 部署。"
}

// checkEnvironment reports the two macOS traps that make an otherwise correct
// install look broken: TCC-protected folders and cloud placeholders.
func checkEnvironment(r *report) {
	home, _ := os.UserHomeDir()
	var problems []string
	for _, p := range []string{home} {
		if strings.Contains(filepath.ToSlash(p), "/Library/CloudStorage/") {
			problems = append(problems, "家目录在 CloudStorage 里，链接目标可能是按需下载的空壳")
		}
	}
	if dir, err := util.LocalDir(); err == nil && strings.Contains(filepath.ToSlash(dir), "/Library/CloudStorage/") {
		problems = append(problems, "状态目录在 CloudStorage 里")
	}
	if len(problems) > 0 {
		row := r.add("系统环境", warn, strings.Join(problems, "；"))
		row.note = "  云盘目录里的文件可能只是占位符，链接过去读到的是空壳。\n" +
			"  仓库请放在本地卷（例如 ~/Skills），不要放 iCloud/Dropbox/OneDrive。"
		return
	}
	row := r.add("系统环境", pass, "家目录与状态目录都不在云盘路径下")
	row.note = "  提醒：仓库若放在 ~/Desktop、~/Documents、~/Downloads 或外置卷，\n" +
		"  首次访问会弹 TCC 同意框；未签名/未公证的构建可能被静默拒绝，\n" +
		"  表现为「目录读不到」。M0′ 建议先在 ~/Skills 这类不受保护的位置验证。"
}

// ---------------------------------------------------------------- 输出

func printReport(r *report) {
	fmt.Println()
	width := 0
	for _, x := range r.rows {
		if n := len([]rune(x.name)); n > width {
			width = n
		}
	}
	for _, x := range r.rows {
		name := x.name + strings.Repeat(" ", width-len([]rune(x.name)))
		fmt.Printf("  [%s]  %s  %s\n", x.v, name, x.detail)
	}
	fmt.Println(strings.Repeat("-", 72))

	var notes []string
	counts := map[verdict]int{}
	for _, x := range r.rows {
		counts[x.v]++
		if x.note != "" {
			notes = append(notes, x.note)
		}
	}
	fmt.Printf("  通过 %d · 警告 %d · 失败 %d · 手工 %d · 跳过 %d\n",
		counts[pass], counts[warn], counts[fail], counts[manual], counts[skip])
	for _, n := range notes {
		fmt.Println()
		fmt.Println(n)
	}
	fmt.Println()
	if r.failed() {
		fmt.Println("结论：不通过。先修失败项，再谈打包。")
		return
	}
	fmt.Println("自动项全部通过。剩下的「手工」项决定方案 A 是否成立，做完再进入 P2。")
}

// kernelRelease asks the OS rather than the syscall table: syscall.Uname is not
// exposed on darwin, and this string is only ever printed.
func kernelRelease() string {
	out, err := exec.Command("uname", "-r").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
