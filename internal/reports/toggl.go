package reports

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// Import is what was read from a Toggl export.
type Import struct {
	Years   []jira.History // oldest first
	Kept    time.Duration
	Leave   time.Duration // left out because it's leave
	Overlap time.Duration // left out because Jira has time for that person and day
}

// PersonDay names one person's day, for spotting time that is already in Jira.
func PersonDay(person string, day time.Time) string {
	return strings.ToLower(strings.TrimSpace(person)) + "|" + day.Format("2006-01-02")
}

// ReadToggl totals a Toggl detailed report (CSV) by person, project and
// month. Descriptions, emails and times of day aren't kept. Days in inJira
// are left out, so time isn't counted twice.
func ReadToggl(r io.Reader, inJira map[string]bool) (Import, error) {
	var imp Import
	br := bufio.NewReader(r)
	if b, _ := br.Peek(3); string(b) == "\xef\xbb\xbf" {
		br.Discard(3)
	}
	cr := csv.NewReader(br)
	head, err := cr.Read()
	if err != nil {
		return imp, errors.New("that file isn't a CSV")
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	find := func(names ...string) int {
		for _, n := range names {
			if i, ok := col[n]; ok {
				return i
			}
		}
		return -1
	}
	person, project, date, dur := find("member", "user"), find("project"), find("start date"), find("duration")
	if person < 0 || project < 0 || date < 0 || dur < 0 {
		return imp, errors.New("that isn't Toggl's Detailed report: it needs the Member, Project, Start date and Duration columns")
	}

	type cell struct {
		person, project string
		month           int
	}
	totals := map[int]map[cell]time.Duration{}
	through := map[int]string{}
	for line := 2; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return imp, fmt.Errorf("couldn't read line %d of the file", line)
		}
		day, err := time.Parse("2006-01-02", rec[date])
		if err != nil {
			return imp, fmt.Errorf("line %d has the date %q. Set Toggl's date format to YYYY-MM-DD and export again", line, rec[date])
		}
		d, ok := parseHMS(rec[dur])
		if !ok {
			return imp, fmt.Errorf("line %d has the duration %q, which should look like 1:30:00", line, rec[dur])
		}
		if d == 0 {
			continue
		}
		if togglLeave(rec[project]) {
			imp.Leave += d
			continue
		}
		if inJira[PersonDay(rec[person], day)] {
			imp.Overlap += d
			continue
		}
		imp.Kept += d
		y := day.Year()
		if totals[y] == nil {
			totals[y] = map[cell]time.Duration{}
		}
		totals[y][cell{strings.TrimSpace(rec[person]), strings.TrimSpace(rec[project]), int(day.Month())}] += d
		if s := day.Format("2006-01-02"); s > through[y] {
			through[y] = s
		}
	}
	if imp.Kept == 0 {
		return imp, errors.New("there's no time in that file to add")
	}
	for y, cells := range totals {
		h := jira.History{Year: y, Through: through[y]}
		people, projects := map[string]int{}, map[string]int{}
		for c := range cells {
			people[c.person], projects[c.project] = 0, 0
		}
		h.People, h.Projects = index(people), index(projects)
		for c, d := range cells {
			if mins := int(d.Round(time.Minute).Minutes()); mins > 0 {
				h.Rows = append(h.Rows, [4]int{people[c.person], projects[c.project], c.month, mins})
			}
		}
		sort.Slice(h.Rows, func(i, j int) bool {
			a, b := h.Rows[i], h.Rows[j]
			for k := range a {
				if a[k] != b[k] {
					return a[k] < b[k]
				}
			}
			return false
		})
		imp.Years = append(imp.Years, h)
	}
	sort.Slice(imp.Years, func(i, j int) bool { return imp.Years[i].Year < imp.Years[j].Year })
	return imp, nil
}

// index sorts the names and sets each one's place in the list.
func index(m map[string]int) []string {
	var names []string
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	for i, n := range names {
		m[n] = i
	}
	return names
}

// parseHMS reads a duration like 1:30:00. Toggl writes "-" for an entry that
// was stopped the moment it started.
func parseHMS(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return 0, true
	}
	p := strings.Split(s, ":")
	if len(p) != 3 {
		return 0, false
	}
	var n [3]int
	for i := range p {
		v, err := strconv.Atoi(p[i])
		if err != nil || v < 0 {
			return 0, false
		}
		n[i] = v
	}
	return time.Duration(n[0])*time.Hour + time.Duration(n[1])*time.Minute + time.Duration(n[2])*time.Second, true
}
