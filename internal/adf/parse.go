package adf

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(\S.*)$`)
	ruleRe    = regexp.MustCompile(`^-{3,}$`)
	itemRe    = regexp.MustCompile(`^([ \t]*)(?:[-*]|(\d{1,9})\.)(?:[ \t]+(.*))?$`)
	taskRe    = regexp.MustCompile(`^\[([ xX]?)\](?:\s+(.*))?$`)
	heldRe    = regexp.MustCompile(`^⟦(\d+)[^⟦⟧]*⟧`)
	langRe    = regexp.MustCompile("^```([^\\s`]*)$")
)

// parse reads text as blocks. It fails only when a held block was moved into
// the middle of a line.
func (d *Doc) parse(text string) ([]node, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []node
	var para []string
	var failed error
	inline := func(ls ...string) []node {
		content, err := d.inlineLines(ls)
		if err != nil {
			failed = err
		}
		return content
	}
	flush := func() {
		if content := inline(para...); len(content) > 0 {
			out = append(out, node{Type: "paragraph", Content: content})
		}
		para = nil
	}
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			flush()
			continue
		}
		if h := d.heldAt(line); h != nil && h.block && heldRe.FindString(line) == line {
			flush()
			out = append(out, h.node)
			continue
		}
		if m := langRe.FindStringSubmatch(line); m != nil {
			if end := fenceEnd(lines, i+1); end >= 0 {
				flush()
				code := node{Type: "codeBlock"}
				if m[1] != "" {
					code.Attrs = map[string]any{"language": m[1]}
				}
				if s := strings.Join(lines[i+1:end], "\n"); s != "" {
					code.Content = []node{{Type: "text", Text: s}}
				}
				out = append(out, code)
				i = end
				continue
			}
		}
		if m := headingRe.FindStringSubmatch(line); m != nil {
			flush()
			out = append(out, node{Type: "heading", Attrs: map[string]any{"level": len(m[1])}, Content: inline(m[2])})
			continue
		}
		if ruleRe.MatchString(line) {
			flush()
			out = append(out, node{Type: "rule"})
			continue
		}
		if newItem(lines[i]) != nil {
			flush()
			var items []item
			for ; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
				if it := newItem(lines[i]); it != nil {
					items = append(items, *it)
				} else if strings.TrimLeft(lines[i], " \t") != lines[i] { // more of the item above
					last := &items[len(items)-1]
					last.lines = append(last.lines, lines[i])
				} else {
					break
				}
			}
			i--
			out = append(out, buildLists(items, "", inline)...)
			continue
		}
		para = append(para, line)
	}
	flush()
	return out, failed
}

func fenceEnd(lines []string, from int) int {
	for i := from; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "```" {
			return i
		}
	}
	return -1
}

// item is one line of a list, with any more lines of text under it.
type item struct {
	indent int
	list   string // the type of list it belongs in
	order  int
	done   bool
	lines  []string
}

func newItem(line string) *item {
	if ruleRe.MatchString(strings.TrimSpace(line)) {
		return nil
	}
	m := itemRe.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	it := item{indent: len(strings.ReplaceAll(m[1], "\t", "    ")), list: "bulletList", lines: []string{m[3]}}
	if m[2] != "" {
		it.list = "orderedList"
		it.order, _ = strconv.Atoi(m[2])
	} else if t := taskRe.FindStringSubmatch(strings.TrimSpace(m[3])); t != nil {
		it.list, it.done, it.lines[0] = "taskList", strings.EqualFold(t[1], "x"), t[2]
	}
	return &it
}

// buildLists turns lines into lists, nested by how far they are indented.
// Jira only nests checklists in checklists, so under one everything is a
// checklist, and under another list nothing is.
func buildLists(items []item, under string, inline func(...string) []node) []node {
	var out []node
	for i := 0; i < len(items); {
		it := items[i]
		switch {
		case under == "taskList":
			it.list = under
		case under != "" && it.list == "taskList":
			box := "[ ] "
			if it.done {
				box = "[x] "
			}
			it.list, it.lines[0] = "bulletList", box+it.lines[0]
		}
		end := i + 1
		for end < len(items) && items[end].indent > items[i].indent {
			end++
		}
		if len(out) == 0 || out[len(out)-1].Type != it.list {
			list := node{Type: it.list}
			if it.list == "orderedList" && it.order != 1 {
				list.Attrs = map[string]any{"order": it.order}
			}
			out = append(out, list)
		}
		list := &out[len(out)-1]
		nested := buildLists(items[i+1:end], it.list, inline)
		if it.list == "taskList" {
			state := "TODO"
			if it.done {
				state = "DONE"
			}
			list.Content = append(list.Content, node{Type: "taskItem", Attrs: map[string]any{"state": state}, Content: inline(it.lines...)})
			list.Content = append(list.Content, nested...)
		} else {
			content := append([]node{{Type: "paragraph", Content: inline(it.lines...)}}, nested...)
			list.Content = append(list.Content, node{Type: "listItem", Content: content})
		}
		i = end
	}
	return out
}

// heldAt returns the held node whose marker s starts with, or nil.
func (d *Doc) heldAt(s string) *heldNode {
	m := heldRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 || n > len(d.held) {
		return nil
	}
	return &d.held[n-1]
}

func (d *Doc) inlineLines(lines []string) ([]node, error) {
	var out []node
	for i, l := range lines {
		if i > 0 {
			out = append(out, node{Type: "hardBreak"})
		}
		l = strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(l, `\`); ok && markerRe.MatchString(strings.TrimPrefix(rest, `\`)) {
			l = rest
			if l[0] == '*' { // ordinary here, not the start of italics
				out = append(out, node{Type: "text", Text: "*"})
				l = l[1:]
			}
		}
		content, err := d.inline(l, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, content...)
	}
	return normInline(out), nil
}

// inline reads one line of text with its bold, italics, links and so on.
func (d *Doc) inline(s string, marks []mark) ([]node, error) {
	var out []node
	from := 0 // start of the ordinary text not yet in out
	text := func(to int) {
		if to > from {
			out = append(out, node{Type: "text", Text: s[from:to], Marks: marks})
		}
	}
	with := func(m mark) []mark { return append(append([]mark{}, marks...), m) }
	for i := 0; i < len(s); {
		switch {
		case escapedAt(s, i):
			text(i)
			from = i + 1
			i += 2
			continue
		case strings.HasPrefix(s[i:], "⟦"):
			if h := d.heldAt(s[i:]); h != nil {
				if h.block {
					return nil, fmt.Errorf("%s has to be on a line of its own", heldRe.FindString(s[i:]))
				}
				text(i)
				out = append(out, h.node)
				i += len(heldRe.FindString(s[i:]))
				from = i
				continue
			}
		case s[i] == '`':
			if n := strings.IndexByte(s[i+1:], '`'); n > 0 {
				text(i)
				// Jira allows no other formatting on code, apart from a link.
				out = append(out, node{Type: "text", Text: s[i+1 : i+1+n], Marks: append(onlyLink(marks), mark{Type: "code"})})
				i += n + 2
				from = i
				continue
			}
		case s[i] == '[' && !hasMark(marks, "link"):
			if label, url, n := linkAt(s[i:]); n > 0 {
				in, err := d.inline(label, with(mark{Type: "link", Attrs: map[string]any{"href": url}}))
				if err != nil {
					return nil, err
				}
				text(i)
				out = append(out, in...)
				i += n
				from = i
				continue
			}
		case s[i] == '*' || s[i] == '~':
			run := runAt(s, i)
			name, size := "", 0
			switch {
			case run >= 2 && s[i] == '*':
				name, size = "strong", 2
			case run == 1 && s[i] == '*':
				name, size = "em", 1
			case run == 2:
				name, size = "strike", 2
			}
			if name == "" || hasMark(marks, name) {
				i += run
				continue
			}
			if end := closing(s, i+size, s[i], size); end > 0 {
				in, err := d.inline(s[i+size:end], with(mark{Type: name}))
				if err != nil {
					return nil, err
				}
				text(i)
				out = append(out, in...)
				i = end + size
				from = i
				continue
			}
			i += run
			continue
		}
		i++
	}
	text(len(s))
	return out, nil
}

func escapedAt(s string, i int) bool {
	return s[i] == '\\' && i+1 < len(s) && strings.IndexByte(escapable, s[i+1]) >= 0
}

func runAt(s string, i int) int {
	n := 1
	for i+n < len(s) && s[i+n] == s[i] {
		n++
	}
	return n
}

// closing finds where the formatting opened just before from ends, or -1.
// Like Markdown, it opens before a word and closes after one.
func closing(s string, from int, c byte, size int) int {
	if from >= len(s) || s[from] == ' ' || s[from] == '\t' {
		return -1
	}
	for i := from; i < len(s); {
		switch {
		case escapedAt(s, i):
			i += 2
		case s[i] == '`' && strings.IndexByte(s[i+1:], '`') > 0:
			i += strings.IndexByte(s[i+1:], '`') + 2
		case s[i] == c:
			run := runAt(s, i)
			// "***" closes italics inside bold, then the bold.
			fits := run == size || run > size && run != 2
			if end := i + run - size; fits && end > from && s[i-1] != ' ' && s[i-1] != '\t' {
				return end
			}
			i += run
		default:
			i++
		}
	}
	return -1
}

// linkAt reads "[label](address)" at the start of s, returning its length, or
// 0 if there is none.
func linkAt(s string) (label, url string, n int) {
	for i := 1; i < len(s); i++ {
		switch {
		case escapedAt(s, i):
			i++
		case s[i] == '[':
			return "", "", 0
		case s[i] == ']':
			rest, ok := strings.CutPrefix(s[i:], "](")
			end := strings.IndexByte(rest, ')')
			if !ok || i == 1 || end < 0 || !hrefRe.MatchString(rest[:end]) {
				return "", "", 0
			}
			return s[1:i], rest[:end], i + 2 + end + 1
		}
	}
	return "", "", 0
}
