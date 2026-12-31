package main

// Converting videos, music and pictures with ffmpeg, to save space or to play elsewhere. One at a time.
// The new copy is made under a hidden name, checked, and only then shown beside the original, which is
// never touched until the person says so.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type convItem struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	FS       string  `json:"fs"`
	Dir      string  `json:"dir"`
	Kind     string  `json:"kind"`   // video, audio, image
	Format   string  `json:"format"` // see convFormats
	Quality  string  `json:"quality"`
	After    string  `json:"after"` // ask, keep or replace: what becomes of the original
	State    string  `json:"state"` // queued, looking, working, checking, sending, ready, done, skipped, failed, stopped
	Why      string  `json:"why,omitempty"`
	Codec    string  `json:"codec,omitempty"`
	Height   int     `json:"height,omitempty"`
	Size     int64   `json:"size"`
	Est      int64   `json:"est,omitempty"`
	NewSize  int64   `json:"newSize,omitempty"`
	NewName  string  `json:"newName,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Progress float64 `json:"progress"`
	Speed    string  `json:"speed,omitempty"`
	By       string  `json:"by,omitempty"`
	Left     int64   `json:"left,omitempty"`
	Anyway   bool    `json:"anyway,omitempty"` // skipped, but it can be done if the person wants
	force    bool
	began    time.Time
	stamp    int64 // the original's date, to know it again
	newStamp int64
	fs       FS
	deciding bool
}

type convEngine struct {
	app   *App
	mu    sync.Mutex
	items []*convItem
	busy  bool
	stop  context.CancelFunc
	cur   string
	saved int64
	tmp   string // where work for servers is made
	dir   string // Jupitoria's own folder, for ffmpeg

	encTest sync.Mutex
	encs    map[string]string
	encsAt  time.Time
	encWhy  string
	gpu     string
}

var conv = &convEngine{}

var convKinds = map[string]string{}

func init() {
	for k, l := range map[string]string{
		"video": "mkv mp4 m4v avi mov wmv webm ts m2ts mts mpg mpeg vob flv divx rmvb 3gp ogv",
		"audio": "mp3 m4a m4b aac flac ogg opus wav wma alac aif aiff ape",
		"image": "jpg jpeg png webp bmp gif tif tiff heic heif avif",
	} {
		for _, e := range strings.Fields(l) {
			convKinds["."+e] = k
		}
	}
}

// which formats each kind can become
var convFormats = map[string]map[string]bool{
	"video": {"hevc": true, "av1": true, "h264": true, "mp4": true, "mp3": true},
	"audio": {"mp3": true, "m4a": true, "opus": true, "flac": true, "wav": true},
	"image": {"jpg": true, "png": true, "webp": true},
}

type convAsk struct {
	FS      string   `json:"fs"`
	Dir     string   `json:"dir"`
	Names   []string `json:"names"`
	Format  string   `json:"format"`
	Quality string   `json:"quality"`
	After   string   `json:"after"`
}

// ---------------------------------------------------------------- what this computer can do

// encoders that really work here: a tiny test picture through each
func (e *convEngine) encoders() map[string]string {
	e.encTest.Lock()
	defer e.encTest.Unlock()
	e.mu.Lock()
	onCard := e.encs["hevc"] != "" && e.encs["hevc"] != "libx265"
	keep := 10 * time.Minute
	if e.encWhy != "" && !onCard {
		keep = 2 * time.Minute // the card may only have been busy
	}
	if e.encs != nil && (e.busy && onCard || time.Since(e.encsAt) < keep) {
		m := e.encs
		e.mu.Unlock()
		return m
	}
	e.mu.Unlock()
	m, why := map[string]string{}, ""
	if !ffmpegOK() {
		return m
	}
	try := func(enc string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		said, err := tiedOutput(quiet(exec.CommandContext(ctx, toolPath("ffmpeg"), "-hide_banner", "-loglevel", "error", "-nostdin",
			"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-frames:v", "10", "-c:v", enc, "-f", "null", "-")))
		return string(said), err
	}
	gpu := gpuName()
	for _, f := range []string{"hevc", "h264", "av1"} {
		for _, enc := range encOrder[f] {
			said, err := try(enc)
			if err != nil && enc == "hevc_nvenc" && !strings.Contains(strings.ToLower(said), "driver") && gpu != "" {
				time.Sleep(2 * time.Second)
				said, err = try(enc)
			}
			if err == nil {
				m[f] = enc
				break
			}
			if enc == "hevc_nvenc" {
				if why = strings.TrimSpace(said); why == "" {
					why = err.Error()
				}
			}
		}
	}
	e.mu.Lock()
	e.encs, e.encsAt, e.encWhy, e.gpu = m, time.Now(), why, gpu
	e.mu.Unlock()
	return m
}

// can tells the window what's possible here, before it asks for anything
func (e *convEngine) can() map[string]any {
	out := map[string]any{"ffmpeg": ffmpegOK()}
	ffGet.Lock()
	out["getting"], out["got"], out["of"], out["getError"] = ffGet.busy, ffGet.done, ffGet.total, ffGet.err
	ffGet.Unlock()
	if !ffmpegOK() {
		return out
	}
	labels := map[string]string{}
	for f, enc := range e.encoders() {
		labels[f] = encLabel(enc)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if strings.HasPrefix(labels["hevc"], "NVIDIA") && e.gpu != "" {
		for f, l := range labels {
			if strings.HasPrefix(l, "NVIDIA") {
				labels[f] = e.gpu
			}
		}
	} else if e.gpu != "" {
		out["gpu"], out["gpuWhy"] = e.gpu, "ffmpeg couldn't start it"
		if strings.Contains(strings.ToLower(e.encWhy), "driver") {
			out["gpuWhy"] = "its driver is too old for this ffmpeg"
		}
	}
	out["by"] = labels
	return out
}

// ---------------------------------------------------------------- the list

func (e *convEngine) set(f func()) { e.mu.Lock(); f(); e.mu.Unlock() }

func (e *convEngine) view() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	list := make([]convItem, len(e.items))
	var left, waiting, rate float64
	for i, it := range e.items {
		it.Left = 0
		if it.State == "working" && it.Duration > 0 {
			if el := time.Since(it.began).Seconds(); el >= 20 && it.Progress >= .02 {
				it.Left = int64(el * (1 - it.Progress) / it.Progress)
				left, rate = float64(it.Left), it.Progress*it.Duration/el
			}
		}
		list[i] = *it
	}
	out := map[string]any{"items": list, "busy": e.busy, "saved": e.saved}
	for _, it := range e.items {
		if it.State == "queued" && it.Kind == "video" {
			waiting += it.Duration
		}
	}
	if rate > 0 && waiting > 0 {
		out["left"] = int64(left + waiting/rate)
	}
	return out
}

func (e *convEngine) tell() {
	if e.app != nil {
		e.app.tell("conv", e.view())
	}
}

func (e *convEngine) working() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.busy }

func (e *convEngine) find(id string) *convItem {
	for _, it := range e.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func (e *convEngine) drop(it *convItem) {
	keep := make([]*convItem, 0, len(e.items))
	for _, x := range e.items {
		if x != it {
			keep = append(keep, x)
		}
	}
	e.items = keep
}

func (a *App) convert(q *convAsk) (any, error) {
	if !ffmpegOK() {
		return nil, errors.New("Converting needs ffmpeg first.")
	}
	f, err := a.pickFS(q.FS, true)
	if err != nil {
		return nil, err
	}
	dir := f.Clean(q.Dir)
	var add []*convItem
	for _, n := range q.Names {
		kind := convKinds[strings.ToLower(filepath.Ext(n))]
		if !convFormats[kind][q.Format] {
			continue
		}
		i, err := f.Stat(f.Join(dir, n))
		if err != nil || i.IsDir() {
			return nil, errors.New("“" + n + "” isn't there any more.")
		}
		add = append(add, &convItem{ID: newID(6), Name: n, FS: q.FS, Dir: dir, Kind: kind, Format: q.Format, Quality: q.Quality, After: q.After, State: "queued", Size: i.Size(), stamp: i.ModTime().Unix(), fs: f})
	}
	if len(add) == 0 {
		return nil, errors.New("None of those can become that.")
	}
	conv.mu.Lock()
	for _, it := range add {
		for _, x := range conv.items { // the same one twice would only get in its own way
			if x.FS == it.FS && x.Dir == it.Dir && x.Name == it.Name && x.Format == it.Format && (x.State == "queued" || x.State == "looking" || x.State == "working") {
				it.State = ""
			}
		}
		if it.State != "" {
			conv.items = append(conv.items, it)
		}
	}
	conv.mu.Unlock()
	conv.kick()
	return map[string]bool{"ok": true}, nil
}

func (e *convEngine) kick() {
	e.mu.Lock()
	if e.busy {
		e.mu.Unlock()
		e.tell()
		return
	}
	e.busy = true
	e.mu.Unlock()
	go func() {
		over := make(chan bool)
		go func() {
			tick := time.NewTicker(700 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-tick.C:
					e.tell()
				case <-over:
					e.tell()
					return
				}
			}
		}()
		for {
			e.mu.Lock()
			var next *convItem
			for _, it := range e.items {
				if it.State == "queued" {
					next = it
					break
				}
			}
			if next == nil {
				e.busy, e.stop, e.cur = false, nil, ""
				e.mu.Unlock()
				close(over)
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			e.stop, e.cur = cancel, next.ID
			e.mu.Unlock()
			e.one(ctx, next)
			cancel()
		}
	}()
}

// halt stops the one being made (what there is of it is thrown away) and the ones waiting.
func (e *convEngine) halt() {
	e.mu.Lock()
	for _, it := range e.items {
		if it.State == "queued" {
			it.State, it.Why = "stopped", "not started"
		}
	}
	if e.stop != nil {
		e.stop()
	}
	e.mu.Unlock()
}

// ---------------------------------------------------------------- looking inside

type probe struct {
	Duration      float64
	Video, PixFmt string
	Transfer      string
	Width, Height int
	Audios, Subs  int
	AudioBits     float64
	AudioCodecs   []string
	SubCodecs     []string
	Cover         bool
}

func probeAny(ctx context.Context, in []string) (*probe, error) {
	args := append([]string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams"}, in...)
	out, err := quiet(exec.CommandContext(ctx, toolPath("ffprobe"), args...)).Output()
	bad := errors.New("it couldn't be read; it may be damaged")
	if err != nil {
		return nil, bad
	}
	var j struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Type     string            `json:"codec_type"`
			Codec    string            `json:"codec_name"`
			PixFmt   string            `json:"pix_fmt"`
			Transfer string            `json:"color_transfer"`
			Width    int               `json:"width"`
			Height   int               `json:"height"`
			BitRate  string            `json:"bit_rate"`
			Tags     map[string]string `json:"tags"`
			Disp     map[string]int    `json:"disposition"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &j) != nil {
		return nil, bad
	}
	p := &probe{}
	p.Duration, _ = strconv.ParseFloat(j.Format.Duration, 64)
	for _, s := range j.Streams {
		switch s.Type {
		case "video":
			if s.Disp["attached_pic"] == 1 {
				p.Cover = true
			} else if p.Video == "" {
				p.Video, p.PixFmt, p.Transfer, p.Width, p.Height = s.Codec, s.PixFmt, s.Transfer, s.Width, s.Height
			}
		case "audio":
			p.Audios++
			p.AudioCodecs = append(p.AudioCodecs, s.Codec)
			br, _ := strconv.ParseFloat(s.BitRate, 64)
			for k, v := range s.Tags {
				if br == 0 && strings.HasPrefix(strings.ToUpper(k), "BPS") {
					br, _ = strconv.ParseFloat(v, 64)
				}
			}
			if br == 0 {
				br = 384000
			}
			p.AudioBits += br
		case "subtitle":
			p.Subs++
			p.SubCodecs = append(p.SubCodecs, s.Codec)
		}
	}
	return p, nil
}

func (p *probe) tenBit() bool {
	return strings.Contains(p.PixFmt, "10") || strings.Contains(p.PixFmt, "12")
}
func (p *probe) hdr() bool { return p.Transfer == "smpte2084" || p.Transfer == "arib-std-b67" }

func codecName(c string) string {
	if n := map[string]string{"hevc": "H.265", "h264": "H.264", "av1": "AV1", "mpeg4": "MPEG-4 (DivX/Xvid)", "mpeg2video": "MPEG-2", "vp9": "VP9"}[c]; n != "" {
		return n
	}
	return strings.ToUpper(c)
}

// ---------------------------------------------------------------- the recipe for each format

var textSubs = map[string]bool{"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true}

// recipe gives ffmpeg's arguments between the input and the output, the new ending, and how many sound
// and subtitle tracks the result should have.
func recipe(it *convItem, p *probe, enc string) (args []string, ext string, audios, subs int) {
	lvl := map[string]int{"smaller": 0, "best": 2}
	q, ok := lvl[it.Quality]
	if !ok {
		q = 1
	}
	pick := func(v ...string) string { return v[q] }
	old := strings.ToLower(filepath.Ext(it.Name))
	switch {
	case it.Kind == "image":
		switch it.Format {
		case "jpg":
			return []string{"-map", "0:v:0", "-frames:v", "1", "-c:v", "mjpeg", "-q:v", pick("6", "3", "2"), "-pix_fmt", pick("yuvj420p", "yuvj420p", "yuvj444p")}, ".jpg", 0, 0
		case "webp":
			return []string{"-map", "0:v:0", "-frames:v", "1", "-c:v", "libwebp", "-quality", pick("70", "84", "95")}, ".webp", 0, 0
		}
		return []string{"-map", "0:v:0", "-frames:v", "1", "-c:v", "png"}, ".png", 0, 0
	case it.Kind == "audio" || it.Format == "mp3":
		args = []string{"-map", "0:a:0", "-map_metadata", "0", "-map_chapters", "0"}
		if p.Cover && it.Kind == "audio" && (it.Format == "mp3" || it.Format == "m4a" || it.Format == "flac") {
			args = append(args, "-map", "0:v:0", "-c:v", "copy", "-disposition:v:0", "attached_pic")
		} else {
			args = append(args, "-vn")
		}
		switch it.Format {
		case "mp3":
			return append(args, "-c:a", "libmp3lame", "-q:a", pick("5", "2", "0"), "-id3v2_version", "3"), ".mp3", 1, 0
		case "m4a":
			return append(args, "-c:a", "aac", "-b:a", pick("128k", "192k", "256k"), "-movflags", "+faststart"), ".m4a", 1, 0
		case "opus":
			return append(args, "-c:a", "libopus", "-b:a", pick("96k", "128k", "192k")), ".opus", 1, 0
		case "flac":
			return append(args, "-c:a", "flac"), ".flac", 1, 0
		}
		return append(args, "-c:a", "pcm_s16le"), ".wav", 1, 0
	}
	args = []string{"-map", "0:V:0", "-map", "0:a?", "-map_metadata", "0", "-map_chapters", "0", "-c", "copy"}
	audios = p.Audios
	if it.Format == "mp4" || it.Format == "h264" { // made to play everywhere: an MP4 with sound every device knows
		for i, c := range p.AudioCodecs {
			if c != "aac" && c != "mp3" && c != "ac3" && c != "eac3" {
				args = append(args, "-c:a:"+strconv.Itoa(i), "aac", "-b:a:"+strconv.Itoa(i), "256k")
			}
		}
		for i, c := range p.SubCodecs {
			if textSubs[c] {
				args = append(args, "-map", "0:s:"+strconv.Itoa(i))
				subs++
			}
		}
		if subs > 0 {
			args = append(args, "-c:s", "mov_text")
		}
		if it.Format == "h264" || enc != "" {
			args = append(args, encArgs(enc, it.Quality, false)...)
		} else if p.Video == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
		return append(args, "-movflags", "+faststart"), ".mp4", audios, subs
	}
	ext, subs = ".mkv", p.Subs
	args = append(args, "-map", "0:s?")
	if old == ".mp4" || old == ".m4v" || old == ".mov" {
		ext = ".mp4"
		if it.Format == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
		args = append(args, "-movflags", "+faststart")
	} else {
		args = append(args, "-map", "0:t?")
		for i, c := range p.SubCodecs {
			if c == "mov_text" {
				args = append(args, "-c:s:"+strconv.Itoa(i), "srt")
			}
		}
	}
	return append(args, encArgs(enc, it.Quality, p.tenBit())...), ext, audios, subs
}

// newName: the new ending is enough when it changes; else the name says what was done
func newName(name, ext, format string, i int) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	tag := ""
	if strings.EqualFold(filepath.Ext(name), ext) {
		tag = map[string]string{"hevc": "smaller", "av1": "smaller", "h264": "H.264"}[format]
		if tag == "" {
			tag = "converted"
		}
	}
	if i > 1 {
		tag = strings.TrimSpace(tag + " " + strconv.Itoa(i))
	}
	if tag != "" {
		stem += " (" + tag + ")"
	}
	return stem + ext
}

var unfinished = regexp.MustCompile(`^\.jup-new-[0-9a-f]{8}\.[a-z0-9]{2,5}$`)

// clearUnfinished removes hidden half-made copies a crash left in this folder a day or more ago
func clearUnfinished(dir string, age time.Duration) {
	es, _ := os.ReadDir(dir)
	for _, x := range es {
		if !x.Type().IsRegular() || !unfinished.MatchString(x.Name()) {
			continue
		}
		if st, err := x.Info(); err == nil && time.Since(st.ModTime()) >= age {
			os.Remove(filepath.Join(dir, x.Name()))
		}
	}
}

// ---------------------------------------------------------------- one item, from start to finish

func (e *convEngine) one(ctx context.Context, it *convItem) {
	end := func(state, why string) {
		if ctx.Err() != nil {
			state, why = "stopped", "stopped; the original wasn't touched"
		} else if state == "failed" {
			why += "; the original wasn't touched"
		}
		e.set(func() { it.State, it.Why, it.Progress, it.Speed = state, why, 0, "" })
		if state == "failed" {
			helpNote("Convert "+it.Name, why)
		}
	}
	fail := func(why string) { end("failed", strings.TrimSuffix(why, ".")) }
	e.set(func() { it.State, it.Why, it.Progress, it.Speed, it.Anyway = "looking", "", 0, "", false })
	_, pc := it.fs.(pcFS)
	in := []string{"-i", it.fs.Join(it.Dir, it.Name)}
	var src *feedSource
	letGo := func() {}
	if !pc {
		addr, s, done, err := feed(ctx, it.fs, it.fs.Join(it.Dir, it.Name))
		if err != nil {
			fail(plain(err))
			return
		}
		defer done()
		in, src, letGo = []string{"-i", addr}, s, done
	}
	lost := func() bool {
		if err := src.broke(); err != nil {
			fail("it couldn't be read to its end. " + plain(err))
			return true
		}
		return false
	}
	p, err := probeAny(ctx, in)
	if err != nil {
		if !lost() {
			fail(err.Error())
		}
		return
	}
	e.set(func() { it.Codec, it.Height, it.Duration = p.Video, p.Height, p.Duration })
	switch {
	case it.Kind != "audio" && p.Video == "":
		fail("there's no picture in it")
		return
	case it.Kind != "image" && (it.Kind == "audio" || it.Format == "mp3") && p.Audios == 0:
		fail("there's no sound in it")
		return
	}
	enc, by := "", ""
	saving := it.Kind == "video" && (it.Format == "hevc" || it.Format == "av1")
	if it.Kind == "video" {
		need := it.Format
		if need == "mp4" {
			need = ""
			if p.Video != "h264" && p.Video != "hevc" && p.Video != "av1" && p.Video != "mpeg4" && p.Video != "vp9" {
				need = "h264" // that kind of picture doesn't go into an MP4 as it is
			}
		}
		if need == "hevc" || need == "av1" || need == "h264" {
			if enc = e.encoders()[need]; enc == "" {
				fail("this ffmpeg can't make " + codecName(need))
				return
			}
			by = encLabel(enc)
		}
		if saving && p.hdr() {
			end("skipped", "HDR video: left alone so its colors stay right")
			return
		}
	}
	if saving && !it.force {
		if p.Video == "av1" || p.Video == "hevc" || p.Video == "vp9" && it.Format == "hevc" {
			e.set(func() { it.Anyway = true })
			end("skipped", "already in an efficient format ("+codecName(p.Video)+"); it wouldn't get much smaller")
			return
		}
		if est := e.estimate(ctx, in, it, p, enc); est > 0 {
			e.set(func() { it.Est = est })
			if est > it.Size*85/100 {
				e.set(func() { it.Anyway = true })
				end("skipped", fmt.Sprintf("it would only get about %d%% smaller", max(0, 100-est*100/max(it.Size, 1))))
				return
			}
		}
		if ctx.Err() != nil {
			end("stopped", "")
			return
		}
	}
	args, ext, audios, subs := recipe(it, p, enc)
	outDir := it.Dir
	if !pc {
		outDir = e.tmp
		if err := os.MkdirAll(outDir, 0o700); err != nil {
			fail(plain(err))
			return
		}
		clearUnfinished(outDir, 0)
	} else {
		clearUnfinished(outDir, 24*time.Hour)
	}
	if it.Kind == "video" && it.Format != "mp3" {
		if free := diskFree(outDir); free > 0 && free < uint64(it.Size) {
			fail("there isn't enough free space for the new copy")
			return
		}
	}
	out := filepath.Join(outDir, ".jup-new-"+newID(4)+ext)
	defer os.Remove(out)
	e.set(func() { it.State, it.began, it.By = "working", time.Now(), by })
	said, err := e.ffmpeg(ctx, it, p, enc, in, args, out)
	if err != nil && ctx.Err() == nil && p.Cover && it.Kind == "audio" { // some covers don't fit in the new kind: go without
		q := *p
		q.Cover = false
		args, _, _, _ = recipe(it, &q, enc)
		said, err = e.ffmpeg(ctx, it, p, enc, in, args, out)
	}
	if lost() {
		return
	}
	if err != nil {
		if i := strings.LastIndex(said, "\n"); i > 0 {
			said = said[i+1:]
		}
		if r := []rune(said); len(r) > 200 {
			said = string(r[:200])
		}
		fail("ffmpeg stopped with an error: " + said)
		return
	}
	e.set(func() { it.State, it.Progress, it.Speed = "checking", 0, "" })
	if why := check(ctx, it, p, out, enc, audios, subs); why != "" {
		fail(why)
		return
	}
	st, err := os.Stat(out)
	if err != nil {
		fail("the new copy went missing")
		return
	}
	if saving && !it.force && st.Size() > it.Size*9/10 {
		e.set(func() { it.Anyway = true })
		end("skipped", fmt.Sprintf("it only got %d%% smaller, so the new copy was thrown away", max(0, 100-st.Size()*100/max(it.Size, 1))))
		return
	}
	letGo() // a Windows server won't delete a file that's still being read
	name, err := e.place(ctx, it, out, ext, st.Size())
	if err != nil {
		fail(plain(err))
		return
	}
	stamp := int64(0)
	if i, err := it.fs.Stat(it.fs.Join(it.Dir, name)); err == nil {
		stamp = i.ModTime().Unix()
	}
	e.set(func() {
		it.State, it.NewSize, it.NewName, it.Progress, it.Why, it.newStamp = "ready", st.Size(), name, 1, "", stamp
	})
	switch it.After {
	case "replace":
		if err := e.decide(it.ID, "use"); err != nil {
			e.set(func() { it.Why = strings.TrimSuffix(err.Error(), ".") })
		}
	case "keep":
		e.decide(it.ID, "keep")
	}
	if e.app != nil {
		e.app.tell("refresh", map[string]string{"fs": it.FS, "dir": it.Dir})
	}
}

// estimate: three short pieces (beginning, middle, end) give a fair idea of the new size; 0 when it can't tell
func (e *convEngine) estimate(ctx context.Context, in []string, it *convItem, p *probe, enc string) int64 {
	if p.Duration < 30 {
		return 0
	}
	var got, secs float64
	for _, at := range []float64{.2, .5, .8} {
		n := math.Min(8, p.Duration/4)
		f, err := os.CreateTemp("", "jup-est-*.mkv")
		if err != nil {
			return 0
		}
		f.Close()
		args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-ss", fmt.Sprintf("%.1f", p.Duration*at)}, in...)
		args = append(args, "-t", fmt.Sprintf("%.1f", n), "-map", "0:V:0", "-an", "-sn")
		args = append(append(args, encArgs(enc, it.Quality, p.tenBit())...), f.Name())
		_, err = tiedOutput(quiet(exec.CommandContext(ctx, toolPath("ffmpeg"), args...)))
		st, _ := os.Stat(f.Name())
		os.Remove(f.Name())
		if err != nil || st == nil {
			return 0
		}
		got += float64(st.Size())
		secs += n
	}
	return int64(got/secs*p.Duration + math.Min(p.AudioBits/8*p.Duration, float64(it.Size)*.9))
}

type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	if len(t.b) < 4000 {
		t.b = append(t.b, p[:min(len(p), 4000-len(t.b))]...)
	}
	return len(p), nil
}

func (e *convEngine) ffmpeg(ctx context.Context, it *convItem, p *probe, enc string, in, recipe []string, out string) (string, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-progress", "pipe:1", "-nostats"}
	if strings.HasSuffix(enc, "_nvenc") || strings.HasSuffix(enc, "_qsv") {
		args = append(args, "-hwaccel", "auto")
	}
	args = append(append(append(args, in...), recipe...), "-max_muxing_queue_size", "4096", out)
	cmd := quiet(exec.CommandContext(ctx, toolPath("ffmpeg"), args...))
	stdout, _ := cmd.StdoutPipe()
	said := &tail{}
	cmd.Stderr = said
	if err := cmd.Start(); err != nil {
		return "it didn't start", err
	}
	tie(cmd.Process)
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "out_time_us":
			if us, err := strconv.ParseFloat(v, 64); err == nil && p.Duration > 0 {
				e.set(func() { it.Progress = max(0, min(1, us/1e6/p.Duration)) })
			}
		case "speed":
			e.set(func() { it.Speed = strings.TrimSpace(strings.TrimSuffix(v, "x")) })
		}
	}
	err := cmd.Wait()
	return strings.TrimSpace(string(said.b)), err
}

// check: the new copy has everything it should, and plays to its end. It gives what's wrong, or "".
func check(ctx context.Context, it *convItem, p *probe, out, enc string, audios, subs int) string {
	np, err := probeAny(ctx, []string{"-i", out})
	if err != nil {
		return "the new copy couldn't be read"
	}
	if it.Kind == "image" {
		if np.Width*np.Height != p.Width*p.Height || np.Width == 0 {
			return "the new copy isn't the same size as the picture"
		}
		return ""
	}
	if math.Abs(np.Duration-p.Duration) > math.Max(2, p.Duration*.005) {
		return fmt.Sprintf("the new copy is %s long instead of %s", clock(np.Duration), clock(p.Duration))
	}
	if np.Audios != audios || np.Subs != subs {
		return fmt.Sprintf("the new copy has %d sound and %d subtitle tracks instead of %d and %d", np.Audios, np.Subs, audios, subs)
	}
	args := []string{"-hide_banner", "-v", "error", "-xerror", "-nostdin"}
	what := "0:a:0"
	if it.Kind == "video" && it.Format != "mp3" {
		if enc == "" {
			return "" // the picture was only put in another box
		}
		what = "0:V:0"
		if strings.HasSuffix(enc, "_nvenc") || strings.HasSuffix(enc, "_qsv") {
			args = append(args, "-hwaccel", "auto")
		}
	}
	if _, err := tiedOutput(quiet(exec.CommandContext(ctx, toolPath("ffmpeg"), append(args, "-i", out, "-map", what, "-f", "null", "-")...))); err != nil {
		return "the new copy didn't play all the way through"
	}
	return ""
}

// place gives the finished copy its visible name beside the original; on a server, by sending it there
func (e *convEngine) place(ctx context.Context, it *convItem, out, ext string, size int64) (string, error) {
	name := ""
	for i := 1; ; i++ {
		name = newName(it.Name, ext, it.Format, i)
		if _, err := it.fs.Lstat(it.fs.Join(it.Dir, name)); err != nil {
			break
		}
	}
	to := it.fs.Join(it.Dir, name)
	if _, pc := it.fs.(pcFS); pc {
		return name, it.fs.Rename(out, to)
	}
	e.set(func() { it.State, it.Progress = "sending", 0 })
	r, err := os.Open(out)
	if err != nil {
		return "", err
	}
	defer r.Close()
	var sent int64
	return name, putFile(it.fs, to, &counted{r, func(n int64) error {
		e.set(func() { sent += n; it.Progress = float64(sent) / float64(max(size, 1)) })
		return ctx.Err()
	}}, time.Time{})
}

// decide: what happens with a finished one. "use" recycles the original and gives the new copy its name.
// Both are looked at first: people rename and delete by hand too, and only the files that were worked
// with are ever touched.
func (e *convEngine) decide(id, choice string) error {
	e.mu.Lock()
	it := e.find(id)
	if it == nil || it.State != "ready" || it.deciding {
		e.mu.Unlock()
		return errors.New("That one isn't waiting for a choice.")
	}
	it.deciding = true
	e.mu.Unlock()
	defer e.set(func() { it.deciding = false })
	f, orig, fresh := it.fs, it.fs.Join(it.Dir, it.Name), it.fs.Join(it.Dir, it.NewName)
	same := func(p string, size, stamp int64) bool {
		i, err := f.Lstat(p)
		return err == nil && i.Mode().IsRegular() && i.Size() == size && i.ModTime().Unix() == stamp
	}
	if choice != "keep" && !same(fresh, it.NewSize, it.newStamp) {
		return errors.New("The new copy was renamed, moved or changed since, so nothing was done.")
	}
	switch choice {
	case "use":
		if !same(orig, it.Size, it.stamp) {
			return errors.New("The original was renamed, moved or changed since, so nothing was done.")
		}
		if err := f.Trash(orig); err != nil {
			return errors.New("The original couldn't be recycled. " + plain(err))
		}
		final := strings.TrimSuffix(it.Name, filepath.Ext(it.Name)) + filepath.Ext(it.NewName)
		if final != it.NewName && f.Rename(fresh, f.Join(it.Dir, final)) != nil {
			final = it.NewName // another file has that name: it keeps its own
		}
		e.set(func() { it.State, it.NewName = "done", final; e.saved += it.Size - it.NewSize })
	case "keep":
		e.set(func() { it.State = "done" })
	case "discard":
		if err := f.Trash(fresh); err != nil {
			return err
		}
		e.set(func() { e.drop(it) })
	default:
		return errors.New("Pick one first.")
	}
	return nil
}

func clock(s float64) string {
	d := int(s)
	return fmt.Sprintf("%d:%02d:%02d", d/3600, d/60%60, d%60)
}

// ---------------------------------------------------------------- what the window asks

func (a *App) convAct(act string, ids []string, choice string) (any, error) {
	e := conv
	var err error
	switch act {
	case "stop":
		e.halt()
	case "again": // a skipped, stopped or failed one
		e.mu.Lock()
		for _, id := range ids {
			if it := e.find(id); it != nil && (it.State == "skipped" || it.State == "failed" || it.State == "stopped") {
				if f, ferr := a.pickFS(it.FS, true); ferr == nil {
					it.fs = f
				}
				it.force, it.State, it.Why = it.force || it.State == "skipped", "queued", ""
			}
		}
		e.mu.Unlock()
		e.kick()
	case "decide":
		n := 0
		for _, id := range ids {
			if x := e.decide(id, choice); x != nil {
				if n++; err == nil {
					err = x
				}
			}
		}
		if n > 1 {
			err = fmt.Errorf("%s (and %d more)", err.Error(), n-1)
		}
	case "remove": // off the list; no file is touched
		e.mu.Lock()
		for _, id := range ids {
			if it := e.find(id); it != nil && it.ID != e.cur && !it.deciding {
				e.drop(it)
			}
		}
		e.mu.Unlock()
	case "clear":
		e.mu.Lock()
		var keep []*convItem
		for _, it := range e.items {
			switch it.State {
			case "queued", "looking", "working", "checking", "sending", "ready":
				keep = append(keep, it)
			}
		}
		e.items, e.saved = keep, 0
		e.mu.Unlock()
	}
	e.tell()
	return map[string]bool{"ok": true}, err
}

var _ io.Writer = (*tail)(nil)
