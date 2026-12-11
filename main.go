// skillm-desktop is the native shell. Actions are not forwarded to a second
// binary: internal/cli is linked into this executable, so the GUI can do exactly
// what the CLI can while shipping as one file. The same web/ assets are also
// served by cmd/skillmui for browser-side development.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"skillm/internal/cli"
	"skillm/internal/codes"
	"skillm/internal/model"
)

//go:embed all:web
var assets embed.FS

// App exposes only the two methods the design allows.
type App struct {
	ctx    context.Context
	mu     sync.Mutex
	events map[string][]model.Event
}

// Exec runs one action in this process and returns its single JSON result.
// Business errors stay in the result envelope (ok:false) rather than Go error.
//
// The return type stays a map on purpose: this is the Wails bridge, and every
// command contributes a different set of top-level keys to the same envelope.
// Typed results end at internal/cli (see internal/engine/out.go); past this
// point the payload is JSON in transit, and the frontend, not this file,
// decides what a field means.
func (a *App) Exec(argv []string) (map[string]any, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("argv is required")
	}
	args := append(append([]string{}, argv...), "--json")

	var stdout, stderr bytes.Buffer
	emit := func(ev model.Event) {
		a.remember(ev)
		if a.ctx != nil {
			wailsruntime.EventsEmit(a.ctx, "skillm:event", ev)
		}
	}
	// A panic in one action must not take the window down with it: the core is
	// part of this process, so cli.Run recovers it and returns the usual error
	// envelope instead. That guard lives in internal/cli (shared with the CLI
	// and the web shell) rather than here, so all three hosts behave alike.
	code := cli.Run(args, cli.Options{Out: &stdout, Err: &stderr, Emit: emit})

	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err == nil {
		return result, nil
	}
	if code != 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = fmt.Sprintf("core exited with %d", code)
		}
		return map[string]any{
			"ok": false, "error": map[string]any{"code": codes.Core, "msg": msg},
		}, nil
	}
	return nil, fmt.Errorf("core returned non-JSON output")
}

// remember buffers recent events per task so a late-attaching UI can catch up.
func (a *App) remember(ev model.Event) {
	tid := ev.TaskID
	if tid == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.events == nil {
		a.events = map[string][]model.Event{}
	}
	a.events[tid] = append(a.events[tid], ev)
	if len(a.events[tid]) > 400 {
		a.events[tid] = a.events[tid][len(a.events[tid])-400:]
	}
	// Cap the number of buffered tasks too: every preview/plan mints one, so
	// unbounded ids would leak memory over a long session.
	if len(a.events) > 64 {
		for k := range a.events {
			if k != tid {
				delete(a.events, k)
			}
			if len(a.events) <= 64 {
				break
			}
		}
	}
}

// Subscribe returns buffered structured events for one task, so the UI can
// catch up if it attached after an event fired.
func (a *App) Subscribe(taskID string) []model.Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.events == nil {
		return []model.Event{}
	}
	evs := a.events[taskID]
	out := make([]model.Event, len(evs))
	copy(out, evs)
	return out
}

// startup wires the context and advertises readiness to the frontend.
func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func main() {
	app := &App{}

	// Wails 把窗口类图标写死成系统占位图，得在窗口出现后自己覆盖（见 icon_windows.go）。
	installWindowIcon()

	// Headless self-test: exercises the exact Exec bridge used by the GUI.
	if os.Getenv("SKILLM_DESKTOP_SELFTEST") == "1" {
		res, err := app.Exec([]string{"doctor"})
		if err != nil {
			fmt.Fprintln(os.Stderr, "selftest error:", err)
			os.Exit(1)
		}
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
		return
	}

	if os.Getenv("SKILLM_DESKTOP_DEBUG") == "1" {
		fmt.Fprintln(os.Stderr, "desktop: starting wails.Run, core=in-process")
	}
	err := wails.Run(&options.App{
		Title:            "skillm · skill 仓库",
		Width:            1120,
		Height:           720,
		MinWidth:         880,
		MinHeight:        560,
		Assets:           assets,
		OnStartup:        app.startup,
		Bind:             []any{app},
		BackgroundColour: &options.RGBA{R: 250, G: 250, B: 248, A: 255},
	})
	if err != nil {
		fatal("skillm 窗口启动失败", err)
	}
	if os.Getenv("SKILLM_DESKTOP_DEBUG") == "1" {
		fmt.Fprintln(os.Stderr, "desktop: wails.Run returned cleanly")
	}
}
