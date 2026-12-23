package jira

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The Jira Product Discovery fields that hold when an EP starts and when it
// should be finished. Each is a span, because a date can be picked as a day,
// a month or a quarter.
const (
	StartField  = "Project start"
	TargetField = "Project target"
)

// Span is a day, month or quarter picked in Jira, as its first and last days
// in UTC. The zero value means nothing was picked.
type Span struct {
	From, To time.Time
}

// IsZero reports whether no date was picked.
func (s Span) IsZero() bool { return s.From.IsZero() }

// EPDates is an EP idea with its roadmap column and dates.
type EPDates struct {
	N             int
	Summary       string
	Roadmap       string // "" if none
	Start, Target Span
}

// EPTimeline returns every EP with its dates. It only reads project EP.
func (c *Client) EPTimeline() ([]EPDates, error) {
	var fields []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/field", nil, &fields); err != nil {
		return nil, err
	}
	ids := map[string]string{} // lower-case name -> field id
	for _, f := range fields {
		name := strings.ToLower(f.Name)
		if ids[name] == "" && strings.HasPrefix(f.ID, "customfield_") {
			ids[name] = f.ID
		}
	}
	roadmap, start, target := ids[strings.ToLower(RoadmapField)], ids[strings.ToLower(StartField)], ids[strings.ToLower(TargetField)]
	if start == "" || target == "" {
		return nil, fmt.Errorf("the %q and %q fields aren't in Jira, or you can't see them", StartField, TargetField)
	}
	ask := []string{"summary", start, target}
	if roadmap != "" {
		ask = append(ask, roadmap)
	}
	var out []EPDates
	token := ""
	for page := 0; page < 20; page++ {
		req := map[string]any{"jql": "project = " + ProtectedProject + " ORDER BY key", "maxResults": 100, "fields": ask}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues []struct {
				Key    string                     `json:"key"`
				Fields map[string]json.RawMessage `json:"fields"`
			} `json:"issues"`
			NextPageToken string `json:"nextPageToken"`
			IsLast        bool   `json:"isLast"`
		}
		if err := c.do(http.MethodPost, "/rest/api/3/search/jql", req, &resp); err != nil {
			return nil, err
		}
		for _, is := range resp.Issues {
			n, err := strconv.Atoi(strings.TrimPrefix(is.Key, ProtectedProject+"-"))
			if err != nil {
				continue
			}
			ep := EPDates{N: n, Start: parseSpan(is.Fields[start]), Target: parseSpan(is.Fields[target])}
			_ = json.Unmarshal(is.Fields["summary"], &ep.Summary)
			var column struct{ Value string }
			if json.Unmarshal(is.Fields[roadmap], &column) == nil {
				ep.Roadmap = column.Value
			}
			out = append(out, ep)
		}
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return out, nil
}

// parseSpan reads a date field's value: a string holding JSON, such as
// "{\"start\":\"2026-07-01\",\"end\":\"2026-09-30\"}". Anything else is no date.
func parseSpan(raw json.RawMessage) Span {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return Span{}
	}
	var v struct{ Start, End string }
	if json.Unmarshal([]byte(text), &v) != nil {
		return Span{}
	}
	from, err := time.Parse(time.DateOnly, v.Start)
	if err != nil {
		return Span{}
	}
	to, err := time.Parse(time.DateOnly, v.End)
	if err != nil || to.Before(from) {
		to = from
	}
	return Span{From: from, To: to}
}
