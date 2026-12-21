package review

import (
	"fmt"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

// WeekStart returns midnight on the Monday of day's week, in day's location.
func WeekStart(day time.Time) time.Time {
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	offset := (int(d.Weekday()) + 6) % 7 // Monday = 0
	return d.AddDate(0, 0, -offset)
}

// DayBar is one day of the week chart. Geometry is in SVG units.
type DayBar struct {
	Date      time.Time
	Tagged    time.Duration // entries whose description starts with a Jira key
	Untagged  time.Duration
	Selected  bool
	Future    bool
	X         float64 // left edge of the bar
	TaggedD   string  // SVG path for the tagged segment ("" if none)
	UntaggedD string  // SVG path for the untagged segment ("" if none)
	LabelY    float64 // where the total label sits (just above the bar)
}

// Total is the day's tracked time.
func (d DayBar) Total() time.Duration { return d.Tagged + d.Untagged }

// Week is the Review page's week chart.
type Week struct {
	Days     []DayBar
	Total    time.Duration
	Tagged   time.Duration
	Width    float64
	Height   float64
	Baseline float64
	BarWidth float64
	ScaleTop time.Duration // the value at the top of the plot
	GridY    float64       // y of the ScaleTop gridline
}

// Chart geometry.
const (
	weekWidth  = 520.0
	weekHeight = 170.0
	plotTop    = 22.0 // room for the value labels
	plotBottom = 140.0
	barWidth   = 44.0
	gap        = 2.0 // surface gap between stacked segments
	radius     = 4.0
)

// BuildWeek totals the entries per day for the week starting at start
// (a Monday at midnight, local time).
func BuildWeek(entries []toggldesktop.Entry, start, selected, now time.Time) Week {
	w := Week{Width: weekWidth, Height: weekHeight, Baseline: plotBottom, BarWidth: barWidth}
	loc := start.Location()
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		w.Days = append(w.Days, DayBar{Date: d, Selected: sameDay(d, selected), Future: d.After(now)})
	}
	for _, e := range entries {
		st := e.Start.In(loc)
		i := int(st.Sub(start).Hours() / 24)
		if st.Before(start) || i < 0 || i > 6 {
			continue
		}
		// DST can make a day 23 or 25 hours; find the right one by date.
		for j := range w.Days {
			if sameDay(w.Days[j].Date, st) {
				i = j
				break
			}
		}
		if today.KeyOf(e.Description) != "" {
			w.Days[i].Tagged += e.Duration
		} else {
			w.Days[i].Untagged += e.Duration
		}
	}
	top := 8 * time.Hour
	for _, d := range w.Days {
		w.Total += d.Total()
		w.Tagged += d.Tagged
		for d.Total() > top {
			top += 2 * time.Hour
		}
	}
	w.ScaleTop = top
	h := plotBottom - plotTop
	w.GridY = plotTop
	slot := weekWidth / 7
	for i := range w.Days {
		d := &w.Days[i]
		d.X = float64(i)*slot + (slot-barWidth)/2
		th := h * float64(d.Tagged) / float64(top)
		uh := h * float64(d.Untagged) / float64(top)
		y := plotBottom
		if th > 0 {
			d.TaggedD = segment(d.X, y, th, d.Untagged == 0)
			y -= th
		}
		if uh > 0 {
			if th > 0 {
				y -= gap
			}
			d.UntaggedD = segment(d.X, y, uh, true)
			y -= uh
		}
		d.LabelY = y - 6
	}
	return w
}

// segment draws a bar segment from baseline y upwards with height h; the
// top corners are rounded when it is the data end.
func segment(x, y, h float64, roundTop bool) string {
	r := radius
	if !roundTop || h < r {
		r = 0
	}
	top := y - h
	var b strings.Builder
	fmt.Fprintf(&b, "M%.1f %.1f", x, y)
	fmt.Fprintf(&b, "V%.1f", top+r)
	if r > 0 {
		fmt.Fprintf(&b, "Q%.1f %.1f %.1f %.1f", x, top, x+r, top)
	}
	fmt.Fprintf(&b, "H%.1f", x+barWidth-r)
	if r > 0 {
		fmt.Fprintf(&b, "Q%.1f %.1f %.1f %.1f", x+barWidth, top, x+barWidth, top+r)
	}
	fmt.Fprintf(&b, "V%.1fZ", y)
	return b.String()
}

func sameDay(a, b time.Time) bool {
	b = b.In(a.Location())
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// Share is one row of the selected day's breakdown.
type Share struct {
	Title string
	Total time.Duration
	Width float64 // bar width in percent of the longest row
	ID    string  // the group's id on the page, for a link
}

// Breakdown lists the day's groups by time, longest first, for a bar list.
func Breakdown(groups []Group) []Share {
	var out []Share
	var max time.Duration
	for _, g := range groups {
		if g.Total > max {
			max = g.Total
		}
	}
	for _, g := range groups {
		if g.Total <= 0 {
			continue
		}
		out = append(out, Share{Title: g.Title, Total: g.Total, ID: g.ID, Width: 100 * float64(g.Total) / float64(max)})
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Total > out[j-1].Total; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
