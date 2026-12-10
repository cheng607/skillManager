// skillm-desktop is the native shell. It owns no repository logic: every
// action is forwarded to skillm.exe via Exec, so the GUI can do exactly what
// the CLI can. The same web/ assets are also served by cmd/skillmui.
package main

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:web
var assets embed.FS

// App exposes only the two methods the design allows.
type App struct {
	ctx    context.Context
	core   string
	mu     sync.Mutex
	events map[string][]map[string]any
}

// Exec forwards argv to the core binary and returns its single JSON result.
// Business errors stay in the result envelope (ok:false) rather than Go error.
func (a *App) Exec(argv []string) (map[string]any, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("argv is required")
	}
	args := append(append([]string{}, argv...), "--json")
	cmd := exec.Command(a.core, args...)
	cmd.Env = os.Environ()
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// Stream core NDJSON events to the frontend while it works. The default
	// 64KB token limit can hang cmd.Wait() on one very long audit line.
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var stderrTail []string
	for sc.Scan() {
		line := sc.Text()
		stderrTail = append(stderrTail, line)
		if len(stderrTail) > 8 {
			stderrTail = stderrTail[len(stderrTail)-8:]
		}
		var ev map[string]any
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if tid, ok := ev["taskId"].(string); ok && tid != "" {
			a.mu.Lock()
			if a.events == nil {
				a.events = map[string][]map[string]any{}
			}
			a.events[tid] = append(a.events[tid], ev)
			if len(a.events[tid]) > 400 {
				a.events[tid] = a.events[tid][len(a.events[tid])-400:]
			}
			// Cap the number of buffered tasks as well: unbounded task ids
			// (every preview/plan mints one) leak memory over a long session.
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
			a.mu.Unlock()
		}
		if a.ctx != nil {
			wailsruntime.EventsEmit(a.ctx, "skillm:event", ev)
		}
	}
	waitErr := cmd.Wait()
	out, _ := io.ReadAll(&stdout)
	// Business failures are a normal result envelope on stdout even though the
	// core exits non-zero. Parse it before looking at the exit status, otherwise
	// the GUI only sees a bare "exit status 3".
	var result map[string]any
	if err := json.Unmarshal(out, &result); err == nil {
		return result, nil
	}
	if waitErr != nil {
		msg := strings.TrimSpace(strings.Join(stderrTail, "\n"))
		if msg == "" {
			msg = waitErr.Error()
		}
		return map[string]any{
			"ok": false, "error": map[string]any{"code": "E_CORE", "msg": msg},
		}, nil
	}
	return nil, fmt.Errorf("core returned non-JSON: %w", io.EOF)
}

// Subscribe returns buffered structured events for one task, so the UI can
// catch up if it attached after an event fired.
func (a *App) Subscribe(taskID string) []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.events == nil {
		return []map[string]any{}
	}
	evs := a.events[taskID]
	out := make([]map[string]any, len(evs))
	copy(out, evs)
	return out
}

func (a *App) CorePath() string { return a.core }

// startup wires the context and advertises readiness to the frontend.
func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func findCore() (string, error) {
	if v := os.Getenv("SKILLM_CORE"); v != "" {
		return v, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "skillm.exe"),
		filepath.Join(dir, "skillm"),
		filepath.Join(dir, "..", "bin", "skillm.exe"),
		filepath.Join(dir, "..", "bin", "skillm"),
		filepath.Join(".", "bin", "skillm.exe"),
		filepath.Join(".", "bin", "skillm"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	if runtime.GOOS == "windows" {
		return "", fmt.Errorf("skillm.exe not found; looked in %s", strings.Join(candidates, ", "))
	}
	return "", fmt.Errorf("core not found")
}

func main() {
	core, err := findCore()
	if err != nil {
		fatal("skillm 启动失败", err)
	}
	app := &App{core: core}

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
		fmt.Fprintln(os.Stderr, "desktop: starting wails.Run, core=", core)
	}
	err = wails.Run(&options.App{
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
