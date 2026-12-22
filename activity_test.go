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
	for _, want := range []string{"You were idle from 09:50 until 17:00 (7h 10m)", "Discard idle time<", "Discard idle time and continue", "Start a new entry for idle time", "Keep idle time"} {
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
	if strings.Contains(get(t, h, "/").Body.String(), "You were idle") {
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

func TestAwayWithNoTimerDoesNothing(t *testing.T) {
	a, fj, c := testApp(t)
	a.checkActivity(c.t)
	a.checkActivity(c.add(5 * time.Hour))
	if fj.opened != 0 {
		t.Fatal("nothing to ask about with no timer running")
	}
}

// report is the Clockwork window saying whether the user is there.
func report(t *testing.T, a *app, state, looking string) string {
	t.Helper()
	return post(t, a.routes(), "/activity", url.Values{"state": {state}, "looking": {looking}}, here).Body.String()
}

// walkOff starts PMP-2 at 9:00 and has the user leave at 9:50 with the PC
// awake: the window reports them idle at 10:00.
func walkOff(t *testing.T) (*app, *fakeJira, *clock) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	present(a, c, time.Hour)
	report(t, a, "idle", "0")
	present(a, c, 2*time.Hour)
	if run, _ := a.store.Running(); run.Away() || fj.opened != 0 {
		t.Fatalf("nothing to ask until the user is back: %+v", run)
	}
	return a, fj, c
}

func wantAway(t *testing.T, a *app, from, until string) {
	t.Helper()
	es, _ := a.store.AwayPending()
	if len(es) != 1 {
		t.Fatalf("away entries = %+v", es)
	}
	if f, u := es[0].AwayFrom.Format("15:04"), es[0].AwayUntil.Format("15:04"); f != from || u != until {
		t.Errorf("away from %s until %s, want %s until %s", f, u, from, until)
	}
}

func TestWalkingAwayFromAnAwakePC(t *testing.T) {
	a, fj, c := walkOff(t)
	report(t, a, "active", "0")
	wantAway(t, a, "09:50", "12:00")
	if fj.opened != 1 {
		t.Errorf("window should come up once, opened %d times", fj.opened)
	}
	// Later pages report the user active too, and that asks nothing new.
	c.add(time.Minute)
	report(t, a, "active", "0")
	if fj.opened != 1 {
		t.Errorf("opened %d times", fj.opened)
	}
}

func TestTodayInFrontShowsTheQuestionItself(t *testing.T) {
	a, fj, _ := walkOff(t)
	if got := report(t, a, "active", "1"); got != "ask" || fj.opened != 0 {
		t.Errorf("reply = %q, opened %d", got, fj.opened)
	}
}

func TestStopBeforeTheWindowReportsBack(t *testing.T) {
	a, fj, _ := walkOff(t)
	post(t, a.routes(), "/stop", nil, here)
	if len(fj.worklogs) != 0 {
		t.Fatalf("away time must not be logged unasked: %v", fj.worklogs)
	}
	wantAway(t, a, "09:50", "12:00")
}

func TestTrayStopAfterWalkingAway(t *testing.T) {
	a, fj, _ := walkOff(t)
	a.trayStop()
	if len(fj.worklogs) != 0 {
		t.Fatalf("away time must not be logged unasked: %v", fj.worklogs)
	}
	wantAway(t, a, "09:50", "12:00")
}

func TestIdleThenAsleep(t *testing.T) {
	a, _, c := walkOff(t)
	a.checkActivity(c.add(5 * time.Hour)) // wakes up, still nobody there
	report(t, a, "active", "0")
	wantAway(t, a, "09:50", "17:00")
}

func TestIdleReportedRightAfterWaking(t *testing.T) {
	a, _, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	present(a, c, 50*time.Minute)
	c.add(7*time.Hour + 10*time.Minute)
	report(t, a, "idle", "0") // before Clockwork's own check
	report(t, a, "active", "0")
	wantAway(t, a, "09:50", "17:00")
}

func TestLockedScreen(t *testing.T) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	present(a, c, 30*time.Minute)
	report(t, a, "locked", "0")
	present(a, c, 5*time.Minute)
	report(t, a, "active", "0")
	if fj.opened != 0 {
		t.Fatal("5 minutes locked isn't away")
	}
	present(a, c, 25*time.Minute)
	report(t, a, "locked", "0")
	present(a, c, 10*time.Minute)
	report(t, a, "idle", "0") // doesn't move when they left
	present(a, c, 20*time.Minute)
	report(t, a, "active", "0")
	wantAway(t, a, "10:00", "10:30")
}

func TestActivityRefusesOtherSites(t *testing.T) {
	a, _, _ := walkOff(t)
	if rec := post(t, a.routes(), "/activity", url.Values{"state": {"active"}}, "https://example.com"); rec.Code != 403 {
		t.Errorf("code = %d", rec.Code)
	}
	if rec := post(t, a.routes(), "/activity", url.Values{"state": {"asleep"}}, here); rec.Code != 400 {
		t.Errorf("code = %d", rec.Code)
	}
}

func TestIdleTimeOnANewEntry(t *testing.T) {
	a, fj, _, id := leaveAndReturn(t)
	h := a.routes()
	sid := strconv.FormatInt(id, 10)
	rec := post(t, h, "/away", url.Values{"id": {sid}, "do": {"new"}}, here)
	if got := rec.Header().Get("Location"); got != "/?after="+sid {
		t.Fatalf("location = %q", got)
	}
	if body := get(t, h, "/?after="+sid).Body.String(); !strings.Contains(body, `id="startafter" data-id="`+sid+`" data-end="09:50"`) {
		t.Error("Today should ask for the task from 09:50")
	}
	post(t, h, "/work/start", url.Values{"key": {"ENG-319"}, "after": {sid}}, here)
	run, _ := a.store.Running()
	if run == nil || run.Key != "ENG-319" || run.Start.Format("15:04") != "09:50" {
		t.Errorf("running = %+v", run)
	}
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 50m" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
}

func TestNewEntryOnlyOfferedWhenItCanStart(t *testing.T) {
	day := time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)
	v := awayView{Running: true, Start: day, From: day.Add(time.Hour), Until: day.Add(2 * time.Hour)}
	if !v.CanStartNew() {
		t.Error("should be offered")
	}
	overnight, stopped, atOnce := v, v, v
	overnight.Until = day.Add(24 * time.Hour)
	stopped.Running = false
	atOnce.From = day
	for _, v := range []awayView{overnight, stopped, atOnce} {
		if v.CanStartNew() {
			t.Errorf("should not be offered: %+v", v)
		}
	}
}
