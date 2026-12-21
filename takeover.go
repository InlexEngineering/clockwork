package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// listenOrTakeOver listens on addr. If another copy of Clockwork already
// has the port, it asks that copy to quit (unless it is this same version)
// and takes over, so updating is just a matter of running the new exe.
//
// It returns a nil listener when the running copy should be kept: either it
// is the same version, or the port is used by something that isn't
// Clockwork, or the old copy didn't quit in time.
func listenOrTakeOver(addr string, port int) net.Listener {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln
	}
	base := fmt.Sprintf("http://localhost:%d", port)
	client := &http.Client{Timeout: 3 * time.Second}

	running, isClockwork := runningVersion(client, base)
	switch {
	case !isClockwork:
		log.Printf("port %d is in use by another program (%v)", port, err)
		return nil
	case running == version:
		log.Printf("Clockwork %s is already running; showing it", version)
		return nil
	}

	log.Printf("closing Clockwork %s so %s can take over", orUnknown(running), version)
	req, _ := http.NewRequest(http.MethodPost, base+"/quit", nil)
	req.Header.Set("Origin", base) // the running copy only accepts its own origin
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
	for i := 0; i < 50; i++ {
		time.Sleep(100 * time.Millisecond)
		if ln, err := net.Listen("tcp", addr); err == nil {
			return ln
		}
	}
	log.Printf("the running copy didn't close; showing it instead")
	return nil
}

// runningVersion asks whatever is on the port which Clockwork version it
// is. Versions before v0.1.2 have no /version page, so they are recognised
// by their icon instead and reported as "".
func runningVersion(client *http.Client, base string) (string, bool) {
	if resp, err := client.Get(base + "/version"); err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("X-Clockwork"), "1") {
			return strings.TrimSpace(string(b)), true
		}
	}
	resp, err := client.Get(base + "/static/icon.svg")
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return "", resp.StatusCode == http.StatusOK && strings.Contains(string(b), "<svg") && strings.Contains(string(b), "#1f6feb")
}

func orUnknown(v string) string {
	if v == "" {
		return "(older version)"
	}
	return v
}
