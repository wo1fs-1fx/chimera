package main

// A page that's meant to move and stands still, since its clock begins anew with every frame (Dec 26 2026). A model wrote
// a lighthouse in a stormy night as pixel art, with rain, waves and a turning beam. It drew sixty times a second, no error
// came, and nothing moved: `const t = (now - last) / 1000; last = now; scene(t)`. What scene got as the time was the 0.016
// seconds since the frame before, every time. The page looks right in a picture, so neither the model nor Chimera's play
// of it saw anything.
//
// It can be proven (page_clock.js): put the page's clock ahead by some seconds, and its picture changes for that one frame
// and is back in the next. A page that moves stays ahead, and one that's still on purpose, a model to turn by hand,
// doesn't change.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

//go:embed page_clock.js
var clockJS string

// clockStands says that nothing on the page moves, why, and what would mend it; "" for every other page. page is its
// text, to say where the function is that draws.
func clockStands(ctx context.Context, cc *cdpConn, page string) string {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": clockJS, "returnByValue": true, "awaitPromise": true, "timeout": 5000})
	if err != nil {
		return ""
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) != nil || r.Result.Value == "" {
		return ""
	}
	return stillClockWords(r.Result.Value, page)
}

// stillClock begins what's said of such a page (quoteLines puts the line it names after it).
const stillClock = "nothing on it moves, though it draws all the time"

func stillClockWords(name, page string) string {
	s := stillClock + ": each frame is drawn by the time since the frame before it (about 0.016 seconds, always the same), not by the time since the start. Keep the time of the first frame and take that away from each later one, or add the small steps up"
	if at, col := sinceTheLast(name, page); at > 0 {
		s += fmt.Sprintf(". It's worked out in `%s` (the page, line %d, column %d)", name, at, col)
	}
	return s
}

// stepRe is a time taken from another, as in (now - last).
var stepRe = regexp.MustCompile(`\b(\w+)\s*-\s*(\w+)\b`)

// sinceTheLast is where in the function that draws the frames the time since the last one is worked out: x - last, with
// last = x in the lines after it. 0 when that isn't plain.
func sinceTheLast(name, page string) (line, col int) {
	if name == "" || name == "?" {
		return 0, 0
	}
	q := regexp.QuoteMeta(name)
	all := regexp.MustCompile(`(?:function\s+`+q+`\s*\(|(?:const|let|var)\s+`+q+`\s*=)`).FindAllStringIndex(page, 2)
	if len(all) != 1 {
		return 0, 0
	}
	from := strings.LastIndexByte(page[:all[0][0]], '\n') + 1
	first, lines := strings.Count(page[:from], "\n")+1, strings.Split(page[from:], "\n")
	lines = lines[:min(len(lines), 20)]
	for n, l := range lines {
		for _, m := range stepRe.FindAllStringSubmatchIndex(l, -1) {
			now, last := l[m[2]:m[3]], l[m[4]:m[5]]
			if regexp.MustCompile(`\b` + last + `\s*=\s*` + now + `\b`).MatchString(strings.Join(append([]string{l[m[1]:]}, lines[n+1:]...), "\n")) {
				return first + n, m[0] + 1
			}
		}
	}
	return 0, 0
}
