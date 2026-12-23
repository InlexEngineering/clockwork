package adf

import (
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
)

// HTML shows a value from Jira as a web page would. What Clockwork can't show,
// such as an image, is named instead. All text in it is escaped.
func HTML(raw json.RawMessage) template.HTML {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var root node
	if err := json.Unmarshal(raw, &root); err != nil {
		var s string
		_ = json.Unmarshal(raw, &s)
		root = node{Type: "text", Text: s}
	}
	if root.Type == "doc" && identity(root.Content...) == "null" {
		return "" // only empty paragraphs
	}
	var b strings.Builder
	writeHTML(&b, root)
	return template.HTML(b.String())
}

// blockTags are the tags of the nodes that have one of their own.
var blockTags = map[string]string{
	"paragraph": "p", "bulletList": "ul", "listItem": "li", "blockquote": "blockquote",
	"table": "table", "tableRow": "tr", "tableHeader": "th", "tableCell": "td",
	"panel": "blockquote",
}

var markTags = map[string]string{
	"strong": "strong", "em": "em", "strike": "s", "code": "code", "underline": "u",
}

func writeHTML(b *strings.Builder, n node) {
	inside := func(open, close string) {
		b.WriteString(open)
		for _, c := range n.Content {
			writeHTML(b, c)
		}
		b.WriteString(close)
	}
	if tag := blockTags[n.Type]; tag != "" {
		inside("<"+tag+">", "</"+tag+">")
		return
	}
	switch n.Type {
	case "text":
		open, close := "", ""
		for _, m := range n.Marks {
			if tag := markTags[m.Type]; tag != "" {
				open, close = open+"<"+tag+">", "</"+tag+">"+close
			} else if m.Type == "link" && webAddress(href(m)) {
				open, close = open+anchor(href(m)), "</a>"+close
			}
		}
		b.WriteString(open + template.HTMLEscapeString(n.Text) + close)
	case "hardBreak":
		b.WriteString("<br>")
	case "rule":
		b.WriteString("<hr>")
	case "heading":
		inside("<h4>", "</h4>")
	case "orderedList":
		inside(fmt.Sprintf(`<ol start="%d">`, max(1, number(n.Attrs["order"]))), "</ol>")
	case "codeBlock":
		inside("<pre>", "</pre>")
	case "taskList":
		inside(`<div class="checks">`, "</div>")
	case "taskItem":
		box := `<span class="box" role="img" aria-label="To do">☐</span>`
		if n.Attrs["state"] == "DONE" {
			box = `<span class="box done" role="img" aria-label="Done">☑</span>`
		}
		inside(`<div class="check">`+box+"<span>", "</span></div>")
	case "expand", "nestedExpand":
		title, _ := n.Attrs["title"].(string)
		inside("<p><strong>"+template.HTMLEscapeString(title)+"</strong></p>", "")
	case "inlineCard", "blockCard", "embedCard":
		if url, _ := n.Attrs["url"].(string); webAddress(url) {
			b.WriteString(anchor(url) + template.HTMLEscapeString(url) + "</a>")
			return
		}
		fallthrough
	case "mention", "emoji", "status", "date", "media", "mediaInline":
		text := template.HTMLEscapeString(label(n))
		if strings.HasPrefix(n.Type, "media") {
			text = `<span class="muted">[` + text + `, see it in Jira]</span>`
		}
		b.WriteString(text)
	default:
		inside("", "")
	}
}

func webAddress(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "mailto:")
}

func anchor(url string) string {
	return `<a href="` + template.HTMLEscapeString(url) + `" target="_blank" rel="noopener">`
}
