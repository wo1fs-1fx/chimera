package main

// An element a page's script looks for and the page doesn't have. All the browser says of it is "Cannot read properties of
// null", and small models look for the reason in the wrong place: a game whose model had left out its <canvas> got a new
// way to look for it, in place of the canvas (Dec 26 2026).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	ofNullRe = regexp.MustCompile(`Cannot (?:read|set) properties of null \((?:reading|setting) '([\w$]+)'\)`)
	// what looks an element up, at the end of what stands before ".getContext": the function's name, and an id or a tag
	lookUpRe    = regexp.MustCompile("([\\w$]+)\\(\\s*[\"'`](#?)([\\w-]+)[\"'`]\\s*\\)$")
	lastNameRe  = regexp.MustCompile(`(?:^|[^\w$.])([\w$]+)$`)
	scriptEndRe = regexp.MustCompile(`(?i)</script\s*>`)
)

// sought is an element a piece of script looks up: what's said of it, and how a line of the page has it.
type sought struct {
	is  string
	has *regexp.Regexp
}

// missingElement is what's to be said of a script error that comes of an element the page lacks, or has only further down:
// "" for any other. n is the error's line, counted from 1, col its column.
func missingElement(problem string, lines []string, n, col int) string {
	m := ofNullRe.FindStringSubmatch(problem)
	if m == nil || n < 1 || n > len(lines) {
		return ""
	}
	line, at, points := lines[n-1], -1, byteAt(lines[n-1], col)-1
	for from := 0; ; { // the ".getContext" nearest to where Chrome points
		i := strings.Index(line[from:], "."+m[1])
		if i < 0 {
			break
		}
		if i += from; at < 0 || abs(i-points) < abs(at-points) {
			at = i
		}
		from = i + 1
	}
	if at < 0 {
		return ""
	}
	el, by := soughtBy(line[:at], lines), ""
	if el == nil { // a name that was given to it earlier
		name := lastNameRe.FindStringSubmatch(line[:at])
		if name == nil {
			return ""
		}
		gives := regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(name[1]) + `\s*=\s*([^=;][^;]*?)\s*(?:;|,\s*[\w$]+\s*=|$)`)
		for i := n - 1; i >= 0; i-- {
			if g := gives.FindStringSubmatch(lines[i]); g != nil {
				el, by = soughtBy(g[1], lines), fmt.Sprintf(", which `%s` is to be (line %d)", name[1], i+1)
				break
			}
		}
	}
	if el == nil {
		return ""
	}
	i := slices.IndexFunc(lines, el.has.MatchString)
	switch {
	case i < 0:
		return fmt.Sprintf(". Nothing on the page %s%s", el.is, by)
	case i >= n && slices.ContainsFunc(lines[n-1:i+1], scriptEndRe.MatchString):
		return fmt.Sprintf(". What %s%s comes only after this script, on line %d, so it isn't there yet when the script runs", el.is, by, i+1)
	}
	return ""
}

// soughtBy is the element a piece of script ends in looking up: document.getElementById("game"),
// document.querySelector("#game") or ("canvas"), or a page's own short name for one of them, $("game"). nil for anything else.
func soughtBy(js string, lines []string) *sought {
	m := lookUpRe.FindStringSubmatch(strings.TrimSpace(js))
	if m == nil {
		return nil
	}
	how := m[1]
	if how != "getElementById" && how != "querySelector" {
		q := regexp.QuoteMeta(how)
		own := regexp.MustCompile(`(?:^|[^\w$.])(?:function\s+` + q + `\s*\(|` + q + `\s*=\s*(?:\(?\s*[\w$]+\s*\)?\s*=>|function)).*?(getElementById|querySelector)\(`)
		how = ""
		for _, l := range lines {
			if o := own.FindStringSubmatch(l); o != nil {
				how = o[1]
				break
			}
		}
	}
	id := m[2] + m[3] // getElementById with a "#" finds nothing, and that's what is said then: nothing has the id "#game"
	switch {
	case how == "":
		return nil
	case how == "querySelector" && m[2] == "":
		return &sought{"is a `<" + m[3] + ">`", regexp.MustCompile(`(?i)<` + regexp.QuoteMeta(m[3]) + `(?:[\s/>]|$)|createElement\(\s*["'` + "`" + `]` + regexp.QuoteMeta(m[3]) + `\b`)}
	case how == "querySelector":
		id = m[3]
	}
	return &sought{"has the id `" + id + "`", regexp.MustCompile(`\bid\s*=\s*\\?["'` + "`" + `]?` + regexp.QuoteMeta(id) + `(?:[^\w-]|$)`)}
}
