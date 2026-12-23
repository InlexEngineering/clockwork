package jira

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// EPInfo is what the hover card on Tasks shows about an Engineering Project's
// EP idea.
type EPInfo struct {
	Key         string // "EP-82"
	Summary     string
	Status      string
	Description string // plain text, shortened
}

// descriptionLimit is how much of an EP's description the card shows.
const descriptionLimit = 600

// EPInfo reads EP-n (read only). Its delivery progress is in Deliveries.
func (c *Client) EPInfo(ep int) (EPInfo, error) {
	key := fmt.Sprintf("%s-%d", ProtectedProject, ep)
	info := EPInfo{Key: key}
	var raw struct {
		Fields struct {
			Summary     string          `json:"summary"`
			Description json.RawMessage `json:"description"`
			Status      struct {
				Name string `json:"name"`
			} `json:"status"`
		} `json:"fields"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"?fields=summary,status,description", nil, &raw); err != nil {
		return info, err
	}
	info.Summary = raw.Fields.Summary
	info.Status = raw.Fields.Status.Name
	info.Description = shorten(ADFText(raw.Fields.Description), descriptionLimit)
	return info, nil
}

// ADFText turns an Atlassian Document Format value into plain text, with
// paragraphs, headings and list items on their own lines.
func ADFText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var root adfNode
	if err := json.Unmarshal(raw, &root); err != nil {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	var b strings.Builder
	root.write(&b)
	lines := strings.Split(b.String(), "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

type adfNode struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Attrs   json.RawMessage `json:"attrs"`
	Content []adfNode       `json:"content"`
}

func (n adfNode) write(b *strings.Builder) {
	switch n.Type {
	case "text":
		b.WriteString(n.Text)
		return
	case "hardBreak":
		b.WriteString("\n")
		return
	case "mention", "emoji", "status", "inlineCard":
		var a struct {
			Text  string `json:"text"`
			URL   string `json:"url"`
			Short string `json:"shortName"`
		}
		_ = json.Unmarshal(n.Attrs, &a)
		switch {
		case a.Text != "":
			b.WriteString(a.Text)
		case a.Short != "":
			b.WriteString(a.Short)
		case a.URL != "":
			b.WriteString(a.URL)
		}
		return
	case "listItem":
		b.WriteString("\n• ")
	case "taskItem":
		var a struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(n.Attrs, &a)
		if a.State == "DONE" {
			b.WriteString("\n☑ ")
		} else {
			b.WriteString("\n☐ ")
		}
	case "media", "mediaInline":
		b.WriteString("[image or file]")
	}
	for _, c := range n.Content {
		c.write(b)
	}
	switch n.Type {
	case "paragraph", "heading", "codeBlock", "blockquote", "tableRow", "rule", "taskList", "mediaSingle":
		b.WriteString("\n")
	case "tableCell", "tableHeader":
		b.WriteString("  ")
	}
}

// shorten cuts s to about n characters at a word boundary.
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexAny(cut, " \n"); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " \n.,;:") + "…"
}
