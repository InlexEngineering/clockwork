package jira

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEPRoadmap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/field":
			w.Write([]byte(`[{"id":"summary","name":"Summary"},{"id":"customfield_10061","name":"Roadmap"}]`))
		case "/rest/api/3/search/jql":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["jql"] != "project = EP" {
				t.Errorf("jql = %v", req["jql"])
			}
			w.Write([]byte(`{"isLast":true,"issues":[
				{"key":"EP-103","fields":{"customfield_10061":{"value":"Now","id":"10030"}}},
				{"key":"EP-74","fields":{"customfield_10061":{"value":"Later"}}},
				{"key":"EP-5","fields":{"customfield_10061":null}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m, err := New(srv.URL, "a@b.c", "t").EPRoadmap()
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m[103] != "Now" || m[74] != "Later" {
		t.Fatalf("got %v", m)
	}
}
