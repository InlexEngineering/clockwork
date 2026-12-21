package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.1.10", "v0.1.9", true},
		{"v0.2.0", "v0.1.99", true},
		{"v0.1.5", "v0.1.5", false},
		{"v0.1.4", "v0.1.5", false},
		{"v0.1.5", "dev", false},
		{"garbage", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func server(t *testing.T, exe []byte, sum string, private bool) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			if private {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","html_url":"x","assets":[{"name":"clockwork.exe","browser_download_url":"%[1]s/exe"},{"name":"clockwork.exe.sha256","browser_download_url":"%[1]s/sum"}]}`, srv.URL)
		case "/exe":
			w.Write(exe)
		case "/sum":
			fmt.Fprintf(w, "%s  clockwork.exe\n", sum)
		}
	}))
	return srv
}

func TestLatestAndDownload(t *testing.T) {
	exe := []byte("new exe")
	h := sha256.Sum256(exe)
	srv := server(t, exe, hex.EncodeToString(h[:]), false)
	defer srv.Close()
	c := New("o/r")
	c.API = srv.URL
	r, err := c.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if r.Tag != "v0.2.0" {
		t.Fatalf("tag %q", r.Tag)
	}
	p, err := c.Download(r, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new exe" {
		t.Fatalf("got %q", b)
	}
}

func TestDownloadRejectsBadChecksum(t *testing.T) {
	srv := server(t, []byte("tampered"), "0000000000000000000000000000000000000000000000000000000000000000", false)
	defer srv.Close()
	c := New("o/r")
	c.API = srv.URL
	r, err := c.Latest()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := c.Download(r, dir); err == nil {
		t.Fatal("expected a checksum error")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("bad download left behind: %v", left)
	}
}

func TestLatestPrivateRepo(t *testing.T) {
	srv := server(t, nil, "", true)
	defer srv.Close()
	c := New("o/r")
	c.API = srv.URL
	if _, err := c.Latest(); err == nil {
		t.Fatal("expected an error")
	}
}
