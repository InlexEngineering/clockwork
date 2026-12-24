package main

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InlexEngineering/clockwork/internal/calendar"
	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/update"
)

//go:embed web
var webFS embed.FS

// jiraCacheFor is how long Jira results are reused between page loads.
// Jira has no tight quota, but this keeps the page snappy.
const jiraCacheFor = 30 * time.Second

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
	started       time.Time // when this copy of Clockwork started

	// newJira builds the Jira client; tests replace it.
	newJira func(config.Jira) jiraAPI

	// store is Clockwork's own record of time: the running timer and every
	// entry, and which ones have been sent to Jira as worklogs.
	store *timelog.Store

	// openPage brings the Clockwork window up; tests replace it.
	openPage func(path string)
	// showQuick opens quick entry, and hideQuick hides it, reporting whether
	// it did; tests replace them.
	showQuick func()
	hideQuick func(ifBehind bool) bool
	// trayPoke asks the tray icon to refresh after the timer changes.
	trayPoke chan struct{}

	sendMu     sync.Mutex // one worklog sender at a time
	planMu     sync.Mutex // one change to the week plan at a time
	deliveryMu sync.Mutex // one read of the EPs' progress at a time
	sync       syncState  // reading the user's time back from Jira
	remindMu   sync.Mutex // one check of the reminders at a time

	// trayNotify shows a notification from the tray icon; tests replace it.
	trayNotify func(n notice) bool
	noticeWait time.Duration // how long pages have to show one

	noticeMu    sync.Mutex      // guards the ones below
	streams     []*noticeStream // the open pages, in the order they were opened
	lastNotice  int64
	noticeID    int64         // the notification waiting to be shown
	noticeShown chan struct{} // closed once a page has shown it
	goTo        string        // where the last click on one leads, until a page is there
	goBy        time.Time     // when to give up on that

	clock12 atomic.Bool // show times as 3:04 pm, not 15:04

	mu            sync.Mutex
	issues        []jira.Issue
	issuesAt      time.Time
	teamOpen      []jira.Issue            // everyone's open tasks, for the assignee filter
	subtaskCounts map[string]subtaskCount // by task, for the timer bar
	epics         map[string]string       // the EP or epic each task is under, for the timer bar and tray
	teamAt        time.Time
	roadmap       map[int]string // EP number -> roadmap column, nil until loaded
	roadmapAt     time.Time
	eps           []jira.Issue // the EP ideas, for the "What are you working on?" box
	epsAt         time.Time
	epInfo        map[int]epInfoEntry   // hover cards, by EP number
	deliveries    map[int]deliveryEntry // delivery progress, by EP number
	flash         flash
	activity      activity
	quick         quickEntry
	team          *teamCache             // the Team screen's last read from Jira
	reports       map[string]*reportData // what the Reports screen last read, by period
	worked        map[string]time.Time   // when each task last had time logged, for quiet tasks
	workedAt      time.Time
	me            jira.WeekPlan         // who the user is in Jira, without tasks
	plans         map[string]plansEntry // everyone's week plans, by the week's Monday
}

type jiraAPI interface {
	Myself() (string, error)
	Me() (id, name string, err error)
	WeekPlans(week time.Time) ([]jira.WeekPlan, error)
	SaveWeekPlan(week time.Time, p jira.WeekPlan) error
	MyOpenWork() ([]jira.Issue, error)
	TeamOpenWork() ([]jira.Issue, error)
	CreateTask(epic jira.Issue, summary string) (string, error)
	TransitionTo(key, projectKey, status string) (bool, error)
	IssuesByKey(keys []string) ([]jira.Issue, error)
	EPRoadmap() (map[int]string, error)
	EPInfo(ep int) (jira.EPInfo, error)
	Deliveries(eps []int) (map[int]jira.Delivery, error)
	EPs() ([]jira.Issue, error)
	EpicsForEP(ep int) ([]jira.Issue, error)
	OpenChildren(epicKeys []string) ([]jira.Issue, error)
	AssignToMe(key string) error
	Unassign(key string) error
	Task(key string) (jira.Task, error)
	EditTask(key string, e jira.TaskEdit) error
	Statuses(key string) ([]string, error)
	Assignees(key string) ([]jira.Person, error)
	Comments(key string) ([]jira.Comment, int, error)
	AddComment(key, text string) error
	SubtaskType(space string) (id string, err error)
	AddSubtask(key, summary string) error
	SetSubtaskDone(task, key string, done bool) error
	AddWorklog(key string, start time.Time, d time.Duration) (string, error)
	UpdateWorklog(key, id string, start time.Time, d time.Duration) error
	DeleteWorklog(key, id string) error
	MyWorklogs(from, to time.Time) ([]jira.MyWorklog, error)
	WorklogsOn(key string) ([]jira.MyWorklog, error)
	MyLastWorklogs(since time.Time) (map[string]time.Time, error)
	TeamWorklogs(from, to time.Time) ([]jira.Worklog, error)
	History(year int) (*jira.History, error)
	SaveHistory(h jira.History) error
	DeleteHistory(year int) error
	URL(key string) string
}

type flash struct {
	Kind string // "ok" or "error"
	Text string
	Undo *calendarUndo // set after an entry was dragged on the calendar
}

// newApp builds the app around the time log at storePath.
func newApp(port int, storePath string) (*app, error) {
	var a *app // set below, before any page is shown
	t, err := template.New("").Funcs(template.FuncMap{
		"runningTimer": func() *runningView { return a.runningTimer() },
		"jiraReady":    jiraReady,
		"timerState":   func() string { return a.timerState() },
		"dur":          formatDuration,
		"hours":        hours,
		"hoursnum":     func(d time.Duration) string { return strings.TrimSuffix(hours(d), " h") },
		"share":        shareText,
		"longday":      longDay,
		"periods":      reportPeriods,
		"replines":     newLineList,
		"repline":      newLineView,
		"lower":        strings.ToLower,
		"slug":         func(s string) string { return strings.ReplaceAll(strings.ToLower(s), " ", "-") },
		"unixms":       func(t time.Time) int64 { return t.UnixMilli() },
		"ago":          func(t time.Time) string { return formatDuration(time.Since(t).Round(time.Second)) },
		"daysago":      daysAgo,
		"daylabel":     dayLabel,
		"add":          func(a, b int) int { return a + b },
		"args":         func(v ...any) []any { return v }, // several values for a template
		"clock":        func(t time.Time) string { return a.clockText(t) },
		"clockvalue":   func(s string) string { return a.clockValue(s) },
		"hourtext":     func(h int) string { return a.hourText(h) },
		"clock12":      func() bool { return a.clock12.Load() },
		"weekdays":     weekdays,
	}).ParseFS(webFS, "web/templates/*.html")
	if err != nil {
		return nil, err
	}
	store, err := timelog.Open(storePath)
	if err != nil {
		return nil, err
	}
	a = &app{
		port:    port,
		tmpl:    t,
		now:     time.Now,
		started: time.Now(),
		store:   store,
		newJira: func(c config.Jira) jiraAPI {
			return jira.New(c.Site, c.Email, c.APIToken)
		},
		updates:  newUpdater(),
		launch:   launchExe,
		trayPoke: make(chan struct{}, 1),

		noticeWait: noticeTakes,
	}
	a.trayNotify = func(n notice) bool {
		return showTrayNotice(n.Title, n.Body, func() {
			a.userHere()
			a.openNotice(n.Kind)
		})
	}
	a.loadClock()
	a.openPage = func(path string) { openBrowser(fmt.Sprintf("http://localhost:%d%s", port, path)) }
	a.showQuick = func() {
		// Not on the tray's own thread, which has to keep handling clicks.
		go func() {
			if inTab || !showQuickWindow(fmt.Sprintf("http://localhost:%d/quick", port)) {
				a.openPage("/")
			}
		}()
	}
	a.hideQuick = hideQuickWindow
	return a, nil
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web/static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", a.handleToday)
	mux.HandleFunc("GET /setup", a.handleSetup)
	mux.HandleFunc("POST /setup", a.handleSetupSave)
	mux.HandleFunc("POST /setup/hours", a.handleHoursSave)
	mux.HandleFunc("POST /setup/clock", a.handleClockSave)
	mux.HandleFunc("POST /setup/reminders", a.handleRemindersSave)
	mux.HandleFunc("GET /reminders/stream", a.handleNoticeStream)
	mux.HandleFunc("POST /reminders/shown", a.handleNoticeShown)
	mux.HandleFunc("POST /reminders/open", a.handleNoticeOpen)
	mux.HandleFunc("POST /reminders/test", a.handleNoticeTest)
	mux.HandleFunc("GET /sw.js", a.handleServiceWorker)
	mux.HandleFunc("POST /start", a.handleStart)
	mux.HandleFunc("POST /timer/start", a.handleTimerStart)
	mux.HandleFunc("GET /work", a.handleWork)
	mux.HandleFunc("GET /work/ep/{n}", a.handleWorkEP)
	mux.HandleFunc("POST /work/start", a.handleWorkStart)
	mux.HandleFunc("POST /stop", a.handleStop)
	mux.HandleFunc("POST /away", a.handleAway)
	mux.HandleFunc("POST /activity", a.handleActivity)
	mux.HandleFunc("POST /send", a.handleSend)
	mux.HandleFunc("POST /new", a.handleNew)
	mux.HandleFunc("POST /refresh", a.handleRefresh)
	mux.HandleFunc("GET /ep/{n}", a.handleEPInfo)
	mux.HandleFunc("GET /review", a.handleReview)
	mux.HandleFunc("POST /review/preview", a.handleReviewPreview)
	mux.HandleFunc("POST /review/apply", a.handleReviewApply)
	mux.HandleFunc("GET /calendar", a.handleCalendar)
	mux.HandleFunc("POST /calendar/add", a.handleCalendarAdd)
	mux.HandleFunc("POST /calendar/edit", a.handleCalendarEdit)
	mux.HandleFunc("POST /calendar/move", a.handleCalendarMove)
	mux.HandleFunc("GET /tasks", a.handleTasks)
	mux.HandleFunc("GET /tasks/people", a.handleTasksPeople)
	mux.HandleFunc("GET /tasks/progress", a.handleTasksProgress)
	mux.HandleFunc("GET /tasks/week", a.handleWeek)
	mux.HandleFunc("POST /tasks/week", a.handleWeekChange)
	mux.HandleFunc("GET /tasks/week/find", a.handleWeekFind)
	mux.HandleFunc("GET /tasks/quiet", a.handleQuiet)
	mux.HandleFunc("POST /tasks/quiet", a.handleQuietApply)
	mux.HandleFunc("GET /task/{key}", a.handleTask)
	mux.HandleFunc("POST /task/{key}", a.handleTaskSave)
	mux.HandleFunc("POST /task/{key}/subtasks", a.handleSubtaskAdd)
	mux.HandleFunc("POST /task/{key}/subtasks/{sub}", a.handleSubtaskDone)
	mux.HandleFunc("POST /status", a.handleStatus)
	mux.HandleFunc("GET /stale", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tasks/quiet?"+r.URL.RawQuery, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /team", a.handleTeam)
	mux.HandleFunc("GET /team/plan", a.handleTeamPlan)
	mux.HandleFunc("GET /team/reports", a.handleReports)
	mux.HandleFunc("GET /team/reports.csv", a.handleReportsCSV)
	mux.HandleFunc("POST /team/reports/toggl", a.handleTogglAdd)
	mux.HandleFunc("POST /team/reports/toggl/remove", a.handleTogglRemove)
	mux.HandleFunc("POST /team/reports/toggl/show", a.handleTogglShow)
	mux.HandleFunc("POST /update", a.handleUpdate)
	mux.HandleFunc("POST /update/check", a.handleCheckUpdate)
	mux.HandleFunc("POST /quit", a.handleQuit)
	mux.HandleFunc("GET /quick", a.handleQuick)
	mux.HandleFunc("POST /quick/close", a.handleQuickClose)
	mux.HandleFunc("GET /state", a.handleState)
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
			if r.URL.Path != "/activity" && r.URL.Path != "/reminders/shown" { // sent by the page, not the user
				a.userHere()
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// --- Today -----------------------------------------------------------------

type todayPage struct {
	Version string
	List    today.List
	Side    today.Side
	Week    today.Week // what's planned for this week
	Running *runningView
	Away    []awayView
	// StartAfter is the entry that the next timer should carry on from,
	// after "Start a new entry for idle time".
	StartAfter *timelog.Entry
	Unsent     int    // stopped entries not yet in Jira
	SendError  string // why the last one failed, if it did
	Flash      flash
	JiraURL    func(string) string
	JiraError  string
	Update     *update.Release
	Now        time.Time
}

type runningView struct {
	ID          int64
	Description string
	Start       time.Time
	Key         string
	Epic        string // the EP or epic it's under, "" if none or not known yet
	Away        bool   // waiting for an answer about time away

	Subtasks, SubtasksDone int // as last read from Jira
}

// runningTimer is what the bar at the top of every page shows, nil when
// nothing is running.
func (a *app) runningTimer() *runningView {
	run, err := a.store.Running()
	if err != nil || run == nil {
		return nil
	}
	a.mu.Lock()
	n, epic := a.subtaskCounts[run.Key], a.epics[run.Key]
	a.mu.Unlock()
	return &runningView{ID: run.ID, Description: run.Description(), Start: run.Start, Key: run.Key, Epic: epic, Away: run.Away(), Subtasks: n.total, SubtasksDone: n.done}
}

// handleToday shows the day's time as a list, newest first, with the days
// before it, and beside it the tasks the user is likely to start next.
func (a *app) handleToday(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	now := a.now()
	page := todayPage{Version: version, JiraURL: a.newJira(jc).URL, Now: now}

	issues, err := a.cachedIssues(jc, false)
	if err != nil {
		page.JiraError = err.Error()
	}
	// The plan is read while the time is, so the page waits for one of them.
	weekRead := make(chan today.Week, 1)
	if err == nil {
		go func() { weekRead <- a.weekForToday(jc, issues) }()
	} else {
		weekRead <- today.Week{}
	}
	from := startOfDay(now).AddDate(0, 0, 1-today.ListDays)
	a.syncEntries(jc, from, startOfDay(now).AddDate(0, 0, 1))
	go a.sendWorklogs(jc) // retry anything that couldn't be sent earlier
	entries, err := a.store.Entries(from, now.Add(time.Second))
	if err != nil {
		page.Flash = flash{Kind: "error", Text: "Couldn't read Clockwork's time log: " + err.Error()}
	}
	// So are the subtasks of the tasks in the list.
	counted := make(chan struct{})
	go func() {
		defer close(counted)
		if page.JiraError == "" {
			a.countTracked(jc, entries, issues)
		}
	}()
	page.Running = a.runningTimer()
	page.Away = a.awayViews()
	if id, _ := strconv.ParseInt(r.FormValue("after"), 10, 64); id > 0 && page.Running == nil {
		if e, err := a.store.Get(id); err == nil && !e.Running() {
			page.StartAfter = &e
		}
	}
	if un, err := a.store.Unsent(); err == nil {
		page.Unsent = len(un)
		for _, e := range un {
			if e.SendError != "" {
				page.SendError = e.Key + ": " + e.SendError
			}
		}
	}

	a.mu.Lock()
	if f := a.flash; f.Text != "" {
		page.Flash = f
	}
	a.flash = flash{}
	a.mu.Unlock()

	page.List = today.BuildList(entries, issues, now)
	page.Week = <-weekRead
	<-counted
	a.addSubtaskCounts(page.List)
	page.Side = today.BuildSide(issues, a.recentlyTracked(), page.List.RunningKey, page.Week)
	page.Update = a.availableUpdate()
	a.render(w, "today.html", page)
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
	a.keepSubtaskCounts(is)
	a.keepEpics(is)
	if force {
		a.teamOpen = nil // something changed, or Refresh was pressed
		for ep, e := range a.deliveries {
			e.at = time.Time{} // still shown until it is read again
			a.deliveries[ep] = e
		}
	}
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

// --- Actions -----------------------------------------------------------------

func (a *app) handleStart(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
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
	a.start(jc, *task, r.FormValue("move") != "0", a.now())
}

// start stops any running timer, starts one for the task, and moves the
// task to In Progress if asked. The stopped timer is sent to Jira as a
// worklog straight away. The timer starts at the time given, which is
// earlier than now only when it carries on from the end of an entry.
func (a *app) start(jc config.Jira, task jira.Issue, move bool, at time.Time) {
	if run, err := a.store.Running(); err == nil && run != nil && run.Key == task.Key {
		a.setFlash("ok", "The timer is already running on "+task.Key+".")
		return
	}
	stopped, _, err := a.store.Start(task.Key, task.Summary, at)
	if err != nil {
		a.setFlash("error", "Couldn't start the timer: "+err.Error())
		return
	}
	if task.ParentKey != "" { // a recent task from the tray may come without
		a.mu.Lock()
		a.keepEpics([]jira.Issue{task})
		a.mu.Unlock()
	}
	msg := "Started " + task.Key + "."
	if a.now().Sub(at) >= time.Minute {
		msg = "Started " + task.Key + " from " + a.clockText(at) + "."
	}
	if stopped != nil {
		msg = a.stoppedText(jc, stopped) + " " + msg
	}
	if move && !task.Standing() && !strings.EqualFold(task.Status, "In Progress") {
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

// stoppedText sends a just-stopped entry to Jira and says what happened.
func (a *app) stoppedText(jc config.Jira, e *timelog.Entry) string {
	if e.ID == 0 {
		return "Stopped " + e.Key + " after less than a minute, so no time was logged."
	}
	if e.Away() {
		return "Stopped " + e.Key + ". Its time will be logged once you've said what to do about the time you were away."
	}
	a.sendWorklogs(jc)
	got, err := a.store.Get(e.ID)
	switch {
	case err != nil:
		return "Stopped " + e.Key + "."
	case got.WorklogID != "":
		return fmt.Sprintf("Logged %s on %s.", formatDuration(got.Duration(got.End)), e.Key)
	default:
		return fmt.Sprintf("Stopped %s (%s). It couldn't be logged in Jira yet and will be tried again: %s",
			e.Key, formatDuration(got.Duration(got.End)), got.SendError)
	}
}

// timerPages are the pages Stop can go back to.
var timerPages = map[string]bool{"/": true, "/calendar": true, "/review": true, "/tasks": true, "/tasks/quiet": true, "/tasks/week": true, "/team": true, "/team/plan": true, "/team/reports": true, "/setup": true, "/quick": true}

// backTo is the page a form was sent from, or Today if that can't be shown
// again (a preview, for example).
func backTo(r *http.Request) string {
	ref, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || !timerPages[ref.Path] {
		return "/"
	}
	return (&url.URL{Path: ref.Path, RawQuery: ref.RawQuery}).String()
}

func (a *app) handleStop(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
	stopped, err := a.store.Stop(a.now())
	switch {
	case err != nil:
		a.setFlash("error", "Couldn't stop the timer: "+err.Error())
	case stopped == nil:
		a.setFlash("ok", "No timer is running.")
	default:
		jc, _ := config.LoadJira()
		a.setFlash("ok", a.stoppedText(jc, stopped))
	}
}

// handleSend retries sending the entries that aren't in Jira yet.
func (a *app) handleSend(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, "/", http.StatusSeeOther)
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		a.setFlash("error", "Set up Jira first.")
		return
	}
	sent, failed := a.sendWorklogs(jc)
	switch {
	case failed > 0:
		a.setFlash("error", fmt.Sprintf("Sent %d, but %d still couldn't be logged in Jira.", sent, failed))
	case sent > 0:
		a.setFlash("ok", fmt.Sprintf("Logged %d %s in Jira.", sent, plural(sent, "entry", "entries")))
	default:
		a.setFlash("ok", "Everything is already in Jira.")
	}
}

func (a *app) handleNew(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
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
	// Only allow epics that appear on the Today screen, or that belong to
	// the EP picked in the "What are you working on?" box.
	var epic *today.Epic
	for _, g := range today.Build(issues, nil, a.now()).Groups {
		for _, e := range g.Epics {
			if e.Key == epicKey {
				e := e
				epic = &e
			}
		}
	}
	if n, _ := strconv.Atoi(r.FormValue("ep")); epic == nil && n > 0 {
		epics, err := a.epicsOf(jc, n)
		if err != nil {
			a.setFlash("error", err.Error())
			return
		}
		for _, e := range epics {
			if e.Key == epicKey {
				epic = &today.Epic{Key: e.Key, Summary: e.Summary, ProjectKey: e.ProjectKey}
			}
		}
	}
	if epic == nil {
		a.setFlash("error", "That epic isn't open in Jira any more.")
		return
	}
	at, problem := a.startTime(r)
	if problem != "" {
		a.setFlash("error", problem)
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
	if day := r.FormValue("plan"); day != "" {
		week := parseWeek(day, a.now())
		if err := a.changePlan(jc, week, func(p *jira.WeekPlan) { p.Tasks = append(p.Tasks, key) }); err != nil {
			a.setFlash("error", "Created "+key+", but couldn't add it to your week: "+err.Error())
			return
		}
		a.setFlash("ok", "Created "+key+" and added it to your week.")
		return
	}
	if r.FormValue("start") == "0" {
		a.setFlash("ok", "Created "+key+".")
		return
	}
	a.start(jc, task, true, at)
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
	a.forgetSync()
	a.mu.Lock()
	a.epInfo = nil
	a.eps = nil
	a.mu.Unlock()
	http.Redirect(w, r, backTo(r), http.StatusSeeOther)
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
	Version  string
	Jira     config.Jira
	HasToken bool
	Error    string
	TokenURL string
	Hours    calendar.Hours
	Notice   flash // until Jira is connected it is kept, so Today shows it too
	Unsent   int   // stopped entries not yet in Jira
	Update   *update.Release

	Reminders reminderSettings
}

func (a *app) setupPage() setupPage {
	jc, _ := config.LoadJira()
	p := setupPage{
		Version:   version,
		Jira:      config.Jira{Site: jc.Site, Email: jc.Email},
		HasToken:  jc.APIToken != "",
		Hours:     a.workingHours(),
		Reminders: a.reminderSettings(),
		TokenURL:  "https://id.atlassian.com/manage-profile/security/api-tokens",
	}
	if p.Jira.Site == "" {
		p.Jira.Site = config.DefaultJiraSite
	}
	a.mu.Lock()
	p.Notice = a.flash
	if p.HasToken {
		a.flash = flash{}
	}
	p.Update = a.available
	a.mu.Unlock()
	if un, err := a.store.Unsent(); err == nil {
		p.Unsent = len(un)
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
	a.mu.Lock()
	a.issues, a.teamOpen = nil, nil
	a.me, a.plans = jira.WeekPlan{}, nil
	a.reports = nil
	a.mu.Unlock()
	a.setFlash("ok", "Connected to Jira as "+name+".")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- Helpers -------------------------------------------------------------------

func (a *app) setFlash(kind, text string) {
	a.mu.Lock()
	a.flash = flash{Kind: kind, Text: text}
	a.pokeTray()
	a.mu.Unlock()
	if kind == "error" {
		log.Print(text)
	}
}

// pokeTray asks the tray icon to refresh, without waiting for it.
func (a *app) pokeTray() {
	select {
	case a.trayPoke <- struct{}{}:
	default:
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

// dayLabel names a day on the Today list: "Today, Tue 22 Dec",
// "Yesterday, Mon 21 Dec", or "Friday 18 Dec".
func dayLabel(day, now time.Time) string {
	d := startOfDay(day)
	switch t := startOfDay(now); {
	case d.Equal(t):
		return "Today, " + d.Format("Mon 2 Jan")
	case d.Equal(t.AddDate(0, 0, -1)):
		return "Yesterday, " + d.Format("Mon 2 Jan")
	}
	return d.Format("Monday 2 Jan")
}
