package today

import (
	"sort"
	"strings"
)

// NoRoadmap labels groups whose EP has no roadmap value, and groups that
// aren't EPs at all.
const NoRoadmap = "No roadmap"

var roadmapOrder = []string{"now", "closing", "next", "later"}

// RoadmapRank orders roadmap columns: Now, Closing, Next, Later, anything
// else, none, then Done.
func RoadmapRank(r string) int {
	l := strings.ToLower(strings.TrimSpace(r))
	for i, v := range roadmapOrder {
		if l == v {
			return i
		}
	}
	switch l {
	case "done":
		return len(roadmapOrder) + 3
	case "", strings.ToLower(NoRoadmap):
		return len(roadmapOrder) + 2
	}
	return len(roadmapOrder) + 1
}

// ApplyRoadmap labels each EP group with its roadmap column and re-sorts the
// groups by it, keeping the group with the running timer first and the
// existing order within each column. It returns the columns present among
// groups with tasks, in order, for the page's filter.
func ApplyRoadmap(s *Screen, roadmap map[int]string) []string {
	seen := map[string]bool{}
	var cols []string
	for i := range s.Groups {
		g := &s.Groups[i]
		g.Roadmap = ""
		if g.EP != 0 {
			g.Roadmap = roadmap[g.EP]
		}
		if g.Roadmap == "" {
			g.Roadmap = NoRoadmap
		}
		if len(g.Tasks) > 0 && !seen[g.Roadmap] {
			seen[g.Roadmap] = true
			cols = append(cols, g.Roadmap)
		}
	}
	running := func(g Group) bool {
		for _, t := range g.Tasks {
			if t.Running {
				return true
			}
		}
		return false
	}
	sort.SliceStable(s.Groups, func(i, j int) bool {
		a, b := s.Groups[i], s.Groups[j]
		if ra, rb := running(a), running(b); ra != rb {
			return ra
		}
		return RoadmapRank(a.Roadmap) < RoadmapRank(b.Roadmap)
	})
	sort.SliceStable(cols, func(i, j int) bool { return RoadmapRank(cols[i]) < RoadmapRank(cols[j]) })
	return cols
}
