// Package timeline lays out the EPs' start and target dates as bars over a
// run of months.
package timeline

import (
	"slices"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// Months shown at once, and how many of them are before the current one.
var lengths = map[int]int{6: 2, 12: 5, 24: 11}

// DefaultMonths is how many months are shown unless another length is picked.
const DefaultMonths = 12

// View is the run of whole months on screen.
type View struct {
	From, To time.Time // first day, and the day after the last, in UTC
	Months   int
	today    time.Time
}

// NewView shows a number of months from the month at (2006-01). Without a
// valid month, it is placed around now.
func NewView(months int, at string, now time.Time) View {
	before, ok := lengths[months]
	if !ok {
		months, before = DefaultMonths, lengths[DefaultMonths]
	}
	y, m, d := now.Date()
	from, err := time.Parse("2006-01", at)
	if err != nil || from.Year() < 2000 || from.Year() > 2100 {
		from = time.Date(y, m-time.Month(before), 1, 0, 0, 0, 0, time.UTC)
	}
	return View{From: from, To: from.AddDate(0, months, 0), Months: months, today: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// Title names the months shown, such as "Jul 2026 – Jun 2027".
func (v View) Title() string {
	return v.From.Format("Jan 2006") + " – " + v.To.AddDate(0, 0, -1).Format("Jan 2006")
}

// Move is the first month (2006-01) after going a number of half screens
// later, or earlier if by is negative.
func (v View) Move(by int) string { return v.From.AddDate(0, by*v.Months/2, 0).Format("2006-01") }

// x is where a day starts across the view, in percent, kept inside it.
func (v View) x(t time.Time) float64 {
	return min(100, max(0, 100*float64(t.Sub(v.From))/float64(v.To.Sub(v.From))))
}

// Tick is a line at the start of a month, with a label for some of them.
type Tick struct {
	X, Mid float64
	Label  string
	Year   bool // the first month of a year
}

// Ticks are the months' starts. Two years are labelled by quarter.
func (v View) Ticks() []Tick {
	step := 1
	if v.Months > 12 {
		step = 3
	}
	var out []Tick
	for t := v.From; t.Before(v.To); t = t.AddDate(0, 1, 0) {
		month := int(t.Month()) - 1
		if month%step != 0 && !(t.Equal(v.From) && step == 1) {
			continue
		}
		label := t.Format("Jan")
		if month == 0 {
			label = t.Format("2006")
		}
		end := t.AddDate(0, step, 0)
		if end.After(v.To) {
			end = v.To
		}
		out = append(out, Tick{X: v.x(t), Mid: (v.x(t) + v.x(end)) / 2, Label: label, Year: month == 0})
	}
	return out
}

// HasToday reports whether today is on screen, and Today is where.
func (v View) HasToday() bool { return !v.today.Before(v.From) && v.today.Before(v.To) }

// Today is today's place across the view, in percent.
func (v View) Today() float64 { return v.x(v.today) }

// Bar is a stretch of a row, in percent across the view.
type Bar struct{ X, Width float64 }

func (v View) bar(from, to time.Time) *Bar {
	b := Bar{X: v.x(from)}
	if b.Width = v.x(to) - b.X; b.Width <= 0 {
		return nil
	}
	return &b
}

// Row is an EP with its bars. A bar that is off screen or doesn't apply is nil.
type Row struct {
	jira.EPDates
	Plan   *Bar   // from the start to the target
	Open   *Bar   // from the start to today, for an EP without a target
	Over   *Bar   // from the target to today, for a late EP
	Late   bool   // not done, and the target has passed
	Beyond string // which way to go if its bars are off screen: "earlier" or "later"
	Note   string // what's missing or wrong with the dates, if anything
}

// Dates describes the row's dates in words.
func (r Row) Dates() string {
	var parts []string
	if !r.Start.IsZero() {
		parts = append(parts, "Start "+SpanText(r.Start))
	}
	if !r.Target.IsZero() {
		parts = append(parts, "Target "+SpanText(r.Target))
	}
	if r.Late {
		parts = append(parts, "Target has passed")
	}
	if r.Note != "" {
		parts = append(parts, r.Note)
	}
	return strings.Join(parts, " · ")
}

// SpanText names a span as it was picked: a day, a month, or several months.
func SpanText(s jira.Span) string {
	if s.IsZero() {
		return ""
	}
	first := s.From.Day() == 1
	last := s.To.AddDate(0, 0, 1).Day() == 1
	switch {
	case s.From.Equal(s.To):
		return s.From.Format("2 Jan 2006")
	case first && last && s.From.Month() == s.To.Month() && s.From.Year() == s.To.Year():
		return s.From.Format("Jan 2006")
	case first && last && s.From.Year() == s.To.Year():
		return s.From.Format("Jan") + "–" + s.To.Format("Jan 2006")
	case first && last:
		return s.From.Format("Jan 2006") + " – " + s.To.Format("Jan 2006")
	}
	return s.From.Format("2 Jan 2006") + " – " + s.To.Format("2 Jan 2006")
}

// Column is a roadmap column with its EPs.
type Column struct {
	Name string
	Rows []Row
	Late int
}

// Build lays out the EPs by roadmap column, in the roadmap's order. Within a
// column the next target comes first, then EPs with only a start, then the
// late ones from the latest target back, and EPs without dates last.
func Build(eps []jira.EPDates, v View) []Column {
	var cols []Column
	for _, ep := range eps {
		if ep.Roadmap == "" {
			ep.Roadmap = today.NoRoadmap
		}
		i := slices.IndexFunc(cols, func(c Column) bool { return c.Name == ep.Roadmap })
		if i < 0 {
			i = len(cols)
			cols = append(cols, Column{Name: ep.Roadmap})
		}
		row := v.row(ep)
		if row.Late {
			cols[i].Late++
		}
		cols[i].Rows = append(cols[i].Rows, row)
	}
	slices.SortStableFunc(cols, func(a, b Column) int { return today.RoadmapRank(a.Name) - today.RoadmapRank(b.Name) })
	for _, c := range cols {
		slices.SortStableFunc(c.Rows, func(a, b Row) int {
			if d := a.group() - b.group(); d != 0 {
				return d
			}
			if d := a.Target.To.Compare(b.Target.To); d != 0 {
				if a.Late {
					return -d
				}
				return d
			}
			if d := a.Start.From.Compare(b.Start.From); d != 0 {
				return d
			}
			return a.N - b.N
		})
	}
	return cols
}

// group is which part of its column a row belongs to, see Build.
func (r Row) group() int {
	switch {
	case r.Late:
		return 2
	case !r.Target.IsZero():
		return 0
	case !r.Start.IsZero():
		return 1
	}
	return 3
}

func (v View) row(ep jira.EPDates) Row {
	r := Row{EPDates: ep}
	done := strings.EqualFold(ep.Roadmap, "done")
	from, to := ep.Start.From, ep.Target.To.AddDate(0, 0, 1) // to is the day after
	tomorrow := v.today.AddDate(0, 0, 1)
	last := to // the day after the last bar ends
	switch {
	case ep.Start.IsZero() && ep.Target.IsZero():
		r.Note = "No dates in Jira"
		return r
	case ep.Target.IsZero():
		r.Note = "No target in Jira"
		last = from.AddDate(0, 0, 1)
		if !done && tomorrow.After(last) {
			last = tomorrow
		}
		r.Open = v.bar(from, last)
	case ep.Start.IsZero():
		r.Note = "No start in Jira"
		from = ep.Target.From
	case !to.After(from):
		r.Note = "Target is before the start"
		from = ep.Target.From
	}
	if !ep.Target.IsZero() {
		r.Plan = v.bar(from, to)
		if !done && !v.today.Before(to) {
			r.Late = true
			r.Over = v.bar(to, tomorrow)
			last = tomorrow
		}
	}
	if !last.After(v.From) {
		r.Beyond = "earlier"
	} else if !from.Before(v.To) {
		r.Beyond = "later"
	}
	return r
}
