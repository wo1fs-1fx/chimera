package main

// A page whose loop starts itself twice (Dec 26 2026). A model wrote a small game whose title screen asked for the next
// frame as it was drawn, and so did the loop that drew it: two frames were asked for in each, then four, then eight. In a
// second half a million were waiting, and the window it was open in stood still. No error comes of that. Chimera's play of
// it ran out of its minute and called the page broken, without a word on what, and the next model changed something else.
//
// So the page's own requestAnimationFrame is watched (page_loops.js): the same function asked for ever more often is such a
// loop, and who asked for it are the places to look at. From then on it's held to one a frame, so that the rest of the
// page is still tried.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed page_loops.js
var loopsHookJS string

// frameWatch is what was seen of a page's frames.
type frameWatch struct {
	Loops []struct {
		Name   string `json:"name"`
		Places []struct {
			By   string `json:"by"` // the function it's in
			URL  string `json:"url"`
			Line int    `json:"line"`
			Col  int    `json:"col"`
		} `json:"places"`
	} `json:"loops"`
	Frames int     `json:"frames"`
	Secs   float64 `json:"secs"` // since the first of them
}

func watchedFrames(ctx context.Context, cc *cdpConn) (w frameWatch) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "JSON.stringify(window.__chimeraLoops || {})", "returnByValue": true, "timeout": 5000})
	if err != nil {
		return w
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) == nil {
		_ = json.Unmarshal([]byte(r.Result.Value), &w)
	}
	return w
}

// loopMultiplies begins what's said of such a loop (quoteLines puts all the lines it names after it).
const loopMultiplies = "its loop starts itself more than once"

// multiplies says which loop it is, and where it's started. "" for a page without one.
func (w frameWatch) multiplies(short func(string) string) string {
	if len(w.Loops) == 0 {
		return ""
	}
	l := w.Loops[0]
	s := loopMultiplies + ", so there's more to do in every frame than in the one before, and after a second or two the page stands still"
	if len(l.Places) == 0 {
		return s
	}
	var at []string
	for _, p := range l.Places {
		where := fmt.Sprintf("(%s, line %d, column %d)", short(p.URL), p.Line, p.Col)
		if p.By != "" {
			where = "in `" + p.By + "` " + where
		}
		at = append(at, where)
	}
	what := "the next frame"
	if l.Name != "" {
		what = "`" + l.Name + "`"
	}
	if len(at) == 1 {
		return s + ": " + what + " is asked for again and again " + at[0] + ". Ask for it once in a frame"
	}
	return s + ": each time, " + what + " is asked for " + andList(at) + ". Leave only one of them"
}

// slowly says that a page that didn't get through its play in time only draws slowly, how slowly, and "" for one that
// doesn't draw frames.
func (w frameWatch) slowly() string {
	if w.Frames < 3 || w.Secs < 2 {
		return ""
	}
	n := float64(w.Frames) / w.Secs
	if n > 12 { // it's something else that takes so long
		return ""
	}
	pace := fmt.Sprintf("%.0f frames a second", n)
	if n > .95 && n < 1.05 {
		pace = "one frame a second"
	} else if n < 2 {
		pace = fmt.Sprintf("%.1f frames a second", n)
	}
	return "it draws very slowly, about " + pace + " in a hidden Chrome, so only a part of it was played"
}
