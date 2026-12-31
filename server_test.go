package main

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// aServer connects the app to a folder over real SFTP, as if it were on another machine
func aServer(t *testing.T, a *App) (*Conn, string, string) {
	t.Helper()
	d := t.TempDir()
	link := func() *sftp.Client {
		x, y := net.Pipe()
		s, err := sftp.NewServer(y)
		if err != nil {
			t.Fatal(err)
		}
		go s.Serve()
		c, err := sftp.NewClientPipe(x, x)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close(); y.Close() })
		return c
	}
	home := "/" + strings.TrimPrefix(filepath.ToSlash(d), "/")
	c := &Conn{ID: "srv", Name: "A server", Home: home, files: link(), bulk: link()}
	a.conns[c.ID] = c
	return c, d, home
}

func TestOnAServer(t *testing.T) {
	a := testApp(t)
	_, d, home := aServer(t, a)
	put(t, d, map[string]string{"a.txt": "one", "b.txt": "one", "Show.S01E01.mkv": "x"})
	f, err := a.fs("srv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := moves(f, home, [][2]string{{"Show.S01E01.mkv", "Show/Season 01/Show.S01E01.mkv"}, {"a.txt", "b.txt"}, {"b.txt", "a.txt"}}, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "Show", "Season 01", "Show.S01E01.mkv")); string(b) != "x" {
		t.Fatal(tree(t, d))
	}
	if _, err := a.startZip(&arcAsk{FS: "srv", To: "srv", Dir: home, Name: "All", Paths: []string{path.Join(home, "Show"), path.Join(home, "a.txt")}}); err != nil {
		t.Fatal(err)
	}
	if v := wait(t, a); v.State != "done" {
		t.Fatalf("%+v", v)
	}
	if _, err := a.startUnzip(&arcAsk{FS: "srv", To: "srv", Dir: home, Paths: []string{path.Join(home, "All.zip")}}); err != nil {
		t.Fatal(err)
	}
	if v := wait(t, a); v.State != "done" || v.FilesOK != 2 {
		t.Fatalf("%+v", v)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "All", "Show", "Season 01", "Show.S01E01.mkv")); string(b) != "x" {
		t.Fatal(tree(t, d))
	}
	a.dupesStart("srv", []string{home}, false)
	for i := 0; i < 200 && a.dupes.view(false)["state"] != "done"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if g := a.dupes.view(true)["groups"].([]dupeGroup); len(g) != 2 || len(g[0].Files)+len(g[1].Files) != 5 {
		t.Fatalf("%+v", g)
	}
}

func TestConvertOnAServer(t *testing.T) {
	if !ffmpegOK() {
		t.Skip("no ffmpeg here")
	}
	a := testApp(t)
	_, d, home := aServer(t, a)
	conv = &convEngine{app: a, tmp: t.TempDir()}
	if b, err := exec.Command(toolPath("ffmpeg"), "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-f", "lavfi", "-i", "sine=f=300", "-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "5", "-c:a", "aac", filepath.Join(d, "It's far.mp4")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if _, err := a.convert(&convAsk{FS: "srv", Dir: home, Names: []string{"It's far.mp4"}, Format: "hevc", After: "replace"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; conv.working() && i < 1200; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	it := conv.view()["items"].([]convItem)[0]
	es, _ := os.ReadDir(d)
	if it.State != "done" || it.NewName != "It's far.mp4" || len(es) != 1 {
		t.Fatalf("%+v %v", it, es)
	}
	if st, _ := os.Stat(filepath.Join(d, "It's far.mp4")); st.Size() != it.NewSize || it.NewSize >= it.Size {
		t.Fatalf("%+v", it)
	}
	if es, _ := os.ReadDir(conv.tmp); len(es) != 0 {
		t.Fatal("left behind", es)
	}
}

var _ io.Closer = (*sftp.Client)(nil)
