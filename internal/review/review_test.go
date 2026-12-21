package review

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

var t0 = time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)

func entry(id int64, desc, project string, h int, d time.Duration) toggldesktop.Entry {
	return toggldesktop.Entry{ServerID: id, Description: desc, ProjectName: project, Start: t0.Add(time.Duration(h) * time.Hour), Duration: d}
}

func sample() []toggldesktop.Entry {
	running := entry(6, "", "EP-103-Widget redesign", 7, 20*time.Minute)
	running.Running = true
	unsynced := entry(0, "", "EP-103-Widget redesign", 6, 5*time.Minute)
	return []toggldesktop.Entry{
		entry(1, "", "EP-103-Widget redesign", 1, time.Hour),
		entry(2, "drawings", "EP-103-Widget redesign", 2, 30*time.Minute),
		entry(3, "", "EP-103-Widget redesign", 3, 15*time.Minute),
		entry(4, "PMP-2", "EP-82 Pump upgrade", 4, 2*time.Hour),
		entry(5, "Weekly meeting", "General Meetings", 0, time.Hour),
		entry(7, "", "", 5, 10*time.Minute),
		running, unsynced,
	}
}

func TestBuild(t *testing.T) {
	gs := Build(sample())
	if len(gs) != 4 {
		t.Fatalf("want 4 groups, got %d: %+v", len(gs), gs)
	}
	if gs[0].ID != "ep-103" || gs[0].Kind != EP || gs[0].EP != 103 {
		t.Errorf("first group = %+v", gs[0])
	}
	if len(gs[0].Taggable) != 3 || gs[0].Unsynced != 1 || !gs[0].Running {
		t.Errorf("ep-103 taggable=%d unsynced=%d running=%v", len(gs[0].Taggable), gs[0].Unsynced, gs[0].Running)
	}
	if gs[1].ID != "key-pmp-2" || gs[1].Kind != Keyed || gs[1].Key != "PMP-2" {
		t.Errorf("second group = %+v", gs[1])
	}
	if gs[2].Kind != Other || gs[3].Kind != Other {
		t.Errorf("other groups should come last: %s %s", gs[2].ID, gs[3].ID)
	}
	if gs[2].ID != "other-general-meetings" || gs[3].ID != "other-no-project" {
		t.Errorf("other ids = %s %s", gs[2].ID, gs[3].ID)
	}
}

func lookup() Lookup {
	return Lookup{
		Candidates: map[string][]jira.Issue{"ep-103": {
			{Key: "ENG-319", Summary: "Document it", Status: "Inbox", ProjectKey: "ENG"},
			{Key: "ENG-318", Summary: "Update drawings", Status: "In Progress", ProjectKey: "ENG"},
		}},
		Epics:  map[string][]jira.Issue{"ep-103": {{Key: "ENG-308", Summary: "EP-103 Widget redesign", ProjectKey: "ENG"}}},
		Issues: map[string]jira.Issue{"PMP-2": {Key: "PMP-2", Summary: "Import models", Status: "In Progress", ProjectKey: "PMP"}},
	}
}

func TestPlanExistingTask(t *testing.T) {
	acts, probs := Plan(Build(sample()), map[string]Choice{
		"ep-103":    {Task: "ENG-319", Status: "In Progress"},
		"key-pmp-2": {Status: "Done"},
	}, lookup())
	if len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	var kinds []string
	for _, a := range acts {
		kinds = append(kinds, a.Kind+":"+a.Key)
	}
	want := []string{"transition:ENG-319", "transition:PMP-2", "tag:ENG-319", "tag:ENG-319"}
	if len(kinds) != len(want) {
		t.Fatalf("actions = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("actions = %v, want %v", kinds, want)
		}
	}
	// Empty descriptions share one call; "drawings" keeps its text.
	if acts[2].NewDesc != "ENG-319 Document it" || len(acts[2].EntryIDs) != 2 || acts[2].Duration != 75*time.Minute {
		t.Errorf("tag 1 = %+v", acts[2])
	}
	if acts[3].NewDesc != "ENG-319 drawings" || len(acts[3].EntryIDs) != 1 {
		t.Errorf("tag 2 = %+v", acts[3])
	}
	if TogglCalls(acts) != 2 {
		t.Errorf("TogglCalls = %d", TogglCalls(acts))
	}
}

func TestPlanNewTask(t *testing.T) {
	acts, probs := Plan(Build(sample()), map[string]Choice{
		"ep-103": {Task: NewTask, Title: "Write the guide", Status: "In Progress"},
	}, lookup())
	if len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	if acts[0].Kind != Create || acts[0].Epic.Key != "ENG-308" || acts[0].Title != "Write the guide" {
		t.Errorf("create = %+v", acts[0])
	}
	if acts[1].Kind != Transition || acts[1].Key != "" || acts[1].Status != "In Progress" {
		t.Errorf("transition = %+v", acts[1])
	}
	if acts[2].Kind != Tag || acts[2].NewDesc != KeyPlaceholder+" Write the guide" {
		t.Errorf("tag = %+v", acts[2])
	}
}

func TestPlanRejectsBadChoices(t *testing.T) {
	lk := lookup()
	lk.Issues["PMP-2"] = jira.Issue{Key: "PMP-2", ProjectKey: "EP"}
	_, probs := Plan(Build(sample()), map[string]Choice{
		"ep-103":    {Task: "OTHER-1"},
		"key-pmp-2": {Status: "Done"},
	}, lk)
	if probs["ep-103"] == "" || probs["key-pmp-2"] == "" {
		t.Errorf("problems = %v", probs)
	}
	_, probs = Plan(Build(sample()), map[string]Choice{"ep-103": {Task: NewTask}}, lookup())
	if probs["ep-103"] == "" {
		t.Errorf("a new task without a title must be rejected")
	}
	_, probs = Plan(Build(sample()), map[string]Choice{"ep-103": {Task: "ENG-319", Status: "Deleted"}}, lookup())
	if probs["ep-103"] == "" {
		t.Errorf("an unknown status must be rejected")
	}
}

func TestPlanSkipsUnchanged(t *testing.T) {
	acts, _ := Plan(Build(sample()), map[string]Choice{
		"key-pmp-2": {Status: "In Progress"}, // already In Progress
		"ep-103":    {},                      // skipped
	}, lookup())
	if len(acts) != 0 {
		t.Errorf("want no actions, got %+v", acts)
	}
}
