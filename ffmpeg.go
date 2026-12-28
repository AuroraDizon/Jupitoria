package main

// ffmpeg: finding it, fetching it when asked, and what this computer can do with it.

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func ffmpegOK() bool { return haveTool("ffmpeg") && haveTool("ffprobe") }

// tool finds a helper program such as ffmpeg: next to Jupitoria itself first (so on Windows
// you can just drop ffmpeg.exe and ffprobe.exe beside Jupitoria.exe, or unpack ffmpeg into
// a folder named "ffmpeg" there), then on the PATH, then in the usual install places.
// extraToolDirs: also looked in first (the desktop app's own ffmpeg, downloaded into its data folder)
var extraToolDirs []string

func tool(name string) (string, bool) {
	exe := name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	dirs := append([]string{}, extraToolDirs...)
	if self, err := os.Executable(); err == nil {
		d := filepath.Dir(self)
		dirs = append(dirs, d, filepath.Join(d, "ffmpeg"), filepath.Join(d, "ffmpeg", "bin"), filepath.Join(d, "tools"))
	}
	for _, d := range dirs {
		p := filepath.Join(d, exe)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles"), `C:\ffmpeg`, os.Getenv("ProgramFiles") + `\7-Zip`, os.Getenv("ProgramFiles") + `\WinRAR`} {
			for _, p := range []string{filepath.Join(base, exe), filepath.Join(base, "bin", exe), filepath.Join(base, "ffmpeg", "bin", exe)} {
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p, true
				}
			}
		}
	}
	return name, false
}

func toolPath(name string) string { p, _ := tool(name); return p }
func haveTool(name string) bool   { _, ok := tool(name); return ok }

var encOrder = map[string][]string{
	"hevc": {"hevc_nvenc", "hevc_qsv", "hevc_amf", "libx265"},
	"av1":  {"av1_nvenc", "av1_qsv", "av1_amf", "libsvtav1"},
	"h264": {"h264_nvenc", "h264_qsv", "h264_amf", "libx264"},
}

func encLabel(e string) string {
	switch {
	case strings.HasSuffix(e, "_nvenc"):
		return "NVIDIA graphics card"
	case strings.HasSuffix(e, "_qsv"):
		return "Intel graphics"
	case strings.HasSuffix(e, "_amf"):
		return "AMD graphics card"
	}
	return "processor (slow)"
}

// tiedOutput runs a helper that ends with Jupitoria, and gives what it said
func tiedOutput(c *exec.Cmd) ([]byte, error) {
	var b bytes.Buffer
	c.Stdout, c.Stderr = &b, &b
	if err := c.Start(); err != nil {
		return nil, err
	}
	tie(c.Process)
	err := c.Wait()
	return b.Bytes(), err
}

func gpuName() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := quiet(exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name", "--format=csv,noheader")).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

// quality: what each choice means for each encoder (lower numbers: better and bigger)
func encArgs(enc, quality string, tenBit bool) []string {
	q := map[string][3]int{ // smaller, balanced, best
		"hevc_nvenc": {30, 27, 23}, "hevc_qsv": {28, 25, 21}, "hevc_amf": {29, 26, 22}, "libx265": {26, 23, 20},
		"av1_nvenc": {38, 34, 29}, "av1_qsv": {34, 30, 25}, "av1_amf": {38, 34, 29}, "libsvtav1": {38, 33, 28},
		"h264_nvenc": {27, 23, 19}, "h264_qsv": {27, 23, 19}, "h264_amf": {27, 23, 20}, "libx264": {24, 21, 18},
	}[enc]
	i := map[string]int{"smaller": 0, "balanced": 1, "best": 2}[quality]
	if quality == "" {
		i = 1
	}
	v := strconv.Itoa(q[i])
	var a []string
	switch enc {
	case "h264_nvenc", "h264_qsv", "h264_amf", "libx264": // H.264: the kind every device plays, so 8-bit only
		switch enc {
		case "h264_nvenc":
			a = []string{"-preset", "p6", "-tune", "hq", "-rc", "vbr", "-cq", v, "-b:v", "0", "-spatial-aq", "1"}
		case "h264_qsv":
			a = []string{"-preset", "slower", "-global_quality", v}
		case "h264_amf":
			a = []string{"-quality", "quality", "-rc", "cqp", "-qp_i", v, "-qp_p", v, "-qp_b", v}
		default:
			a = []string{"-preset", "medium", "-crf", v}
		}
		a = append(a, "-pix_fmt", "yuv420p", "-profile:v", "high")
	case "hevc_nvenc", "av1_nvenc":
		a = []string{"-preset", "p6", "-tune", "hq", "-rc", "vbr", "-cq", v, "-b:v", "0", "-spatial-aq", "1", "-temporal-aq", "1", "-rc-lookahead", "32"}
		if tenBit {
			a = append(a, "-pix_fmt", "p010le")
			if enc == "hevc_nvenc" {
				a = append(a, "-profile:v", "main10")
			}
		}
	case "hevc_qsv", "av1_qsv":
		a = []string{"-preset", "slower", "-global_quality", v}
		if tenBit {
			a = append(a, "-pix_fmt", "p010le")
		}
	case "hevc_amf", "av1_amf":
		a = []string{"-quality", "quality", "-rc", "cqp", "-qp_i", v, "-qp_p", v}
		if enc == "hevc_amf" {
			a = append(a, "-qp_b", v)
		}
	case "libx265":
		a = []string{"-preset", "medium", "-crf", v, "-x265-params", "log-level=error"}
		if tenBit {
			a = append(a, "-pix_fmt", "yuv420p10le")
		}
	case "libsvtav1":
		a = []string{"-preset", "6", "-crf", v}
		if tenBit {
			a = append(a, "-pix_fmt", "yuv420p10le")
		}
	}
	return append([]string{"-c:V:0", enc}, a...)
}

// ---------------------------------------------------------------- ffmpeg for the Windows app

var ffmpegZip = "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip"

var ffGet = struct {
	sync.Mutex
	busy        bool
	err         string
	done, total int64
}{}

// getFFmpeg downloads ffmpeg (a free program, GPL licence, built by BtbN on GitHub) into the app's
// data folder. Jupitoria doesn't come with it; it's fetched only when the person asks.
func getFFmpeg(dir string) {
	ffGet.Lock()
	if ffGet.busy {
		ffGet.Unlock()
		return
	}
	ffGet.busy, ffGet.err, ffGet.done, ffGet.total = true, "", 0, 0
	ffGet.Unlock()
	err := func() error {
		resp, err := (&http.Client{Timeout: time.Hour}).Get(ffmpegZip)
		if err != nil {
			return errors.New("couldn't reach GitHub")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return errors.New("GitHub answered " + resp.Status)
		}
		ffGet.Lock()
		ffGet.total = resp.ContentLength
		ffGet.Unlock()
		tmp, err := os.CreateTemp(dir, ".ffmpeg-*.zip")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		_, err = io.Copy(tmp, io.TeeReader(resp.Body, progressWriter(func(n int) { ffGet.Lock(); ffGet.done += int64(n); ffGet.Unlock() })))
		tmp.Close()
		if err != nil {
			return errors.New("the download was cut off")
		}
		zr, err := zip.OpenReader(tmp.Name())
		if err != nil {
			return errors.New("the download wasn't a zip")
		}
		defer zr.Close()
		bin := filepath.Join(dir, "ffmpeg", "bin")
		os.MkdirAll(bin, 0o755)
		got := 0
		for _, f := range zr.File {
			base := path.Base(f.Name)
			if base != "ffmpeg.exe" && base != "ffprobe.exe" {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			// under another name until it's whole, or the app would take a half-written one for ready
			part := filepath.Join(bin, base+".part")
			out, err := os.Create(part)
			if err == nil {
				_, err = io.Copy(out, rc)
				if cerr := out.Close(); err == nil {
					err = cerr
				}
				if err == nil {
					err = os.Rename(part, filepath.Join(bin, base))
				}
			}
			rc.Close()
			if err != nil {
				return err
			}
			got++
		}
		if got < 2 {
			return errors.New("ffmpeg wasn't in the download")
		}
		return nil
	}()
	conv.mu.Lock()
	conv.encs = nil // before it says it's done: the page asks again at once
	conv.mu.Unlock()
	ffGet.Lock()
	ffGet.busy = false
	if err != nil {
		ffGet.err = err.Error()
	}
	ffGet.Unlock()
}

type progressWriter func(int)

func (p progressWriter) Write(b []byte) (int, error) { p(len(b)); return len(b), nil }
