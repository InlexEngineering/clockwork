package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/calendar"
	"github.com/InlexEngineering/clockwork/internal/timelog"
	"github.com/InlexEngineering/clockwork/internal/update"
)

// remindApp is a testApp working 09:00 to 17:00 on weekdays, whose tray
// notifications are kept instead of shown. The clock starts at 09:00 on a
// Monday.
func remindApp(t *testing.T) (*app, *clock, *[]notice) {
	a, _, c := testApp(t)
	a.started = c.now()
	h := calendar.Hours{From: "09:00", To: "17:00", Days: map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true}}
	if err := a.store.SetMeta(workingHoursKey, h.Encode()); err != nil {
		t.Fatal(err)
	}
	shown := &[]notice{}
	a.trayNotify = func(n notice) bool { *shown = append(*shown, n); return true }
	return a, c, shown
}

func kinds(ns []notice) string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Kind)
	}
	return strings.Join(out, ",")
}

func TestRemindNoTimer(t *testing.T) {
	a, c, shown := remindApp(t)
	a.checkReminders(c.add(29 * time.Minute))
	if len(*shown) != 0 {
		t.Fatalf("too early: %+v", *shown)
	}
	a.checkReminders(c.add(time.Minute))
	a.checkReminders(c.add(2 * time.Hour))
	if kinds(*shown) != "none" || !strings.Contains((*shown)[0].Body, "since 09:00") {
		t.Fatalf("want one reminder per stretch, got %+v", *shown)
	}
	// Another stretch, after a timer.
	a.store.Start("PMP-2", "Import models", c.now())
	c.add(time.Hour)
	a.checkReminders(c.now())
	a.store.Stop(c.now())
	a.checkReminders(c.add(20 * time.Minute))
	if len(*shown) != 1 {
		t.Fatalf("too early again: %+v", *shown)
	}
	a.checkReminders(c.add(10 * time.Minute))
	if kinds(*shown) != "none,none" {
		t.Errorf("shown = %+v", *shown)
	}
}

func TestRemindNoTimerStaysQuiet(t *testing.T) {
	for name, set := range map[string]func(a *app, c *clock){
		"turned off":        func(a *app, c *clock) { a.store.SetMeta(remindersKey, `{"noTimer":false}`) },
		"no working hours":  func(a *app, c *clock) { a.store.SetMeta(workingHoursKey, "") },
		"weekend":           func(a *app, c *clock) { c.add(5 * 24 * time.Hour) },
		"away from the PC":  func(a *app, c *clock) { a.activity.idle = true },
		"just back":         func(a *app, c *clock) { a.activity.back = c.now().Add(time.Hour) },
		"entry covers now":  func(a *app, c *clock) { a.store.Add("GEN-4", "Leave", c.now(), c.now().Add(8*time.Hour)) },
		"before work":       func(a *app, c *clock) { c.add(-3 * time.Hour) },
		"timer is running":  func(a *app, c *clock) { a.store.Start("PMP-2", "Import models", c.now()) },
		"Clockwork started": func(a *app, c *clock) { a.started = c.now().Add(time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			a, c, shown := remindApp(t)
			set(a, c)
			a.checkReminders(c.add(80 * time.Minute))
			if len(*shown) != 0 {
				t.Errorf("shown = %+v", *shown)
			}
		})
	}
}

func TestRemindLongTimer(t *testing.T) {
	a, c, shown := remindApp(t)
	a.store.Start("PMP-2", "Import models", c.now())
	a.checkReminders(c.add(4*time.Hour - time.Minute))
	if len(*shown) != 0 {
		t.Fatalf("too early: %+v", *shown)
	}
	a.checkReminders(c.add(time.Minute))
	a.checkReminders(c.add(time.Hour))
	if kinds(*shown) != "long" || (*shown)[0].Title != "Timer running for 4h" {
		t.Fatalf("shown = %+v", *shown)
	}
	// A longer limit applies to the same timer.
	h := a.routes()
	form := url.Values{"no_timer": {"1"}, "no_timer_mins": {"30"}, "long_timer": {"1"}, "long_hours": {"5.5"}, "missing_hours": {"1"}}
	post(t, h, "/setup/reminders", form, here)
	a.checkReminders(c.add(20 * time.Minute))
	a.checkReminders(c.add(10 * time.Minute))
	if kinds(*shown) != "long,long" {
		t.Errorf("shown = %+v", *shown)
	}
}

func TestRemindDayEnd(t *testing.T) {
	a, c, shown := remindApp(t)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 21, h, m, 0, 0, time.Local) }
	add := func(from, to time.Time, sent bool) {
		e, err := a.store.Add("PMP-2", "Import models", from, to)
		if err != nil {
			t.Fatal(err)
		}
		if sent {
			a.store.MarkSent(e.ID, strconv.FormatInt(e.ID, 10))
		}
	}
	add(at(9, 0), at(12, 0), true)
	add(at(13, 0), at(16, 40), true)
	c.t = at(16, 45)
	a.checkReminders(c.now())
	if kinds(*shown) != "day" || (*shown)[0].Body != "1h 5m of your working hours isn't logged." {
		t.Fatalf("shown = %+v", *shown)
	}
	a.checkReminders(c.add(5 * time.Minute))
	if len(*shown) != 1 {
		t.Errorf("repeated: %+v", *shown)
	}

	// Only a lunch hour missing is fine; an entry not in Jira isn't.
	*shown = nil
	a.store.SetMeta("reminded:day", "")
	add(at(16, 40), at(16, 50), false)
	c.t = at(16, 50)
	a.checkReminders(c.now())
	if len(*shown) != 0 {
		t.Fatalf("shown = %+v", *shown)
	}
	add(at(16, 50), at(17, 0), true)
	c.t = at(16, 55)
	a.checkReminders(c.now())
	if kinds(*shown) != "day" || (*shown)[0].Body != "1 entry isn't in Jira yet." {
		t.Errorf("shown = %+v", *shown)
	}
}

func TestRemindUpdateOncePerVersion(t *testing.T) {
	a, c, shown := remindApp(t)
	a.available = &update.Release{Tag: "v9.0.0"}
	a.checkReminders(c.now())
	a.checkReminders(c.add(time.Minute))
	a.available = &update.Release{Tag: "v9.0.1"}
	a.checkReminders(c.add(time.Minute))
	if kinds(*shown) != "update,update" {
		t.Errorf("shown = %+v", *shown)
	}
}

func TestUnlogged(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 21, h, 0, 0, 0, time.Local) }
	es := []timelog.Entry{
		{Start: at(7), End: at(10)}, // starts before work
		{Start: at(11), End: at(14)},
		{Start: at(12), End: at(13)}, // inside another
		{Start: at(15)},              // still running
	}
	if got := unlogged(es, at(9), at(17), at(16)); got != 3*time.Hour {
		t.Errorf("unlogged = %v, want 3h (10-11, 14-15, 16-17)", got)
	}
}

func TestSaveReminders(t *testing.T) {
	a, _, _ := remindApp(t)
	h := a.routes()
	if s := a.reminderSettings(); s != defaultReminders {
		t.Fatalf("defaults = %+v", s)
	}
	good := url.Values{"no_timer_mins": {"45"}, "long_timer": {"1"}, "long_hours": {"2.5"}, "missing_hours": {"0"}}
	post(t, h, "/setup/reminders", good, here)
	want := reminderSettings{NoTimerMins: 45, LongTimer: true, LongHours: 2.5}
	if s := a.reminderSettings(); s != want {
		t.Errorf("saved %+v, want %+v", s, want)
	}
	for _, bad := range []string{"", "NaN", "0", "25", "x"} {
		form := url.Values{"no_timer_mins": {"45"}, "long_hours": {bad}, "missing_hours": {"0"}}
		post(t, h, "/setup/reminders", form, here)
		if s := a.reminderSettings(); s != want {
			t.Errorf("%q was saved: %+v", bad, s)
		}
	}
	if body := get(t, h, "/setup").Body.String(); !strings.Contains(body, `name="long_hours" value="2.5"`) {
		t.Error("Settings doesn't show the saved hours")
	}
}

// A page whose browser may show notifications gets them; if it doesn't answer
// in time, or can't show them, the tray icon does.
func TestNotifyBrowserThenTray(t *testing.T) {
	a, _, shown := remindApp(t)
	a.noticeWait = 200 * time.Millisecond
	h := a.routes()
	a.port = 7420
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "localhost:7420"
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	open := func(shows string) (*bufio.Scanner, func()) {
		res, err := http.Get(srv.URL + "/reminders/stream?shows=" + shows)
		if err != nil {
			t.Fatal(err)
		}
		return bufio.NewScanner(res.Body), func() { res.Body.Close() }
	}
	next := func(sc *bufio.Scanner) string {
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return d
			}
		}
		return ""
	}

	_, closeBlocked := open("0")
	defer closeBlocked()
	if how := a.notify(notice{Kind: "test", Title: "One"}); how != "tray" || len(*shown) != 1 {
		t.Fatalf("shown by %q, tray %+v", how, *shown)
	}

	page, closePage := open("1")
	how := make(chan string)
	go func() { how <- a.notify(notice{Kind: "test", Title: "Two"}) }()
	if d := next(page); !strings.Contains(d, `"title":"Two"`) {
		t.Fatalf("page got %q", d)
	}
	a.noticeMu.Lock()
	id := strconv.FormatInt(a.noticeID, 10)
	a.noticeMu.Unlock()
	post(t, h, "/reminders/shown", url.Values{"id": {id}}, here)
	post(t, h, "/reminders/shown", url.Values{"id": {id}}, here) // twice does no harm
	if got := <-how; got != "browser" || len(*shown) != 1 {
		t.Errorf("shown by %q, tray %+v", got, *shown)
	}

	// The page is there but shows nothing.
	if got := a.notify(notice{Kind: "test", Title: "Three"}); got != "tray" {
		t.Errorf("shown by %q", got)
	}
	next(page)

	// A click takes the page to what it's about, and brings the window up.
	var opened string
	a.openPage = func(p string) { opened = p }
	post(t, h, "/reminders/open", url.Values{"kind": {"day"}}, here)
	if d := next(page); !strings.Contains(d, `"go":"/calendar"`) || opened != "/calendar" {
		t.Errorf("page got %q, opened %q", d, opened)
	}

	// A page loaded again as the window came up is told too, until one is there.
	for _, c := range []struct{ at, want string }{{"/", "/calendar"}, {"/calendar", ""}, {"/", ""}} {
		s, done := open("0&at=" + c.at)
		got := make(chan string, 1)
		go func() { got <- next(s) }()
		select {
		case d := <-got:
			if c.want == "" || !strings.Contains(d, c.want) {
				t.Errorf("a page at %s was told %q", c.at, d)
			}
		case <-time.After(100 * time.Millisecond):
			if c.want != "" {
				t.Errorf("a page at %s wasn't told to go", c.at)
			}
		}
		done()
	}

	closePage()
	for range 100 {
		a.noticeMu.Lock()
		n := len(a.streams)
		a.noticeMu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("a closed page is still counted")
}

func TestShownIsNotASignOfTheUser(t *testing.T) {
	a, _, _ := remindApp(t)
	a.activity.idle = true
	post(t, a.routes(), "/reminders/shown", url.Values{"id": {"1"}}, here)
	if !a.activity.idle {
		t.Error("a page showing a reminder counted as the user coming back")
	}
}

func TestServiceWorkerIsServed(t *testing.T) {
	a, _, _ := remindApp(t)
	rec := get(t, a.routes(), "/sw.js")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}
