package jira

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// worklogTime is the format Jira uses for a worklog's "started" field.
const worklogTime = "2006-01-02T15:04:05.000-0700"

// AddWorklog logs time on an issue as the current user and returns the new
// worklog's id. The issue's remaining estimate is left alone, and watchers
// aren't notified.
func (c *Client) AddWorklog(key string, start time.Time, d time.Duration) (string, error) {
	if !keyRe.MatchString(key) {
		return "", fmt.Errorf("%q isn't a Jira key", key)
	}
	if key == ProtectedProject || strings.HasPrefix(key, ProtectedProject+"-") {
		return "", errors.New("time can't be logged on EP ideas; log it on a delivery task")
	}
	secs := int(d.Round(time.Minute).Seconds())
	if secs < 60 {
		secs = 60
	}
	body := map[string]any{
		"started":          start.Format(worklogTime),
		"timeSpentSeconds": secs,
	}
	var resp struct {
		ID string `json:"id"`
	}
	path := "/rest/api/3/issue/" + key + "/worklog?adjustEstimate=leave&notifyUsers=false"
	if err := c.do(http.MethodPost, path, body, &resp); err != nil {
		return "", err
	}
	return resp.ID, nil
}

type rawWorklog struct {
	Author struct {
		AccountID string `json:"accountId"`
	} `json:"author"`
	Started          string `json:"started"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
}

// end is when the worklog finished: its start plus the time spent.
func (w rawWorklog) end() (time.Time, bool) {
	t, err := time.Parse(worklogTime, w.Started)
	if err != nil {
		return time.Time{}, false
	}
	return t.Add(time.Duration(w.TimeSpentSeconds) * time.Second), true
}

// MyLastWorklogs returns, for each issue the current user has logged time on
// since the given day, when their latest worklog on it ended. It counts
// worklogs from anywhere: Clockwork, Jira itself, or another tool. Time on a
// subtask counts for the task it belongs to.
func (c *Client) MyLastWorklogs(since time.Time) (map[string]time.Time, error) {
	var me struct {
		AccountID string `json:"accountId"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/myself", nil, &me); err != nil {
		return nil, err
	}
	jql := fmt.Sprintf(`worklogAuthor = currentUser() AND worklogDate >= "%s"`, since.Format("2006-01-02"))
	out := map[string]time.Time{}
	note := func(key string, ws []rawWorklog) {
		for _, w := range ws {
			if w.Author.AccountID != me.AccountID {
				continue
			}
			if end, ok := w.end(); ok && end.After(out[key]) {
				out[key] = end
			}
		}
	}
	token := ""
	for page := 0; page < 10; page++ {
		req := map[string]any{"jql": jql, "maxResults": 100, "fields": []string{"worklog", "issuetype", "parent"}}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues []struct {
				Key    string `json:"key"`
				Fields struct {
					IssueType rawIssueType `json:"issuetype"`
					Parent    *struct {
						Key string `json:"key"`
					} `json:"parent"`
					Worklog struct {
						Total    int          `json:"total"`
						Worklogs []rawWorklog `json:"worklogs"`
					} `json:"worklog"`
				} `json:"fields"`
			} `json:"issues"`
			NextPageToken string `json:"nextPageToken"`
			IsLast        bool   `json:"isLast"`
		}
		if err := c.do(http.MethodPost, "/rest/api/3/search/jql", req, &resp); err != nil {
			return nil, err
		}
		for _, is := range resp.Issues {
			wl := is.Fields.Worklog
			key := is.Key
			if is.Fields.IssueType.isSubtask() && is.Fields.Parent != nil {
				key = is.Fields.Parent.Key // working on a subtask is working on its task
			}
			if wl.Total <= len(wl.Worklogs) {
				note(key, wl.Worklogs)
				continue
			}
			// Search only embeds the first worklogs; read the rest.
			var all struct {
				Worklogs []rawWorklog `json:"worklogs"`
			}
			q := url.Values{"startedAfter": {fmt.Sprint(since.UnixMilli())}, "maxResults": {"5000"}}
			if err := c.do(http.MethodGet, "/rest/api/3/issue/"+is.Key+"/worklog?"+q.Encode(), nil, &all); err != nil {
				return nil, err
			}
			note(key, all.Worklogs)
		}
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return out, nil
}

// MyWorklog is one block of time in Jira, normally the current user's own.
type MyWorklog struct {
	ID       string
	Key      string
	Summary  string // the issue's title; empty from WorklogsOn
	Started  time.Time
	Duration time.Duration
}

type rawMyWorklog struct {
	ID string `json:"id"`
	rawWorklog
}

// myWorklogs turns the worklogs among ws by one person, or by anyone if
// accountID is empty, into MyWorklogs.
func myWorklogs(accountID, key, summary string, ws []rawMyWorklog) []MyWorklog {
	var out []MyWorklog
	for _, w := range ws {
		t, err := time.Parse(worklogTime, w.Started)
		if err != nil || w.ID == "" || (accountID != "" && w.Author.AccountID != accountID) {
			continue
		}
		out = append(out, MyWorklog{ID: w.ID, Key: key, Summary: summary, Started: t,
			Duration: time.Duration(w.TimeSpentSeconds) * time.Second})
	}
	return out
}

// issueWorklogs reads an issue's worklogs that started in [from, to), or all
// of them if from is zero.
func (c *Client) issueWorklogs(key string, from, to time.Time) ([]rawMyWorklog, error) {
	if !keyRe.MatchString(key) {
		return nil, fmt.Errorf("%q isn't a Jira key", key)
	}
	q := url.Values{"maxResults": {"5000"}}
	if !from.IsZero() {
		q.Set("startedAfter", fmt.Sprint(from.UnixMilli()-1))
		q.Set("startedBefore", fmt.Sprint(to.UnixMilli()))
	}
	var all struct {
		Total    int            `json:"total"`
		Worklogs []rawMyWorklog `json:"worklogs"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/issue/"+key+"/worklog?"+q.Encode(), nil, &all); err != nil {
		return nil, err
	}
	if all.Total > len(all.Worklogs) {
		return nil, fmt.Errorf("%s has too many worklogs to read", key)
	}
	return all.Worklogs, nil
}

// MyWorklogs returns the current user's worklogs that started in [from, to),
// wherever they were logged from.
func (c *Client) MyWorklogs(from, to time.Time) ([]MyWorklog, error) {
	me, _, err := c.Me()
	if err != nil {
		return nil, err
	}
	// Jira compares dates in the time zone of the user's Jira profile, which
	// may not be this PC's, so ask for a day more on each side.
	jql := fmt.Sprintf(`worklogAuthor = currentUser() AND worklogDate >= "%s" AND worklogDate <= "%s"`,
		from.AddDate(0, 0, -1).Format("2006-01-02"), to.AddDate(0, 0, 1).Format("2006-01-02"))
	var out []MyWorklog
	token := ""
	for page := 0; page < 10; page++ {
		req := map[string]any{"jql": jql, "maxResults": 100, "fields": []string{"worklog", "summary"}}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues []struct {
				Key    string `json:"key"`
				Fields struct {
					Summary string `json:"summary"`
					Worklog struct {
						Total    int            `json:"total"`
						Worklogs []rawMyWorklog `json:"worklogs"`
					} `json:"worklog"`
				} `json:"fields"`
			} `json:"issues"`
			NextPageToken string `json:"nextPageToken"`
			IsLast        bool   `json:"isLast"`
		}
		if err := c.do(http.MethodPost, "/rest/api/3/search/jql", req, &resp); err != nil {
			return nil, err
		}
		for _, is := range resp.Issues {
			ws := is.Fields.Worklog.Worklogs
			if is.Fields.Worklog.Total > len(ws) {
				// Search only embeds the first worklogs; read the rest.
				if ws, err = c.issueWorklogs(is.Key, from, to); err != nil {
					return nil, err
				}
			}
			for _, w := range myWorklogs(me, is.Key, is.Fields.Summary, ws) {
				if !w.Started.Before(from) && w.Started.Before(to) {
					out = append(out, w)
				}
			}
		}
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return out, nil
}

// WorklogsOn returns every worklog on one issue, whoever logged it. It reads
// the issue itself, so unlike MyWorklogs it doesn't depend on Jira's search
// having caught up, and it fails rather than leave any out.
func (c *Client) WorklogsOn(key string) ([]MyWorklog, error) {
	ws, err := c.issueWorklogs(key, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	return myWorklogs("", key, "", ws), nil
}

// ErrWorklogGone means the worklog isn't in Jira any more: it was deleted
// there, or deleted or moved to another task on another computer.
var ErrWorklogGone = errors.New("it was moved or deleted on another computer or in Jira")

// worklogErr turns Jira's "not found" for a worklog into ErrWorklogGone.
func worklogErr(err error) error {
	var je *Error
	if errors.As(err, &je) && je.Status == http.StatusNotFound {
		return ErrWorklogGone
	}
	return err
}

// UpdateWorklog changes when a worklog started and how long it was. It
// returns ErrWorklogGone if the worklog isn't there.
func (c *Client) UpdateWorklog(key, id string, start time.Time, d time.Duration) error {
	if !keyRe.MatchString(key) || id == "" {
		return fmt.Errorf("%q isn't a Jira key", key)
	}
	secs := int(d.Round(time.Minute).Seconds())
	if secs < 60 {
		secs = 60
	}
	body := map[string]any{"started": start.Format(worklogTime), "timeSpentSeconds": secs}
	path := "/rest/api/3/issue/" + key + "/worklog/" + url.PathEscape(id) + "?adjustEstimate=leave&notifyUsers=false"
	return worklogErr(c.do(http.MethodPut, path, body, nil))
}

// DeleteWorklog removes a worklog. It returns ErrWorklogGone if the worklog
// isn't there.
func (c *Client) DeleteWorklog(key, id string) error {
	if !keyRe.MatchString(key) || id == "" {
		return fmt.Errorf("%q isn't a Jira key", key)
	}
	path := "/rest/api/3/issue/" + key + "/worklog/" + url.PathEscape(id) + "?adjustEstimate=leave&notifyUsers=false"
	return worklogErr(c.do(http.MethodDelete, path, nil, nil))
}

// Worklog is one person's logged time on an issue.
type Worklog struct {
	Key           string
	Summary       string
	ProjectKey    string
	ParentKey     string
	ParentSummary string
	ParentIsEpic  bool
	Author        string // display name
	Started       time.Time
	Duration      time.Duration

	subtask bool // until foldSubtasks has moved it to its task
}

// Leave reports whether the time is leave, from the General space's Leave
// task. Pages the whole team sees leave it out.
func (w Worklog) Leave() bool {
	if w.ProjectKey != GeneralProject && w.ParentKey != GeneralEpic {
		return false
	}
	s := strings.ToLower(w.Summary)
	return strings.Contains(s, "leave") || strings.Contains(s, "holiday")
}

type rawTeamWorklog struct {
	Author struct {
		DisplayName string `json:"displayName"`
	} `json:"author"`
	Started          string `json:"started"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
}

// TeamWorklogs returns everyone's worklogs that started in [from, to), on
// any issue the user can see. Time on a subtask is given as time on the task it
// belongs to.
func (c *Client) TeamWorklogs(from, to time.Time) ([]Worklog, error) {
	jql := fmt.Sprintf(`worklogDate >= "%s" AND worklogDate < "%s"`, from.Format("2006-01-02"), to.Format("2006-01-02"))
	var out []Worklog
	token := ""
	for page := 0; page < 100; page++ {
		req := map[string]any{"jql": jql, "maxResults": 100, "fields": []string{"worklog", "summary", "issuetype", "project", "parent"}}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues []struct {
				Key    string `json:"key"`
				Fields struct {
					Summary   string       `json:"summary"`
					IssueType rawIssueType `json:"issuetype"`
					Project   struct {
						Key string `json:"key"`
					} `json:"project"`
					Parent *struct {
						Key    string `json:"key"`
						Fields struct {
							Summary   string `json:"summary"`
							IssueType struct {
								HierarchyLevel int `json:"hierarchyLevel"`
							} `json:"issuetype"`
						} `json:"fields"`
					} `json:"parent"`
					Worklog struct {
						Total    int              `json:"total"`
						Worklogs []rawTeamWorklog `json:"worklogs"`
					} `json:"worklog"`
				} `json:"fields"`
			} `json:"issues"`
			NextPageToken string `json:"nextPageToken"`
			IsLast        bool   `json:"isLast"`
		}
		if err := c.do(http.MethodPost, "/rest/api/3/search/jql", req, &resp); err != nil {
			return nil, err
		}
		for _, is := range resp.Issues {
			f := is.Fields
			base := Worklog{Key: is.Key, Summary: f.Summary, ProjectKey: f.Project.Key, subtask: f.IssueType.isSubtask() && f.Parent != nil}
			if f.Parent != nil {
				base.ParentKey = f.Parent.Key
				base.ParentSummary = f.Parent.Fields.Summary
				base.ParentIsEpic = f.Parent.Fields.IssueType.HierarchyLevel == 1
			}
			ws := f.Worklog.Worklogs
			if f.Worklog.Total > len(ws) {
				var all struct {
					Worklogs []rawTeamWorklog `json:"worklogs"`
				}
				q := url.Values{
					"startedAfter":  {fmt.Sprint(from.UnixMilli() - 1)},
					"startedBefore": {fmt.Sprint(to.UnixMilli())},
					"maxResults":    {"5000"},
				}
				if err := c.do(http.MethodGet, "/rest/api/3/issue/"+is.Key+"/worklog?"+q.Encode(), nil, &all); err != nil {
					return nil, err
				}
				ws = all.Worklogs
			}
			for _, w := range ws {
				t, err := time.Parse(worklogTime, w.Started)
				if err != nil || t.Before(from) || !t.Before(to) {
					continue
				}
				wl := base
				wl.Author = w.Author.DisplayName
				wl.Started = t
				wl.Duration = time.Duration(w.TimeSpentSeconds) * time.Second
				out = append(out, wl)
			}
		}
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return c.foldSubtasks(out)
}

// foldSubtasks moves time on subtasks to the tasks they belong to, whose own
// parents (the epics) have to be read separately.
func (c *Client) foldSubtasks(ws []Worklog) ([]Worklog, error) {
	var keys []string
	for _, w := range ws {
		if w.subtask && !slices.Contains(keys, w.ParentKey) {
			keys = append(keys, w.ParentKey)
		}
	}
	if len(keys) == 0 {
		return ws, nil
	}
	found, err := c.IssuesByKey(keys)
	if err != nil {
		return nil, err
	}
	tasks := map[string]Issue{}
	for _, is := range found {
		tasks[is.Key] = is
	}
	for i := range ws {
		w := &ws[i]
		if is, ok := tasks[w.ParentKey]; w.subtask && ok {
			w.Key, w.Summary, w.ProjectKey = is.Key, is.Summary, is.ProjectKey
			w.ParentKey, w.ParentSummary, w.ParentIsEpic = is.ParentKey, is.ParentSummary, is.ParentIsEpic
		}
		w.subtask = false
	}
	return ws, nil
}
