package adf

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Marks that have a Markdown form, outermost first.
var markOrder = []string{"link", "strong", "em", "strike", "code"}

var (
	hrefRe = regexp.MustCompile(`^(https?://|mailto:)[^\s()]+$`)
	urlRe  = regexp.MustCompile("https?://[^\\s<>⟦⟧*`\\[\\]]*[^\\s<>⟦⟧*`\\[\\].,;:!?)'\"]")
)

// identity is the same for blocks that mean the same thing, however they are
// put together.
func identity(blocks ...node) string {
	var all []node
	for _, b := range blocks {
		all = append(all, norm(b)...)
	}
	b, _ := json.Marshal(all)
	return string(b)
}

// norm returns a block in a standard form, or nothing for an empty paragraph.
func norm(n node) []node {
	n.raw = nil
	attrs := map[string]any{}
	for k, v := range n.Attrs {
		if k == "localId" || v == nil || n.Type == "orderedList" && k == "order" && number(v) == 1 {
			continue
		}
		attrs[k] = v
	}
	n.Attrs = attrs
	switch n.Type {
	case "paragraph", "heading", "taskItem":
		n.Content = normInline(n.Content)
		if n.Type == "paragraph" && len(n.Content) == 0 {
			return nil
		}
		for i := range n.Content {
			n.Content[i].raw = nil
		}
	default:
		var content []node
		for _, c := range n.Content {
			content = append(content, norm(c)...)
		}
		n.Content = content
	}
	return []node{n}
}

func number(v any) int {
	switch v := v.(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// simple reports whether an inline node can be written as text.
func simple(n node) bool {
	if n.Type == "hardBreak" {
		return true
	}
	if n.Type != "text" {
		return false
	}
	for _, m := range n.Marks {
		if !slices.Contains(markOrder, m.Type) || m.Type == "link" && !hrefRe.MatchString(href(m)) {
			return false
		}
	}
	return true
}

func href(m mark) string { s, _ := m.Attrs["href"].(string); return s }

func sameMarks(a, b []mark) bool { return slices.EqualFunc(a, b, sameMark) }
func sameMark(a, b mark) bool    { return a.Type == b.Type && href(a) == href(b) }

func hasMark(ms []mark, name string) bool {
	return slices.ContainsFunc(ms, func(m mark) bool { return m.Type == name })
}

func onlyLink(ms []mark) []mark {
	var out []mark
	for _, m := range ms {
		if m.Type == "link" {
			out = append(out, m)
		}
	}
	return out
}

// normInline puts a line of text in a standard form: runs with the same marks
// joined, spaces outside bold and italics, web addresses as links, and no
// spaces or line breaks at the ends. Other nodes are kept as they are.
func normInline(in []node) []node {
	var runs []node
	for _, n := range in {
		switch {
		case n.Type == "hardBreak":
			runs = append(runs, node{Type: "hardBreak"})
		case !simple(n):
			runs = append(runs, n)
		default:
			var marks []mark
			for _, name := range markOrder {
				for _, m := range n.Marks {
					if m.Type != name {
						continue
					}
					if name == "link" {
						m = mark{Type: name, Attrs: map[string]any{"href": href(m)}}
					} else {
						m = mark{Type: name}
					}
					marks = append(marks, m)
				}
			}
			runs = append(runs, node{Type: "text", Text: n.Text, Marks: marks})
		}
	}
	var parts []node
	for _, n := range join(runs) {
		if n.Type != "text" || !simple(n) || hasMark(n.Marks, "code") {
			parts = append(parts, n)
			continue
		}
		body := strings.TrimLeft(n.Text, " \t")
		lead := n.Text[:len(n.Text)-len(body)]
		body = strings.TrimRight(body, " \t")
		tail := n.Text[len(lead)+len(body):]
		parts = append(parts, node{Type: "text", Text: lead, Marks: onlyLink(n.Marks)})
		parts = append(parts, linkify(body, n.Marks)...)
		parts = append(parts, node{Type: "text", Text: tail, Marks: onlyLink(n.Marks)})
	}
	parts = join(parts)

	// Trim each line.
	isText := func(i int) bool { return i >= 0 && i < len(parts) && parts[i].Type == "text" && simple(parts[i]) }
	edge := func(i int) bool { return i < 0 || i >= len(parts) || parts[i].Type == "hardBreak" }
	for i := range parts {
		if !isText(i) || hasMark(parts[i].Marks, "code") {
			continue
		}
		if edge(i - 1) {
			parts[i].Text = strings.TrimLeft(parts[i].Text, " \t")
		}
		if edge(i + 1) {
			parts[i].Text = strings.TrimRight(parts[i].Text, " \t")
		}
	}
	parts = join(parts)
	for len(parts) > 0 && parts[0].Type == "hardBreak" {
		parts = parts[1:]
	}
	for len(parts) > 0 && parts[len(parts)-1].Type == "hardBreak" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// join merges neighbouring runs with the same marks and drops empty ones.
func join(in []node) []node {
	var out []node
	for _, n := range in {
		if n.Type == "text" && n.Text == "" {
			continue
		}
		if k := len(out) - 1; k >= 0 && n.Type == "text" && out[k].Type == "text" && simple(n) && simple(out[k]) && sameMarks(n.Marks, out[k].Marks) {
			out[k].Text += n.Text
			continue
		}
		out = append(out, n)
	}
	return out
}

// linkify splits text around the web addresses in it, which become links.
func linkify(s string, marks []mark) []node {
	if hasMark(marks, "link") {
		return []node{{Type: "text", Text: s, Marks: marks}}
	}
	var out []node
	at := 0
	for _, m := range urlRe.FindAllStringIndex(s, -1) {
		u := s[m[0]:m[1]]
		if !hrefRe.MatchString(u) {
			continue
		}
		link := append([]mark{{Type: "link", Attrs: map[string]any{"href": u}}}, marks...)
		out = append(out, node{Type: "text", Text: s[at:m[0]], Marks: marks}, node{Type: "text", Text: u, Marks: link})
		at = m[1]
	}
	return append(out, node{Type: "text", Text: s[at:], Marks: marks})
}
