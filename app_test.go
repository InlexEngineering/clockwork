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
	"github.com/InlexEngineering/clockwork/internal/timelog"
	"github.com/InlexEngineering/clockwork/internal/update"
)

type fakeJira struct {
	issues        []jira.Issue
	transitions   []string
	created       []string
	epics         map[int][]jira.Issue
	children      []jira.Issue
	byKey         []jira.Issue
	noTransition  bool
	roadmap       map[int]string
	infoCalls     int
	deliveryCalls [][]int // the EPs each read asked for
	deliveryErr   error
	worklogs      []string
	worklogErr    error
	worklogGone   bool // the worklog being changed isn't in Jira any more
	lastWorklogs  map[string]time.Time
	mine          []jira.MyWorklog // the user's worklogs in Jira
	mineErr       error            // set unless a test is about reading them back
	unsearched    []jira.MyWorklog // in Jira, but the search hasn't caught up
	mineCalls     int
	opened        int // times the Clockwork window was brought up
	quick         int // times quick entry was opened
	team          []jira.Worklog
	teamCalls     int
	history       map[int]jira.History
	teamOpenCalls int
	eps           []jira.Issue
	assigned      []string
	unassigned    []string
	assignErr     error
	plans         map[string][]jira.WeekPlan // by the week's Monday
	plansErr      error
	task          jira.Task
	taskEdits     []jira.TaskEdit
	comments      []string
	commentErr    error
	noSubtasks    bool // the space has no subtask type
	subtaskErr    error
}

func (f *fakeJira) Task(key string) (jira.Task, error) { return f.task, nil }
func (f *fakeJira) EditTask(key string, e jira.TaskEdit) error {
	f.taskEdits = append(f.taskEdits, e)
	return nil
}
func (f *fakeJira) SubtaskType(space string) (string, error) {
	if f.noSubtasks {
		return "", nil
	}
	return "7", nil
}
func (f *fakeJira) AddSubtask(key, summary string) error {
	if f.subtaskErr == nil {
		f.task.Subtasks = append(f.task.Subtasks, jira.Subtask{Key: fmt.Sprintf("PMP-%d", 11+len(f.task.Subtasks)), Summary: summary, Status: "To Do"})
	}
	return f.subtaskErr
}
func (f *fakeJira) SetSubtaskDone(task, key string, done bool) error {
	for i := range f.task.Subtasks {
		if s := &f.task.Subtasks[i]; s.Key == key && f.subtaskErr == nil {
			if s.Done, s.Status = done, "To Do"; done {
				s.Status = "Done"
			}
		}
	}
	return f.subtaskErr
}
func (f *fakeJira) Statuses(key string) ([]string, error) {
	return []string{"In Progress", "On Hold", "Done"}, nil
}
func (f *fakeJira) Assignees(key string) ([]jira.Person, error) {
	return []jira.Person{{ID: "id-me", Name: "Test User"}, {ID: "id-sam", Name: "Sam Example"}}, nil
}
func (f *fakeJira) Comments(key string) ([]jira.Comment, int, error) {
	return []jira.Comment{{Author: "Sam Example", At: time.Date(2026, 12, 20, 14, 5, 0, 0, time.Local), Body: "<p>Looks good</p>"}}, 12, nil
}
func (f *fakeJira) AddComment(key, text string) error {
	if f.commentErr == nil {
		f.comments = append(f.comments, key+": "+text)
	}
	return f.commentErr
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

func (f *fakeJira) EPs() ([]jira.Issue, error) { return f.eps, nil }
func (f *fakeJira) Unassign(key string) error {
	f.unassigned = append(f.unassigned, key)
	return nil
}

func (f *fakeJira) AssignToMe(key string) error {
	if f.assignErr == nil {
		f.assigned = append(f.assigned, key)
	}
	return f.assignErr
}
func (f *fakeJira) EPRoadmap() (map[int]string, error) { return f.roadmap, nil }
func (f *fakeJira) EPInfo(ep int) (jira.EPInfo, error) {
	f.infoCalls++
	return jira.EPInfo{Key: fmt.Sprintf("EP-%d", ep), Summary: "Made-up project", Status: "Inbox",
		Description: "First line\nSecond <line>"}, nil
}
func (f *fakeJira) Deliveries(eps []int) (map[int]jira.Delivery, error) {
	f.deliveryCalls = append(f.deliveryCalls, eps)
	if f.deliveryErr != nil {
		return nil, f.deliveryErr
	}
	p := jira.Progress{Done: 2, InProgress: 1, ToDo: 1}
	out := map[int]jira.Delivery{}
	for _, ep := range eps {
		out[ep] = jira.Delivery{Progress: p, Epics: []jira.DeliveryEpic{{Key: "ENG-1", Summary: "EP-82 Widget", Status: "In Progress", Progress: p}}}
	}
	return out, nil
}
func (f *fakeJira) Myself() (string, error)     { return "Test User", nil }
func (f *fakeJira) Me() (string, string, error) { return "id-me", "Test User", nil }
func (f *fakeJira) WeekPlans(week time.Time) ([]jira.WeekPlan, error) {
	return f.plans[week.Format("2006-01-02")], f.plansErr
}
func (f *fakeJira) SaveWeekPlan(week time.Time, p jira.WeekPlan) error {
	id := week.Format("2006-01-02")
	if f.plans == nil {
		f.plans = map[string][]jira.WeekPlan{}
	}
	kept := []jira.WeekPlan{p}
	for _, o := range f.plans[id] {
		if o.AccountID != p.AccountID {
			kept = append(kept, o)
		}
	}
	f.plans[id] = kept
	return nil
}
func (f *fakeJira) MyOpenWork() ([]jira.Issue, error) { return f.issues, nil }
func (f *fakeJira) TeamOpenWork() ([]jira.Issue, error) {
	f.teamOpenCalls++
	return append(append([]jira.Issue{}, f.issues...), f.children...), nil
}
func (f *fakeJira) URL(k string) string { return "https://example.atlassian.net/browse/" + k }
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

func (f *fakeJira) AddWorklog(key string, start time.Time, d time.Duration) (string, error) {
	if f.worklogErr != nil {
		return "", f.worklogErr
	}
	f.worklogs = append(f.worklogs, fmt.Sprintf("%s %s %s", key, start.Format("15:04"), formatDuration(d)))
	return fmt.Sprintf("w%d", len(f.worklogs)), nil
}
func (f *fakeJira) MyWorklogs(from, to time.Time) ([]jira.MyWorklog, error) {
	f.mineCalls++
	var out []jira.MyWorklog
	for _, w := range f.mine {
		if !w.Started.Before(from) && w.Started.Before(to) {
			out = append(out, w)
		}
	}
	return out, f.mineErr
}
func (f *fakeJira) WorklogsOn(key string) ([]jira.MyWorklog, error) {
	var out []jira.MyWorklog
	for _, w := range append(append([]jira.MyWorklog{}, f.mine...), f.unsearched...) {
		if w.Key == key {
			out = append(out, w)
		}
	}
	return out, f.mineErr
}
func (f *fakeJira) UpdateWorklog(key, id string, start time.Time, d time.Duration) error {
	f.worklogs = append(f.worklogs, fmt.Sprintf("update %s %s %s %s", key, id, start.Format("15:04"), formatDuration(d)))
	return nil
}
func (f *fakeJira) DeleteWorklog(key, id string) error {
	if f.worklogGone {
		return jira.ErrWorklogGone
	}
	f.worklogs = append(f.worklogs, fmt.Sprintf("delete %s %s", key, id))
	return nil
}
func (f *fakeJira) TeamWorklogs(from, to time.Time) ([]jira.Worklog, error) {
	f.teamCalls++
	return f.team, nil
}
func (f *fakeJira) History(year int) (*jira.History, error) {
	if h, ok := f.history[year]; ok {
		return &h, nil
	}
	return nil, nil
}
func (f *fakeJira) SaveHistory(h jira.History) error {
	if f.history == nil {
		f.history = map[int]jira.History{}
	}
	f.history[h.Year] = h
	return nil
}
func (f *fakeJira) DeleteHistory(year int) error {
	delete(f.history, year)
	return nil
}
func (f *fakeJira) MyLastWorklogs(since time.Time) (map[string]time.Time, error) {
	return f.lastWorklogs, nil
}

// clock is a settable time for tests.
type clock struct{ t time.Time }

func (c *clock) now() time.Time                { return c.t }
func (c *clock) add(d time.Duration) time.Time { c.t = c.t.Add(d); return c.t }

func testApp(t *testing.T) (*app, *fakeJira, *clock) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLOCKWORK_HOME", dir)
	if err := config.SaveJira(config.Jira{Site: "https://example.atlassian.net", Email: "a@b.c", APIToken: "x"}); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(7420, timelog.DefaultPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.store.Close() })
	fj := &fakeJira{mineErr: errors.New("not set up in this test"), issues: []jira.Issue{
		{Key: "ENG-319", Summary: "Document it", Status: "Inbox", ProjectKey: "ENG", ParentKey: "ENG-308", ParentSummary: "EP-103 Widget redesign", ParentIsEpic: true},
		{Key: "PMP-2", Summary: "Import models", Status: "In Progress", ProjectKey: "PMP", ParentKey: "PMP-1", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true},
	}}
	c := &clock{t: time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)}
	a.newJira = func(config.Jira) jiraAPI { return fj }
	a.now = c.now
	a.openPage = func(string) { fj.opened++ }
	a.showQuick = func() { fj.quick++ }
	a.hideQuick = func(bool) bool { return true }
	a.updates = nil
	return a, fj, c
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

const here = "http://localhost:7420"

func TestStartStopsRunningAndLogsIt(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	rec := post(t, h, "/start", url.Values{"key": {"ENG-319"}}, here)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code = %d", rec.Code)
	}
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 1h" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if strings.Join(fj.transitions, ",") != "ENG-319->In Progress" {
		t.Errorf("transitions = %v (PMP-2 is already In Progress)", fj.transitions)
	}
	run, _ := a.store.Running()
	if run == nil || run.Key != "ENG-319" || run.Summary != "Document it" {
		t.Fatalf("running = %+v", run)
	}
	body := get(t, h, "/").Body.String()
	for _, want := range []string{"Logged 1h on PMP-2. Started ENG-319.", "ENG-319 Document it", "Tracked today: <strong>1h</strong>"} {
		if !strings.Contains(body, want) {
			t.Errorf("page should contain %q", want)
		}
	}
}

func TestStartSameTaskDoesNothing(t *testing.T) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	if len(fj.worklogs) != 0 {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if es, _ := a.store.Entries(c.t.Add(-2*time.Hour), c.t); len(es) != 1 {
		t.Errorf("entries = %+v", es)
	}
}

func TestStopLogsWorklog(t *testing.T) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(95 * time.Minute)
	post(t, a.routes(), "/stop", nil, here)
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 1h 35m" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if run, _ := a.store.Running(); run != nil {
		t.Errorf("still running: %+v", run)
	}
}

func TestStopAfterSecondsLogsNothing(t *testing.T) {
	a, fj, c := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(20 * time.Second)
	post(t, a.routes(), "/stop", nil, here)
	if len(fj.worklogs) != 0 {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if !strings.Contains(get(t, a.routes(), "/").Body.String(), "less than a minute") {
		t.Error("should say why nothing was logged")
	}
}

func TestWorklogFailureIsRetried(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	fj.worklogErr = errors.New("could not reach Jira")
	post(t, h, "/stop", nil, here)
	body := get(t, h, "/").Body.String()
	if !strings.Contains(body, "will be tried again") || !strings.Contains(body, "1 entry isn't in Jira yet.") {
		t.Errorf("page should say the entry is waiting:\n%s", body)
	}
	fj.worklogErr = nil
	post(t, h, "/send", nil, here)
	if strings.Join(fj.worklogs, ",") != "PMP-2 09:00 1h" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
	if un, _ := a.store.Unsent(); len(un) != 0 {
		t.Errorf("unsent = %+v", un)
	}
}

func TestNewTaskCreatesAndStarts(t *testing.T) {
	a, fj, _ := testApp(t)
	post(t, a.routes(), "/new", url.Values{"epic": {"ENG-308"}, "summary": {"Write the guide"}}, here)
	if len(fj.created) != 1 || fj.created[0] != "ENG-308:Write the guide" {
		t.Errorf("created = %v", fj.created)
	}
	if run, _ := a.store.Running(); run == nil || run.Key != "ENG-999" || run.Summary != "Write the guide" {
		t.Errorf("running = %+v", run)
	}
}

func TestNewTaskRejectsUnknownEpic(t *testing.T) {
	a, fj, _ := testApp(t)
	post(t, a.routes(), "/new", url.Values{"epic": {"EP-1"}, "summary": {"x"}}, here)
	if len(fj.created) != 0 {
		t.Errorf("must not create under an epic that isn't on the page")
	}
}

func TestGuardBlocksCrossSitePosts(t *testing.T) {
	a, _, _ := testApp(t)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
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
	if run, _ := a.store.Running(); run == nil {
		t.Errorf("a cross-site post must not stop the timer")
	}
}

func TestTodayRedirectsToSetupWithoutJira(t *testing.T) {
	a, _, _ := testApp(t)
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
	a, _, _ := testApp(t)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/setup", nil)
	req.Host = "localhost:7420"
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Jira connection") || strings.Contains(rec.Body.String(), "Toggl") {
		t.Errorf("code = %d body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `value="x"`) {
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

func TestTasksShowsEPLabelAndStatusFilter(t *testing.T) {
	a, _, _ := testApp(t)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:7420/tasks", nil)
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

func TestTasksShowsRoadmapAndSortsByIt(t *testing.T) {
	a, fj, _ := testApp(t)
	fj.roadmap = map[int]string{103: "Later", 82: "Now"}
	body := get(t, a.routes(), "/tasks").Body.String()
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
	a, _, _ := testApp(t)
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
	post(t, h, "/update/check", nil, here)
	if body := get(t, h, "/setup").Body.String(); strings.Count(body, "is available") != 1 {
		t.Error("Settings should say once that an update is available")
	}
	post(t, h, "/update/check", nil, here)
	if body := get(t, h, "/").Body.String(); strings.Count(body, "is available") != 1 {
		t.Error("Today should say once that an update is available")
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
	a, _, _ := testApp(t)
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

func TestStandingTaskShowsAndDoesNotMove(t *testing.T) {
	a, fj, c := testApp(t)
	fj.issues = append(fj.issues, jira.Issue{Key: "GEN-2", Summary: "Meetings", Status: "To Do", ProjectKey: jira.GeneralProject, ParentKey: "GEN-1", ParentSummary: "General", ParentIsEpic: true})
	h := a.routes()
	body := get(t, h, "/tasks").Body.String()
	if !strings.Contains(body, "Meetings") || !strings.Contains(body, `class="status s-standing"`) {
		t.Fatalf("standing task should be listed")
	}
	post(t, h, "/start", url.Values{"key": {"GEN-2"}}, here)
	if len(fj.transitions) != 0 {
		t.Errorf("standing tasks must not change status: %v", fj.transitions)
	}
	c.add(30 * time.Minute)
	post(t, h, "/stop", nil, here)
	if strings.Join(fj.worklogs, ",") != "GEN-2 09:00 30m" {
		t.Errorf("worklogs = %v", fj.worklogs)
	}
}

func TestSettingsHasVersionUpdatesAndQuit(t *testing.T) {
	a, fj, c := testApp(t)
	h := a.routes()
	settings := get(t, h, "/setup").Body.String()
	for _, want := range []string{"Clockwork " + version, "All tracked time is in Jira.", "Check for updates", "Quit Clockwork", "Working hours", "Jira connection"} {
		if !strings.Contains(settings, want) {
			t.Errorf("Settings should contain %q", want)
		}
	}
	today := get(t, h, "/").Body.String()
	for _, gone := range []string{"Check for updates", "Quit Clockwork", "All tracked time is in Jira."} {
		if strings.Contains(today, gone) {
			t.Errorf("Today shouldn't contain %q any more", gone)
		}
	}

	// Checking for updates answers on Settings, once.
	if rec := post(t, h, "/update/check", nil, here); rec.Header().Get("Location") != "/setup" {
		t.Errorf("went to %q", rec.Header().Get("Location"))
	}
	if !strings.Contains(get(t, h, "/setup").Body.String(), "Update checks are turned off") {
		t.Error("Settings should show the answer")
	}
	if strings.Contains(get(t, h, "/").Body.String(), "Update checks are turned off") {
		t.Error("Today shouldn't repeat it")
	}

	// Time that isn't in Jira shows in both places.
	fj.worklogErr = errors.New("could not reach Jira")
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(time.Hour)
	post(t, h, "/stop", nil, here)
	for _, page := range []string{"/", "/setup"} {
		if !strings.Contains(get(t, h, page).Body.String(), "1 entry isn't in Jira yet.") {
			t.Errorf("%s should say an entry is waiting", page)
		}
	}
}

func TestRunningTimerShowsOnEveryTab(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	pages := []string{"/", "/calendar", "/review", "/tasks", "/tasks/quiet", "/team", "/setup"}
	for _, p := range pages {
		if strings.Contains(get(t, h, p).Body.String(), "timerbar") {
			t.Errorf("%s: no timer is running", p)
		}
	}
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(10 * time.Minute)
	for _, p := range pages {
		body := get(t, h, p).Body.String()
		if strings.Count(body, `class="timerbar"`) != 1 || !strings.Contains(body, "PMP-2 Import models") || strings.Count(body, `action="/stop"`) != 1 {
			t.Errorf("%s should show the running timer once", p)
		}
	}
}

func TestStopGoesBackToThePageItWasOn(t *testing.T) {
	a, _, c := testApp(t)
	h := a.routes()
	for referer, want := range map[string]string{
		here + "/team?week=2026-12-14": "/team?week=2026-12-14",
		here + "/calendar":             "/calendar",
		here + "/review/preview":       "/",
		"https://evil.example//x":      "/",
		"":                             "/",
	} {
		post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
		c.add(5 * time.Minute)
		req := httptest.NewRequest(http.MethodPost, here+"/stop", nil)
		req.Host = "localhost:7420"
		req.Header.Set("Origin", here)
		req.Header.Set("Referer", referer)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Location"); got != want {
			t.Errorf("from %q went to %q, want %q", referer, got, want)
		}
	}
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	c.add(5 * time.Minute)
	post(t, h, "/stop", nil, here)
	if !strings.Contains(get(t, h, "/team").Body.String(), "Logged 5m on PMP-2.") {
		t.Error("Team should say the time was logged")
	}
}
