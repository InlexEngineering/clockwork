// Package reports builds the Reports screen: where the team's time went over
// months or years, by department supported and by project. Time comes from
// everyone's Jira worklogs and, for the time before Clockwork, from a Toggl
// export kept as monthly totals. Leave is always left out, because the whole
// team can see these pages.
package reports

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// Kind is the sort of work time went to. Each has its own colour.
type Kind string

const (
	EP      Kind = "ep"
	General Kind = "general"
	Support Kind = "support"
	None    Kind = "none" // Toggl time with no project
)

// Kinds are all of them, in the order they're stacked in the chart.
var Kinds = []Kind{EP, General, Support, None}

// Label is the kind's name on the page.
func (k Kind) Label() string {
	switch k {
	case EP:
		return "EP projects"
	case Support:
		return "Support"
	case None:
		return "No project in Toggl"
	}
	return "General and other work"
}

// inToggl stands in for the task on time that Toggl didn't have one for.
const inToggl = "Tracked in Toggl"

// Record is some time one person spent on one thing.
type Record struct {
	Person  string
	Kind    Kind
	Project string // id: "ep-82", or the kind
	Title   string // the project's name
	Part    string // the task, department or Toggl project within it
	Key     string // the Jira task, empty for time from Toggl
	Month   time.Time
	Day     time.Time // zero for time from Toggl, which is only kept by month
	Time    time.Duration
}

var epTitleRe = regexp.MustCompile(`(?i)^\s*EP[-\s]?\d+[-\s:]*`)

// epTitle writes an EP's name the same way wherever it came from.
func epTitle(ep int, s string) string {
	return strings.TrimSpace("EP-" + strconv.Itoa(ep) + " " + epTitleRe.ReplaceAllString(s, ""))
}

func monthOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func fixed(k Kind) (id, title string) { return string(k), k.Label() }

// FromWorklogs reads records from Jira worklogs, without leave.
func FromWorklogs(ws []jira.Worklog, loc *time.Location) []Record {
	var out []Record
	for _, w := range ws {
		if w.Leave() {
			continue
		}
		at := w.Started.In(loc)
		r := Record{Person: strings.TrimSpace(w.Author), Key: w.Key, Part: w.Summary, Month: monthOf(at), Day: dayOf(at), Time: w.Duration}
		if r.Person == "" {
			r.Person = "Someone"
		}
		dept, isSupport := strings.CutPrefix(w.Summary, "Support:")
		if n := today.EPNumber(w.ParentSummary); n != 0 {
			r.Kind, r.Project, r.Title = EP, "ep-"+strconv.Itoa(n), epTitle(n, w.ParentSummary)
		} else if w.ProjectKey == jira.GeneralProject && isSupport {
			r.Kind, r.Part = Support, strings.TrimSpace(dept)
			r.Project, r.Title = fixed(Support)
		} else {
			r.Kind = General
			r.Project, r.Title = fixed(General)
		}
		out = append(out, r)
	}
	return out
}

// FromHistory reads records from a year of Toggl time.
func FromHistory(h *jira.History, loc *time.Location) []Record {
	if h == nil {
		return nil
	}
	var out []Record
	for _, row := range h.Rows {
		p, j, m, mins := row[0], row[1], row[2], row[3]
		if p < 0 || p >= len(h.People) || j < 0 || j >= len(h.Projects) || m < 1 || m > 12 {
			continue
		}
		name := h.Projects[j]
		if togglLeave(name) {
			continue
		}
		r := Record{Person: h.People[p], Part: name, Month: time.Date(h.Year, time.Month(m), 1, 0, 0, 0, 0, loc), Time: time.Duration(mins) * time.Minute}
		if n := today.EPNumber(name); n != 0 {
			r.Kind, r.Project, r.Title = EP, "ep-"+strconv.Itoa(n), epTitle(n, name)
			r.Part = inToggl
		} else {
			var dept string
			r.Kind, dept = togglKind(name)
			if dept != "" {
				r.Part = dept
			}
			if r.Kind == None {
				r.Part = inToggl
			}
			r.Project, r.Title = fixed(r.Kind)
		}
		out = append(out, r)
	}
	return out
}

func words(name string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) {
		m[w] = true
	}
	return m
}

func togglLeave(name string) bool {
	w := words(name)
	return w["leave"] || w["holiday"] || w["holidays"]
}

// togglKind says what sort of work a Toggl project without an EP number was
// and, for support, which department it helped. The departments match the
// "Support:" tasks in Jira's General space.
func togglKind(name string) (Kind, string) {
	w := words(name)
	any := func(ss ...string) bool {
		for _, s := range ss {
			if w[s] {
				return true
			}
		}
		return false
	}
	switch {
	case len(w) == 0:
		return None, ""
	case any("production", "workshop"):
		return Support, "Production"
	case any("hseq"):
		return Support, "HSEQ"
	case any("sales", "marketing", "bd", "customer", "customers"):
		return Support, "Sales & BD"
	case any("support") && any("ops", "operations"):
		return Support, "Operations"
	case any("support") && !any("it"):
		return Support, "Other"
	}
	return General, ""
}
