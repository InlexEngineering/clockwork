//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyExeAndShortcut(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.exe")
	dst := filepath.Join(dir, "Clockwork", "clockwork.exe")
	if err := os.WriteFile(src, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("old"), 0o755)
	if err := copyExe(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Fatalf("dst = %q", b)
	}
	link := filepath.Join(dir, "Clockwork.lnk")
	if err := writeShortcut(link, dst, "-no-browser"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(link); err != nil || fi.Size() == 0 {
		t.Fatalf("shortcut not written: %v", err)
	}
	if !samePath(dst, filepath.Join(dir, "clockwork", "CLOCKWORK.EXE")) {
		t.Error("samePath should ignore case")
	}
}
