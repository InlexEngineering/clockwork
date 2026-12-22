package jira

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAddWorklog(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.RequestURI()
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"10042"}`))
	}))
	defer srv.Close()
	perth := time.FixedZone("AWST", 8*3600)
	id, err := New(srv.URL, "a@b.c", "t").AddWorklog("ENG-319", time.Date(2026, 12, 21, 9, 5, 0, 0, perth), 74*time.Minute+20*time.Second)
	if err != nil || id != "10042" {
		t.Fatalf("id %q err %v", id, err)
	}
	if path != "/rest/api/3/issue/ENG-319/worklog?adjustEstimate=leave&notifyUsers=false" {
		t.Errorf("path = %s", path)
	}
	if got["started"] != "2026-12-21T09:05:00.000+0800" || got["timeSpentSeconds"] != float64(74*60) {
		t.Errorf("body = %v", got)
	}
}

func TestAddWorklogRefusesEP(t *testing.T) {
	if _, err := New("http://x", "a", "b").AddWorklog("EP-12", time.Now(), time.Hour); err == nil {
		t.Fatal("logged time on an EP idea")
	}
}

func TestMyLastWorklogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/api/3/myself":
			w.Write([]byte(`{"accountId":"me"}`))
		case r.URL.Path == "/rest/api/3/search/jql":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if !strings.Contains(req["jql"].(string), `worklogDate >= "2026-11-01"`) {
				t.Errorf("jql = %v", req["jql"])
			}
			w.Write([]byte(`{"isLast":true,"issues":[
				{"key":"ENG-1","fields":{"worklog":{"total":2,"worklogs":[
					{"author":{"accountId":"me"},"started":"2026-12-01T09:00:00.000+0800","timeSpentSeconds":3600},
					{"author":{"accountId":"someone"},"started":"2026-12-10T09:00:00.000+0800","timeSpentSeconds":3600}]}}},
				{"key":"ENG-2","fields":{"worklog":{"total":30,"worklogs":[]}}}]}`))
		case r.URL.Path == "/rest/api/3/issue/ENG-2/worklog":
			w.Write([]byte(`{"worklogs":[{"author":{"accountId":"me"},"started":"2026-12-05T13:00:00.000+0800","timeSpentSeconds":1800}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m, err := New(srv.URL, "a@b.c", "t").MyLastWorklogs(time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC); !m["ENG-1"].Equal(want) {
		t.Errorf("ENG-1 = %v, want %v", m["ENG-1"], want)
	}
	if want := time.Date(2026, 12, 5, 5, 30, 0, 0, time.UTC); !m["ENG-2"].Equal(want) {
		t.Errorf("ENG-2 = %v, want %v", m["ENG-2"], want)
	}
}

func TestUpdateAndDeleteWorklog(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/gone") {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "t")
	if err := c.UpdateWorklog("ENG-1", "5", time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWorklog("ENG-1", "5"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWorklog("ENG-1", "gone"); err != ErrWorklogGone {
		t.Fatalf("deleting a missing worklog: %v, want ErrWorklogGone", err)
	}
	want := "PUT /rest/api/3/issue/ENG-1/worklog/5,DELETE /rest/api/3/issue/ENG-1/worklog/5,DELETE /rest/api/3/issue/ENG-1/worklog/gone"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}

func TestTeamWorklogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["jql"] != `worklogDate >= "2026-12-21" AND worklogDate < "2026-12-28"` {
				t.Errorf("jql = %v", req["jql"])
			}
			w.Write([]byte(`{"isLast":true,"issues":[
				{"key":"ENG-1","fields":{"summary":"Docs","project":{"key":"ENG"},
					"parent":{"key":"ENG-9","fields":{"summary":"EP-82 Pump upgrade","issuetype":{"hierarchyLevel":1}}},
					"worklog":{"total":2,"worklogs":[
						{"author":{"displayName":"Sam"},"started":"2026-12-22T09:00:00.000+0800","timeSpentSeconds":3600},
						{"author":{"displayName":"Sam"},"started":"2026-12-14T09:00:00.000+0800","timeSpentSeconds":3600}]}}},
				{"key":"ENG-2","fields":{"summary":"Other","project":{"key":"ENG"},"worklog":{"total":21,"worklogs":[]}}}]}`))
		case "/rest/api/3/issue/ENG-2/worklog":
			w.Write([]byte(`{"worklogs":[{"author":{"displayName":"Alex"},"started":"2026-12-23T13:00:00.000+0800","timeSpentSeconds":1800}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	perth := time.FixedZone("AWST", 8*3600)
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, perth)
	ws, err := New(srv.URL, "a@b.c", "t").TeamWorklogs(from, from.AddDate(0, 0, 7))
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 2 {
		t.Fatalf("worklogs = %+v", ws)
	}
	if ws[0].Author != "Sam" || ws[0].ParentSummary != "EP-82 Pump upgrade" || !ws[0].ParentIsEpic || ws[0].Duration != time.Hour {
		t.Errorf("first = %+v", ws[0])
	}
	if ws[1].Author != "Alex" || ws[1].Key != "ENG-2" || ws[1].Duration != 30*time.Minute {
		t.Errorf("second = %+v", ws[1])
	}
}

func TestMyOpenWorkIncludesStandingTasks(t *testing.T) {
	var jqls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		jql := req["jql"].(string)
		jqls = append(jqls, jql)
		if strings.Contains(jql, GeneralProject) {
			w.WriteHeader(http.StatusBadRequest) // e.g. the space isn't visible
			return
		}
		w.Write([]byte(`{"isLast":true,"issues":[]}`))
	}))
	defer srv.Close()
	if _, err := New(srv.URL, "a@b.c", "t").MyOpenWork(); err != nil {
		t.Fatal(err)
	}
	if len(jqls) != 3 || !strings.Contains(jqls[0], "(project = GEN OR parent = INS-321) AND issuetype != Epic AND assignee is EMPTY") ||
		!strings.Contains(jqls[1], "project = GEN") || strings.Contains(jqls[1], GeneralEpic) ||
		!strings.HasPrefix(jqls[2], "assignee = currentUser() AND") {
		t.Fatalf("jqls = %q", jqls)
	}
	for _, tc := range []struct {
		is   Issue
		want bool
	}{
		{Issue{ProjectKey: "GEN"}, true},
		{Issue{ProjectKey: "GEN", IsEpic: true}, false},
		{Issue{ProjectKey: "INS", ParentKey: GeneralEpic}, true},
		{Issue{ProjectKey: "INS", ParentKey: "INS-1"}, false},
	} {
		if got := tc.is.Standing(); got != tc.want {
			t.Errorf("Standing(%+v) = %v", tc.is, got)
		}
	}
}

func TestMyWorklogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/myself":
			w.Write([]byte(`{"accountId":"me"}`))
		case "/rest/api/3/search/jql":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["jql"] != `worklogAuthor = currentUser() AND worklogDate >= "2026-12-21" AND worklogDate <= "2026-12-24"` {
				t.Errorf("jql = %v", req["jql"])
			}
			w.Write([]byte(`{"isLast":true,"issues":[
				{"key":"ENG-1","fields":{"summary":"Docs","worklog":{"total":3,"worklogs":[
					{"id":"1","author":{"accountId":"me"},"started":"2026-12-22T09:00:00.000+0800","timeSpentSeconds":3600},
					{"id":"2","author":{"accountId":"me"},"started":"2026-12-21T23:00:00.000+0800","timeSpentSeconds":3600},
					{"id":"3","author":{"accountId":"someone"},"started":"2026-12-22T09:00:00.000+0800","timeSpentSeconds":3600}]}}},
				{"key":"ENG-2","fields":{"summary":"Other","worklog":{"total":30,"worklogs":[]}}}]}`))
		case "/rest/api/3/issue/ENG-2/worklog":
			w.Write([]byte(`{"total":1,"worklogs":[{"id":"4","author":{"accountId":"me"},"started":"2026-12-22T13:00:00.000+0800","timeSpentSeconds":1800}]}`))
		case "/rest/api/3/issue/ENG-3/worklog":
			w.Write([]byte(`{"total":2,"worklogs":[{"id":"5"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "t")
	from := time.Date(2026, 12, 22, 0, 0, 0, 0, time.FixedZone("AWST", 8*3600))
	ws, err := c.MyWorklogs(from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 2 || ws[0].ID != "1" || ws[0].Summary != "Docs" || ws[0].Duration != time.Hour || ws[1].ID != "4" || ws[1].Key != "ENG-2" {
		t.Errorf("worklogs = %+v", ws)
	}
	if on, err := c.WorklogsOn("ENG-2"); err != nil || len(on) != 1 {
		t.Errorf("worklogs on ENG-2 = %+v, %v", on, err)
	}
	if _, err := c.WorklogsOn("ENG-3"); err == nil {
		t.Error("an incomplete list should be an error")
	}
}
