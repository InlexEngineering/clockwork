package reports

import (
	"testing"
	"time"
)

func TestActivity(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	jira := func(ep string, at time.Time, h int) Record {
		return Record{Person: "Sam Example", Kind: EP, Project: ep, Title: ep, Key: "X-1", Month: monthOf(at), Day: at, Time: time.Duration(h) * time.Hour}
	}
	toggl := Record{Person: "Alex Example", Kind: EP, Project: "ep-1", Title: "old name", Month: day(3, 1), Time: 100 * time.Hour}
	rs := []Record{
		toggl,
		jira("ep-1", day(12, 1), 1), jira("ep-1", day(12, 1), 1), jira("ep-1", day(12, 22), 4),
		jira("ep-2", day(12, 8), 3), jira("ep-3", day(12, 22), 1),
		{Person: "Kim Example", Kind: General, Project: "general", Key: "GEN-3", Month: day(12, 1), Day: day(12, 1), Time: time.Hour},
	}
	period := func(kind string) Period { return ParsePeriod(kind, "", "", "", now) }

	a := BuildActivity(rs, period("month"), "", now)
	if a.Unit != "day" || len(a.Steps) != 31 || a.Total != 10*time.Hour || a.NoToggl {
		t.Errorf("month: %s, %d steps, %v, NoToggl %v", a.Unit, len(a.Steps), a.Total, a.NoToggl)
	}
	if len(a.Rows) != 3 || a.Rows[0].ID != "ep-1" || a.Rows[1].ID != "ep-3" || a.Rows[2].ID != "ep-2" {
		t.Fatalf("the most recently worked on should come first: %+v", a.Rows)
	}
	if c := a.Rows[0].Cells; c[0].Total != 2*time.Hour || c[0].Level != 2 || c[21].Level != 4 || c[1].Level != 0 {
		t.Errorf("cells: %+v", c)
	}
	if a.Steps[0].Label != "1" || a.Steps[1].Label != "" || a.Steps[7].Label != "8" || a.Steps[21].Future || !a.Steps[22].Future {
		t.Errorf("steps: %+v", a.Steps)
	}

	a = BuildActivity(rs, period("year"), "", now)
	if a.Unit != "month" || len(a.Steps) != 12 || a.Total != 110*time.Hour || a.Rows[0].Title != "ep-1" || a.Rows[0].Cells[2].Level != 4 {
		t.Errorf("a year with Toggl time: %s, %v, %+v", a.Unit, a.Total, a.Rows)
	}
	if len(a.Persons) != 2 {
		t.Errorf("people without EP time shouldn't be listed: %+v", a.Persons)
	}

	a = BuildActivity(rs, period("year"), "SAM example", now)
	if a.Unit != "week" || len(a.Steps) != 53 || a.Total != 10*time.Hour || a.Person != "sam example" {
		t.Errorf("a year without Toggl time: %s, %d steps, %v", a.Unit, len(a.Steps), a.Total)
	}
	if s := a.Steps; s[0].Label != "Jan" || s[0].Title != "1 to 4 Jan 2026" || s[4].Label != "Feb" || s[52].Title != "28 to 31 Dec 2026" {
		t.Errorf("weeks: %+v", s)
	}

	a = BuildActivity(append(rs, Record{Person: "Alex Example", Kind: EP, Project: "ep-9", Month: day(11, 1), Time: time.Hour}), period("quarter"), "", now)
	if a.Unit != "week" || !a.NoToggl || a.Total != 10*time.Hour || len(a.Rows) != 3 {
		t.Errorf("a quarter: %s, NoToggl %v, %v", a.Unit, a.NoToggl, a.Total)
	}
	if a = BuildActivity(rs, period("week"), "", now); a.Unit != "day" || len(a.Steps) != 7 || a.Total != 5*time.Hour || a.Steps[1].Label != "Tue 22" {
		t.Errorf("a week: %+v", a)
	}
	if a = BuildActivity(rs, ParsePeriod("custom", "", "2025-06", "2026-12", now), "sam example", now); a.Unit != "month" || len(a.Steps) != 19 {
		t.Errorf("over a year: %s, %d steps", a.Unit, len(a.Steps))
	}
}

func TestShadeIgnoresOutliers(t *testing.T) {
	rows := []ActivityRow{{Cells: []Cell{{Total: 240 * time.Hour}, {Total: 6 * time.Hour}, {Total: 3 * time.Hour}, {Total: time.Hour}, {}}}}
	shade(rows)
	for i, want := range []int{4, 3, 2, 1, 0} {
		if got := rows[0].Cells[i].Level; got != want {
			t.Errorf("square %d has level %d, want %d", i, got, want)
		}
	}
}
