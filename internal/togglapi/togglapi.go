// Package togglapi makes the few Toggl Track API v9 calls Clockwork needs:
// starting and stopping a timer. Reads come from Toggl Desktop's local
// database instead (see package toggldesktop), because the free plan's API
// quota is very small.
package togglapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultBaseURL is the Toggl Track API v9 root.
const DefaultBaseURL = "https://api.track.toggl.com/api/v9"

// Client is a minimal Toggl Track API client.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client

	calls atomic.Int64
}

// New returns a client for the given API token.
func New(token string) *Client {
	return &Client{BaseURL: DefaultBaseURL, Token: token, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// Calls returns how many API calls this client has made since start-up,
// so the page can show how much of the quota Clockwork is using.
func (c *Client) Calls() int64 { return c.calls.Load() }

// Error is a non-2xx response from Toggl.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string {
	if e.Status == http.StatusTooManyRequests || e.Status == http.StatusPaymentRequired {
		return "Toggl's API limit was reached. Try again later, or start the timer in Toggl Desktop."
	}
	return fmt.Sprintf("Toggl returned %d: %s", e.Status, strings.TrimSpace(e.Body))
}

// TimeEntry is the subset of Toggl's time entry we use.
type TimeEntry struct {
	ID          int64  `json:"id"`
	WorkspaceID int64  `json:"workspace_id"`
	ProjectID   *int64 `json:"project_id"`
	Description string `json:"description"`
	Start       string `json:"start"`
	Duration    int64  `json:"duration"`
}

// Start creates a running time entry. projectID 0 means no project.
func (c *Client) Start(workspaceID, projectID int64, description string, now time.Time) (*TimeEntry, error) {
	body := map[string]any{
		"created_with": "clockwork",
		"description":  description,
		"workspace_id": workspaceID,
		"start":        now.UTC().Format(time.RFC3339),
		"duration":     -1,
	}
	if projectID != 0 {
		body["project_id"] = projectID
	}
	var te TimeEntry
	err := c.do(http.MethodPost, fmt.Sprintf("/workspaces/%d/time_entries", workspaceID), body, &te)
	return &te, err
}

// Stop stops a running time entry.
func (c *Client) Stop(workspaceID, entryID int64) error {
	return c.do(http.MethodPatch, fmt.Sprintf("/workspaces/%d/time_entries/%d/stop", workspaceID, entryID), nil, nil)
}

// SetDescription sets the description of several of the user's time
// entries in one call per 100 entries, using Toggl's bulk edit. Toggl
// applies bulk edits entry by entry, so it returns the ids that failed.
func (c *Client) SetDescription(workspaceID int64, ids []int64, description string) (failed map[int64]string, err error) {
	failed = map[int64]string{}
	for len(ids) > 0 {
		n := min(100, len(ids))
		chunk := ids[:n]
		ids = ids[n:]
		parts := make([]string, len(chunk))
		for i, id := range chunk {
			parts[i] = strconv.FormatInt(id, 10)
		}
		ops := []map[string]any{{"op": "replace", "path": "/description", "value": description}}
		var resp struct {
			Success []int64 `json:"success"`
			Failure []struct {
				ID      int64  `json:"id"`
				Message string `json:"message"`
			} `json:"failure"`
		}
		path := fmt.Sprintf("/workspaces/%d/time_entries/%s", workspaceID, strings.Join(parts, ","))
		if err := c.do(http.MethodPatch, path, ops, &resp); err != nil {
			for _, id := range chunk {
				failed[id] = err.Error()
			}
			for _, id := range ids {
				failed[id] = "not attempted after an earlier error"
			}
			return failed, err
		}
		for _, f := range resp.Failure {
			failed[f.ID] = f.Message
		}
	}
	return failed, nil
}

// Current returns the running time entry, or nil if none is running. Only
// used when Toggl Desktop has not synced the running entry's id yet.
func (c *Client) Current() (*TimeEntry, error) {
	var te *TimeEntry
	err := c.do(http.MethodGet, "/me/time_entries/current", nil, &te)
	return te, err
}

func (c *Client) do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.Token, "api_token")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.calls.Add(1)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach Toggl: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Status: resp.StatusCode, Body: string(b)}
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("reading Toggl response: %w", err)
		}
	}
	return nil
}
