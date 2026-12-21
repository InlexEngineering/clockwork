// Package config loads and saves Clockwork's credentials.
//
// Credentials live on the user's own machine, following the Inlex
// convention of one folder per service under ~/.inlex:
//
//	~/.inlex/jira/clockwork.json   {"site": "...", "email": "...", "api_token": "..."}
//	~/.inlex/toggl/clockwork.json  {"api_token": "..."}   (optional, see below)
//
// The Toggl token is normally read from Toggl Desktop's local database, so
// most people never need the Toggl file. It is only used as a fallback.
//
// Credentials never leave the backend: they are not sent to the browser.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultJiraSite is the Inlex Jira Cloud site.
const DefaultJiraSite = "https://inlex.atlassian.net"

// Jira holds the Jira Cloud credentials (basic auth: email + API token).
type Jira struct {
	Site     string `json:"site"`
	Email    string `json:"email"`
	APIToken string `json:"api_token"`
}

// Complete reports whether every field needed to call Jira is filled in.
func (j Jira) Complete() bool {
	return j.Site != "" && j.Email != "" && j.APIToken != ""
}

// Toggl holds a Toggl Track API token entered by hand.
type Toggl struct {
	APIToken string `json:"api_token"`
}

// Dir returns the ~/.inlex folder. CLOCKWORK_HOME overrides it (used by tests).
func Dir() (string, error) {
	if d := os.Getenv("CLOCKWORK_HOME"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".inlex"), nil
}

func path(service string) (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, service, "clockwork.json"), nil
}

// LoadJira reads the Jira credentials. A missing file returns an empty
// Jira and no error, so the caller can show the setup page.
func LoadJira() (Jira, error) {
	var j Jira
	if err := load("jira", &j); err != nil {
		return j, err
	}
	if j.Site == "" {
		j.Site = DefaultJiraSite
	}
	return j, nil
}

// SaveJira writes the Jira credentials, readable only by the current user
// where the OS supports it.
func SaveJira(j Jira) error {
	j.Site = strings.TrimRight(strings.TrimSpace(j.Site), "/")
	j.Email = strings.TrimSpace(j.Email)
	j.APIToken = strings.TrimSpace(j.APIToken)
	if !j.Complete() {
		return errors.New("site, email and API token are all required")
	}
	if !strings.HasPrefix(j.Site, "https://") {
		return errors.New("the Jira site must start with https://")
	}
	return save("jira", j)
}

// LoadToggl reads the hand-entered Toggl token, if any.
func LoadToggl() (Toggl, error) {
	var t Toggl
	err := load("toggl", &t)
	return t, err
}

// SaveToggl writes a hand-entered Toggl token.
func SaveToggl(t Toggl) error {
	t.APIToken = strings.TrimSpace(t.APIToken)
	if t.APIToken == "" {
		return errors.New("the Toggl API token is required")
	}
	return save("toggl", t)
}

func load(service string, v any) error {
	p, err := path(service)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("reading %s: %w", p, err)
	}
	return nil
}

func save(service string, v any) error {
	p, err := path(service)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}
