package reports

import (
	"math"
	"slices"
	"sort"
	"time"
)

// Activity is the activity report: when each EP was worked on, as a square
// for each day, week or month that is darker the more time it had.
type Activity struct {
	Total   time.Duration
	Unit    string // what a square stands for: "day", "week" or "month"
	Person  string // the filter in use, empty for everyone
	Persons []Option
	Steps   []ActivityStep
	Rows    []ActivityRow // the most recently worked on first
	// NoToggl is set when Toggl time was left out, because it's only kept by
	// month and the squares are days or weeks.
	NoToggl bool
}

// ActivityStep is one column of squares.
type ActivityStep struct {
	Label  string // empty for most days and weeks
	Title  string
	Future bool

	from time.Time
}

// ActivityRow is an EP with a square for each step.
type ActivityRow struct {
	ID, Title string
	Total     time.Duration
	Cells     []Cell

	last int // the latest step with any time
}

// BuildActivity lays out the time on EPs, of one person or of everyone.
// Squares are days for up to a month, weeks for up to a quarter, and weeks
// for up to a year unless there's Toggl time to show. Anything else is months.
func BuildActivity(rs []Record, p Period, person string, now time.Time) Activity {
	a := Activity{Person: personID(person)}
	var eps []Record
	hasToggl := false
	for _, r := range within(rs, p) {
		if r.Kind != EP {
			continue
		}
		if id := personID(r.Person); !has(a.Persons, id) {
			a.Persons = append(a.Persons, Option{id, r.Person})
		}
		if a.Person == "" || personID(r.Person) == a.Person {
			eps = append(eps, r)
			hasToggl = hasToggl || r.Day.IsZero()
		}
	}
	sort.Slice(a.Persons, func(i, j int) bool { return a.Persons[i].ID < a.Persons[j].ID })
	if a.Person != "" && !has(a.Persons, a.Person) {
		a.Persons = append(a.Persons, Option{a.Person, a.Person})
	}

	months := 0
	if !p.Week() {
		months = len(p.Steps())
	}
	switch {
	case months <= 1:
		a.Unit = "day"
	case months <= 3 || months <= 12 && !hasToggl:
		a.Unit = "week"
	default:
		a.Unit = "month"
	}
	a.Steps = activitySteps(a.Unit, p, now)

	rows := map[string]*ActivityRow{}
	for _, r := range eps {
		at := r.Day
		if a.Unit == "month" {
			at = r.Month
		} else if at.IsZero() {
			a.NoToggl = true
			continue
		}
		// The last step that starts by then.
		i := sort.Search(len(a.Steps), func(i int) bool { return a.Steps[i].from.After(at) }) - 1
		if i < 0 {
			continue
		}
		row := rows[r.Project]
		if row == nil {
			row = &ActivityRow{ID: r.Project, Title: r.Title, Cells: make([]Cell, len(a.Steps))}
			rows[r.Project] = row
		}
		if r.Key != "" {
			row.Title = r.Title // Jira's name wins over Toggl's
		}
		row.Cells[i].Total += r.Time
		row.Total += r.Time
		row.last = max(row.last, i)
		a.Total += r.Time
	}
	for _, row := range rows {
		a.Rows = append(a.Rows, *row)
	}
	sort.Slice(a.Rows, func(i, j int) bool {
		x, y := a.Rows[i], a.Rows[j]
		if x.last != y.last {
			return x.last > y.last
		}
		if x.Total != y.Total {
			return x.Total > y.Total
		}
		return x.ID < y.ID
	})
	shade(a.Rows)
	return a
}

// shade sets each square's level by where its time ranks among all of them,
// so that one timer left running for days doesn't make the rest look empty.
func shade(rows []ActivityRow) {
	var all []time.Duration
	for _, r := range rows {
		for _, c := range r.Cells {
			if c.Total > 0 {
				all = append(all, c.Total)
			}
		}
	}
	slices.Sort(all)
	for _, r := range rows {
		for i := range r.Cells {
			if t := r.Cells[i].Total; t > 0 {
				upTo := sort.Search(len(all), func(i int) bool { return all[i] > t })
				r.Cells[i].Level = int(math.Ceil(4 * float64(upTo) / float64(len(all))))
			}
		}
	}
}

func activitySteps(unit string, p Period, now time.Time) []ActivityStep {
	var out []ActivityStep
	for t := p.From; t.Before(p.To); {
		s := ActivityStep{from: t, Future: t.After(now)}
		var next time.Time
		switch unit {
		case "month":
			next = t.AddDate(0, 1, 0)
			s.Label, s.Title = t.Format("Jan"), t.Format("January 2006")
		case "week":
			// Weeks are cut off at the period's ends.
			next = t.AddDate(0, 0, 7-(int(t.Weekday())+6)%7)
			if next.After(p.To) {
				next = p.To
			}
			last := next.AddDate(0, 0, -1)
			// The week with the first of a month carries its name.
			if t.Equal(p.From) || last.Month() != t.Month() || t.Day() == 1 {
				s.Label = last.Format("Jan")
			}
			s.Title = Period{"week", t, next}.Title()
		default:
			next = t.AddDate(0, 0, 1)
			s.Title = t.Format("Monday 2 January")
			if p.Week() {
				s.Label = t.Format("Mon 2")
			} else if (t.Day()-1)%7 == 0 {
				s.Label = t.Format("2")
			}
		}
		out = append(out, s)
		t = next
	}
	return out
}
