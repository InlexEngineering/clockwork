package jira

import (
	"errors"
	"net/http"
	"strings"
)

// EPs returns the Engineering Projects that aren't done. They are only read.
func (c *Client) EPs() ([]Issue, error) {
	return c.Search("project = "+ProtectedProject+" AND statusCategory != Done ORDER BY key DESC", 500)
}

// myAccountID returns the current user's Jira account id.
func (c *Client) myAccountID() (string, error) {
	var me struct {
		AccountID string `json:"accountId"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/myself", nil, &me); err != nil {
		return "", err
	}
	if me.AccountID == "" {
		return "", errors.New("Jira didn't say which account this is")
	}
	return me.AccountID, nil
}

// AssignToMe makes the current user an issue's assignee.
func (c *Client) AssignToMe(key string) error {
	if !keyRe.MatchString(key) {
		return errors.New("that isn't a Jira task")
	}
	if strings.HasPrefix(key, ProtectedProject+"-") {
		return errors.New("issues in project EP are never changed")
	}
	id, err := c.myAccountID()
	if err != nil {
		return err
	}
	return c.do(http.MethodPut, "/rest/api/3/issue/"+key+"/assignee", map[string]string{"accountId": id}, nil)
}

// Unassign leaves an issue with nobody assigned, for a task that isn't
// the user's to do.
func (c *Client) Unassign(key string) error {
	if !keyRe.MatchString(key) {
		return errors.New("that isn't a Jira task")
	}
	if strings.HasPrefix(key, ProtectedProject+"-") {
		return errors.New("issues in project EP are never changed")
	}
	return c.do(http.MethodPut, "/rest/api/3/issue/"+key+"/assignee", map[string]any{"accountId": nil}, nil)
}
