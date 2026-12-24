package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func getWork(t *testing.T, h http.Handler, path string) workReply {
	t.Helper()
	var v workReply
	if err := json.Unmarshal(get(t, h, path).Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// workJira adds EP-17, with a task nobody has and a teammate's.
func workJira(fj *fakeJira) {
	fj.eps = []jira.Issue{{Key: "EP-17", Summary: "Scanner", ProjectKey: "EP"}, {Key: "EP-82", Summary: "Pumps", ProjectKey: "EP"}, {Key: "EP-90", Summary: "Later one", ProjectKey: "EP"}}
	fj.roadmap = map[int]string{17: "Now", 90: "Later"}
	fj.epics = map[int][]jira.Issue{17: {
		{Key: "SCN-1", Summary: "EP-17 Scanner", ProjectKey: "SCN", IsEpic: true},
		{Key: "PMP-1", Summary: "EP-82 Pumps, after EP-17", ProjectKey: "PMP", IsEpic: true},
	}}
	fj.children = []jira.Issue{
		{Key: "SCN-3", Summary: "UAT fixes", Status: "In Progress", Assignee: "Sam", ProjectKey: "SCN", ParentKey: "SCN-1"},
		{Key: "SCN-2", Summary: "UAT", Status: "To Do", ProjectKey: "SCN", ParentKey: "SCN-1"},
		{Key: "PMP-9", Summary: "Other", Status: "To Do", ProjectKey: "PMP", ParentKey: "PMP-1"},
	}
	fj.byKey = append([]jira.Issue{}, fj.children...)
}

func TestWorkSuggestions(t *testing.T) {
	a, fj, c := testApp(t)
	workJira(fj)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"ENG-319"}}, here)
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)

	all := getWork(t, h, "/work")
	if len(all.Tasks) != 2 || all.Tasks[0].Key != "ENG-319" || all.Tasks[0].Section != "Recent" || all.Tasks[1].Section != "In Progress" {
		t.Errorf("tasks = %+v", all.Tasks)
	}
	var eps []int
	for _, e := range all.EPs {
		eps = append(eps, e.N)
	}
	// Tracked, then with a task of mine, then by roadmap.
	if len(eps) != 4 || eps[0] != 103 || eps[1] != 82 || eps[2] != 17 || eps[3] != 90 {
		t.Errorf("EPs = %v", eps)
	}

	one := getWork(t, h, "/work/ep/17")
	if len(one.Epics) != 1 || one.Epics[0].Key != "SCN-1" {
		t.Errorf("epics = %+v (another EP's epic must be left out)", one.Epics)
	}
	if len(one.Tasks) != 2 || one.Tasks[0].Key != "SCN-2" || one.Tasks[0].Section != "Unassigned" || one.Tasks[1].Who != "Sam" {
		t.Errorf("tasks = %+v", one.Tasks)
	}
}

func TestWorkEPsOfTheWeekComeFirst(t *testing.T) {
	a, fj, _ := testApp(t)
	workJira(fj)
	fj.byKey[1].ParentSummary = "EP-17 Scanner"
	// EP-90 as a whole, and a task of EP-17 that isn't the user's.
	fj.plans = map[string][]jira.WeekPlan{"2026-12-21": {{AccountID: "id-me", Name: "Me", Tasks: []string{"SCN-2"}, EPs: []int{90}}}}
	var got []string
	for _, e := range getWork(t, a.routes(), "/work").EPs {
		got = append(got, strconv.Itoa(e.N)+" "+e.Section)
	}
	if s := strings.Join(got, ", "); s != "90 My week, 17 My week, 103 EPs with your tasks, 82 EPs with your tasks" {
		t.Errorf("EPs = %s", s)
	}
}

func TestWorkBoxOnlyWhileNothingRuns(t *testing.T) {
	a, _, _ := testApp(t)
	h := a.routes()
	for _, p := range []string{"/", "/calendar", "/review", "/tasks", "/tasks/quiet", "/team", "/setup"} {
		if !strings.Contains(get(t, h, p).Body.String(), "What are you working on?") {
			t.Errorf("%s should have the box", p)
		}
	}
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	if strings.Contains(get(t, h, "/calendar").Body.String(), "What are you working on?") {
		t.Error("a running timer replaces the box")
	}
}

func TestWorkStart(t *testing.T) {
	start := func(key string, prep func(*fakeJira)) (*app, *fakeJira, string) {
		a, fj, _ := testApp(t)
		workJira(fj)
		if prep != nil {
			prep(fj)
		}
		post(t, a.routes(), "/work/start", url.Values{"key": {key}}, here)
		run, _ := a.store.Running()
		if run == nil {
			return a, fj, ""
		}
		return a, fj, run.Key
	}

	a, fj, run := start("SCN-2", nil)
	if run != "SCN-2" || strings.Join(fj.assigned, ",") != "SCN-2" || strings.Join(fj.transitions, ",") != "SCN-2->In Progress" || !strings.Contains(a.flash.Text, "Assigned it to you.") {
		t.Errorf("unassigned: run %q assigned %v moved %v flash %q", run, fj.assigned, fj.transitions, a.flash.Text)
	}
	a, _, run = start("SCN-2", func(f *fakeJira) { f.assignErr = errors.New("no permission") })
	if run != "SCN-2" || !strings.Contains(a.flash.Text, "Couldn't assign it to you: no permission") {
		t.Errorf("failed assign: run %q flash %q", run, a.flash.Text)
	}
	a, fj, run = start("SCN-3", nil)
	if run != "SCN-3" || fj.assigned != nil || fj.transitions != nil || !strings.Contains(a.flash.Text, "assigned to Sam") {
		t.Errorf("teammate's: run %q assigned %v moved %v", run, fj.assigned, fj.transitions)
	}
	_, fj, run = start("PMP-2", nil)
	if run != "PMP-2" || fj.assigned != nil {
		t.Errorf("mine: run %q assigned %v", run, fj.assigned)
	}
	for _, bad := range []jira.Issue{{Key: "EP-17", ProjectKey: "EP"}, {Key: "SCN-1", ProjectKey: "SCN", IsEpic: true}} {
		_, fj, run = start(bad.Key, func(f *fakeJira) { f.byKey = []jira.Issue{bad} })
		if run != "" || fj.assigned != nil || fj.transitions != nil {
			t.Errorf("%s must be refused", bad.Key)
		}
	}
}

func TestResumeFinishedTask(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.byKey = []jira.Issue{{Key: "SCN-8", Summary: "Old", Status: "Done", StatusCategory: "done", ProjectKey: "SCN"}}
	post(t, a.routes(), "/work/start", url.Values{"key": {"SCN-8"}}, here)
	if run, _ := a.store.Running(); run == nil || run.Key != "SCN-8" || fj.transitions != nil || fj.assigned != nil {
		t.Errorf("running %+v moved %v assigned %v", run, fj.transitions, fj.assigned)
	}
	if !strings.Contains(a.flash.Text, "Done in Jira") {
		t.Errorf("flash = %q", a.flash.Text)
	}
}

func TestStartFromEndOfEntry(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	post(t, h, "/work/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)
	first, _ := a.store.Entries(startOfDay(c.t), c.t)
	id := strconv.FormatInt(first[0].ID, 10)
	c.add(30 * time.Minute)
	post(t, h, "/work/start", url.Values{"key": {"ENG-319"}, "after": {id}}, here)
	run, _ := a.store.Running()
	if run == nil || !run.Start.Equal(first[0].End) || !strings.Contains(a.flash.Text, "Started ENG-319 from 10:00.") {
		t.Fatalf("running %+v flash %q", run, a.flash.Text)
	}
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)
	// Something was tracked after it now, so it can't be used again, and a
	// new task must not be created for nothing.
	post(t, h, "/work/start", url.Values{"key": {"PMP-2"}, "after": {id}}, here)
	post(t, h, "/new", url.Values{"epic": {"ENG-308"}, "summary": {"x"}, "after": {id}}, here)
	post(t, h, "/work/start", url.Values{"key": {"PMP-2"}, "after": {"999"}}, here)
	if run, _ := a.store.Running(); run != nil || fj.created != nil {
		t.Errorf("running %+v created %v", run, fj.created)
	}
}

func TestReviewResumeButton(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	if strings.Contains(get(t, h, "/review").Body.String(), `class="resume"`) {
		t.Error("the running task needs no Resume")
	}
	post(t, h, "/stop", nil, here)
	if !strings.Contains(get(t, h, "/review").Body.String(), `form="resumeform" name="key" value="PMP-2"`) {
		t.Error("expected a Resume button")
	}
}

func TestNewTaskInPickedEP(t *testing.T) {
	a, fj, _ := testApp(t)
	workJira(fj)
	h := a.routes()
	post(t, h, "/new", url.Values{"ep": {"17"}, "epic": {"PMP-1x"}, "summary": {"x"}}, here)
	if fj.created != nil {
		t.Fatalf("created = %v", fj.created)
	}
	post(t, h, "/new", url.Values{"ep": {"17"}, "epic": {"SCN-1"}, "summary": {"Site visit"}}, here)
	if strings.Join(fj.created, ",") != "SCN-1:Site visit" {
		t.Errorf("created = %v", fj.created)
	}
	if run, _ := a.store.Running(); run == nil || run.Key != "ENG-999" {
		t.Errorf("running = %+v", run)
	}
}
