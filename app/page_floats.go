package main

// What stands on nothing in a page's 3D scene (Dec 25 2026). The person graded 81 scenes that local models had made,
// without knowing which. One lighthouse got five stars and a note: "Best one but light house is floating". Its tower
// ended 1.4 units over the rock it was meant to stand on. The model had looked at its picture twice and seen nothing, and
// no error tells of such a thing, but it can be measured (page_floats.js). Of 170 pages by local models it says so of
// four: that lighthouse, a cabin over its ice, masts over their water and two walls, and each time it's so.
//
// Whether something should stand is for the person to say, or the model: a stone may well hover over a pedestal. So it's
// no fault of a page that ran, only something that looks off (PageCheck.Hints).

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed page_floats.js
var floatsJS string

// floating is one such thing: what it is and of how many pieces, how large and where, how far down it goes and where what's
// under it ends, and how much of the picture's height it takes up (0 to 1).
type floating struct {
	What  string     `json:"what"`
	N     int        `json:"n"`
	Size  [3]float64 `json:"size"`
	At    [3]float64 `json:"at"`
	Low   float64    `json:"low"`
	On    float64    `json:"on"`
	Over  string     `json:"over"`
	Share float64    `json:"share"`
}

// floatsPlain is from how much of the picture's height on such a thing catches the eye.
const floatsPlain = 0.2

// standsOnNothing is what floats in the scene the page draws now, the largest first.
func standsOnNothing(ctx context.Context, cc *cdpConn) (found []floating) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": floatsJS, "returnByValue": true, "awaitPromise": true, "timeout": 5000})
	if err != nil {
		return nil
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) != nil || json.Unmarshal([]byte(r.Result.Value), &found) != nil {
		return nil
	}
	return found
}

// floatWords tells of them in a sentence or three, "" for none. where says which scene it's about, for whoever isn't told.
func floatWords(found []floating, where string) string {
	if len(found) == 0 {
		return ""
	}
	one := func(f floating) string {
		s := f.What
		if f.N > 1 {
			s += fmt.Sprintf(" with what's joined to it (%d pieces)", f.N)
		}
		return s + fmt.Sprintf(", %v × %v × %v units, around %v, %v, %v: its lowest point is at y = %v, and what's under it (%s) ends at y = %v", f.Size[0], f.Size[1], f.Size[2], f.At[0], f.At[1], f.At[2], f.Low, f.Over, f.On)
	}
	if len(found) == 1 {
		return fmt.Sprintf("Something%s stands on nothing: %s. It touches nothing else either. If it isn't meant to float, lower it by %.2g.", where, one(found[0]), found[0].Low-found[0].On)
	}
	var s []string
	for _, f := range found[:min(len(found), 3)] {
		s = append(s, one(f))
	}
	if n := len(found) - len(s); n > 0 {
		s = append(s, fmt.Sprintf("and %d more", n))
	}
	return fmt.Sprintf("%d things%s stand on nothing: %s. They touch nothing else either. If they aren't meant to float, lower each by the difference.", len(found), where, strings.Join(s, "; "))
}

// hints is what looks off in the scene without being wrong for sure, for the play of a page: only what's plain to see.
func (v threeLook) hints() (off []string) {
	var plain []floating
	for _, f := range v.Floats {
		if f.Share >= floatsPlain {
			plain = append(plain, f)
		}
	}
	if s := floatWords(plain, " in its 3D scene"); s != "" {
		off = append(off, s)
	}
	if s := v.Wedged.words(" of its 3D scene"); s != "" {
		off = append(off, s)
	}
	return off
}
