package adf

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
)

func doc(blocks string) json.RawMessage {
	return json.RawMessage(`{"type":"doc","version":1,"content":[` + blocks + `]}`)
}

const (
	para  = `{"type":"paragraph","content":[{"type":"text","text":"Fix the "},{"type":"text","text":"rated","marks":[{"type":"strong"}]},{"type":"text","text":" plate, see "},{"type":"text","text":"the drawing","marks":[{"type":"link","attrs":{"href":"https://example.com/d"}}]}]}`
	tasks = `{"type":"taskList","attrs":{"localId":"l1"},"content":[
		{"type":"taskItem","attrs":{"localId":"a","state":"TODO"},"content":[{"type":"text","text":"Brief the team"}]},
		{"type":"taskItem","attrs":{"localId":"b","state":"DONE"},"content":[{"type":"text","text":"Move \\_Exports to $/Designs"}]}]}`
	image = `{"type":"mediaSingle","attrs":{"layout":"center"},"content":[{"type":"media","attrs":{"id":"m1","type":"file","collection":"","width":400}}]}`
)

func TestRead(t *testing.T) {
	for name, c := range map[string]struct{ blocks, want string }{
		"formatting": {para, "Fix the **rated** plate, see [the drawing](https://example.com/d)"},
		"checklist":  {tasks, "- [ ] Brief the team\n- [x] Move \\_Exports to $/Designs"},
		"nested lists": {`{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},
			{"type":"orderedList","attrs":{"order":1},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"},{"type":"hardBreak"},{"type":"text","text":"more"}]}]}]}`,
			"- one\n  1. a\n- two\n  more"},
		"heading, rule, code": {`{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Goal"}]},{"type":"rule"},{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a\n\n- b"}]}`,
			"## Goal\n\n---\n\n```go\na\n\n- b\n```"},
		"image":                   {para + "," + image, "Fix the **rated** plate, see [the drawing](https://example.com/d)\n\n⟦1: image or file⟧"},
		"mention":                 {`{"type":"paragraph","content":[{"type":"text","text":"Ask "},{"type":"mention","attrs":{"id":"x","text":"@Sam"}},{"type":"text","text":" first"}]}`, "Ask ⟦1: @Sam⟧ first"},
		"coloured":                {`{"type":"paragraph","content":[{"type":"text","text":"now","marks":[{"type":"textColor","attrs":{"color":"#ff0000"}}]}]}`, "⟦1: now⟧"},
		"looks like formatting":   {`{"type":"paragraph","content":[{"type":"text","text":"2*3*4 and MODEL_AREA_X"}]}`, `2\*3\*4 and MODEL_AREA_X`},
		"looks like a list":       {`{"type":"paragraph","content":[{"type":"text","text":"1. not a list"},{"type":"hardBreak"},{"type":"text","text":"* nor this"}]}`, "\\1. not a list\n\\* nor this"},
		"address":                 {`{"type":"paragraph","content":[{"type":"text","text":"At https://example.com/a_b."}]}`, "At https://example.com/a_b."},
		"blank line in paragraph": {`{"type":"paragraph","content":[{"type":"text","text":"a"},{"type":"hardBreak"},{"type":"hardBreak"},{"type":"text","text":"b"}]}`, "a\n\nb"},
		"empty paragraphs":        {`{"type":"paragraph"},{"type":"paragraph","content":[]}`, ""},
		"bold with a space":       {`{"type":"paragraph","content":[{"type":"text","text":"Note: ","marks":[{"type":"strong"}]},{"type":"text","text":"x"}]}`, "**Note:** x"},
	} {
		d := Read(doc(c.blocks))
		if d.Text != c.want || d.ReadOnly {
			t.Errorf("%s: got %q (read only %v), want %q", name, d.Text, d.ReadOnly, c.want)
		}
	}
	if d := Read(nil); d.Text != "" || d.ReadOnly || Read(json.RawMessage("null")).ReadOnly {
		t.Error("no description should be an empty one")
	}
	if !Read(json.RawMessage(`"old text"`)).ReadOnly {
		t.Error("something that isn't rich text can't be edited")
	}
}

func TestEditKeepsTheRest(t *testing.T) {
	d := Read(doc(para + "," + image + "," + tasks))
	out, err := d.Write(strings.Replace(d.Text, "[ ] Brief", "[x] Brief", 1) + "\r\n\r\nDone in C:\\work\\*new*")
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Content []json.RawMessage }
	if err := json.Unmarshal(out, &got); err != nil || len(got.Content) != 4 {
		t.Fatalf("%v in %s", err, out)
	}
	compact := func(s string) string {
		var v any
		_ = json.Unmarshal([]byte(s), &v)
		b, _ := json.Marshal(v)
		return string(b)
	}
	for i, want := range []string{para, image} {
		if compact(string(got.Content[i])) != compact(want) {
			t.Errorf("block %d changed to %s", i, got.Content[i])
		}
	}
	if s := string(got.Content[2]); strings.Count(s, `"DONE"`) != 2 || strings.Count(s, `"localId":"`) != 3 {
		t.Errorf("checklist = %s", s)
	}
}

func TestWriteNew(t *testing.T) {
	out, err := Doc{}.Write("First **bold *both*** and `x*y*`\nsecond line\n\n- a\n  - [ ] b\n1. c\n\nhttps://example.com \\\\server\\share")
	want := `{"content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"First "},{"type":"text","text":"bold","marks":[{"type":"strong"}]},{"type":"text","text":" "},{"type":"text","text":"both","marks":[{"type":"strong"},{"type":"em"}]},{"type":"text","text":" and "},{"type":"text","text":"x*y*","marks":[{"type":"code"}]},{"type":"hardBreak"},{"type":"text","text":"second line"}]},` +
		`{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]},{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"[ ] b"}]}]}]}]}]},` +
		`{"type":"orderedList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"c"}]}]}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"https://example.com","marks":[{"type":"link","attrs":{"href":"https://example.com"}}]},{"type":"text","text":" \\\\server\\share"}]}` +
		`],"type":"doc","version":1}`
	if err != nil || string(out) != want {
		t.Errorf("got  %s\nwant %s\n%v", out, want, err)
	}
	if out, _ := (Doc{}).Write(" \n"); string(out) != "null" {
		t.Errorf("empty text = %s", out)
	}
}

func TestHeldBlockInALine(t *testing.T) {
	d := Read(doc(image))
	if _, err := d.Write("see " + d.Text); err == nil {
		t.Error("an image in the middle of a line can't be saved")
	}
	if out, err := d.Write(""); err != nil || string(out) != "null" {
		t.Errorf("removing it = %s, %v", out, err)
	}
}

// Whatever is typed, parsing must not fail or panic, and what it makes must
// read back as the same thing.
func TestTypedTextSurvives(t *testing.T) {
	bits := []string{"*", "**", "~~", "`", "[", "](https://a.b/c)", "]", "\\", " ", "\n", "\n\n", "- ", "- [ ] ", "1. ", "# ", "a", "b c", "  ", "⟦1: x⟧", "https://a.b", "```", "---", "."}
	r := rand.New(rand.NewSource(1))
	for range 5000 {
		var b strings.Builder
		for range 1 + r.Intn(12) {
			b.WriteString(bits[r.Intn(len(bits))])
		}
		out, err := Doc{}.Write(b.String())
		if err != nil {
			t.Fatalf("%q: %v", b.String(), err)
		}
		d := Read(out)
		if d.ReadOnly {
			t.Fatalf("%q can't be edited again: %s", b.String(), out)
		}
		again, err := d.Write(d.Text)
		if err != nil || Read(again).Text != d.Text {
			t.Fatalf("%q changed: %s then %s (%v)", b.String(), out, again, err)
		}
	}
}
