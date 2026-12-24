package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/InlexEngineering/clockwork/internal/jira"
)

func TestTimerBarShowsEP(t *testing.T) {
	a, _, _ := testApp(t)
	h := a.routes()
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	for _, p := range []string{"/", "/calendar", "/setup"} {
		inOrder(t, get(t, h, p).Body.String(), `class="timerbar"`, "PMP-2 Import models", `class="under"`, "EP-82 Pump upgrade", `action="/stop"`)
	}
}

func TestTimerBarWithoutEpic(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	fj.issues[1].ParentKey, fj.issues[1].ParentSummary, fj.issues[1].ParentIsEpic = "", "", false
	post(t, h, "/start", url.Values{"key": {"PMP-2"}}, here)
	if strings.Contains(get(t, h, "/setup").Body.String(), `class="under"`) {
		t.Error("a task that isn't under an epic should show only itself")
	}
}

func TestTrayMenuShowsRunningTaskAndEP(t *testing.T) {
	a, fj, c := testApp(t)
	now := func() string {
		task, epic := a.trayView().Now()
		return task + "|" + epic
	}
	if got := now(); got != "No timer running|" {
		t.Errorf("idle = %q", got)
	}

	// As after a restart: nothing has been read from Jira yet.
	if _, _, err := a.store.Start("ENG-900", "Test R&D rig", c.now()); err != nil {
		t.Fatal(err)
	}
	if got := now(); got != "ENG-900  Test R&&D rig|" {
		t.Errorf("before Jira is read = %q", got)
	}
	fj.byKey = []jira.Issue{{Key: "ENG-900", ProjectKey: "ENG", ParentKey: "ENG-1", ParentSummary: "EP-90 Rig", ParentIsEpic: true}}
	a.findRunningEpic()
	if got := now(); got != "ENG-900  Test R&&D rig|EP-90 Rig" {
		t.Errorf("after = %q", got)
	}
	select {
	case <-a.trayPoke:
	default:
		t.Error("the tray wasn't told")
	}
	a.findRunningEpic() // known now, so nothing changes
	select {
	case <-a.trayPoke:
		t.Error("read it again")
	default:
	}
}

func TestEpicTitle(t *testing.T) {
	for _, c := range []struct {
		is   jira.Issue
		want string
	}{
		{jira.Issue{Key: "PMP-2", ProjectKey: "PMP", ParentSummary: "EP-82 Pump upgrade", ParentIsEpic: true}, "EP-82 Pump upgrade"},
		{jira.Issue{Key: "INS-9", ProjectKey: "INS", ParentSummary: "Tidy up", ParentIsEpic: true}, "Tidy up"},
		{jira.Issue{Key: "INS-10", ProjectKey: "INS", ParentSummary: "A task", IsSubtask: true}, ""},
		{jira.Issue{Key: "INS-11", ProjectKey: "INS"}, ""},
	} {
		if got := epicTitle(c.is); got != c.want {
			t.Errorf("%s = %q, want %q", c.is.Key, got, c.want)
		}
	}
}
