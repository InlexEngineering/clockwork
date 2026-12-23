package jira

import (
	"errors"
	"net/http"
	"strings"
)

// SubtaskType is the id of a space's issue type for subtasks, or "" if the
// space has none.
func (c *Client) SubtaskType(space string) (string, error) {
	if err := canChange(space + "-1"); err != nil {
		return "", err
	}
	var resp struct {
		IssueTypes []struct {
			ID      string `json:"id"`
			Subtask bool   `json:"subtask"`
		} `json:"issueTypes"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/createmeta/"+space+"/issuetypes?maxResults=200", nil, &resp); err != nil {
		return "", err
	}
	for _, t := range resp.IssueTypes {
		if t.Subtask {
			return t.ID, nil
		}
	}
	return "", nil
}

// AddSubtask adds a step to a task's checklist, assigned to nobody.
func (c *Client) AddSubtask(key, summary string) error {
	if err := canChange(key); err != nil {
		return err
	}
	if summary = strings.TrimSpace(summary); summary == "" {
		return errors.New("the subtask needs a title")
	}
	space, _, _ := strings.Cut(key, "-")
	id, err := c.SubtaskType(space)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("this Jira space has no subtasks")
	}
	return c.do(http.MethodPost, "/rest/api/3/issue", map[string]any{"fields": map[string]any{
		"project":   map[string]string{"key": space},
		"parent":    map[string]string{"key": key},
		"issuetype": map[string]string{"id": id},
		"summary":   summary,
	}}, nil)
}
