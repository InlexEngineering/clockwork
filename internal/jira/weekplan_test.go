package jira

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWeekPlans(t *testing.T) {
	var mu sync.Mutex
	props := map[string]string{"atlassian.other": `{"x":1}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		name := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/rest/api/3/issue/GEN-1/properties"), "/")
		switch {
		case r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			props[name] = string(b)
			w.WriteHeader(http.StatusCreated)
		case name == "":
			var keys []map[string]string
			for k := range props {
				keys = append(keys, map[string]string{"key": k})
			}
			json.NewEncoder(w).Encode(map[string]any{"keys": keys})
		default:
			io.WriteString(w, `{"key":"`+name+`","value":`+props[name]+`}`)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")
	week := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)

	for _, p := range []WeekPlan{
		{AccountID: "70121:sam", Name: "Sam", Tasks: []string{"PMP-2", "ENG-1"}, EPs: []int{82}},
		{AccountID: "70121:alex", Name: "alex"},
	} {
		if err := c.SaveWeekPlan(week, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SaveWeekPlan(week.AddDate(0, 0, 7), WeekPlan{AccountID: "70121:sam", Name: "Sam", Tasks: []string{"ENG-9"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := props["clockwork.week.2026-12-21.70121-sam"]; !ok {
		t.Errorf("properties = %v", props)
	}
	got, err := c.WeekPlans(week)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "alex" || got[1].AccountID != "70121:sam" || strings.Join(got[1].Tasks, ",") != "PMP-2,ENG-1" {
		t.Errorf("plans = %+v", got)
	}
	if len(got[0].EPs) != 0 || len(got[1].EPs) != 1 || got[1].EPs[0] != 82 {
		t.Errorf("EPs = %v, %v", got[0].EPs, got[1].EPs)
	}
	// Versions from before EPs could be planned read the tasks alone.
	if p := props["clockwork.week.2026-12-21.70121-sam"]; !strings.Contains(p, `"tasks":["PMP-2","ENG-1"]`) {
		t.Errorf("stored %s", p)
	}
	if err := c.SaveWeekPlan(week, WeekPlan{Name: "Nobody"}); err == nil {
		t.Error("a plan without an account must not be saved")
	}
}

func TestHistory(t *testing.T) {
	var saved string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/3/issue/GEN-1/properties/clockwork.toggl.2026" {
			t.Errorf("path = %s", r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			saved = string(b)
		case saved == "":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodDelete:
			saved = ""
		default:
			fmt.Fprintf(w, `{"key":"x","value":%s}`, saved)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")
	if h, err := c.History(2026); h != nil || err != nil {
		t.Errorf("no history yet: %v, %v", h, err)
	}
	if err := c.SaveHistory(History{Year: 2026, People: []string{"Sam"}, Projects: []string{"Admin"}, Rows: [][4]int{{0, 0, 3, 90}}}); err != nil {
		t.Fatal(err)
	}
	if h, err := c.History(2026); err != nil || h == nil || h.Rows[0][3] != 90 {
		t.Errorf("history = %+v, %v", h, err)
	}
	if err := c.SaveHistory(History{Year: 2026, People: []string{strings.Repeat("x", maxProperty)}}); err == nil {
		t.Error("too much for Jira should be refused")
	}
	for range 2 {
		if err := c.DeleteHistory(2026); err != nil {
			t.Error(err)
		}
	}
}
