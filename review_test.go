package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// reviewApp has two entries today: ENG-319 9:00-10:30 (in Jira) and PMP-2
// 11:00-12:00 (not sent yet), and it is now 5 pm.
func reviewApp(t *testing.T) (*app, *fakeJira, int64, int64) {
	a, fj, c := testApp(t)
	day := time.Date(c.t.Year(), c.t.Month(), c.t.Day(), 0, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	e1, _ := a.store.Add("ENG-319", "Document it", at(9, 0), at(10, 30))
	a.store.MarkSent(e1.ID, "w100")
	e2, _ := a.store.Add("PMP-2", "Import models", at(11, 0), at(12, 0))
	c.t = at(17, 0)
	fj.byKey = []jira.Issue{
		{Key: "ENG-319", Summary: "Document it", Status: "In Progress", ProjectKey: "ENG"},
		{Key: "PMP-2", Summary: "Import models", Status: "To Do", ProjectKey: "PMP"},
	}
	return a, fj, e1.ID, e2.ID
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420"+path, nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func id(n int64) string { return fmt.Sprint(n) }

func TestReviewPage(t *testing.T) {
	a, fj, e1, e2 := reviewApp(t)
	rec := get(t, a.routes(), "/review")
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("code %d: %s", rec.Code, body)
	}
	for _, want := range []string{
		`name="start:` + id(e1) + `" value="09:00"`,
		`name="end:` + id(e1) + `" value="10:30"`,
		`name="task:` + id(e2) + `" value="PMP-2"`,
		"✓ In Jira",
		"Waiting to send",
		`name="status:PMP-2"`,
		"Add time you didn't track",
		`<option value="ENG-319" data-title="Document it" data-status="`,
		"Tracked <strong>2h 30m</strong>",
		`class="week"`, "In Jira", "Not in Jira yet",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("review page should contain %q", want)
		}
	}
	if len(fj.worklogs)+len(fj.transitions) != 0 {
		t.Errorf("loading the review must not change anything")
	}
}

func TestReviewPreviewThenApply(t *testing.T) {
	a, fj, e1, e2 := reviewApp(t)
	h := a.routes()
	form := url.Values{
		"day":             {"2026-12-21"},
		"start:" + id(e1): {"09:15"}, "end:" + id(e1): {"10:30"}, "task:" + id(e1): {"ENG-319"},
		"start:" + id(e2): {"11:00"}, "end:" + id(e2): {"12:00"}, "task:" + id(e2): {"ENG-319"},
		"status:PMP-2": {"Done"},
		"add_task":     {"PMP-2"}, "add_from": {"13:00"}, "add_to": {"13:45"},
	}
	rec := post(t, h, "/review/preview", form, here)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("preview code %d: %s", rec.Code, body)
	}
	for _, want := range []string{"to <strong>09:15–10:30</strong> (1h 15m)", "Move the 11:00 entry from PMP-2 to", "Add <strong>13:00–13:45</strong> (45m)", "to <strong>Done</strong>", "Apply 4 changes"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview should contain %q\n%s", want, body)
		}
	}
	if len(fj.worklogs)+len(fj.transitions) != 0 {
		t.Fatalf("preview must not change anything")
	}

	rec = post(t, h, "/review/apply", form, here)
	body = rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("apply code %d: %s", rec.Code, body)
	}
	got := strings.Join(fj.worklogs, ",")
	want := "update ENG-319 w100 09:15 1h 15m,ENG-319 11:00 1h,PMP-2 13:00 45m"
	if got != want {
		t.Errorf("worklogs = %s\nwant      %s", got, want)
	}
	if strings.Join(fj.transitions, ",") != "PMP-2->Done" {
		t.Errorf("transitions = %v", fj.transitions)
	}
	if !strings.Contains(body, "All done") || !strings.Contains(body, "Logged 2 entries in Jira") {
		t.Errorf("result page:\n%s", body)
	}
	moved, _ := a.store.Get(e2)
	if moved.Key != "ENG-319" || moved.WorklogID == "" {
		t.Errorf("moved entry = %+v", moved)
	}
}

func TestReviewDeleteRemovesWorklog(t *testing.T) {
	a, fj, e1, _ := reviewApp(t)
	form := url.Values{"day": {"2026-12-21"}, "del:" + id(e1): {"1"}}
	if rec := post(t, a.routes(), "/review/apply", form, here); rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	if strings.Join(fj.worklogs, ",") != "delete ENG-319 w100" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if _, err := a.store.Get(e1); err == nil {
		t.Error("entry should be gone")
	}
}

func TestReviewMovingASentEntryReplacesItsWorklog(t *testing.T) {
	a, fj, e1, _ := reviewApp(t)
	form := url.Values{"day": {"2026-12-21"}, "start:" + id(e1): {"09:00"}, "end:" + id(e1): {"10:30"}, "task:" + id(e1): {"PMP-2"}}
	post(t, a.routes(), "/review/apply", form, here)
	if strings.Join(fj.worklogs, ",") != "delete ENG-319 w100,PMP-2 09:00 1h 30m,PMP-2 11:00 1h" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
}

func TestReviewPreviewNeedsAChange(t *testing.T) {
	a, _, _, _ := reviewApp(t)
	rec := post(t, a.routes(), "/review/preview", url.Values{"day": {"2026-12-21"}}, here)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Nothing to change yet") {
		t.Errorf("code = %d", rec.Code)
	}
}

func TestReviewProblemKeepsAnswers(t *testing.T) {
	a, _, e1, _ := reviewApp(t)
	form := url.Values{"day": {"2026-12-21"}, "start:" + id(e1): {"11:00"}, "end:" + id(e1): {"10:30"}, "status:PMP-2": {"On Hold"}}
	rec := post(t, a.routes(), "/review/preview", form, here)
	body := rec.Body.String()
	if rec.Code != http.StatusBadRequest || !strings.Contains(body, "at least a minute after it starts") {
		t.Fatalf("code = %d\n%s", rec.Code, body)
	}
	if !strings.Contains(body, `name="start:`+id(e1)+`" value="11:00"`) || !strings.Contains(body, "<option selected>On Hold</option>") {
		t.Errorf("answers should be kept")
	}
}
