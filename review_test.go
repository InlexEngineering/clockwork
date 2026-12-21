package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

func reviewSnap() *toggldesktop.Snapshot {
	now := time.Now()
	day := startOfDay(now)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Minute) }
	return &toggldesktop.Snapshot{
		WorkspaceID: 1000001, APIToken: "tok",
		Entries: []toggldesktop.Entry{
			{ServerID: 11, Description: "", ProjectName: "EP-103-Widget redesign", Start: at(1), Duration: time.Hour},
			{ServerID: 12, Description: "PMP-2", ProjectName: "EP-82 Pump upgrade", Start: at(2), Duration: 30 * time.Minute},
			{ServerID: 13, Description: "Standup", ProjectName: "General Meetings", Start: at(3), Duration: 15 * time.Minute},
		},
	}
}

func reviewApp(t *testing.T) (*app, *fakeJira, *fakeToggl) {
	a, fj, ft := testApp(t, reviewSnap())
	fj.epics = map[int][]jira.Issue{103: {{Key: "ENG-308", Summary: "EP-103 Widget redesign", ProjectKey: "ENG", IsEpic: true}}}
	fj.children = []jira.Issue{
		{Key: "ENG-319", Summary: "Document it", Status: "Inbox", ProjectKey: "ENG", ParentKey: "ENG-308", Assignee: "Test User"},
		{Key: "ENG-318", Summary: "Update drawings", Status: "In Progress", ProjectKey: "ENG", ParentKey: "ENG-308", Assignee: "Test User"},
	}
	fj.byKey = []jira.Issue{{Key: "PMP-2", Summary: "Import models", Status: "In Progress", ProjectKey: "PMP"}}
	return a, fj, ft
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420"+path, nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestReviewPage(t *testing.T) {
	a, _, ft := reviewApp(t)
	rec := get(t, a.routes(), "/review")
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("code %d: %s", rec.Code, body)
	}
	for _, want := range []string{
		"EP-103-Widget redesign",
		`<option value="ENG-318" selected>ENG-318 · Update drawings (In Progress, you)</option>`, // suggested: my only In Progress task
		"✓ Already tagged",
		"Import models",
		"General Meetings",
		`name="epic:ep-103" value="ENG-308"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("review page should contain %q", want)
		}
	}
	if ft.calls != 0 {
		t.Errorf("loading the review must not call Toggl, made %d calls", ft.calls)
	}
}

func TestReviewPreviewThenApply(t *testing.T) {
	a, fj, ft := reviewApp(t)
	h := a.routes()
	form := url.Values{
		"day":              {time.Now().Format("2006-01-02")},
		"task:ep-103":      {"new"},
		"title:ep-103":     {"Write the guide"},
		"epic:ep-103":      {"ENG-308"},
		"status:ep-103":    {"In Progress"},
		"status:key-pmp-2": {"Done"},
	}
	rec := post(t, h, "/review/preview", form, "http://localhost:7420")
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("preview code %d: %s", rec.Code, body)
	}
	for _, want := range []string{`Write the guide"</strong> under ENG-308`, "to <strong>Done</strong>", "Tag 1 Toggl entry (1h) as <code>[new key] Write the guide</code>", "Apply 4 changes"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview should contain %q\n%s", want, body)
		}
	}
	if len(fj.created)+len(fj.transitions)+int(ft.calls) != 0 {
		t.Fatalf("preview must not change anything")
	}

	rec = post(t, h, "/review/apply", form, "http://localhost:7420")
	body = rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("apply code %d: %s", rec.Code, body)
	}
	if len(fj.created) != 1 || fj.created[0] != "ENG-308:Write the guide" {
		t.Errorf("created = %v", fj.created)
	}
	if strings.Join(fj.transitions, ",") != "ENG-999->In Progress,PMP-2->Done" {
		t.Errorf("transitions = %v", fj.transitions)
	}
	if ids := ft.tagged["ENG-999 Write the guide"]; len(ids) != 1 || ids[0] != 11 {
		t.Errorf("tagged = %v", ft.tagged)
	}
	if !strings.Contains(body, "All done") || !strings.Contains(body, "Created ENG-999") {
		t.Errorf("result page:\n%s", body)
	}
}

func TestReviewApplyFailedCreateSkipsTagging(t *testing.T) {
	a, fj, ft := reviewApp(t)
	fj.epics[103][0].ProjectKey = "EP" // CreateTask would refuse; plan refuses first
	form := url.Values{"day": {time.Now().Format("2006-01-02")}, "task:ep-103": {"new"}, "title:ep-103": {"X"}, "epic:ep-103": {"ENG-308"}}
	rec := post(t, a.routes(), "/review/apply", form, "http://localhost:7420")
	if rec.Code != http.StatusConflict {
		t.Errorf("code = %d", rec.Code)
	}
	if len(fj.created) != 0 || ft.calls != 0 {
		t.Errorf("nothing should change: created=%v toggl calls=%d", fj.created, ft.calls)
	}
}

func TestReviewPreviewNeedsAnAnswer(t *testing.T) {
	a, _, _ := reviewApp(t)
	rec := post(t, a.routes(), "/review/preview", url.Values{"day": {time.Now().Format("2006-01-02")}, "task:ep-103": {""}}, "http://localhost:7420")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Nothing to change yet") {
		t.Errorf("code = %d", rec.Code)
	}
}

func TestReviewChangeAnswersKeepsChoices(t *testing.T) {
	a, _, _ := reviewApp(t)
	form := url.Values{"day": {time.Now().Format("2006-01-02")}, "task:ep-103": {"ENG-319"}, "status:ep-103": {"On Hold"}, "edit": {"1"}}
	body := post(t, a.routes(), "/review/preview", form, "http://localhost:7420").Body.String()
	if !strings.Contains(body, `<option value="ENG-319" selected>`) || !strings.Contains(body, "<option selected>On Hold</option>") {
		t.Errorf("answers should be kept when going back from the preview")
	}
}

func TestReviewShowsWeekChart(t *testing.T) {
	a, _, _ := reviewApp(t)
	body := get(t, a.routes(), "/review").Body.String()
	for _, want := range []string{`class="week"`, "Week of ", "Tagged with a task", "at a glance", `class="s-untagged"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}
