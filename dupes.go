package main

// Finding files that are exactly the same, whatever they're called. First by size, then by a taste of
// the start and end, and only what still matches is read whole. Nothing is ever deleted here without
// checking again that another copy stays.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type dupeFile struct {
	Path string `json:"path"`
	Time int64  `json:"time"`
}
type dupeGroup struct {
	Size  int64      `json:"size"`
	Files []dupeFile `json:"files"`
}
type dupeScan struct {
	mu     sync.Mutex
	ID     string      `json:"id"`
	FS     string      `json:"fs"`
	Dirs   []string    `json:"dirs"`
	State  string      `json:"state"` // looking, comparing, done, stopped
	Files  int         `json:"files"`
	Total  int64       `json:"total"` // bytes to read whole
	Done   int64       `json:"done"`
	Extra  int64       `json:"extra"` // what could be freed
	Groups []dupeGroup `json:"groups"`
	Unread int         `json:"unread"` // couldn't be read
	Left   int         `json:"left"`   // folders of Windows and of programs, left out
	all    bool        // look in those too
	stop   chan struct{}
	once   sync.Once
}

func (d *dupeScan) view(full bool) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := map[string]any{"id": d.ID, "fs": d.FS, "dirs": d.Dirs, "state": d.State, "files": d.Files, "total": d.Total, "done": d.Done, "extra": d.Extra, "unread": d.Unread, "left": d.Left}
	if full {
		m["groups"] = append([]dupeGroup{}, d.Groups...)
	}
	return m
}

func (d *dupeScan) stopped() bool {
	select {
	case <-d.stop:
		return true
	default:
		return false
	}
}

func (a *App) dupesStart(id string, dirs []string, all bool) (any, error) {
	f, err := a.pickFS(id, true)
	if err != nil {
		return nil, err
	}
	d := &dupeScan{ID: newID(6), FS: id, State: "looking", all: all, stop: make(chan struct{})}
	for _, p := range dirs {
		if p = f.Clean(p); p == drives {
			return nil, errors.New("Pick a drive or folder first.")
		}
		d.Dirs = append(d.Dirs, p)
	}
	if len(d.Dirs) == 0 {
		return nil, errors.New("Pick a folder first.")
	}
	a.mu.Lock()
	if a.dupes != nil {
		a.dupes.cancel()
	}
	a.dupes = d
	a.mu.Unlock()
	go func() {
		fin := make(chan bool)
		go func() { d.run(f, a.conn(id)); close(fin) }()
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				a.tell("dupes", d.view(false))
			case <-fin:
				a.tell("dupes", d.view(false))
				return
			}
		}
	}()
	return d.view(false), nil
}

func (d *dupeScan) cancel() { d.once.Do(func() { close(d.stop) }) }

type foundFile struct {
	path string
	size int64
	time int64
	info fs.FileInfo
}

func (d *dupeScan) run(f FS, c *Conn) {
	_, pc := f.(pcFS)
	bySize := map[int64][]foundFile{}
	seen := map[string]bool{}
	var walk func(p string)
	walk = func(p string) {
		if d.stopped() || seen[p] {
			return
		}
		seen[p] = true
		kids, err := f.ReadDir(p)
		if err != nil {
			d.mu.Lock()
			d.Unread++
			d.mu.Unlock()
			return
		}
		for _, k := range kids {
			q := f.Join(p, k.Name())
			switch {
			case k.IsDir():
				if pc && (strings.EqualFold(k.Name(), "$RECYCLE.BIN") || strings.EqualFold(k.Name(), "System Volume Information")) {
					continue
				}
				if pc && !d.all && systemFolder(q) {
					d.mu.Lock()
					d.Left++
					d.mu.Unlock()
					continue
				}
				walk(q)
			case k.Mode().IsRegular() && k.Size() > 0 && !seen[q]: // links, and files only online, are left out
				if offline(k) {
					continue
				}
				seen[q] = true
				bySize[k.Size()] = append(bySize[k.Size()], foundFile{q, k.Size(), k.ModTime().Unix(), k})
				d.mu.Lock()
				d.Files++
				d.mu.Unlock()
			}
		}
	}
	for _, p := range d.Dirs {
		if i, err := f.Stat(p); err == nil && !i.IsDir() {
			continue
		}
		walk(p)
	}
	bad := func() { d.mu.Lock(); d.Unread++; d.mu.Unlock() }
	// a taste of each: the first and last 64 KB
	tastes := tasteAll(d, f, bySize)
	var left [][]foundFile
	for size, l := range bySize {
		if len(l) < 2 || d.stopped() {
			continue
		}
		by := map[string][]foundFile{}
		for _, x := range l {
			if pc && size > 0 { // two names for one and the same file (a hard link) free nothing
				twin := false
				for _, g := range by {
					for _, y := range g {
						twin = twin || os.SameFile(x.info, y.info)
					}
				}
				if twin {
					continue
				}
			}
			t := tastes[x.path]
			if t == "" {
				if !d.stopped() {
					bad()
				}
				continue
			}
			by[t] = append(by[t], x)
		}
		for _, g := range by {
			if len(g) > 1 {
				left = append(left, g)
			}
		}
	}
	sort.Slice(left, func(x, y int) bool { return left[x][0].size > left[y][0].size }) // the biggest first: they matter most
	d.mu.Lock()
	d.State = "comparing"
	for _, g := range left {
		d.Total += g[0].size * int64(len(g))
	}
	d.mu.Unlock()
	for _, g := range left {
		by := map[string][]foundFile{}
		for _, x := range g {
			if d.stopped() {
				break
			}
			var h string
			var err error
			if c != nil && c.cli != nil {
				h, err = remoteSum(c, x.path)
			}
			if h != "" && err == nil {
				d.mu.Lock()
				d.Done += x.size
				d.mu.Unlock()
			} else {
				h, err = d.sum(f, x.path)
			}
			if err != nil {
				bad()
				continue
			}
			by[h] = append(by[h], x)
		}
		if d.stopped() {
			break
		}
		for _, same := range by {
			if len(same) < 2 {
				continue
			}
			sort.Slice(same, func(x, y int) bool {
				if same[x].time != same[y].time {
					return same[x].time < same[y].time
				}
				return same[x].path < same[y].path
			})
			gr := dupeGroup{Size: same[0].size}
			for _, x := range same {
				gr.Files = append(gr.Files, dupeFile{x.path, x.time})
			}
			d.mu.Lock()
			d.Groups = append(d.Groups, gr)
			d.Extra += gr.Size * int64(len(same)-1)
			d.mu.Unlock()
		}
	}
	d.mu.Lock()
	d.State = "done"
	if d.stopped() {
		d.State = "stopped"
	}
	d.mu.Unlock()
}

// tasteAll reads the start and end of every file that has the size of another, several at once
func tasteAll(d *dupeScan, f FS, bySize map[int64][]foundFile) map[string]string {
	out, next := map[string]string{}, make(chan foundFile)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for x := range next {
				if d.stopped() {
					continue
				}
				if t, err := taste(f, x.path, x.size); err == nil {
					mu.Lock()
					out[x.path] = t
					mu.Unlock()
				}
			}
		}()
	}
	for _, l := range bySize {
		if len(l) > 1 {
			for _, x := range l {
				next <- x
			}
		}
	}
	close(next)
	wg.Wait()
	return out
}

// systemFolder is for what belongs to Windows and to programs. They keep the same file in many places on
// purpose, and break without it. Picking such a folder itself still looks in it.
func systemFolder(p string) bool {
	p = strings.ToLower(filepath.Clean(p))
	for _, k := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "LOCALAPPDATA", "APPDATA"} {
		if v := os.Getenv(k); v != "" && p == strings.ToLower(filepath.Clean(v)) {
			return true
		}
	}
	return false
}

func taste(f FS, p string, size int64) (string, error) {
	r, err := f.Open(p)
	if err != nil {
		return "", err
	}
	defer r.Close()
	const n = 64 << 10
	h := sha256.New()
	if _, err := io.CopyN(h, r, min(n, size)); err != nil {
		return "", err
	}
	if at, ok := r.(io.ReaderAt); ok && size > 2*n {
		b := make([]byte, n)
		if _, err := at.ReadAt(b, size-n); err != nil && err != io.EOF {
			return "", err
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (d *dupeScan) sum(f FS, p string) (string, error) {
	r, err := f.Open(p)
	if err != nil {
		return "", err
	}
	defer r.Close()
	h := sha256.New()
	err = pour(h, &counted{r, func(n int64) error {
		d.mu.Lock()
		d.Done += n
		d.mu.Unlock()
		if d.stopped() {
			return errStopped
		}
		return nil
	}})
	return hex.EncodeToString(h.Sum(nil)), err
}

// remoteSum lets the server read its own file, rather than fetching all of it over the network
func remoteSum(c *Conn, p string) (string, error) {
	s, err := c.cli.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	out, err := s.Output("sha256sum -- '" + strings.ReplaceAll(p, "'", `'\''`) + "'")
	if err != nil {
		return "", err
	}
	h := strings.TrimPrefix(string(out), `\`) // that's how it marks a name with odd characters
	if len(h) < 64 {
		return "", errors.New("no sum")
	}
	if _, err := hex.DecodeString(h[:64]); err != nil {
		return "", err
	}
	return h[:64], nil
}

// dupesDelete recycles the picked copies. In every group at least one other copy must still be there,
// unchanged; otherwise that group is left alone.
func (a *App) dupesDelete(id string, paths []string) (any, error) {
	a.mu.Lock()
	d := a.dupes
	a.mu.Unlock()
	if d == nil || d.ID != id {
		return nil, errors.New("That list is out of date. Look again.")
	}
	f, err := a.fs(d.FS)
	if err != nil {
		return nil, err
	}
	pick := map[string]bool{}
	for _, p := range paths {
		pick[p] = true
	}
	d.mu.Lock()
	groups := append([]dupeGroup{}, d.Groups...)
	d.mu.Unlock()
	intact := func(x dupeFile, size int64) bool {
		i, err := f.Lstat(x.Path)
		return err == nil && i.Mode().IsRegular() && i.Size() == size && i.ModTime().Unix() == x.Time
	}
	done, freed, errs, gone := 0, int64(0), []string{}, map[string]bool{}
	for _, g := range groups {
		var out []dupeFile
		stays := false
		for _, x := range g.Files {
			if pick[x.Path] {
				out = append(out, x)
			} else if !stays && intact(x, g.Size) {
				stays = true
			}
		}
		if len(out) == 0 {
			continue
		}
		if !stays {
			errs = append(errs, f.Base(out[0].Path)+": left alone, because no other copy would be left.")
			continue
		}
		for _, x := range out {
			if !intact(x, g.Size) {
				errs = append(errs, f.Base(x.Path)+": left alone, because it changed since.")
			} else if err := f.Trash(x.Path); err != nil {
				errs = append(errs, f.Base(x.Path)+": "+plain(err))
			} else {
				done, freed = done+1, freed+g.Size
				gone[x.Path] = true
			}
		}
	}
	d.mu.Lock()
	var keep []dupeGroup
	d.Extra = 0
	for _, g := range d.Groups {
		var l []dupeFile
		for _, x := range g.Files {
			if !gone[x.Path] {
				l = append(l, x)
			}
		}
		if len(l) > 1 {
			keep = append(keep, dupeGroup{g.Size, l})
			d.Extra += g.Size * int64(len(l)-1)
		}
	}
	d.Groups = keep
	d.mu.Unlock()
	return map[string]any{"done": done, "freed": freed, "errors": errs}, nil
}
