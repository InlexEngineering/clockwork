package jira

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// EPInfo is what the Today page's hover card shows about an Engineering
// Project: the EP idea itself and how far its delivery epics have got.
type EPInfo struct {
	Key         string // "EP-82"
	Summary     string
	Status      string
	Description string // plain text, shortened
	Epics       []DeliveryEpic
	// Totals across all delivery epics' children.
	Done, InProgress, ToDo int
}

// Total is the number of child issues across all delivery epics.
func (e EPInfo) Total() int { return e.Done + e.InProgress + e.ToDo }

// DeliveryEpic is one delivery epic of an EP with its children's progress.
type DeliveryEpic struct {
	Key, Summary, Status   string
	Done, InProgress, ToDo int
}

// Total is the number of the epic's child issues.
func (d DeliveryEpic) Total() int { return d.Done + d.InProgress + d.ToDo }

// descriptionLimit is how much of an EP's description the card shows.
const descriptionLimit = 600

// EPInfo reads EP-n (read only) and the progress of its delivery epics.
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

	epics, err := c.deliveryEpics(ep)
	if err != nil {
		return info, err
	}
	if len(epics) == 0 {
		return info, nil
	}
	keys := make([]string, len(epics))
	idx := map[string]int{}
	for i, e := range epics {
		keys[i] = e.Key
		idx[e.Key] = i
		info.Epics = append(info.Epics, DeliveryEpic{Key: e.Key, Summary: e.Summary, Status: e.Status})
	}
	children, err := c.Search("parent in ("+strings.Join(keys, ",")+")", 1000)
	if err != nil {
		return info, err
	}
	for _, ch := range children {
		i, ok := idx[ch.ParentKey]
		if !ok {
			continue
		}
		d := &info.Epics[i]
		switch ch.StatusCategory {
		case "done":
			d.Done++
			info.Done++
		case "indeterminate":
			d.InProgress++
			info.InProgress++
		default:
			d.ToDo++
			info.ToDo++
		}
	}
	return info, nil
}

// deliveryEpics finds every delivery epic of an EP, open or done: epics
// outside project EP titled "EP-n…"/"EPn…" or linked to the EP-n idea.
func (c *Client) deliveryEpics(ep int) ([]Issue, error) {
	base := fmt.Sprintf(`project != %s AND issuetype = Epic AND (summary ~ "\"EP-%d\"" OR summary ~ "\"EP%d\""`, ProtectedProject, ep, ep)
	is, err := c.Search(fmt.Sprintf(`%s OR issue in linkedIssues("%s-%d")) ORDER BY key`, base, ProtectedProject, ep), 50)
	if err != nil {
		is, err = c.Search(base+") ORDER BY key", 50)
	}
	return is, err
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
	}
	for _, c := range n.Content {
		c.write(b)
	}
	switch n.Type {
	case "paragraph", "heading", "codeBlock", "blockquote", "tableRow", "rule":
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
