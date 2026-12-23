package adf

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// markerRe matches a line that starts a heading, a list, a rule or code.
var markerRe = regexp.MustCompile("^\\s*(#{1,6}\\s|[-*](\\s|$)|\\d+\\.(\\s|$)|-{3,}\\s*$|```)")

// guard stops a line of ordinary text from being taken for a heading, list,
// rule or code.
func guard(line string) string {
	if markerRe.MatchString(strings.TrimPrefix(line, `\`)) {
		return `\` + line
	}
	return line
}

// writeBlock writes a block as text. It returns false for one that has no
// text form.
func (d *Doc) writeBlock(b node, escape bool) (string, bool) {
	if len(b.Marks) > 0 {
		return "", false
	}
	switch b.Type {
	case "paragraph":
		return strings.Join(d.lines(b.Content, escape), "\n"), true
	case "heading":
		lines := d.lines(b.Content, escape)
		level := number(b.Attrs["level"])
		if len(lines) != 1 || level < 1 || level > 6 {
			return "", false
		}
		return strings.Repeat("#", level) + " " + lines[0], true
	case "rule":
		return "---", true
	case "codeBlock":
		lang, _ := b.Attrs["language"].(string)
		var code strings.Builder
		for _, c := range b.Content {
			code.WriteString(c.Text)
		}
		return "```" + lang + "\n" + code.String() + "\n```", true
	case "bulletList", "orderedList", "taskList":
		var out []string
		if !d.writeList(&out, b, "", escape) {
			return "", false
		}
		return strings.Join(out, "\n"), true
	}
	return "", false
}

func (d *Doc) writeList(out *[]string, list node, indent string, escape bool) bool {
	n := 1
	if o := number(list.Attrs["order"]); o > 0 {
		n = o
	}
	for _, item := range list.Content {
		bullet, content := "- ", item.Content
		switch {
		case list.Type == "taskList" && item.Type == "taskList":
			if !d.writeList(out, item, indent+"  ", escape) {
				return false
			}
			continue
		case list.Type == "taskList" && item.Type == "taskItem":
			bullet = "- [ ] "
			if item.Attrs["state"] == "DONE" {
				bullet = "- [x] "
			}
			d.writeItem(out, content, indent, bullet, escape)
			continue
		case item.Type != "listItem" || len(content) == 0 || content[0].Type != "paragraph":
			return false
		case list.Type == "orderedList":
			bullet = fmt.Sprintf("%d. ", n)
			n++
		}
		d.writeItem(out, content[0].Content, indent, bullet, escape)
		for _, sub := range content[1:] {
			if sub.Type != "bulletList" && sub.Type != "orderedList" || !d.writeList(out, sub, indent+"  ", escape) {
				return false
			}
		}
	}
	return true
}

func (d *Doc) writeItem(out *[]string, content []node, indent, bullet string, escape bool) {
	lines := d.lines(content, escape)
	first := ""
	if len(lines) > 0 {
		first = lines[0]
	}
	*out = append(*out, indent+bullet+first)
	for _, l := range lines[min(1, len(lines)):] {
		*out = append(*out, indent+"  "+l)
	}
}

// lines writes inline content, one string per line.
func (d *Doc) lines(content []node, escape bool) []string {
	var out []string
	var b strings.Builder
	var open []mark
	closeTo := func(n int) {
		for len(open) > n {
			m := open[len(open)-1]
			open = open[:len(open)-1]
			if m.Type == "link" {
				b.WriteString("](" + href(m) + ")")
			} else {
				b.WriteString(delims[m.Type])
			}
		}
	}
	for _, n := range normInline(content) {
		switch {
		case n.Type == "hardBreak":
			closeTo(0)
			out = append(out, guard(b.String()))
			b.Reset()
		case !simple(n):
			closeTo(0)
			b.WriteString(d.hold(n, false))
		default:
			marks := n.Marks
			if len(marks) > 0 && marks[0].Type == "link" && href(marks[0]) == n.Text && urlRe.FindString(n.Text) == n.Text {
				marks = marks[1:] // a plain web address becomes a link by itself
			}
			same := 0
			for same < len(open) && same < len(marks) && sameMark(open[same], marks[same]) {
				same++
			}
			closeTo(same)
			for _, m := range marks[same:] {
				if m.Type == "link" {
					b.WriteString("[")
				} else {
					b.WriteString(delims[m.Type])
				}
				open = append(open, m)
			}
			if escape && !hasMark(marks, "code") {
				b.WriteString(escaper.Replace(n.Text))
			} else {
				b.WriteString(n.Text)
			}
		}
	}
	closeTo(0)
	if b.Len() > 0 {
		out = append(out, guard(b.String()))
	}
	return slices.Clip(out)
}

var delims = map[string]string{"strong": "**", "em": "*", "strike": "~~", "code": "`"}

// escapable are the characters a backslash turns back into ordinary ones.
// The backslash itself isn't one, so that Windows paths can be typed as is.
const escapable = "*`~["

var escaper = strings.NewReplacer("*", `\*`, "`", "\\`", "~", `\~`, "[", `\[`)
