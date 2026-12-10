// Scalar rendering is the write-side counterpart of Parse. Anything
// user-supplied (a skill name, a --desc string) ends up inside a SKILL.md
// header, and writing it raw is a YAML injection: a description containing
// "\n---\nname: evil" would close the header early and re-declare the name.
// Scalar picks the safest form that still reads back as the same string.
package frontmatter

import (
	"strconv"
	"strings"
)

// Clean normalises a value before it is stored in a header: CRLF becomes LF and
// invisible control characters become spaces. Callers use it so the value they
// keep in memory is exactly the value a parser will later read back.
func Clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			// A lone CR or DEL has no display value and only risks confusing a
			// human reading meta.json.
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Scalar renders v as a YAML scalar that Parse reads back unchanged.
//
// Preference order: plain (most readable), literal block (multi-line text keeps
// its line breaks), double-quoted (always correct, used when the value could be
// mistaken for structure).
func Scalar(v string) string {
	v = Clean(v)
	if v == "" {
		return `""`
	}
	if !strings.Contains(v, "\n") && plainSafe(v) {
		return v
	}
	if strings.Contains(v, "\n") && blockSafe(v) {
		return literalBlock(v)
	}
	return doubleQuote(v)
}

// plainSafe reports whether v can be written as an unquoted scalar. The rules
// are conservative on purpose: quoting something harmless costs nothing, while
// quoting too little breaks the document.
func plainSafe(v string) bool {
	if v != strings.TrimSpace(v) {
		return false
	}
	switch v[0] {
	// Leading indicators start a sequence, mapping, comment, anchor, tag or
	// block scalar in YAML proper.
	case '-', '?', ':', ',', '[', ']', '{', '}', '#', '&', '*', '!', '|', '>',
		'\'', '"', '%', '@', '`':
		return false
	}
	if strings.Contains(v, ": ") || strings.HasSuffix(v, ":") || strings.Contains(v, " #") {
		return false
	}
	switch strings.ToLower(v) {
	// Booleans and nulls: a plain "true" would come back as a bool, and older
	// YAML readers also treat yes/no/on/off that way.
	case "~", "null", "true", "false", "yes", "no", "on", "off":
		return false
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return false
	}
	return true
}

// blockSafe reports whether v survives a literal block without ambiguity.
func blockSafe(v string) bool {
	for _, line := range strings.Split(v, "\n") {
		// Indented document markers would end the header for any reader that
		// trims before comparing (our own splitBlock used to).
		switch strings.TrimSpace(line) {
		case "---", "...":
			return false
		}
		// Trailing blanks are legal but invisible, and plenty of tools strip
		// them silently; keeping them would make the value unstable.
		if line != strings.TrimRight(line, " \t") && line != "" {
			return false
		}
	}
	return true
}

// literalBlock renders multi-line text with | chomping that reproduces the
// exact number of trailing newlines.
func literalBlock(v string) string {
	trailing := len(v) - len(strings.TrimRight(v, "\n"))
	body := strings.TrimRight(v, "\n")
	lines := strings.Split(body, "\n")

	var b strings.Builder
	switch {
	case trailing == 0:
		b.WriteString("|-")
	case trailing == 1:
		b.WriteString("|")
	default:
		// '+' keeps every trailing break; the parser adds one for the last
		// content line, so emit trailing-1 blank lines.
		b.WriteString("|+")
	}
	for _, line := range lines {
		b.WriteString("\n")
		if line != "" {
			b.WriteString("  ")
			b.WriteString(line)
		}
	}
	for i := 1; i < trailing; i++ {
		b.WriteString("\n")
	}
	return b.String()
}

func doubleQuote(v string) string {
	var b strings.Builder
	b.Grow(len(v) + 2)
	b.WriteByte('"')
	for _, r := range v {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
