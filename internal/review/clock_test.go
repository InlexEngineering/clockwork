package review

import "testing"

func TestParseClock(t *testing.T) {
	for in, want := range map[string]string{
		"9": "09:00", "9:30": "09:30", "09.30": "09:30", "930": "09:30", "1730": "17:30", " 17:05 ": "17:05",
		"9:30 pm": "21:30", "5pm": "17:00", "5 P.M.": "17:00", "12 am": "00:00", "12:15 pm": "12:15", "0:00": "00:00", "23:59": "23:59",
		"": "", "24:00": "", "9:60": "", "13 pm": "", "0 am": "", "noon": "", "9:5": "", "-9": "",
	} {
		got, ok := ParseClock(in)
		if got != want || ok != (want != "") {
			t.Errorf("ParseClock(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
