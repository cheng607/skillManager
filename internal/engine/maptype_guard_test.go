// Guard: command results are typed structs. A map[string]any in the result
// path is how the previous version let a typo become a silently missing field,
// so the only accepted uses are the ones listed below, each with its reason.
package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// allowedMaps are the places where a string-keyed map is the honest type. The
// match is on the trimmed source line, so an exception is visible in review
// instead of hidden behind a file-level exemption.
var allowedMaps = []struct {
	file string // path relative to the engine package
	line string // substring of the trimmed source line
	why  string
}{
	{"engine.go", "Tree     map[string]any", "frontmatter 是一段 YAML，键由用户文件决定"},
	{"engine.go", "Tree: map[string]any{}", "同上：初始化那个 YAML 树"},
	{"out.go", "FrontmatterTree map[string]any", "对外原样输出那棵 YAML 树"},
	{"../cli/run.go", `obj := map[string]any{}`, "把任意已类型化的结果合并上 dryRun，这是 JSON 合并本身"},
	{"../model/model.go", "UI       map[string]any", "config.json 的 ui 段由前端自己定义，core 不解释"},
}

// mapTypeFiles are the packages whose result path must stay typed.
var mapTypeFiles = []string{".", "../cli", "../model"}

func TestNoUntypedResultMaps(t *testing.T) {
	for _, dir := range mapTypeFiles {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, en := range entries {
			name := en.Name()
			if en.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(dir, name))
			checkFileForUntypedMaps(t, rel)
		}
	}
}

func checkFileForUntypedMaps(t *testing.T, rel string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	src, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	lines := strings.Split(string(src), "\n")

	ast.Inspect(f, func(n ast.Node) bool {
		mt, ok := n.(*ast.MapType)
		if !ok {
			return true
		}
		key, ok := mt.Key.(*ast.Ident)
		if !ok || key.Name != "string" {
			return true
		}
		// Only the "anything" value counts; map[string]string is a real type.
		val, ok := mt.Value.(*ast.Ident)
		if !ok || val.Name != "any" {
			return true
		}
		pos := fset.Position(mt.Pos())
		text := ""
		if pos.Line-1 < len(lines) {
			text = strings.TrimSpace(lines[pos.Line-1])
		}
		for _, a := range allowedMaps {
			if a.file == rel && strings.Contains(text, a.line) {
				return true
			}
		}
		t.Errorf("%s:%d 用了 map[string]any：%s\n"+
			"命令结果请用 out.go 里的结构体；确属动态数据（YAML 树、前端自有配置、任意 JSON 合并）"+
			"才可例外，并把理由写进 allowedMaps。", rel, pos.Line, text)
		return true
	})
}
