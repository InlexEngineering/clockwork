package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func upload(t *testing.T, h http.Handler, csv string) {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	f, _ := m.CreateFormFile("file", "toggl.csv")
	f.Write([]byte(csv))
	m.Close()
	req := httptest.NewRequest(http.MethodPost, here+"/team/reports/toggl", &b)
	req.Host = "localhost:7420"
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Origin", here)
	req.Header.Set("Referer", here+"/team/reports?view=projects")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/team/reports?view=projects" {
		t.Fatalf("upload: %d to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestReportsPage(t *testing.T) {
	a, fj, c := testApp(t)
	fj.team = []jira.Worklog{
		{Author: "Sam Example", Key: "PMP-2", Summary: "Import models", ProjectKey: "PMP", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true, Started: c.t, Duration: 3 * time.Hour},
		{Author: "Alex Example", Key: "GEN-10", Summary: "Support: Production", ProjectKey: "GEN", Started: c.t, Duration: 2 * time.Hour},
		{Author: "Alex Example", Key: "GEN-4", Summary: "Leave", ProjectKey: "GEN", Started: c.t, Duration: 7 * time.Hour},
	}
	h := a.routes()
	contains := func(path string, want ...string) string {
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
		return body
	}
	contains("/team/reports?view=departments", "Production got the most support", "2 h", "<h1>2026</h1>")
	contains("/team/reports", "EP-82 Pump upgrade", "Sam Example", ">5 h", "project=ep-82")
	contains("/team/reports?view=projects&project=ep-82", "PMP-2", "Who worked on it")
	if fj.teamCalls != 1 {
		t.Errorf("the filters should reuse what was read, read Jira %d times", fj.teamCalls)
	}

	contains("/team/reports?period=week", "21 to 27 Dec 2026", "Mon 21", ">5 h", "at=2026-12-14", "weeks show Jira time only")
	if csv := get(t, h, "/team/reports.csv?period=week").Body.String(); !strings.Contains(csv, "Day,Person") || !strings.Contains(csv, "2026-12-21,Sam Example") {
		t.Errorf("week csv = %q", csv)
	}

	body := contains("/team/reports?view=activity&period=month&person=sam+example", "Each square is a day", "EP-82 Pump upgrade", `title="Monday 21 December: 3 h"`, "view=activity", `project=ep-82`)
	if strings.Contains(body, "HSEQ") || strings.Contains(body, "Support") {
		t.Error("activity should only be about EPs")
	}
	if csv := get(t, h, "/team/reports.csv?view=activity").Body.String(); !strings.Contains(csv, "EP-82") || strings.Contains(csv, "Support") {
		t.Errorf("activity csv = %q", csv)
	}

	upload(t, h, "Member,Project,Start date,Duration,Email\nSam Example,EP-82-Pumps,2026-03-02,4:00:00,sam@example.com\nSam Example,Sick Leave,2026-03-03,8:00:00,sam@example.com\nSam Example,Admin,2026-12-21,1:00:00,sam@example.com\n")
	contains("/team/reports?view=projects", "Added 4 h of Toggl time for 2026", "Left out 8 h of leave, and 1 h on days", "includes Toggl time up to 2 March", ">9 h")

	contains("/team/reports?view=activity", "Each square is a month", `title="March 2026: 4 h"`, "includes Toggl time")
	contains("/team/reports?view=activity&period=month&at=2026-03", "No time on EPs in March 2026", "Pick Year to see it")

	csv := get(t, h, "/team/reports.csv?view=projects&person=sam+example").Body.String()
	if !strings.Contains(csv, "2026-03,Sam Example,EP-82 Pumps,Tracked in Toggl,,4.00") || strings.Contains(csv, "Alex") || strings.Contains(csv, "Leave") {
		t.Errorf("csv = %q", csv)
	}

	contains("/team/reports", `value="1" checked`)
	post(t, h, "/team/reports/toggl/show", url.Values{}, here) // an unticked box sends nothing
	if body := contains("/team/reports", ">5 h", "which is hidden here", "Include Toggl time"); strings.Contains(body, `value="1" checked`) {
		t.Error("the Toggl box should be unticked")
	}
	if csv := get(t, h, "/team/reports.csv").Body.String(); strings.Contains(csv, "Tracked in Toggl") || !strings.Contains(csv, "Sam Example") {
		t.Errorf("csv without Toggl = %q", csv)
	}
	post(t, h, "/team/reports/toggl/show", url.Values{"show": {"1"}}, here)
	contains("/team/reports", ">9 h", "includes Toggl time")

	post(t, h, "/team/reports/toggl/remove", url.Values{"year": {"2026"}}, here)
	if len(fj.history) != 0 {
		t.Errorf("history left: %+v", fj.history)
	}
	upload(t, h, "a,b\n1,2\n")
	contains("/team/reports", "that isn&#39;t Toggl&#39;s Detailed report")
}

func TestTeamPageLeavesOutLeave(t *testing.T) {
	a, fj, c := testApp(t)
	fj.team = []jira.Worklog{{Author: "Alex Example", Key: "GEN-4", Summary: "Leave", ProjectKey: "GEN", Started: c.t, Duration: 7 * time.Hour}}
	if body := get(t, a.routes(), "/team").Body.String(); strings.Contains(body, "Alex Example") || strings.Contains(body, "7h") {
		t.Error("the team page shows leave")
	}
}

func TestHours(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0 h", time.Minute: "<0.1 h", 20 * time.Minute: "0.3 h", 90 * time.Minute: "1.5 h", 597 * time.Minute: "10 h", 9 * time.Hour: "9 h", 1433 * time.Hour: "1,433 h", 1234567 * time.Hour: "1,234,567 h"} {
		if got := hours(d); got != want {
			t.Errorf("hours(%v) = %q, want %q", d, got, want)
		}
	}
}
