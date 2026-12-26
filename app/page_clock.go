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

// The other clock that stands still (Dec 26 2026). three.js's Clock gives the time since it was last asked, and
// getElapsedTime() asks it too: right after it getDelta() is next to nothing, and everything that goes by steps stands
// still. A model wrote a balloon game like that. The lanterns came 0.2 units nearer in three seconds instead of 27, and
// no error came. Of 25 pages here that ask for both, 14 did it in that order, by five models. The clock keeps the time
// since the start as elapsedTime, so one word mends it.

// elapsedRe is such an ask, with the clock's name.
var elapsedRe = regexp.MustCompile(`((?:[A-Za-z_$][\w$]*\.)*[A-Za-z_$][\w$]*)\.getElapsedTime\(\)`)

// askedTwice are the clocks in a page's code that are asked for the time since the start and then, further on in the same
// function and not in a part of it that only runs now and then, for the time since the last frame: where getElapsedTime()
// stands (from and to), and the clock's name.
func askedTwice(code string) (at [][2]int, names []string) {
	for _, m := range elapsedRe.FindAllStringSubmatchIndex(code, -1) {
		name, ask := code[m[2]:m[3]], code[m[2]:m[3]]+".getDelta()"
		short := name[strings.LastIndexByte(name, '.')+1:]
		if !regexp.MustCompile(regexp.QuoteMeta(short) + `\s*[=:]\s*new\s+(?:[\w$]+\.)?Clock\(`).MatchString(code) {
			continue
		}
		i := sameLevel(code[m[1]:], ask)
		if i < 0 || askedBefore(code[:m[0]], ask) {
			continue
		}
		// One that says what to take instead of nothing ("clock.getDelta() || 0.016") moves all the same.
		i += m[1]
		if s := code[strings.LastIndexAny(code[:i], ";\n{")+1:]; strings.Contains(s[:max(0, strings.IndexAny(s+";", ";\n"))], "||") || strings.Contains(s[:strings.Index(s, ask)], "Math.max(") {
			continue
		}
		at, names = append(at, [2]int{m[3] + 1, m[1]}), append(names, name)
	}
	return at, names
}

// sameLevel is where what stands in code before its block ends, in none that opens after its beginning; -1 when it doesn't.
func sameLevel(code, what string) int {
	depth := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth < 0 {
				return -1
			}
		default:
			if depth == 0 && strings.HasPrefix(code[i:], what) && (i == 0 || !nameByte(code[i-1])) {
				return i
			}
		}
	}
	return -1
}

func nameByte(b byte) bool {
	return b == '_' || b == '$' || b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// askedBefore says whether what already stands in the block that code ends in.
func askedBefore(code, what string) bool {
	depth := 0
	for i := len(code) - 1; i >= 0; i-- {
		switch code[i] {
		case '}':
			depth++
		case '{':
			if depth--; depth < 0 {
				return false
			}
		default:
			if depth == 0 && strings.HasPrefix(code[i:], what) {
				return true
			}
		}
	}
	return false
}

// mendClocks puts such clocks right in a reply's code blocks, and gives their names.
func mendClocks(content string) (string, []string) {
	if !strings.Contains(content, ".getElapsedTime()") || !strings.Contains(content, ".getDelta()") {
		return content, nil
	}
	lines := strings.Split(content, "\n")
	code, _ := inFences(lines)
	var names []string
	for from := 0; from < len(code); { // block by block
		to := from + 1
		for to < len(code) && code[to] == code[to-1]+1 {
			to++
		}
		a, b := code[from], code[to-1]+1
		text := strings.Join(lines[a:b], "\n")
		at, found := askedTwice(text)
		for i := len(at) - 1; i >= 0; i-- {
			text = text[:at[i][0]] + "elapsedTime" + text[at[i][1]:]
		}
		if at != nil {
			copy(lines[a:b], strings.Split(text, "\n"))
			names = append(names, found...)
		}
		from = to
	}
	if names == nil {
		return content, nil
	}
	return strings.Join(lines, "\n"), names
}

// clockTold says so to the person.
func clockTold(names []string) string {
	return fmt.Sprintf("The page asked its clock twice for each frame, and what moves by steps stood still. Chimera put that right: `%s.getElapsedTime()` is `%s.elapsedTime` now.", names[0], names[0])
}

// stillSteps begins what's said of a page that has one as it stands.
const stillSteps = "what moves by steps on it stands still"

// clockTwice says so of a page's code, with what would mend it; "" when its clocks are fine. where is the file it's in.
func clockTwice(code, where string) string {
	at, names := askedTwice(code)
	if at == nil {
		return ""
	}
	before := code[:at[0][0]]
	return fmt.Sprintf("%s: `%s.getElapsedTime()` asks the clock too, so the `%s.getDelta()` after it gives next to nothing. Read `%s.elapsedTime` there instead (%s, line %d, column %d)",
		stillSteps, names[0], names[0], names[0], where, strings.Count(before, "\n")+1, len(before)-strings.LastIndexByte(before, '\n'))
}

// clocksOf says it of a page and the scripts of its own beside it.
func clocksOf(html, folder, rel string) string {
	if why := clockTwice(html, "the page"); why != "" {
		return why
	}
	files, _, _ := pageCode(folder, rel)
	for _, f := range files {
		if why := clockTwice(f.Text, "`"+f.Name+"`"); why != "" && f.Name != rel {
			return why
		}
	}
	return ""
}
