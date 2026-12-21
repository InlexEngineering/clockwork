package main

import (
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestTeamPage(t *testing.T) {
	a, fj, c := testApp(t)
	fj.team = []jira.Worklog{
		{Author: "Sam Example", Key: "ENG-1", Summary: "Docs", ProjectKey: "ENG", ParentKey: "ENG-9", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true, Started: c.t.Add(time.Hour), Duration: 3 * time.Hour},
		{Author: "Alex Example", Key: "WEB-2", Summary: "Fix form", ProjectKey: "WEB", Started: c.t.Add(2 * time.Hour), Duration: time.Hour},
	}
	h := a.routes()
	body := get(t, h, "/team").Body.String()
	for _, want := range []string{"Team, week of 21 December", "Sam Example", "<td class=\"tot\">4h</td>", "EP-82 Pump upgrade", "WEB (not under an epic)", "Fix form", ">Team</a>"} {
		if !strings.Contains(body, want) {
			t.Errorf("team page should contain %q", want)
		}
	}
	get(t, h, "/team")
	if fj.teamCalls != 1 {
		t.Errorf("the team report should be cached, read Jira %d times", fj.teamCalls)
	}
	get(t, h, "/team?fresh=1")
	if fj.teamCalls != 2 {
		t.Errorf("Refresh should re-read Jira")
	}
}
