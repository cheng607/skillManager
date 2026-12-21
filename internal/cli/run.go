// Package cli holds the single implementation of every skillm action. The core
// command, the desktop shell and the local web shell all call Run in-process,
// so the GUI can do exactly what the CLI does without spawning a second binary.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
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
//
// A panic inside a command is contained here rather than reaching the host:
// the desktop shell links this package into its own process, so an unrecovered
// panic would take the window down with it, and the web shell would only see a
// dead child process. Converting it into the normal error envelope keeps every
// caller on one contract — one JSON line on stdout, always.
func Run(argv []string, opt Options) int {
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Err == nil {
		opt.Err = io.Discard
	}
	return runBuffered(opt, func(o Options) int { return runner{opt: o}.run(argv) })
}

// runBuffered holds stdout until the command finishes, so a panic that happens
// after a result was already written cannot leave two lines (or half a line) on
// the stream every shell parses. Nothing streams on stdout — progress goes to
// stderr — so buffering costs one result and buys the invariant.
func runBuffered(opt Options, fn func(Options) int) int {
	var buf bytes.Buffer
	inner := opt
	inner.Out = &buf
	code, panicked := guardPanics(inner, fn)
	if panicked != nil {
		buf.Reset()
		writePanic(opt, panicked)
	}
	_, _ = opt.Out.Write(buf.Bytes())
	return code
}

// guardPanics runs one command and reports a panic instead of letting it
// escape. It returns the panic value so the caller can replace whatever the
// command had already written.
func guardPanics(opt Options, fn func(Options) int) (code int, panicked any) {
	defer func() {
		if r := recover(); r != nil {
			panicked = r
			code = engine.ExitFailure
		}
	}()
	return fn(opt), nil
}

// writePanic reports a caught panic: the stack to stderr (where a shell shows
// it verbatim, and where it stays out of the JSON contract) and the ordinary
// envelope to stdout.
func writePanic(opt Options, panicked any) {
	fmt.Fprintf(opt.Err, "panic: %v\n%s", panicked, debug.Stack())
	res := model.Result{
		OK: false,
		Error: &model.ErrorInfo{
			Code: codes.Internal,
			Msg:  fmt.Sprintf("内部错误，命令已中止（%v）", panicked),
		},
	}
	if b, err := json.Marshal(res); err == nil {
		fmt.Fprintln(opt.Out, string(b))
	}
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

// commandRow is one line of `help commands --json`: the machine-readable face of
// the registry, so a script or the web shell can enumerate the CLI instead of
// carrying a copy of the list.
type commandRow struct {
	Path []string `json:"path"`
	Syn  string   `json:"syn"`
	Plan bool     `json:"plan,omitempty"`
}

type commandsOut struct {
	Commands []commandRow `json:"commands"`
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

// printCommands serves `skillm help commands`: the registry itself. Text for
// humans, the same rows as JSON for scripts — neither can list a command the
// binary does not have.
func (r runner) printCommands(asJSON bool) int {
	if asJSON {
		list := make([]commandRow, 0, len(registry))
		for i := range registry {
			c := &registry[i]
			list = append(list, commandRow{Path: c.path, Syn: c.syn, Plan: c.planRequired()})
		}
		r.emit(model.Result{OK: true, Data: commandsOut{Commands: list}})
		return engine.ExitOK
	}
	fmt.Fprintln(r.opt.Out, commandsPage())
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
		if len(path) == 1 && path[0] == "commands" {
			return r.printCommands(flags["--json"] == "true")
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
	"--json": true, "--move": true, "--replace": true, "--force": true, "--delete-old": true,
	"--git": true, "--dry-run": true, "--yes": true, "--help": true,
	"--here": true, "--version": true,
}

var valueFlags = map[string]bool{
	"--path": true, "--as": true, "--skill": true, "--tool": true, "--plan": true,
	"--color": true, "--desc": true, "--to": true, "--ref": true, "--skills": true,
	"--op": true, "--file": true, "--b64": true, "--group": true, "--state": true,
	"--q": true, "--paths": true,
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

// dispatch resolves the typed words against the command registry and runs the
// handler it finds. Everything command-specific lives in registry.go/handlers.go;
// what stays here is the two rules that apply to every command: an `apply` needs
// --plan, and an unknown word is a usage error.
func dispatch(e *engine.Engine, args []string, f map[string]string) (any, string, []model.Warning, error) {
	if len(args) == 0 {
		return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "缺少命令（skillm --help 查看全部命令）"}
	}
	cmd, rest, err := resolve(args)
	if err != nil {
		return nil, "", nil, err
	}
	// Every `apply` takes --plan; none can work without it. Checked once here so
	// a missing (or empty) value is reported as a usage error naming the command,
	// instead of bubbling up as a stale plan.
	if cmd.planRequired() && strings.TrimSpace(f["--plan"]) == "" {
		be := &engine.BizError{
			Code: codes.Usage,
			Msg:  fmt.Sprintf("%s 需要 --plan <id>", cmd.key()),
		}
		be.Hint = cmd.planHint + "；`skillm plan list` 可查当前未使用的计划"
		return nil, "", nil, be
	}
	return cmd.run(e, call{path: cmd.path, rest: rest, flags: f})
}
