package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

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
	fj.task.Subtasks = []jira.Subtask{{Key: "PMP-3", Summary: "Check <them>", Status: "Done", Done: true}, {Key: "PMP-4", Summary: "Send them", Status: "To Do"}}
	inOrder(t, show(), "1 of 2 done", `href="https://example.atlassian.net/browse/PMP-3"`, "Check &lt;them&gt;", "Send them")
}

func TestAddSubtask(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.task = jira.Task{Key: "PMP-2", Summary: "Import models", Status: "To Do"}
	if !strings.Contains(get(t, h, "/task/PMP-2").Body.String(), "data-addsub") {
		t.Error("the popup should offer to add one")
	}
	inOrder(t, post(t, h, "/task/PMP-2/subtasks", url.Values{"summary": {"Check <them>"}}, here).Body.String(), "0 of 1 done", "Check &lt;them&gt;", "data-addsub")
	fj.subtaskErr = errors.New("no")
	inOrder(t, post(t, h, "/task/PMP-2/subtasks", url.Values{"summary": {"More"}}, here).Body.String(), "0 of 1 done", "Couldn&#39;t add it: no")

	fj.noSubtasks = true
	if strings.Contains(get(t, h, "/task/PMP-2").Body.String(), "data-addsub") {
		t.Error("offered where the space has no subtasks")
	}
	fj.noSubtasks, fj.task.IsSubtask = false, true
	if strings.Contains(get(t, h, "/task/PMP-2").Body.String(), "data-addsub") {
		t.Error("offered on a subtask")
	}
	fj.task.IsSubtask, fj.task.Standing = false, true
	if strings.Contains(get(t, h, "/task/PMP-2").Body.String(), "data-addsub") {
		t.Error("offered on a General task")
	}
}

func TestTickSubtask(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.task = jira.Task{Key: "PMP-2", Subtasks: []jira.Subtask{{Key: "PMP-3", Summary: "Check them", Status: "To Do"}}}
	tick := func(done string) string {
		return post(t, h, "/task/PMP-2/subtasks/PMP-3", url.Values{"done": {done}}, here).Body.String()
	}
	inOrder(t, tick("true"), "1 of 1 done", `aria-checked="true"`)
	inOrder(t, tick("false"), "0 of 1 done", `aria-checked="false"`)
	fj.subtaskErr = errors.New("no")
	inOrder(t, tick("true"), "0 of 1 done", "Couldn&#39;t change PMP-3: no")
}

func TestListsShowSubtaskCount(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.issues[1].Subtasks, fj.issues[1].SubtasksDone = 2, 1
	page := func() string { return get(t, h, "/tasks").Body.String() }
	inOrder(t, page(), "Import models", "1 of 2 subtasks done", `<span class="n">1/2</span>`)
	if strings.Count(page(), "data-subcount") != 2 || !strings.Contains(page(), `0 of 0 subtasks done" hidden`) {
		t.Error("a task without subtasks should keep its count hidden")
	}
	// The list is right at once after a change, before Jira is read again.
	fj.task = jira.Task{Key: "PMP-2", Subtasks: []jira.Subtask{{Key: "PMP-3"}, {Key: "PMP-4", Done: true}}}
	post(t, h, "/task/PMP-2/subtasks/PMP-3", url.Values{"done": {"true"}}, here)
	inOrder(t, page(), "Import models", `<span class="n">2/2</span>`)
}

func TestTodayShowsSubtaskCount(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.issues[1].Subtasks, fj.issues[1].SubtasksDone, fj.issues[1].Status = 2, 1, "In Progress"
	const badge = `<span class="n">1/2</span>`
	page := func(path string) string { return get(t, h, path).Body.String() }
	inOrder(t, page("/"), "Your tasks in progress", "Import models", badge)

	// The running timer shows it on every page, and follows a change.
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	for _, p := range []string{"/", "/calendar", "/setup"} {
		inOrder(t, page(p), `class="timerbar"`, "PMP-2 Import models", badge, `action="/stop"`)
	}
	fj.task = jira.Task{Key: "PMP-2", Subtasks: []jira.Subtask{{Key: "PMP-3"}, {Key: "PMP-4", Done: true}}}
	post(t, h, "/task/PMP-2/subtasks/PMP-3", url.Values{"done": {"true"}}, here)
	inOrder(t, page("/setup"), "PMP-2 Import models", `<span class="n">2/2</span>`, `action="/stop"`)
}

func TestTrackedEntriesShowSubtaskCount(t *testing.T) {
	a, fj, c := testApp(t)
	fj.issues[1].Subtasks, fj.issues[1].SubtasksDone = 2, 1
	// ENG-900 is finished, so it isn't among the user's open tasks.
	fj.byKey = []jira.Issue{{Key: "ENG-900", Summary: "Old one", StatusCategory: "done", Subtasks: 3, SubtasksDone: 3}}
	a.store.Add("PMP-2", "Import models", c.t.Add(-2*time.Hour), c.t.Add(-time.Hour))
	a.store.Add("ENG-900", "Old one", c.t.Add(-26*time.Hour), c.t.Add(-25*time.Hour))
	page := func() string { return get(t, a.routes(), "/").Body.String() }
	inOrder(t, page(), "Today, Mon 21 Dec", "Import models", `<span class="n">1/2</span>`, "Yesterday, Sun 20 Dec", "Old one", `<span class="n">3/3</span>`)

	// It is read again with the task list, not on every visit.
	fj.byKey[0].SubtasksDone = 2
	inOrder(t, page(), "Old one", `<span class="n">3/3</span>`)
	c.add(jiraCacheFor + time.Minute)
	inOrder(t, page(), "Old one", `<span class="n">2/3</span>`)
}
