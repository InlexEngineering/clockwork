package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A crash has to leave its reason in the log file, including when there is
// no stderr, as when the Windows build is started from a shortcut.
func TestCrashIsLogged(t *testing.T) {
	if os.Getenv("CLOCKWORK_TEST_CRASH") != "" {
		os.Stderr.Close()
		setupLog()
		log.Print("about to crash")
		go func() { panic("crashed on purpose") }()
		select {}
	}
	home := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashIsLogged$")
	cmd.Env = append(os.Environ(), "CLOCKWORK_TEST_CRASH=1", "CLOCKWORK_HOME="+home)
	if err := cmd.Run(); err == nil {
		t.Fatal("the test process should have crashed")
	}
	b, err := os.ReadFile(filepath.Join(home, "clockwork", "clockwork.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"about to crash", "panic: crashed on purpose", "main_test.go"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the log has no %q:\n%s", want, b)
		}
	}
}
