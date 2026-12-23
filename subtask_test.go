package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestSubtaskIsNeverTimedOrPlanned(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	// PMP-3 is a step of PMP-2, one of the user's tasks.
	fj.byKey = []jira.Issue{{Key: "PMP-3", Summary: "Check them", Status: "To Do", ProjectKey: "PMP", ParentKey: "PMP-2", ParentSummary: "Import models", IsSubtask: true}}
	fj.byKey = append(fj.byKey, fj.issues...)

	post(t, h, "/tasks/week", url.Values{"do": {"add"}, "key": {"PMP-3"}}, here)
	if len(fj.plans) != 0 {
		t.Errorf("planned %+v", fj.plans)
	}
	a.setFlash("", "")
	post(t, h, "/work/start", url.Values{"key": {"PMP-3"}}, here)
	if run, _ := a.store.Running(); run == nil || run.Key != "PMP-2" || len(fj.assigned) != 0 {
		t.Fatalf("running %+v, assigned %v; want the timer on its task", run, fj.assigned)
	}
	if body := get(t, h, "/").Body.String(); !strings.Contains(body, "PMP-3 is a subtask, so the time goes on its task.") {
		t.Error("the page should say why the timer is on another task")
	}
}

func TestTrayStartsTheSubtasksTask(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.byKey = []jira.Issue{{Key: "PMP-3", ProjectKey: "PMP", ParentKey: "PMP-2", IsSubtask: true}, fj.issues[1]}
	a.trayStart(trayTask{Key: "PMP-3", Summary: "Check them"})
	if run, _ := a.store.Running(); run == nil || run.Key != "PMP-2" || run.Summary != "Import models" {
		t.Errorf("running = %+v", run)
	}
}

func TestTaskPopupListsSubtasks(t *testing.T) {
	fj, _, show := taskApp(t)
	if strings.Contains(show(), "Subtasks") {
		t.Error("a task without subtasks shouldn't mention them")
	}
	fj.task.Subtasks = []jira.Subtask{{Key: "PMP-3", Summary: "Check <them>", Status: "Done", Done: true}, {Key: "PMP-4", Summary: "Send them", Status: "To Do"}}
	inOrder(t, show(), "1 of 2 done", `href="https://example.atlassian.net/browse/PMP-3"`, "Check &lt;them&gt;", "Send them")
}
