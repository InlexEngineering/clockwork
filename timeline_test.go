package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestTimelinePage(t *testing.T) {
	a, fj, c := testApp(t)
	month := func(y int, m time.Month) jira.Span {
		from := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
		return jira.Span{From: from, To: from.AddDate(0, 1, -1)}
	}
	fj.dates = []jira.EPDates{
		{N: 82, Summary: "Pump <upgrade>", Roadmap: "Now", Start: month(2026, 8), Target: month(2026, 10)},
		{N: 103, Summary: "Widget redesign", Roadmap: "Now"},
		{N: 90, Summary: "Old valve", Roadmap: "Later", Start: month(2027, 1), Target: month(2027, 3)},
	}
	h := a.routes()
	page := func(path string, want, not []string) {
		t.Helper()
		body := get(t, h, path).Body.String()
		if !strings.Contains(body, "</html>") {
			t.Errorf("%s: the page is cut short", path)
		}
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Errorf("%s should contain %q", path, s)
			}
		}
		for _, s := range not {
			if strings.Contains(body, s) {
				t.Errorf("%s shouldn't contain %q", path, s)
			}
		}
	}
	page("/team/timeline",
		[]string{"Jul 2026 – Jun 2027", "Pump &lt;upgrade&gt;", "1 past target", "Start Aug 2026 · Target Oct 2026 · Target has passed", "No dates in Jira", `show=now%2Clater`, `data-epbar="82"`},
		[]string{"Old valve"})
	page("/team/timeline?months=24&show=later&at=2026-01", []string{"Jan 2026 – Dec 2027", "Old valve", `href="/team/timeline?months=24&amp;show=later">Today`}, []string{"Pump"})
	page("/team/timeline?show=", []string{"Pick a roadmap column"}, []string{"Pump"})
	if fj.dateCalls != 1 {
		t.Errorf("moving and filtering should reuse what was read, read Jira %d times", fj.dateCalls)
	}

	// When Jira can't be read, what was known stays on screen.
	fj.datesErr = errors.New("Jira is down")
	c.t = c.t.Add(timelineCacheFor)
	page("/team/timeline", []string{"Jira is down", "Pump"}, nil)
}
