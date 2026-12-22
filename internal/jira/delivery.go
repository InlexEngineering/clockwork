package jira

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Progress counts tasks by how far they have got.
type Progress struct {
	Done, InProgress, ToDo int
}

// Total is the number of tasks counted.
func (p Progress) Total() int { return p.Done + p.InProgress + p.ToDo }

// DonePct is the share of the tasks that are done, 0 to 100.
func (p Progress) DonePct() int { return p.pct(p.Done) }

// StartedPct is the share that are done or in progress, 0 to 100.
func (p Progress) StartedPct() int { return p.pct(p.Done + p.InProgress) }

func (p Progress) pct(n int) int {
	if p.Total() == 0 {
		return 0
	}
	return n * 100 / p.Total()
}

func (p *Progress) count(statusCategory string) {
	switch statusCategory {
	case "done":
		p.Done++
	case "indeterminate":
		p.InProgress++
	default:
		p.ToDo++
	}
}

// Delivery is how far an EP's delivery epics have got, counted from their
// child issues.
type Delivery struct {
	Progress // across all the epics
	Epics    []DeliveryEpic
}

// DeliveryEpic is one delivery epic of an EP with its children's progress.
type DeliveryEpic struct {
	Key, Summary, Status string
	Progress
}

const (
	deliveryEpicsMax    = 1000
	deliveryChildrenMax = 10000
)

// epMentionRe finds the EPs an epic's title names: "EP-82 Pump upgrade",
// "EP102-26203 ...".
var epMentionRe = regexp.MustCompile(`(?i)\bEP[-\s]?(\d+)`)

// Deliveries reads the progress of the given EPs together: one search for the
// epics and one for their children, however many EPs there are. An EP's
// delivery epics are those outside project EP, open or done, that name it in
// their title or are linked to its idea. Every EP asked for is in the result.
func (c *Client) Deliveries(eps []int) (map[int]Delivery, error) {
	out := map[int]Delivery{}
	for _, ep := range eps {
		out[ep] = Delivery{}
	}
	if len(out) == 0 {
		return out, nil
	}
	epics, err := c.search(fmt.Sprintf("project != %s AND issuetype = Epic ORDER BY key", ProtectedProject), deliveryEpicsMax, "summary", "status", "issuelinks")
	if err != nil {
		return nil, err
	}
	var keys []string
	epicEPs := map[string][]int{} // epic key -> the EPs it delivers
	for _, e := range epics {
		for _, ep := range e.deliversEPs() {
			d, wanted := out[ep]
			if !wanted {
				continue
			}
			d.Epics = append(d.Epics, DeliveryEpic{Key: e.Key, Summary: e.Fields.Summary, Status: e.Fields.Status.Name})
			out[ep] = d
			if epicEPs[e.Key] == nil {
				keys = append(keys, e.Key)
			}
			epicEPs[e.Key] = append(epicEPs[e.Key], ep)
		}
	}
	if len(keys) == 0 {
		return out, nil
	}
	children, err := c.search("parent in ("+strings.Join(keys, ",")+")", deliveryChildrenMax, "status", "parent")
	if err != nil {
		return nil, err
	}
	for _, ch := range children {
		if ch.Fields.Parent == nil {
			continue
		}
		parent, category := ch.Fields.Parent.Key, ch.Fields.Status.StatusCategory.Key
		for _, ep := range epicEPs[parent] {
			d := out[ep]
			d.count(category)
			for i := range d.Epics {
				if d.Epics[i].Key == parent {
					d.Epics[i].count(category)
				}
			}
			out[ep] = d
		}
	}
	return out, nil
}

// deliversEPs lists the EPs an epic names in its title or is linked to, each
// once.
func (r rawIssue) deliversEPs() []int {
	var eps []int
	add := func(number string) {
		if n, err := strconv.Atoi(number); err == nil && !slices.Contains(eps, n) {
			eps = append(eps, n)
		}
	}
	for _, m := range epMentionRe.FindAllStringSubmatch(r.Fields.Summary, -1) {
		add(m[1])
	}
	for _, l := range r.Fields.IssueLinks {
		for _, linked := range []*struct{ Key string }{l.Inward, l.Outward} {
			if linked == nil {
				continue
			}
			if n, ok := strings.CutPrefix(linked.Key, ProtectedProject+"-"); ok {
				add(n)
			}
		}
	}
	return eps
}
