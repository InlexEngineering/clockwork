package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTimeFormatSetting(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	start := c.t.Add(-time.Hour)
	c.add(6 * time.Hour) // 15:00
	if _, err := a.store.Add("PMP-2", "Import models", start.Add(6*time.Hour), c.t); err != nil {
		t.Fatal(err)
	}
	if body := get(t, h, "/").Body.String(); !strings.Contains(body, "14:00 – 15:00") {
		t.Error("times should be 24-hour until Settings says otherwise")
	}
	post(t, h, "/setup/clock", url.Values{"clock": {"12"}}, here)
	if body := get(t, h, "/setup").Body.String(); !strings.Contains(body, `value="12" aria-pressed="true"`) || !strings.Contains(body, "12-hour format.") {
		t.Error("Settings should show the 12-hour format as picked")
	}
	if body := get(t, h, "/").Body.String(); !strings.Contains(body, "2:00 pm – 3:00 pm") {
		t.Error("Today should show 12-hour times")
	}
	body := get(t, h, "/calendar").Body.String()
	for _, want := range []string{`data-clock="12"`, `data-start="2:00 pm"`, "<span>9 am</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar should contain %q", want)
		}
	}
	// It is kept for the next run.
	a.clock12.Store(false)
	a.loadClock()
	if !a.clock12.Load() {
		t.Error("the format should be stored")
	}
}

// The boxes send what they show: a 12-hour time, and a task with its title.
func TestCalendarAddReadsWhatTheBoxesShow(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	c.add(6 * time.Hour)
	post(t, h, "/calendar/add", url.Values{"day": {"2026-12-21"}, "add_task": {"PMP-2 · Import models"}, "add_from": {"1:05 pm"}, "add_to": {"1430"}}, here)
	if got := strings.Join(fj.worklogs, ","); got != "PMP-2 13:05 1h 25m" {
		t.Errorf("worklogs = %q", got)
	}
}

func TestEditKeepsSecondsIn12Hour(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	post(t, h, "/setup/clock", url.Values{"clock": {"12"}}, here)
	e, err := a.store.Add("PMP-2", "Import models", c.t.Add(-2*time.Hour+17*time.Second), c.t.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	post(t, h, "/calendar/edit", url.Values{"day": {"2026-12-21"}, "id": {strconv.FormatInt(e.ID, 10)}, "task": {"PMP-2 · Import models"}, "start": {"7:00 am"}, "end": {"8:00 am"}}, here)
	if got, _ := a.store.Get(e.ID); !got.Start.Equal(e.Start) || len(fj.worklogs) != 0 {
		t.Errorf("saving without a change changed it: %+v, %v", got, fj.worklogs)
	}
}

func TestChangeTimerStart(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	run, _ := a.store.Running()
	id := strconv.FormatInt(run.ID, 10)
	c.add(time.Hour)
	try := func(id, start string) (time.Time, flash) {
		post(t, h, "/timer/start", url.Values{"id": {id}, "start": {start}}, here)
		e, err := a.store.Get(run.ID)
		if err != nil {
			t.Fatal(err)
		}
		f := a.flash
		a.flash = flash{}
		return e.Start, f
	}
	for _, bad := range [][2]string{{id, "10:30"}, {id, "soon"}, {"99", "08:30"}} {
		if got, f := try(bad[0], bad[1]); !got.Equal(run.Start) || f.Kind != "error" {
			t.Errorf("%v: start = %v, flash = %+v", bad, got, f)
		}
	}
	if got, f := try(id, "8:40"); got.Format("15:04:05") != "08:40:00" || f.Text != "Changed the running timer on PMP-2 to start at 08:40." {
		t.Errorf("start = %v, flash = %+v", got, f)
	}
	post(t, h, "/stop", nil, here)
	if got := strings.Join(fj.worklogs, ","); got != "PMP-2 08:40 1h 20m" {
		t.Errorf("worklogs = %q", got)
	}
}

// A timer left on past midnight keeps the day it started.
func TestChangeStartOfOvernightTimer(t *testing.T) {
	a, _, c := testApp(t)
	c.t = time.Date(2026, 12, 21, 23, 0, 0, 0, time.Local)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	run, _ := a.store.Running()
	c.add(2 * time.Hour)
	post(t, h, "/timer/start", url.Values{"id": {strconv.FormatInt(run.ID, 10)}, "start": {"22:15"}}, here)
	if got, _ := a.store.Get(run.ID); got.Start.Format("2006-01-02 15:04") != "2026-12-21 22:15" {
		t.Errorf("start = %v", got.Start)
	}
}

func TestChangeStartWaitsForAwayAnswer(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	run, _ := a.store.Running()
	a.store.SetAway(run.ID, c.t.Add(time.Hour), c.t.Add(2*time.Hour))
	c.add(3 * time.Hour)
	if strings.Contains(get(t, h, "/calendar").Body.String(), `id="startbtn"`) {
		t.Error("the start can't be edited while the away question is open")
	}
	post(t, h, "/timer/start", url.Values{"id": {strconv.FormatInt(run.ID, 10)}, "start": {"08:00"}}, here)
	if got, _ := a.store.Get(run.ID); !got.Start.Equal(run.Start) {
		t.Errorf("start = %v", got.Start)
	}
}
