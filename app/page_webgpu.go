package main

// WebGPU's mistakes, told so that they can be put right (Dec 25 2026). Chrome mentions a WebGPU shader that doesn't
// compile, and a call the graphics chip turns down, only in a warning, and draws nothing: a page with a wrong shader
// "ran with no errors", black. A library that catches such an error says that a "pipeline compilation failed", and not
// why. So page_webgpu.js asks each shader what its compiler says of it, and listens for what the page doesn't catch.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed page_webgpu.js
var webgpuHookJS string

const webgpuMark = "chimera-webgpu:"

// webgpuWords is what page_webgpu.js heard, in words with the wrong line first; "" for any other console message. page is
// the page's own text, to say where in it a line stands.
func webgpuWords(text, page string) string {
	rest, ok := strings.CutPrefix(text, webgpuMark)
	if !ok {
		return ""
	}
	var h struct {
		Name   string `json:"name"`
		More   int    `json:"more"`
		Error  string `json:"error"`
		Lost   string `json:"lost"`
		Shader []struct {
			Line string `json:"line"`
			At   int    `json:"at"`
			Says string `json:"says"`
		} `json:"shader"`
	}
	if json.Unmarshal([]byte(rest), &h) != nil {
		return ""
	}
	switch {
	case len(h.Shader) > 0:
		s := "A WebGPU shader doesn't compile, so nothing it's for is drawn"
		if h.Name != "" {
			s += " (" + inlineCode(h.Name) + ")"
		}
		s += ". In its WGSL"
		for i, w := range h.Shader {
			s += map[bool]string{true: ", ", false: "; in "}[i == 0] + inlineCode(clipLine(w.Line, w.At)) + standsAt(page, strings.TrimSpace(w.Line)) + ": " + strings.TrimRight(strings.TrimSpace(w.Says), ".")
		}
		if h.More > 0 {
			s += fmt.Sprintf(". %s wrong too", countOf(h.More, "more line is", "more lines are"))
		}
		return s + "."
	case h.Error != "": // its first line says what, the next ones where: "While encoding [RenderPassEncoder].Draw(3)."
		var says []string
		for _, l := range strings.Split(h.Error, "\n") {
			if l = strings.TrimRight(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- ")), "."); l != "" && len(says) < 3 {
				says = append(says, l)
			}
		}
		return "The graphics chip turns down what the page asks for by WebGPU: " + strings.Join(says, ". ") + "."
	case h.Lost != "":
		return "The page lost the graphics chip (WebGPU): " + strings.TrimRight(h.Lost, ". \n") + "."
	}
	return ""
}
