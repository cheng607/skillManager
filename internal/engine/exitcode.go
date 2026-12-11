package engine

import (
	"strings"

	"skillm/internal/codes"
)

// Exit codes are part of the public CLI contract: scripts and the GUI shells
// branch on them. The numeric values live in internal/codes, next to the codes
// that choose them; these aliases keep the engine-facing names stable.
const (
	ExitOK         = codes.ExitOK         // success
	ExitFailure    = codes.ExitFailure    // business failure; state is unchanged or unchanged by design
	ExitUsage      = codes.ExitUsage      // bad arguments, unknown flag or command
	ExitNeedsHuman = codes.ExitNeedsHuman // drift, conflict or unfinished transaction: a human must decide
)

// ExitCode maps an error code to its process exit status. Registered codes use
// the class declared in the registry, so "needs a human" is a property of the
// code rather than a suffix guess. Unknown codes — raised by a future package,
// or by a caller building its own message — fall back to the drift/occupied
// heuristic instead of silently becoming exit 1.
func ExitCode(code string) int {
	if code == "" {
		return ExitOK
	}
	if info, ok := codes.Lookup(codes.Code(code)); ok {
		return info.Exit
	}
	if strings.Contains(code, "DRIFT") || strings.Contains(code, "OCCUPIED") {
		return ExitNeedsHuman
	}
	return ExitFailure
}

// ExitCodeTable is the human-readable contract printed by `skillm help exits`.
func ExitCodeTable() []string {
	return []string{
		"0  成功",
		"1  业务失败（参数合法但操作不成立，状态未变）",
		"2  用法错误（未知命令/flag、缺参数）",
		"3  需要人工干预：状态漂移、目标被占用、回读校验失败、有待恢复事务",
	}
}
