package jira

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestADFText(t *testing.T) {
	doc := `{"type":"doc","version":1,"content":[
	  {"type":"heading","content":[{"type":"text","text":"Goal"}]},
	  {"type":"paragraph","content":[{"type":"text","text":"Make the widget "},{"type":"text","text":"faster","marks":[{"type":"strong"}]},{"type":"hardBreak"},{"type":"text","text":"and cheaper."}]},
	  {"type":"bulletList","content":[
	    {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]},
	    {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"text":"@Sam Example"}}]}]}
	  ]}
	]}`
	got := ADFText(json.RawMessage(doc))
	want := "Goal\nMake the widget faster\nand cheaper.\n• one\n• @Sam Example"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if ADFText(json.RawMessage("null")) != "" || ADFText(nil) != "" {
		t.Fatal("null description should be empty")
	}
	if ADFText(json.RawMessage(`"plain"`)) != "plain" {
		t.Fatal("string description should pass through")
	}
}

func TestShorten(t *testing.T) {
	if shorten("short", 10) != "short" {
		t.Fatal("short text changed")
	}
	got := shorten(strings.Repeat("word ", 50), 30)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > 31 || strings.Contains(got, "wor…") {
		t.Fatalf("bad cut %q", got)
	}
}
