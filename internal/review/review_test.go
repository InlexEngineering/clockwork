package review

import (
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

var (
	day = time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	now = day.Add(18 * time.Hour)
)

func hm(h, m int) time.Time {
	return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func sample() []timelog.Entry {
	return []timelog.Entry{
		{ID: 1, Key: "ENG-1", Summary: "Docs", Start: hm(9, 0), End: hm(10, 30), WorklogID: "w1"},
		{ID: 2, Key: "PMP-2", Summary: "Models", Start: hm(11, 0), End: hm(12, 0)},
		{ID: 3, Key: "ENG-1", Summary: "Docs", Start: hm(13, 0), End: hm(14, 0), WorklogID: "w3"},
		{ID: 4, Key: "PMP-2", Summary: "Models", Start: hm(17, 0)}, // running
	}
}

func lookup() Lookup {
	return Lookup{Issues: map[string]jira.Issue{
		"ENG-1": {Key: "ENG-1", Summary: "Docs", Status: "In Progress", ProjectKey: "ENG"},
		"PMP-2": {Key: "PMP-2", Summary: "Models", Status: "To Do", ProjectKey: "PMP"},
		"ENG-5": {Key: "ENG-5", Summary: "Drawings", Status: "In Progress", ProjectKey: "ENG"},
		"EP-9":  {Key: "EP-9", Summary: "Idea", ProjectKey: "EP"},
	}}
}

func TestBuild(t *testing.T) {
	g := Build(sample(), now)
	if len(g) != 2 || g[0].Key != "ENG-1" || g[1].Key != "PMP-2" {
		t.Fatalf("groups = %+v", g)
	}
	if g[0].Total != 150*time.Minute || len(g[0].Entries) != 2 || g[0].Title != "ENG-1 Docs" || g[0].ID != "key-eng-1" {
		t.Errorf("ENG-1 = %+v", g[0])
	}
	if !g[1].Running || g[1].Total != 2*time.Hour {
		t.Errorf("PMP-2 = %+v", g[1])
	}
}

func TestPlanUnchangedFormDoesNothing(t *testing.T) {
	f := Form{Entries: map[int64]EntryEdit{
		1: {Start: "09:00", End: "10:30", Key: "ENG-1"},
		4: {Start: "17:00", Key: "PMP-2"},
	}, Status: map[string]string{"ENG-1": "In Progress"}}
	acts, probs := Plan(day, Build(sample(), now), f, lookup(), now)
	if len(acts) != 0 || len(probs) != 0 {
		t.Fatalf("actions %+v problems %v", acts, probs)
	}
}

func TestPlanEditsMovesDeletesAndAdds(t *testing.T) {
	f := Form{
		Entries: map[int64]EntryEdit{
			1: {Start: "09:15", End: "10:30", Key: "ENG-1"}, // new start
			2: {Start: "11:00", End: "12:00", Key: "eng-5"}, // moved
			3: {Delete: true},
			4: {Start: "16:50", End: "", Key: "PMP-2"}, // running: start only
		},
		Status:  map[string]string{"PMP-2": "Done", "ENG-1": ""},
		AddKey:  "ENG-5",
		AddFrom: "15:00",
		AddTo:   "15:45",
	}
	acts, probs := Plan(day, Build(sample(), now), f, lookup(), now)
	if len(probs) != 0 {
		t.Fatalf("problems %v", probs)
	}
	var kinds []string
	for _, a := range acts {
		kinds = append(kinds, a.Kind)
	}
	want := []string{Update, Delete, Update, Update, Add, Transition}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", kinds, want)
		}
	}
	if !acts[0].Start.Equal(hm(9, 15)) || acts[0].Duration() != 75*time.Minute || acts[0].Moved() {
		t.Errorf("edit = %+v", acts[0])
	}
	if !acts[2].Moved() || acts[2].Key != "ENG-5" || acts[2].Summary != "Drawings" {
		t.Errorf("move = %+v", acts[2])
	}
	if !acts[3].Start.Equal(hm(16, 50)) || !acts[3].End.IsZero() {
		t.Errorf("running edit = %+v", acts[3])
	}
	if acts[4].Duration() != 45*time.Minute || acts[4].Key != "ENG-5" {
		t.Errorf("add = %+v", acts[4])
	}
	if acts[5].Key != "PMP-2" || acts[5].From != "To Do" || acts[5].Status != "Done" {
		t.Errorf("transition = %+v", acts[5])
	}
}

func TestPlanProblems(t *testing.T) {
	cases := map[string]Form{
		"end before start": {Entries: map[int64]EntryEdit{1: {Start: "11:00", End: "10:30", Key: "ENG-1"}}},
		"future end":       {Entries: map[int64]EntryEdit{2: {Start: "11:00", End: "19:00", Key: "PMP-2"}}},
		"bad time":         {Entries: map[int64]EntryEdit{2: {Start: "eleven", End: "12:00", Key: "PMP-2"}}},
		"move to EP":       {Entries: map[int64]EntryEdit{2: {Start: "11:00", End: "12:00", Key: "EP-9"}}},
		"move to unknown":  {Entries: map[int64]EntryEdit{2: {Start: "11:00", End: "12:00", Key: "XYZ-1"}}},
		"delete running":   {Entries: map[int64]EntryEdit{4: {Delete: true}}},
		"bad status":       {Status: map[string]string{"ENG-1": "Blocked"}},
		"add on EP":        {AddKey: "EP-9", AddFrom: "15:00", AddTo: "16:00"},
		"add no times":     {AddKey: "ENG-5"},
	}
	for name, f := range cases {
		acts, probs := Plan(day, Build(sample(), now), f, lookup(), now)
		if len(probs) == 0 || len(acts) != 0 {
			t.Errorf("%s: actions %+v problems %v", name, acts, probs)
		}
	}
}

func TestPlanSkipsAwayEntries(t *testing.T) {
	es := sample()
	es[1].AwayFrom, es[1].AwayUntil = hm(11, 30), hm(12, 30)
	f := Form{Entries: map[int64]EntryEdit{2: {Delete: true}}}
	if acts, _ := Plan(day, Build(es, now), f, lookup(), now); len(acts) != 0 {
		t.Fatalf("away entries are answered on Today first: %+v", acts)
	}
}
