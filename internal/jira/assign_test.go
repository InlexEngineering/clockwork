package jira

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAssignToMe(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/myself" {
			io.WriteString(w, `{"accountId":"me-1"}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")
	if err := c.AssignToMe("ENG-5"); err != nil {
		t.Fatal(err)
	}
	if want := `PUT /rest/api/3/issue/ENG-5/assignee {"accountId":"me-1"}`; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	got = ""
	for _, key := range []string{"EP-17", "../x", ""} {
		if c.AssignToMe(key) == nil || got != "" {
			t.Errorf("%q must be refused", key)
		}
	}
}

func TestUnassign(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "x")
	if err := c.Unassign("ENG-5"); err != nil {
		t.Fatal(err)
	}
	if want := `PUT /rest/api/3/issue/ENG-5/assignee {"accountId":null}`; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	got = ""
	if c.Unassign("EP-17") == nil || got != "" {
		t.Error("EP issues must be refused")
	}
}
