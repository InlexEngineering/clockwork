package review

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// typedClock is a time as people type it: "9", "9:30", "09.30", "0930",
// "9:30 pm" or "5pm".
var typedClock = regexp.MustCompile(`(?i)^\s*(\d{1,2})(?:[:.]?(\d{2}))?\s*(?:([ap])\.?m?\.?)?\s*$`)

// ParseClock reads a typed time of day and returns it as "15:04", the form
// Plan takes. app.js reads times the same way.
func ParseClock(s string) (string, bool) {
	m := typedClock.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	h, _ := strconv.Atoi(m[1])
	min := 0
	if m[2] != "" {
		min, _ = strconv.Atoi(m[2])
	}
	if m[3] != "" {
		if h < 1 || h > 12 {
			return "", false
		}
		h %= 12
		if strings.EqualFold(m[3], "p") {
			h += 12
		}
	}
	if h > 23 || min > 59 {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d", h, min), true
}
