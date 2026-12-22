package jira

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeliveriesReadsAllEPsInTwoSearches(t *testing.T) {
	var searches []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ JQL string }
		json.NewDecoder(r.Body).Decode(&req)
		searches = append(searches, req.JQL)
		if !strings.HasPrefix(req.JQL, "parent in") {
			w.Write([]byte(`{"isLast":true,"issues":[
				{"key":"PMP-1","fields":{"summary":"EP-8 Pump","status":{"name":"Done"},"issuelinks":[{"outwardIssue":{"key":"EP-8"}}]}},
				{"key":"PMP-2","fields":{"summary":"EP8-26203 Pump, part 2","issuelinks":[]}},
				{"key":"FAN-1","fields":{"summary":"Fan","issuelinks":[{"inwardIssue":{"key":"EP-9"}},{"outwardIssue":{"key":"EP-8"}}]}},
				{"key":"BIG-1","fields":{"summary":"EP-82 Not asked for","issuelinks":[]}}]}`))
			return
		}
		w.Write([]byte(`{"isLast":true,"issues":[
			{"key":"PMP-3","fields":{"parent":{"key":"PMP-1"},"status":{"statusCategory":{"key":"done"}}}},
			{"key":"PMP-4","fields":{"parent":{"key":"PMP-2"},"status":{"statusCategory":{"key":"indeterminate"}}}},
			{"key":"FAN-2","fields":{"parent":{"key":"FAN-1"},"status":{"statusCategory":{"key":"new"}}}}]}`))
	}))
	defer srv.Close()

	got, err := New(srv.URL, "a@b.c", "t").Deliveries([]int{8, 9, 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(searches) != 2 || searches[1] != "parent in (PMP-1,PMP-2,FAN-1)" {
		t.Errorf("searches = %q", searches)
	}
	if p := got[8].Progress; p != (Progress{Done: 1, InProgress: 1, ToDo: 1}) || p.DonePct() != 33 || p.StartedPct() != 66 {
		t.Errorf("EP-8 = %+v", p)
	}
	if len(got[8].Epics) != 3 || got[8].Epics[0].Done != 1 || got[8].Epics[0].Status != "Done" {
		t.Errorf("EP-8 epics = %+v", got[8].Epics)
	}
	if got[9].Progress != (Progress{ToDo: 1}) {
		t.Errorf("EP-9 = %+v", got[9])
	}
	if d, ok := got[10]; !ok || d.Total() != 0 || d.DonePct() != 0 {
		t.Errorf("EP-10 = %+v, %v", d, ok)
	}
	if len(got) != 3 {
		t.Errorf("only the EPs asked for should be returned, got %v", got)
	}
}
