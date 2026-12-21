package togglapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSetDescriptionBatchesAndReportsFailures(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("method = %s", r.Method)
		}
		user, pass, _ := r.BasicAuth()
		if user != "tok" || pass != "api_token" {
			t.Errorf("auth = %s:%s", user, pass)
		}
		b, _ := io.ReadAll(r.Body)
		var ops []map[string]any
		json.Unmarshal(b, &ops)
		if len(ops) != 1 || ops[0]["op"] != "replace" || ops[0]["path"] != "/description" || ops[0]["value"] != "ENG-1 Do it" {
			t.Errorf("ops = %s", b)
		}
		paths = append(paths, r.URL.Path)
		w.Write([]byte(`{"success":[],"failure":[{"id":7,"message":"nope"}]}`))
	}))
	defer srv.Close()
	c := New("tok")
	c.BaseURL = srv.URL

	ids := make([]int64, 150)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	failed, err := c.SetDescription(42, ids, "ENG-1 Do it")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || c.Calls() != 2 {
		t.Fatalf("want 2 batched calls, got %d: %v", len(paths), paths)
	}
	if !strings.HasPrefix(paths[0], "/workspaces/42/time_entries/1,2,3,") || strings.Count(paths[0], ",") != 99 {
		t.Errorf("first batch path = %s", paths[0])
	}
	if failed[7] != "nope" {
		t.Errorf("failed = %v", failed)
	}
}

func TestStartBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/workspaces/42/time_entries" || body["duration"] != float64(-1) || body["project_id"] != float64(9) || body["created_with"] != "clockwork" {
			t.Errorf("path %s body %v", r.URL.Path, body)
		}
		w.Write([]byte(`{"id":5,"description":"x"}`))
	}))
	defer srv.Close()
	c := New("tok")
	c.BaseURL = srv.URL
	te, err := c.Start(42, 9, "x", time.Now())
	if err != nil || te.ID != 5 {
		t.Fatalf("te = %+v err = %v", te, err)
	}
}

func TestRateLimitMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := New("tok")
	c.BaseURL = srv.URL
	if err := c.Stop(1, 2); err == nil || !strings.Contains(err.Error(), "API limit") {
		t.Errorf("err = %v", err)
	}
}
