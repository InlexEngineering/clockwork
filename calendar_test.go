package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestCalendarPage(t *testing.T) {
	a, fj, _, _ := reviewApp(t)
	fj.byKey[0].ParentKey, fj.byKey[0].ParentSummary, fj.byKey[0].ParentIsEpic = "ENG-308", "EP-103 Widget redesign", true
	rec := get(t, a.routes(), "/calendar")
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("code %d: %s", rec.Code, body)
	}
	for _, want := range []string{
		"Mon 21 Dec",
		`data-from="32400" data-to="37800" data-lane="0" data-lanes="1"`, // 9:00 to 10:30
		"ENG-319 Document it", "• EP-103 Widget redesign", "1h 30m",
		"1h · not in Jira yet", // PMP-2
		`href="/review?day=2026-12-21#key-eng-319"`,
		`data-now="61200"`,
		`href="/calendar?day=2026-12-20"`,
		`class="lenbox" data-from="add_from" data-to="add_to"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar should contain %q", want)
		}
	}
	if strings.Contains(body, "day=2026-12-22") {
		t.Error("there should be no next day on today")
	}
	if strings.Contains(body, " style=") {
		t.Error("the security policy forbids style attributes")
	}
	if body := get(t, a.routes(), "/calendar?day=2026-12-20").Body.String(); !strings.Contains(body, `href="/calendar?day=2026-12-21"`) || strings.Contains(body, "data-now") {
		t.Error("an earlier day should link to the next day and have no now line")
	}
}

func TestCalendarAddLogsInJira(t *testing.T) {
	a, fj, _, _ := reviewApp(t)
	form := url.Values{"day": {"2026-12-20"}, "add_task": {"pmp-2"}, "add_from": {"13:30"}, "add_to": {"14:00"}}
	rec := post(t, a.routes(), "/calendar/add", form, here)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/calendar?day=2026-12-20" {
		t.Fatalf("code = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := strings.Join(fj.worklogs, ","); !strings.Contains(got, "PMP-2 13:30 30m") {
		t.Errorf("worklogs = %s", got)
	}
	body := get(t, a.routes(), "/calendar?day=2026-12-20").Body.String()
	if !strings.Contains(body, "Added 30m on PMP-2 (13:30–14:00).") || !strings.Contains(body, `data-from="48600"`) {
		t.Errorf("page should show the new entry:\n%s", body)
	}
}

func TestCalendarAddWhenJiraIsDown(t *testing.T) {
	a, fj, _, _ := reviewApp(t)
	fj.worklogErr = errors.New("could not reach Jira")
	post(t, a.routes(), "/calendar/add", url.Values{"day": {"2026-12-21"}, "add_task": {"PMP-2"}, "add_from": {"13:30"}, "add_to": {"14:00"}}, here)
	body := get(t, a.routes(), "/calendar").Body.String()
	if !strings.Contains(body, "Added 30m on PMP-2") || !strings.Contains(body, "Clockwork will keep trying") {
		t.Error("the time should be kept and the page should say it will be sent later")
	}
}

func TestCalendarAddProblemKeepsAnswers(t *testing.T) {
	a, fj, _, _ := reviewApp(t)
	fj.issues = append(fj.issues, jira.Issue{Key: "EP-5", Summary: "Idea", ProjectKey: "EP"})
	for _, c := range []struct{ task, from, to, want string }{
		{"PMP-2", "14:00", "13:30", "at least a minute after it starts"},
		{"PMP-2", "18:00", "18:30", "start in the future"},
		{"EP-5", "13:00", "13:30", "isn&#39;t one of the tasks"},
		{"", "13:00", "13:30", "Pick a task"},
	} {
		form := url.Values{"day": {"2026-12-21"}, "add_task": {c.task}, "add_from": {c.from}, "add_to": {c.to}}
		rec := post(t, a.routes(), "/calendar/add", form, here)
		body := rec.Body.String()
		if rec.Code != http.StatusBadRequest || !strings.Contains(body, c.want) {
			t.Errorf("%+v: code = %d", c, rec.Code)
		}
		if !strings.Contains(body, "data-open") || !strings.Contains(body, `name="add_from" value="`+c.from+`"`) {
			t.Errorf("%+v: the form should be open with the answers kept", c)
		}
	}
	if len(fj.worklogs) != 0 {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
}

func TestCalendarMoveUpdatesWorklogAndCanUndo(t *testing.T) {
	a, fj, e1, _ := reviewApp(t)
	h := a.routes()
	before, _ := a.store.Get(e1)
	rec := post(t, h, "/calendar/move", url.Values{"day": {"2026-12-21"}, "id": {id(e1)}, "from": {"33300"}, "to": {""}}, here) // 9:15
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/calendar?day=2026-12-21" {
		t.Fatalf("code = %d", rec.Code)
	}
	got, _ := a.store.Get(e1)
	if got.Start.Format("15:04:05") != "09:15:00" || !got.End.Equal(before.End) {
		t.Errorf("entry = %v to %v", got.Start, got.End)
	}
	if s := strings.Join(fj.worklogs, ","); s != "update ENG-319 w100 09:15 1h 15m" {
		t.Errorf("worklogs = %s", s)
	}
	body := get(t, h, "/calendar").Body.String()
	if !strings.Contains(body, "Changed the 09:00 entry on ENG-319 to 09:15–10:30") || !strings.Contains(body, `name="from" value="32400"><input type="hidden" name="to" value=""><button class="link">Undo`) {
		t.Errorf("page should offer Undo:\n%s", body)
	}
	post(t, h, "/calendar/move", url.Values{"day": {"2026-12-21"}, "id": {id(e1)}, "from": {"32400"}, "to": {""}}, here)
	if got, _ := a.store.Get(e1); !got.Start.Equal(before.Start) {
		t.Errorf("undo left the start at %v", got.Start)
	}
}

func TestCalendarMoveRefuses(t *testing.T) {
	a, fj, e1, _ := reviewApp(t)
	for name, form := range map[string]url.Values{
		"future":          {"day": {"2026-12-21"}, "id": {id(e1)}, "to": {"68400"}},
		"ends first":      {"day": {"2026-12-21"}, "id": {id(e1)}, "to": {"30000"}},
		"other day":       {"day": {"2026-12-20"}, "id": {id(e1)}, "from": {"33300"}},
		"no such entry":   {"day": {"2026-12-21"}, "id": {"999"}, "from": {"33300"}},
		"nothing to do":   {"day": {"2026-12-21"}, "id": {id(e1)}},
		"not a real time": {"day": {"2026-12-21"}, "id": {id(e1)}, "from": {"-5"}},
	} {
		before, _ := a.store.Get(e1)
		post(t, a.routes(), "/calendar/move", form, here)
		if after, _ := a.store.Get(e1); after != before || len(fj.worklogs) != 0 {
			t.Errorf("%s: entry or Jira changed", name)
		}
	}
	a.store.SetAway(e1, a.now(), a.now())
	post(t, a.routes(), "/calendar/move", url.Values{"day": {"2026-12-21"}, "id": {id(e1)}, "from": {"33300"}}, here)
	if len(fj.worklogs) != 0 {
		t.Error("an entry waiting on an away answer must not change")
	}
}

func TestCalendarMoveRunningEntryKeepsRunning(t *testing.T) {
	a, fj, _, _ := reviewApp(t)
	_, run, _ := a.store.Start("PMP-2", "Import models", a.now().Add(-time.Hour))
	post(t, a.routes(), "/calendar/move", url.Values{"day": {"2026-12-21"}, "id": {id(run.ID)}, "from": {"54000"}}, here)
	got, _ := a.store.Get(run.ID)
	if !got.Running() || got.Start.Format("15:04") != "15:00" || len(fj.worklogs) != 0 {
		t.Errorf("entry = %+v, worklogs = %v", got, fj.worklogs)
	}
}

func TestWorkingHours(t *testing.T) {
	a, _, _, _ := reviewApp(t)
	h := a.routes()
	if strings.Contains(get(t, h, "/calendar").Body.String(), "has-hours") {
		t.Error("nothing should be shaded until hours are set")
	}
	if body := get(t, h, "/calendar").Body.String(); strings.Contains(body, `id="calfit"`) || !strings.Contains(body, `class="calfit" href="/setup#hours"`) {
		t.Error("the working hours zoom should lead to Settings until hours are set")
	}
	rec := post(t, h, "/setup/hours", url.Values{"from": {"08:00"}, "to": {"16:30"}, "day": {"1", "2"}}, here)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code = %d", rec.Code)
	}
	if body := get(t, h, "/calendar").Body.String(); !strings.Contains(body, `id="calwork" data-from="28800" data-to="59400"`) {
		t.Error("Monday should have its working hours")
	}
	if body := get(t, h, "/calendar?day=2026-12-20").Body.String(); !strings.Contains(body, "has-hours") || strings.Contains(body, `id="calwork"`) {
		t.Error("Sunday should be a day off")
	} else if !strings.Contains(body, `id="calfit" data-from="28800" data-to="59400"`) {
		t.Error("the working hours zoom should work on a day off too")
	}
	body := get(t, h, "/setup").Body.String()
	if !strings.Contains(body, `name="from" value="08:00"`) || !strings.Contains(body, `value="2" checked`) || strings.Contains(body, `value="3" checked`) {
		t.Error("Setup should show the saved hours")
	}
	rec = post(t, h, "/setup/hours", url.Values{"from": {"17:00"}, "to": {"08:00"}, "day": {"1"}}, here)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must end after they start") {
		t.Errorf("code = %d", rec.Code)
	}
}

func TestCalendarEditPopup(t *testing.T) {
	a, fj, e1, e2 := reviewApp(t)
	h := a.routes()
	edit := func(kv ...string) (int, string) {
		form := url.Values{"day": {"2026-12-21"}}
		for i := 0; i < len(kv); i += 2 {
			form.Set(kv[i], kv[i+1])
		}
		rec := post(t, h, "/calendar/edit", form, here)
		return rec.Code, rec.Body.String()
	}
	// Saving with nothing changed does nothing.
	if code, _ := edit("id", id(e1), "task", "ENG-319", "start", "09:00", "end", "10:30"); code != http.StatusSeeOther || len(fj.worklogs) != 0 {
		t.Errorf("code = %d, worklogs = %v", code, fj.worklogs)
	}
	// A mistake opens the popup again with what was typed.
	code, body := edit("id", id(e1), "task", "ENG-319", "start", "09:00", "end", "08:30")
	if code != http.StatusBadRequest || !strings.Contains(body, `data-open="`+id(e1)+`"`) || !strings.Contains(body, `name="end" value="08:30"`) || !strings.Contains(body, "at least a minute after it starts") {
		t.Errorf("code = %d\n%s", code, body)
	}
	if code, _ := edit("id", id(e1), "task", "ENG-319", "start", "09:15", "end", "10:30"); code != http.StatusSeeOther || strings.Join(fj.worklogs, ",") != "update ENG-319 w100 09:15 1h 15m" {
		t.Errorf("code = %d, worklogs = %v", code, fj.worklogs)
	}
	edit("id", id(e2), "task", "ENG-319", "start", "11:00", "end", "12:00")
	if got, _ := a.store.Get(e2); got.Key != "ENG-319" {
		t.Errorf("entry should have moved: %+v", got)
	}
	edit("id", id(e1), "delete", "1")
	if _, err := a.store.Get(e1); err == nil {
		t.Error("entry should be gone")
	}
	if last := fj.worklogs[len(fj.worklogs)-1]; last != "delete ENG-319 w100" {
		t.Errorf("last worklog call = %s", last)
	}
	n := len(fj.worklogs)
	if code, _ := edit("id", "999", "delete", "1"); code != http.StatusSeeOther || len(fj.worklogs) != n {
		t.Error("an entry that is gone should change nothing")
	}
}
