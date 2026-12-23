package timeline

import (
	"math"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func span(from, to string) jira.Span {
	f, _ := time.Parse(time.DateOnly, from)
	t, _ := time.Parse(time.DateOnly, to)
	return jira.Span{From: f, To: t}
}

var now = time.Date(2026, 12, 23, 23, 30, 0, 0, time.FixedZone("Perth", 8*3600))

func TestView(t *testing.T) {
	v := NewView(0, "", now)
	if v.Title() != "Jul 2026 – Jun 2027" || v.Months != 12 || !v.HasToday() {
		t.Errorf("default view: %s, %d months", v.Title(), v.Months)
	}
	if v.Move(1) != "2027-01" || v.Move(-1) != "2026-01" {
		t.Errorf("moves to %s and %s", v.Move(1), v.Move(-1))
	}
	if ticks := v.Ticks(); len(ticks) != 12 || ticks[0].Label != "Jul" || ticks[6].Label != "2027" || !ticks[6].Year {
		t.Errorf("ticks: %+v", ticks)
	}
	two := NewView(24, "2026-02", now)
	if ticks := two.Ticks(); len(ticks) != 8 || ticks[0].Label != "Apr" {
		t.Errorf("two years' ticks: %+v", ticks)
	}
	if NewView(6, "2024-01", now).HasToday() {
		t.Error("today isn't in early 2024")
	}
}

func TestRows(t *testing.T) {
	v := NewView(12, "2026-07", now)
	start, late := span("2026-08-01", "2026-08-31"), span("2026-10-01", "2026-10-31")
	for _, c := range []struct {
		name             string
		ep               jira.EPDates
		plan, open, over bool
		late             bool
		beyond, note     string
	}{
		{"on time", jira.EPDates{Start: start, Target: span("2027-01-01", "2027-03-31")}, true, false, false, false, "", ""},
		{"due today", jira.EPDates{Start: start, Target: span("2026-12-23", "2026-12-23")}, true, false, false, false, "", ""},
		{"late", jira.EPDates{Start: start, Target: late}, true, false, true, true, "", ""},
		{"late since before the view", jira.EPDates{Start: span("2024-01-01", "2024-01-31"), Target: span("2024-06-01", "2024-06-30")}, false, false, true, true, "", ""},
		{"done", jira.EPDates{Roadmap: "Done", Start: start, Target: late}, true, false, false, false, "", ""},
		{"done before the view", jira.EPDates{Roadmap: "Done", Start: span("2024-01-01", "2024-01-31"), Target: span("2024-06-01", "2024-06-30")}, false, false, false, false, "earlier", ""},
		{"after the view", jira.EPDates{Start: span("2028-01-01", "2028-01-31"), Target: span("2028-06-01", "2028-06-30")}, false, false, false, false, "later", ""},
		{"no target", jira.EPDates{Start: start}, false, true, false, false, "", "No target in Jira"},
		{"no start", jira.EPDates{Target: span("2027-01-01", "2027-03-31")}, true, false, false, false, "", "No start in Jira"},
		{"backwards", jira.EPDates{Start: span("2027-04-01", "2027-06-30"), Target: span("2027-01-01", "2027-03-31")}, true, false, false, false, "", "Target is before the start"},
		{"no dates", jira.EPDates{}, false, false, false, false, "", "No dates in Jira"},
	} {
		r := v.row(c.ep)
		if (r.Plan != nil) != c.plan || (r.Open != nil) != c.open || (r.Over != nil) != c.over || r.Late != c.late || r.Beyond != c.beyond || r.Note != c.note {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	r := v.row(jira.EPDates{Start: span("2026-07-01", "2026-07-31"), Target: span("2027-06-01", "2027-06-30")})
	if r.Plan.X != 0 || math.Abs(r.Plan.Width-100) > .001 {
		t.Errorf("a bar over the whole view: %+v", *r.Plan)
	}
}

func TestBuildOrder(t *testing.T) {
	v := NewView(12, "", now)
	soon, later := span("2027-01-01", "2027-01-31"), span("2027-04-01", "2027-06-30")
	cols := Build([]jira.EPDates{
		{N: 1, Roadmap: "Done", Target: soon},
		{N: 2, Roadmap: "Now"},
		{N: 3, Roadmap: "Now", Start: soon},
		{N: 4, Roadmap: "Now", Target: later},
		{N: 5, Roadmap: "Now", Target: soon},
		{N: 6},
		{N: 8, Roadmap: "Now", Target: span("2025-01-01", "2025-01-31")},
		{N: 9, Roadmap: "Now", Target: span("2026-01-01", "2026-01-31")},
		{N: 7, Roadmap: "Next", Target: span("2026-01-01", "2026-01-31")},
	}, v)
	var names []string
	for _, c := range cols {
		names = append(names, c.Name)
	}
	if len(names) != 4 || names[0] != "Now" || names[1] != "Next" || names[2] != "No roadmap" || names[3] != "Done" {
		t.Fatalf("columns: %v", names)
	}
	for i, n := range []int{5, 4, 3, 9, 8, 2} {
		if cols[0].Rows[i].N != n {
			t.Errorf("row %d is EP-%d, want EP-%d", i, cols[0].Rows[i].N, n)
		}
	}
	if cols[1].Late != 1 || cols[0].Late != 2 {
		t.Errorf("late: Next %d, Now %d", cols[1].Late, cols[0].Late)
	}
}

func TestSpanText(t *testing.T) {
	for want, s := range map[string]jira.Span{
		"":                        {},
		"22 Sep 2026":             span("2026-09-22", "2026-09-22"),
		"Feb 2026":                span("2026-02-01", "2026-02-28"),
		"Oct–Dec 2026":            span("2026-10-01", "2026-12-31"),
		"Dec 2026 – Jan 2027":     span("2026-12-01", "2027-01-31"),
		"3 Feb 2026 – 9 Feb 2026": span("2026-02-03", "2026-02-09"),
	} {
		if got := SpanText(s); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
