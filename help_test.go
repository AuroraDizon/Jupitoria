package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpLog(t *testing.T) {
	d := t.TempDir()
	t.Setenv("SOLLESS_ACTIVITY", d)
	helpNote("nobody asked for this")
	if _, err := os.Stat(filepath.Join(d, "jupitoria.json")); err == nil {
		t.Fatal("wrote while it was off")
	}
	os.WriteFile(filepath.Join(d, "jupitoria.on"), nil, 0o600)
	helpNote("Copy C:\\Users\\wren\\moon.png", "dial tcp 192.168.1.20:22: refused")
	b, _ := os.ReadFile(filepath.Join(d, "jupitoria.json"))
	if s := string(b); strings.Contains(s, "wren") || strings.Contains(s, "192.168") || !strings.Contains(s, "refused") || !strings.Contains(s, `"bad":true`) {
		t.Fatal(s)
	}
}
