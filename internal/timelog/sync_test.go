package timelog

import (
	"testing"
	"time"
)

func TestSync(t *testing.T) {
	s := open(t)
	// Sent from here: odd seconds that Jira rounds away aren't a change.
	e, _ := s.Add("ENG-1", "One", t0, t0.Add(30*time.Minute+20*time.Second))
	s.MarkSent(e.ID, "1")
	in := []Logged{
		{WorklogID: "1", Key: "ENG-1", Start: t0, End: t0.Add(30 * time.Minute)},
		{WorklogID: "2", Key: "ENG-2", Summary: "Two", Start: t0.Add(time.Hour), End: t0.Add(2 * time.Hour)},
	}
	if n, err := s.Sync(in, nil); err != nil || n != 1 {
		t.Fatalf("sync = %d, %v", n, err)
	}
	if got, _ := s.Get(e.ID); !got.End.Equal(e.End) {
		t.Errorf("end = %v, want %v", got.End, e.End)
	}
	if un, _ := s.Unsent(); len(un) != 0 {
		t.Errorf("would be logged again: %+v", un)
	}
	if n, _ := s.Sync(in, nil); n != 0 {
		t.Errorf("second sync changed %d", n)
	}
	in[1].Key, in[1].Start = "ENG-3", t0.AddDate(0, 0, 1) // moved to another task and day
	in[1].End, in[1].Summary = in[1].Start.Add(time.Hour), ""
	if n, err := s.Sync(in, []string{"1", "", "nope"}); err != nil || n != 2 {
		t.Fatalf("sync = %d, %v", n, err)
	}
	es, _ := s.Entries(t0, t0.AddDate(0, 0, 2))
	if len(es) != 1 || es[0].Key != "ENG-3" || !es[0].Start.Equal(in[1].Start) || es[0].Summary != "Two" {
		t.Errorf("entries = %+v", es)
	}
}

func TestSyncLeavesUnsentEntriesAlone(t *testing.T) {
	s := open(t)
	lost, _ := s.Add("ENG-1", "", t0, t0.Add(time.Hour))
	s.MarkFailed(lost.ID, "timed out") // but it did reach Jira
	waiting, _ := s.Add("ENG-1", "", t0.Add(2*time.Hour), t0.Add(3*time.Hour))
	s.Start("ENG-1", "", t0.Add(4*time.Hour))
	if _, err := s.Sync([]Logged{{WorklogID: "9", Key: "ENG-1", Start: t0, End: t0.Add(time.Hour)}}, []string{""}); err != nil {
		t.Fatal(err)
	}
	if es, _ := s.Entries(t0, t0.Add(24*time.Hour)); len(es) != 3 {
		t.Fatalf("entries = %+v", es)
	}
	un, _ := s.Unsent()
	if len(un) != 1 || un[0].ID != waiting.ID {
		t.Errorf("unsent = %+v", un)
	}
	if run, _ := s.Running(); run == nil {
		t.Error("the running timer is gone")
	}
}
