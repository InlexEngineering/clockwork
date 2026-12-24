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
		Key: "PMP-2", Summary: "Import models", Status: "In Progress", Priority: "3", DescHTML: "<p>Import <em>them</em> all</p>", CanDescribe: true, CanAssign: true, Assignee: "Test User", AssigneeID: "id-me",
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
	for _, want := range []string{"Import models", `<option value="3" selected>Medium</option>`, "Import them all</textarea>", "<option selected>In Progress</option><option>On Hold</option><option>Done</option>", `<option value="id-me" selected>Test User</option>`, "Sam Example", "<p>Looks good</p>", "<p>Import <em>them</em> all</p>", "11 older in Jira"} {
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
	if !strings.Contains(r.Error, "changed in Jira") || len(r.Saved) != 0 || len(fj.taskEdits)+len(fj.comments) != 0 {
		t.Errorf("reply = %+v, edits %v, comments %v", r, fj.taskEdits, fj.comments)
	}
}

func TestTaskSaveCommentFails(t *testing.T) {
	fj, save, _ := taskApp(t)
	fj.commentErr = errors.New("no")
	r := save(url.Values{"priority": {"2"}, "was_priority": {"3"}, "comment": {"Hi"}})
	if strings.Join(r.Saved, ",") != "priority" || r.Error != "Saved the priority, but couldn't add the comment: no" {
		t.Errorf("reply = %+v", r)
	}
}

func TestTaskSaveStatusAndAssignee(t *testing.T) {
	fj, save, _ := taskApp(t)
	r := save(url.Values{"status": {"Done"}, "was_status": {"In Progress"}, "assignee": {""}, "was_assignee": {"id-me"}, "comment": {"Finished"}})
	if r.Error != "" || !r.Reload || r.Text != "Saved the assignee, comment and status on PMP-2 in Jira." {
		t.Errorf("reply = %+v", r)
	}
	if len(fj.taskEdits) != 1 || *fj.taskEdits[0].Assignee != "" || strings.Join(fj.transitions, ",") != "PMP-2->Done" {
		t.Errorf("edits %+v, transitions %v", fj.taskEdits, fj.transitions)
	}
	fj.noTransition = true
	r = save(url.Values{"status": {"Done"}, "was_status": {"In Progress"}, "priority": {"2"}, "was_priority": {"3"}})
	if !strings.HasPrefix(r.Error, "Saved the priority, but couldn't move it to Done") || strings.Join(r.Saved, ",") != "priority" {
		t.Errorf("reply = %+v", r)
	}
}

func TestMarkAsDone(t *testing.T) {
	fj, save, show := taskApp(t)
	if !strings.Contains(show(), `data-finish="In Progress"`) {
		t.Error("the popup should offer to mark it as done")
	}
	r := save(url.Values{"status": {"Done"}, "was_status": {"In Progress"}})
	if r.Error != "" || !r.Reload || r.Text != "Moved PMP-2 to Done in Jira." || strings.Join(fj.transitions, ",") != "PMP-2->Done" {
		t.Errorf("reply = %+v, transitions %v", r, fj.transitions)
	}
	fj.task.Status = "Done"
	if strings.Contains(show(), "data-finish=") {
		t.Error("offered on a task that is done")
	}
	fj.task.Status, fj.task.Standing = "In Progress", true
	if strings.Contains(show(), "data-finish=") {
		t.Error("offered on a General task")
	}
}

func TestStandingTaskKeepsStatusAndAssignee(t *testing.T) {
	fj, _, show := taskApp(t)
	fj.task.Standing = true
	if page := show(); strings.Contains(page, `name="status"`) || strings.Contains(page, `name="assignee"`) {
		t.Error("a General task's status and assignee can't be changed")
	}
}
