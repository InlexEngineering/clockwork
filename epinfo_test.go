package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestTodayLinksEPsToJiraAndOffersGrouping(t *testing.T) {
	a, fj, _ := testApp(t, baseSnap())
	fj.roadmap = map[int]string{103: "Later", 82: "Now"}
	body := get(t, a.routes(), "/").Body.String()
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
	a, fj, _ := testApp(t, baseSnap())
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
