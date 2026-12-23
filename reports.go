package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/reports"
)

// reportsCacheFor is how long the Reports screen reuses what it read. A year
// takes a while to read, and the filters shouldn't.
const reportsCacheFor = 10 * time.Minute

// topLines is how many bars a list shows before the rest are folded away.
const topLines = 10

// reportData is everything the reports of one period are built from.
type reportData struct {
	at      time.Time
	records []reports.Record // from Jira
	toggl   []reports.Record
	history []*jira.History // the years with time from Toggl
}

// shown is the time that a report counts, with or without Toggl's.
func (d *reportData) shown(hideToggl bool) []reports.Record {
	if hideToggl {
		return d.records
	}
	return append(d.toggl[:len(d.toggl):len(d.toggl)], d.records...)
}

// hideTogglKey is where this computer keeps the choice to leave Toggl time out
// of the reports. It's "1" when it's hidden.
const hideTogglKey = "reports.hidetoggl"

func (a *app) hideToggl() (bool, error) {
	v, err := a.store.Meta(hideTogglKey)
	return v == "1", err
}

type reportsPage struct {
	Version   string
	Projects  bool // which report this is; neither means departments
	Activity  bool
	Period    reports.Period
	Dept      reports.Departments
	Proj      reports.Projects
	Act       reports.Activity
	History   []*jira.History
	HideToggl bool
	JiraError string
	JiraURL   func(string) string
	Flash     flash

	now  time.Time
	q    url.Values
	next bool
}

// Link is this page's address with some of its settings changed: pairs of
// names and values, where an empty value removes the setting.
func (p reportsPage) Link(pairs ...string) string { return "/team/reports?" + p.query(pairs...) }

// CSV is the address of the same report as a file.
func (p reportsPage) CSV() string { return "/team/reports.csv?" + p.query() }

func (p reportsPage) query(pairs ...string) string {
	q := url.Values{}
	for k, v := range p.q {
		q[k] = v
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			q.Del(pairs[i])
		} else {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	return q.Encode()
}

// PeriodLink switches to another length of period, around the same time.
func (p reportsPage) PeriodLink(kind string) string {
	at := p.Period.LastDay()
	if at.After(p.now) {
		at = p.now
	}
	return p.Link("period", kind, "at", at.Format("2006-01-02"),
		"from", ifText(kind == "custom", p.Period.From.Format("2006-01")), "to", ifText(kind == "custom", p.Period.Last().Format("2006-01")))
}

func (p reportsPage) move(by int) string {
	to := p.Period.Move(by)
	if to.Kind == "custom" {
		return p.Link("from", to.From.Format("2006-01"), "to", to.Last().Format("2006-01"))
	}
	return p.Link("at", to.From.Format("2006-01-02"))
}

// Prev and Next are the periods either side; Next is empty for the latest.
func (p reportsPage) Prev() string { return p.move(-1) }
func (p reportsPage) Next() string {
	if !p.next {
		return ""
	}
	return p.move(1)
}

// Few and More split a list into the bars shown and the ones folded away.
func (p reportsPage) Few(ls []reports.Line) []reports.Line { return ls[:min(len(ls), topLines)] }
func (p reportsPage) More(ls []reports.Line) []reports.Line {
	return ls[min(len(ls), topLines):]
}

func ifText(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

func reportPeriod(r *http.Request, now time.Time) reports.Period {
	q := r.URL.Query()
	return reports.ParsePeriod(q.Get("period"), q.Get("at"), q.Get("from"), q.Get("to"), now)
}

// handleReports shows where the team's time went over a week, months or years, by
// department supported or by project, or when each EP was worked on.
func (a *app) handleReports(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	p := reportPeriod(r, a.now())
	page := reportsPage{Version: version, Activity: q.Get("view") == "activity", Projects: q.Get("view") != "departments" && q.Get("view") != "activity", Period: p,
		JiraURL: a.newJira(jc).URL, now: a.now(), q: url.Values{}, next: !p.To.After(a.now())}
	for _, k := range []string{"view", "period", "at", "from", "to", "person", "project"} {
		if v := q.Get(k); v != "" {
			page.q.Set(k, v)
		}
	}
	data, err := a.reportData(jc, p, q.Get("fresh") != "")
	if err != nil {
		page.JiraError = err.Error()
		data = &reportData{}
	}
	hide, err := a.hideToggl()
	if err != nil {
		page.Flash = flash{Kind: "error", Text: "Couldn't read whether Toggl time is hidden: " + err.Error()}
	}
	page.History, page.HideToggl = data.history, hide
	switch {
	case page.Activity:
		page.Act = reports.BuildActivity(data.shown(hide), p, q.Get("person"), a.now())
	case page.Projects:
		page.Proj = reports.BuildProjects(data.shown(hide), p, q.Get("person"), q.Get("project"))
	default:
		page.Dept = reports.BuildDepartments(data.shown(hide), p)
	}
	a.mu.Lock()
	if a.flash.Text != "" {
		page.Flash, a.flash = a.flash, flash{}
	}
	a.mu.Unlock()
	a.render(w, "reports.html", page)
}

func (a *app) reportData(jc config.Jira, p reports.Period, fresh bool) (*reportData, error) {
	key := p.From.Format("2006-01-02") + p.To.Format("2006-01-02")
	a.mu.Lock()
	d := a.reports[key]
	a.mu.Unlock()
	if !fresh && d != nil && a.now().Sub(d.at) < reportsCacheFor {
		return d, nil
	}
	j := a.newJira(jc)
	ws, err := j.TeamWorklogs(p.From, p.To)
	if err != nil {
		return nil, err
	}
	loc := a.now().Location()
	d = &reportData{at: a.now(), records: reports.FromWorklogs(ws, loc)}
	// Toggl time is only kept by month, so a week can't include it.
	for y := p.From.Year(); !p.Week() && y <= p.Last().Year(); y++ {
		h, err := j.History(y)
		if err != nil {
			return nil, err
		}
		if h != nil {
			d.history = append(d.history, h)
			d.toggl = append(d.toggl, reports.FromHistory(h, loc)...)
		}
	}
	a.mu.Lock()
	if a.reports == nil || fresh {
		a.reports = map[string]*reportData{}
	}
	a.reports[key] = d
	a.mu.Unlock()
	return d, nil
}

// handleReportsCSV downloads the time behind the report on screen, as one
// line per person, task and month (or day, for a week).
func (a *app) handleReportsCSV(w http.ResponseWriter, r *http.Request) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	p := reportPeriod(r, a.now())
	data, err := a.reportData(jc, p, false)
	if err != nil {
		a.setFlash("error", "Couldn't read the team's time from Jira: "+err.Error())
		http.Redirect(w, r, "/team/reports?"+r.URL.RawQuery, http.StatusSeeOther)
		return
	}
	hide, err := a.hideToggl()
	if err != nil {
		a.setFlash("error", "Couldn't read whether Toggl time is hidden: "+err.Error())
		http.Redirect(w, r, "/team/reports?"+r.URL.RawQuery, http.StatusSeeOther)
		return
	}
	var rs []reports.Record
	view := q.Get("view")
	if view != "departments" && view != "activity" {
		view = "projects"
	}
	step, layout := "Month", "2006-01"
	if p.Week() {
		step, layout = "Day", "2006-01-02"
	}
	switch view {
	case "projects":
		rs = reports.Filter(data.shown(hide), p, q.Get("person"), q.Get("project"))
	case "departments":
		rs = reports.Filter(data.shown(hide), p, "", string(reports.Support))
	default:
		for _, x := range reports.Filter(data.shown(hide), p, q.Get("person"), "") {
			if x.Kind == reports.EP {
				rs = append(rs, x)
			}
		}
	}
	type row struct{ when, person, project, part, key string }
	sums := map[row]time.Duration{}
	var rows []row
	for _, x := range rs {
		at := x.Month
		if p.Week() {
			at = x.Day
		}
		k := row{at.Format(layout), x.Person, x.Title, x.Part, x.Key}
		if _, ok := sums[k]; !ok {
			rows = append(rows, k)
		}
		sums[k] += x.Time
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		for _, c := range []int{strings.Compare(a.when, b.when), strings.Compare(a.person, b.person), strings.Compare(a.project, b.project), strings.Compare(a.part, b.part)} {
			if c != 0 {
				return c < 0
			}
		}
		return a.key < b.key
	})
	name := "Clockwork " + view + " " + p.Title() + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	io.WriteString(w, "\ufeff") // so Excel reads it as UTF-8
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	cw.Write([]string{step, "Person", "Project", "Task or department", "Jira key", "Hours"})
	for _, k := range rows {
		cw.Write([]string{k.when, cellText(k.person), cellText(k.project), cellText(k.part), k.key, strconv.FormatFloat(sums[k].Hours(), 'f', 2, 64)})
	}
	cw.Flush()
}

// cellText stops a spreadsheet from running text that looks like a formula.
func cellText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handleTogglAdd reads a Toggl export and keeps its monthly totals in Jira,
// where everyone's Clockwork can read them.
func (a *app) handleTogglAdd(w http.ResponseWriter, r *http.Request) {
	defer func() { http.Redirect(w, r, backTo(r), http.StatusSeeOther) }()
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	msg, err := a.addToggl(r)
	if err != nil {
		a.setFlash("error", "Couldn't add the Toggl time: "+err.Error()+".")
		return
	}
	a.setFlash("ok", msg)
}

func (a *app) addToggl(r *http.Request) (string, error) {
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		return "", errors.New("set up Jira first")
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		return "", errors.New("choose the CSV file first")
	}
	defer f.Close()
	// The first read finds the years, so that Jira is only asked for those.
	imp, err := reports.ReadToggl(f, nil)
	if err != nil {
		return "", err
	}
	j := a.newJira(jc)
	loc := a.now().Location()
	first, last := imp.Years[0].Year, imp.Years[len(imp.Years)-1].Year
	ws, err := j.TeamWorklogs(time.Date(first, 1, 1, 0, 0, 0, 0, loc), time.Date(last+1, 1, 1, 0, 0, 0, 0, loc))
	if err != nil {
		return "", err
	}
	inJira := map[string]bool{}
	for _, x := range ws {
		inJira[reports.PersonDay(x.Author, x.Started.In(loc))] = true
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if imp, err = reports.ReadToggl(f, inJira); err != nil {
		return "", err
	}
	_, me, err := j.Me()
	if err != nil {
		return "", err
	}
	var years []string
	for _, h := range imp.Years {
		h.SavedBy = me
		if err := j.SaveHistory(h); err != nil {
			return "", err
		}
		years = append(years, strconv.Itoa(h.Year))
		a.forgetReports()
	}
	msg := fmt.Sprintf("Added %s of Toggl time for %s. Left out %s of leave", hours(imp.Kept), strings.Join(years, " and "), hours(imp.Leave))
	if imp.Overlap > 0 {
		msg += fmt.Sprintf(", and %s on days already logged in Jira", hours(imp.Overlap))
	}
	return msg + ".", nil
}

// handleTogglShow shows or hides Toggl time in this computer's reports.
func (a *app) handleTogglShow(w http.ResponseWriter, r *http.Request) {
	defer func() { http.Redirect(w, r, backTo(r), http.StatusSeeOther) }()
	if err := a.store.SetMeta(hideTogglKey, ifText(r.FormValue("show") == "", "1")); err != nil {
		a.setFlash("error", "Couldn't save that: "+err.Error())
	}
}

func (a *app) handleTogglRemove(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, backTo(r), http.StatusSeeOther)
	year, err := strconv.Atoi(r.FormValue("year"))
	jc, jerr := config.LoadJira()
	if err != nil || jerr != nil || !jc.Complete() {
		a.setFlash("error", "Couldn't tell which year to remove.")
		return
	}
	if err := a.newJira(jc).DeleteHistory(year); err != nil {
		a.setFlash("error", "Couldn't remove the Toggl time: "+err.Error())
		return
	}
	a.forgetReports()
	a.setFlash("ok", fmt.Sprintf("Removed the Toggl time for %d.", year))
}

func (a *app) forgetReports() {
	a.mu.Lock()
	a.reports = nil
	a.mu.Unlock()
}

// hours writes a long total, as in "1,433 h", or "7.5 h" when it's under 10.
func hours(d time.Duration) string {
	if d <= 0 {
		return "0 h"
	}
	if d < 3*time.Minute {
		return "<0.1 h"
	}
	if h := math.Round(d.Hours()*10) / 10; h < 10 {
		return strconv.FormatFloat(h, 'f', -1, 64) + " h"
	}
	n := int(d.Round(time.Hour).Hours())
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + " h"
}

// lineList and lineView carry the page along with a list of bars and one of
// its bars, since a template takes a single value.
type lineList struct {
	Page   reportsPage
	Lines  []reports.Line
	Drill  bool   // bars link to the project they stand for
	Filter string // or to the setting they stand for
}

type lineView struct {
	Page reportsPage
	Line reports.Line
	Href string
}

func newLineList(p reportsPage, ls []reports.Line, drill bool, filter string) lineList {
	return lineList{p, ls, drill, filter}
}

func newLineView(l lineList, line reports.Line) lineView {
	v := lineView{Page: l.Page, Line: line}
	switch {
	case l.Drill:
		v.Href = l.Page.Link("project", line.ID)
	case l.Filter != "":
		v.Href = l.Page.Link(l.Filter, line.ID)
	}
	return v
}

func reportPeriods() []reports.Option {
	return []reports.Option{{ID: "week", Title: "Week"}, {ID: "month", Title: "Month"}, {ID: "quarter", Title: "Quarter"}, {ID: "year", Title: "Year"}, {ID: "custom", Title: "Custom"}}
}

// shareText is a bar's percentage, without calling a small one nothing.
func shareText(pct int, d time.Duration) string {
	if pct == 0 && d > 0 {
		return "<1%"
	}
	return strconv.Itoa(pct) + "%"
}

// longDay writes a stored date ("2026-12-21") as "21 December".
func longDay(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("2 January")
}
