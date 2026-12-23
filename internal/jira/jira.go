// Package jira is a minimal Jira Cloud REST v3 client for Clockwork.
package jira

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ProtectedProject is the Jira Product Discovery project holding the EP
// ideas. Clockwork never modifies issues in it.
const ProtectedProject = "EP"

// Client is a Jira Cloud client using basic auth (email + API token).
type Client struct {
	Site  string // e.g. https://inlex.atlassian.net
	Email string
	Token string
	HTTP  *http.Client
}

// New returns a client.
func New(site, email, token string) *Client {
	return &Client{Site: strings.TrimRight(site, "/"), Email: email, Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Issue is the subset of a Jira issue Clockwork shows.
type Issue struct {
	Key            string
	Summary        string
	Status         string
	StatusCategory string // "new", "indeterminate" or "done"
	IssueType      string
	IsEpic         bool
	// IsSubtask marks a step of another task. Subtasks are that task's
	// checklist: they aren't listed, planned or timed themselves.
	IsSubtask bool
	// Subtasks is how many steps are in its checklist, and SubtasksDone how
	// many of those are done.
	Subtasks      int
	SubtasksDone  int
	ProjectKey    string
	ProjectName   string
	ParentKey     string
	ParentSummary string
	ParentIsEpic  bool
	Assignee      string // display name, "" if unassigned
	AssigneeID    string // account id, "" if unassigned
	Updated       time.Time
	Created       time.Time
}

// URL is the issue's browse link.
func (c *Client) URL(key string) string { return c.Site + "/browse/" + key }

// Error is a non-2xx response from Jira.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "Jira rejected the email or API token. Check them in Settings."
	case http.StatusForbidden:
		return "Jira says you don't have permission to do that."
	}
	return fmt.Sprintf("Jira returned %d: %s", e.Status, strings.TrimSpace(e.Body))
}

// Myself checks the credentials and returns the user's display name.
func (c *Client) Myself() (string, error) {
	var me struct {
		AccountID   string `json:"accountId"`
		DisplayName string `json:"displayName"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/myself", nil, &me); err != nil {
		return "", err
	}
	return me.DisplayName, nil
}

type rawIssueType struct {
	Name           string `json:"name"`
	Subtask        bool   `json:"subtask"`
	HierarchyLevel int    `json:"hierarchyLevel"`
}

func (t rawIssueType) isSubtask() bool { return t.Subtask || t.HierarchyLevel < 0 }

type rawIssue struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Updated string `json:"updated"`
		Created string `json:"created"`
		Status  struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		IssueType rawIssueType `json:"issuetype"`
		Project   struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		} `json:"project"`
		Assignee *struct {
			AccountID   string `json:"accountId"`
			DisplayName string `json:"displayName"`
		} `json:"assignee"`
		Parent *struct {
			Key    string `json:"key"`
			Fields struct {
				Summary   string `json:"summary"`
				IssueType struct {
					HierarchyLevel int `json:"hierarchyLevel"`
				} `json:"issuetype"`
			} `json:"fields"`
		} `json:"parent"`
		Subtasks   []rawIssue `json:"subtasks"`
		IssueLinks []struct {
			Inward  *struct{ Key string } `json:"inwardIssue"`
			Outward *struct{ Key string } `json:"outwardIssue"`
		} `json:"issuelinks"`
	} `json:"fields"`
}

func (r rawIssue) issue() Issue {
	f := r.Fields
	is := Issue{
		Key:            r.Key,
		Summary:        f.Summary,
		Status:         f.Status.Name,
		StatusCategory: f.Status.StatusCategory.Key,
		IssueType:      f.IssueType.Name,
		IsEpic:         f.IssueType.HierarchyLevel == 1,
		IsSubtask:      f.IssueType.isSubtask(),
		ProjectKey:     f.Project.Key,
		ProjectName:    f.Project.Name,
	}
	if f.Assignee != nil {
		is.Assignee = f.Assignee.DisplayName
		is.AssigneeID = f.Assignee.AccountID
	}
	if t, err := time.Parse("2006-01-02T15:04:05.000-0700", f.Updated); err == nil {
		is.Updated = t
	}
	if t, err := time.Parse("2006-01-02T15:04:05.000-0700", f.Created); err == nil {
		is.Created = t
	}
	is.Subtasks = len(f.Subtasks)
	for _, s := range f.Subtasks {
		if s.Fields.Status.StatusCategory.Key == "done" {
			is.SubtasksDone++
		}
	}
	if f.Parent != nil {
		is.ParentKey = f.Parent.Key
		is.ParentSummary = f.Parent.Fields.Summary
		is.ParentIsEpic = f.Parent.Fields.IssueType.HierarchyLevel == 1
	}
	return is
}

// Search runs a JQL query and returns every matching issue (up to max).
func (c *Client) Search(jql string, max int) ([]Issue, error) {
	raw, err := c.search(jql, max, "summary", "status", "issuetype", "project", "parent", "updated", "created", "assignee", "subtasks")
	if err != nil {
		return nil, err
	}
	var out []Issue
	for _, r := range raw {
		out = append(out, r.issue())
	}
	return out, nil
}

// search reads up to max issues matching jql, with only the named fields.
func (c *Client) search(jql string, max int, fields ...string) ([]rawIssue, error) {
	var out []rawIssue
	token := ""
	for len(out) < max {
		req := map[string]any{
			"jql":        jql,
			"maxResults": min(100, max-len(out)),
			"fields":     fields,
		}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues        []rawIssue `json:"issues"`
			NextPageToken string     `json:"nextPageToken"`
			IsLast        bool       `json:"isLast"`
		}
		if err := c.do(http.MethodPost, "/rest/api/3/search/jql", req, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Issues...)
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return out, nil
}

// GeneralProject is the Jira space for the team's standing tasks: time that
// isn't project work (meetings, admin, support, leave). Its tasks are left
// open and unassigned, and everyone sees them.
const GeneralProject = "GEN"

// GeneralEpic held the standing tasks before GeneralProject existed. It still
// counts, so tasks not yet moved out of it keep working.
const GeneralEpic = "INS-321"

// Standing reports whether an issue is one of the General standing tasks,
// shared by the whole team.
func (is Issue) Standing() bool {
	return !is.IsEpic && (is.ProjectKey == GeneralProject || is.ParentKey == GeneralEpic)
}

// MyOpenWork returns the current user's open issues outside project EP, plus
// the unassigned General standing tasks. Subtasks are left out.
func (c *Client) MyOpenWork() ([]Issue, error) {
	var is []Issue
	var err error
	// Jira rejects a query naming a project or epic that is gone or that the
	// user can't see, so fall back to asking for less.
	for _, whose := range []string{
		fmt.Sprintf(`(assignee = currentUser() OR ((project = %s OR parent = %s) AND issuetype != Epic AND assignee is EMPTY))`, GeneralProject, GeneralEpic),
		fmt.Sprintf(`(assignee = currentUser() OR (project = %s AND issuetype != Epic AND assignee is EMPTY))`, GeneralProject),
		`assignee = currentUser()`,
	} {
		is, err = c.Search(fmt.Sprintf(`%s AND statusCategory != Done AND project != %s ORDER BY updated DESC`, whose, ProtectedProject), 300)
		if err == nil {
			return withoutSubtasks(is), nil
		}
	}
	return nil, err
}

// teamOpenMax caps how many of the team's open tasks are read.
const teamOpenMax = 2000

// TeamOpenWork returns everyone's open tasks outside project EP, and those
// nobody has. Epics and subtasks are left out.
func (c *Client) TeamOpenWork() ([]Issue, error) {
	is, err := c.Search(fmt.Sprintf(`project != %s AND issuetype != Epic AND statusCategory != Done ORDER BY updated DESC`, ProtectedProject), teamOpenMax)
	return withoutSubtasks(is), err
}

func withoutSubtasks(is []Issue) []Issue {
	return slices.DeleteFunc(is, func(i Issue) bool { return i.IsSubtask })
}

// IssuesByKey returns the named issues (any assignee, any status).
func (c *Client) IssuesByKey(keys []string) ([]Issue, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	quoted := make([]string, 0, len(keys))
	for _, k := range keys {
		if keyRe.MatchString(k) {
			quoted = append(quoted, `"`+k+`"`)
		}
	}
	if len(quoted) == 0 {
		return nil, nil
	}
	// A key that no longer exists makes Jira reject the whole query, so
	// fall back to looking issues up one at a time.
	is, err := c.Search("key in ("+strings.Join(quoted, ",")+")", len(quoted))
	if err == nil {
		return is, nil
	}
	var out []Issue
	for _, q := range quoted {
		one, err := c.Search("key = "+q, 1)
		if err != nil {
			continue
		}
		out = append(out, one...)
	}
	return out, nil
}

// EpicsForEP finds the open delivery epics of an Engineering Project: epics
// outside project EP whose title starts with "EP-n"/"EPn", or that are
// linked to the EP-n idea.
func (c *Client) EpicsForEP(ep int) ([]Issue, error) {
	base := fmt.Sprintf(`project != %s AND issuetype = Epic AND statusCategory != Done AND (summary ~ "\"EP-%d\"" OR summary ~ "\"EP%d\""`, ProtectedProject, ep, ep)
	is, err := c.Search(fmt.Sprintf(`%s OR issue in linkedIssues("%s-%d")) ORDER BY key`, base, ProtectedProject, ep), 50)
	if err != nil {
		// linkedIssues fails if the EP idea doesn't exist; try titles only.
		is, err = c.Search(base+") ORDER BY key", 50)
	}
	return is, err
}

// OpenChildren returns the open, non-epic children of the given epics.
func (c *Client) OpenChildren(epicKeys []string) ([]Issue, error) {
	if len(epicKeys) == 0 {
		return nil, nil
	}
	return c.Search(fmt.Sprintf(`parent in (%s) AND statusCategory != Done ORDER BY updated DESC`, strings.Join(epicKeys, ",")), 200)
}

var keyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]+-\d+$`)

// CreateTask creates a Task under the given epic, assigned to the current
// user, and returns its key.
func (c *Client) CreateTask(epic Issue, summary string) (string, error) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return "", errors.New("the task needs a title")
	}
	if epic.ProjectKey == "" || epic.ProjectKey == ProtectedProject {
		return "", errors.New("tasks can't be created in that project")
	}
	me, err := c.myAccountID()
	if err != nil {
		return "", err
	}
	req := map[string]any{
		"fields": map[string]any{
			"project":   map[string]string{"key": epic.ProjectKey},
			"parent":    map[string]string{"key": epic.Key},
			"issuetype": map[string]string{"name": "Task"},
			"summary":   summary,
			"assignee":  map[string]string{"accountId": me},
		},
	}
	var resp struct {
		Key string `json:"key"`
	}
	if err := c.do(http.MethodPost, "/rest/api/3/issue", req, &resp); err != nil {
		return "", err
	}
	return resp.Key, nil
}

// TransitionTo moves an issue to the named status, if a transition to it
// is available. It returns false when the issue has no such transition.
func (c *Client) TransitionTo(key, projectKey, status string) (bool, error) {
	if projectKey == ProtectedProject || strings.HasPrefix(key, ProtectedProject+"-") {
		return false, errors.New("issues in project EP are never changed")
	}
	var resp struct {
		Transitions []struct {
			ID string `json:"id"`
			To struct {
				Name string `json:"name"`
			} `json:"to"`
		} `json:"transitions"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"/transitions", nil, &resp); err != nil {
		return false, err
	}
	for _, t := range resp.Transitions {
		if strings.EqualFold(t.To.Name, status) {
			body := map[string]any{"transition": map[string]string{"id": t.ID}}
			return true, c.do(http.MethodPost, "/rest/api/3/issue/"+key+"/transitions", body, nil)
		}
	}
	return false, nil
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
	req, err := http.NewRequest(method, c.Site+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.Email, c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach Jira: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Status: resp.StatusCode, Body: string(b)}
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("reading Jira response: %w", err)
		}
	}
	return nil
}
