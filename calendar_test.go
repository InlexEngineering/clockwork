package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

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
