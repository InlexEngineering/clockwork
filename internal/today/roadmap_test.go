package today

import (
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestApplyRoadmap(t *testing.T) {
	s := Screen{Groups: []Group{
		{ID: "ep-1", EP: 1, Tasks: []Task{{Issue: jira.Issue{Key: "A-1"}}}},
		{ID: "ep-2", EP: 2, Tasks: []Task{{Issue: jira.Issue{Key: "A-2"}}}},
		{ID: "none", Tasks: []Task{{Issue: jira.Issue{Key: "A-3"}}}},
		{ID: "ep-3", EP: 3, Tasks: []Task{{Issue: jira.Issue{Key: "A-4"}, Running: true}}},
		{ID: "ep-4", EP: 4, Tasks: []Task{{Issue: jira.Issue{Key: "A-5"}}}},
		{ID: "ep-5", EP: 5},
	}}
	cols := ApplyRoadmap(&s, map[int]string{1: "Later", 2: "Now", 3: "Done", 4: "Next", 5: "Closing"})
	var ids []string
	for _, g := range s.Groups {
		ids = append(ids, g.ID)
	}
	if got, want := strings.Join(ids, ","), "ep-3,ep-2,ep-5,ep-4,ep-1,none"; got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
	// ep-5 has no tasks, so Closing isn't offered as a filter.
	if got, want := strings.Join(cols, ","), "Now,Next,Later,No roadmap,Done"; got != want {
		t.Errorf("columns = %s, want %s", got, want)
	}
}
