// Package update finds newer Clockwork releases on GitHub and downloads
// them, checking each download against the SHA-256 published with it.
package update

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ExeName and SumName are the release assets Clockwork looks for.
const (
	ExeName = "clockwork.exe"
	SumName = "clockwork.exe.sha256"
)

// Release is a published version that can be installed.
type Release struct {
	Tag    string
	URL    string // the release's web page
	ExeURL string
	SumURL string
}

// Checker looks up releases. API is the GitHub API base URL, Repo is
// "owner/name".
type Checker struct {
	HTTP *http.Client
	API  string
	Repo string
}

// New returns a Checker for a GitHub repository.
func New(repo string) *Checker {
	return &Checker{HTTP: &http.Client{Timeout: 30 * time.Second}, API: "https://api.github.com", Repo: repo}
}

// Latest returns the newest published release. It needs no sign-in, so it
// only works for public repositories.
func (c *Checker) Latest() (*Release, error) {
	req, err := http.NewRequest(http.MethodGet, c.API+"/repos/"+c.Repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "clockwork-updater")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("no releases found (the repository may be private)")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		Tag     string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := decodeJSON(resp.Body, &body); err != nil {
		return nil, err
	}
	r := &Release{Tag: body.Tag, URL: body.HTMLURL}
	for _, a := range body.Assets {
		switch a.Name {
		case ExeName:
			r.ExeURL = a.URL
		case SumName:
			r.SumURL = a.URL
		}
	}
	if r.ExeURL == "" || r.SumURL == "" {
		return nil, fmt.Errorf("release %s has no %s with a checksum yet", r.Tag, ExeName)
	}
	return r, nil
}

// Download fetches the release's exe into dir and checks its SHA-256. It
// returns the path of the verified file.
func (c *Checker) Download(r *Release, dir string) (string, error) {
	want, err := c.checksum(r.SumURL)
	if err != nil {
		return "", err
	}
	resp, err := c.get(r.ExeURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	path := filepath.Join(dir, "clockwork-"+safeTag(r.Tag)+".exe")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(path)
		return "", fmt.Errorf("the download didn't match its checksum, so it wasn't used")
	}
	return path, nil
}

func (c *Checker) checksum(url string) (string, error) {
	resp, err := c.get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	line, _ := bufio.NewReader(io.LimitReader(resp.Body, 4096)).ReadString('\n')
	fields := strings.Fields(line)
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("the release's checksum file isn't valid")
	}
	return strings.ToLower(fields[0]), nil
}

func (c *Checker) get(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "clockwork-updater")
	// Downloads can be larger than the API timeout allows.
	client := *c.HTTP
	client.Timeout = 10 * time.Minute
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	return resp, nil
}

func safeTag(tag string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, tag)
}

// Newer reports whether version a (like "v0.1.5") is newer than b. A
// version that doesn't parse is never newer, and "dev" builds never update.
func Newer(a, b string) bool {
	pa, oka := parse(a)
	pb, okb := parse(b)
	if !oka || !okb {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
