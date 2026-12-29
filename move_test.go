package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// moved runs one job and hands back how it went
func moved(t *testing.T, a *App, q *jobAsk) jobView {
	t.Helper()
	if _, err := a.startJob(q); err != nil {
		t.Fatal(err)
	}
	return wait(t, a)
}

// A move in one place must be the very same file afterwards, with nothing copied.
func TestMoveIsNoCopy(t *testing.T) {
	for _, on := range []string{"pc", "srv"} {
		t.Run(on, func(t *testing.T) {
			a, d, home := testApp(t), t.TempDir(), ""
			if on == "srv" {
				_, d, home = aServer(t, a)
			} else {
				home = d
			}
			f, _ := a.fs(on)
			put(t, d, map[string]string{"Show/S1/1.mkv": "one", "Show/S1/2.mkv": "new", "Show/S2/1.mkv": "two", "Old/Show/S1/2.mkv": "old", "big.mkv": "big"})
			was := map[string]os.FileInfo{}
			for _, n := range []string{"Show/S1/1.mkv", "Show/S1/2.mkv", "Show/S2/1.mkv", "big.mkv"} {
				was[n], _ = os.Stat(filepath.Join(d, n))
				os.SameFile(was[n], was[n]) // Windows looks up which file it is only when asked, by its old path
			}
			v := moved(t, a, &jobAsk{From: on, To: on, Paths: []string{f.Join(home, "big.mkv"), f.Join(home, "Show")}, Dir: f.Join(home, "Old"), Move: true, Clash: "replace"})
			if v.State != "done" || v.Done != 0 || v.Total != 0 {
				t.Fatalf("%+v", v)
			}
			if got := tree(t, d); got != "Old/ Old/Show/ Old/Show/S1/ Old/Show/S1/1.mkv=one Old/Show/S1/2.mkv=new Old/Show/S2/ Old/Show/S2/1.mkv=two Old/big.mkv=big" {
				t.Fatal(got)
			}
			for n, w := range was {
				if i, err := os.Stat(filepath.Join(d, "Old", n)); err != nil || !os.SameFile(i, w) {
					t.Error(n, "was copied")
				}
			}
			// keeping what's there leaves the original alone
			put(t, d, map[string]string{"big.mkv": "other"})
			v = moved(t, a, &jobAsk{From: on, To: on, Paths: []string{f.Join(home, "big.mkv")}, Dir: f.Join(home, "Old"), Move: true, Clash: "skip"})
			if b, _ := os.ReadFile(filepath.Join(d, "big.mkv")); v.Skipped != 1 || string(b) != "other" {
				t.Fatalf("%+v", v)
			}
		})
	}
}

func TestMoveBetweenPlaces(t *testing.T) {
	a := testApp(t)
	_, d, home := aServer(t, a)
	pc := t.TempDir()
	put(t, pc, map[string]string{"Show/1.mkv": "one"})
	if v := moved(t, a, &jobAsk{From: "pc", To: "srv", Paths: []string{filepath.Join(pc, "Show")}, Dir: home, Move: true, Clash: "skip"}); v.State != "done" {
		t.Fatalf("%+v", v)
	}
	if tree(t, pc) != "" || tree(t, d) != "Show/ Show/1.mkv=one" {
		t.Fatal(tree(t, pc), tree(t, d))
	}
	if v := moved(t, a, &jobAsk{From: "srv", To: "pc", Paths: []string{home + "/Show"}, Dir: pc, Move: true, Clash: "skip"}); v.State != "done" {
		t.Fatalf("%+v", v)
	}
	if tree(t, d) != "" || tree(t, pc) != "Show/ Show/1.mkv=one" {
		t.Fatal(tree(t, pc), tree(t, d))
	}
}

// shServer runs whatever it's asked to in a shell, or says yes and does nothing
func shServer(t *testing.T, works bool, home string) *ssh.Client {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	key, _ := ssh.NewSignerFromKey(k)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(key)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_, chs, rq, err := ssh.NewServerConn(c, cfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(rq)
		for n := range chs {
			ch, rs, _ := n.Accept()
			go func() {
				for r := range rs {
					r.Reply(r.Type == "exec", nil)
					if r.Type != "exec" {
						continue
					}
					var m struct{ Cmd string }
					ssh.Unmarshal(r.Payload, &m)
					if runtime.GOOS == "windows" { // the pretend server's /C:/ is C:/ to a shell
						m.Cmd = strings.ReplaceAll(m.Cmd, home, strings.TrimPrefix(home, "/"))
					}
					var st struct{ N uint32 }
					if works && exec.Command("sh", "-c", m.Cmd).Run() != nil {
						st.N = 1
					}
					ch.SendRequest("exit-status", false, ssh.Marshal(st))
					ch.Close()
				}
			}()
		}
	}()
	cli, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	return cli
}

func TestServerCopiesByItself(t *testing.T) {
	if _, err := exec.LookPath("cp"); err != nil {
		t.Skip("no cp here")
	}
	for _, works := range []bool{true, false} {
		a := testApp(t)
		c, d, home := aServer(t, a)
		c.cli = shServer(t, works, home)
		put(t, d, map[string]string{"It's $far.mkv": "stars", "to/x": ""})
		j := &Job{stop: make(chan struct{})}
		did, err := j.onServer(srvFS{c, c.bulk}, copyItem{from: home + "/It's $far.mkv", to: home + "/to/It's $far.mkv", size: 5})
		if err != nil || did != works {
			t.Fatal(works, did, err)
		}
		// and a whole job, which falls back to the slow way when the server can't
		v := moved(t, a, &jobAsk{From: "srv", To: "srv", Paths: []string{home + "/It's $far.mkv"}, Dir: home, Clash: "skip"})
		if b, _ := os.ReadFile(filepath.Join(d, "It's $far - copy.mkv")); v.State != "done" || v.Done != 5 || string(b) != "stars" {
			t.Fatalf("%+v %s", v, tree(t, d))
		}
		if m, _ := filepath.Glob(filepath.Join(d, "*"+partEnd)); len(m) > 0 {
			t.Fatal(m)
		}
	}
}

// Another disk: there the file has to be copied, and the original goes last.
func TestMoveToAnotherDisk(t *testing.T) {
	other, err := os.MkdirTemp("/dev/shm", "jup")
	if err != nil {
		t.Skip("no other disk here")
	}
	defer os.RemoveAll(other)
	a, d := testApp(t), t.TempDir()
	put(t, d, map[string]string{"Show/1.mkv": "one"})
	if os.Rename(filepath.Join(d, "Show"), filepath.Join(other, "x")) == nil {
		t.Skip("the same disk")
	}
	if v := moved(t, a, &jobAsk{From: "pc", To: "pc", Paths: []string{filepath.Join(d, "Show")}, Dir: other, Move: true}); v.State != "done" || v.Done != 3 {
		t.Fatalf("%+v", v)
	}
	if tree(t, d) != "" || tree(t, other) != "Show/ Show/1.mkv=one" {
		t.Fatal(tree(t, d), tree(t, other))
	}
}
