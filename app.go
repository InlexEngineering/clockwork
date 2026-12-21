package main

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/review"
	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/togglapi"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
	"github.com/InlexEngineering/clockwork/internal/update"
)

//go:embed web
var webFS embed.FS

// jiraCacheFor is how long Jira results are reused between page loads.
// Jira has no tight quota, but this keeps the page snappy.
const jiraCacheFor = 30 * time.Second

// pendingFor is how long Clockwork trusts its own record of a timer it just
// started or stopped, while Toggl Desktop catches up with the change.
const pendingFor = 2 * time.Minute

type app struct {
	port     int
	tmpl     *template.Template
	shutdown func()

	updates       updater // nil when update checks are off
	launch        func(path string) error
	available     *update.Release // a newer release, once found
	updateErr     string
	updateChecked time.Time
	now           func() time.Time

	// newJira and newToggl build API clients; tests replace them.
	newJira  func(config.Jira) jiraAPI
	newToggl func(token string) togglAPI
	readDB   func(since, now time.Time) (*toggldesktop.Snapshot, error)

	mu         sync.Mutex
	issues     []jira.Issue
	issuesAt   time.Time
	roadmap    map[int]string // EP number -> roadmap column, nil until loaded
	roadmapAt  time.Time
	epInfo     map[int]epInfoEntry // hover cards, by EP number
	toggl      togglAPI
	togglToken string
	flash      flash
	started    *togglapi.TimeEntry // last timer Clockwork started
	startedAt  time.Time
	stoppedID  int64 // last timer Clockwork stopped
	stoppedAt  time.Time
	apiCalls   int64  // Toggl API calls by clients that were replaced
	me         string // the user's Jira display name, once known
}

type jiraAPI interface {
	Myself() (string, error)
	MyOpenWork() ([]jira.Issue, error)
	CreateTask(epic jira.Issue, summary string) (string, error)
	TransitionTo(key, projectKey, status string) (bool, error)
	IssuesByKey(keys []string) ([]jira.Issue, error)
	EpicsForEP(ep int) ([]jira.Issue, error)
	OpenChildren(epicKeys []string) ([]jira.Issue, error)
	EPRoadmap() (map[int]string, error)
	EPInfo(ep int) (jira.EPInfo, error)
	URL(key string) string
}

type togglAPI interface {
	Start(workspaceID, projectID int64, description string, now time.Time) (*togglapi.TimeEntry, error)
	Stop(workspaceID, entryID int64) error
	Current() (*togglapi.TimeEntry, error)
	SetDescription(workspaceID int64, ids []int64, description string) (map[int64]string, error)
	Calls() int64
}

type flash struct {
	Kind string // "ok" or "error"
	Text string
}

func newApp(port int) (*app, error) {
	t, err := template.New("").Funcs(template.FuncMap{
		"dur":     formatDuration,
		"lower":   strings.ToLower,
		"slug":    func(s string) string { return strings.ReplaceAll(strings.ToLower(s), " ", "-") },
		"unixms":  func(t time.Time) int64 { return t.UnixMilli() },
		"newkey":  func(s string) string { return strings.ReplaceAll(s, review.KeyPlaceholder, "[new key]") },
		"ago":     func(t time.Time) string { return formatDuration(time.Since(t).Round(time.Second)) },
		"daysago": daysAgo,
		"add":     func(a, b int) int { return a + b },
	}).ParseFS(webFS, "web/templates/*.html")
	if err != nil {
		return nil, err
	}
	return &app{
		port: port,
		tmpl: t,
		now:  time.Now,
		newJira: func(c config.Jira) jiraAPI {
			return jira.New(c.Site, c.Email, c.APIToken)
		},
		newToggl: func(token string) togglAPI { return togglapi.New(token) },
		updates:  newUpdater(),
		launch:   launchExe,
		readDB: func(since, now time.Time) (*toggldesktop.Snapshot, error) {
			p, err := toggldesktop.FindDatabase()
			if err != nil {
				return nil, err
			}
			return toggldesktop.Read(p, since, now)
		},
	}, nil
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web/static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", a.handleToday)
	mux.HandleFunc("GET /setup", a.handleSetup)
	mux.HandleFunc("POST /setup", a.handleSetupSave)
	mux.HandleFunc("POST /start", a.handleStart)
	mux.HandleFunc("POST /stop", a.handleStop)
	mux.HandleFunc("POST /new", a.handleNew)
	mux.HandleFunc("POST /refresh", a.handleRefresh)
	mux.HandleFunc("GET /ep/{n}", a.handleEPInfo)
	mux.HandleFunc("GET /review", a.handleReview)
	mux.HandleFunc("POST /review/preview", a.handleReviewPreview)
	mux.HandleFunc("POST /review/apply", a.handleReviewApply)
	mux.HandleFunc("GET /stale", a.handleStale)
	mux.HandleFunc("POST /stale/hold", a.handleHold)
	mux.HandleFunc("POST /update", a.handleUpdate)
	mux.HandleFunc("POST /update/check", a.handleCheckUpdate)
	mux.HandleFunc("POST /quit", a.handleQuit)
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Clockwork", "1")
		fmt.Fprint(w, version)
	})
	return a.guard(mux)
}

// guard only answers requests addressed to this local server, and only
// accepts form posts from its own pages. This stops other websites open in
// the browser from using Clockwork (DNS rebinding and cross-site posts).
func (a *app) guard(next http.Handler) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("localhost:%d", a.port): true,
		fmt.Sprintf("127.0.0.1:%d", a.port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := r.Header.Get("Origin")
			if origin == "" {
				if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && ref.Host != "" {
					origin = ref.Scheme + "://" + ref.Host
				}
			}
			u, err := url.Parse(origin)
			if err != nil || !allowed[u.Host] {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// --- Today -----------------------------------------------------------------

type todayPage struct {
	Version   string
	Screen    today.Screen
	Running   *runningView
	Flash     flash
	JiraURL   func(string) string
	DBError   string
	DBReadAt  time.Time
	APICalls  int64
	JiraError string
	HasEmpty  bool
	Statuses  []string // statuses present, for the filter
	Roadmaps  []string // EP roadmap columns present, for the filter
	Update    *update.Release
}

type runningView struct {
	Description string
	Project     string
	Start       time.Time
	Key         string
	Pending     bool // started by Clockwork, Toggl Desktop hasn't synced yet
}

func (a *app) handleToday(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	page := todayPage{Version: version, JiraURL: a.newJira(jc).URL}

	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		page.JiraError = err.Error()
	}

	var snap *toggldesktop.Snapshot
	snap, err = a.readDB(startOfDay(now), now)
	if err != nil {
		page.DBError = dbErrorText(err)
	} else {
		page.DBReadAt = snap.ReadAt
		a.adoptToken(snap.APIToken)
	}

	var entries []toggldesktop.Entry
	var running *toggldesktop.Entry
	var projects []toggldesktop.Project
	if snap != nil {
		entries, running, projects = snap.Entries, snap.Running, snap.Projects
	}

	a.mu.Lock()
	page.Running = a.reconcileRunning(running, now)
	page.Flash, a.flash = a.flash, flash{}
	page.APICalls = a.apiCallsLocked()
	a.mu.Unlock()

	// If the timer shown is one Clockwork just started, count it as running
	// for the task list too.
	var shown *toggldesktop.Entry
	if page.Running != nil {
		shown = &toggldesktop.Entry{Description: page.Running.Description, Start: page.Running.Start, Running: true}
	}
	page.Screen = today.Build(issues, entries, shown, projects)
	page.Update = a.availableUpdate()
	page.Roadmaps = today.ApplyRoadmap(&page.Screen, a.cachedRoadmap(jc, false))
	seen := map[string]bool{}
	for _, g := range page.Screen.Groups {
		if len(g.Tasks) == 0 {
			page.HasEmpty = true
		}
		for _, t := range g.Tasks {
			if !seen[t.Status] {
				seen[t.Status] = true
				page.Statuses = append(page.Statuses, t.Status)
			}
		}
	}
	today.SortStatuses(page.Statuses)
	a.render(w, "today.html", page)
}

// reconcileRunning decides which timer to show. Toggl Desktop is the source
// of truth, but it can take a little while to sync a timer Clockwork has
// just started or stopped through the API, so for a short time Clockwork's
// own record wins. Must be called with a.mu held.
func (a *app) reconcileRunning(db *toggldesktop.Entry, now time.Time) *runningView {
	if db != nil && a.stoppedID != 0 && db.ServerID == a.stoppedID && now.Sub(a.stoppedAt) < pendingFor {
		db = nil // we stopped it; Toggl Desktop hasn't caught up yet
	}
	if a.started != nil {
		fresh := now.Sub(a.startedAt) < pendingFor
		synced := db != nil && (db.ServerID == a.started.ID || db.Start.After(a.startedAt.Add(-time.Minute)))
		if synced || !fresh {
			a.started = nil
		} else {
			return &runningView{
				Description: a.started.Description,
				Start:       a.startedAt,
				Key:         today.KeyOf(a.started.Description),
				Pending:     true,
			}
		}
	}
	if db == nil {
		return nil
	}
	return &runningView{Description: db.Description, Project: db.ProjectName, Start: db.Start, Key: today.KeyOf(db.Description)}
}

func (a *app) cachedIssues(jc config.Jira, force bool) ([]jira.Issue, error) {
	a.mu.Lock()
	if !force && a.issues != nil && a.now().Sub(a.issuesAt) < jiraCacheFor {
		is := a.issues
		a.mu.Unlock()
		return is, nil
	}
	a.mu.Unlock()
	is, err := a.newJira(jc).MyOpenWork()
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.issues, a.issuesAt = is, a.now()
	a.mu.Unlock()
	return is, nil
}

// cachedRoadmap returns each EP's roadmap column, refreshed as often as the
// task list. If Jira can't be read, the page just goes without it.
func (a *app) cachedRoadmap(jc config.Jira, force bool) map[int]string {
	a.mu.Lock()
	if !force && a.roadmap != nil && a.now().Sub(a.roadmapAt) < jiraCacheFor {
		m := a.roadmap
		a.mu.Unlock()
		return m
	}
	old := a.roadmap
	a.mu.Unlock()
	m, err := a.newJira(jc).EPRoadmap()
	if err != nil {
		log.Printf("reading EP roadmap: %v", err)
		return old
	}
	a.mu.Lock()
	a.roadmap, a.roadmapAt = m, a.now()
	a.mu.Unlock()
	return m
}

// adoptToken makes a Toggl client from the token Toggl Desktop has stored,
// unless the user entered one by hand.
func (a *app) adoptToken(token string) {
	if token == "" {
		return
	}
	if tc, _ := config.LoadToggl(); tc.APIToken != "" {
		token = tc.APIToken
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.toggl == nil || a.togglToken != token {
		if a.toggl != nil {
			a.apiCalls += a.toggl.Calls()
		}
		a.toggl, a.togglToken = a.newToggl(token), token
	}
}

func (a *app) apiCallsLocked() int64 {
	n := a.apiCalls
	if a.toggl != nil {
		n += a.toggl.Calls()
	}
	return n
}

// togglClient returns the Toggl client, building it from the hand-entered
// token if Toggl Desktop's token isn't available.
func (a *app) togglClient() (togglAPI, error) {
	a.mu.Lock()
	c := a.toggl
	a.mu.Unlock()
	if c != nil {
		return c, nil
	}
	tc, _ := config.LoadToggl()
	if tc.APIToken == "" {
		return nil, errors.New("no Toggl API token found. Open Toggl Desktop and sign in, or add a token on the setup page")
	}
	a.adoptToken(tc.APIToken)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.toggl == nil {
		a.toggl, a.togglToken = a.newToggl(tc.APIToken), tc.APIToken
	}
	return a.toggl, nil
}

// --- Actions -----------------------------------------------------------------

func (a *app) handleStart(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	key := strings.ToUpper(strings.TrimSpace(r.FormValue("key")))
	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	var task *jira.Issue
	for i := range issues {
		if issues[i].Key == key && !issues[i].IsEpic {
			task = &issues[i]
		}
	}
	if task == nil {
		a.setFlash("error", key+" isn't in your open tasks any more. The list has been refreshed.")
		a.cachedIssues(jc, true)
		return
	}
	a.start(jc, *task, r.FormValue("move") != "0")
}

// start stops any running timer, starts one for the task on its EP's Toggl
// project, and moves the task to In Progress if asked.
func (a *app) start(jc config.Jira, task jira.Issue, move bool) {
	now := a.now()
	snap, err := a.readDB(startOfDay(now), now)
	if err != nil {
		a.setFlash("error", "Couldn't read Toggl Desktop's data: "+dbErrorText(err))
		return
	}
	a.adoptToken(snap.APIToken)
	tg, err := a.togglClient()
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	if snap.WorkspaceID == 0 {
		a.setFlash("error", "Couldn't find your Toggl workspace in Toggl Desktop's data.")
		return
	}

	// Find the Toggl project from the same grouping the page shows.
	scr := today.Build([]jira.Issue{task}, nil, nil, snap.Projects)
	var projectID int64
	var projectName string
	if len(scr.Groups) > 0 {
		projectID, projectName = scr.Groups[0].TogglProjectID, scr.Groups[0].TogglProject
	}

	a.mu.Lock()
	running := a.reconcileRunning(snap.Running, now)
	var runningID int64
	if running != nil {
		if running.Pending && a.started != nil {
			runningID = a.started.ID
		} else if snap.Running != nil {
			runningID = snap.Running.ServerID
		}
	}
	a.mu.Unlock()

	if running != nil && running.Key == task.Key {
		a.setFlash("ok", "The timer is already running on "+task.Key+".")
		return
	}

	// Stop the current timer first so Toggl never has two running.
	if running != nil {
		if runningID == 0 {
			// Toggl Desktop hasn't synced it yet; ask Toggl for its id.
			cur, err := tg.Current()
			if err != nil {
				a.setFlash("error", "Couldn't stop the running timer: "+err.Error())
				return
			}
			if cur != nil {
				runningID = cur.ID
			}
		}
		if runningID != 0 {
			if err := tg.Stop(snap.WorkspaceID, runningID); err != nil {
				a.setFlash("error", "Couldn't stop the running timer: "+err.Error())
				return
			}
			a.mu.Lock()
			a.stoppedID, a.stoppedAt = runningID, now
			a.mu.Unlock()
		}
	}

	te, err := tg.Start(snap.WorkspaceID, projectID, today.Description(task), now)
	if err != nil {
		a.setFlash("error", "Couldn't start the timer: "+err.Error())
		return
	}
	a.mu.Lock()
	a.started, a.startedAt = te, now
	a.mu.Unlock()

	msg := "Started " + task.Key
	if projectName != "" {
		msg += " on " + projectName
	} else {
		msg += " (no matching EP project in Toggl, so it has no project)"
	}
	msg += "."
	if move && !strings.EqualFold(task.Status, "In Progress") {
		ok, err := a.newJira(jc).TransitionTo(task.Key, task.ProjectKey, "In Progress")
		switch {
		case err != nil:
			msg += " Couldn't move it to In Progress: " + err.Error()
		case !ok:
			msg += " Jira has no transition to In Progress for it, so its status wasn't changed."
		default:
			msg += " Moved it to In Progress."
			a.cachedIssues(jc, true)
		}
	}
	a.setFlash("ok", msg)
}

func (a *app) handleStop(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	now := a.now()
	snap, err := a.readDB(startOfDay(now), now)
	if err != nil {
		a.setFlash("error", "Couldn't read Toggl Desktop's data: "+dbErrorText(err))
		return
	}
	a.adoptToken(snap.APIToken)
	tg, err := a.togglClient()
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	a.mu.Lock()
	running := a.reconcileRunning(snap.Running, now)
	var id int64
	if running != nil {
		if running.Pending && a.started != nil {
			id = a.started.ID
		} else if snap.Running != nil {
			id = snap.Running.ServerID
		}
	}
	a.mu.Unlock()
	if running == nil {
		a.setFlash("ok", "No timer is running.")
		return
	}
	if id == 0 {
		cur, err := tg.Current()
		if err != nil {
			a.setFlash("error", "Couldn't stop the timer: "+err.Error())
			return
		}
		if cur == nil {
			a.setFlash("ok", "No timer is running.")
			return
		}
		id = cur.ID
	}
	if err := tg.Stop(snap.WorkspaceID, id); err != nil {
		a.setFlash("error", "Couldn't stop the timer: "+err.Error())
		return
	}
	a.mu.Lock()
	a.started = nil
	a.stoppedID, a.stoppedAt = id, now
	a.mu.Unlock()
	a.setFlash("ok", "Stopped the timer.")
}

func (a *app) handleNew(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	epicKey := strings.ToUpper(strings.TrimSpace(r.FormValue("epic")))
	summary := strings.TrimSpace(r.FormValue("summary"))
	if summary == "" {
		a.setFlash("error", "Give the new task a title.")
		return
	}
	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		a.setFlash("error", err.Error())
		return
	}
	// Only allow epics that appear on the Today screen.
	var epic *today.Epic
	for _, g := range today.Build(issues, nil, nil, nil).Groups {
		for _, e := range g.Epics {
			if e.Key == epicKey {
				e := e
				epic = &e
			}
		}
	}
	if epic == nil {
		a.setFlash("error", "That epic isn't on your Today screen any more.")
		return
	}
	jc2 := a.newJira(jc)
	key, err := jc2.CreateTask(jira.Issue{Key: epic.Key, Summary: epic.Summary, ProjectKey: epic.ProjectKey}, summary)
	if err != nil {
		a.setFlash("error", "Couldn't create the task: "+err.Error())
		return
	}
	task := jira.Issue{
		Key: key, Summary: summary, Status: "To Do", ProjectKey: epic.ProjectKey,
		ParentKey: epic.Key, ParentSummary: epic.Summary, ParentIsEpic: true,
	}
	a.cachedIssues(jc, true)
	if r.FormValue("start") == "0" {
		a.setFlash("ok", "Created "+key+".")
		return
	}
	a.start(jc, task, true)
	a.mu.Lock()
	if a.flash.Kind == "ok" {
		a.flash.Text = "Created " + key + ". " + a.flash.Text
	} else {
		a.flash.Text = "Created " + key + ", but: " + a.flash.Text
	}
	a.mu.Unlock()
}

func (a *app) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if jc, err := config.LoadJira(); err == nil && jc.Complete() {
		if _, err := a.cachedIssues(jc, true); err != nil {
			a.setFlash("error", err.Error())
		}
		a.cachedRoadmap(jc, true)
	}
	a.mu.Lock()
	a.epInfo = nil
	a.mu.Unlock()
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *app) handleQuit(w http.ResponseWriter, r *http.Request) {
	a.render(w, "quit.html", nil)
	if a.shutdown != nil {
		go func() {
			time.Sleep(200 * time.Millisecond)
			a.shutdown()
		}()
	}
}

// --- Setup -------------------------------------------------------------------

type setupPage struct {
	Version    string
	Jira       config.Jira
	HasToken   bool
	DesktopOK  bool
	DesktopErr string
	Error      string
	TokenURL   string
	Notice     flash // shown but kept, so Today shows it again after setup
}

func (a *app) setupPage() setupPage {
	jc, _ := config.LoadJira()
	p := setupPage{
		Version:  version,
		Jira:     config.Jira{Site: jc.Site, Email: jc.Email},
		HasToken: jc.APIToken != "",
		TokenURL: "https://id.atlassian.com/manage-profile/security/api-tokens",
	}
	if p.Jira.Site == "" {
		p.Jira.Site = config.DefaultJiraSite
	}
	a.mu.Lock()
	p.Notice = a.flash
	a.mu.Unlock()
	now := a.now()
	if snap, err := a.readDB(startOfDay(now), now); err != nil {
		p.DesktopErr = dbErrorText(err)
	} else {
		p.DesktopOK = snap.APIToken != ""
	}
	return p
}

func (a *app) handleSetup(w http.ResponseWriter, r *http.Request) {
	a.render(w, "setup.html", a.setupPage())
}

func (a *app) handleSetupSave(w http.ResponseWriter, r *http.Request) {
	old, _ := config.LoadJira()
	jc := config.Jira{
		Site:     r.FormValue("site"),
		Email:    r.FormValue("email"),
		APIToken: r.FormValue("api_token"),
	}
	if strings.TrimSpace(jc.APIToken) == "" {
		jc.APIToken = old.APIToken // keep the saved token if left blank
	}
	p := a.setupPage()
	p.Jira = config.Jira{Site: jc.Site, Email: jc.Email}
	fail := func(msg string) {
		p.Error = msg
		w.WriteHeader(http.StatusBadRequest)
		a.render(w, "setup.html", p)
	}
	if jc.Site == "" || jc.Email == "" || jc.APIToken == "" {
		fail("Fill in your Jira email and API token.")
		return
	}
	name, err := a.newJira(jc).Myself()
	if err != nil {
		fail("Jira didn't accept those details: " + err.Error())
		return
	}
	if err := config.SaveJira(jc); err != nil {
		fail(err.Error())
		return
	}
	if t := strings.TrimSpace(r.FormValue("toggl_token")); t != "" {
		if err := config.SaveToggl(config.Toggl{APIToken: t}); err != nil {
			fail(err.Error())
			return
		}
		a.adoptToken(t)
	}
	a.mu.Lock()
	a.issues = nil
	a.mu.Unlock()
	a.setFlash("ok", "Connected to Jira as "+name+".")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- Helpers -------------------------------------------------------------------

func (a *app) setFlash(kind, text string) {
	a.mu.Lock()
	a.flash = flash{Kind: kind, Text: text}
	a.mu.Unlock()
	if kind == "error" {
		log.Print(text)
	}
}

func (a *app) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("rendering %s: %v", name, err)
	}
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func dbErrorText(err error) string {
	if errors.Is(err, toggldesktop.ErrNotFound) {
		return "Toggl Desktop's data wasn't found. Is Toggl Track for Windows installed and signed in?"
	}
	return err.Error()
}

func formatDuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	switch {
	case h == 0 && m == 0:
		return "<1m"
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

// daysAgo describes how long ago t was, in whole days, from now.
func daysAgo(t, now time.Time) string {
	d := int(now.Sub(t).Hours() / 24)
	switch {
	case d <= 0:
		return "today"
	case d == 1:
		return "yesterday"
	case d < 14:
		return fmt.Sprintf("%d days ago", d)
	default:
		return fmt.Sprintf("%d weeks ago", d/7)
	}
}
