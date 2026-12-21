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
	}
	fj.issues = append(fj.issues, jira.Issue{Key: "EP-5", Summary: "Protected", Status: "In Progress", ProjectKey: "EP", Created: old})
	return a, fj
}

func TestStalePageListsUntrackedTasks(t *testing.T) {
	a, _ := staleApp(t)
	rec := get(t, a.routes(), "/stale")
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
	if !strings.Contains(body, `class="group has-tasks collapsible"`) {
		t.Error("stale tasks should be grouped")
	}
	if strings.Contains(body, "EP-5") {
		t.Error("EP issues must never be listed")
	}
}

func TestHoldMovesTaskToOnHold(t *testing.T) {
	a, fj := staleApp(t)
	h := a.routes()
	rec := post(t, h, "/stale/hold", url.Values{"key": {"ENG-319"}, "days": {"30"}}, here)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/stale?days=30" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(fj.transitions) != 1 || fj.transitions[0] != "ENG-319->On Hold" {
		t.Fatalf("transitions = %v", fj.transitions)
	}
	if body := get(t, h, "/stale?days=30").Body.String(); !strings.Contains(body, "Put ENG-319 on hold.") {
		t.Error("expected a confirmation")
	}
}

func TestHoldRefusesOtherIssues(t *testing.T) {
	a, fj := staleApp(t)
	for _, key := range []string{"EP-5", "XYZ-1"} {
		post(t, a.routes(), "/stale/hold", url.Values{"key": {key}}, here)
	}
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
