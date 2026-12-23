package today

import (
	"sort"
	"strings"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

// SplitBySpace divides each group by the Jira space its tasks are in, so the
// page can list space, then EP, then task. An EP with tasks in two spaces
// becomes a group in each, with only that space's tasks, time and epics.
//
// Spaces are in name order, with General last. Within a space the groups keep
// the order they had.
func SplitBySpace(s *Screen) {
	names := map[string]string{}
	var out []Group
	for _, g := range s.Groups {
		at := map[string]int{} // space key to its place in out
		part := func(space string) *Group {
			i, ok := at[space]
			if !ok {
				i = len(out)
				at[space] = i
				out = append(out, Group{ID: g.ID + "-in-" + strings.ToLower(space), Title: g.Title, EP: g.EP,
					Roadmap: g.Roadmap, Space: space})
			}
			return &out[i]
		}
		for _, t := range g.Tasks {
			p := part(t.ProjectKey)
			p.Tasks = append(p.Tasks, t)
			p.Today += t.Today
			if t.ProjectName != "" {
				names[t.ProjectKey] = t.ProjectName
			}
		}
		for _, e := range g.Epics {
			p := part(e.ProjectKey)
			p.Epics = append(p.Epics, e)
		}
	}
	for i := range out {
		if out[i].SpaceName = names[out[i].Space]; out[i].SpaceName == "" {
			out[i].SpaceName = out[i].Space
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ag, bg := a.Space == jira.GeneralProject, b.Space == jira.GeneralProject; ag != bg {
			return bg
		}
		if an, bn := strings.ToLower(a.SpaceName), strings.ToLower(b.SpaceName); an != bn {
			return an < bn
		}
		return a.Space < b.Space
	})
	s.Groups = out
}
