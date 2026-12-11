package codes

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The registry is only worth having if a new code cannot sneak in half-way.
// A typo'd literal in a call site used to compile fine and then map to exit 1,
// so the three tests below are the enforcement, not the documentation.
func TestRegistryIsWellFormed(t *testing.T) {
	seen := map[Code]bool{}
	for i, info := range All() {
		if seen[info.Code] {
			t.Fatalf("第 %d 行的 %s 重复登记", i, info.Code)
		}
		seen[info.Code] = true
		if info.Desc == "" {
			t.Fatalf("%s 缺少含义说明", info.Code)
		}
		if info.Fix == "" {
			t.Fatalf("%s 缺少处置建议", info.Code)
		}
		switch {
		case strings.HasPrefix(string(info.Code), "E_"):
			if info.Exit != ExitFailure && info.Exit != ExitUsage && info.Exit != ExitNeedsHuman {
				t.Fatalf("%s 的退出码 %d 非法：E_ 只能是 1/2/3", info.Code, info.Exit)
			}
		case strings.HasPrefix(string(info.Code), "W_"):
			if info.Exit != ExitOK {
				t.Fatalf("%s 的退出码是 %d：W_ 不该改变退出码", info.Code, info.Exit)
			}
		default:
			t.Fatalf("%s 既不是 E_ 也不是 W_", info.Code)
		}
	}
}

// Every code that a production file can raise must be registered. Comments and
// raw JSON documents are ignored by the AST walk; only string literals that are
// exactly one code count. Tests are skipped so fixtures can use fake codes on
// purpose.
func TestNoUnregisteredCodeLiterals(t *testing.T) {
	root := filepath.Join("..", "..")
	pat := regexp.MustCompile(`^(E|W)_[A-Z0-9_]+$`)
	found := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".workbuddy", "bin", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return perr
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, uerr := strconv.Unquote(lit.Value)
			if uerr != nil || !pat.MatchString(val) {
				return true
			}
			found++
			if !Known(Code(val)) {
				t.Errorf("%s：字面量 %q 未在 internal/codes 登记", fset.Position(lit.Pos()), val)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("没有扫到任何裸字面量，说明扫描失效了（全部换成了常量？也请确认路径）")
	}
}

// The table in 技术方案 §8 is generated from this registry. Comparing the rows
// both ways is what keeps the doc from drifting: adding a code without a row
// fails here, and so does documenting a row that no longer exists.
func TestDocsTableMatchesRegistry(t *testing.T) {
	const doc = "../../docs/技术方案.md"
	body, err := os.ReadFile(filepath.Join(doc))
	if err != nil {
		t.Fatal(err)
	}
	section := section8(t, string(body))

	wantE, wantW := map[Code]string{}, map[Code]string{}
	for _, info := range All() {
		if info.Code.IsWarning() {
			wantW[info.Code] = rowW(info)
			continue
		}
		wantE[info.Code] = rowE(info)
	}

	gotE, gotW := parseRows(t, section)

	for code, want := range wantE {
		got, ok := gotE[code]
		if !ok {
			t.Errorf("§8 缺少失败码 %s；应补：%s", code, want)
			continue
		}
		if got != want {
			t.Errorf("§8 的 %s 与登记表不一致：\n  文档：%s\n  登记：%s", code, got, want)
		}
	}
	for code := range gotE {
		if _, ok := wantE[code]; !ok {
			t.Errorf("§8 写了 %s，但登记表里没有", code)
		}
	}
	for code, want := range wantW {
		got, ok := gotW[code]
		if !ok {
			t.Errorf("§8 缺少提示码 %s；应补：%s", code, want)
			continue
		}
		if got != want {
			t.Errorf("§8 的 %s 与登记表不一致：\n  文档：%s\n  登记：%s", code, got, want)
		}
	}
	for code := range gotW {
		if _, ok := wantW[code]; !ok {
			t.Errorf("§8 写了 %s，但登记表里没有", code)
		}
	}

	// Show the generated block on failure so the fix is copy-paste, not guess.
	if t.Failed() {
		t.Logf("\n可直接替换 §8 的两张表：\n\n%s", generatedTables())
	}
}

func rowE(i Info) string {
	return strings.Join([]string{i.Desc, i.Fix, strconv.Itoa(i.Exit)}, "|")
}

func rowW(i Info) string {
	return strings.Join([]string{i.Desc, i.Fix}, "|")
}

func section8(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "## 8 错误码")
	if start < 0 {
		t.Fatal("技术方案.md 里找不到 `## 8 错误码`")
	}
	rest := body[start+len("## 8 错误码"):]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// parseRows reads the two markdown tables in §8. A row is any line whose first
// cell is a code in backticks; everything else (headers, prose) is ignored.
func parseRows(t *testing.T, section string) (map[Code]string, map[Code]string) {
	t.Helper()
	e, w := map[Code]string{}, map[Code]string{}
	for _, line := range strings.Split(section, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 3 {
			t.Fatalf("§8 的这一行列数不足：%s", line)
		}
		code := Code(strings.Trim(strings.TrimSpace(cells[0]), "`"))
		rest := make([]string, 0, len(cells)-1)
		for _, c := range cells[1:] {
			rest = append(rest, strings.TrimSpace(c))
		}
		switch {
		case strings.HasPrefix(string(code), "W_"):
			if len(rest) != 2 {
				t.Fatalf("§8 的 %s 应为 3 列（码/含义/处置），实际：%s", code, line)
			}
			w[code] = strings.Join(rest, "|")
		default:
			if len(rest) != 3 {
				t.Fatalf("§8 的 %s 应为 4 列（码/含义/处置/退出码），实际：%s", code, line)
			}
			e[code] = strings.Join(rest, "|")
		}
	}
	return e, w
}

func generatedTables() string {
	var b strings.Builder
	b.WriteString("| 码 | 含义 | UI 处置 | 退出码 |\n|---|---|---|---|\n")
	for _, info := range All() {
		if info.Code.IsWarning() {
			continue
		}
		b.WriteString("| `" + string(info.Code) + "` | " + info.Desc + " | " + info.Fix + " | " +
			strconv.Itoa(info.Exit) + " |\n")
	}
	b.WriteString("\n| 码 | 含义 | UI 处置 |\n|---|---|---|\n")
	for _, info := range All() {
		if !info.Code.IsWarning() {
			continue
		}
		b.WriteString("| `" + string(info.Code) + "` | " + info.Desc + " | " + info.Fix + " |\n")
	}
	return b.String()
}
