package main

import (
	"fmt"
	"regexp"
	"strings"
)

// What a page does before anybody has done anything. A game about a night train ran, and nobody ever got on it: each of its
// six stations counted as left behind from the first frame on, 95 meters ahead of a train that hadn't moved. The model that
// tried it out saw that they were "missed" as its check began, eight times over (Dec 26 2026). It took that for the end of
// an earlier game, or for its check's bad luck, set it back and found the game in order. So the page's first second is
// watched with nobody touching a key, he's told what its variables did in it (First, twins_try.go), and a check that sets
// back what says there that it's all over already doesn't count as one that came out right.

var (
	// firstFlipRe finds what turned from yes to no, or from no to yes: its name, the last part of that, and what it had been.
	firstFlipRe = regexp.MustCompile(`(?:^|: |; )((?:[\w$]+(?:\[\d+\])?\.)*([\w$]+)) (true|false) → (?:true|false)`)
	aliveRe     = regexp.MustCompile(`(?i)^(?:is|game|_)*(?:running|playing|alive|active|going|play|run|live)$`)
	lostRe      = regexp.MustCompile(`(?:^|_)(?:missed|lost|dead|died|over|gone|failed|ended|end|done|finished|crashed|wrecked|sunk|broken)$|(?:Missed|Lost|Dead|Died|Over|Gone|Failed|Ended|End|Done|Finished|Crashed|Wrecked|Sunk|Broken)$`)
	checkCallRe = regexp.MustCompile(`(?:^|[^\w$])(T\.)?([A-Za-z_$][\w$]*)\(`)
)

// onlySetBack is how it's said of a check that it came out right for that reason alone.
const onlySetBack = "it comes out right only because it sets "

// lostAtOnce are the page's variables that say, a second after it began, that something is over or lost: each with the
// name it goes by in the code, and what it had held.
func lostAtOnce(first string) (all [][3]string) {
	for _, m := range firstFlipRe.FindAllStringSubmatch(first, -1) {
		if m[3] == "true" && aliveRe.MatchString(m[2]) || m[3] == "false" && lostRe.MatchString(m[2]) {
			all = append(all, [3]string{m[1], m[2], m[3]})
		}
	}
	return all
}

// setsBack says of a check that came out right that it did so only once it had set such a thing back, itself or through a
// function of the page's own like reset(); "" when it hasn't. The person can't do that.
func setsBack(code, html, first string) string {
	var back []string
	for _, l := range lostAtOnce(first) {
		re, err := regexp.Compile(`(?:^|[^\w$])` + regexp.QuoteMeta(l[1]) + `\s*=\s*(?:[\w$.\[\]]+\s*=\s*)*` + l[2] + `\b`)
		if err != nil {
			continue
		}
		does := re.MatchString(code)
		for _, c := range checkCallRe.FindAllStringSubmatch(code, -1) {
			does = does || c[1] == "" && re.MatchString(bodyOf(html, c[2]))
		}
		if does {
			back = append(back, fmt.Sprintf("`%s` back to %s", l[0], l[2]))
		}
	}
	if len(back) == 0 {
		return ""
	}
	return onlySetBack + strings.Join(back, " and ") + ". The page had changed that by itself " +
		"in its first second, before anybody did anything, and the person can't set it back"
}

// holdsUp says of something on a page that it's a pause or a lock: the page sets it to a number or to true, and goes by it in
// a condition (`if (this.safe > 0) return;`). A boat's heading isn't one, and may be set back to begin afresh from there.
func (s script) holdsUp(name string) bool {
	re := setRe(name)
	if re == nil {
		return false
	}
	sets := false
	for _, m := range re.FindAllStringIndex(s.code, -1) {
		is, _, _ := strings.Cut(s.code[m[0]:min(len(s.code), m[0]+120)], "\n")
		sets = sets || pauseSetRe.MatchString(is)
	}
	last := regexp.QuoteMeta(name[strings.LastIndexByte(name, '.')+1:])
	asks := regexp.MustCompile(`(?:^|[^\w$])` + last + `\s*(?:[<>]=?\s*[\d.]+|&&|\|\||$)`)
	for _, m := range ifRe.FindAllStringIndex(s.code, -1) {
		if e := s.shuts(m[1] - 1); sets && e > 0 && asks.MatchString(strings.TrimSpace(s.code[m[1]:e])) {
			return true
		}
	}
	return false
}

var (
	pauseSetRe = regexp.MustCompile(`^[^=;]*[^=;+*/-]=\s*(?:\d*\.?\d*[1-9]\d*|[A-Z][A-Z0-9_]*|true)\s*(?:[;,)}]|$)`)
	ifRe       = regexp.MustCompile(`\bif\s*\(`)
)

// neverRunsOut says of a check that came out right that it had set something back by hand which the page had set meanwhile
// and never lets run out: each with its name, what it was, and what it still was after five seconds. "" for none.
func neverRunsOut(stuck [][3]string, html string) string {
	var all []string
	for _, s := range stuck {
		is := fmt.Sprintf("`%s` back by hand. The page had set that to %s while the check ran, and it never runs out: Chimera waited five seconds for it, and it was %s", s[0], s[1], s[2])
		if set := setOn([]codeFile{{Text: html}}, s[0]); set != "" {
			is += ". It's set on " + set
		}
		all = append(all, is)
	}
	if len(all) == 0 {
		return ""
	}
	return onlySetBack + strings.Join(all, "; and ") + ". Somebody who plays can't set it back, and waiting doesn't help them"
}

// bodyOf is what a function of that name does in a page's scripts, however it's written down ("": there's none).
func bodyOf(html, name string) string {
	re, err := regexp.Compile(`(?m)(?:\bfunction\s+|\b(?:const|let|var)\s+|^\s*(?:async\s+)?)` + regexp.QuoteMeta(name) + `\s*(?:=\s*(?:async\s*)?(?:function\b[^(]*)?)?\([^{};]*\{`)
	if err != nil {
		return ""
	}
	at := re.FindStringIndex(html)
	if at == nil {
		return ""
	}
	open, from := 0, at[1]-1
	for i, c := range []byte(blankScript(html[from:])) {
		if c == '{' {
			open++
		} else if c == '}' {
			if open--; open == 0 {
				return html[from : from+i+1]
			}
		}
	}
	return html[from:]
}
