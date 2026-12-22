package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func teamTasks(fj *fakeJira) {
	for i := range fj.issues {
		fj.issues[i].Assignee, fj.issues[i].AssigneeID = "Me Myself", "id-me"
	}
	fj.children = []jira.Issue{
		{Key: "SCN-3", Summary: "UAT fixes", Status: "Waiting", Assignee: "Sam", AssigneeID: "id-sam", ProjectKey: "SCN", ParentKey: "SCN-1", ParentSummary: "EP-17 Scanner", ParentIsEpic: true},
		{Key: "SCN-2", Summary: "Site visit", Status: "To Do", ProjectKey: "SCN", ParentKey: "SCN-1", ParentSummary: "EP-17 Scanner", ParentIsEpic: true},
		{Key: "GEN-2", Summary: "Admin", Status: "To Do", ProjectKey: jira.GeneralProject, ParentKey: "GEN-1", ParentSummary: "General", ParentIsEpic: true},
	}
}

func TestTasksAssigneeFilter(t *testing.T) {
	a, fj, _ := testApp(t)
	teamTasks(fj)
	h := a.routes()
	row := func(key string) string { return `<input type="hidden" name="key" value="` + key + `">` }
	for path, want := range map[string]string{
		"/tasks":              "ENG-319 PMP-2",
		"/tasks?who=id-me":    "ENG-319 PMP-2",
		"/tasks?who=id-sam":   "SCN-3",
		"/tasks?who=none":     "SCN-2",
		"/tasks?who=all":      "ENG-319 PMP-2 SCN-2 SCN-3 GEN-2",
		"/tasks?who=id-other": "",
	} {
		if path == "/tasks?who=id-sam" || path == "/tasks" {
			fj.teamOpenCalls = 0
		}
		body := get(t, h, path).Body.String()
		var got []string
		for _, k := range []string{"ENG-319", "PMP-2", "SCN-2", "SCN-3", "GEN-2"} {
			if strings.Contains(body, row(k)) {
				got = append(got, k)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s lists %v, want %s", path, got, want)
		}
		if path == "/tasks" && fj.teamOpenCalls != 0 {
			t.Error("the user's own tasks shouldn't need everyone's")
		}
		if !strings.Contains(body, `id="filterbtn"`) {
			t.Errorf("%s should have the Filter button", path)
		}
	}
	body := get(t, h, "/tasks?who=id-sam").Body.String()
	for _, want := range []string{"Assignee: Sam", `data-status="waiting"`, `action="/work/start"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Sam's tasks should contain %q", want)
		}
	}
	if strings.Contains(body, "+ New task</summary>") {
		t.Error("a new task would be the user's, so it doesn't belong in Sam's list")
	}
}

func TestTasksPeople(t *testing.T) {
	a, fj, _ := testApp(t)
	teamTasks(fj)
	h := a.routes()
	var got peopleReply
	if err := json.Unmarshal(get(t, h, "/tasks/people").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.People) != 1 || got.People[0] != (person{ID: "id-sam", Name: "Sam", Open: 1}) || got.Unassigned != 1 {
		t.Errorf("people = %+v (the user and standing tasks are left out)", got)
	}
	get(t, h, "/tasks/people")
	if fj.teamOpenCalls != 1 {
		t.Errorf("read everyone's tasks %d times, want 1", fj.teamOpenCalls)
	}

	// Taking a task reads them again, and goes back to the same list.
	fj.byKey = fj.children[1:2]
	rec := postFrom(t, h, "/work/start", url.Values{"key": {"SCN-2"}}, here+"/tasks?who=none")
	if loc := rec.Header().Get("Location"); loc != "/tasks?who=none" {
		t.Errorf("went to %q", loc)
	}
	if strings.Join(fj.assigned, ",") != "SCN-2" {
		t.Errorf("assigned = %v", fj.assigned)
	}
	get(t, h, "/tasks/people")
	if fj.teamOpenCalls != 2 {
		t.Errorf("read everyone's tasks %d times, want 2", fj.teamOpenCalls)
	}
}

func TestRefreshStaysOnTheTab(t *testing.T) {
	a, _, _ := testApp(t)
	if loc := postFrom(t, a.routes(), "/refresh", nil, here+"/tasks?who=all").Header().Get("Location"); loc != "/tasks?who=all" {
		t.Errorf("went to %q", loc)
	}
}
