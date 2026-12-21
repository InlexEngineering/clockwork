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
	if err := c.DeleteWorklog("ENG-1", "gone"); err != nil {
		t.Fatalf("a missing worklog should count as deleted: %v", err)
	}
	want := "PUT /rest/api/3/issue/ENG-1/worklog/5,DELETE /rest/api/3/issue/ENG-1/worklog/5,DELETE /rest/api/3/issue/ENG-1/worklog/gone"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v", calls)
	}
}
