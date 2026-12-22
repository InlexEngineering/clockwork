package reports

import (
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

var now = time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC)

func wl(who, key, project, summary, parent string, start time.Time, h float64) jira.Worklog {
	return jira.Worklog{Author: who, Key: key, ProjectKey: project, Summary: summary, ParentSummary: parent, ParentIsEpic: true,
		Started: start, Duration: time.Duration(h * float64(time.Hour))}
}

const export = "\ufeffDescription,Duration,Member,Email,Project,Tags,Start date,Start time\n" +
	"secret note,2:00:00,Sam Example,sam@example.com,EP-82-Pumps,-,2026-03-02,09:00:00\n" +
	"x,1:30:00,Sam Example,sam@example.com,EP-82-Pumps,-,2026-03-03,09:00:00\n" +
	"x,1:00:00,Alex Example,a@example.com,Workshop Production Support,-,2026-04-01,09:00:00\n" +
	"x,-,Alex Example,a@example.com,-,-,2026-04-05,09:00:00\n" +
	"x,8:00:00,Alex Example,a@example.com,Annual Leave,-,2026-04-02,09:00:00\n" +
	"x,3:00:00,Alex Example,a@example.com,-,-,2026-04-03,09:00:00\n" +
	"x,4:00:00,Sam Example,sam@example.com,Admin,-,2026-12-21,09:00:00\n" +
	"x,1:00:00,Sam Example,sam@example.com,Admin,-,2025-12-31,09:00:00\n"

func records(t *testing.T) []Record {
	t.Helper()
	dec := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	ws := []jira.Worklog{
		wl("Sam Example", "PMP-2", "PMP", "Import models", "EP-82 Pump upgrade", dec, 5),
		wl("Sam Example", "GEN-10", "GEN", "Support: Production", "General", dec, 2),
		wl("Alex Example", "GEN-13", "GEN", "Support: HSEQ", "General", dec, 1),
		wl("Alex Example", "GEN-3", "GEN", "Meetings", "General", dec, 1),
		wl("Alex Example", "GEN-4", "GEN", "Leave", "General", dec, 8),
	}
	imp, err := ReadToggl(strings.NewReader(export), map[string]bool{PersonDay("sam example", dec): true})
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Years) != 2 || imp.Years[1].Year != 2026 || imp.Years[1].Through != "2026-04-03" {
		t.Fatalf("years = %+v", imp.Years)
	}
	if imp.Leave != 8*time.Hour || imp.Overlap != 4*time.Hour || imp.Kept != 8*time.Hour+30*time.Minute {
		t.Errorf("import = %v leave, %v overlap, %v kept", imp.Leave, imp.Overlap, imp.Kept)
	}
	for _, p := range imp.Years[1].Projects {
		if strings.Contains(p, "Leave") {
			t.Errorf("leave was kept: %q", p)
		}
	}
	return append(FromHistory(&imp.Years[1], time.UTC), FromWorklogs(ws, time.UTC)...)
}

func TestReadTogglRejects(t *testing.T) {
	for _, s := range []string{"", "a,b\n1,2\n", "Member,Project,Start date,Duration\nSam,X,31/12/2026,1:00:00\n", "Member,Project,Start date,Duration\nSam,X,2026-12-31,1.5\n", "Member,Project,Start date,Duration\n"} {
		if _, err := ReadToggl(strings.NewReader(s), nil); err == nil {
			t.Errorf("%q should be refused", s)
		}
	}
}

func TestDepartments(t *testing.T) {
	d := BuildDepartments(records(t), ParsePeriod("year", "2026-05", "", "", now))
	if d.Total != 4*time.Hour || d.Top != "Production" || len(d.Lines) != 2 {
		t.Fatalf("departments = %+v", d)
	}
	p := d.Lines[0]
	if p.Total != 3*time.Hour || p.Share != 75 || p.Steps[3].Total != time.Hour || p.Steps[11].Level != 4 || p.Steps[0].Level != 0 {
		t.Errorf("Production = %+v", p)
	}
}

func TestProjects(t *testing.T) {
	rs := records(t)
	year := ParsePeriod("year", "", "", "", now)
	r := BuildProjects(rs, year, "", "")
	if r.Total != 16*time.Hour+30*time.Minute || len(r.Persons) != 2 || len(r.Lines) != 4 {
		t.Fatalf("projects = %+v", r)
	}
	// Toggl and Jira time on an EP is one line, under Jira's name for it.
	if l := r.Lines[0]; l.ID != "ep-82" || l.Title != "EP-82 Pump upgrade" || l.Total != 8*time.Hour+30*time.Minute {
		t.Errorf("EP-82 = %+v", l)
	}
	if len(r.Chart.Columns) != 12 || r.Chart.Columns[2].Total != 3*time.Hour+30*time.Minute {
		t.Errorf("chart = %+v", r.Chart)
	}
	r = BuildProjects(rs, year, "sam example", "ep-82")
	if r.Total != 8*time.Hour+30*time.Minute || len(r.Lines) != 2 || r.Lines[0].Key != "PMP-2" || r.People != nil || len(r.Projects) != 4 {
		t.Errorf("Sam on EP-82 = %+v", r)
	}
	r = BuildProjects(rs, year, "", "support")
	if r.Total != 4*time.Hour || len(r.Lines) != 2 || len(r.People) != 2 {
		t.Errorf("support = %+v", r)
	}
	r = BuildProjects(rs, ParsePeriod("month", "2026-01", "", "", now), "sam example", "")
	if r.Total != 0 || len(r.Persons) != 1 {
		t.Errorf("an empty month should keep the filter: %+v", r)
	}
}

func TestWeek(t *testing.T) {
	rs := append(records(t), Record{Person: "Sam Example", Kind: EP, Project: "ep-1", Month: monthOf(now), Time: time.Hour}) // Toggl time in the same month
	r := BuildProjects(rs, ParsePeriod("week", "2026-12-23", "", "", now), "", "")
	if r.Total != 9*time.Hour || len(r.Chart.Columns) != 7 || r.Chart.Columns[0].Total != 9*time.Hour || r.Chart.Columns[0].Label != "Mon 21" {
		t.Errorf("week = %+v", r)
	}
	d := BuildDepartments(rs, ParsePeriod("week", "2026-12-14", "", "", now))
	if d.Total != 0 {
		t.Errorf("the week before = %+v", d)
	}
}

func TestPeriods(t *testing.T) {
	for _, tc := range []struct{ kind, at, from, to, title, prev string }{
		{"", "", "", "", "2026", "2025"},
		{"month", "2026-01", "", "", "January 2026", "December 2025"},
		{"quarter", "2026-05", "", "", "April to June 2026", "January to March 2026"},
		{"custom", "", "2025-07", "2026-06", "Jul 2025 to Jun 2026", "Jul 2024 to Jun 2025"},
		{"custom", "", "2026-06", "2026-05", "May to June 2026", "March to April 2026"},
		{"custom", "", "2010-01", "2026-06", "Jul 2024 to Jun 2026", "Jul 2022 to Jun 2024"},
		{"week", "", "", "", "21 to 27 Dec 2026", "14 to 20 Dec 2026"},
		{"week", "2026-01-04", "", "", "29 Dec to 4 Jan 2026", "22 to 28 Dec 2025"},
		{"month", "2026-02-28", "", "", "February 2026", "January 2026"},
		{"year", "nonsense", "", "", "2026", "2025"},
	} {
		p := ParsePeriod(tc.kind, tc.at, tc.from, tc.to, now)
		if p.Title() != tc.title || p.Move(-1).Title() != tc.prev {
			t.Errorf("%+v: got %q, before it %q", tc, p.Title(), p.Move(-1).Title())
		}
	}
}

func TestTogglKind(t *testing.T) {
	for name, want := range map[string]string{
		"-": "none ", "": "none ", "Support - IT": "general ", "Support - HSEQ": "support HSEQ", "Support - Ops General": "support Operations",
		"Support - Other company": "support Other", "Sales": "support Sales & BD", "Production Planning": "support Production", "Meetings": "general ",
	} {
		k, d := togglKind(name)
		if got := string(k) + " " + d; got != want {
			t.Errorf("%q = %q, want %q", name, got, want)
		}
	}
}
