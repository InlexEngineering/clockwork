package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/adf"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

func taskApp(t *testing.T) (*fakeJira, func(url.Values) taskReply, func() string) {
	t.Helper()
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.task = jira.Task{
		Key: "PMP-2", Summary: "Import models", Status: "In Progress", Priority: "3", CanDescribe: true,
		Priorities: []jira.Priority{{ID: "2", Name: "High"}, {ID: "3", Name: "Medium"}},
		Desc:       adf.Read(json.RawMessage(`{"type":"doc","version":1,"content":[{"type":"paragraph","content":[{"type":"text","text":"Import them all"}]}]}`)),
	}
	save := func(form url.Values) taskReply {
		rec := post(t, h, "/task/PMP-2", form, here)
		var r taskReply
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("%v in %q", err, rec.Body)
		}
		return r
	}
	show := func() string {
		req := httptest.NewRequest("GET", here+"/task/PMP-2", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	return fj, save, show
}

func TestTaskPopupShowsTheTask(t *testing.T) {
	_, _, show := taskApp(t)
	page := show()
	for _, want := range []string{"Import models", `<option value="3" selected>Medium</option>`, "Import them all</textarea>", "Sam Example", "Looks &lt;good&gt;", "11 older in Jira"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in %s", want, page)
		}
	}
}

func TestTaskSave(t *testing.T) {
	fj, save, _ := taskApp(t)
	form := func(priority, description, comment string) url.Values {
		return url.Values{"priority": {priority}, "was_priority": {"3"}, "description": {description}, "was_description": {fj.task.Desc.Version}, "comment": {comment}}
	}
	if r := save(form("3", "Import them all\r\n", " ")); r.Error != "" || len(fj.taskEdits) != 0 || len(fj.comments) != 0 {
		t.Errorf("saving without changes: %+v, %v, %v", r, fj.taskEdits, fj.comments)
	}
	r := save(form("2", "Import some", "Half are enough"))
	if r.Text != "Saved the priority, description and comment on PMP-2 in Jira." {
		t.Errorf("reply = %+v", r)
	}
	if len(fj.taskEdits) != 1 || *fj.taskEdits[0].Priority != "2" || !strings.Contains(string(fj.taskEdits[0].Description), "Import some") {
		t.Errorf("edits = %+v", fj.taskEdits)
	}
	if len(fj.comments) != 1 || fj.comments[0] != "PMP-2: Half are enough" {
		t.Errorf("comments = %q", fj.comments)
	}
	save(form("2", "Import them all", ""))
	if len(fj.taskEdits) != 2 || fj.taskEdits[1].Description != nil {
		t.Errorf("only the priority changed, sent %+v", fj.taskEdits)
	}
}

func TestTaskSaveNeverOverwritesSomeoneElse(t *testing.T) {
	fj, save, _ := taskApp(t)
	r := save(url.Values{"description": {"Mine"}, "was_description": {"older"}, "comment": {"Hi"}})
	if !strings.Contains(r.Error, "changed in Jira") || r.Edited || len(fj.taskEdits)+len(fj.comments) != 0 {
		t.Errorf("reply = %+v, edits %v, comments %v", r, fj.taskEdits, fj.comments)
	}
}

func TestTaskSaveCommentFails(t *testing.T) {
	fj, save, _ := taskApp(t)
	fj.commentErr = errors.New("no")
	r := save(url.Values{"priority": {"2"}, "was_priority": {"3"}, "comment": {"Hi"}})
	if !r.Edited || r.Error != "Saved the priority, but couldn't add the comment: no" {
		t.Errorf("reply = %+v", r)
	}
}
