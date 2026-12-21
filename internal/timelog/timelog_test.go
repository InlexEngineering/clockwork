package timelog

import (
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sub", "clockwork.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var t0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)

func TestStartStopsTheRunningEntry(t *testing.T) {
	s := open(t)
	stopped, a, err := s.Start("ENG-1", "First", t0)
	if err != nil || stopped != nil {
		t.Fatalf("first start: %v %v", stopped, err)
	}
	stopped, b, err := s.Start("ENG-2", "Second", t0.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if stopped == nil || stopped.ID != a.ID || !stopped.End.Equal(t0.Add(30*time.Minute)) {
		t.Fatalf("stopped = %+v", stopped)
	}
	run, _ := s.Running()
	if run == nil || run.ID != b.ID || run.Key != "ENG-2" || run.Description() != "ENG-2 Second" {
		t.Fatalf("running = %+v", run)
	}
	es, _ := s.Entries(t0, t0.Add(24*time.Hour))
	if len(es) != 2 || es[0].Duration(t0) != 30*time.Minute {
		t.Fatalf("entries = %+v", es)
	}
}

func TestShortEntriesAreDropped(t *testing.T) {
	s := open(t)
	s.Start("ENG-1", "", t0)
	e, err := s.Stop(t0.Add(20 * time.Second))
	if err != nil || e == nil || e.ID != 0 {
		t.Fatalf("stop = %+v, %v", e, err)
	}
	es, _ := s.Entries(t0, t0.Add(time.Hour))
	if len(es) != 0 {
		t.Fatalf("short entry kept: %+v", es)
	}
}

func TestUnsentAndMarkSent(t *testing.T) {
	s := open(t)
	_, a, _ := s.Start("ENG-1", "", t0)
	s.Stop(t0.Add(time.Hour))
	s.Start("ENG-2", "", t0.Add(2*time.Hour)) // running: not sent yet
	un, _ := s.Unsent()
	if len(un) != 1 || un[0].ID != a.ID {
		t.Fatalf("unsent = %+v", un)
	}
	s.MarkFailed(a.ID, "offline")
	un, _ = s.Unsent()
	if len(un) != 1 || un[0].SendError != "offline" {
		t.Fatalf("after failure = %+v", un)
	}
	s.MarkSent(a.ID, "10001")
	un, _ = s.Unsent()
	if len(un) != 0 {
		t.Fatalf("after send = %+v", un)
	}
	e, _ := s.Get(a.ID)
	if e.WorklogID != "10001" || e.SendError != "" {
		t.Fatalf("entry = %+v", e)
	}
}

func TestAwayHoldsBackAndResolves(t *testing.T) {
	left := t0.Add(8 * time.Hour)
	back := t0.Add(23 * time.Hour)

	t.Run("stop when left", func(t *testing.T) {
		s := open(t)
		_, a, _ := s.Start("ENG-1", "", t0)
		s.SetAway(a.ID, left, back)
		s.Stop(back.Add(time.Minute))
		if un, _ := s.Unsent(); len(un) != 0 {
			t.Fatalf("away entry would be sent: %+v", un)
		}
		e, err := s.StopAt(a.ID, left)
		if err != nil || !e.End.Equal(left) {
			t.Fatalf("stop at = %+v, %v", e, err)
		}
		if un, _ := s.Unsent(); len(un) != 1 || un[0].Duration(back) != 8*time.Hour {
			t.Fatalf("unsent = %+v", un)
		}
	})

	t.Run("keep", func(t *testing.T) {
		s := open(t)
		_, a, _ := s.Start("ENG-1", "", t0)
		s.SetAway(a.ID, left, back)
		if p, _ := s.AwayPending(); len(p) != 1 {
			t.Fatalf("pending = %+v", p)
		}
		s.KeepAway(a.ID)
		if p, _ := s.AwayPending(); len(p) != 0 {
			t.Fatalf("pending after keep = %+v", p)
		}
	})

	t.Run("skip the away time", func(t *testing.T) {
		s := open(t)
		_, a, _ := s.Start("ENG-1", "Task", t0)
		s.SetAway(a.ID, left, back)
		s.SetAway(a.ID, left.Add(time.Hour), back.Add(time.Hour)) // a later away keeps the first start
		stopped, started, err := s.SkipAway(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !stopped.End.Equal(left) || !started.Start.Equal(back.Add(time.Hour)) || started.Key != "ENG-1" || !started.Running() {
			t.Fatalf("stopped %+v started %+v", stopped, started)
		}
		if _, _, err := s.SkipAway(a.ID); err != ErrNotRunning {
			t.Fatalf("second skip err = %v", err)
		}
	})
}

func TestLastTracked(t *testing.T) {
	s := open(t)
	s.Start("ENG-1", "", t0)
	s.Start("ENG-2", "", t0.Add(time.Hour))
	now := t0.Add(3 * time.Hour)
	m, err := s.LastTracked(t0.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if !m["ENG-1"].Equal(t0.Add(time.Hour)) || !m["ENG-2"].Equal(now) {
		t.Fatalf("last tracked = %v", m)
	}
}

func TestMeta(t *testing.T) {
	s := open(t)
	if v, _ := s.MetaTime("seen"); !v.IsZero() {
		t.Fatalf("unset = %v", v)
	}
	s.SetMetaTime("seen", t0)
	s.SetMetaTime("seen", t0.Add(time.Minute))
	if v, _ := s.MetaTime("seen"); !v.Equal(t0.Add(time.Minute)) {
		t.Fatalf("seen = %v", v)
	}
}

func TestAddUpdateDelete(t *testing.T) {
	s := open(t)
	if _, err := s.Add("ENG-1", "", t0, t0.Add(30*time.Second)); err == nil {
		t.Fatal("a 30 second entry should be refused")
	}
	e, err := s.Add("ENG-1", "One", t0, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if un, _ := s.Unsent(); len(un) != 1 {
		t.Fatalf("added entry should be waiting to send: %+v", un)
	}
	s.MarkSent(e.ID, "1")
	if err := s.Update(e.ID, "ENG-2", "Two", t0.Add(time.Minute), t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(e.ID)
	if got.Key != "ENG-2" || !got.Start.Equal(t0.Add(time.Minute)) || !got.End.Equal(t0.Add(2*time.Hour)) || got.WorklogID != "1" {
		t.Fatalf("updated = %+v", got)
	}
	s.ClearWorklog(e.ID)
	if un, _ := s.Unsent(); len(un) != 1 {
		t.Fatalf("cleared entry should be sent again: %+v", un)
	}
	// Updating a running entry keeps it running.
	_, run, _ := s.Start("ENG-3", "", t0.Add(3*time.Hour))
	s.Update(run.ID, "ENG-3", "", t0.Add(170*time.Minute), t0.Add(4*time.Hour))
	if r, _ := s.Running(); r == nil || r.ID != run.ID || !r.Start.Equal(t0.Add(170*time.Minute)) {
		t.Fatalf("running = %+v", r)
	}
	s.Delete(e.ID)
	if _, err := s.Get(e.ID); err == nil {
		t.Fatal("deleted entry still there")
	}
}
