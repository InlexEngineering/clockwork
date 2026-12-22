package reports

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxMonths is the longest period a report covers.
const MaxMonths = 24

// Period is the time a report covers: From up to, not including, To. It is
// whole months, or one week from Monday to Sunday.
type Period struct {
	Kind     string // "week", "month", "quarter", "year" or "custom"
	From, To time.Time
}

// ParsePeriod reads a period from the page's address. at is any month or day
// in it ("2026-12" or "2026-12-22"); from and to are a custom period's first
// and last month.
func ParsePeriod(kind, at, from, to string, now time.Time) Period {
	parse := func(s string, or time.Time) time.Time {
		for _, layout := range []string{"2006-01-02", "2006-01"} {
			t, err := time.ParseInLocation(layout, s, now.Location())
			if err == nil && t.Year() >= 2000 && t.Year() <= now.Year()+1 {
				return t
			}
		}
		return or
	}
	day := parse(at, dayOf(now))
	m := monthOf(day)
	switch kind {
	case "week":
		f := day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
		return Period{kind, f, f.AddDate(0, 0, 7)}
	case "month":
		return Period{kind, m, m.AddDate(0, 1, 0)}
	case "quarter":
		m = m.AddDate(0, -(int(m.Month())-1)%3, 0)
		return Period{kind, m, m.AddDate(0, 3, 0)}
	case "custom":
		t := monthOf(parse(to, now))
		f := monthOf(parse(from, t.AddDate(0, -11, 0)))
		if f.After(t) {
			f, t = t, f
		}
		if first := t.AddDate(0, 1-MaxMonths, 0); f.Before(first) {
			f = first
		}
		return Period{kind, f, t.AddDate(0, 1, 0)}
	}
	y := time.Date(m.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	return Period{"year", y, y.AddDate(1, 0, 0)}
}

// Week reports whether the period is a week, which is split into days.
// Other periods are split into months.
func (p Period) Week() bool { return p.Kind == "week" }

// Steps lists the period's days or months.
func (p Period) Steps() []time.Time {
	var out []time.Time
	for t := p.From; t.Before(p.To); {
		out = append(out, t)
		if p.Week() {
			t = t.AddDate(0, 0, 1)
		} else {
			t = t.AddDate(0, 1, 0)
		}
	}
	return out
}

// step is the day or month that a record counts under.
func (p Period) step(r Record) time.Time {
	if p.Week() {
		return r.Day
	}
	return r.Month
}

// StepLabel and StepTitle name one of the steps, briefly and in full.
func (p Period) StepLabel(t time.Time) string {
	if p.Week() {
		return t.Format("Mon 2")
	}
	return t.Format("Jan")
}
func (p Period) StepTitle(t time.Time) string {
	if p.Week() {
		return t.Format("Monday 2 January")
	}
	return t.Format("January 2006")
}

// LastDay and Last are the period's last day and last month.
func (p Period) LastDay() time.Time { return p.To.AddDate(0, 0, -1) }
func (p Period) Last() time.Time    { return monthOf(p.LastDay()) }

// Title names the period, as in "2026" or "October to December 2026".
func (p Period) Title() string {
	switch {
	case p.Week() && p.From.Month() == p.Last().Month():
		return p.From.Format("2") + " to " + p.LastDay().Format("2 Jan 2006")
	case p.Week():
		return p.From.Format("2 Jan") + " to " + p.LastDay().Format("2 Jan 2006")
	case p.Kind == "year":
		return p.From.Format("2006")
	case p.From.Equal(p.Last()):
		return p.From.Format("January 2006")
	case p.From.Year() == p.Last().Year():
		return p.From.Format("January") + " to " + p.Last().Format("January 2006")
	}
	return p.From.Format("Jan 2006") + " to " + p.Last().Format("Jan 2006")
}

// Move is the period of the same length just before (-1) or after (1).
func (p Period) Move(by int) Period {
	n := len(p.Steps()) * by
	if p.Week() {
		return Period{p.Kind, p.From.AddDate(0, 0, n), p.To.AddDate(0, 0, n)}
	}
	return Period{p.Kind, p.From.AddDate(0, n, 0), p.To.AddDate(0, n, 0)}
}

// Line is one bar in a list.
type Line struct {
	ID    string // a project's id, for the filter
	Kind  Kind
	Title string
	Key   string // a Jira task's key
	Total time.Duration
	Width float64 // percent of the longest bar
	Share int     // percent of the total
	Steps []Cell  // departments only: each day or month
}

// Cell is a department's time in one day or month.
type Cell struct {
	Total time.Duration
	Level int // 0 (none) to 4 (most), for the shading
}

// lines totals records by the id that key gives, longest first.
func lines(rs []Record, key func(Record) Line) []Line {
	at := map[string]int{}
	var out []Line
	var sum, max time.Duration
	for _, r := range rs {
		l := key(r)
		i, ok := at[l.ID]
		if !ok {
			i = len(out)
			at[l.ID] = i
			out = append(out, l)
		}
		out[i].Total += r.Time
		if r.Key != "" {
			out[i].Title = l.Title // Jira's name wins over Toggl's
		}
		sum += r.Time
	}
	for _, l := range out {
		if l.Total > max {
			max = l.Total
		}
	}
	for i := range out {
		if max > 0 {
			out[i].Width = math.Max(0.8, 100*float64(out[i].Total)/float64(max))
			out[i].Share = int(math.Round(100 * float64(out[i].Total) / float64(sum)))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func within(rs []Record, p Period) []Record {
	var out []Record
	for _, r := range rs {
		if t := p.step(r); !t.Before(p.From) && t.Before(p.To) {
			out = append(out, r)
		}
	}
	return out
}

// Departments is the support report.
type Departments struct {
	Total time.Duration
	Lines []Line // most time first
	Top   string // the department helped most, empty if that's Other
}

// BuildDepartments totals support time by department.
func BuildDepartments(rs []Record, p Period) Departments {
	var sup []Record
	for _, r := range within(rs, p) {
		if r.Kind == Support {
			sup = append(sup, r)
		}
	}
	var d Departments
	d.Lines = lines(sup, func(r Record) Line { return Line{ID: strings.ToLower(r.Part), Title: r.Part, Kind: Support} })
	steps := p.Steps()
	var max time.Duration
	for i := range d.Lines {
		l := &d.Lines[i]
		d.Total += l.Total
		l.Steps = make([]Cell, len(steps))
		for _, r := range sup {
			if strings.ToLower(r.Part) != l.ID {
				continue
			}
			for j, t := range steps {
				if p.step(r).Equal(t) {
					l.Steps[j].Total += r.Time
				}
			}
		}
		for _, c := range l.Steps {
			if c.Total > max {
				max = c.Total
			}
		}
	}
	for i := range d.Lines {
		for j := range d.Lines[i].Steps {
			c := &d.Lines[i].Steps[j]
			if c.Total > 0 {
				c.Level = 1 + int(3.999*float64(c.Total)/float64(max))
				if c.Level > 4 {
					c.Level = 4
				}
			}
		}
	}
	if len(d.Lines) > 0 && d.Lines[0].ID != "other" {
		d.Top = d.Lines[0].Title
	}
	return d
}

// Option is a choice in a filter.
type Option struct{ ID, Title string }

// Projects is the projects report.
type Projects struct {
	Total    time.Duration
	Person   string // the filters in use, empty for everyone and all
	Project  string
	Title    string // the chosen project's name
	Kinds    []Kind // those with any time, for the legend
	Chart    Chart
	Lines    []Line // projects, or the chosen project's parts
	People   []Line // who worked on the chosen project
	Persons  []Option
	Projects []Option
}

// OnlyToggl reports whether the chosen project has nothing to break down,
// because all its time came from Toggl without tasks.
func (p Projects) OnlyToggl() bool {
	return p.Project != "" && len(p.Lines) == 1 && p.Lines[0].Key == "" && p.Lines[0].Title == inToggl
}

func personID(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// Filter keeps the records of one person and one project; empty means all.
func Filter(rs []Record, p Period, person, project string) []Record {
	var out []Record
	for _, r := range within(rs, p) {
		if (person == "" || personID(r.Person) == personID(person)) && (project == "" || r.Project == project) {
			out = append(out, r)
		}
	}
	return out
}

// BuildProjects totals time by project, or by task within a chosen project.
func BuildProjects(rs []Record, p Period, person, project string) Projects {
	person = personID(person)
	out := Projects{Person: person, Project: project}

	all := within(rs, p)
	byPerson := func(r Record) Line { return Line{ID: personID(r.Person), Title: r.Person, Kind: r.Kind} }
	byProject := func(r Record) Line { return Line{ID: r.Project, Title: r.Title, Kind: r.Kind} }
	for _, l := range lines(all, byPerson) {
		out.Persons = append(out.Persons, Option{l.ID, l.Title})
	}
	sort.Slice(out.Persons, func(i, j int) bool { return out.Persons[i].ID < out.Persons[j].ID })
	for _, l := range lines(all, byProject) {
		out.Projects = append(out.Projects, Option{l.ID, l.Title})
		if l.ID == project {
			out.Title = l.Title
		}
	}
	sort.SliceStable(out.Projects, func(i, j int) bool { return epOf(out.Projects[i].ID) < epOf(out.Projects[j].ID) })
	// Keep a filter that finds nothing in this period, so it can be seen and
	// cleared.
	if person != "" && !has(out.Persons, person) {
		out.Persons = append(out.Persons, Option{person, person})
	}
	if project != "" && !has(out.Projects, project) {
		out.Title = strings.ToUpper(project)
		out.Projects = append(out.Projects, Option{project, out.Title})
	}

	sel := Filter(rs, p, person, project)
	seen := map[Kind]bool{}
	for _, r := range sel {
		out.Total += r.Time
		seen[r.Kind] = true
	}
	for _, k := range Kinds {
		if seen[k] {
			out.Kinds = append(out.Kinds, k)
		}
	}
	if project == "" {
		out.Lines = lines(sel, byProject)
	} else {
		out.Lines = lines(sel, func(r Record) Line {
			id := r.Key
			if id == "" || r.Kind == Support {
				id = "part-" + strings.ToLower(r.Part)
			}
			l := Line{ID: id, Title: r.Part, Kind: r.Kind}
			if r.Kind != Support {
				l.Key = r.Key
			}
			return l
		})
		if person == "" {
			out.People = lines(sel, byPerson)
		}
	}
	out.Chart = buildChart(sel, p)
	return out
}

func has(os []Option, id string) bool {
	for _, o := range os {
		if o.ID == id {
			return true
		}
	}
	return false
}

// epOf orders the project filter: EPs by number, then the rest.
func epOf(id string) int {
	if n, err := strconv.Atoi(strings.TrimPrefix(id, "ep-")); err == nil {
		return n
	}
	return math.MaxInt
}

// The chart's size, in the units of its viewBox.
const (
	ChartWidth  = 726
	ChartHeight = 148
	chartLeft   = 34
	chartTop    = 8
	chartPlot   = 116
)

// Chart is a stacked column of hours for each day or month.
type Chart struct {
	Lines   []GridLine
	Columns []Column
}

// GridLine is a line across the chart and the hours it stands for.
type GridLine struct {
	Y     float64
	Label string
}

// Column is one day or month.
type Column struct {
	X, Mid float64 // the bar's left edge, and its middle
	Width  float64
	Label  string
	Title  string
	Total  time.Duration
	Parts  []ChartPart
}

// ChartPart is one kind of work in a column.
type ChartPart struct {
	Kind      Kind
	Y, Height float64
	Total     time.Duration
}

func buildChart(rs []Record, p Period) Chart {
	var c Chart
	steps := p.Steps()
	if len(steps) < 2 {
		return c
	}
	sums := make([]map[Kind]time.Duration, len(steps))
	var max time.Duration
	for i, at := range steps {
		sums[i] = map[Kind]time.Duration{}
		var t time.Duration
		for _, r := range rs {
			if p.step(r).Equal(at) {
				sums[i][r.Kind] += r.Time
				t += r.Time
			}
		}
		if t > max {
			max = t
		}
	}
	step := gridStep(max.Hours())
	n := math.Max(1, math.Ceil(max.Hours()/step))
	top := n * step
	for i := 0.0; i <= n; i++ {
		c.Lines = append(c.Lines, GridLine{Y: chartTop + chartPlot*(1-i/n), Label: strconv.FormatFloat(i*step, 'f', -1, 64)})
	}
	band := float64(ChartWidth-chartLeft-12) / float64(len(steps))
	width := math.Min(24, band*0.6)
	for i, at := range steps {
		mid := chartLeft + band*(float64(i)+0.5)
		col := Column{X: mid - width/2, Mid: mid, Width: width, Label: p.StepLabel(at), Title: p.StepTitle(at)}
		y := float64(chartTop + chartPlot)
		for _, k := range Kinds {
			d := sums[i][k]
			if d == 0 {
				continue
			}
			h := chartPlot * d.Hours() / top
			y -= h
			gap := 0.0
			if len(col.Parts) > 0 && h > 3 {
				gap = 2 // a sliver of background between the colours
			}
			col.Parts = append(col.Parts, ChartPart{Kind: k, Y: y, Height: h - gap, Total: d})
			col.Total += d
		}
		c.Columns = append(c.Columns, col)
	}
	return c
}

// gridStep picks round numbers of hours that give at most 4 grid lines.
func gridStep(max float64) float64 {
	for unit := 1.0; ; unit *= 10 {
		for _, s := range []float64{1, 2, 5} {
			if max <= 4*s*unit {
				return s * unit
			}
		}
	}
}
