package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func inOrder(t *testing.T, body string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(body[at:], p)
		if i < 0 {
			t.Errorf("page should contain %q, after the parts before it", p)
			return
		}
		at += i + len(p)
	}
}

func myKeys(fj *fakeJira, week string) string {
	return strings.Join(planOf(fj.plans[week], "id-me"), ",")
}

func TestWeekAddReorderRemove(t *testing.T) {
	a, fj, _ := testApp(t) // Monday 21 December
	h := a.routes()
	change := func(do string, keys ...string) int {
		return post(t, h, "/tasks/week", url.Values{"do": {do}, "week": {"2026-12-21"}, "key": keys}, here).Code
	}
	change("add", "ENG-319")
	change("add", "PMP-2", "ENG-319")
	if got := myKeys(fj, "2026-12-21"); got != "ENG-319,PMP-2" {
		t.Fatalf("plan = %s", got)
	}
	inOrder(t, get(t, h, "/tasks/week").Body.String(), "Week of 21 December", "2 to go, 0 done", "Document it", "Import models")

	if code := change("order", "PMP-2", "XXX-1"); code != http.StatusNoContent {
		t.Errorf("order answered %d", code)
	}
	if got := myKeys(fj, "2026-12-21"); got != "PMP-2,ENG-319" {
		t.Errorf("after reordering = %s", got)
	}
	change("remove", "PMP-2")
	if got := myKeys(fj, "2026-12-21"); got != "ENG-319" {
		t.Errorf("after removing = %s", got)
	}
	if len(fj.transitions)+len(fj.assigned) != 0 {
		t.Error("planning must not change the tasks")
	}
	change("add", "NOPE-1")
	if !strings.Contains(get(t, h, "/tasks/week").Body.String(), "NOPE-1 isn&#39;t a task") {
		t.Error("should say why a task couldn't be added")
	}
}

func TestWeekOffersWhatWasntFinished(t *testing.T) {
	a, fj, c := testApp(t)
	fj.plans = map[string][]jira.WeekPlan{"2026-12-14": {{AccountID: "id-me", Name: "Me", Tasks: []string{"ENG-319", "ENG-7"}}}}
	fj.byKey = []jira.Issue{{Key: "ENG-7", Summary: "Finished thing", Status: "Done", StatusCategory: "done", ProjectKey: "ENG"}}
	if _, err := a.store.Add("ENG-319", "Document it", c.t.AddDate(0, 0, -5), c.t.AddDate(0, 0, -5).Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h := a.routes()
	body := get(t, h, "/tasks/week").Body.String()
	inOrder(t, body, "Nothing planned yet", "Not finished last week", "Document it", "2h last week", "In progress", "Import models")
	if strings.Contains(body, "Finished thing") {
		t.Error("a finished task shouldn't be offered again")
	}

	// A past week can be looked at, but not changed.
	old := get(t, h, "/tasks/week?week=2026-12-16").Body.String()
	inOrder(t, old, "Week of 14 December", "1 to go, 1 done", "Document it", "Finished thing")
	if strings.Contains(old, "Add tasks") || strings.Contains(old, `class="grip"`) {
		t.Error("a past week can't be changed")
	}
	post(t, h, "/tasks/week", url.Values{"do": {"remove"}, "week": {"2026-12-14"}, "key": {"ENG-319"}}, here)
	if got := myKeys(fj, "2026-12-14"); got != "ENG-319,ENG-7" {
		t.Errorf("past plan = %s", got)
	}
	// Next week can be planned ahead, but no further.
	if !strings.Contains(get(t, h, "/tasks/week?week=2026-12-28").Body.String(), "Week of 28 December") {
		t.Error("next week should open")
	}
	if !strings.Contains(get(t, h, "/tasks/week?week=2027-01-04").Body.String(), "Week of 21 December") {
		t.Error("later weeks fall back to this one")
	}
}

func TestWeekNewTask(t *testing.T) {
	a, fj, _ := testApp(t)
	rec := postFrom(t, a.routes(), "/new", url.Values{"epic": {"ENG-308"}, "summary": {"Write the guide"}, "plan": {"2026-12-21"}}, here+"/tasks/week?week=2026-12-21")
	if loc := rec.Header().Get("Location"); loc != "/tasks/week?week=2026-12-21" {
		t.Errorf("went to %q", loc)
	}
	if got := myKeys(fj, "2026-12-21"); got != "ENG-999" {
		t.Errorf("plan = %s", got)
	}
	if run, _ := a.store.Running(); run != nil {
		t.Error("planning a new task mustn't start it")
	}
}

func TestWeekFind(t *testing.T) {
	a, fj, _ := testApp(t)
	teamTasks(fj)
	h := a.routes()
	got := getWork(t, h, "/tasks/week/find?q=ep-17+uat")
	if len(got.Tasks) != 1 || got.Tasks[0].Key != "SCN-3" || got.Tasks[0].Who != "Sam" {
		t.Errorf("found %+v", got.Tasks)
	}
	fj.byKey = fj.children[:1]
	post(t, h, "/tasks/week", url.Values{"do": {"add"}, "key": {"SCN-3"}}, here)
	if got := getWork(t, h, "/tasks/week/find?q=uat"); len(got.Tasks) != 0 {
		t.Errorf("a planned task shouldn't be offered: %+v", got.Tasks)
	}
}

func TestWorkBoxPutsMyWeekFirst(t *testing.T) {
	a, fj, _ := testApp(t)
	teamTasks(fj)
	fj.byKey = fj.children[:1]
	fj.plans = map[string][]jira.WeekPlan{"2026-12-21": {{AccountID: "id-me", Name: "Me", Tasks: []string{"SCN-3", "ENG-319"}}}}
	h := a.routes()
	got := getWork(t, h, "/work")
	var rows []string
	for _, x := range got.Tasks {
		rows = append(rows, x.Key+" "+x.Section+" "+x.Who)
	}
	if strings.Join(rows, "; ") != "SCN-3 My week Sam; ENG-319 My week ; PMP-2 In Progress " {
		t.Errorf("tasks = %q", rows)
	}

	// Without the plans the box still works.
	a.plans, fj.plansErr = nil, errors.New("no")
	if got := getWork(t, h, "/work"); got.Error != "" || len(got.Tasks) != 2 {
		t.Errorf("reply = %+v", got)
	}
	if !strings.Contains(get(t, h, "/tasks/week").Body.String(), "read the week plans from Jira") {
		t.Error("My week should say what went wrong")
	}
}

func TestTeamPlan(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.byKey = []jira.Issue{
		{Key: "PMP-3", Summary: "Pressure test", Status: "In Progress", ProjectKey: "PMP"},
		{Key: "PMP-4", Summary: "Order seals", Status: "Done", StatusCategory: "done", ProjectKey: "PMP"},
	}
	fj.plans = map[string][]jira.WeekPlan{
		"2026-12-21": {{AccountID: "id-sam", Name: "Sam", Tasks: []string{"PMP-4", "PMP-3"}}},
		"2026-12-14": {{AccountID: "id-alex", Name: "Alex", Tasks: []string{"PMP-4"}}},
	}
	body := get(t, a.routes(), "/team/plan").Body.String()
	inOrder(t, body, "1 of 3 people have a plan", "Test User (you)", "No plan for this week yet", "Alex", "No plan for this week yet", "Week before: 1 of 1 done", "Sam", "1 of 2 done", "Pressure test", "Order seals")
}
