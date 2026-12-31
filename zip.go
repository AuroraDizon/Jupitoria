package main

// Zipping and unzipping, on this PC or on a server, as jobs like the copies.

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type arcAsk struct {
	FS    string   `json:"fs"`
	Paths []string `json:"paths"`
	To    string   `json:"to"`
	Dir   string   `json:"dir"`
	Name  string   `json:"name"`
}

// what's squeezed already: zipping it again only takes time
var packed = map[string]bool{}

func init() {
	for _, e := range strings.Fields("mkv mp4 m4v avi mov wmv webm ts m2ts mp3 m4a m4b aac ogg opus flac wma jpg jpeg png gif webp heic avif zip 7z rar gz bz2 xz zst docx xlsx pptx epub cbz cbr apk jar") {
		packed["."+e] = true
	}
}

// runAs makes a job of work, telling the windows how it goes.
func (a *App) runAs(j *Job, work func()) map[string]string {
	j.id, j.state, j.start, j.lastAt, j.stop = newID(6), "counting", time.Now(), time.Now(), make(chan struct{})
	a.mu.Lock()
	a.jobs = append(a.jobs, j)
	a.mu.Unlock()
	go func() {
		fin := make(chan bool)
		go func() {
			work()
			j.mu.Lock()
			j.end, j.file = time.Now(), ""
			switch {
			case j.stopped:
				j.state = "stopped"
			case len(j.errs) > 0:
				j.state = "failed"
			default:
				j.state = "done"
			}
			j.mu.Unlock()
			helpJob(j)
			close(fin)
		}()
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				a.tell("job", j.view())
			case <-fin:
				a.tell("job", j.view())
				return
			}
		}
	}()
	return map[string]string{"id": j.id}
}

func (j *Job) over() bool {
	select {
	case <-j.stop:
		return true
	default:
		return false
	}
}
func (j *Job) now(state, file string) {
	j.mu.Lock()
	if state != "" {
		j.state = state
	}
	j.file = file
	j.mu.Unlock()
}

// free finds a name that isn't taken yet: "Name", "Name (2)"…
func freeName(f FS, dir, stem, ext string) string {
	n := stem + ext
	for i := 2; ; i++ {
		if _, err := f.Lstat(f.Join(dir, n)); err != nil {
			return n
		}
		n = stem + " (" + strconv.Itoa(i) + ")" + ext
	}
}

func (a *App) zipSides(q *arcAsk) (src, dst FS, dir string, err error) {
	if src, err = a.pickFS(q.FS, true); err != nil {
		return
	}
	if dst, err = a.pickFS(q.To, true); err != nil {
		return
	}
	if len(q.Paths) == 0 {
		err = errors.New("Pick something first.")
		return
	}
	if dir = dst.Clean(q.Dir); dir == drives {
		err = errors.New("Open a drive or folder first.")
	}
	return
}

func (a *App) startZip(q *arcAsk) (any, error) {
	src, dst, dir, err := a.zipSides(q)
	if err != nil {
		return nil, err
	}
	stem := strings.TrimSpace(q.Name)
	if len(stem) > 4 && strings.EqualFold(stem[len(stem)-4:], ".zip") {
		stem = stem[:len(stem)-4]
	}
	if stem == "" || dst.SafeName(stem) != stem {
		return nil, errors.New("That name can't be used.")
	}
	j := &Job{title: stem + ".zip", verb: "zipped", up: q.To != "pc", to: q.To, dir: dir, from: q.FS}
	return a.runAs(j, func() { zipUp(j, src, dst, q.Paths, dir, stem) }), nil
}

type zipItem struct {
	path, name string
	info       fs.FileInfo
}

func zipUp(j *Job, src, dst FS, paths []string, dir, stem string) {
	var items []zipItem
	var walk func(p, name string)
	walk = func(p, name string) {
		if j.over() {
			return
		}
		i, err := src.Lstat(p)
		if err != nil {
			j.fail(name + ": " + plain(err))
			return
		}
		if i.IsDir() {
			items = append(items, zipItem{p, name + "/", i})
			kids, err := src.ReadDir(p)
			if err != nil {
				j.fail(name + ": " + plain(err))
				return
			}
			for _, k := range kids {
				walk(src.Join(p, k.Name()), name+"/"+k.Name())
			}
			return
		}
		if !i.Mode().IsRegular() {
			j.fail(name + ": left out, because it's a link or something special.")
			return
		}
		items = append(items, zipItem{p, name, i})
		j.mu.Lock()
		j.files++
		j.total += i.Size()
		j.mu.Unlock()
	}
	for _, p := range paths {
		walk(p, src.Base(p))
	}
	if j.over() {
		return
	}
	if len(j.view().Errors) > 0 {
		j.fail("No zip was made.") // one with holes in it could be taken for a whole one
		return
	}
	to := dst.Join(dir, freeName(dst, dir, stem, ".zip"))
	j.now("copying", "")
	pr, pw := io.Pipe()
	go func() {
		out := bufio.NewWriterSize(pw, 1<<20)
		err := zipTo(j, src, out, items)
		if err == nil {
			err = out.Flush()
		}
		pw.CloseWithError(err)
	}()
	err := putFile(dst, to, pr, time.Time{})
	pr.CloseWithError(errStopped)
	if err != nil && !j.over() {
		j.fail(plain(err))
	}
}

const zipSmall = 1 << 20 // files up to this size are read and squeezed ahead, many at once

type zipReady struct {
	data []byte // squeezed, or as it was when that's not smaller
	kind uint16
	crc  uint32
	size int64
	err  error
}

// zipAhead reads one small file and squeezes it in memory
func zipAhead(j *Job, src FS, it zipItem) (z zipReady) {
	r, err := src.Open(it.path)
	if err != nil {
		return zipReady{err: err}
	}
	defer r.Close()
	b, err := io.ReadAll(&counted{r, j.add})
	if err != nil {
		return zipReady{err: err}
	}
	z = zipReady{data: b, kind: zip.Store, crc: crc32.ChecksumIEEE(b), size: int64(len(b))}
	if len(b) > 0 && !packed[strings.ToLower(filepath.Ext(it.name))] {
		q := squeeze(b, nil, true)
		if q.err != nil {
			return zipReady{err: q.err}
		}
		if q.buf.Len() < len(b) {
			z.data, z.kind = q.buf.Bytes(), zip.Deflate
		}
	}
	return z
}

func zipTo(j *Job, src FS, out io.Writer, items []zipItem) error {
	z := zip.NewWriter(out)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return newSqueezer(w), nil })
	small := func(it zipItem) bool { return !it.info.IsDir() && it.info.Size() <= zipSmall }
	// the small ones are got ready ahead of their turn, never more than a few dozen at a time
	ready := make([]chan zipReady, len(items))
	for i := range ready {
		ready[i] = make(chan zipReady, 1)
	}
	room, quit := make(chan struct{}, cores*3), make(chan struct{})
	defer close(quit)
	go func() {
		for i, it := range items {
			if !small(it) {
				continue
			}
			select {
			case room <- struct{}{}:
			case <-quit:
				return
			}
			go func() { ready[i] <- zipAhead(j, src, it) }()
		}
	}()
	for i, it := range items {
		if j.over() {
			return errStopped
		}
		h := &zip.FileHeader{Name: it.name, Modified: it.info.ModTime(), Method: zip.Deflate}
		if it.info.IsDir() {
			h.Method = zip.Store
			if _, err := z.CreateHeader(h); err != nil {
				return err
			}
			continue
		}
		j.now("", src.Base(it.path))
		if small(it) {
			d := <-ready[i]
			<-room
			if d.err != nil {
				return d.err
			}
			h.Method, h.CRC32, h.UncompressedSize64, h.CompressedSize64 = d.kind, d.crc, uint64(d.size), uint64(len(d.data))
			zipTime(h)
			w, err := z.CreateRaw(h)
			if err == nil {
				_, err = w.Write(d.data)
			}
			if err != nil {
				return err
			}
		} else {
			if packed[strings.ToLower(filepath.Ext(it.name))] {
				h.Method = zip.Store
			}
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			r, err := src.Open(it.path)
			if err != nil {
				return err
			}
			err = pour(w, &counted{r, j.add})
			r.Close()
			if err != nil {
				return err
			}
		}
		j.mu.Lock()
		j.filesOK++
		j.mu.Unlock()
	}
	return z.Close()
}

// zipTime writes down when a file was changed and that its name is UTF-8, which CreateRaw leaves to us
func zipTime(h *zip.FileHeader) {
	t := h.Modified
	y := min(max(t.Year(), 1980), 2107)
	h.ModifiedDate = uint16(t.Day() + int(t.Month())<<5 + (y-1980)<<9)
	h.ModifiedTime = uint16(t.Second()/2 + t.Minute()<<5 + t.Hour()<<11)
	u := uint32(t.Unix())
	h.Extra = append(h.Extra, 0x55, 0x54, 5, 0, 1, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	h.CreatorVersion, h.ReaderVersion = 3<<8|20, 20
	h.Flags |= 0x800
}

// arcKind says which way an archive can be opened, "" when it isn't one
func arcKind(name string) string {
	n := strings.ToLower(name)
	if strings.HasSuffix(n, ".zip") || strings.HasSuffix(n, ".cbz") {
		return "zip"
	}
	for _, e := range []string{".7z", ".rar", ".cbr", ".tar", ".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar.xz", ".txz", ".tar.zst", ".iso", ".cab"} {
		if strings.HasSuffix(n, e) {
			return "tar"
		}
	}
	return ""
}

func arcStem(name string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if strings.HasSuffix(strings.ToLower(stem), ".tar") {
		stem = stem[:len(stem)-4]
	}
	return stem
}

func (a *App) startUnzip(q *arcAsk) (any, error) {
	src, dst, dir, err := a.zipSides(q)
	if err != nil {
		return nil, err
	}
	for _, p := range q.Paths {
		n := src.Base(p)
		switch arcKind(n) {
		case "":
			return nil, errors.New("“" + n + "” isn't an archive Jupitoria can unpack.")
		case "tar":
			if inPhone() {
				return nil, errors.New("On a phone, Jupitoria can only unpack .zip files.")
			}
			if q.FS != "pc" || q.To != "pc" {
				return nil, errors.New("On a server, Jupitoria can only unpack .zip files. Copy “" + n + "” to this PC first.")
			}
		}
	}
	title := src.Base(q.Paths[0])
	if n := len(q.Paths) - 1; n > 0 {
		title += " and " + strconv.Itoa(n) + " more"
	}
	j := &Job{title: title, verb: "unpacked", up: q.To != "pc", to: q.To, dir: dir, from: q.FS}
	return a.runAs(j, func() {
		for _, p := range q.Paths {
			if j.over() {
				return
			}
			n := src.Base(p)
			var err error
			if arcKind(n) == "zip" {
				err = unzip(j, src, dst, p, dir)
			} else {
				err = untar(j, p, dir)
			}
			if err != nil && !j.over() {
				j.fail(n + ": " + plain(err))
			}
		}
	}), nil
}

func unzip(j *Job, src, dst FS, p, dir string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-j.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	in, done, err := openAt(ctx, src, p)
	if err != nil {
		return err
	}
	defer done()
	z, err := zip.NewReader(in, in.size)
	if err != nil {
		return errors.New("it's damaged, or not really a zip.")
	}
	tops := map[string]bool{} // when everything is in one folder already, it doesn't get another around it
	loose := false
	for _, e := range z.File {
		if e.Flags&1 != 0 {
			return errors.New("it has a password, which Jupitoria can't open yet.")
		}
		n := strings.ReplaceAll(e.Name, `\`, "/")
		top, _, inside := strings.Cut(n, "/")
		tops[top] = true
		loose = loose || !inside || top == "" || top == "." || top == ".."
		if !e.FileInfo().IsDir() {
			j.mu.Lock()
			j.files++
			j.total += int64(e.UncompressedSize64)
			j.mu.Unlock()
		}
	}
	stem, strip := dst.SafeName(arcStem(src.Base(p))), false
	if len(tops) == 1 && !loose {
		for t := range tops {
			stem, strip = dst.SafeName(name8(t)), true
		}
	}
	root := dst.Join(dir, freeName(dst, dir, stem, ""))
	if err := dst.Mkdir(root); err != nil {
		return err
	}
	j.now("copying", "")
	made := map[string]bool{root: true}
	mk := func(parts []string) (string, error) {
		d := root
		for _, x := range parts {
			d = dst.Join(d, x)
			if made[d] {
				continue
			}
			if i, err := dst.Stat(d); err != nil || !i.IsDir() {
				if err := dst.Mkdir(d); err != nil {
					return "", err
				}
			}
			made[d] = true
		}
		return d, nil
	}
	used := map[string]bool{}
	for _, e := range z.File {
		if j.over() {
			return errStopped
		}
		var parts []string
		for _, x := range strings.Split(strings.ReplaceAll(name8(e.Name), `\`, "/"), "/") {
			if x != "" && x != "." { // ".." becomes a harmless name, so nothing can end up outside
				parts = append(parts, dst.SafeName(x))
			}
		}
		if strip && len(parts) > 0 {
			parts = parts[1:]
		}
		if len(parts) == 0 {
			continue
		}
		if e.FileInfo().IsDir() {
			if _, err := mk(parts); err != nil {
				return err
			}
			continue
		}
		if !e.Mode().IsRegular() {
			j.fail(e.Name + ": left out, because it's a link.")
			continue
		}
		d, err := mk(parts[:len(parts)-1])
		if err != nil {
			return err
		}
		n := parts[len(parts)-1]
		if k := strings.ToLower(dst.Join(d, n)); used[k] {
			ext := filepath.Ext(n)
			n = freeName(dst, d, strings.TrimSuffix(n, ext), ext)
		} else {
			used[k] = true
		}
		j.now("", n)
		r, err := e.Open()
		if err != nil {
			j.fail(e.Name + ": it's squeezed in a way Jupitoria doesn't know.")
			continue
		}
		err = putFile(dst, dst.Join(d, n), &counted{r, j.add}, e.Modified)
		r.Close()
		if err != nil {
			if errors.Is(err, zip.ErrChecksum) {
				err = errors.New("it's damaged in the zip.")
			}
			if j.over() {
				return errStopped
			}
			j.fail(e.Name + ": " + plain(err))
			continue
		}
		j.mu.Lock()
		j.filesOK++
		j.mu.Unlock()
	}
	return nil
}

// name8 makes readable text of names from old zips, which don't say how their letters were written
func name8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

// untar has Windows' own tar unpack what isn't a zip (.7z, .rar, .tar.gz…). It never writes outside the folder.
func untar(j *Job, p, dir string) error {
	bin := "tar"
	if runtime.GOOS == "windows" {
		bin = filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	}
	if _, err := exec.LookPath(bin); err != nil {
		return errors.New("this version of Windows can't unpack that kind.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-j.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	f := pcFS{}
	root := f.Join(dir, freeName(f, dir, f.SafeName(arcStem(f.Base(p))), ""))
	if err := f.Mkdir(root); err != nil {
		return err
	}
	j.now("copying", f.Base(p))
	out, err := tiedOutput(quiet(exec.CommandContext(ctx, bin, "-x", "-f", p, "-C", root)))
	if err != nil {
		os.Remove(root) // only goes when nothing came out
		if j.over() {
			return errStopped
		}
		if t := strings.ToLower(string(out)); strings.Contains(t, "passphrase") || strings.Contains(t, "encrypted") {
			return errors.New("it has a password, which Jupitoria can't open yet.")
		}
		return errors.New("it's damaged, or a kind Windows can't unpack.")
	}
	j.mu.Lock()
	j.files++
	j.filesOK++
	j.mu.Unlock()
	return nil
}
