// Package adf turns Jira's rich text (Atlassian Document Format) into text a
// person can edit in a plain text box, and back, without losing anything.
//
// Paragraphs, headings, lists, checklists, code, links and bold or italic text
// are written the way Markdown does. Anything else (an image, a table, a
// mention, coloured text) is held: the text has a marker such as
// "⟦1: image⟧" in its place, and saving puts the original back there.
package adf

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Doc is a rich text value that has been read for editing. The zero Doc is an
// empty one.
type Doc struct {
	// Text is what to edit.
	Text string
	// ReadOnly is set when the text can't be turned back into the original
	// faithfully, so it must not be written.
	ReadOnly bool
	// Version changes whenever the original does.
	Version string

	held   []heldNode
	blocks []node // the original, a paragraph with blank lines in it split up
}

type heldNode struct {
	node
	block bool // stands on its own line, not within one
}

// Held reports whether the text has markers for things it can't show.
func (d Doc) Held() bool { return len(d.held) > 0 }

type node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
	Content []node         `json:"content,omitempty"`

	raw json.RawMessage // as read from Jira; sent back untouched
}

type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

type plainNode node // node without its methods

func (n *node) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*plainNode)(n)); err != nil {
		return err
	}
	n.raw = slices.Clone(b)
	return nil
}

func (n node) MarshalJSON() ([]byte, error) {
	if n.raw != nil {
		return n.raw, nil
	}
	return json.Marshal(plainNode(n))
}

// Read prepares a value from Jira for editing.
func Read(raw json.RawMessage) Doc {
	if len(raw) == 0 || string(raw) == "null" {
		return Doc{}
	}
	sum := sha256.Sum256(raw)
	d := Doc{Version: hex.EncodeToString(sum[:8])}
	var root node
	if err := json.Unmarshal(raw, &root); err != nil || root.Type != "doc" {
		d.ReadOnly = true
		return d
	}
	var texts []string
	for _, b := range splitBlankLines(root.Content) {
		if len(norm(b)) == 0 {
			continue // an empty paragraph
		}
		d.blocks = append(d.blocks, b)
		texts = append(texts, d.show(b))
	}
	d.Text = strings.Join(texts, "\n\n")
	// Each block survives being edited. Make sure they do together, too.
	back, err := d.parse(d.Text)
	d.ReadOnly = err != nil || identity(back...) != identity(d.blocks...)
	return d
}

// show writes one block as text, holding it if nothing else is faithful.
func (d *Doc) show(b node) string {
	before := len(d.held)
	for _, escape := range []bool{false, true} {
		d.held = d.held[:before]
		text, ok := d.writeBlock(b, escape)
		if !ok {
			break
		}
		if back, err := d.parse(text); err == nil && identity(back...) == identity(b) {
			return text
		}
	}
	d.held = d.held[:before]
	return d.hold(b, true)
}

// Write turns edited text back into a value for Jira. Blocks that weren't
// edited are sent exactly as they were. Empty text gives null.
func (d Doc) Write(text string) (json.RawMessage, error) {
	blocks, err := d.parse(text)
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return json.RawMessage("null"), nil
	}
	same := map[string][]node{}
	for _, b := range d.blocks {
		id := identity(b)
		same[id] = append(same[id], b)
	}
	for i, b := range blocks {
		id := identity(b)
		if was := same[id]; len(was) > 0 {
			blocks[i], same[id] = was[0], was[1:]
			continue
		}
		nameTasks(&blocks[i])
	}
	return json.Marshal(map[string]any{"type": "doc", "version": 1, "content": blocks})
}

// nameTasks gives new checklists and their items the ids Jira requires.
func nameTasks(n *node) {
	if n.raw != nil {
		return
	}
	if n.Type == "taskList" || n.Type == "taskItem" {
		if n.Attrs == nil {
			n.Attrs = map[string]any{}
		}
		var b [16]byte
		_, _ = rand.Read(b[:])
		n.Attrs["localId"] = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	}
	for i := range n.Content {
		nameTasks(&n.Content[i])
	}
}

// splitBlankLines splits paragraphs at blank lines made with line breaks,
// which look the same as separate paragraphs.
func splitBlankLines(blocks []node) []node {
	var out []node
	for _, b := range blocks {
		if b.Type != "paragraph" || len(b.Marks) > 0 {
			out = append(out, b)
			continue
		}
		var parts [][]node
		start := 0
		for i := 0; i+1 < len(b.Content); i++ {
			if b.Content[i].Type == "hardBreak" && b.Content[i+1].Type == "hardBreak" {
				parts = append(parts, b.Content[start:i])
				start = i + 1
			}
		}
		if parts == nil {
			out = append(out, b)
			continue
		}
		for _, p := range append(parts, b.Content[start:]) {
			out = append(out, node{Type: "paragraph", Attrs: b.Attrs, Content: p})
		}
	}
	return out
}

// hold keeps a node aside and returns the marker that stands for it.
func (d *Doc) hold(n node, block bool) string {
	d.held = append(d.held, heldNode{n, block})
	return "⟦" + strconv.Itoa(len(d.held)) + ": " + label(n) + "⟧"
}

// label says what a held node is, in a few words.
func label(n node) string {
	attr := func(name string) string { s, _ := n.Attrs[name].(string); return s }
	what := ""
	switch n.Type {
	case "mention", "status":
		what = attr("text")
	case "emoji":
		what = attr("text")
		if what == "" {
			what = attr("shortName")
		}
	case "inlineCard", "blockCard", "embedCard":
		what = attr("url")
	case "date":
		if ms, err := strconv.ParseInt(attr("timestamp"), 10, 64); err == nil {
			what = time.UnixMilli(ms).UTC().Format("2 Jan 2006")
		}
	case "mediaSingle", "mediaGroup", "mediaInline", "media":
		what = "image or file"
	case "table":
		what = "table"
	case "text":
		what = n.Text
	}
	if what == "" {
		what = "formatted text"
	}
	if n.Type != "text" && len(n.Content) > 0 {
		if in := strings.Join(strings.Fields(plain(n)), " "); in != "" {
			what += ", " + in
		}
	}
	what = strings.NewReplacer("⟦", "", "⟧", "", "\n", " ").Replace(what)
	if r := []rune(what); len(r) > 60 {
		what = strings.TrimSpace(string(r[:60])) + "…"
	}
	return what
}

func plain(n node) string {
	if n.Type == "text" {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(plain(c))
	}
	if n.Type != "doc" && len(n.Content) > 0 {
		b.WriteString(" ")
	}
	return b.String()
}
