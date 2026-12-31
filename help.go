package main

// The help log: what was tried and what went wrong, so that somebody the person trusts can help. It's written
// only while Plutonia's switch for it is on (that's the file jupitoria.on), on this PC, and Plutonia shows it
// only to the friends it was switched on for. It never holds passwords, keys, commands or what's on a
// terminal's screen; addresses and the name of the Windows account are taken out.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const helpApp = "jupitoria"

type helpLine struct {
	Kind string `json:"kind"`
	T    string `json:"t"`
	At   int64  `json:"at"`
	Bad  bool   `json:"bad,omitempty"`
	Why  string `json:"why,omitempty"`
}

var (
	helpMu    sync.Mutex
	addresses = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b|\[?\b[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{0,4}){3,7}\]?(:\d+)?`)
	accounts  = regexp.MustCompile(`(?i)([a-z]:[\\/]users[\\/]|/home/)[^\\/:"' ]+`)
)

func helpDir() string {
	if t := os.Getenv("SOLLESS_ACTIVITY"); t != "" {
		return t
	}
	c, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(c, "Solless", "activity")
}

// scrub takes addresses and the name of the account out
func scrub(s string) string {
	return accounts.ReplaceAllString(addresses.ReplaceAllString(s, "(address)"), "${1}…")
}

func clean(s string) string {
	s = scrub(s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// helpNote writes one line down, if that's switched on. why is "" when it went well.
func helpNote(what string, why ...string) {
	dir := helpDir()
	if dir == "" {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, helpApp+".on")); err != nil {
		return
	}
	helpMu.Lock()
	defer helpMu.Unlock()
	var all struct {
		Items []helpLine `json:"items"`
	}
	name := filepath.Join(dir, helpApp+".json")
	if b, err := os.ReadFile(name); err == nil {
		json.Unmarshal(b, &all)
	}
	w := clean(strings.Join(why[:min(len(why), 5)], "; "))
	all.Items = append(all.Items, helpLine{"job", clean(what), time.Now().UnixMilli(), w != "", w})
	if n := len(all.Items); n > 200 {
		all.Items = all.Items[n-200:]
	}
	b, _ := json.Marshal(all)
	if os.WriteFile(name+".new", b, 0o600) == nil {
		os.Rename(name+".new", name)
	}
}

// helpJob is for the end of a job. Don't hold its lock.
func helpJob(j *Job) {
	j.mu.Lock()
	what, state, errs := j.title, j.state, append([]string{}, j.errs...)
	j.mu.Unlock()
	if state == "stopped" {
		what += " (stopped)"
	}
	helpNote(what, errs...)
}
