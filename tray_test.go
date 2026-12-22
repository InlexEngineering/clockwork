package main

import (
	"strings"
	"testing"
	"time"
)

func TestTrayViewIdle(t *testing.T) {
	a, _, _ := testApp(t)
	v := a.trayView()
	if v.Running || v.Tooltip != "Clockwork: no timer running" || len(v.Recent) != 0 {
		t.Errorf("view = %+v", v)
	}
}

func TestTrayViewRunningAndRecent(t *testing.T) {
	a, _, c := testApp(t)
	start := func(key, summary string) {
		if _, _, err := a.store.Start(key, summary, c.now()); err != nil {
			t.Fatal(err)
		}
	}
	start("PMP-2", "Import models")
	c.add(30 * time.Minute)
	start("ENG-319", "Document it")
	c.add(20 * time.Minute)
	start("PMP-2", "Import models")
	c.add(10 * time.Minute)
	start("INS-320", "Jira tidy up")
	c.add(72 * time.Minute)

	v := a.trayView()
	if !v.Running || v.Tooltip != "Clockwork: INS-320 Jira tidy up, 1h 12m" {
		t.Errorf("tooltip = %q, running = %v", v.Tooltip, v.Running)
	}
	var keys []string
	for _, r := range v.Recent {
		keys = append(keys, r.Key)
	}
	// Newest first, each task once, and not the one that's running.
	if strings.Join(keys, ",") != "PMP-2,ENG-319" {
		t.Errorf("recent = %v", keys)
	}
}

func TestTrayViewTooltipFitsWindows(t *testing.T) {
	a, _, c := testApp(t)
	if _, _, err := a.store.Start("ENG-319", strings.Repeat("Very long task title ", 20), c.now()); err != nil {
		t.Fatal(err)
	}
	c.add(2 * time.Hour)
	v := a.trayView()
	if len(v.Tooltip) > trayTipMax || !strings.HasSuffix(v.Tooltip, "…, 2h") {
		t.Errorf("tooltip (%d bytes) = %q", len(v.Tooltip), v.Tooltip)
	}
}

func TestTrayViewAwayPending(t *testing.T) {
	a, _, c := testApp(t)
	_, e, err := a.store.Start("ENG-319", "Document it", c.now())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetAway(e.ID, c.add(time.Hour), c.add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if v := a.trayView(); !strings.Contains(v.Tooltip, "away") {
		t.Errorf("tooltip = %q", v.Tooltip)
	}
}

func TestTrayStopLogsTime(t *testing.T) {
	a, fj, c := testApp(t)
	if _, _, err := a.store.Start("PMP-2", "Import models", c.now()); err != nil {
		t.Fatal(err)
	}
	c.add(time.Hour)
	a.trayStop()
	if run, _ := a.store.Running(); run != nil {
		t.Errorf("still running: %+v", run)
	}
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 1h" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if v := a.trayView(); v.Running {
		t.Error("tray still shows a timer")
	}
}

func TestTrayStartOpenTaskMovesIt(t *testing.T) {
	a, fj, _ := testApp(t)
	a.trayStart(trayTask{Key: "ENG-319", Summary: "Document it"})
	run, _ := a.store.Running()
	if run == nil || run.Key != "ENG-319" {
		t.Fatalf("running = %+v", run)
	}
	if strings.Join(fj.transitions, ",") != "ENG-319->In Progress" {
		t.Errorf("transitions = %v", fj.transitions)
	}
}

func TestTrayStartClosedTaskLeavesStatus(t *testing.T) {
	a, fj, _ := testApp(t)
	a.trayStart(trayTask{Key: "ENG-1", Summary: "Done already"})
	run, _ := a.store.Running()
	if run == nil || run.Key != "ENG-1" || run.Summary != "Done already" {
		t.Fatalf("running = %+v", run)
	}
	if len(fj.transitions) != 0 {
		t.Errorf("transitions = %v", fj.transitions)
	}
}

func TestSetFlashPokesTray(t *testing.T) {
	a, _, _ := testApp(t)
	a.setFlash("ok", "one")
	a.setFlash("ok", "two") // doesn't block when a poke is already waiting
	select {
	case <-a.trayPoke:
	default:
		t.Error("no poke")
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"a bit too long", 10, "a bit t…"},
		{"ééééé", 7, "éé…"},
	} {
		if got := clip(c.in, c.n); got != c.want {
			t.Errorf("clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
