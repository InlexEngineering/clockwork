package main

import (
	"log"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/InlexEngineering/clockwork/internal/update"
)

// updateRepo is the GitHub repository Clockwork checks for new releases.
// CLOCKWORK_UPDATE_REPO overrides it; set it to "off" to turn checks off.
var updateRepo = "InlexEngineering/clockwork"

const updateEvery = 24 * time.Hour

type updater interface {
	Latest() (*update.Release, error)
	Download(r *update.Release, dir string) (string, error)
}

func newUpdater() updater {
	repo := updateRepo
	if v := os.Getenv("CLOCKWORK_UPDATE_REPO"); v != "" {
		repo = v
	}
	if repo == "off" || version == "dev" {
		return nil
	}
	return update.New(repo)
}

// checkForUpdate asks GitHub for the latest release and remembers it if
// it's newer than this one.
func (a *app) checkForUpdate() {
	if a.updates == nil {
		return
	}
	r, err := a.updates.Latest()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updateChecked = a.now()
	if err != nil {
		a.updateErr = err.Error()
		log.Printf("update check: %v", err)
		return
	}
	a.updateErr = ""
	if update.Newer(r.Tag, version) {
		a.available = r
	} else {
		a.available = nil
	}
}

// watchForUpdates checks shortly after start and then once a day.
func (a *app) watchForUpdates() {
	if a.updates == nil {
		return
	}
	time.Sleep(5 * time.Second)
	for {
		a.checkForUpdate()
		time.Sleep(updateEvery)
	}
}

func (a *app) availableUpdate() *update.Release {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.available
}

// launchExe starts a downloaded Clockwork. It takes over from this copy
// (which then exits) and installs itself, without opening another tab.
func launchExe(path string) error {
	return exec.Command(path, "-no-browser").Start()
}

type updatingPage struct {
	Version string
	Tag     string
}

func (a *app) handleUpdate(w http.ResponseWriter, r *http.Request) {
	rel := a.availableUpdate()
	if rel == nil || a.updates == nil {
		a.setFlash("ok", "Clockwork is up to date.")
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	dir, err := os.MkdirTemp("", "clockwork-update-")
	if err == nil {
		var path string
		path, err = a.updates.Download(rel, dir)
		if err == nil {
			err = a.launch(path)
		}
	}
	if err != nil {
		log.Printf("update to %s: %v", rel.Tag, err)
		a.setFlash("error", "Couldn't update to "+rel.Tag+": "+err.Error())
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	log.Printf("updating to %s", rel.Tag)
	a.render(w, "updating.html", updatingPage{Version: version, Tag: rel.Tag})
}

// handleCheckUpdate checks now, from the Settings page.
func (a *app) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	a.checkForUpdate()
	a.mu.Lock()
	switch {
	case a.updates == nil:
		a.flash = flash{Kind: "error", Text: "Update checks are turned off in this build."}
	case a.updateErr != "":
		a.flash = flash{Kind: "error", Text: "Couldn't check for updates: " + a.updateErr}
	case a.available != nil:
		a.flash = flash{Kind: "ok", Text: "Clockwork " + a.available.Tag + " is available."}
	default:
		a.flash = flash{Kind: "ok", Text: "Clockwork " + version + " is the latest version."}
	}
	a.mu.Unlock()
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
}
