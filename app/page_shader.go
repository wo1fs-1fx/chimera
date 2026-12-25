package main

// A shader that doesn't compile, told so that it can be put right (Dec 25 2026). three.js writes a long message for one:
// its material, the compiler's errors with their lines counted in the shader as the graphics chip gets it, and twelve
// lines of it around the first. Cut off as every console error is, it ended right before the line that was wrong: that
// day's models got 26 of them, read the five lines above the mistake, and some needed five replies. So it's told anew:
// the line itself first, what the compiler says of it, and where in the page it stands.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	shaderTypeRe  = regexp.MustCompile(`(?m)^Material Type: *(\S+)`)
	shaderNameRe  = regexp.MustCompile(`(?m)^Material Name: *(\S.*)$`)
	shaderPartRe  = regexp.MustCompile(`(?m)^(VERTEX|FRAGMENT)[ \t]*$`)
	shaderLogRe   = regexp.MustCompile(`(?m)^Program Info Log: *(\S.*)$`)
	glslErrorRe   = regexp.MustCompile(`(?m)^ERROR: \d+:(\d+): (.+)$`)
	glslLineRe    = regexp.MustCompile(`(?m)^[> ] (\d+): (.*)$`)
	glslTwiceRe   = regexp.MustCompile(`^'([^']+)' : (?:function already has a body|redefinition)`)
	glslVectorRe  = regexp.MustCompile(`(\d)-component vector of (float|int|uint|bool)`)
	glslMatrixRe  = regexp.MustCompile(`(\d)X(\d) matrix of float`)
	glslPreciseRe = regexp.MustCompile(`\b(?:high|medium|low)p `)
)

// shaderQuotes is how many of a shader's wrong lines are quoted, shaderCopied from how many names there twice on it's
// taken for a part of three.js's own code put in a second time.
const (
	shaderQuotes = 3
	shaderCopied = 5
)

// shaderWords is what three.js says of a shader that doesn't compile, in fewer words with the wrong lines first; "" for
// any other message. page is the page's own text, to say where in it a line stands.
func shaderWords(text, page string) string {
	if !strings.HasPrefix(text, "THREE.WebGLProgram: Shader Error") {
		return ""
	}
	what := "A shader doesn't compile, so nothing it's for is drawn"
	if m := shaderTypeRe.FindStringSubmatch(text); m != nil {
		what += " (" + aOr(m[1])
		if n := shaderNameRe.FindStringSubmatch(text); n != nil {
			what += " named " + inlineCode(strings.TrimSpace(n[1]))
		}
		what += ")"
	}
	parts := shaderPartRe.FindAllStringSubmatchIndex(text, -1)
	var said []string
	for i, at := range parts {
		body := text[at[1]:]
		if i+1 < len(parts) {
			body = text[at[1]:parts[i+1][0]]
		}
		if s := shaderPart(body, page); s != "" {
			said = append(said, "In its "+strings.ToLower(text[at[2]:at[3]])+" shader"+s)
		}
	}
	if len(said) == 0 {
		m := shaderLogRe.FindStringSubmatch(text)
		if m == nil || strings.Contains(m[1], "is not compiled") {
			return ""
		}
		return strings.Replace(what, "doesn't compile", "doesn't link", 1) + ": " + strings.TrimRight(m[1], ". ") + "."
	}
	return what + ". " + strings.Join(said, " ")
}

// shaderPart is one of its two shaders: the wrong lines, each with what's said of it, to go on after "In its fragment shader".
func shaderPart(body, page string) string {
	lines := map[string]string{}
	for _, m := range glslLineRe.FindAllStringSubmatch(body, -1) {
		lines[m[1]] = strings.TrimSpace(m[2])
	}
	type wrong struct {
		code string
		says []string
	}
	var all []*wrong
	var twice []string
	by := map[string]*wrong{}
	for _, m := range glslErrorRe.FindAllStringSubmatch(body, -1) {
		says := glslSays(m[2])
		if t := glslTwiceRe.FindStringSubmatch(m[2]); t != nil && !contains(twice, t[1]) {
			twice = append(twice, t[1])
		}
		w := by[lines[m[1]]]
		if w == nil {
			w = &wrong{code: lines[m[1]]}
			by[w.code], all = w, append(all, w)
		}
		if !contains(w.says, says) {
			w.says = append(w.says, says)
		}
	}
	copied := len(twice) >= shaderCopied
	var out []string
	left := 0
	for _, w := range all {
		says := w.says
		if copied { // one sentence for all of those
			says = nil
			for _, s := range w.says {
				if !glslTwiceRe.MatchString(s) {
					says = append(says, s)
				}
			}
		}
		switch {
		case len(says) == 0:
		case len(out) >= shaderQuotes:
			left++
		default:
			where := map[bool]string{true: "", false: "Elsewhere in it"}[len(out) == 0] // too far from the first to be shown
			if w.code != "" {
				where = map[bool]string{true: ", ", false: "In "}[len(out) == 0] + inlineCode(clipLine(w.code, 0)) + standsAt(page, w.code)
			}
			out = append(out, where+": "+strings.Join(says[:min(len(says), 3)], "; "))
		}
	}
	if len(out) == 0 && !copied {
		return ""
	}
	s := strings.Join(out, ". ")
	if left > 0 {
		s += fmt.Sprintf(". %s wrong too", countOf(left, "more line is", "more lines are"))
	}
	if copied {
		s += map[bool]string{true: ", ", false: ". Besides, "}[s == ""]
		s += fmt.Sprintf("%d names are there twice ('%s'…): a part of three.js's own shader code, such as #include <common>, is put in a second time", len(twice), strings.Join(twice[:3], "', '"))
	}
	return s + "."
}

// glslSays is the compiler's sentence with its types as one writes them.
func glslSays(s string) string {
	s = glslPreciseRe.ReplaceAllString(strings.TrimSpace(s), "")
	s = glslVectorRe.ReplaceAllStringFunc(s, func(v string) string {
		m := glslVectorRe.FindStringSubmatch(v)
		return map[string]string{"float": "vec", "int": "ivec", "uint": "uvec", "bool": "bvec"}[m[2]] + m[1]
	})
	return glslMatrixRe.ReplaceAllStringFunc(s, func(v string) string {
		m := glslMatrixRe.FindStringSubmatch(v)
		if m[1] == m[2] {
			return "mat" + m[1]
		}
		return "mat" + m[1] + "x" + m[2]
	})
}

// standsAt says on which lines of the page code stands, " (line 231 of the page)"; "" when it doesn't, or too often to help.
func standsAt(page, code string) string {
	if page == "" || len(code) < 4 {
		return ""
	}
	var at, in []string
	for i, l := range strings.Split(page, "\n") {
		switch l = strings.TrimSpace(l); {
		case l == code:
			at = append(at, strconv.Itoa(i+1))
		case len(code) >= 12 && strings.Contains(l, code):
			in = append(in, strconv.Itoa(i+1))
		}
	}
	if len(at) == 0 {
		at = in
	}
	switch {
	case len(at) == 0 || len(at) > 3:
		return ""
	case len(at) == 1:
		return " (line " + at[0] + " of the page)"
	}
	return " (lines " + andList(at) + " of the page)"
}
