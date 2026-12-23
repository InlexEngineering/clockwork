package today

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

func TestEPNumber(t *testing.T) {
	cases := map[string]int{
		"EP-82 Pump upgrade":         82,
		"EP102-26203 Example Client": 102,
		"EP-68 - Docs":               68,
		"EP 7 thing":                 7,
		"ep-5 lower":                 5,
		"General admin":              0,
		"STEP-1 not an EP":           0,
	}
	for in, want := range cases {
		if got := EPNumber(in); got != want {
			t.Errorf("EPNumber(%q) = %d, want %d", in, got, want)
		}
	}
}

func issue(key, status, parentKey, parentSummary string) jira.Issue {
	return jira.Issue{Key: key, Summary: "Task " + key, Status: status, ProjectKey: projectOf(key),
		ParentKey: parentKey, ParentSummary: parentSummary, ParentIsEpic: parentKey != ""}
}

func TestBuildGroupsByEP(t *testing.T) {
	issues := []jira.Issue{
		issue("ENG-319", "Inbox", "ENG-308", "EP-103 Widget redesign"),
		issue("ENG-318", "In Progress", "ENG-308", "EP-103 Widget redesign"),
		issue("SEN-408", "To Do", "SEN-268", "EP-68 - Sensor updates"),
		issue("DOC-71", "In Progress", "SEN-175", "EP-68 - Docs"),
		issue("ENG-163", "In Progress", "ENG-160", "General admin"),
		issue("ENG-307", "Up Next", "", ""),
		{Key: "PMP-1", Summary: "EP-82 Pump upgrade", IsEpic: true, ProjectKey: "PMP", Status: "Inbox"},
		{Key: "EP-5", Summary: "An idea", ProjectKey: "EP", Status: "Inbox"},
	}
	now := time.Date(2026, 12, 21, 15, 0, 0, 0, time.Local)
	span := func(key string, start, end time.Time) timelog.Entry {
		return timelog.Entry{Key: key, Start: start, End: end}
	}
	entries := []timelog.Entry{
		span("DOC-71", now.Add(-5*time.Hour), now.Add(-210*time.Minute)),
		span("ENG-319", now.Add(-3*time.Hour), now.Add(-150*time.Minute)),
		span("GEN-1", now.Add(-2*time.Hour), now.Add(-time.Hour)),
		span("ENG-319", now.Add(-time.Hour), time.Time{}), // running
	}
	s := Build(issues, entries, now)

	if s.Today != 4*time.Hour || s.RunningKey != "ENG-319" {
		t.Errorf("Today = %v, want 4h; running %q", s.Today, s.RunningKey)
	}
	byID := map[string]Group{}
	for _, g := range s.Groups {
		byID[g.ID] = g
	}
	ep103 := byID["ep-103"]
	if len(ep103.Tasks) != 2 || ep103.Today != 90*time.Minute {
		t.Fatalf("ep-103 = %+v", ep103)
	}
	if !ep103.Tasks[0].Running || ep103.Tasks[0].Key != "ENG-319" {
		t.Errorf("running task should sort first, got %s", ep103.Tasks[0].Key)
	}
	if s.Groups[0].ID != "ep-103" {
		t.Errorf("group with running timer should be first, got %s", s.Groups[0].ID)
	}
	ep68 := byID["ep-68"]
	if len(ep68.Epics) != 2 || len(ep68.Tasks) != 2 || ep68.Today != 90*time.Minute {
		t.Errorf("ep-68 = %+v", ep68)
	}
	if ep68.Tasks[0].Key != "DOC-71" {
		t.Errorf("In Progress should sort before To Do, got %s", ep68.Tasks[0].Key)
	}
	if g := byID["epic-eng-160"]; len(g.Tasks) != 1 || g.EP != 0 {
		t.Errorf("non-EP epic group = %+v", g)
	}
	if g := byID["none"]; len(g.Tasks) != 1 {
		t.Errorf("no-epic group = %+v", g)
	}
	if g := byID["ep-82"]; len(g.Tasks) != 0 || len(g.Epics) != 1 {
		t.Errorf("epic with no tasks should still appear, got %+v", g)
	}
	for _, g := range s.Groups {
		for _, tk := range g.Tasks {
			if tk.ProjectKey == "EP" {
				t.Errorf("EP project issues must be left out")
			}
		}
	}
}

func TestEPHeadingIsNeverATasksTitle(t *testing.T) {
	now := time.Now()
	s := Build([]jira.Issue{
		{Key: "ENG-3", Summary: "Draw it", Status: "In Progress", ProjectKey: "ENG", ParentKey: "ENG-2", ParentSummary: "EP-82 design work", IsSubtask: true},
		{Key: "ENG-2", Summary: "EP-82 design work", Status: "In Progress", ProjectKey: "ENG", ParentKey: "ENG-1", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true},
	}, nil, now)
	if len(s.Groups) != 1 || s.Groups[0].Title != "EP-82 Pump upgrade" || len(s.Groups[0].Tasks) != 1 {
		t.Errorf("groups = %+v", s.Groups)
	}
}
