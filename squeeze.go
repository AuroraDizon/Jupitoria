package main

// Squeezing with every core. A file is cut into blocks that are squeezed at the same time and written in
// order; each block knows the last 32 KB before it, so the result is one ordinary deflate stream that
// any unzip program reads, and hardly bigger.

import (
	"bytes"
	"compress/flate"
	"io"
	"sync"
)

const (
	squeezeBlock = 1 << 20
	squeezeDict  = 32 << 10
	squeezeLevel = 5
)

type squeezed struct {
	buf *bytes.Buffer
	err error
}

type squeezer struct {
	w     io.Writer
	buf   []byte
	dict  []byte
	queue chan chan squeezed // in the order they have to be written
	done  chan struct{}
	mu    sync.Mutex
	err   error
}

func newSqueezer(w io.Writer) *squeezer {
	return &squeezer{w: w}
}

func (s *squeezer) failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *squeezer) start() {
	s.queue, s.done = make(chan chan squeezed, cores), make(chan struct{})
	go func() {
		defer close(s.done)
		for c := range s.queue {
			b := <-c
			if s.failed() != nil {
				continue
			}
			err := b.err
			if err == nil {
				_, err = s.w.Write(b.buf.Bytes())
			}
			if err != nil {
				s.mu.Lock()
				s.err = err
				s.mu.Unlock()
			}
		}
	}()
}

func squeeze(data, dict []byte, last bool) squeezed {
	b := &bytes.Buffer{}
	b.Grow(len(data)/2 + 64)
	z, err := flate.NewWriterDict(b, squeezeLevel, dict)
	if err == nil {
		_, err = z.Write(data)
	}
	if err == nil && last {
		err = z.Close()
	} else if err == nil {
		err = z.Flush() // ends on a whole byte, so the next block can follow
	}
	return squeezed{b, err}
}

func (s *squeezer) send(last bool) {
	if s.queue == nil {
		s.start()
	}
	data, dict, c := s.buf, s.dict, make(chan squeezed, 1)
	s.queue <- c // waits while enough blocks are under way
	go func() { c <- squeeze(data, dict, last) }()
	s.dict, s.buf = data[max(0, len(data)-squeezeDict):], nil
}

func (s *squeezer) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		if len(s.buf) == squeezeBlock {
			s.send(false)
			if err := s.failed(); err != nil {
				return 0, err
			}
		}
		if s.buf == nil {
			s.buf = make([]byte, 0, squeezeBlock)
		}
		k := min(len(p), squeezeBlock-len(s.buf))
		s.buf, p = append(s.buf, p[:k]...), p[k:]
	}
	return n, nil
}

func (s *squeezer) Close() error {
	s.send(true)
	close(s.queue)
	<-s.done
	return s.failed()
}
