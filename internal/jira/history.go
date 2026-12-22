package jira

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// historyPrefix starts the name of the property holding a year of time from
// before Clockwork. It's kept on PlanIssue, like the week plans.
const historyPrefix = "clockwork.toggl."

// maxProperty is the longest value Jira accepts for an issue property.
const maxProperty = 32768

// History is a year of time exported from Toggl, as monthly totals. It never
// holds leave.
type History struct {
	Year     int      `json:"year"`
	Through  string   `json:"through"` // the last day with time, 2006-01-02
	SavedBy  string   `json:"savedBy"`
	People   []string `json:"people"`
	Projects []string `json:"projects"` // names as they were in Toggl
	// Rows are person, project (both indexes into the lists above), month
	// (1 to 12) and minutes.
	Rows [][4]int `json:"rows"`
}

func historyPath(year int) string {
	return "/rest/api/3/issue/" + PlanIssue + "/properties/" + url.PathEscape(fmt.Sprintf("%s%d", historyPrefix, year))
}

// History returns a year's time from before Clockwork, or nil if none was
// added.
func (c *Client) History(year int) (*History, error) {
	var p struct {
		Value History `json:"value"`
	}
	err := c.do(http.MethodGet, historyPath(year), nil, &p)
	var je *Error
	if errors.As(err, &je) && je.Status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p.Value, nil
}

// SaveHistory stores a year's time, replacing what was there for that year.
func (c *Client) SaveHistory(h History) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if len(b) > maxProperty {
		return fmt.Errorf("%d has too many people and projects to fit in Jira", h.Year)
	}
	return c.do(http.MethodPut, historyPath(h.Year), h, nil)
}

// DeleteHistory removes a year's time. A year without any counts as removed.
func (c *Client) DeleteHistory(year int) error {
	err := c.do(http.MethodDelete, historyPath(year), nil, nil)
	var je *Error
	if errors.As(err, &je) && je.Status == http.StatusNotFound {
		return nil
	}
	return err
}
