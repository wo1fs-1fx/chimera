package main

// A colour with a word in it. Qwen 4 now and then writes "#2b3category" or "#4a3venue" where it meant a colour: on 11
// of its 676 pages, and no other model here does it (Dec 26 2026). A browser and three.js pass over such a colour, so a
// stone in a night scene stands there in plain white, and nothing says why. As a number, 0x2c3murky, it's worse: the whole
// script doesn't run. Its beginning is right, and what's missing can
// be guessed: a colour's third part mostly goes on as the second went from the first. Over 11,698 colours of that model
// the guess was off by 11 of 255 in the middle, which nobody sees.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	// slippedColourRe finds one: three proper digits at least, and then a word.
	slippedColourRe = regexp.MustCompile(`#([0-9a-fA-F]{3,8})[g-zG-Z][\w-]*|\b0x([0-9a-fA-F]{3,8})[g-zG-Z]\w*`)
	// colourKeyRe and colourBesideRe are what stands before one where a colour belongs: a name that says so ("color: ",
	// "new THREE.Color(", "border: 1px solid "), or a proper colour right before it in a list. So "#100daysofcode",
	// "#3dart" and a link to a place on the page stay as they are.
	colourKeyRe    = regexp.MustCompile("(?i)(?:colou?r|background|border|fill|stroke|outline|shadow|emissive|specular|tint|shade|fog|sky|horizon|--\\w)[\\w-]*[\"']?\\s*[:=(]\\s*(?:[\\d.]+\\s*,\\s*)?[^;{},\"'`#()]*[\"'`]?$")
	colourBesideRe = regexp.MustCompile("[\"'`]#[0-9a-fA-F]{6}[\"'`]\\s*[,:]\\s*[\"'`]$")
	// colourNextRe is a proper colour right after it.
	colourNextRe = regexp.MustCompile("^[\"'`]\\s*[,:]\\s*[\"'`]#[0-9a-fA-F]{6}[\"'`]")
	colourRe     = regexp.MustCompile(`^[^#\n]{0,60}?(?:#|\b0x)([0-9a-fA-F]{6})\b`)
)

// mendReplySlips does that to a finished reply, before its page is played, and says so under it. The same goes for a
// clock that's asked twice (page_clock.go).
func (g *GenManager) mendReplySlips(gen *generation) {
	content, thinking, _ := gen.Snapshot()
	mended, said := mendColours(content)
	mended, clocks := mendClocks(mended)
	if said == nil && clocks == nil {
		return
	}
	failed := ""
	if gen.edit != nil { // later turns send the page as it is now, not the edits that brought such a colour in (page_edit.go)
		gen.mu.Lock()
		gen.edit.edits, failed = "", gen.edit.failed
		gen.mu.Unlock()
	}
	gen.emit(genEvent{Type: "replay", Content: mended, Thinking: thinking, EditsFailed: failed})
	switch {
	case len(said) > 1:
		gen.addNote("Some colours had words in them, so Chimera put them right: " + andList(said) + ".")
	case len(said) == 1:
		gen.addNote("A colour had a word in it, so Chimera put it right: " + said[0] + ".")
	}
	if clocks != nil {
		gen.addNote(clockTold(clocks))
	}
}

// mendColours puts such colours right in a reply's code blocks, and says which: "“#2b3category” is #2b3c4d now".
func mendColours(content string) (string, []string) {
	if !slippedColourRe.MatchString(content) {
		return content, nil
	}
	lines := strings.Split(content, "\n")
	code, words := inFences(lines)
	var said []string
	told := map[string]bool{}
	for _, i := range code {
		line, out, from := lines[i], "", 0
		for _, m := range slippedColourRe.FindAllStringSubmatchIndex(line, -1) {
			old, before, after := line[m[0]:m[1]], line[:m[0]], line[m[1]:]
			mark, digits, its := "#", m[2:4], false
			if m[2] >= 0 {
				its = colourKeyRe.MatchString(before) || colourBesideRe.MatchString(before) || colourNextRe.MatchString(after)
			} else { // no number is written like that, but for a big one (0x1ffn); what stands in quotes is none
				mark, digits, its = "0x", m[4:6], old != "0x"+line[m[4]:m[5]]+"n" && strings.TrimRight(before, "\"'`") == before
			}
			colour := meantColour(words, old)
			if colour == "" && its {
				colour = guessedColour(line[digits[0]:digits[1]])
			}
			if colour == "" {
				continue
			}
			out += line[from:m[0]] + mark + colour
			from = m[1]
			if !told[old] {
				told[old] = true
				said = append(said, fmt.Sprintf("“%s” is %s%s now", old, mark, colour))
			}
		}
		lines[i] = out + line[from:]
	}
	if said == nil {
		return content, nil
	}
	return strings.Join(lines, "\n"), said
}

// inFences are the lines of a reply that stand in its code blocks, by their numbers, and the words outside them.
func inFences(lines []string) (code []int, words string) {
	fence := ""
	for i, line := range lines {
		if m := picFenceOpenRe.FindStringSubmatch(line); m != nil && (fence == "" || strings.HasPrefix(m[2], fence) && strings.TrimSpace(line) == m[2]) {
			fence = map[bool]string{true: m[2]}[fence == ""]
		} else if fence != "" {
			code = append(code, i)
		} else {
			words += line + "\n"
		}
	}
	return code, words
}

// meantColour is the one its model says it meant, when it has seen it itself: "change `#2b3category` to `#2b3550`" stood
// under one of these scenes.
func meantColour(words, old string) string {
	_, after, ok := strings.Cut(words, old)
	if m := colourRe.FindStringSubmatch(after); ok && m != nil {
		return m[1]
	}
	return ""
}

// guessedColour is the six digits a colour was going to have, from the three or more it begins with.
func guessedColour(digits string) string {
	if len(digits) >= 6 {
		return digits[:6]
	}
	if len(digits) == 3 {
		digits += "a"
	}
	r, _ := strconv.ParseInt(digits[:2], 16, 32)
	g, _ := strconv.ParseInt(digits[2:4], 16, 32)
	return fmt.Sprintf("%s%02x", digits[:4], max(0, min(255, 2*g-r)))
}
