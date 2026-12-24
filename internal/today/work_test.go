package today

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestRankWork(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	is := func(key, status, who string) jira.Issue {
		return jira.Issue{Key: key, Status: status, Assignee: who, ProjectKey: "ENG"}
	}
	done := is("ENG-9", "Done", "me")
	done.StatusCategory = "done"
	ep := is("EP-1", "Now", "")
	ep.ProjectKey = "EP"
	got := RankWork([]jira.Issue{
		is("ENG-1", "In Progress", "mate"), is("ENG-2", "On Hold", "me"), is("ENG-3", "To Do", ""),
		is("ENG-4", "Up Next", "me"), is("ENG-5", "In Progress", "me"), is("ENG-6", "To Do", "me"),
		is("ENG-7", "To Do", "me"), is("ENG-7", "To Do", "me"), done, ep, {Key: "ENG-8", IsEpic: true},
	}, map[string]bool{"ENG-2": true, "ENG-4": true, "ENG-5": true, "ENG-6": true, "ENG-7": true, "ENG-9": true},
		map[string]time.Time{"ENG-7": now, "ENG-1": now.Add(time.Hour)})
	var s []string
	for _, g := range got {
		s = append(s, g.Key+" "+g.Section)
	}
	want := "ENG-7 Recent,ENG-5 In Progress,ENG-4 Up Next,ENG-3 Unassigned,ENG-6 Your other tasks,ENG-2 Your other tasks,ENG-1 Teammates' tasks"
	if strings.Join(s, ",") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(s, ","), want)
	}
}

func TestSectionEPs(t *testing.T) {
	eps := []WorkEP{{N: 1, Roadmap: "Next"}, {N: 2}, {N: 3, Roadmap: "Later"}, {N: 4, Roadmap: "Now"}, {N: 5, Roadmap: "Later"}}
	got := ""
	for _, e := range SectionEPs(eps, []int{5, 9, 1, 5}, map[int]time.Time{1: time.Unix(2, 0), 2: time.Unix(1, 0)}, map[int]bool{1: true, 3: true}) {
		got += fmt.Sprintf("%d %s, ", e.N, e.Section)
	}
	if want := "5 My week, 1 My week, 2 Recent, 3 EPs with your tasks, 4 Now, "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRankEPs(t *testing.T) {
	eps := []WorkEP{{N: 1, Roadmap: "Later"}, {N: 2, Roadmap: "Now"}, {N: 3, Roadmap: "Later"}, {N: 4}, {N: 5, Roadmap: "Now"}}
	RankEPs(eps, map[int]time.Time{4: time.Unix(1, 0)}, map[int]bool{3: true})
	var got []int
	for _, e := range eps {
		got = append(got, e.N)
	}
	for i, n := range []int{4, 3, 5, 2, 1} {
		if got[i] != n {
			t.Fatalf("order = %v", got)
		}
	}
}
