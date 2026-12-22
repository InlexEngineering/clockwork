package calendar

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Hours are the user's usual working hours, shaded on the calendar. The
// zero value means none are set.
type Hours struct {
	From string       `json:"from"` // "15:04"
	To   string       `json:"to"`   // "15:04"
	Days map[int]bool `json:"days"` // time.Weekday numbers, Sunday = 0
}

// Set reports whether there are working hours at all.
func (h Hours) Set() bool { return h.From != "" && h.To != "" }

// ParseHours checks what was typed in Settings. Both times blank turns working
// hours off.
func ParseHours(from, to string, days map[int]bool) (Hours, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == "" && to == "" {
		return Hours{}, nil
	}
	f, err1 := clockSeconds(from)
	t, err2 := clockSeconds(to)
	switch {
	case err1 != nil || err2 != nil:
		return Hours{}, errors.New("Give working hours a start and an end, or leave both blank.")
	case t <= f:
		return Hours{}, errors.New("Working hours must end after they start.")
	case len(days) == 0:
		return Hours{}, errors.New("Pick at least one working day.")
	}
	return Hours{From: from, To: to, Days: days}, nil
}

// On returns the working hours on day in seconds since midnight. Both are 0
// on a day off.
func (h Hours) On(day time.Time) (from, to int) {
	if !h.Days[int(day.Weekday())] {
		return 0, 0
	}
	return h.Span()
}

// Span returns the usual working hours in seconds since midnight, whatever
// the day. Both are 0 when none are set.
func (h Hours) Span() (from, to int) {
	if !h.Set() {
		return 0, 0
	}
	from, _ = clockSeconds(h.From)
	to, _ = clockSeconds(h.To)
	return from, to
}

// Encode is the hours as text, for storing.
func (h Hours) Encode() string {
	b, _ := json.Marshal(h)
	return string(b)
}

// DecodeHours reads what Encode wrote; "" is no hours.
func DecodeHours(s string) (Hours, error) {
	var h Hours
	if s == "" {
		return h, nil
	}
	if err := json.Unmarshal([]byte(s), &h); err != nil {
		return Hours{}, fmt.Errorf("reading working hours: %w", err)
	}
	return h, nil
}

func clockSeconds(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*3600 + t.Minute()*60, nil
}
