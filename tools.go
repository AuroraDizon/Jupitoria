package main

// Tidying up: many new names at once, and sorting files into folders. Everything is checked first,
// nothing is ever written over, and the window can undo it.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// relParts splits a path inside a folder ("Season 01/Name.mkv") into names, each one this side can hold.
func relParts(f FS, rel string) ([]string, error) {
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || f.SafeName(p) != p {
			return nil, fmt.Errorf("“%s” can't be used as a name.", p)
		}
	}
	return parts, nil
}

func joinAll(f FS, dir string, parts []string) string {
	for _, p := range parts {
		dir = f.Join(dir, p)
	}
	return dir
}

// moves gives files new names or new places inside dir. pairs are paths under it, with "/" between.
// It goes through names of its own in between, so that a and b can swap. When something goes wrong part
// way, what was done is put back. empty: folders to clear away afterwards, if nothing is left in them.
// It gives the folders it had to make, so an undo can clear those away.
func moves(f FS, dir string, pairs [][2]string, empty []string) ([]string, error) {
	dir = f.Clean(dir)
	if dir == drives {
		return nil, errors.New("Open a drive or folder first.")
	}
	type step struct{ from, mid, to string }
	fold := func(s string) string {
		if _, pc := f.(pcFS); pc {
			return strings.ToLower(s) // Windows can't tell readme from README
		}
		return s
	}
	var steps []step
	leaving, coming := map[string]bool{}, map[string]string{}
	tag := ".jup-" + newID(4) + "-"
	for i, p := range pairs {
		a, err := relParts(f, p[0])
		if err != nil {
			return nil, err
		}
		b, err := relParts(f, p[1])
		if err != nil {
			return nil, err
		}
		s := step{from: joinAll(f, dir, a), to: joinAll(f, dir, b)}
		s.mid = f.Join(f.Dir(s.from), tag+strconv.Itoa(i))
		if leaving[fold(s.from)] {
			return nil, fmt.Errorf("“%s” is in the list twice.", p[0])
		}
		if _, ok := coming[fold(s.to)]; ok {
			return nil, fmt.Errorf("Two files would both become “%s”.", p[1])
		}
		if within(f, s.from, s.to) && s.from != s.to {
			return nil, fmt.Errorf("“%s” can't go inside itself.", p[0])
		}
		leaving[fold(s.from)], coming[fold(s.to)] = true, p[1]
		steps = append(steps, s)
	}
	for i, s := range steps {
		if _, err := f.Lstat(s.from); err != nil {
			return nil, fmt.Errorf("“%s” isn't there any more.", pairs[i][0])
		}
		if _, err := f.Lstat(s.to); err == nil && !leaving[fold(s.to)] {
			return nil, fmt.Errorf("Something called “%s” is already there.", pairs[i][1])
		}
	}
	var made []string
	var need func(d string) error
	need = func(d string) error {
		if i, err := f.Stat(d); err == nil {
			if i.IsDir() {
				return nil
			}
			return fmt.Errorf("“%s” is a file, not a folder.", f.Base(d))
		}
		if up := f.Dir(d); up != d {
			if err := need(up); err != nil {
				return err
			}
		}
		if err := f.Mkdir(d); err != nil {
			return err
		}
		made = append(made, strings.TrimPrefix(strings.ReplaceAll(strings.TrimPrefix(d, dir), `\`, "/"), "/"))
		return nil
	}
	clear := func(rel []string) {
		for i := len(rel) - 1; i >= 0; i-- { // deepest last, so back to front
			if p, err := relParts(f, rel[i]); err == nil {
				f.Remove(joinAll(f, dir, p)) // only goes when it's empty
			}
		}
	}
	first, second := 0, 0
	fail := func(err error) ([]string, error) {
		for i := second - 1; i >= 0; i-- {
			f.Rename(steps[i].to, steps[i].mid)
		}
		for i := first - 1; i >= 0; i-- {
			f.Rename(steps[i].mid, steps[i].from)
		}
		clear(made)
		return nil, err
	}
	for _, s := range steps {
		if err := need(f.Dir(s.to)); err != nil {
			return fail(err)
		}
	}
	for i, s := range steps {
		if err := f.Rename(s.from, s.mid); err != nil {
			return fail(fmt.Errorf("“%s” couldn't be renamed. %s", pairs[i][0], plain(err)))
		}
		first++
	}
	for i, s := range steps {
		if err := f.Rename(s.mid, s.to); err != nil {
			return fail(fmt.Errorf("“%s” couldn't get its new name. %s", pairs[i][0], plain(err)))
		}
		second++
	}
	clear(empty)
	return made, nil
}
