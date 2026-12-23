package today

import (
	"fmt"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

func TestBuildListGroupsByDayNewestFirst(t *testing.T) {
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	issues := []jira.Issue{{Key: "ENG-1", Summary: "One", Status: "In Progress", ParentSummary: "EP-82 Pumps"}}
	entries := []timelog.Entry{
		{ID: 1, Key: "ENG-1", Start: now.Add(-3 * time.Hour), End: now.Add(-2 * time.Hour), WorklogID: "w1"},
		{ID: 2, Key: "ENG-2", Start: now.Add(-time.Hour)}, // running
		{ID: 3, Key: "ENG-1", Start: now.AddDate(0, 0, -1), End: now.AddDate(0, 0, -1).Add(time.Hour)},
	}
	l := BuildList(entries, issues, now)
	if len(l.Days) != 2 || !l.Days[0].IsToday || l.Days[1].IsToday {
		t.Fatalf("days = %+v", l.Days)
	}
	if d := l.Days[0]; d.Entries[0].Key != "ENG-2" || d.Total != 2*time.Hour || d.Unsent != 0 {
		t.Errorf("today = %+v", d)
	}
	if l.Days[1].Unsent != 1 {
		t.Errorf("yesterday's entry isn't in Jira yet")
	}
	if l.Days[0].Entries[1].Context != "EP-82" || l.RunningKey != "ENG-2" || l.Today != 2*time.Hour {
		t.Errorf("list = %+v", l)
	}
	if len(l.Wrap) != 1 || l.Wrap[0].Key != "ENG-1" || fmt.Sprint(l.Wrap[0].Moves) != "[On Hold Done]" {
		t.Errorf("wrap = %+v (only my open tasks, minus their current status)", l.Wrap)
	}
}

func TestBuildSideKeepsListsShort(t *testing.T) {
	var issues []jira.Issue
	tracked := map[string]time.Time{}
	base := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for i := 1; i <= 30; i++ {
		k := fmt.Sprintf("ENG-%d", i)
		issues = append(issues, jira.Issue{Key: k, Status: "In Progress"})
		if i <= 8 {
			tracked[k] = base.Add(time.Duration(i) * time.Minute)
		}
	}
	issues = append(issues, jira.Issue{Key: "INS-322", Summary: "Meetings", ParentKey: jira.GeneralEpic})
	tracked["INS-322"] = base.Add(time.Hour)
	tracked["DONE-1"] = base.Add(time.Hour) // finished: not one of my open tasks
	s := BuildSide(issues, tracked, "ENG-8", Week{})
	if len(s.PickUp) != PickUpMax || s.PickUp[0].Key != "ENG-7" {
		t.Errorf("pick up = %+v (latest first, running one left out)", s.PickUp)
	}
	if len(s.InProgress) != InProgressMax {
		t.Errorf("in progress = %d", len(s.InProgress))
	}
	for _, is := range append(s.PickUp, s.InProgress...) {
		if is.Key == "ENG-8" || is.Key == "INS-322" {
			t.Errorf("%s shouldn't be listed", is.Key)
		}
	}
	if len(s.General) != 1 || s.Open != 30 {
		t.Errorf("general = %v, open = %d", s.General, s.Open)
	}
}

func TestGeneralOrder(t *testing.T) {
	var is []jira.Issue
	for _, s := range [][2]string{{"GEN-10", "Support: Production"}, {"GEN-5", "Support: Other"}, {"GEN-2", "Admin"}, {"GEN-13", "Support: HSEQ"}, {"GEN-9", "Training"}, {"GEN-11", "Management"}} {
		is = append(is, jira.Issue{Key: s[0], Summary: s[1], ProjectKey: jira.GeneralProject})
	}
	var got string
	for _, g := range BuildSide(is, nil, "", Week{}).General {
		got += g.Key + " "
	}
	if want := "GEN-2 GEN-9 GEN-11 GEN-10 GEN-13 GEN-5 "; got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
}
