package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestTodayListsEntriesByDayWithResume(t *testing.T) {
	a, fj, c := testApp(t)
	fj.issues = append(fj.issues, jira.Issue{Key: "INS-322", Summary: "Meetings", Status: "To Do", ProjectKey: "INS", ParentKey: jira.GeneralEpic})
	now := c.t
	a.store.Add("ENG-319", "Document it", now.Add(-2*time.Hour), now.Add(-time.Hour))
	a.store.Add("PMP-2", "Import models", now.AddDate(0, 0, -1), now.AddDate(0, 0, -1).Add(90*time.Minute))
	body := get(t, a.routes(), "/").Body.String()
	for _, want := range []string{
		"Today, Mon 21 Dec", "Yesterday, Sun 20 Dec",
		`aria-label="Resume ENG-319"`, `aria-label="Resume PMP-2"`,
		`href="/review?day=2026-12-21"`,
		`>EP-103<`, // the entry's EP
		"Wrap up", `name="status" value="Done"`,
		"Pick up where you left off",
		`>Meetings</button>`, // General tasks
		`href="/tasks"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Today should contain %q", want)
		}
	}
	if strings.Contains(body, `value="Inbox"`) {
		t.Error("wrap-up offers only In Progress, On Hold and Done")
	}
}

func TestWrapUpMovesTask(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	rec := post(t, h, "/status", url.Values{"key": {"ENG-319"}, "status": {"Done"}}, here)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d", rec.Code)
	}
	if len(fj.transitions) != 1 || fj.transitions[0] != "ENG-319->Done" {
		t.Fatalf("transitions = %v", fj.transitions)
	}
	for _, f := range []url.Values{
		{"key": {"ENG-319"}, "status": {"Inbox"}}, // not a wrap-up status
		{"key": {"XYZ-1"}, "status": {"Done"}},    // not one of mine
	} {
		post(t, h, "/status", f, here)
	}
	if len(fj.transitions) != 1 {
		t.Fatalf("transitions = %v", fj.transitions)
	}
}

func TestStartFromTasksGoesBackToTasks(t *testing.T) {
	a, _, _ := testApp(t)
	req := url.Values{"key": {"PMP-2"}}
	rec := postFrom(t, a.routes(), "/start", req, "http://localhost:7420/tasks")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/tasks" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestTodayEmpty(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.issues = nil
	rec := get(t, a.routes(), "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Nothing tracked in the last week") {
		t.Fatalf("got %d:\n%s", rec.Code, rec.Body.String())
	}
}

// postFrom posts a form as if from the page at referer.
func postFrom(t *testing.T, h http.Handler, path string, form url.Values, referer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, here+path, strings.NewReader(form.Encode()))
	req.Host = "localhost:7420"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", here)
	req.Header.Set("Referer", referer)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
