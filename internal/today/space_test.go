package today

import (
	"slices"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

func TestSplitBySpace(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	task := func(key, space, name, epic, title string) jira.Issue {
		return jira.Issue{Key: key, ProjectKey: space, ProjectName: name, Status: "To Do", ParentKey: epic, ParentSummary: title, ParentIsEpic: epic != ""}
	}
	s := Build([]jira.Issue{
		task("GEN-2", "GEN", "Aardvark", "GEN-1", "General"), // last whatever it's called
		task("PMP-2", "PMP", "pumps", "PMP-1", "EP-82 Pump upgrade"),
		task("ENG-3", "ENG", "Workshop", "ENG-1", "EP-82 Pump upgrade"),
		task("ENG-4", "ENG", "Workshop", "", ""),
		{Key: "WEB-1", ProjectKey: "WEB", Summary: "EP-82 Pump upgrade", IsEpic: true},
	}, []timelog.Entry{{Key: "ENG-3", Start: now.Add(-2 * time.Hour), End: now.Add(-time.Hour)}}, now)
	SplitBySpace(&s)

	var got []string
	for _, g := range s.Groups {
		line := g.SpaceName + " " + g.ID + " " + g.Today.String()
		for _, x := range g.Tasks {
			line += " " + x.Key
		}
		for _, e := range g.Epics {
			line += " +" + e.Key
		}
		got = append(got, line)
	}
	want := []string{
		"pumps ep-82-in-pmp 0s PMP-2 +PMP-1",
		"WEB ep-82-in-web 0s +WEB-1", // no tasks yet, but one can be made there
		"Workshop ep-82-in-eng 1h0m0s ENG-3 +ENG-1",
		"Workshop none-in-eng 0s ENG-4",
		"Aardvark epic-gen-1-in-gen 0s GEN-2 +GEN-1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
