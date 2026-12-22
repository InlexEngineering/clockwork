package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// secondPC is a fresh install at 5 pm, with time already in Jira from
// another computer: 9:00-10:30 on ENG-319 and 11:00-12:00 on PMP-2.
func secondPC(t *testing.T) (*app, *fakeJira, *clock, http.Handler) {
	a, fj, c := testApp(t)
	fj.mineErr = nil
	fj.mine = []jira.MyWorklog{
		{ID: "w100", Key: "ENG-319", Summary: "Document it", Started: c.t, Duration: 90 * time.Minute},
		{ID: "w101", Key: "PMP-2", Summary: "Import models", Started: c.t.Add(2 * time.Hour), Duration: time.Hour},
	}
	c.add(8 * time.Hour)
	return a, fj, c, a.routes()
}

func dayEntries(t *testing.T, a *app) string {
	t.Helper()
	day := startOfDay(a.now())
	es, err := a.store.Entries(day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Key+" "+e.Start.Format("15:04")+"-"+e.End.Format("15:04")+" "+e.WorklogID)
	}
	return strings.Join(out, ",")
}

const bothEntries = "ENG-319 09:00-10:30 w100,PMP-2 11:00-12:00 w101"

func TestTimeFromAnotherComputerShows(t *testing.T) {
	for _, path := range []string{"/", "/calendar", "/review", "/tasks/week"} {
		t.Run(path, func(t *testing.T) {
			a, fj, c, h := secondPC(t)
			body := get(t, h, path).Body.String()
			if path != "/tasks/week" && !strings.Contains(body, "Document it") {
				t.Error("the entry isn't on the page")
			}
			if got := dayEntries(t, a); got != bothEntries {
				t.Fatalf("entries = %s", got)
			}
			// Reading them again adds nothing, and nothing is logged twice.
			c.add(2 * syncEvery)
			get(t, h, path)
			post(t, h, "/send", nil, here)
			if got := dayEntries(t, a); got != bothEntries || len(fj.worklogs) != 0 {
				t.Errorf("entries = %s, sent = %v", got, fj.worklogs)
			}
		})
	}
}

func TestChangesFromAnotherComputerComeAcross(t *testing.T) {
	a, fj, c, h := secondPC(t)
	get(t, h, "/")
	fj.mine[0].Duration = 2 * time.Hour
	fj.mine = fj.mine[:1] // w101 deleted
	get(t, h, "/")        // too soon to ask Jira again
	if got := dayEntries(t, a); got != bothEntries {
		t.Fatalf("entries = %s", got)
	}
	c.add(syncEvery)
	get(t, h, "/")
	if got := dayEntries(t, a); got != "ENG-319 09:00-11:00 w100" {
		t.Errorf("entries = %s", got)
	}
}

func TestRefreshReadsTimeAgain(t *testing.T) {
	a, fj, _, h := secondPC(t)
	get(t, h, "/")
	fj.mine = fj.mine[:1]
	post(t, h, "/refresh", nil, here)
	get(t, h, "/")
	if got := dayEntries(t, a); got != "ENG-319 09:00-10:30 w100" {
		t.Errorf("entries = %s", got)
	}
}

func TestEntriesAreKeptUnlessJiraSaysTheyAreGone(t *testing.T) {
	a, fj, c, h := secondPC(t)
	get(t, h, "/")
	fj.unsearched, fj.mine = fj.mine, nil // the search hasn't caught up
	c.add(syncEvery)
	get(t, h, "/")
	if got := dayEntries(t, a); got != bothEntries {
		t.Errorf("search behind: entries = %s", got)
	}
	fj.unsearched, fj.mineErr = nil, http.ErrServerClosed // can't be read
	c.add(syncEvery)
	get(t, h, "/")
	if got := dayEntries(t, a); got != bothEntries {
		t.Errorf("Jira down: entries = %s", got)
	}
}

func TestJustLoggedTimeIsNotOverwritten(t *testing.T) {
	a, fj, c, h := secondPC(t)
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)
	calls := fj.mineCalls
	get(t, h, "/")
	if fj.mineCalls != calls {
		t.Error("read Jira straight after logging time")
	}
	if got := dayEntries(t, a); !strings.Contains(got, "PMP-2 17:00-18:00 w1") {
		t.Errorf("entries = %s", got)
	}
}

// Moving time deletes its worklog and logs a new one. If another computer
// moved it first, doing that again would count the time twice.
func TestMovingTimeAlreadyMovedElsewhereIsRefused(t *testing.T) {
	a, fj, _, _ := secondPC(t)
	h := a.routes()
	get(t, h, "/calendar")
	es, _ := a.store.Entries(startOfDay(a.now()), a.now())
	fj.worklogGone = true
	post(t, h, "/calendar/edit", url.Values{"day": {a.now().Format("2006-01-02")}, "id": {id(es[0].ID)},
		"task": {"PMP-2"}, "start": {"09:00"}, "end": {"10:30"}}, here)
	if len(fj.worklogs) != 0 {
		t.Errorf("logged again: %v", fj.worklogs)
	}
	if got := dayEntries(t, a); got != bothEntries {
		t.Errorf("entries = %s", got)
	}
	if !strings.Contains(a.flash.Text, "another computer") {
		t.Errorf("flash = %q", a.flash.Text)
	}
}
