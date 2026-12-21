package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/togglapi"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
	"github.com/InlexEngineering/clockwork/internal/update"
)

type fakeJira struct {
	issues       []jira.Issue
	transitions  []string
	created      []string
	epics        map[int][]jira.Issue
	children     []jira.Issue
	byKey        []jira.Issue
	noTransition bool
	roadmap      map[int]string
	infoCalls    int
}

func (f *fakeJira) IssuesByKey(keys []string) ([]jira.Issue, error) { return f.byKey, nil }
func (f *fakeJira) EpicsForEP(ep int) ([]jira.Issue, error)         { return f.epics[ep], nil }
func (f *fakeJira) OpenChildren(epicKeys []string) ([]jira.Issue, error) {
	var out []jira.Issue
	for _, c := range f.children {
		for _, k := range epicKeys {
			if c.ParentKey == k {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (f *fakeJira) EPRoadmap() (map[int]string, error) { return f.roadmap, nil }
func (f *fakeJira) EPInfo(ep int) (jira.EPInfo, error) {
	f.infoCalls++
	return jira.EPInfo{Key: fmt.Sprintf("EP-%d", ep), Summary: "Made-up project", Status: "Inbox",
		Description: "First line\nSecond <line>",
		Epics:       []jira.DeliveryEpic{{Key: "ENG-1", Summary: "EP-82 Widget", Status: "In Progress", Done: 2, InProgress: 1, ToDo: 1}},
		Done:        2, InProgress: 1, ToDo: 1}, nil
}
func (f *fakeJira) Myself() (string, error)           { return "Test User", nil }
func (f *fakeJira) MyOpenWork() ([]jira.Issue, error) { return f.issues, nil }
func (f *fakeJira) URL(k string) string               { return "https://example.atlassian.net/browse/" + k }
func (f *fakeJira) CreateTask(e jira.Issue, s string) (string, error) {
	f.created = append(f.created, e.Key+":"+s)
	return "ENG-999", nil
}
func (f *fakeJira) TransitionTo(key, project, status string) (bool, error) {
	if f.noTransition {
		return false, nil
	}
	f.transitions = append(f.transitions, key+"->"+status)
	return true, nil
}

type fakeToggl struct {
	calls   int64
	started []string
	stopped []int64
	project []int64
	tagged  map[string][]int64
}

func (f *fakeToggl) SetDescription(wid int64, ids []int64, desc string) (map[int64]string, error) {
	f.calls++
	if f.tagged == nil {
		f.tagged = map[string][]int64{}
	}
	f.tagged[desc] = append(f.tagged[desc], ids...)
	return map[int64]string{}, nil
}

func (f *fakeToggl) Start(wid, pid int64, desc string, now time.Time) (*togglapi.TimeEntry, error) {
	f.calls++
	f.started = append(f.started, desc)
	f.project = append(f.project, pid)
	return &togglapi.TimeEntry{ID: 777, Description: desc}, nil
}
func (f *fakeToggl) Stop(wid, id int64) error {
	f.calls++
	f.stopped = append(f.stopped, id)
	return nil
}
func (f *fakeToggl) Current() (*togglapi.TimeEntry, error) {
	f.calls++
	return nil, errors.New("should not be needed")
}
func (f *fakeToggl) Calls() int64 { return f.calls }

func testApp(t *testing.T, snap *toggldesktop.Snapshot) (*app, *fakeJira, *fakeToggl) {
	t.Helper()
	t.Setenv("CLOCKWORK_HOME", t.TempDir())
	if err := config.SaveJira(config.Jira{Site: "https://example.atlassian.net", Email: "a@b.c", APIToken: "x"}); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(7420)
	if err != nil {
		t.Fatal(err)
	}
	fj := &fakeJira{issues: []jira.Issue{
		{Key: "ENG-319", Summary: "Document it", Status: "Inbox", ProjectKey: "ENG", ParentKey: "ENG-308", ParentSummary: "EP-103 Widget redesign", ParentIsEpic: true},
		{Key: "PMP-2", Summary: "Import models", Status: "In Progress", ProjectKey: "PMP", ParentKey: "PMP-1", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true},
	}}
	ft := &fakeToggl{}
	a.newJira = func(config.Jira) jiraAPI { return fj }
	a.newToggl = func(string) togglAPI { return ft }
	a.readDB = func(since, now time.Time) (*toggldesktop.Snapshot, error) {
		s := *snap
		s.ReadAt = now
		return &s, nil
	}
	return a, fj, ft
}

func post(t *testing.T, h http.Handler, path string, form url.Values, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://localhost:7420"+path, strings.NewReader(form.Encode()))
	req.Host = "localhost:7420"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func baseSnap() *toggldesktop.Snapshot {
	return &toggldesktop.Snapshot{
		WorkspaceID: 1000001, APIToken: "tok",
		Projects: []toggldesktop.Project{{ServerID: 2000001, Name: "EP-103-Widget redesign", Active: true}},
		Running:  &toggldesktop.Entry{ServerID: 55, Description: "PMP-2 Import models", Start: time.Now().Add(-time.Hour), Running: true},
	}
}

func TestStartStopsRunningAndStartsOnEPProject(t *testing.T) {
	a, fj, ft := testApp(t, baseSnap())
	h := a.routes()
	rec := post(t, h, "/start", url.Values{"key": {"ENG-319"}}, "http://localhost:7420")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code = %d", rec.Code)
	}
	if len(ft.stopped) != 1 || ft.stopped[0] != 55 {
		t.Errorf("should stop running entry 55 first, stopped = %v", ft.stopped)
	}
	if len(ft.started) != 1 || ft.started[0] != "ENG-319 Document it" || ft.project[0] != 2000001 {
		t.Errorf("started = %v projects = %v", ft.started, ft.project)
	}
	if len(fj.transitions) != 1 || fj.transitions[0] != "ENG-319->In Progress" {
		t.Errorf("transitions = %v", fj.transitions)
	}
	if ft.calls != 2 {
		t.Errorf("Toggl API calls = %d, want 2", ft.calls)
	}

	// The page shows the new timer straight away, before Toggl Desktop syncs.
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/", nil)
	req.Host = "localhost:7420"
	page := httptest.NewRecorder()
	h.ServeHTTP(page, req)
	body := page.Body.String()
	if !strings.Contains(body, "syncing with Toggl Desktop") || !strings.Contains(body, "ENG-319 Document it") {
		t.Errorf("page should show the pending timer:\n%s", body)
	}
	if !strings.Contains(body, "Started ENG-319 on EP-103-Widget redesign") {
		t.Errorf("page should show the flash message")
	}
}

func TestStartSameTaskDoesNothing(t *testing.T) {
	a, _, ft := testApp(t, baseSnap())
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, "http://localhost:7420")
	if ft.calls != 0 {
		t.Errorf("no API calls expected, got %d", ft.calls)
	}
}

func TestStartWithoutProjectStillStarts(t *testing.T) {
	snap := baseSnap()
	snap.Running = nil
	a, fj, ft := testApp(t, snap)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, "http://localhost:7420")
	if len(ft.started) != 1 || ft.project[0] != 0 {
		t.Errorf("started = %v projects = %v", ft.started, ft.project)
	}
	if len(fj.transitions) != 0 {
		t.Errorf("already In Progress, no transition expected: %v", fj.transitions)
	}
}

func TestStop(t *testing.T) {
	a, _, ft := testApp(t, baseSnap())
	post(t, a.routes(), "/stop", nil, "http://localhost:7420")
	if len(ft.stopped) != 1 || ft.stopped[0] != 55 {
		t.Errorf("stopped = %v", ft.stopped)
	}
}

func TestNewTaskCreatesAndStarts(t *testing.T) {
	snap := baseSnap()
	snap.Running = nil
	a, fj, ft := testApp(t, snap)
	post(t, a.routes(), "/new", url.Values{"epic": {"ENG-308"}, "summary": {"Write the guide"}}, "http://localhost:7420")
	if len(fj.created) != 1 || fj.created[0] != "ENG-308:Write the guide" {
		t.Errorf("created = %v", fj.created)
	}
	if len(ft.started) != 1 || ft.started[0] != "ENG-999 Write the guide" {
		t.Errorf("started = %v", ft.started)
	}
}

func TestNewTaskRejectsUnknownEpic(t *testing.T) {
	a, fj, _ := testApp(t, baseSnap())
	post(t, a.routes(), "/new", url.Values{"epic": {"EP-1"}, "summary": {"x"}}, "http://localhost:7420")
	if len(fj.created) != 0 {
		t.Errorf("must not create under an epic that isn't on the page")
	}
}

func TestGuardBlocksCrossSitePosts(t *testing.T) {
	a, _, ft := testApp(t, baseSnap())
	h := a.routes()
	for _, origin := range []string{"https://evil.example", ""} {
		rec := post(t, h, "/stop", nil, origin)
		if rec.Code != http.StatusForbidden {
			t.Errorf("origin %q: code = %d, want 403", origin, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "http://evil.example/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign Host: code = %d, want 403", rec.Code)
	}
	if ft.calls != 0 {
		t.Errorf("no Toggl calls expected")
	}
}

func TestTodayRedirectsToSetupWithoutJira(t *testing.T) {
	a, _, _ := testApp(t, baseSnap())
	t.Setenv("CLOCKWORK_HOME", t.TempDir()) // no credentials here
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/", nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/setup" {
		t.Errorf("code = %d location = %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestSetupPageRenders(t *testing.T) {
	a, _, _ := testApp(t, baseSnap())
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/setup", nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Found Toggl Desktop") {
		t.Errorf("code = %d body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tok") && strings.Contains(rec.Body.String(), `value="x"`) {
		t.Errorf("tokens must never be rendered")
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{0: "", 30 * time.Second: "<1m", 5 * time.Minute: "5m", time.Hour: "1h", 95 * time.Minute: "1h 35m"}
	for d, want := range cases {
		if got := formatDuration(d); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestTodayShowsEPLabelAndStatusFilter(t *testing.T) {
	a, _, _ := testApp(t, baseSnap())
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/", nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{
		"under EP-103</span>",
		`data-status="in-progress" aria-pressed="true">In Progress</button>`,
		`data-status="inbox" aria-pressed="true">Inbox</button>`,
		`data-status="inbox" data-text="eng-319 document it"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page should contain %q", want)
		}
	}
	if strings.Index(body, ">In Progress</button>") > strings.Index(body, ">Inbox</button>") {
		t.Errorf("In Progress chip should come before Inbox")
	}
}

func TestTodayShowsRoadmapAndSortsByIt(t *testing.T) {
	a, fj, _ := testApp(t, baseSnap())
	fj.roadmap = map[int]string{103: "Later", 82: "Now"}
	body := get(t, a.routes(), "/").Body.String()
	now, later := strings.Index(body, `id="ep-82"`), strings.Index(body, `id="ep-103"`)
	if now < 0 || later < 0 || now > later {
		t.Fatalf("EP-82 (Now) should come before EP-103 (Later): %d, %d", now, later)
	}
	for _, want := range []string{`class="roadmap r-now"`, `data-roadmap="later"`, `id="roadmapfilters"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
}

type fakeUpdater struct {
	rel        *update.Release
	downloaded bool
}

func (f *fakeUpdater) Latest() (*update.Release, error) { return f.rel, nil }
func (f *fakeUpdater) Download(r *update.Release, dir string) (string, error) {
	f.downloaded = true
	return dir + "/clockwork-new.exe", nil
}

func TestUpdateBannerAndInstall(t *testing.T) {
	a, _, _ := testApp(t, baseSnap())
	fu := &fakeUpdater{rel: &update.Release{Tag: "v9.0.0"}}
	a.updates = fu
	var launched string
	a.launch = func(p string) error { launched = p; return nil }
	h := a.routes()

	if strings.Contains(get(t, h, "/").Body.String(), "Update now") {
		t.Fatal("no banner before a check")
	}
	old := version
	version = "v0.1.0"
	defer func() { version = old }()
	a.checkForUpdate()
	if !strings.Contains(get(t, h, "/").Body.String(), "Clockwork v9.0.0 is available.") {
		t.Fatal("expected the update banner")
	}
	rec := post(t, h, "/update", url.Values{}, "http://localhost:7420")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Updating to v9.0.0") {
		t.Fatalf("got %d", rec.Code)
	}
	if !fu.downloaded || !strings.HasSuffix(launched, "clockwork-new.exe") {
		t.Fatalf("downloaded=%v launched=%q", fu.downloaded, launched)
	}
}

func TestNoUpdateWhenLatestIsNotNewer(t *testing.T) {
	a, _, _ := testApp(t, baseSnap())
	a.updates = &fakeUpdater{rel: &update.Release{Tag: "v0.0.1"}}
	a.launch = func(string) error { t.Fatal("must not launch"); return nil }
	old := version
	version = "v0.1.0"
	defer func() { version = old }()
	a.checkForUpdate()
	rec := post(t, a.routes(), "/update", url.Values{}, "http://localhost:7420")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("got %d", rec.Code)
	}
}
