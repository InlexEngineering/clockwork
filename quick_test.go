package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTrayClickDependsOnTheTimer(t *testing.T) {
	a, fj, c := testApp(t)
	a.trayTapped()
	if fj.quick != 1 || fj.opened != 0 {
		t.Fatalf("nothing running: quick entry %d, window %d", fj.quick, fj.opened)
	}
	c.add(time.Minute)
	post(t, a.routes(), "/start", url.Values{"key": {"PMP-2"}}, here)
	a.trayTapped()
	if fj.quick != 1 || fj.opened != 1 {
		t.Errorf("timer running: quick entry %d, window %d", fj.quick, fj.opened)
	}
}

func TestTrayDoubleClickOpensTheWindow(t *testing.T) {
	a, fj, c := testApp(t)
	a.trayTapped()
	c.add(200 * time.Millisecond)
	a.trayTapped()
	if fj.opened != 1 {
		t.Errorf("window came up %d times", fj.opened)
	}
}

func TestTrayClickClosesQuickEntry(t *testing.T) {
	a, fj, c := testApp(t)
	a.trayTapped()
	c.add(5 * time.Second)
	// Pressing the mouse on the icon takes the focus; letting go is the click.
	if got := post(t, a.routes(), "/quick/close", url.Values{"why": {"blur"}}, here).Body.String(); got != "closed" {
		t.Errorf("reply = %q", got)
	}
	c.add(100 * time.Millisecond)
	a.trayTapped()
	if fj.quick != 1 || fj.opened != 0 {
		t.Errorf("quick entry %d, window %d", fj.quick, fj.opened)
	}
	c.add(5 * time.Second)
	if a.trayTapped(); fj.quick != 2 {
		t.Error("the next click should open it again")
	}
}

func TestQuickEntryStartsAndSaysSo(t *testing.T) {
	a, fj, _ := testApp(t)
	h := a.routes()
	if body := get(t, h, "/quick").Body.String(); !strings.Contains(body, `id="workq"`) || !strings.Contains(body, `id="workep"`) || strings.Contains(body, "data-done") {
		t.Error("should show the box")
	}
	req := post(t, h, "/work/start", url.Values{"key": {"ENG-319"}}, here)
	if req.Code != 303 {
		t.Fatalf("code = %d", req.Code)
	}
	if body := get(t, h, "/quick").Body.String(); !strings.Contains(body, "data-done") || !strings.Contains(body, "Started ENG-319.") {
		t.Error("should say the timer started")
	}
	if post(t, h, "/quick/close", url.Values{"why": {"open"}}, here); fj.opened != 1 {
		t.Error("Open Clockwork should bring the window up")
	}
}
