package calendar

import (
	"fmt"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

var day = time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)

func at(h, m int) time.Time {
	return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func entry(key string, start, end time.Time) timelog.Entry {
	return timelog.Entry{Key: key, Summary: "old title", Start: start, End: end}
}

func TestBuildPlacesEntries(t *testing.T) {
	issues := map[string]jira.Issue{
		"ENG-1": {Key: "ENG-1", Summary: "New title", ParentKey: "ENG-9", ParentSummary: "EP-82 Pump", ParentIsEpic: true},
		"PMP-1": {Key: "PMP-1", Summary: "Other epic, same EP", ParentKey: "PMP-9", ParentSummary: "EP82 Pump tests", ParentIsEpic: true},
	}
	got := Build(day, []timelog.Entry{
		entry("ENG-1", at(9, 0), at(10, 30)),
		entry("PMP-1", at(10, 30), at(11, 0)),
		entry("GONE-1", at(11, 0), at(12, 0)),
		entry("ENG-1", at(13, 0), time.Time{}),
	}, issues, at(14, 0))
	if got[0].From != 9*3600 || got[0].To != 10*3600+1800 || got[0].Title != "New title" || got[0].Epic != "EP-82 Pump" {
		t.Errorf("first = %+v", got[0])
	}
	if got[0].Colour == NoColour || got[0].Colour != got[1].Colour {
		t.Errorf("one EP's epics should share a colour: %d, %d", got[0].Colour, got[1].Colour)
	}
	if got[2].Colour != NoColour || got[2].Title != "old title" {
		t.Errorf("unknown task = %+v", got[2])
	}
	if got[3].To != 14*3600 {
		t.Errorf("a running entry should end now, got %d", got[3].To)
	}
	for _, b := range got {
		if b.Lane != 0 || b.Lanes != 1 {
			t.Errorf("back-to-back entries shouldn't be side by side: %+v", b)
		}
	}
}

func TestBuildCutsOffAtMidnight(t *testing.T) {
	got := Build(day, []timelog.Entry{entry("A-1", at(23, 0), at(25, 0))}, nil, at(26, 0))
	if got[0].From != 23*3600 || got[0].To != daySeconds {
		t.Errorf("got %d to %d", got[0].From, got[0].To)
	}
}

func TestOverlapsGoSideBySide(t *testing.T) {
	got := Build(day, []timelog.Entry{
		entry("A-1", at(9, 0), at(11, 0)),
		entry("B-1", at(9, 30), at(10, 0)),
		entry("C-1", at(10, 0), at(12, 0)), // reuses B's lane
		entry("D-1", at(12, 0), at(13, 0)), // on its own again
	}, nil, at(17, 0))
	var lanes string
	for _, b := range got {
		lanes += fmt.Sprintf("%d/%d ", b.Lane, b.Lanes)
	}
	if lanes != "0/2 1/2 1/2 0/1 " {
		t.Errorf("lanes = %s", lanes)
	}
}

func TestColoursDifferWithinADay(t *testing.T) {
	var ids []string
	for i := 0; i < Colours; i++ {
		ids = append(ids, fmt.Sprintf("ep-%d", i))
	}
	used := map[int]bool{}
	for _, c := range assignColours(ids) {
		used[c] = true
	}
	if len(used) != Colours {
		t.Errorf("%d epics got %d colours", Colours, len(used))
	}
	// More epics than colours still works.
	if n := len(assignColours(append(ids, "ep-99", "ep-100"))); n != Colours+2 {
		t.Errorf("coloured %d epics", n)
	}
}
