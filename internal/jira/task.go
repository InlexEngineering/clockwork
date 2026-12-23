package jira

import (
	"encoding/json"
	"errors"
	"net/http"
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
	Assignee string
	Priority string // id, "" if none is set
	// Priorities are the ones to choose from, empty if this task has no
	// priority the user can change.
	Priorities []Priority
	Desc       adf.Doc
	// CanDescribe reports whether the user can change the description.
	CanDescribe bool
}

// Priority is one of Jira's priorities.
type Priority struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TaskEdit is a change to a task. What is nil stays as it is.
type TaskEdit struct {
	Priority    *string // id
	Description json.RawMessage
}

// Comment is a comment on a task.
type Comment struct {
	Author string
	At     time.Time
	Text   string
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
			Assignee *struct {
				DisplayName string `json:"displayName"`
			} `json:"assignee"`
		} `json:"fields"`
		EditMeta struct {
			Fields struct {
				Description *struct{} `json:"description"`
				Priority    *struct {
					AllowedValues []Priority `json:"allowedValues"`
				} `json:"priority"`
			} `json:"fields"`
		} `json:"editmeta"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"?fields=summary,status,assignee,priority,description&expand=editmeta", nil, &raw); err != nil {
		return Task{}, err
	}
	f, can := raw.Fields, raw.EditMeta.Fields
	t := Task{Key: key, Summary: f.Summary, Status: f.Status.Name, Desc: adf.Read(f.Description), CanDescribe: can.Description != nil}
	if f.Assignee != nil {
		t.Assignee = f.Assignee.DisplayName
	}
	if f.Priority != nil {
		t.Priority = f.Priority.ID
	}
	if can.Priority != nil {
		t.Priorities = can.Priority.AllowedValues
	}
	return t, nil
}

// EditTask changes a task's priority, description or both.
func (c *Client) EditTask(key string, e TaskEdit) error {
	if err := canChange(key); err != nil {
		return err
	}
	fields := map[string]any{}
	if e.Priority != nil {
		fields["priority"] = map[string]string{"id": *e.Priority}
	}
	if e.Description != nil {
		fields["description"] = e.Description
	}
	if len(fields) == 0 {
		return nil
	}
	return c.do(http.MethodPut, "/rest/api/3/issue/"+key, map[string]any{"fields": fields}, nil)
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
		out = append(out, Comment{Author: r.Author.DisplayName, At: at, Text: ADFText(r.Body)})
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
