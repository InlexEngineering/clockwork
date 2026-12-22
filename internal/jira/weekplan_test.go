package jira

import (
	"encoding/json"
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
		{AccountID: "70121:sam", Name: "Sam", Tasks: []string{"PMP-2", "ENG-1"}},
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
	if err := c.SaveWeekPlan(week, WeekPlan{Name: "Nobody"}); err == nil {
		t.Error("a plan without an account must not be saved")
	}
}
