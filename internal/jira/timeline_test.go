package jira

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEPTimeline(t *testing.T) {
	fields := `[{"id":"customfield_1","name":"Roadmap"},{"id":"customfield_2","name":"Project start"},{"id":"customfield_3","name":"Project target"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/field" {
			w.Write([]byte(fields))
			return
		}
		w.Write([]byte(`{"isLast":true,"issues":[
			{"key":"EP-1","fields":{"summary":"Pump","customfield_1":{"value":"Now"},"customfield_2":"{\"start\":\"2026-07-01\",\"end\":\"2026-07-31\"}","customfield_3":"{\"start\":\"2026-10-01\",\"end\":\"2026-12-31\"}"}},
			{"key":"EP-2","fields":{"summary":"Valve","customfield_1":null,"customfield_2":null,"customfield_3":"soon"}}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "t")
	eps, err := c.EPTimeline()
	if err != nil {
		t.Fatal(err)
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	want := EPDates{N: 1, Summary: "Pump", Roadmap: "Now", Start: Span{day(7, 1), day(7, 31)}, Target: Span{day(10, 1), day(12, 31)}}
	if len(eps) != 2 || eps[0] != want {
		t.Errorf("got %+v", eps)
	}
	if e := eps[1]; e.Summary != "Valve" || e.Roadmap != "" || !e.Start.IsZero() || !e.Target.IsZero() {
		t.Errorf("an EP without dates: %+v", e)
	}

	fields = `[{"id":"customfield_1","name":"Roadmap"}]`
	if _, err := c.EPTimeline(); err == nil || !strings.Contains(err.Error(), "Project start") {
		t.Errorf("without the date fields: %v", err)
	}
}
