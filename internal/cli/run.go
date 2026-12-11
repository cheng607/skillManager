// Package cli holds the single implementation of every skillm action. The core
// command, the desktop shell and the local web shell all call Run in-process,
// so the GUI can do exactly what the CLI does without spawning a second binary.
package cli

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"skillm/internal/codes"
	"skillm/internal/engine"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/version"
)

// Options carries where Run writes. Out receives exactly one JSON line (or the
// plain-text help when --json is absent); Err receives NDJSON progress events.
// Emit, when set, gets those same events as Go values so a GUI can forward them
// without re-parsing its own output stream.
type Options struct {
	Out  io.Writer
	Err  io.Writer
	Emit func(model.Event)
}

// Run executes one command and returns the process exit code. It never calls
// os.Exit, which is what lets the GUI host it in its own process.
func Run(argv []string, opt Options) int {
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Err == nil {
		opt.Err = io.Discard
	}
	return runner{opt: opt}.run(argv)
}

type runner struct{ opt Options }

// event writes one NDJSON line to stderr. stdout stays a single JSON result.
func (r runner) event(v model.Event) {
	if r.opt.Emit != nil {
		r.opt.Emit(v)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintln(r.opt.Err, string(b))
}

func (r runner) emit(res model.Result) {
	b, err := json.Marshal(res)
	if err != nil {
		fmt.Fprintln(r.opt.Out, `{"ok":false,"error":{"code":"E_INTERNAL","msg":"cannot encode result"}}`)
		return
	}
	fmt.Fprintln(r.opt.Out, string(b))
}

// previewOf is the plan preview every plan-producing command shows before it is
// applied: the ops and the one-line summary, nothing command-specific.
func previewOf(p *model.Plan) *engine.PlanPreview {
	return &engine.PlanPreview{Summary: p.Summary, Ops: p.Ops}
}

// markDryRun stamps the preview marker onto whatever a command returned. This
// is the only place results go through a map: merging two arbitrary JSON
// objects is what a map is for, and confining it here keeps every result type
// free of preview bookkeeping.
func markDryRun(res any, p *model.Plan) any {
	obj := map[string]any{}
	if res != nil {
		if b, err := json.Marshal(res); err == nil {
			_ = json.Unmarshal(b, &obj)
		}
	}
	obj["dryRun"] = true
	if p != nil {
		if _, ok := obj["ops"]; !ok {
			obj["ops"] = p.Ops
		}
		if _, ok := obj["summary"]; !ok {
			obj["summary"] = p.Summary
		}
	}
	return obj
}

// codeRow is one line of `help codes --json`.
type codeRow struct {
	Code codes.Code `json:"code"`
	Desc string     `json:"desc"`
	Fix  string     `json:"fix"`
	Exit int        `json:"exit"`
}

type codesOut struct {
	Codes []codeRow `json:"codes"`
}

type helpOut struct {
	Usage     []string `json:"usage"`
	ExitCodes []string `json:"exitCodes"`
}

// printVersion answers before the store is opened: `skillm version` must work
// with no repository, a broken config.json, or no LOCALAPPDATA at all.
func (r runner) printVersion(asJSON bool) int {
	if asJSON {
		r.emit(model.Result{OK: true, Data: version.Get()})
		return engine.ExitOK
	}
	fmt.Fprintln(r.opt.Out, "skillm "+version.String())
	return engine.ExitOK
}

// printCodes serves `skillm help codes`. The page is rendered from the registry
// rather than kept as text, so it cannot describe a code the binary no longer
// raises (or miss one it does).
func (r runner) printCodes(asJSON bool) int {
	if asJSON {
		list := make([]codeRow, 0, len(codes.All()))
		for _, info := range codes.All() {
			list = append(list, codeRow{
				Code: info.Code, Desc: info.Desc, Fix: info.Fix, Exit: info.Exit,
			})
		}
		r.emit(model.Result{OK: true, Data: codesOut{Codes: list}})
		return engine.ExitOK
	}
	var b strings.Builder
	b.WriteString("错误码与提示码（登记表：internal/codes；E_ 阻断，W_ 只提示）\n")
	for _, info := range codes.All() {
		fmt.Fprintf(&b, "\n  %-24s %d\n    含义：%s\n    处置：%s\n", info.Code, info.Exit, info.Desc, info.Fix)
	}
	fmt.Fprintln(r.opt.Out, strings.TrimRight(b.String(), "\n"))
	return engine.ExitOK
}

func (r runner) run(argv []string) int {
	args, flags, err := parseArgs(argv)
	if err != nil {
		r.emit(model.Result{OK: false, Error: &model.ErrorInfo{Code: codes.Usage, Msg: err.Error()}})
		return engine.ExitUsage
	}
	if flags["--help"] == "true" || (len(args) > 0 && args[0] == "help") {
		path := args
		if len(path) > 0 && path[0] == "help" {
			path = path[1:]
		}
		// `help codes` prints the registry itself, so the list a user reads can
		// never be a stale copy of what the binary actually raises.
		if len(path) == 1 && path[0] == "codes" {
			return r.printCodes(flags["--json"] == "true")
		}
		text := helpText(path)
		if flags["--json"] == "true" {
			// The shells append --json to every call, so help stays JSON there.
			r.emit(model.Result{OK: true, Data: helpOut{
				Usage:     strings.Split(text, "\n"),
				ExitCodes: engine.ExitCodeTable(),
			}})
			return engine.ExitOK
		}
		fmt.Fprintln(r.opt.Out, text)
		return engine.ExitOK
	}
	// Version is answered in-process and before engine.New, so it still works
	// when the machine state is missing or corrupt — that is exactly when
	// someone asks which build they are running.
	if flags["--version"] == "true" || (len(args) > 0 && args[0] == "version") {
		return r.printVersion(flags["--json"] == "true")
	}
	taskID := os.Getenv("SKILLM_TASK_ID")
	if taskID == "" {
		taskID = util.ShortID()
	}
	e, err := engine.New(func(msg string) {
		r.event(model.EventLogged(taskID, msg))
	})
	if err != nil {
		r.emit(model.Result{OK: false, TaskID: taskID, Error: &model.ErrorInfo{Code: codes.State, Msg: err.Error()}})
		return engine.ExitFailure
	}
	e.TaskID = taskID
	e.EmitEvent = func(ev model.Event) { r.event(ev) }
	e.DryRun = flags["--dry-run"] == "true"

	res, planID, warnings, err := dispatch(e, args, flags)
	if err != nil {
		ei := errorInfo(err)
		code := ei.Code
		r.event(model.EventResult(taskID, ei))
		r.emit(model.Result{OK: false, TaskID: taskID, Error: ei})
		return engine.ExitCode(string(code))
	}
	if e.DryRun {
		// One place marks a preview so every command reports it the same way.
		res = markDryRun(res, e.Preview)
		planID = ""
	}
	r.event(model.EventResult(taskID, nil))
	r.emit(model.Result{OK: true, Data: res, Warnings: warnings, PlanID: planID, TaskID: taskID})
	return engine.ExitOK
}

func errorInfo(err error) *model.ErrorInfo {
	// errors.As rather than a type assertion: a BizError wrapped with %w still
	// carries a code, and losing it would downgrade a usage error to E_INTERNAL
	// and change the process exit code from 2 to 1.
	var be *engine.BizError
	if errors.As(err, &be) {
		return &model.ErrorInfo{Code: be.Code, Msg: be.Msg, Path: be.Path, Hint: be.Hint}
	}
	msg := err.Error()
	code := codes.Internal
	// Packages in this repo raise plain errors as "E_CODE: text". Split the code
	// off so the message shown to the user is the text alone, not a doubled code.
	if strings.HasPrefix(msg, "E_") {
		if i := strings.IndexByte(msg, ':'); i > 0 {
			code = codes.Code(msg[:i])
			msg = strings.TrimSpace(msg[i+1:])
		}
	}
	return &model.ErrorInfo{Code: code, Msg: msg}
}

// boolFlags take no value; every other recognized flag expects one.
var boolFlags = map[string]bool{
	"--json": true, "--move": true, "--force": true, "--delete-old": true,
	"--git": true, "--dry-run": true, "--yes": true, "--help": true,
	"--here": true, "--version": true,
}

var valueFlags = map[string]bool{
	"--path": true, "--as": true, "--skill": true, "--tool": true, "--plan": true,
	"--color": true, "--desc": true, "--to": true, "--ref": true, "--skills": true,
	"--op": true, "--file": true, "--b64": true, "--group": true, "--state": true,
	"--q": true,
}

func parseArgs(argv []string) ([]string, map[string]string, error) {
	flags := map[string]string{}
	var pos []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "-h" {
			flags["--help"] = "true"
			continue
		}
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		if !boolFlags[name] && !valueFlags[name] {
			return nil, nil, fmt.Errorf("unknown flag %s (skillm help 查看全部参数)", name)
		}
		if hasValue {
			if boolFlags[name] {
				return nil, nil, fmt.Errorf("flag %s takes no value", name)
			}
			flags[name] = value
			continue
		}
		if boolFlags[name] {
			flags[name] = "true"
			continue
		}
		if i+1 >= len(argv) {
			return nil, nil, fmt.Errorf("flag %s needs a value", name)
		}
		i++
		flags[name] = argv[i]
	}
	return pos, flags, nil
}

func dispatch(e *engine.Engine, args []string, f map[string]string) (any, string, []model.Warning, error) {
	if len(args) == 0 {
		return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "缺少命令（skillm --help 查看全部命令）"}
	}
	group, cmd := args[0], ""
	if len(args) > 1 {
		cmd = args[1]
	}
	var rest []string
	if len(args) > 2 {
		rest = args[2:]
	}
	// Every `apply` subcommand takes --plan; none can work without it. Checked
	// once here so a missing (or empty) value is reported as a usage error with
	// the command name, instead of bubbling up as a stale plan.
	if cmd == "apply" && strings.TrimSpace(f["--plan"]) == "" {
		be := &engine.BizError{
			Code: codes.Usage,
			Msg:  fmt.Sprintf("%s apply 需要 --plan <id>", group),
		}
		hints := map[string]string{
			"repo":       "repo move --to E:/skills 先出计划（--yes 可一步完成）",
			"skill":      "skill add <路径> --yes 一步完成；或先 skill add 出计划",
			"bind":       "bind plan --skill S --tool T（--yes 可一步完成）",
			"unbind":     "unbind plan --skill S --tool T（--yes 可一步完成）",
			"batch":      "batch plan --skills a,b --tool T --op bind（--yes 可一步完成）",
			"recover":    "recover plan <txnId> 先把待恢复事务转成回滚计划",
			"checkpoint": "checkpoint restore <checkpointId> 先按检查点生成计划",
		}
		be.Hint = hints[group] + "；`skillm plan list` 可查当前未使用的计划"
		return nil, "", nil, be
	}

	switch group {
	case "repo":
		switch cmd {
		case "init":
			path := f["--path"]
			if path == "" {
				if f["--here"] != "true" {
					be := &engine.BizError{
						Code: codes.Usage,
						Msg:  "repo init 需要显式 --path <目录>；要在当前目录初始化请加 --here",
					}
					be.Hint = "skillm repo init --path D:/skills  或  skillm repo init --here"
					return nil, "", nil, be
				}
				wd, err := os.Getwd()
				if err != nil {
					return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "cannot resolve current directory: " + err.Error()}
				}
				path = wd
			}
			res, err := e.RepoInit(path, f["--force"] == "true")
			return res, "", nil, err
		case "info":
			res, err := e.RepoInfo()
			return res, "", nil, err
		case "move":
			p, warns, err := e.RepoMovePlan(f["--to"])
			if err != nil {
				return nil, "", nil, err
			}
			preview := &engine.PlanPreview{
				Summary: p.Summary, Ops: p.Ops,
				From: p.Payload["from"], To: p.Payload["to"],
			}
			return e.PlanOutcome("repo.move", p, preview, warns, e.DryRun, f["--yes"] == "true", f["--delete-old"] == "true")
		case "apply":
			res, warns, err := e.RepoMoveApply(f["--plan"], f["--delete-old"] == "true")
			return res, "", warns, err
		}
	case "skill":
		switch cmd {
		case "list":
			res, err := e.SkillListFiltered(engine.SkillListFilter{
				Group: f["--group"], State: f["--state"], Query: f["--q"],
			})
			return res, "", nil, err
		case "add":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill add <folder|git-url> [--as NAME] [--move] [--git] [--ref REF]  (folder: default copy, --move takes ownership)"}
			}
			if f["--git"] == "true" {
				p, err := e.SkillGitPlan(rest[0], f["--as"], f["--ref"])
				if err != nil {
					return nil, "", nil, err
				}
				return e.PlanOutcome("skill.add", p, previewOf(p), nil, e.DryRun, f["--yes"] == "true", false)
			}
			p, err := e.SkillAddPlan(rest[0], f["--as"], f["--move"] == "true")
			if err != nil {
				return nil, "", nil, err
			}
			return e.PlanOutcome("skill.add", p, previewOf(p), nil, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, err := e.SkillApply(f["--plan"])
			return res, "", nil, err
		case "show":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill show <id>"}
			}
			res, err := e.SkillShow(rest[0])
			return res, "", nil, err
		case "upstream":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill upstream <id>"}
			}
			res, err := e.SkillUpstream(rest[0])
			return res, "", nil, err
		case "set-group":
			if len(rest) < 2 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill set-group <id> <group|null>"}
			}
			var g *string
			if rest[1] != "null" && rest[1] != "" {
				g = &rest[1]
			}
			res, err := e.SkillSetGroup(rest[0], g)
			return res, "", nil, err
		case "enable", "disable":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill enable|disable <id>"}
			}
			res, err := e.SkillEnable(rest[0], cmd == "enable")
			return res, "", nil, err
		case "new":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill new <name> [--desc TEXT]"}
			}
			res, err := e.SkillNew(rest[0], f["--desc"])
			return res, "", nil, err
		case "remove":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "skill remove <id>"}
			}
			pl, err := e.SkillRemovePlan(rest[0])
			if err != nil {
				return nil, "", nil, err
			}
			return e.PlanOutcome("skill.remove", pl, previewOf(pl), nil, e.DryRun, f["--yes"] == "true", false)
		}
	case "group":
		switch cmd {
		case "list":
			res, err := e.GroupList()
			return res, "", nil, err
		case "create":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "group create <name> [--color C]"}
			}
			res, err := e.GroupCreate(rest[0], f["--color"])
			return res, "", nil, err
		case "rename":
			if len(rest) < 2 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "group rename <old> <new> [--color C]"}
			}
			res, err := e.GroupRename(rest[0], rest[1], f["--color"])
			return res, "", nil, err
		case "delete":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "group delete <name>"}
			}
			res, err := e.GroupDelete(rest[0])
			return res, "", nil, err
		case "reorder":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "group reorder <a,b,c>"}
			}
			res, err := e.GroupReorder(strings.Split(rest[0], ","))
			return res, "", nil, err
		}
	case "tool":
		switch cmd {
		case "list":
			res, err := e.ToolList(false)
			return res, "", nil, err
		case "detect":
			res, err := e.ToolList(true)
			return res, "", nil, err
		case "scan":
			res, err := e.ToolScan(f["--tool"])
			if err != nil {
				return nil, "", nil, err
			}
			return res, "", nil, err
		case "adapter":
			return dispatchAdapter(e, rest, f)
		case "discover":
			res, err := e.DiscoverTools()
			return res, "", nil, err
		}
	case "bind":
		switch cmd {
		case "plan":
			p, warns, err := e.BindPlan(f["--skill"], f["--tool"])
			if err != nil {
				return nil, "", nil, err
			}
			preview := previewOf(p)
			preview.Skill, preview.Tool = f["--skill"], f["--tool"]
			return e.PlanOutcome("bind", p, preview, warns, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, warns, err := e.BindApply(f["--plan"])
			return res, "", warns, err
		}
	case "unbind":
		switch cmd {
		case "plan":
			p, err := e.UnbindPlan(f["--skill"], f["--tool"])
			if err != nil {
				return nil, "", nil, err
			}
			return e.PlanOutcome("unbind", p, previewOf(p), nil, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, err := e.UnbindApply(f["--plan"])
			return res, "", nil, err
		}
	case "verify":
		res, err := e.Verify(f["--tool"])
		return res, "", nil, err
	case "batch":
		switch cmd {
		case "plan":
			p, err := e.BatchPlan(f["--skills"], f["--tool"], f["--op"])
			if err != nil {
				return nil, "", nil, err
			}
			preview := previewOf(p)
			preview.Conflicts, preview.PlanID = p.Payload["conflicts"], p.ID
			return e.PlanOutcome("batch", p, preview, nil, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, err := e.BatchApply(f["--plan"])
			return res, "", nil, err
		}
	case "recover":
		switch cmd {
		case "status":
			res, err := e.RecoveryStatus()
			return res, "", nil, err
		case "plan":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "recover plan <txnId>"}
			}
			p, err := e.RecoveryPlan(rest[0])
			if err != nil {
				return nil, "", nil, err
			}
			return e.PlanOutcome("recovery", p, previewOf(p), nil, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, err := e.RecoveryApply(f["--plan"])
			return res, "", nil, err
		case "keep":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "recover keep <txnId>"}
			}
			res, err := e.RecoveryKeep(rest[0])
			return res, "", nil, err
		}
	case "plan":
		switch cmd {
		case "list":
			res, err := e.PlanList()
			return res, "", nil, err
		case "cancel":
			res, err := e.PlanCancel(f["--plan"])
			return res, "", nil, err
		}
	case "doctor":
		res, err := e.Doctor()
		return res, "", nil, err
	case "checkpoint":
		switch cmd {
		case "list":
			res, err := e.CheckpointList()
			return res, "", nil, err
		case "show":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "checkpoint show <id>"}
			}
			res, err := e.CheckpointShow(rest[0])
			return res, "", nil, err
		case "diff":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "checkpoint diff <id>"}
			}
			res, err := e.CheckpointDiff(rest[0])
			return res, "", nil, err
		case "restore":
			if len(rest) == 0 {
				return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "checkpoint restore <id>"}
			}
			p, err := e.CheckpointRestorePlan(rest[0])
			if err != nil {
				return nil, "", nil, err
			}
			return e.PlanOutcome("restore", p, previewOf(p), nil, e.DryRun, f["--yes"] == "true", false)
		case "apply":
			res, err := e.CheckpointApply(f["--plan"])
			return res, "", nil, err
		}
	}
	return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "unknown command: " + strings.TrimSpace(group+" "+cmd)}
}

// dispatchAdapter handles `tool adapter ...` — the data-driven path for
// connecting a tool that has no built-in adapter. Payloads arrive as a file
// path or as base64 JSON (the GUI cannot write files, so it sends --b64).
func dispatchAdapter(e *engine.Engine, args []string, f map[string]string) (any, string, []model.Warning, error) {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	var rest []string
	if len(args) > 1 {
		rest = args[1:]
	}
	switch sub {
	case "list":
		res, err := e.AdapterList()
		return res, "", nil, err
	case "save":
		raw, err := adapterPayload(f)
		if err != nil {
			return nil, "", nil, err
		}
		res, err := e.AdapterSave(raw)
		return res, "", nil, err
	case "show", "test":
		if len(rest) == 0 {
			return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "tool adapter " + sub + " <id>"}
		}
		var res any
		var err error
		if sub == "show" {
			res, err = e.AdapterShow(rest[0])
		} else {
			res, err = e.AdapterTest(rest[0])
		}
		return res, "", nil, err
	case "remove":
		if len(rest) == 0 {
			return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "tool adapter remove <id> [--force]"}
		}
		res, err := e.AdapterRemove(rest[0], f["--force"] == "true")
		return res, "", nil, err
	case "restore":
		if len(rest) == 0 {
			return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "tool adapter restore <id>"}
		}
		res, err := e.AdapterRestore(rest[0])
		return res, "", nil, err
	}
	return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "usage: skillm tool adapter <list|show|save|test|remove|restore> [args]"}
}

func adapterPayload(f map[string]string) ([]byte, error) {
	if p := f["--file"]; p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, &engine.BizError{Code: codes.Usage, Msg: fmt.Sprintf("cannot read %s: %v", p, err)}
		}
		return b, nil
	}
	if s := f["--b64"]; s != "" {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, &engine.BizError{Code: codes.Usage, Msg: "invalid base64 adapter payload"}
		}
		return b, nil
	}
	return nil, &engine.BizError{Code: codes.Usage, Msg: "tool adapter save --file <adapter.json> | --b64 <base64>"}
}
