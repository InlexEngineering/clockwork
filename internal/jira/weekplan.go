package jira

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// PlanIssue holds everyone's week plans, as issue properties: small pieces
// of JSON that Jira keeps with an issue but doesn't show on its page or in
// its history. It's the epic of the General standing tasks, which the whole
// team can already see and log time under.
const PlanIssue = "GEN-1"

// planPrefix starts the name of every week plan's property. The Monday of
// the week and the person's account id follow.
const planPrefix = "clockwork.week."

// WeekPlan is the tasks one person plans to work on in a week, most
// important first, and the EPs they plan to work on as a whole. The EPs are
// kept apart from the tasks because older versions of Clockwork read the
// same plans: they skip a field they don't know.
type WeekPlan struct {
	AccountID string   `json:"accountId"`
	Name      string   `json:"name"`
	Tasks     []string `json:"tasks"` // issue keys
	EPs       []int    `json:"eps,omitempty"`
}

func planPropertyPrefix(week time.Time) string {
	return planPrefix + week.Format("2006-01-02") + "."
}

// planProperty names the property holding a person's plan for a week.
func planProperty(week time.Time, accountID string) string {
	return planPropertyPrefix(week) + strings.ReplaceAll(accountID, ":", "-")
}

// Me returns the current user's account id and display name.
func (c *Client) Me() (id, name string, err error) {
	var me struct {
		AccountID   string `json:"accountId"`
		DisplayName string `json:"displayName"`
	}
	if err := c.do(http.MethodGet, "/rest/api/3/myself", nil, &me); err != nil {
		return "", "", err
	}
	if me.AccountID == "" {
		return "", "", errors.New("Jira didn't say which account this is")
	}
	return me.AccountID, me.DisplayName, nil
}

// WeekPlans returns everyone's plan for the week starting on the given
// Monday, by name.
func (c *Client) WeekPlans(week time.Time) ([]WeekPlan, error) {
	var list struct {
		Keys []struct {
			Key string `json:"key"`
		} `json:"keys"`
	}
	base := "/rest/api/3/issue/" + PlanIssue + "/properties"
	if err := c.do(http.MethodGet, base, nil, &list); err != nil {
		return nil, err
	}
	var names []string
	for _, k := range list.Keys {
		if strings.HasPrefix(k.Key, planPropertyPrefix(week)) {
			names = append(names, k.Key)
		}
	}
	plans := make([]WeekPlan, len(names))
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var p struct {
				Value WeekPlan `json:"value"`
			}
			errs[i] = c.do(http.MethodGet, base+"/"+url.PathEscape(name), nil, &p)
			plans[i] = p.Value
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	sort.Slice(plans, func(i, j int) bool { return strings.ToLower(plans[i].Name) < strings.ToLower(plans[j].Name) })
	return plans, nil
}

// SaveWeekPlan stores one person's plan for a week, replacing the last one.
func (c *Client) SaveWeekPlan(week time.Time, p WeekPlan) error {
	if p.AccountID == "" {
		return errors.New("a week plan needs an account")
	}
	if p.Tasks == nil {
		p.Tasks = []string{}
	}
	return c.do(http.MethodPut, "/rest/api/3/issue/"+PlanIssue+"/properties/"+url.PathEscape(planProperty(week, p.AccountID)), p, nil)
}
