// Package version carries the build identity. The values are injected at link
// time by build.sh; the VERSION file at the repo root is the single source of
// truth for the number, and version_test.go keeps the build-time copies honest.
package version

import "runtime"

// Injected via -X skillm/internal/version.<Name>=… . "dev" means a plain
// `go build` / `go test` binary that never went through build.sh.
var (
	Version = "dev"
	Commit  = "unknown"
	BuiltAt = "unknown"
)

// Info is the stable shape both the CLI and the shells print.
func Info() map[string]any {
	return map[string]any{
		"version": Version,
		"commit":  Commit,
		"builtAt": BuiltAt,
		"go":      runtime.Version(),
		"os":      runtime.GOOS,
		"arch":    runtime.GOARCH,
	}
}

// String is the one-line form: "0.2.0 (abc1234, 2026-12-11T02:30:00Z)".
// A binary built outside build.sh has no commit or date, so it prints just the
// number instead of two "unknown" placeholders.
func String() string {
	if Commit == "unknown" && BuiltAt == "unknown" {
		return Version
	}
	return Version + " (" + Commit + ", " + BuiltAt + ")"
}
