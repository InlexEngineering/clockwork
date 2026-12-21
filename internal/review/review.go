// Package review builds the end-of-day Review screen: a day's Toggl
// entries grouped by Jira key, by Engineering Project (EP), and other time,
// and the plan of Jira and Toggl changes that follows from the user's
// answers.
package review

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/today"
	"github.com/InlexEngineering/clockwork/internal/toggldesktop"
)

// Group kinds.
const (
	Keyed = "keyed" // entries whose description starts with a Jira key
	EP    = "ep"    // untagged entries on an EP's Toggl project
	Other = "other" // everything else (meetings, admin, no project...)
)

// Statuses the user can move a task to from the Review screen.
var Statuses = []string{"In Progress", "On Hold", "Done"}

// Group is one card on the Review screen.
type Group struct {
	ID       string // stable form id: "key-ins-319", "ep-82", "other-hr"
	Kind     string
	Title    string
	Key      string // Keyed groups
	EP       int    // EP groups
	Entries  []toggldesktop.Entry
	Total    time.Duration
	Taggable []toggldesktop.Entry // EP groups: entries that can be tagged
	Unsynced int                  // entries Toggl Desktop hasn't synced yet
	Running  bool                 // includes the running entry
}

// Build groups one day's entries. Entries already tagged with a Jira key
// go under that key; untagged entries on an EP project go under the EP;
// the rest is "other" time, shown for completeness only.
func Build(entries []toggldesktop.Entry) []Group {
	byID := map[string]*Group{}
	var order []string
	get := func(id, kind, title string) *Group {
		g, ok := byID[id]
		if !ok {
			g = &Group{ID: id, Kind: kind, Title: title}
			byID[id] = g
			order = append(order, id)
		}
		return g
	}
	for _, e := range entries {
		var g *Group
		if key := today.KeyOf(e.Description); key != "" {
			g = get("key-"+strings.ToLower(key), Keyed, key)
			g.Key = key
		} else if ep := today.EPNumber(e.ProjectName); ep != 0 {
			g = get(fmt.Sprintf("ep-%d", ep), EP, e.ProjectName)
			g.EP = ep
			switch {
			case e.Running:
				// Leave the running entry alone until it's stopped.
			case e.ServerID == 0:
				g.Unsynced++
			default:
				g.Taggable = append(g.Taggable, e)
			}
		} else {
			name := e.ProjectName
			if name == "" {
				name = "No project"
			}
			g = get("other-"+slug(name), Other, name)
		}
		g.Entries = append(g.Entries, e)
		g.Total += e.Duration
		g.Running = g.Running || e.Running
	}

	out := make([]Group, 0, len(order))
	for _, id := range order {
		g := byID[id]
		sort.Slice(g.Entries, func(i, j int) bool { return g.Entries[i].Start.Before(g.Entries[j].Start) })
		sort.Slice(g.Taggable, func(i, j int) bool { return g.Taggable[i].Start.Before(g.Taggable[j].Start) })
		out = append(out, *g)
	}
	kindRank := map[string]int{EP: 0, Keyed: 1, Other: 2}
	sort.SliceStable(out, func(i, j int) bool {
		if kindRank[out[i].Kind] != kindRank[out[j].Kind] {
			return kindRank[out[i].Kind] < kindRank[out[j].Kind]
		}
		return out[i].Total > out[j].Total
	})
	return out
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// Lookup is the Jira data a plan is checked against.
type Lookup struct {
	// Candidates are the open tasks that may be picked for each EP group.
	Candidates map[string][]jira.Issue
	// Epics are the delivery epics a new task may be created under, per EP group.
	Epics map[string][]jira.Issue
	// Issues holds the Jira issues of the Keyed groups, by key.
	Issues map[string]jira.Issue
}

// Choice is the user's answer for one group.
type Choice struct {
	Task   string // a task key, "new", or "" to skip
	Title  string // new task title
	Epic   string // new task epic
	Status string // "" to leave the status alone
}

// NewTask is the Task value meaning "create a new task".
const NewTask = "new"

// Action kinds.
const (
	Create     = "create"
	Transition = "transition"
	Tag        = "tag"
)

// Action is one change Apply will make.
type Action struct {
	Kind    string
	GroupID string
	Key     string // "" for a task that Apply creates first
	Title   string // task title
	Epic    jira.Issue
	Project string // project key of the task
	From    string // current status, for transitions
	Status  string // target status, for transitions
	// Tag: the entries and the description they get. NewDesc has
	// "{KEY}" in place of the key when the task is created by Apply.
	EntryIDs []int64
	NewDesc  string
	Duration time.Duration
}

// KeyPlaceholder stands for the key of a task Apply creates.
const KeyPlaceholder = "{KEY}"

// Plan turns the user's choices into the list of changes, checking every
// choice against what's on the screen. Problems are returned per group id.
func Plan(groups []Group, choices map[string]Choice, lk Lookup) ([]Action, map[string]string) {
	var creates, transitions, tags []Action
	problems := map[string]string{}
	for _, g := range groups {
		c := choices[g.ID]
		if c.Status != "" && !validStatus(c.Status) {
			problems[g.ID] = "Unknown status " + c.Status
			continue
		}
		switch g.Kind {
		case Keyed:
			is, ok := lk.Issues[g.Key]
			if c.Status == "" {
				continue
			}
			if !ok {
				problems[g.ID] = g.Key + " wasn't found in Jira, so its status can't be changed."
				continue
			}
			if is.ProjectKey == jira.ProtectedProject {
				problems[g.ID] = "Issues in project EP are never changed."
				continue
			}
			if !strings.EqualFold(is.Status, c.Status) {
				transitions = append(transitions, Action{Kind: Transition, GroupID: g.ID, Key: is.Key, Title: is.Summary, Project: is.ProjectKey, From: is.Status, Status: c.Status})
			}

		case EP:
			if c.Task == "" {
				continue
			}
			var task jira.Issue
			if c.Task == NewTask {
				title := strings.TrimSpace(c.Title)
				if title == "" {
					problems[g.ID] = "Give the new task a title."
					continue
				}
				var epic *jira.Issue
				for _, e := range lk.Epics[g.ID] {
					if e.Key == c.Epic || (c.Epic == "" && len(lk.Epics[g.ID]) == 1) {
						e := e
						epic = &e
					}
				}
				if epic == nil {
					problems[g.ID] = "Pick the epic to create the task under."
					continue
				}
				task = jira.Issue{Summary: title, ProjectKey: epic.ProjectKey, Status: "To Do"}
				creates = append(creates, Action{Kind: Create, GroupID: g.ID, Title: title, Epic: *epic, Project: epic.ProjectKey})
			} else {
				found := false
				for _, t := range lk.Candidates[g.ID] {
					if t.Key == c.Task {
						task, found = t, true
					}
				}
				if !found {
					problems[g.ID] = c.Task + " isn't one of this EP's open tasks."
					continue
				}
			}
			if task.ProjectKey == jira.ProtectedProject {
				problems[g.ID] = "Issues in project EP are never changed."
				continue
			}
			if c.Status != "" && !strings.EqualFold(task.Status, c.Status) {
				transitions = append(transitions, Action{Kind: Transition, GroupID: g.ID, Key: task.Key, Title: task.Summary, Project: task.ProjectKey, From: task.Status, Status: c.Status})
			}
			tags = append(tags, tagActions(g, task)...)
		}
	}
	return append(append(creates, transitions...), tags...), problems
}

// tagActions groups a group's taggable entries by the description they'll
// get, so entries sharing a description are updated in one Toggl call.
func tagActions(g Group, task jira.Issue) []Action {
	key := task.Key
	if key == "" {
		key = KeyPlaceholder
	}
	byDesc := map[string]*Action{}
	var order []string
	for _, e := range g.Taggable {
		d := strings.TrimSpace(e.Description)
		if d == "" {
			d = task.Summary
		}
		desc := key + " " + d
		a, ok := byDesc[desc]
		if !ok {
			a = &Action{Kind: Tag, GroupID: g.ID, Key: task.Key, Title: task.Summary, Project: task.ProjectKey, NewDesc: desc}
			byDesc[desc] = a
			order = append(order, desc)
		}
		a.EntryIDs = append(a.EntryIDs, e.ServerID)
		a.Duration += e.Duration
	}
	out := make([]Action, 0, len(order))
	for _, d := range order {
		out = append(out, *byDesc[d])
	}
	return out
}

func validStatus(s string) bool {
	for _, v := range Statuses {
		if v == s {
			return true
		}
	}
	return false
}

// TogglCalls is how many Toggl API calls applying the plan will make.
func TogglCalls(actions []Action) int {
	n := 0
	for _, a := range actions {
		if a.Kind == Tag {
			n += (len(a.EntryIDs) + 99) / 100
		}
	}
	return n
}
