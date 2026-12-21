package today

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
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

func TestKeyOf(t *testing.T) {
	cases := map[string]string{
		"PMP-2":                      "PMP-2",
		"ENG-319 Document the thing": "ENG-319",
		"  sen-12 lower":             "SEN-12",
		"Weekly meeting":             "",
		"":                           "",
		"EP-82-ish":                  "EP-82",
	}
	for in, want := range cases {
		if got := KeyOf(in); got != want {
			t.Errorf("KeyOf(%q) = %q, want %q", in, got, want)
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
	projects := []toggldesktop.Project{
		{ServerID: 1, Name: "EP-103-Widget redesign", Active: true},
		{ServerID: 2, Name: "EP-68 Old", Active: false},
		{ServerID: 3, Name: "EP-68 Sensors", Active: true},
		{ServerID: 4, Name: "HR", Active: true},
	}
	entries := []toggldesktop.Entry{
		{Description: "DOC-71 drawings", Duration: 90 * time.Minute},
		{Description: "ENG-319", Duration: 30 * time.Minute},
		{Description: "Weekly meeting", Duration: time.Hour},
	}
	running := &toggldesktop.Entry{Description: "ENG-319 Task ENG-319", Running: true}
	s := Build(issues, entries, running, projects)

	if s.Today != 3*time.Hour {
		t.Errorf("Today = %v, want 3h", s.Today)
	}
	byID := map[string]Group{}
	for _, g := range s.Groups {
		byID[g.ID] = g
	}
	ep103 := byID["ep-103"]
	if ep103.TogglProjectID != 1 || len(ep103.Tasks) != 2 {
		t.Fatalf("ep-103 = %+v", ep103)
	}
	if !ep103.Tasks[0].Running || ep103.Tasks[0].Key != "ENG-319" {
		t.Errorf("running task should sort first, got %s", ep103.Tasks[0].Key)
	}
	if s.Groups[0].ID != "ep-103" {
		t.Errorf("group with running timer should be first, got %s", s.Groups[0].ID)
	}
	ep68 := byID["ep-68"]
	if ep68.TogglProjectID != 3 {
		t.Errorf("ep-68 should prefer the active project, got %d", ep68.TogglProjectID)
	}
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
