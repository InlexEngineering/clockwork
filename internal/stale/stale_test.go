package stale

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestBuild(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, -3, 0)
	ago := func(d int) time.Time { return now.AddDate(0, 0, -d) }
	issues := []jira.Issue{
		{Key: "AB-1", Summary: "tracked recently", Status: "In Progress", ProjectKey: "AB", Created: old},
		{Key: "AB-2", Summary: "tracked long ago", Status: "In Progress", ProjectKey: "AB", Created: old, ParentIsEpic: true, ParentSummary: "EP-82 Pump upgrade"},
		{Key: "AB-3", Summary: "never tracked", Status: "In Progress", ProjectKey: "AB", Created: old.AddDate(0, 0, 5)},
		{Key: "AB-4", Summary: "new", Status: "In Progress", ProjectKey: "AB", Created: ago(3)},
		{Key: "AB-5", Summary: "on hold", Status: "On Hold", ProjectKey: "AB", Created: old},
		{Key: "AB-6", Summary: "epic", Status: "In Progress", ProjectKey: "AB", Created: old, IsEpic: true},
		{Key: "AB-7", Summary: "running", Status: "In Progress", ProjectKey: "AB", Created: old},
		{Key: "AB-8", Summary: "never tracked, older", Status: "In progress", ProjectKey: "AB", Created: old},
		{Key: "AB-10", Summary: "not started", Status: "To Do", ProjectKey: "AB", Created: old},
		{Key: "AB-11", Summary: "next", Status: "Up Next", ProjectKey: "AB", Created: old},
		{Key: "EP-9", Summary: "protected", Status: "In Progress", ProjectKey: "EP", Created: old},
		{Key: "INS-322", Summary: "Meetings", Status: "Inbox", ProjectKey: "INS", ParentKey: jira.GeneralEpic, ParentIsEpic: true, Created: old},
		{Key: "GEN-2", Summary: "Meetings", Status: "To Do", ProjectKey: jira.GeneralProject, Created: old},
	}
	last := Merge(
		map[string]time.Time{"AB-1": ago(2), "AB-2": ago(40)},
		map[string]time.Time{"AB-2": ago(30).Add(time.Hour)},
	)
	s := Build(issues, last, ago(90), "AB-7", now, 14)
	var got []string
	for _, it := range s.Items {
		got = append(got, it.Issue.Key)
	}
	want := []string{"AB-8", "AB-3", "AB-2"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if s.Items[2].Context != "EP-82 Pump upgrade" {
		t.Errorf("context = %q", s.Items[2].Context)
	}
	if want := ago(30).Add(time.Hour); !s.Items[2].LastTracked.Equal(want) {
		t.Errorf("AB-2 last tracked = %v, want %v", s.Items[2].LastTracked, want)
	}
	if !s.HistoryFrom.Equal(ago(90)) {
		t.Errorf("history from = %v", s.HistoryFrom)
	}
	if s.Checked != 6 {
		t.Errorf("checked = %d, want 6", s.Checked)
	}
	// With a 60 day threshold, A-2 (last tracked 30 days ago) isn't stale.
	if s := Build(issues, last, ago(90), "AB-7", now, 60); len(s.Items) != 2 {
		t.Errorf("60 days: %d items, want 2", len(s.Items))
	}
}

func TestParseDays(t *testing.T) {
	for in, want := range map[string]int{"7": 7, "30": 30, "": DefaultDays, "5": DefaultDays, "abc": DefaultDays} {
		if got := ParseDays(in); got != want {
			t.Errorf("ParseDays(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestGroupsByEpic(t *testing.T) {
	items := []Item{
		{Issue: jira.Issue{Key: "AB-1"}},
		{Issue: jira.Issue{Key: "AB-2", ParentKey: "AB-9", ParentIsEpic: true, ParentSummary: "EP-82 Pump upgrade"}},
		{Issue: jira.Issue{Key: "AB-3", ParentKey: "CD-1", ParentIsEpic: true, ParentSummary: "EP-5 Docs"}},
		{Issue: jira.Issue{Key: "AB-4", ParentKey: "AB-9", ParentIsEpic: true, ParentSummary: "EP-82 Pump upgrade"}},
	}
	g := group(items)
	if len(g) != 3 || g[0].Title != "EP-82 Pump upgrade" || len(g[0].Items) != 2 || g[1].Title != "EP-5 Docs" || g[2].ID != "none" {
		t.Fatalf("%+v", g)
	}
}
