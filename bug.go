package main

// Report a bug: a page on GitHub with what was written already filled in.

import (
	"net/url"
	"strconv"
	"strings"
)

func bugPage(title, what string) string {
	clip := func(s string, n int) string {
		if r := []rune(strings.TrimSpace(s)); len(r) > n {
			return string(r[:n]) + "…"
		} else {
			return string(r)
		}
	}
	on := ", Windows build " + strconv.Itoa(int(winBuild()))
	if inPhone() {
		on = " for Android"
	}
	body := clip(scrub(what), 3000) + "\n\nJupitoria " + appVersion + on
	return "https://github.com/" + project + "/issues/new?title=" + url.QueryEscape(clip(scrub(title), 100)) + "&body=" + url.QueryEscape(body)
}
