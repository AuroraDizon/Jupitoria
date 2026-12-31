package main

import (
	"archive/zip"
	"bytes"
	"context"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, s := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// tree lists what's in a folder, as "name=text"
func tree(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		r, _ := filepath.Rel(dir, p)
		if r = filepath.ToSlash(r); r == "." {
			return nil
		}
		if i.IsDir() {
			out = append(out, r+"/")
			return nil
		}
		b, _ := os.ReadFile(p)
		out = append(out, r+"="+string(b))
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, " ")
}

func TestMoves(t *testing.T) {
	f, d := pcFS{}, t.TempDir()
	put(t, d, map[string]string{"a": "1", "b": "2", "c.mkv": "3", "taken": "4"})
	before := tree(t, d)
	// swapping, capitals, and new folders
	made, err := moves(f, d, [][2]string{{"a", "b"}, {"b", "a"}, {"c.mkv", "Show/Season 01/C.mkv"}}, nil)
	if err != nil || tree(t, d) != "Show/ Show/Season 01/ Show/Season 01/C.mkv=3 a=2 b=1 taken=4" {
		t.Fatal(err, tree(t, d))
	}
	if strings.Join(made, ",") != "Show,Show/Season 01" {
		t.Fatal(made)
	}
	// and back again: the folders it made go too
	if _, err := moves(f, d, [][2]string{{"b", "a"}, {"a", "b"}, {"Show/Season 01/C.mkv", "c.mkv"}}, made); err != nil || tree(t, d) != before {
		t.Fatal(err, tree(t, d))
	}
	if _, err := moves(f, d, [][2]string{{"a", "A"}}, nil); err != nil {
		t.Fatal(err)
	}
	moves(f, d, [][2]string{{"A", "a"}}, nil)
	for _, bad := range [][][2]string{{{"a", "taken"}}, {{"a", "x"}, {"b", "X"}}, {{"a", "../a"}}, {{"a", ""}}, {{"a", "b:c"}}, {{"gone", "x"}}, {{"a", "new/x"}, {"b", "taken/x"}}} {
		if _, err := moves(f, d, bad, nil); err == nil {
			t.Fatalf("%v was allowed", bad)
		}
		if tree(t, d) != before {
			t.Fatalf("%v changed something: %s", bad, tree(t, d))
		}
	}
}

func wait(t *testing.T, a *App) jobView {
	t.Helper()
	for i := 0; i < 400; i++ {
		if !a.working() {
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.jobs[len(a.jobs)-1].view()
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("a job didn't end")
	return jobView{}
}

func testApp(t *testing.T) *App {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newApp(st)
}

func TestZipAndBack(t *testing.T) {
	a, d := testApp(t), t.TempDir()
	put(t, d, map[string]string{"in/Films/é film.txt": "one", "in/Films/sub/two.mkv": strings.Repeat("two", 9000), "in/note.txt": "three", "out/x": ""})
	os.MkdirAll(filepath.Join(d, "in", "Films", "empty"), 0o755)
	in, out := filepath.Join(d, "in"), filepath.Join(d, "out")
	if _, err := a.startZip(&arcAsk{FS: "pc", To: "pc", Dir: out, Name: "Both", Paths: []string{filepath.Join(in, "Films"), filepath.Join(in, "note.txt")}}); err != nil {
		t.Fatal(err)
	}
	if v := wait(t, a); v.State != "done" || v.FilesOK != 3 {
		t.Fatalf("%+v", v)
	}
	if _, err := a.startUnzip(&arcAsk{FS: "pc", To: "pc", Dir: out, Paths: []string{filepath.Join(out, "Both.zip")}}); err != nil {
		t.Fatal(err)
	}
	if v := wait(t, a); v.State != "done" || v.FilesOK != 3 {
		t.Fatalf("%+v", v)
	}
	if got, want := tree(t, filepath.Join(out, "Both")), tree(t, in); got != want {
		t.Fatalf("got %.200s want %.200s", got, want)
	}
}

func TestUnzipStaysInside(t *testing.T) {
	a, d := testApp(t), t.TempDir()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range []string{"../../evil.txt", `..\evil2.txt`, "/abs.txt", "C:/drive.txt", "ok/fine.txt", "ok/FINE.txt", "ok/con.txt"} {
		w, _ := z.Create(n)
		w.Write([]byte("x"))
	}
	z.Close()
	os.MkdirAll(filepath.Join(d, "in", "deep"), 0o755)
	os.WriteFile(filepath.Join(d, "in", "deep", "bad.zip"), b.Bytes(), 0o644)
	if _, err := a.startUnzip(&arcAsk{FS: "pc", To: "pc", Dir: filepath.Join(d, "in", "deep"), Paths: []string{filepath.Join(d, "in", "deep", "bad.zip")}}); err != nil {
		t.Fatal(err)
	}
	v := wait(t, a)
	filepath.Walk(d, func(p string, i os.FileInfo, err error) error {
		r, _ := filepath.Rel(d, p)
		if r = filepath.ToSlash(r); r != "." && r != "in" && r != "in/deep" && !strings.HasPrefix(r, "in/deep/bad") {
			t.Fatalf("%s got out", r)
		}
		return nil
	})
	if v.FilesOK != 7 {
		t.Fatalf("%+v %s", v, tree(t, d))
	}
}

func TestDupes(t *testing.T) {
	a, d := testApp(t), t.TempDir()
	big := make([]byte, 300<<10)
	rand.New(rand.NewSource(1)).Read(big)
	other := append([]byte{}, big...)
	other[150<<10] ^= 1 // the same at both ends, but not in the middle
	put(t, d, map[string]string{"one.bin": string(big), "sub/two.bin": string(big), "near.bin": string(other), "x.txt": "hey", "y.txt": "hey", "z.txt": "hoy", "e1": "", "e2": ""})
	os.Link(filepath.Join(d, "one.bin"), filepath.Join(d, "hard.bin"))
	if _, err := a.dupesStart("pc", []string{d}, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && a.dupes.view(false)["state"] != "done"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	g := a.dupes.view(true)["groups"].([]dupeGroup)
	if len(g) != 2 || len(g[0].Files) != 2 || g[0].Size != 300<<10 || len(g[1].Files) != 2 {
		t.Fatalf("%+v", g)
	}
	// never the last copy: not when all are picked, and not when the other one has changed since
	all := []string{g[1].Files[0].Path, g[1].Files[1].Path}
	r, err := a.dupesDelete(a.dupes.ID, all)
	if err != nil || r.(map[string]any)["done"] != 0 {
		t.Fatal(r, err)
	}
	os.WriteFile(g[0].Files[0].Path, []byte("changed"), 0o644)
	r, _ = a.dupesDelete(a.dupes.ID, []string{g[0].Files[1].Path})
	if r.(map[string]any)["done"] != 0 {
		t.Fatal("deleted the last copy")
	}
}

func TestNewName(t *testing.T) {
	for _, c := range []struct {
		name, ext, format string
		i                 int
		want              string
	}{{"A.b.mkv", ".mkv", "hevc", 1, "A.b (smaller).mkv"}, {"A.avi", ".mkv", "hevc", 1, "A.mkv"}, {"A.avi", ".mkv", "hevc", 2, "A (2).mkv"}, {"A.mp4", ".mp4", "h264", 2, "A (H.264 2).mp4"}, {"a.JPG", ".jpg", "jpg", 1, "a (converted).jpg"}} {
		if got := newName(c.name, c.ext, c.format, c.i); got != c.want {
			t.Errorf("%v: %s", c, got)
		}
	}
}

// real conversions, when ffmpeg is here
func TestConvert(t *testing.T) {
	if !ffmpegOK() {
		t.Skip("no ffmpeg here")
	}
	a, d := testApp(t), t.TempDir()
	conv = &convEngine{app: a, tmp: t.TempDir()}
	ff := func(args ...string) {
		t.Helper()
		if b, err := exec.Command(toolPath("ffmpeg"), append([]string{"-loglevel", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
	}
	at := func(n string) string { return filepath.Join(d, n) }
	os.WriteFile(at("s.srt"), []byte("1\n00:00:01,000 --> 00:00:03,000\nhello\n"), 0o644)
	ff("-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-f", "lavfi", "-i", "sine=f=300", "-i", at("s.srt"), "-t", "8", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "8", "-c:a", "flac", "-c:s", "srt", at("Clip.mkv"))
	ff("-f", "lavfi", "-i", "sine=f=300", "-t", "6", at("Song.wav"))
	ff("-f", "lavfi", "-i", "testsrc2=size=320x240", "-frames:v", "1", at("Pic.png"))
	os.WriteFile(at("Broken.mkv"), []byte("not a video at all"), 0o644)
	do := func(format, after string, names ...string) {
		t.Helper()
		if _, err := a.convert(&convAsk{FS: "pc", Dir: d, Names: names, Format: format, After: after}); err != nil {
			t.Fatal(err)
		}
		for i := 0; conv.working(); i++ {
			if time.Sleep(50 * time.Millisecond); i > 1200 {
				t.Fatal("it didn't end")
			}
		}
	}
	last := func() convItem { l := conv.view()["items"].([]convItem); return l[len(l)-1] }
	for _, c := range [][3]string{{"hevc", "Clip.mkv", "Clip (smaller).mkv"}, {"h264", "Clip.mkv", "Clip.mp4"}, {"mp4", "Clip.mkv", "Clip (2).mp4"}, {"mp3", "Clip.mkv", "Clip.mp3"}, {"mp3", "Song.wav", "Song.mp3"},
		{"flac", "Song.wav", "Song.flac"}, {"m4a", "Song.mp3", "Song.m4a"}, {"opus", "Song.wav", "Song.opus"}, {"webp", "Pic.png", "Pic.webp"}, {"jpg", "Pic.png", "Pic.jpg"}, {"png", "Pic.jpg", "Pic (2).png"}} {
		if do(c[0], "ask", c[1]); last().State != "ready" || last().NewName != c[2] {
			t.Fatalf("%v: %+v", c, last())
		}
	}
	if p, _ := probeAny(context.Background(), []string{"-i", at("Clip.mp4")}); p == nil || p.Subs != 1 || p.AudioCodecs[0] != "aac" || p.Video != "h264" {
		t.Fatalf("%+v", p)
	}
	if do("mp4", "ask", "Broken.mkv"); last().State != "failed" {
		t.Fatalf("%+v", last())
	}
	// a file that isn't the one that was converted is never touched
	do("webp", "ask", "Pic.png")
	it := last()
	os.WriteFile(at("Pic.png"), []byte("something else"), 0o644)
	if err := conv.decide(it.ID, "use"); err == nil {
		t.Fatal("replaced another file")
	}
	if b, _ := os.ReadFile(at("Pic.png")); string(b) != "something else" {
		t.Fatal("touched another file")
	}
	es, _ := os.ReadDir(d)
	for _, x := range es {
		if strings.HasPrefix(x.Name(), ".jup") {
			t.Fatal("left behind:", x.Name())
		}
	}
}
