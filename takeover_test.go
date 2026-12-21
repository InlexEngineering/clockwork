package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunningVersion(t *testing.T) {
	client := &http.Client{Timeout: time.Second}

	// A current copy answers /version.
	a, _, _ := testApp(t, baseSnap())
	cur := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "localhost:7420" // the guard only answers its own host
		a.routes().ServeHTTP(w, r)
	}))
	defer cur.Close()
	if v, ok := runningVersion(client, cur.URL); !ok || v != version {
		t.Errorf("current copy: got %q %v, want %q true", v, ok, version)
	}

	// An older copy has no /version but serves the icon.
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/static/icon.svg" {
			b, _ := webFS.ReadFile("web/static/icon.svg")
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer old.Close()
	if v, ok := runningVersion(client, old.URL); !ok || v != "" {
		t.Errorf("older copy: got %q %v, want \"\" true", v, ok)
	}

	// Some other program on the port is left alone.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello"))
	}))
	defer other.Close()
	if _, ok := runningVersion(client, other.URL); ok {
		t.Errorf("another program must not be treated as Clockwork")
	}
}
