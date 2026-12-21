// Package calendar lays out one day's time entries as blocks on a vertical
// timeline, coloured by the epic each task is under.
package calendar

import (
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
	"github.com/InlexEngineering/clockwork/internal/today"
)

// Colours is how many epic colours the stylesheet has (.calblock.c0 to c7).
const Colours = 8

// NoColour marks a block whose task has no known epic.
const NoColour = -1

const daySeconds = 24 * 60 * 60

// Block is one entry on the timeline. From and To are seconds since
// midnight by the clock on the wall.
type Block struct {
	timelog.Entry
	Title  string // the task's title in Jira, or as it was when tracked
	Epic   string // the epic's title, "" if none or unknown
	Colour int    // 0 to Colours-1, or NoColour
	From   int
	To     int
	Lane   int // column among entries that overlap, from 0
	Lanes  int // how many columns those entries need
}

// Build places the day's entries, oldest first. An entry that runs past
// midnight belongs to the day it started, and is cut off at the bottom.
func Build(day time.Time, entries []timelog.Entry, issues map[string]jira.Issue, now time.Time) []Block {
	out := make([]Block, 0, len(entries))
	epics := make([]string, 0, len(entries))
	for _, e := range entries {
		b := Block{Entry: e, Title: e.Summary, Colour: NoColour, Lanes: 1}
		is := issues[e.Key]
		if is.Summary != "" {
			b.Title = is.Summary
		}
		b.Epic = is.ParentSummary
		end := e.End
		if e.Running() {
			end = now
		}
		b.From = SecondOfDay(day, e.Start)
		b.To = max(SecondOfDay(day, end), b.From)
		out = append(out, b)
		epics = append(epics, epicID(is))
	}
	colours := assignColours(epics)
	for i, id := range epics {
		if id != "" {
			out[i].Colour = colours[id]
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].From < out[j].From })
	setLanes(out)
	return out
}

// SecondOfDay is t's wall-clock time in seconds since midnight on day,
// limited to that day.
func SecondOfDay(day, t time.Time) int {
	t = t.In(day.Location())
	switch {
	case t.Before(day):
		return 0
	case !t.Before(day.AddDate(0, 0, 1)):
		return daySeconds
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second()
}

// epicID identifies a task's epic. All of an EP's delivery epics count as
// one, as on the Today screen.
func epicID(is jira.Issue) string {
	if ep := today.EPNumber(is.ParentSummary); ep != 0 {
		return "ep-" + strconv.Itoa(ep)
	}
	if is.ParentIsEpic {
		return "epic-" + strings.ToLower(is.ParentKey)
	}
	return ""
}

// assignColours gives each epic a colour from its id, so it normally looks
// the same every day. When two epics on a day would share one, the second
// takes the next free colour.
func assignColours(ids []string) map[string]int {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	out := map[string]int{}
	used := map[int]bool{}
	for _, id := range sorted {
		if _, ok := out[id]; ok || id == "" {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(id))
		c := int(h.Sum32() % Colours)
		for len(used) < Colours && used[c] {
			c = (c + 1) % Colours
		}
		used[c] = true
		out[id] = c
	}
	return out
}

// setLanes puts entries that overlap side by side. blocks must be in order
// of From.
func setLanes(blocks []Block) {
	for i := 0; i < len(blocks); {
		// A cluster is a run of blocks where each overlaps an earlier one.
		var laneEnds []int
		clusterEnd := blocks[i].To
		j := i
		for ; j < len(blocks) && (j == i || blocks[j].From < clusterEnd); j++ {
			lane := 0
			for lane < len(laneEnds) && laneEnds[lane] > blocks[j].From {
				lane++
			}
			if lane == len(laneEnds) {
				laneEnds = append(laneEnds, 0)
			}
			laneEnds[lane] = blocks[j].To
			blocks[j].Lane = lane
			clusterEnd = max(clusterEnd, blocks[j].To)
		}
		for ; i < j; i++ {
			blocks[i].Lanes = len(laneEnds)
		}
	}
}
