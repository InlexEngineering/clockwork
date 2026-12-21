package team

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestBuild(t *testing.T) {
	mon := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	at := func(day, hour int) time.Time { return mon.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour) }
	wl := func(who, key, parent string, epic bool, start time.Time, d time.Duration) jira.Worklog {
		return jira.Worklog{Author: who, Key: key, Summary: "Task " + key, ProjectKey: "ENG", ParentKey: "ENG-9", ParentSummary: parent, ParentIsEpic: epic, Started: start, Duration: d}
	}
	ws := []jira.Worklog{
		wl("Sam", "ENG-1", "EP-82 Pump upgrade", true, at(0, 9), 3*time.Hour),
		wl("Alex", "PMP-4", "EP-82 - Pump delivery", true, at(1, 9), time.Hour), // another epic of EP-82
		wl("Alex", "ENG-2", "Website", true, at(1, 13), 2*time.Hour),
		wl("Sam", "ENG-3", "", false, at(4, 9), 30*time.Minute),
		wl("Sam", "ENG-1", "EP-82 Pump upgrade", true, at(7, 9), time.Hour), // next week
	}
	r := Build(ws, mon)
	if r.Total != 6*time.Hour+30*time.Minute {
		t.Errorf("total = %v", r.Total)
	}
	if len(r.People) != 2 || r.People[0].Name != "Sam" || r.People[0].Total != 3*time.Hour+30*time.Minute || r.People[0].Days[4] != 30*time.Minute {
		t.Errorf("people = %+v", r.People)
	}
	if r.DayTotals[1] != 3*time.Hour {
		t.Errorf("Tuesday = %v", r.DayTotals[1])
	}
	if len(r.Projects) != 3 {
		t.Fatalf("projects = %+v", r.Projects)
	}
	ep := r.Projects[0]
	if ep.ID != "ep-82" || ep.Total != 4*time.Hour || ep.Width != 100 || len(ep.People) != 2 || ep.People[0].Name != "Sam" {
		t.Errorf("EP-82 = %+v", ep)
	}
	if r.Projects[1].Title != "Website" || r.Projects[2].Title != "ENG (not under an epic)" {
		t.Errorf("projects = %+v", r.Projects)
	}
	if r.Tasks[0].Key != "ENG-1" || r.Tasks[0].Total != 3*time.Hour || r.Tasks[0].Project != "EP-82 Pump upgrade" {
		t.Errorf("tasks = %+v", r.Tasks)
	}
}

func TestTopTasks(t *testing.T) {
	mon := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	var ws []jira.Worklog
	for i := 0; i < TopTasks+3; i++ {
		ws = append(ws, jira.Worklog{Author: "Sam", Key: "ENG-" + string(rune('A'+i)), ProjectKey: "ENG", Started: mon.Add(time.Hour), Duration: time.Hour})
	}
	r := Build(ws, mon)
	if len(r.Tasks) != TopTasks || r.MoreTasks != 3 {
		t.Errorf("tasks %d, more %d", len(r.Tasks), r.MoreTasks)
	}
}
