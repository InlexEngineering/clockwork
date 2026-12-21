package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// present has the user at the PC for d, with Clockwork checking as usual.
func present(a *app, c *clock, d time.Duration) {
	a.checkActivity(c.t)
	for end := c.t.Add(d); c.t.Before(end); {
		a.checkActivity(c.add(activityEvery))
	}
}

// leaveAndReturn starts PMP-2 at 9:00, sees the user at 9:50, then nothing
// until 17:00 (asleep, locked or Clockwork closed), when they come back.
func leaveAndReturn(t *testing.T) (*app, *fakeJira, *clock, int64) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	present(a, c, 50*time.Minute)
	if fj.opened != 0 {
		t.Fatal("no away question while the user is at the PC")
	}
	a.checkActivity(c.add(7*time.Hour + 10*time.Minute))
	run, _ := a.store.Running()
	if run == nil || !run.Away() {
		t.Fatalf("running entry should be marked away: %+v", run)
	}
	if fj.opened != 1 {
		t.Fatalf("the Clockwork window should come up once, opened %d times", fj.opened)
	}
	return a, fj, c, run.ID
}

func TestAwayQuestionShowsAndStopsWhenLeft(t *testing.T) {
	a, fj, _, id := leaveAndReturn(t)
	h := a.routes()
	body := get(t, h, "/").Body.String()
	for _, want := range []string{"You were away from 9:50 am until 5:00 pm (7h 10m) and the timer kept running.", "Stop at 9:50 am", "Drop the away time, keep going", "keep it all"} {
		if !strings.Contains(body, want) {
			t.Errorf("page should contain %q", want)
		}
	}
	// Stop now doesn't send the away time to Jira.
	post(t, h, "/stop", nil, here)
	if len(fj.worklogs) != 0 {
		t.Fatalf("away time must not be logged before the user answers: %v", fj.worklogs)
	}
	post(t, h, "/away", url.Values{"id": {strconv.FormatInt(id, 10)}, "do": {"stop"}}, here)
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 50m" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if strings.Contains(get(t, h, "/").Body.String(), "You were away") {
		t.Error("the question should be gone once answered")
	}
}

func TestAwaySkipLogsBeforeAndCarriesOn(t *testing.T) {
	a, fj, _, id := leaveAndReturn(t)
	post(t, a.routes(), "/away", url.Values{"id": {strconv.FormatInt(id, 10)}, "do": {"skip"}}, here)
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 50m" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	run, _ := a.store.Running()
	if run == nil || run.Key != "PMP-2" || run.Start.Format("15:04") != "17:00" {
		t.Errorf("should carry on from 5 pm: %+v", run)
	}
}

func TestAwayKeepAll(t *testing.T) {
	a, fj, c, id := leaveAndReturn(t)
	h := a.routes()
	post(t, h, "/away", url.Values{"id": {strconv.FormatInt(id, 10)}, "do": {"keep"}}, here)
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 9h" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
}

func TestShortBreaksAreNotAway(t *testing.T) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	present(a, c, 20*time.Minute)
	a.checkActivity(c.add(9 * time.Minute))
	if run, _ := a.store.Running(); run.Away() || fj.opened != 0 {
		t.Fatalf("a 9 minute gap isn't away: %+v", run)
	}
}

func TestIdleInputCountsAsAway(t *testing.T) {
	a, fj, c := testApp(t)
	idle := time.Duration(0)
	a.idleFor = func() time.Duration { return idle }
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	a.checkActivity(c.add(30 * time.Minute))
	// No input for an hour while Clockwork keeps checking.
	for i := 0; i < 120; i++ {
		c.add(30 * time.Second)
		idle += 30 * time.Second
		a.checkActivity(c.t)
	}
	if fj.opened != 0 {
		t.Fatal("ask when the user comes back, not while they're away")
	}
	idle = 0
	a.checkActivity(c.add(30 * time.Second))
	run, _ := a.store.Running()
	if !run.Away() || run.AwayFrom.Format("15:04") != "09:30" || fj.opened != 1 {
		t.Fatalf("away = %v from %v, opened %d", run.Away(), run.AwayFrom, fj.opened)
	}
}

func TestAwayWithNoTimerDoesNothing(t *testing.T) {
	a, fj, c := testApp(t)
	a.checkActivity(c.t)
	a.checkActivity(c.add(5 * time.Hour))
	if fj.opened != 0 {
		t.Fatal("nothing to ask about with no timer running")
	}
}
