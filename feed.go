package main

// Reading a server's file for a conversion or an archive on this PC. Those jump about in the file, and
// over a network every jump costs. So it's fetched in blocks, the last ones are remembered and the next
// ones asked for early. ffmpeg gets it through an address only this computer can reach, with a secret name.

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	feedBlock = 1 << 20
	feedKeep  = 128
	feedAhead = 4
)

type feedPart struct {
	ready chan struct{}
	data  []byte
	err   error
	used  int64
}

type feedSource struct {
	ctx  context.Context
	r    io.ReaderAt
	size int64

	mu     sync.Mutex
	parts  map[int64]*feedPart
	tick   int64
	failed error
}

func (s *feedSource) broke() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed
}

func (s *feedSource) part(i int64) *feedPart {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tick++
	if p := s.parts[i]; p != nil {
		p.used = s.tick
		return p
	}
	for len(s.parts) >= feedKeep {
		var old int64 = -1
		for k, p := range s.parts {
			select {
			case <-p.ready:
				if old < 0 || p.used < s.parts[old].used {
					old = k
				}
			default:
			}
		}
		if old < 0 {
			break
		}
		delete(s.parts, old)
	}
	p := &feedPart{ready: make(chan struct{}), used: s.tick}
	s.parts[i] = p
	go func() {
		defer close(p.ready)
		b := make([]byte, min(feedBlock, s.size-i*feedBlock))
		n, err := s.r.ReadAt(b, i*feedBlock)
		if n == len(b) {
			p.data = b
			return
		}
		if err == nil || err == io.EOF {
			err = errors.New("the file changed on the server")
		}
		p.err = err
		s.mu.Lock()
		if s.failed == nil && s.ctx.Err() == nil {
			s.failed = err
		}
		delete(s.parts, i)
		s.mu.Unlock()
	}()
	return p
}

// ReadAt makes it something an archive can be read from
func (s *feedSource) ReadAt(b []byte, at int64) (int, error) {
	done := 0
	for done < len(b) {
		if at >= s.size {
			return done, io.EOF
		}
		i := at / feedBlock
		p := s.part(i)
		for n := i + 1; n <= i+feedAhead && n*feedBlock < s.size; n++ {
			s.part(n)
		}
		select {
		case <-p.ready:
		case <-s.ctx.Done():
			return done, s.ctx.Err()
		}
		if p.err != nil {
			return done, p.err
		}
		n := copy(b[done:], p.data[at-i*feedBlock:])
		done, at = done+n, at+int64(n)
	}
	return done, nil
}

// openAt opens a file on either side for jumping about in; done closes it.
func openAt(ctx context.Context, f FS, p string) (src *feedSource, done func(), err error) {
	i, err := f.Stat(p)
	if err != nil {
		return nil, nil, err
	}
	r, err := f.Open(p)
	if err != nil {
		return nil, nil, err
	}
	at, ok := r.(io.ReaderAt)
	if !ok {
		r.Close()
		return nil, nil, errors.New("That file can't be read here.")
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &feedSource{ctx: ctx, r: at, size: i.Size(), parts: map[int64]*feedPart{}}
	return s, func() { cancel(); r.Close() }, nil
}

var feeds struct {
	sync.Mutex
	addr string
	m    map[string]*feedSource
}

// feed gives an address where ffmpeg can read the server's file, until done is called.
func feed(ctx context.Context, f FS, p string) (addr string, src *feedSource, done func(), err error) {
	s, shut, err := openAt(ctx, f, p)
	if err != nil {
		return "", nil, nil, err
	}
	feeds.Lock()
	defer feeds.Unlock()
	if feeds.m == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			shut()
			return "", nil, nil, err
		}
		feeds.addr, feeds.m = ln.Addr().String(), map[string]*feedSource{}
		go (&http.Server{Handler: http.HandlerFunc(serveFeed), ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
	}
	name := newID(24)
	feeds.m[name] = s
	return "http://" + feeds.addr + "/" + name, s, func() {
		shut()
		feeds.Lock()
		delete(feeds.m, name)
		feeds.Unlock()
	}, nil
}

func serveFeed(w http.ResponseWriter, r *http.Request) {
	feeds.Lock()
	s := feeds.m[strings.TrimPrefix(r.URL.Path, "/")]
	own := r.Host == feeds.addr
	feeds.Unlock()
	if s == nil || !own || r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(s, 0, s.size))
}
