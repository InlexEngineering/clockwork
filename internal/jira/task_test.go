package jira

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTask(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			b, _ := io.ReadAll(r.Body)
			sent = append(sent, r.Method+" "+r.URL.Path+" "+string(b))
			return
		}
		if r.URL.Path == "/rest/api/3/issue/ENG-5/comment" {
			io.WriteString(w, `{"total":3,"comments":[{"author":{"displayName":"Sam"},"created":"2026-12-20T14:05:00.000+1100","body":{"type":"doc","content":[
				{"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"a"}]},{"type":"taskItem","attrs":{"state":"TODO"},"content":[{"type":"text","text":"b"}]}]}]}}]}`)
			return
		}
		io.WriteString(w, `{"fields":{"summary":"Do it","status":{"name":"To Do"},"priority":{"id":"3","name":"Medium"},
			"description":{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"How"}]}]}},
			"editmeta":{"fields":{"description":{"required":false},"priority":{"allowedValues":[{"id":"2","name":"High"},{"id":"3","name":"Medium"}]}}}}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")

	got, err := c.Task("ENG-5")
	if err != nil || got.Summary != "Do it" || got.Priority != "3" || len(got.Priorities) != 2 || !got.CanDescribe || got.Desc.Text != "How" {
		t.Errorf("task = %+v, %v", got, err)
	}
	cs, total, err := c.Comments("ENG-5")
	if err != nil || total != 3 || len(cs) != 1 || cs[0].Text != "☑ a\n☐ b" || cs[0].At.IsZero() {
		t.Errorf("comments = %+v, %d, %v", cs, total, err)
	}

	high := "2"
	if err := c.EditTask("ENG-5", TaskEdit{Priority: &high, Description: json.RawMessage("null")}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddComment("ENG-5", "Done"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`PUT /rest/api/3/issue/ENG-5 {"fields":{"description":null,"priority":{"id":"2"}}}`,
		`POST /rest/api/3/issue/ENG-5/comment {"body":{"content":[{"type":"paragraph","content":[{"type":"text","text":"Done"}]}],"type":"doc","version":1}}`,
	}
	if len(sent) != 2 || sent[0] != want[0] || sent[1] != want[1] {
		t.Errorf("sent %q", sent)
	}

	for _, key := range []string{"EP-17", "../x", ""} {
		_, err := c.Task(key)
		if err == nil || c.EditTask(key, TaskEdit{Priority: &high}) == nil || c.AddComment(key, "x") == nil || len(sent) != 2 {
			t.Errorf("%q must be refused", key)
		}
	}
}
