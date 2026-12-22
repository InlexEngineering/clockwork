package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTimerStateChangesWithTheTimer(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	state := func() string { return get(t, h, "/state").Body.String() }

	idle := state()
	if c.add(time.Minute); state() != idle {
		t.Error("changed with nothing going on")
	}
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	running := state()
	if running == idle {
		t.Error("starting a timer should change it")
	}
	if c.add(time.Hour); state() != running {
		t.Error("changed while the same timer runs")
	}
	if !strings.Contains(get(t, h, "/calendar").Body.String(), `data-timer="`+running+`"`) {
		t.Error("pages should carry the state they were made with")
	}
	post(t, h, "/stop", nil, here)
	if got := state(); got == running || !strings.HasSuffix(got, "|") {
		t.Errorf("after stopping: %q", got)
	}
}

func TestTimerStateSaysWhenThereIsAnAwayQuestion(t *testing.T) {
	a, _, _, _ := leaveAndReturn(t)
	if _, away, _ := strings.Cut(a.timerState(), "|"); away == "" {
		t.Error("no sign of the question")
	}
}
