package engine

import "strings"

// Exit codes are part of the public CLI contract: scripts and the GUI shells
// branch on them, so they are defined once here instead of being inferred at
// every call site.
const (
	ExitOK         = 0 // success
	ExitFailure    = 1 // business failure; the state is unchanged or unchanged by design
	ExitUsage      = 2 // bad arguments, unknown flag or command
	ExitNeedsHuman = 3 // state drift, conflict or unfinished transaction: a human must decide
)

// needsHuman lists the codes where retrying the same command cannot help: the
// disk, the ledger and the plan disagree, or a previous run never finished.
// They are surfaced as exit 3 so automation stops instead of looping.
var needsHuman = map[string]bool{
	"E_PLAN_STALE":           true, // plan was consumed or produced against another state
	"E_RECOVERY_PENDING":     true, // an unfinished transaction blocks writes
	"E_PRECHECK_FAILED":      true, // target occupied or state moved since the plan
	"E_VERIFY_FAILED":        true, // read-back disagreed with the plan
	"E_LOCKED":               true, // another process holds the write lock
	"E_REPO_MISMATCH":        true, // config points at a different repository
	"E_UNSUPPORTED_LOCATION": true, // current location cannot host the chosen layout
	"E_LEDGER_DRIFT":         true,
	"E_FILE_DRIFT":           true,
	"E_LINK_DRIFT":           true,
	"E_LINK_OCCUPIED":        true,
	"E_PATH_OCCUPIED":        true,
	"E_LINK_MISSING":         true,
}

// ExitCode maps an error code to its process exit status.
func ExitCode(code string) int {
	switch {
	case code == "":
		return ExitOK
	case code == "E_USAGE":
		return ExitUsage
	case needsHuman[code]:
		return ExitNeedsHuman
	case strings.Contains(code, "DRIFT"), strings.Contains(code, "OCCUPIED"):
		return ExitNeedsHuman
	default:
		return ExitFailure
	}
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
