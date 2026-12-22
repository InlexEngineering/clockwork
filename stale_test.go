package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func staleApp(t *testing.T) (*app, *fakeJira) {
	a, fj, c := testApp(t)
	now := c.t
	fj.lastWorklogs = map[string]time.Time{"ENG-319": now.AddDate(0, 0, -40)}
	a.store.Add("PMP-2", "Models", now.AddDate(0, 0, -2), now.AddDate(0, 0, -2).Add(time.Hour))
	old := now.AddDate(0, -3, 0)
	for i := range fj.issues {
		fj.issues[i].Created = old
		fj.issues[i].Status = "In Progress"
	}
	fj.issues = append(fj.issues, jira.Issue{Key: "ENG-400", Summary: "Not started", Status: "To Do", ProjectKey: "ENG", Created: old})
	fj.issues = append(fj.issues, jira.Issue{Key: "EP-5", Summary: "Protected", Status: "In Progress", ProjectKey: "EP", Created: old})
	return a, fj
}

func TestQuietPageListsUntrackedTasks(t *testing.T) {
	a, _ := staleApp(t)
	rec := get(t, a.routes(), "/tasks/quiet")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "ENG-319") || !strings.Contains(body, "Tracked 5 weeks ago") {
		t.Errorf("ENG-319 should be listed as tracked 5 weeks ago:\n%s", body)
	}
	if strings.Contains(body, ">PMP-2<") {
		t.Error("PMP-2 was tracked 2 days ago and shouldn't be listed")
	}
	if !strings.Contains(body, `name="key" value="ENG-319"`) || !strings.Contains(body, `value="hold"`) {
		t.Error("quiet tasks should have tick boxes and the bulk buttons")
	}
	if strings.Contains(body, "ENG-400") {
		t.Error("a To Do task hasn't been started, so it can't go quiet")
	}
	if strings.Contains(body, "EP-5") {
		t.Error("EP issues must never be listed")
	}
}

func TestOldStaleAddressGoesToQuiet(t *testing.T) {
	a, _ := staleApp(t)
	rec := get(t, a.routes(), "/stale?days=30")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/tasks/quiet?days=30" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestTasksShowsQuietCount(t *testing.T) {
	a, _ := staleApp(t)
	body := get(t, a.routes(), "/tasks").Body.String()
	if !strings.Contains(body, "Tidy up 1") {
		t.Errorf("the board should offer to tidy up ENG-319:\n%s", body)
	}
}

func TestQuietBulkActions(t *testing.T) {
	for do, want := range map[string]string{"hold": "ENG-319->On Hold", "done": "ENG-319->Done"} {
		a, fj := staleApp(t)
		h := a.routes()
		rec := post(t, h, "/tasks/quiet", url.Values{"key": {"ENG-319"}, "days": {"30"}, "do": {do}}, here)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/tasks/quiet?days=30" {
			t.Fatalf("%s: got %d %q", do, rec.Code, rec.Header().Get("Location"))
		}
		if len(fj.transitions) != 1 || fj.transitions[0] != want {
			t.Fatalf("%s: transitions = %v", do, fj.transitions)
		}
	}
	a, fj := staleApp(t)
	h := a.routes()
	post(t, h, "/tasks/quiet", url.Values{"key": {"ENG-319"}, "do": {"unassign"}}, here)
	if len(fj.unassigned) != 1 || fj.unassigned[0] != "ENG-319" {
		t.Fatalf("unassigned = %v", fj.unassigned)
	}
}

func TestQuietKeepHidesTaskWithoutTouchingJira(t *testing.T) {
	a, fj := staleApp(t)
	h := a.routes()
	post(t, h, "/tasks/quiet", url.Values{"key": {"ENG-319"}, "do": {"keep"}}, here)
	if len(fj.transitions)+len(fj.unassigned) != 0 {
		t.Fatalf("Keep must not change Jira: %v %v", fj.transitions, fj.unassigned)
	}
	body := get(t, h, "/tasks/quiet").Body.String()
	if !strings.Contains(body, "Kept ENG-319 off this list for 30 days.") {
		t.Error("expected a confirmation")
	}
	if strings.Contains(body, `value="ENG-319"`) || !strings.Contains(body, "1 task you chose to keep is hidden") {
		t.Errorf("ENG-319 should be hidden:\n%s", body)
	}
}

func TestQuietRefusesOtherIssues(t *testing.T) {
	a, fj := staleApp(t)
	post(t, a.routes(), "/tasks/quiet", url.Values{"key": {"EP-5", "XYZ-1"}, "do": {"done"}}, here)
	if len(fj.transitions) != 0 {
		t.Fatalf("transitions = %v", fj.transitions)
	}
}

func TestDaysAgo(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for d, want := range map[int]string{0: "today", 1: "yesterday", 5: "5 days ago", 20: "2 weeks ago"} {
		if got := daysAgo(now.AddDate(0, 0, -d), now); got != want {
			t.Errorf("%d: %q, want %q", d, got, want)
		}
	}
}
