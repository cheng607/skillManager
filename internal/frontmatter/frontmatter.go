// Package frontmatter parses the YAML subset that SKILL.md headers actually
// use: scalars (plain, single/double quoted), block scalars (| and >, with
// chomping), nested maps and sequences, plus inline flow collections.
//
// It is deliberately not a general YAML parser. The one thing it must never do
// is lie about a value: a multi-line block such as
//
//	description: >-
//	  Use this when the user wants a deck.
//
// has to read as "Use this when the user wants a deck.", not as ">-".
package frontmatter

import (
	"fmt"
	"os"
	"strings"
)

// Document is one parsed header.
//
// Tree keeps the structure the author wrote (string, []any, map[string]any).
// Flat exposes the top-level scalars as display text, which is what the CLI and
// the UI need for name/description; nested keys stay in Tree instead of being
// flattened into dotted or concatenated names.
type Document struct {
	Tree map[string]any
	Flat map[string]string
}

// String renders any parsed node as the text a human should see.
func String(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case int:
		return fmt.Sprintf("%d", t)
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", t), "0"), ".")
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, String(item))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		// A map has no single-line rendering; the tree view shows it.
		return ""
	default:
		return fmt.Sprintf("%v", t)
	}
}

// ParseFile reads a file and parses its header.
func ParseFile(path string) (*Document, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(b))
}

// Parse parses the leading --- block of text. Text with no block is an error so
// callers can tell "empty header" apart from "header says nothing".
func Parse(text string) (*Document, error) {
	block, err := splitBlock(text)
	if err != nil {
		return nil, err
	}
	p := &parser{lines: block}
	tree, err := p.parseMap(0)
	if err != nil {
		return nil, err
	}
	if p.i < len(p.lines) {
		if line := strings.TrimSpace(p.lines[p.i]); line != "" {
			return nil, fmt.Errorf("line %d: unexpected content %q", p.i+1, line)
		}
	}
	return &Document{Tree: tree, Flat: flatten(tree)}, nil
}

// splitBlock returns the lines between the opening and closing delimiter.
func splitBlock(text string) ([]string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, fmt.Errorf("no frontmatter block: file must start with ---")
	}
	for i := 1; i < len(lines); i++ {
		// Only a delimiter at column 0 ends the block. Trimming first would let
		// an indented "---" inside a literal block close the header early,
		// which is exactly the shape a description-injection takes.
		switch strings.TrimRight(lines[i], " \t") {
		case "---", "...":
			return lines[1:i], nil
		}
	}
	return nil, fmt.Errorf("frontmatter block is not closed by ---")
}

func flatten(tree map[string]any) map[string]string {
	flat := make(map[string]string, len(tree))
	for k, v := range tree {
		switch v.(type) {
		case map[string]any:
			// Nested structures are not scalars; they live in Tree only.
			continue
		default:
			flat[k] = String(v)
		}
	}
	return flat
}

type parser struct {
	lines []string
	i     int
}

func indentOf(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

func isBlank(line string) bool { return strings.TrimSpace(line) == "" }

func isComment(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "#") }

// skipNoise advances past blank and comment lines.
func (p *parser) skipNoise() {
	for p.i < len(p.lines) && (isBlank(p.lines[p.i]) || isComment(p.lines[p.i])) {
		p.i++
	}
}

func (p *parser) parseMap(indent int) (map[string]any, error) {
	out := map[string]any{}
	for {
		p.skipNoise()
		if p.i >= len(p.lines) {
			return out, nil
		}
		line := p.lines[p.i]
		ind := indentOf(line)
		if ind < indent {
			return out, nil
		}
		if ind > indent {
			return nil, fmt.Errorf("line %d: unexpected indentation", p.i+1)
		}
		body := strings.TrimSpace(line)
		if body == "-" || strings.HasPrefix(body, "- ") {
			return out, nil
		}
		key, rest, ok := splitKey(body)
		if !ok {
			return nil, fmt.Errorf("line %d: expected \"key: value\", got %q", p.i+1, body)
		}
		p.i++
		v, err := p.parseValue(rest, indent)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
}

func splitKey(body string) (key, rest string, ok bool) {
	for i := 0; i < len(body); i++ {
		if body[i] != ':' {
			continue
		}
		if i+1 < len(body) && body[i+1] != ' ' && body[i+1] != '\t' {
			continue // a colon inside the key text, e.g. a URL
		}
		k := strings.TrimSpace(body[:i])
		if k == "" {
			return "", "", false
		}
		return k, strings.TrimSpace(body[i+1:]), true
	}
	return "", "", false
}

func (p *parser) parseValue(rest string, parentIndent int) (any, error) {
	if rest == "" {
		p.skipNoise()
		if p.i >= len(p.lines) {
			return "", nil
		}
		next := p.lines[p.i]
		ind := indentOf(next)
		if ind <= parentIndent {
			return "", nil
		}
		body := strings.TrimSpace(next)
		if body == "-" || strings.HasPrefix(body, "- ") {
			return p.parseSeq(ind)
		}
		return p.parseMap(ind)
	}
	switch rest[0] {
	case '|', '>':
		return p.parseBlockScalar(rest, parentIndent)
	case '[':
		return parseFlowSeq(rest)
	case '{':
		return parseFlowMap(rest)
	}
	return parseScalar(rest), nil
}

func (p *parser) parseSeq(indent int) ([]any, error) {
	items := []any{}
	for {
		p.skipNoise()
		if p.i >= len(p.lines) {
			return items, nil
		}
		line := p.lines[p.i]
		ind := indentOf(line)
		body := strings.TrimSpace(line)
		if ind != indent || !(body == "-" || strings.HasPrefix(body, "- ")) {
			return items, nil
		}
		item := strings.TrimSpace(strings.TrimPrefix(body, "-"))
		if item == "" {
			p.i++
			p.skipNoise()
			if p.i < len(p.lines) && indentOf(p.lines[p.i]) > indent {
				v, err := p.parseValue("", indent)
				if err != nil {
					return nil, err
				}
				items = append(items, v)
				continue
			}
			items = append(items, "")
			continue
		}
		// "- key: value" is a map item: rewrite the dash as indentation so the
		// same map parser handles its sibling keys on the following lines.
		if _, _, ok := splitKey(item); ok && !strings.HasPrefix(item, "\"") && !strings.HasPrefix(item, "'") {
			keyIndent := ind + 2
			p.lines[p.i] = strings.Repeat(" ", keyIndent) + item
			v, err := p.parseMap(keyIndent)
			if err != nil {
				return nil, err
			}
			items = append(items, v)
			continue
		}
		p.i++
		items = append(items, parseScalar(item))
	}
}

func (p *parser) parseBlockScalar(header string, parentIndent int) (string, error) {
	style := header[0]
	chomp := byte(0) // 0 = clip, '-' = strip, '+' = keep
	explicitIndent := 0
	for _, c := range []byte(header[1:]) {
		switch {
		case c == '-' || c == '+':
			chomp = c
		case c >= '1' && c <= '9':
			explicitIndent = int(c - '0')
		case c == ' ' || c == '\t':
		default:
			return "", fmt.Errorf("unsupported block scalar header %q", header)
		}
	}
	raw := []string{}
	for p.i < len(p.lines) {
		line := p.lines[p.i]
		if isBlank(line) {
			raw = append(raw, "")
			p.i++
			continue
		}
		if indentOf(line) <= parentIndent {
			break
		}
		raw = append(raw, line)
		p.i++
	}
	// Trailing blank lines belong to chomping, not to the content.
	trailing := 0
	for len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
		trailing++
	}
	contentIndent := 0
	if explicitIndent > 0 {
		contentIndent = parentIndent + explicitIndent
	} else {
		for _, l := range raw {
			if !isBlank(l) {
				contentIndent = indentOf(l)
				break
			}
		}
	}
	lines := make([]string, 0, len(raw))
	for _, l := range raw {
		if isBlank(l) {
			lines = append(lines, "")
			continue
		}
		if indentOf(l) < contentIndent {
			return "", fmt.Errorf("line %d: block scalar is under-indented", p.i+1)
		}
		lines = append(lines, l[contentIndent:])
	}
	var body string
	if style == '|' {
		body = strings.Join(lines, "\n")
	} else {
		body = fold(lines)
	}
	switch chomp {
	case '-':
		body = strings.TrimRight(body, "\n")
	case '+':
		body = strings.TrimRight(body, "\n") + strings.Repeat("\n", trailing+1)
	default:
		if len(lines) > 0 {
			body = strings.TrimRight(body, "\n") + "\n"
		}
	}
	return body, nil
}

// fold implements the ">" style: a line break between two non-empty lines is a
// space, and blank lines become hard newlines.
func fold(lines []string) string {
	var b strings.Builder
	prevBlank := true
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			b.WriteString("\n")
			prevBlank = true
			continue
		}
		if !prevBlank {
			b.WriteString(" ")
		}
		b.WriteString(strings.TrimSpace(l))
		prevBlank = false
	}
	return b.String()
}

func parseFlowSeq(rest string) (any, error) {
	inner := strings.TrimSpace(rest)
	if !strings.HasSuffix(inner, "]") {
		return nil, fmt.Errorf("inline list %q is not closed", rest)
	}
	inner = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(inner, "["), "]"))
	if inner == "" {
		return []any{}, nil
	}
	parts := splitFlow(inner)
	out := make([]any, 0, len(parts))
	for _, p := range parts {
		out = append(out, parseScalar(p))
	}
	return out, nil
}

func parseFlowMap(rest string) (any, error) {
	inner := strings.TrimSpace(rest)
	if !strings.HasSuffix(inner, "}") {
		return nil, fmt.Errorf("inline map %q is not closed", rest)
	}
	inner = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(inner, "{"), "}"))
	out := map[string]any{}
	if inner == "" {
		return out, nil
	}
	for _, part := range splitFlow(inner) {
		k, v, ok := splitKey(strings.TrimSpace(part))
		if !ok {
			return nil, fmt.Errorf("inline map entry %q is not key: value", part)
		}
		out[k] = parseScalar(v)
	}
	return out, nil
}

// splitFlow splits on commas that are outside quotes and brackets.
func splitFlow(s string) []string {
	var out []string
	depth := 0
	quote := byte(0)
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func parseScalar(raw string) any {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 2 {
		switch s[0] {
		case '"':
			if s[len(s)-1] == '"' {
				return unescapeDouble(s[1 : len(s)-1])
			}
		case '\'':
			if s[len(s)-1] == '\'' {
				return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
			}
		}
	}
	// A trailing " #comment" is not part of an unquoted scalar.
	if i := strings.Index(s, " #"); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	switch s {
	case "~", "null", "Null", "NULL":
		return ""
	case "true", "True", "TRUE":
		return true
	case "false", "False", "FALSE":
		return false
	}
	return s
}

func unescapeDouble(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
