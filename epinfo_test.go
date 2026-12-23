package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestTasksLinksEPsToJiraAndOffersGrouping(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.roadmap = map[int]string{103: "Later", 82: "Now"}
	body := get(t, a.routes(), "/tasks").Body.String()
	for _, want := range []string{
		`href="https://example.atlassian.net/browse/EP-82"`,
		`data-ep="82"`,
		`data-groupby="roadmap"`,
		`data-fold="collapse"`,
		`data-none="status"`,
		`data-all="roadmap"`,
		`data-label="Now"`,
		`class="help"`,
		`id="theme"`,
		`/static/theme.js`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page should contain %q", want)
		}
	}
}

func TestEPInfoCardIsEscapedAndCached(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	rec := get(t, h, "/ep/82")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Made-up project",
		"Second &lt;line&gt;",
		`href="https://example.atlassian.net/browse/ENG-1"`,
		"2 of 4 done, 1 in progress",
		`width="75"`, // done + in progress
		"Open EP-82 in Jira",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("card should contain %q\n%s", want, body)
		}
	}
	get(t, h, "/ep/82")
	if fj.infoCalls != 1 {
		t.Errorf("second card should come from the cache, got %d Jira reads", fj.infoCalls)
	}
	if get(t, h, "/ep/abc").Code != http.StatusNotFound {
		t.Error("a bad EP number should be 404")
	}
}

func TestTasksHeadingsShowDeliveryProgress(t *testing.T) {
	a, fj, clk := testApp(t)
	h := a.routes()
	const bar = `title="Delivery: 2 of 4 tasks done, 1 in progress"`

	page := get(t, h, "/tasks").Body.String()
	if !strings.Contains(page, `data-epbar="82"`) || strings.Contains(page, bar) {
		t.Error("the first page should have a place for the bar, and no bar yet")
	}
	if len(fj.deliveryCalls) != 0 {
		t.Error("the page itself shouldn't wait for Jira to count tasks")
	}

	bars := get(t, h, "/tasks/progress?ep=82&ep=103&ep=x").Body.String()
	if strings.Count(bars, bar) != 2 || !strings.Contains(bars, `data-epbar="103"`) || !strings.Contains(bars, "2/4") {
		t.Errorf("bars = %s", bars)
	}
	get(t, h, "/tasks/progress?ep=82&ep=103")
	get(t, h, "/ep/82")
	if len(fj.deliveryCalls) != 1 || len(fj.deliveryCalls[0]) != 2 {
		t.Errorf("both EPs should be read once, together, got %v", fj.deliveryCalls)
	}
	if !strings.Contains(get(t, h, "/tasks").Body.String(), bar) {
		t.Error("the next page should show the known bar straight away")
	}

	clk.add(deliveryCacheFor)
	fj.deliveryErr = errors.New("no network")
	if !strings.Contains(get(t, h, "/tasks/progress?ep=82").Body.String(), bar) {
		t.Error("the last known bar should stay when Jira can't be read")
	}
	if len(fj.deliveryCalls) != 2 {
		t.Errorf("old progress should be read again, got %v", fj.deliveryCalls)
	}
}

func TestTasksGroupedByJiraSpace(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.issues[0].ProjectName, fj.issues[1].ProjectName = "Workshop", "Pumps & valves"
	fj.issues = append(fj.issues, jira.Issue{Key: "ENG-7", Summary: "Fit pump", Status: "To Do", ProjectKey: "ENG", ProjectName: "Workshop",
		ParentKey: "ENG-6", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true})
	h := a.routes()
	if body := get(t, h, "/tasks").Body.String(); strings.Contains(body, "data-space=") || !strings.Contains(body, `data-groupby="space"`) {
		t.Error("spaces should be offered, but not used until they're chosen")
	}
	req := httptest.NewRequest(http.MethodGet, here+"/tasks", nil)
	req.AddCookie(&http.Cookie{Name: groupCookie, Value: "space"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	inOrder(t, rec.Body.String(), "data-by-space",
		`id="ep-82-in-pmp"`, `data-space-name="Pumps &amp; valves"`, "Import models",
		`id="ep-82-in-eng"`, `data-space-name="Workshop"`, "Fit pump")
	if n := strings.Count(rec.Body.String(), `aria-label="Start PMP-2"`); n != 1 {
		t.Errorf("a task should be listed once, got %d", n)
	}
}

func TestTasksTabOpensOnMyWeek(t *testing.T) {
	a, _, _ := testApp(t)
	body := get(t, a.routes(), "/tasks/week").Body.String()
	inOrder(t, body, `<a href="/tasks/week" class="active">Tasks</a>`, "My week", "All my tasks", "Gone quiet")
}
