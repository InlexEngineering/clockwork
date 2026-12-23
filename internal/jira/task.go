package jira

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/adf"
)

// Task is what the task popup shows and can change.
type Task struct {
	Key      string
	Summary  string
	Status   string
	Assignee string // display name, "" if nobody has it
	// AssigneeID is the account id of who has it.
	AssigneeID string
	// Standing marks a General task, which stays open and unassigned.
	Standing bool
	Priority string // id, "" if none is set
	// PriorityName is what the priority is called.
	PriorityName string
	// Priorities are the ones to choose from, empty if this task has no
	// priority the user can change.
	Priorities []Priority
	// IsSubtask marks a step of another task, which can't have steps itself.
	IsSubtask bool
	// Subtasks are its checklist, in Jira's order.
	Subtasks []Subtask
	Desc     adf.Doc       // the description, for editing
	DescHTML template.HTML // and for reading
	// CanAssign reports whether the user can change who has it.
	CanAssign bool
	// CanDescribe reports whether the user can change the description.
	CanDescribe bool
}

// Subtask is one step of a task.
type Subtask struct {
	Key, Summary, Status string
	Done                 bool
}

// SubtasksDone is how many of the subtasks are done.
func (t Task) SubtasksDone() int {
	n := 0
	for _, s := range t.Subtasks {
		if s.Done {
			n++
		}
	}
	return n
}

// Priority is one of Jira's priorities.
type Priority struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Person is somebody a task can be assigned to.
type Person struct {
	ID   string
	Name string
}

// TaskEdit is a change to a task. What is nil stays as it is.
type TaskEdit struct {
	Priority    *string // id
	Assignee    *string // account id, "" for nobody
	Description json.RawMessage
}

// Comment is a comment on a task.
type Comment struct {
	Author string
	At     time.Time
	Body   template.HTML
}

// commentsShown is how many of a task's latest comments are read.
const commentsShown = 10

// canChange refuses keys that aren't a task Clockwork may change.
func canChange(key string) error {
	if !keyRe.MatchString(key) {
		return errors.New("that isn't a Jira task")
	}
	if strings.HasPrefix(key, ProtectedProject+"-") {
		return errors.New("issues in project EP are never changed")
	}
	return nil
}

// Task reads a task for editing, and what the user may change on it.
func (c *Client) Task(key string) (Task, error) {
	if err := canChange(key); err != nil {
		return Task{}, err
	}
	var raw struct {
		Fields struct {
			Summary     string          `json:"summary"`
			Description json.RawMessage `json:"description"`
			Priority    *Priority       `json:"priority"`
			Status      struct {
				Name string `json:"name"`
			} `json:"status"`
			Project struct {
				Key string `json:"key"`
			} `json:"project"`
			IssueType rawIssueType `json:"issuetype"`
			Parent    *struct {
				Key string `json:"key"`
			} `json:"parent"`
			Assignee *struct {
				AccountID   string `json:"accountId"`
				DisplayName string `json:"displayName"`
			} `json:"assignee"`
			Subtasks []rawIssue `json:"subtasks"`
		} `json:"fields"`
		EditMeta struct {
			Fields struct {
				Description *struct{} `json:"description"`
				Assignee    *struct{} `json:"assignee"`
				Priority    *struct {
					AllowedValues []Priority `json:"allowedValues"`
				} `json:"priority"`
			} `json:"fields"`
		} `json:"editmeta"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"?fields=summary,issuetype,status,assignee,priority,description,project,parent,subtasks&expand=editmeta", nil, &raw); err != nil {
		return Task{}, err
	}
	f, can := raw.Fields, raw.EditMeta.Fields
	t := Task{Key: key, Summary: f.Summary, Status: f.Status.Name, Desc: adf.Read(f.Description), DescHTML: adf.HTML(f.Description), CanDescribe: can.Description != nil, CanAssign: can.Assignee != nil}
	is := Issue{ProjectKey: f.Project.Key}
	if f.Parent != nil {
		is.ParentKey = f.Parent.Key
	}
	t.Standing, t.IsSubtask = is.Standing(), f.IssueType.isSubtask()
	if f.Assignee != nil {
		t.Assignee, t.AssigneeID = f.Assignee.DisplayName, f.Assignee.AccountID
	}
	for _, r := range f.Subtasks {
		s := r.issue()
		t.Subtasks = append(t.Subtasks, Subtask{Key: s.Key, Summary: s.Summary, Status: s.Status, Done: s.StatusCategory == "done"})
	}
	if f.Priority != nil {
		t.Priority, t.PriorityName = f.Priority.ID, f.Priority.Name
	}
	if can.Priority != nil {
		t.Priorities = can.Priority.AllowedValues
	}
	return t, nil
}

// EditTask changes a task's priority, assignee and description together.
func (c *Client) EditTask(key string, e TaskEdit) error {
	if err := canChange(key); err != nil {
		return err
	}
	fields := map[string]any{}
	if e.Priority != nil {
		fields["priority"] = map[string]string{"id": *e.Priority}
	}
	if e.Assignee != nil {
		fields["assignee"] = nil
		if *e.Assignee != "" {
			fields["assignee"] = map[string]string{"accountId": *e.Assignee}
		}
	}
	if e.Description != nil {
		fields["description"] = e.Description
	}
	if len(fields) == 0 {
		return nil
	}
	return c.do(http.MethodPut, "/rest/api/3/issue/"+key, map[string]any{"fields": fields}, nil)
}

// Statuses returns the statuses a task can be moved to from where it is.
func (c *Client) Statuses(key string) ([]string, error) {
	if err := canChange(key); err != nil {
		return nil, err
	}
	var resp struct {
		Transitions []struct {
			To struct {
				Name string `json:"name"`
			} `json:"to"`
		} `json:"transitions"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"/transitions", nil, &resp); err != nil {
		return nil, err
	}
	var out []string
	for _, t := range resp.Transitions {
		if !slices.Contains(out, t.To.Name) {
			out = append(out, t.To.Name)
		}
	}
	return out, nil
}

// Assignees returns the people a task can be assigned to, by name.
func (c *Client) Assignees(key string) ([]Person, error) {
	if err := canChange(key); err != nil {
		return nil, err
	}
	var users []struct {
		AccountID   string `json:"accountId"`
		AccountType string `json:"accountType"`
		DisplayName string `json:"displayName"`
		Active      bool   `json:"active"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/user/assignable/search?maxResults=200&issueKey="+key, nil, &users); err != nil {
		return nil, err
	}
	var out []Person
	for _, u := range users {
		if u.Active && u.AccountType == "atlassian" { // not apps or customers
			out = append(out, Person{ID: u.AccountID, Name: u.DisplayName})
		}
	}
	slices.SortFunc(out, func(a, b Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// Comments returns a task's latest comments, newest first, and how many it
// has in all.
func (c *Client) Comments(key string) ([]Comment, int, error) {
	if err := canChange(key); err != nil {
		return nil, 0, err
	}
	var resp struct {
		Total    int `json:"total"`
		Comments []struct {
			Author struct {
				DisplayName string `json:"displayName"`
			} `json:"author"`
			Created string          `json:"created"`
			Body    json.RawMessage `json:"body"`
		} `json:"comments"`
	}
	path := "/rest/api/3/issue/" + key + "/comment?orderBy=-created&maxResults=" + strconv.Itoa(commentsShown)
	if err := c.do(http.MethodGet, path, nil, &resp); err != nil {
		return nil, 0, err
	}
	var out []Comment
	for _, r := range resp.Comments {
		at, _ := time.Parse("2006-01-02T15:04:05.000-0700", r.Created)
		out = append(out, Comment{Author: r.Author.DisplayName, At: at, Body: adf.HTML(r.Body)})
	}
	return out, resp.Total, nil
}

// AddComment adds a comment, written the way descriptions are edited.
func (c *Client) AddComment(key, text string) error {
	if err := canChange(key); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("the comment is empty")
	}
	body, err := adf.Doc{}.Write(text)
	if err != nil {
		return err
	}
	return c.do(http.MethodPost, "/rest/api/3/issue/"+key+"/comment", map[string]any{"body": body}, nil)
}
