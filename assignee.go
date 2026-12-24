package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

// The assignee filter on Tasks. The user's own tasks are what the page shows
// unless they pick somebody else, so everyone's are only read from Jira when
// the filter menu is opened.

// teamOpenCacheFor is how long everyone's open tasks are reused. It takes
// Jira a few seconds to list them all.
const teamOpenCacheFor = 5 * time.Minute

// Choices of the assignee filter that aren't a person.
const (
	whoNobody   = "none"
	whoEveryone = "all"
)

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Open int    `json:"open"`
}

type peopleReply struct {
	Error      string   `json:"error,omitempty"`
	People     []person `json:"people"`
	Unassigned int      `json:"unassigned"`
}

func (a *app) cachedTeamOpen(jc config.Jira) ([]jira.Issue, error) {
	a.mu.Lock()
	is, at := a.teamOpen, a.teamAt
	a.mu.Unlock()
	if is != nil && a.now().Sub(at) < teamOpenCacheFor {
		return is, nil
	}
	is, err := a.newJira(jc).TeamOpenWork()
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.teamOpen, a.teamAt = is, a.now()
	a.keepSubtaskCounts(is)
	a.keepEpics(is)
	a.mu.Unlock()
	return is, nil
}

// myID is the user's Jira account id, going by their own tasks.
func myID(mine []jira.Issue) string {
	for _, is := range mine {
		if is.AssigneeID != "" {
			return is.AssigneeID
		}
	}
	return ""
}

// assignedTo picks the tasks of one choice of the filter, and names it. The
// General standing tasks have no assignee, but they aren't waiting for one.
func assignedTo(issues []jira.Issue, who string) ([]jira.Issue, string) {
	switch who {
	case whoEveryone:
		return issues, "Everyone"
	case whoNobody:
		var out []jira.Issue
		for _, is := range issues {
			if is.AssigneeID == "" && !is.Standing() {
				out = append(out, is)
			}
		}
		return out, "Unassigned"
	}
	var out []jira.Issue
	name := "Someone with no open tasks"
	for _, is := range issues {
		if is.AssigneeID == who {
			out = append(out, is)
			name = is.Assignee
		}
	}
	return out, name
}

// handleTasksPeople answers with the teammates who have open tasks.
func (a *app) handleTasksPeople(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	out := a.people()
	if err := json.NewEncoder(w).Encode(out); err != nil {
		log.Printf("assignees: %v", err)
	}
}

func (a *app) people() peopleReply {
	out := peopleReply{People: []person{}}
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		out.Error = "Set up Jira in Settings first."
		return out
	}
	mine, err := a.cachedIssues(jc, false)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	team, err := a.cachedTeamOpen(jc)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	me, at := myID(mine), map[string]int{}
	for _, is := range team {
		switch {
		case is.AssigneeID == "":
			if !is.Standing() {
				out.Unassigned++
			}
		case is.AssigneeID != me:
			i, ok := at[is.AssigneeID]
			if !ok {
				i = len(out.People)
				at[is.AssigneeID] = i
				out.People = append(out.People, person{ID: is.AssigneeID, Name: is.Assignee})
			}
			out.People[i].Open++
		}
	}
	sort.Slice(out.People, func(i, j int) bool {
		return strings.ToLower(out.People[i].Name) < strings.ToLower(out.People[j].Name)
	})
	return out
}
