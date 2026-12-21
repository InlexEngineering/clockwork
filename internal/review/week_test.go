package review

import (
	"strings"
	"testing"
	"time"

	"github.com/InlexEngineering/clockwork/internal/timelog"
)

func TestWeekStart(t *testing.T) {
	loc := time.FixedZone("AWST", 8*3600)
	for in, want := range map[string]string{
		"2026-12-21": "2026-12-21", // Monday
		"2026-12-24": "2026-12-21",
		"2026-12-27": "2026-12-21", // Sunday
	} {
		d, _ := time.ParseInLocation("2006-01-02", in, loc)
		if got := WeekStart(d.Add(15 * time.Hour)).Format("2006-01-02"); got != want {
			t.Errorf("WeekStart(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestBuildWeek(t *testing.T) {
	loc := time.FixedZone("AWST", 8*3600)
	mon := time.Date(2026, 12, 21, 0, 0, 0, 0, loc)
	at := func(day, hour int) time.Time {
		return mon.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour).UTC()
	}
	e := func(start time.Time, d time.Duration, worklog string) timelog.Entry {
		return timelog.Entry{Key: "ENG-1", Start: start, End: start.Add(d), WorklogID: worklog}
	}
	entries := []timelog.Entry{
		e(at(0, 9), 3*time.Hour, "1"),
		e(at(0, 13), time.Hour, ""),
		e(at(2, 9), 30*time.Minute, ""),
		e(at(2, 10), 10*time.Hour, "2"),
		e(at(-1, 9), time.Hour, "3"),
	}
	w := BuildWeek(entries, mon, mon.AddDate(0, 0, 2), at(2, 20))
	if len(w.Days) != 7 {
		t.Fatalf("%d days", len(w.Days))
	}
	if w.Days[0].Tagged != 3*time.Hour || w.Days[0].Untagged != time.Hour {
		t.Errorf("Monday = %v tagged, %v untagged", w.Days[0].Tagged, w.Days[0].Untagged)
	}
	if !w.Days[2].Selected || w.Days[1].Selected {
		t.Error("Wednesday should be selected")
	}
	if !w.Days[3].Future || w.Days[2].Future {
		t.Error("Thursday onwards is in the future")
	}
	if w.Total != 14*time.Hour+30*time.Minute {
		t.Errorf("total %v", w.Total)
	}
	if w.ScaleTop != 12*time.Hour {
		t.Errorf("scale top %v, want 12h (10.5h rounded up to 2h steps)", w.ScaleTop)
	}
	if w.Days[1].TaggedD != "" || w.Days[1].UntaggedD != "" {
		t.Error("an empty day draws nothing")
	}
	// Monday's tagged segment is under an untagged one, so its top is square.
	if strings.Contains(w.Days[0].TaggedD, "Q") || !strings.Contains(w.Days[0].UntaggedD, "Q") {
		t.Errorf("rounding: %q / %q", w.Days[0].TaggedD, w.Days[0].UntaggedD)
	}
}

func TestBreakdown(t *testing.T) {
	b := Breakdown([]Group{{Title: "a", Total: time.Hour}, {Title: "b", Total: 2 * time.Hour}, {Title: "c"}})
	if len(b) != 2 || b[0].Title != "b" || b[0].Width != 100 || b[1].Width != 50 {
		t.Fatalf("%+v", b)
	}
}
