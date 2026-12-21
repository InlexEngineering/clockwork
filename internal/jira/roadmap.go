package jira

import (
	"net/http"
	"strconv"
	"strings"
)

// RoadmapField is the name of the Jira Product Discovery field that holds
// an EP's roadmap column (Now, Next, Later, Closing, Done).
const RoadmapField = "Roadmap"

// EPRoadmap returns each EP's roadmap value, keyed by EP number. It only
// reads project EP. EPs with no value are left out.
func (c *Client) EPRoadmap() (map[int]string, error) {
	var fields []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/field", nil, &fields); err != nil {
		return nil, err
	}
	fieldID := ""
	for _, f := range fields {
		if strings.EqualFold(f.Name, RoadmapField) && strings.HasPrefix(f.ID, "customfield_") {
			fieldID = f.ID
			break
		}
	}
	out := map[int]string{}
	if fieldID == "" {
		return out, nil
	}
	token := ""
	for page := 0; page < 20; page++ {
		req := map[string]any{
			"jql":        "project = " + ProtectedProject,
			"maxResults": 100,
			"fields":     []string{fieldID},
		}
		if token != "" {
			req["nextPageToken"] = token
		}
		var resp struct {
			Issues []struct {
				Key    string                             `json:"key"`
				Fields map[string]*struct{ Value string } `json:"fields"`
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
			if v := is.Fields[fieldID]; v != nil && v.Value != "" {
				out[n] = v.Value
			}
		}
		if resp.IsLast || resp.NextPageToken == "" || len(resp.Issues) == 0 {
			break
		}
		token = resp.NextPageToken
	}
	return out, nil
}
