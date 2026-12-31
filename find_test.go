package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a/b/c/Moon Landing.mkv", "a/moon.txt", "x/landing on the moon.txt", "x/.hidden/moon landing.txt", "Moon landing/none.txt"} {
		p := filepath.Join(d, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o600)
	}
	look := func(text string, hidden bool) int {
		s := &findScan{stop: make(chan struct{})}
		s.run(pcFS{}, d, matcher(text), hidden)
		if s.state != "done" {
			t.Fatal(s.state)
		}
		return len(s.view()["hits"].([]findHit))
	}
	for _, c := range []struct {
		text   string
		hidden bool
		want   int
	}{{"landing moon", false, 3}, {"landing moon", true, 4}, {"*.mkv", false, 1}, {"mars", true, 0}} {
		if n := look(c.text, c.hidden); n != c.want {
			t.Errorf("%q found %d, not %d", c.text, n, c.want)
		}
	}
	s := &findScan{stop: make(chan struct{})}
	s.cancel()
	s.run(pcFS{}, d, matcher("moon"), true)
	if s.state != "stopped" {
		t.Error(s.state)
	}
}

func TestZipAllCores(t *testing.T) {
	d, r := t.TempDir(), rand.New(rand.NewSource(7))
	want := map[string][]byte{}
	put := func(n string, b []byte) {
		p := filepath.Join(d, "in", filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, b, 0o600)
		want["in/"+n] = b
	}
	words := func(n int) []byte {
		var b bytes.Buffer
		for b.Len() < n {
			fmt.Fprintf(&b, "orbit %d of the %s; ", r.Intn(9999), []string{"moon", "sun", "comet"}[r.Intn(3)])
		}
		return b.Bytes()[:n]
	}
	put("empty.txt", nil)
	put("Ünï/größe.txt", words(5000))
	noise := make([]byte, 3<<20+17)
	r.Read(noise)
	put("noise.bin", noise)
	put("song.mp3", noise[:2<<20])
	for _, n := range []int{zipSmall, zipSmall + 1, 2 * squeezeBlock, 2*squeezeBlock + 1, 9<<20 + 5} {
		put(fmt.Sprintf("big%d.txt", n), words(n))
	}
	for i := range 300 {
		put(fmt.Sprintf("many/%d.txt", i), words(r.Intn(20000)))
	}
	j := &Job{stop: make(chan struct{}), lastAt: time.Now()}
	zipUp(j, pcFS{}, pcFS{}, []string{filepath.Join(d, "in")}, d, "out")
	if len(j.errs) > 0 || j.filesOK != len(want) || j.done != j.total {
		t.Fatal(j.errs, j.filesOK, len(want), j.done, j.total)
	}
	if keep := os.Getenv("KEEP_ZIP"); keep != "" {
		b, _ := os.ReadFile(filepath.Join(d, "out.zip"))
		os.WriteFile(keep, b, 0o600)
	}
	z, err := zip.OpenReader(filepath.Join(d, "out.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	n := 0
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		n++
		o, _ := f.Open()
		b, err := io.ReadAll(o)
		if err != nil || !bytes.Equal(b, want[f.Name]) {
			t.Error(f.Name, err)
		}
		if time.Since(f.Modified) > time.Hour || time.Since(f.Modified) < -time.Hour {
			t.Error(f.Name, "has the wrong time", f.Modified)
		}
	}
	if n != len(want) {
		t.Error(n, "files")
	}
	// stopped half way: nothing stays behind
	j = &Job{stop: make(chan struct{}), lastAt: time.Now(), stopped: true}
	go func() { time.Sleep(20 * time.Millisecond); close(j.stop) }()
	zipUp(j, pcFS{}, pcFS{}, []string{filepath.Join(d, "in")}, d, "half")
	if l, _ := filepath.Glob(filepath.Join(d, "half*"+partEnd)); len(l) > 0 {
		t.Error("half a zip stayed", l)
	}
}

func TestSystemFolder(t *testing.T) {
	t.Setenv("SystemRoot", `C:\Windows`)
	if filepath.Separator == '\\' && (!systemFolder(`c:\windows`) || systemFolder(`C:\Users`) || systemFolder(`C:\Windows2`)) {
		t.Error("the wrong folders are left out")
	}
}

func TestBugPage(t *testing.T) {
	u, err := url.Parse(bugPage("It broke & stopped", `in C:\Users\wren\Films on 192.168.1.20 `+strings.Repeat("x", 9000)))
	if err != nil || u.Host != "github.com" {
		t.Fatal(u, err)
	}
	b := u.Query().Get("body")
	if u.Query().Get("title") != "It broke & stopped" || strings.Contains(b, "wren") || strings.Contains(b, "192.168") || !strings.Contains(b, appVersion) || len(u.String()) > 7500 {
		t.Error(b, len(u.String()))
	}
}
