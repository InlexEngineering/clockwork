package calendar

import "testing"

func TestHours(t *testing.T) {
	weekday := map[int]bool{1: true, 5: true}
	h, err := ParseHours("08:00", "16:30", weekday)
	if err != nil {
		t.Fatal(err)
	}
	h, err = DecodeHours(h.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if f, to := h.On(day); f != 8*3600 || to != 16*3600+1800 { // a Monday
		t.Errorf("Monday = %d to %d", f, to)
	}
	if f, to := h.On(day.AddDate(0, 0, 1)); f != 0 || to != 0 {
		t.Errorf("a day off = %d to %d", f, to)
	}
	if h, err := ParseHours("", "", nil); err != nil || h.Set() {
		t.Errorf("blank should turn hours off: %+v, %v", h, err)
	}
	for _, c := range [][2]string{{"08:00", ""}, {"17:00", "08:00"}, {"x", "y"}} {
		if _, err := ParseHours(c[0], c[1], weekday); err == nil {
			t.Errorf("%v should be refused", c)
		}
	}
	if _, err := ParseHours("08:00", "16:00", nil); err == nil {
		t.Error("no days should be refused")
	}
}
