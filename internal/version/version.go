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
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	BuiltAt string `json:"builtAt"`
	Go      string `json:"go"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

// Get fills Info from the linked-in values and the running toolchain.
func Get() Info {
	return Info{
		Version: Version,
		Commit:  Commit,
		BuiltAt: BuiltAt,
		Go:      runtime.Version(),
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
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
