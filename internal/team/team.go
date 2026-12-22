// Package team builds the Team screen: where the team's logged time went in
// a week, by person, by Engineering Project (EP) and by task, from everyone's
// Jira worklogs. Leave isn't shown.
package team

import (
	"sort"
	"strconv"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// TopTasks is how many tasks the task list shows.
const TopTasks = 15

// Person is one teammate's week.
type Person struct {
	Name  string
	Days  [7]time.Duration // Monday first
	Total time.Duration
}

// Share is one person's part of a project or task.
type Share struct {
	Name  string
	Total time.Duration
}

// Project is the week's time on one EP (or epic, or project without one).
type Project struct {
	ID     string
	Title  string
	EP     int
	Total  time.Duration
	Width  float64 // bar width, percent of the biggest project
	People []Share // biggest first
}

// Task is the week's time on one task.
type Task struct {
	Key     string
	Summary string
	Project string // the project title it's counted under
	Total   time.Duration
	People  []Share
}

// Report is everything the Team screen shows.
type Report struct {
	WeekStart time.Time
	Days      [7]time.Time
	DayTotals [7]time.Duration
	People    []Person  // most time first
	Projects  []Project // most time first
	Tasks     []Task    // most time first, at most TopTasks
	MoreTasks int       // tasks left out of Tasks
	Total     time.Duration
}

// Build totals worklogs for the week starting at weekStart (a Monday at
// midnight, local time).
func Build(ws []jira.Worklog, weekStart time.Time) Report {
	r := Report{WeekStart: weekStart}
	for i := range r.Days {
		r.Days[i] = weekStart.AddDate(0, 0, i)
	}
	people := map[string]*Person{}
	projects := map[string]*Project{}
	projPeople := map[string]map[string]time.Duration{}
	tasks := map[string]*Task{}
	taskPeople := map[string]map[string]time.Duration{}
	for _, w := range ws {
		if w.Leave() {
			continue // everyone sees this page, and leave is private
		}
		day := -1
		st := w.Started.In(weekStart.Location())
		for i, d := range r.Days {
			if st.Year() == d.Year() && st.YearDay() == d.YearDay() {
				day = i
			}
		}
		if day < 0 {
			continue
		}
		name := w.Author
		if name == "" {
			name = "Someone"
		}
		r.Total += w.Duration
		r.DayTotals[day] += w.Duration

		p := people[name]
		if p == nil {
			p = &Person{Name: name}
			people[name] = p
		}
		p.Days[day] += w.Duration
		p.Total += w.Duration

		id, title, ep := projectOf(w)
		pr := projects[id]
		if pr == nil {
			pr = &Project{ID: id, Title: title, EP: ep}
			projects[id] = pr
			projPeople[id] = map[string]time.Duration{}
		}
		pr.Total += w.Duration
		projPeople[id][name] += w.Duration

		t := tasks[w.Key]
		if t == nil {
			t = &Task{Key: w.Key, Summary: w.Summary, Project: title}
			tasks[w.Key] = t
			taskPeople[w.Key] = map[string]time.Duration{}
		}
		t.Total += w.Duration
		taskPeople[w.Key][name] += w.Duration
	}

	for _, p := range people {
		r.People = append(r.People, *p)
	}
	sort.Slice(r.People, func(i, j int) bool {
		if r.People[i].Total != r.People[j].Total {
			return r.People[i].Total > r.People[j].Total
		}
		return r.People[i].Name < r.People[j].Name
	})

	var max time.Duration
	for id, pr := range projects {
		pr.People = shares(projPeople[id])
		if pr.Total > max {
			max = pr.Total
		}
		r.Projects = append(r.Projects, *pr)
	}
	for i := range r.Projects {
		r.Projects[i].Width = 100 * float64(r.Projects[i].Total) / float64(max)
	}
	sort.Slice(r.Projects, func(i, j int) bool {
		if r.Projects[i].Total != r.Projects[j].Total {
			return r.Projects[i].Total > r.Projects[j].Total
		}
		return r.Projects[i].Title < r.Projects[j].Title
	})

	for k, t := range tasks {
		t.People = shares(taskPeople[k])
		r.Tasks = append(r.Tasks, *t)
	}
	sort.Slice(r.Tasks, func(i, j int) bool {
		if r.Tasks[i].Total != r.Tasks[j].Total {
			return r.Tasks[i].Total > r.Tasks[j].Total
		}
		return r.Tasks[i].Key < r.Tasks[j].Key
	})
	if len(r.Tasks) > TopTasks {
		r.MoreTasks = len(r.Tasks) - TopTasks
		r.Tasks = r.Tasks[:TopTasks]
	}
	return r
}

// projectOf says which line of the project list a worklog counts under: its
// EP (all of an EP's delivery epics together), else its epic, else its Jira
// project.
func projectOf(w jira.Worklog) (id, title string, ep int) {
	if n := today.EPNumber(w.ParentSummary); n != 0 {
		return "ep-" + strconv.Itoa(n), w.ParentSummary, n
	}
	if w.ParentIsEpic && w.ParentKey != "" {
		return "epic-" + w.ParentKey, w.ParentSummary, 0
	}
	return "project-" + w.ProjectKey, w.ProjectKey + " (not under an epic)", 0
}

func shares(m map[string]time.Duration) []Share {
	out := make([]Share, 0, len(m))
	for n, d := range m {
		out = append(out, Share{Name: n, Total: d})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Name < out[j].Name
	})
	return out
}
