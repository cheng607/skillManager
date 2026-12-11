// Command skillmui is the local-web shell (the "escape hatch" in the design).
// It never touches the repository directly: every action spawns skillm.exe and
// returns its JSON, so its capabilities are exactly the CLI's capabilities.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"skillm/internal/cli"
	"skillm/internal/codes"
	"strings"
	"time"
)

type request struct {
	Argv []string `json:"argv"`
}

// allowedCommands used to live here as a hand-maintained group/subcommand map.
// It now comes from internal/cli's registry (see cli.UIAllowed): the shell and
// the CLI answer "is this a command?" from one table.

// forbiddenFlags are flags the UI never sends but which change state in ways
// the operator should only do from the CLI (destructive or policy overrides).
var forbiddenFlags = map[string]bool{
	"--force": true,
}

const maxRequestBytes = 1 << 20 // 1 MiB is plenty for a JSON argv array
const coreTimeout = 10 * time.Minute

func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// isLoopbackHost reports whether addr binds only to the local machine.
func isLoopbackHost(host string) bool {
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// validateArgv enforces the command whitelist and forbidden flags.
//
// The whitelist is not a copy of the CLI's command list: it asks internal/cli,
// so the shell can drive exactly what the CLI registers, and a new command is
// reachable from the UI without a second edit. Commands that can move or delete
// the whole repository carry noUI in the registry and are refused here. The
// only thing this file still decides on its own is which *flags* the UI may
// send — --force changes state the operator should choose from the CLI.
func validateArgv(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("argv is required")
	}
	if err := cli.UIAllowed(argv); err != nil {
		return err
	}
	for _, a := range argv {
		if forbiddenFlags[a] || strings.HasPrefix(a, "--force=") {
			return fmt.Errorf("flag not allowed")
		}
	}
	return nil
}

func main() {
	addr := "127.0.0.1:17321"
	if v := os.Getenv("SKILLM_UI_ADDR"); v != "" {
		addr = v
	}
	// Refuse an exposed bind unless the operator opted into a bearer token.
	// Without this, any host on the LAN could drive repo/skill writes.
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid SKILLM_UI_ADDR:", err)
		os.Exit(1)
	}
	token := os.Getenv("SKILLM_UI_TOKEN")
	if !isLoopbackHost(host) && token == "" {
		fmt.Fprintln(os.Stderr, "refusing non-loopback bind without SKILLM_UI_TOKEN")
		os.Exit(1)
	}
	if token == "" {
		token = randomToken()
		fmt.Fprintln(os.Stderr, "skillm ui bearer token:", token)
	}
	core, err := corePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "core not found:", err)
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/exec", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		reject := func(code codes.Code, msg string, status int) {
			b, _ := json.Marshal(map[string]any{"ok": false, "error": map[string]any{"code": code, "msg": msg}})
			w.WriteHeader(status)
			w.Write(b)
		}
		if r.Method != http.MethodPost {
			reject(codes.Usage, "POST required", http.StatusMethodNotAllowed)
			return
		}
		// Origin/Host checks stop a web page from driving the local API via
		// the browser (CSRF / DNS rebinding). Non-browser clients have no
		// Origin and must present the bearer token instead.
		origin := r.Header.Get("Origin")
		if origin != "" {
			expected := "http://" + r.Host
			if !strings.EqualFold(origin, expected) && !strings.EqualFold(origin, "https://"+r.Host) {
				reject(codes.Forbidden, "origin not allowed", http.StatusForbidden)
				return
			}
		}
		presented := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
			reject(codes.Forbidden, "bearer token required", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Argv) == 0 {
			reject(codes.Usage, "argv is required", http.StatusBadRequest)
			return
		}
		if err := validateArgv(req.Argv); err != nil {
			reject(codes.Usage, err.Error(), http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), coreTimeout)
		defer cancel()
		argv := append(append([]string{}, req.Argv...), "--json")
		cmd := exec.CommandContext(ctx, core, argv...)
		cmd.Env = os.Environ()
		stderr, err := cmd.StderrPipe()
		if err != nil {
			http.Error(w, `{"ok":false,"error":{"code":"E_CORE","msg":"stderr pipe"}}`, http.StatusInternalServerError)
			return
		}
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Start(); err != nil {
			http.Error(w, `{"ok":false,"error":{"code":"E_CORE","msg":"start failed"}}`, http.StatusInternalServerError)
			return
		}
		events := []map[string]any{}
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		var stderrTail []string
		for sc.Scan() {
			stderrTail = append(stderrTail, sc.Text())
			if len(stderrTail) > 8 {
				stderrTail = stderrTail[len(stderrTail)-8:]
			}
			var ev map[string]any
			if json.Unmarshal(sc.Bytes(), &ev) == nil {
				events = append(events, ev)
			}
		}
		waitErr := cmd.Wait()
		out, _ := io.ReadAll(&stdout)

		var result map[string]any
		if json.Unmarshal(out, &result) != nil {
			if waitErr != nil {
				msg := strings.TrimSpace(strings.Join(stderrTail, "\n"))
				if msg == "" {
					msg = waitErr.Error()
				}
				result = map[string]any{
					"ok": false, "error": map[string]any{
						"code": codes.Core, "msg": msg,
					},
				}
			} else {
				result = map[string]any{
					"ok": false, "error": map[string]any{
						"code": codes.Core, "msg": "core returned non-JSON",
					},
				}
			}
		}
		if len(events) > 0 {
			result["events"] = events
		}
		b, _ := json.Marshal(result)
		w.Write(b)
	})

	webDir, err := findWeb()
	if err != nil {
		fmt.Fprintln(os.Stderr, "web assets not found:", err)
		os.Exit(1)
	}
	// 静态资源随每次构建变化，一律禁止缓存：否则浏览器会拿旧的 index.html /
	// style.css 把新界面挡住，看起来像「改了没生效」。桌面壳内嵌资源没有这个问题，
	// 但它和 http 壳共用同一份 web/，行为要一致。
	static := http.FileServer(http.Dir(webDir))
	tokenMeta := []byte(`<meta name="skillm-token" content="` + token + `">`)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.ToLower(path.Ext(r.URL.Path)) {
		case "", ".html", ".js", ".css", ".json", ".svg", ".png":
			w.Header().Set("Cache-Control", "no-store")
		}
		// Only the entry document gets the token. Injecting it as a meta tag
		// keeps it same-origin: a cross-site page cannot read it, so it cannot
		// forge the bearer header the /api/exec handler requires.
		p := strings.TrimSuffix(path.Clean(r.URL.Path), "/")
		if p == "" || p == "/index.html" {
			b, err := os.ReadFile(filepath.Join(webDir, "index.html"))
			if err == nil {
				b = bytes.Replace(b, []byte("</head>"), append(tokenMeta, []byte("</head>")...), 1)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Write(b)
				return
			}
		}
		static.ServeHTTP(w, r)
	}))

	fmt.Printf("skillm ui → http://%s\ncore → %s\nweb → %s\n", addr, core, webDir)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func findWeb() (string, error) {
	if v := os.Getenv("SKILLM_WEB"); v != "" {
		return v, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "web"),
		filepath.Join(dir, "..", "web"),
		filepath.Join(dir, "..", "..", "web"),
		filepath.Join(".", "web"),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(filepath.Join(c, "index.html")); err == nil && !fi.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("looked in %s", strings.Join(candidates, ", "))
}

func corePath() (string, error) {
	if v := os.Getenv("SKILLM_CORE"); v != "" {
		return v, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	// 构建产物的布局：bin/dev/skillmui.exe 找 bin/cli/skillm.exe；直接放在
	// 源码树里 `go run` 时则回落到 bin/ 或 ./bin/。桌面壳不走这条路 ——
	// internal/cli 已经链进 SkillM.exe，不需要第二个二进制。
	candidates := []string{
		filepath.Join(dir, "skillm.exe"),
		filepath.Join(dir, "skillm"),
		filepath.Join(dir, "..", "cli", "skillm.exe"),
		filepath.Join(dir, "..", "bin", "skillm.exe"),
		filepath.Join(dir, "bin", "skillm.exe"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	if runtime.GOOS == "windows" {
		return "", fmt.Errorf("looked in %s", strings.Join(candidates, ", "))
	}
	return "", fmt.Errorf("core not found")
}
