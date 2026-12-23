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

// SetSubtaskDone moves a task's subtask to Done, or back to To Do (or, in a
// space without To Do, to another status for work not started).
func (c *Client) SetSubtaskDone(task, key string, done bool) error {
	if err := canChange(key); err != nil {
		return err
	}
	var raw rawIssue
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"?fields=status,issuetype,parent", nil, &raw); err != nil {
		return err
	}
	if raw.Fields.Parent == nil || raw.Fields.Parent.Key != task || !raw.Fields.IssueType.isSubtask() {
		return errors.New("it isn't a subtask of " + task + " any more")
	}
	if (raw.Fields.Status.StatusCategory.Key == "done") == done {
		return nil // somebody else already has
	}
	var resp struct {
		Transitions []struct {
			ID string `json:"id"`
			To struct {
				Name           string `json:"name"`
				StatusCategory struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
		} `json:"transitions"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"/transitions", nil, &resp); err != nil {
		return err
	}
	name := "To Do"
	if done {
		name = "Done"
	}
	id := ""
	for _, t := range resp.Transitions {
		if strings.EqualFold(t.To.Name, name) {
			id = t.ID
			break
		}
		// There's no such second choice for Done: another finished status can
		// mean something else, such as Rejected.
		if id == "" && !done && t.To.StatusCategory.Key == "new" {
			id = t.ID
		}
	}
	if id == "" {
		return errors.New("Jira doesn't allow moving it to " + name + " from the status it has now")
	}
	return c.do(http.MethodPost, "/rest/api/3/issue/"+key+"/transitions", map[string]any{"transition": map[string]string{"id": id}}, nil)
}
