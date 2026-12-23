package jira

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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
		if r.URL.Path == "/rest/api/3/issue/ENG-5/transitions" {
			io.WriteString(w, `{"transitions":[{"to":{"name":"Done"}},{"to":{"name":"On Hold"}},{"to":{"name":"Done"}}]}`)
			return
		}
		if r.URL.Path == "/rest/api/3/user/assignable/search" && r.URL.Query().Get("issueKey") == "ENG-5" {
			io.WriteString(w, `[{"accountId":"2","accountType":"atlassian","displayName":"sam","active":true},{"accountId":"3","accountType":"app","displayName":"Bot","active":true},
				{"accountId":"4","accountType":"atlassian","displayName":"Gone","active":false},{"accountId":"1","accountType":"atlassian","displayName":"Alex","active":true}]`)
			return
		}
		io.WriteString(w, `{"fields":{"summary":"Do it","status":{"name":"To Do"},"priority":{"id":"3","name":"Medium"},
			"subtasks":[{"key":"ENG-6","fields":{"summary":"First","status":{"name":"Closed","statusCategory":{"key":"done"}}}},{"key":"ENG-7","fields":{"summary":"Second","status":{"name":"To Do","statusCategory":{"key":"new"}}}}],
			"description":{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"How"}]}]}},
			"editmeta":{"fields":{"description":{"required":false},"priority":{"allowedValues":[{"id":"2","name":"High"},{"id":"3","name":"Medium"}]}}}}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")

	got, err := c.Task("ENG-5")
	if err != nil || got.Summary != "Do it" || got.Priority != "3" || len(got.Priorities) != 2 || !got.CanDescribe || got.Desc.Text != "How" || got.DescHTML != "<p>How</p>" || got.PriorityName != "Medium" {
		t.Errorf("task = %+v, %v", got, err)
	}
	if len(got.Subtasks) != 2 || got.SubtasksDone() != 1 || got.Subtasks[1] != (Subtask{Key: "ENG-7", Summary: "Second", Status: "To Do"}) {
		t.Errorf("subtasks = %+v", got.Subtasks)
	}
	cs, total, err := c.Comments("ENG-5")
	if err != nil || total != 3 || len(cs) != 1 || !strings.Contains(string(cs[0].Body), "☑") || cs[0].At.IsZero() {
		t.Errorf("comments = %+v, %d, %v", cs, total, err)
	}

	if s, err := c.Statuses("ENG-5"); err != nil || len(s) != 2 || s[0] != "Done" || s[1] != "On Hold" {
		t.Errorf("statuses = %q, %v", s, err)
	}
	if p, err := c.Assignees("ENG-5"); err != nil || len(p) != 2 || p[0].Name != "Alex" || p[1].ID != "2" {
		t.Errorf("assignees = %+v, %v", p, err)
	}

	high, nobody, sam := "2", "", "7"
	if err := c.EditTask("ENG-5", TaskEdit{Priority: &high, Assignee: &nobody, Description: json.RawMessage("null")}); err != nil {
		t.Fatal(err)
	}
	if err := c.EditTask("ENG-5", TaskEdit{Assignee: &sam}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddComment("ENG-5", "Done"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`PUT /rest/api/3/issue/ENG-5 {"fields":{"assignee":null,"description":null,"priority":{"id":"2"}}}`,
		`PUT /rest/api/3/issue/ENG-5 {"fields":{"assignee":{"accountId":"7"}}}`,
		`POST /rest/api/3/issue/ENG-5/comment {"body":{"content":[{"type":"paragraph","content":[{"type":"text","text":"Done"}]}],"type":"doc","version":1}}`,
	}
	if !slices.Equal(sent, want) {
		t.Errorf("sent %q", sent)
	}

	for _, key := range []string{"EP-17", "../x", ""} {
		_, err := c.Task(key)
		if err == nil || c.EditTask(key, TaskEdit{Priority: &high}) == nil || c.AddComment(key, "x") == nil || len(sent) != len(want) {
			t.Errorf("%q must be refused", key)
		}
	}
}
