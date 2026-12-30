package main

// Where a number that isn't one came from (Dec 25 2026, from an afternoon of 3D scenes). A page's scene held "an unnamed
// Group" whose place, turn or size wasn't a number. That was all its model heard, nine replies long, and it never found
// the line. So when a scene holds such a thing, the page is opened a second time with an eye on every place, turn, size
// and corner (page_nan.js): the first one that's given something that's no number tells which line of the page did it.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

//go:embed page_nan.js
var nanTrapJS string

//go:embed page_nan_who.js
var nanWhoJS string

// nanWait is how long the second opening is given to show what the first one did.
const nanWait = 9 * time.Second

type nanLine struct {
	File string `json:"file"` // "" for the page itself
	Line int    `json:"line"`
	Text string `json:"text"`
}

// nanThing is one thing in the scene that has no place, turn or size, or a shape with corners that aren't anywhere.
type nanThing struct {
	Camera bool      `json:"camera"`
	Part   string    `json:"part"` // position, rotation, quaternion or scale
	Keys   []string  `json:"keys"` // its x, y, z, w
	Lens   []string  `json:"lens"`
	Shape  string    `json:"shape"`
	Total  int       `json:"corners"`
	Bad    int       `json:"bad"`
	First  int       `json:"first"`
	Axes   []string  `json:"axes"`
	Made   []string  `json:"made"` // what a ready-made shape was given that's no number
	Was    string    `json:"was"`  // NaN, undefined, Infinity …
	Drawn  int       `json:"drawn"`
	How    string    `json:"how"`  // corners: written one by one, given with the shape, or there when it was marked as changed
	At     []nanLine `json:"at"`   // the page's lines that did it, the innermost first
	Gone   bool      `json:"gone"` // nothing in the scene is like that now: this is the first corner that ever was
}

type nanWhence struct {
	Things []nanThing `json:"things"`
	More   int        `json:"more"`
}

// wrongNumbers says whether the scene holds something that can't be drawn for that.
func (v threeLook) wrongNumbers() bool { return v.Lost || v.NaNs > 0 }

// radiusNaN is three.js's own word for a shape like that, when the scene's few corners looked at were all right.
func radiusNaN(s string) bool { return strings.Contains(s, "Computed radius is NaN") }

// whenceNaN opens the page at url again and says in a sentence or two which of its lines gave the scene its first wrong
// number, "" when that doesn't show.
func whenceNaN(ctx context.Context, cc *cdpConn, url string) string {
	res, err := cc.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": nanTrapJS})
	if err != nil {
		return ""
	}
	var id struct {
		Identifier string `json:"identifier"`
	}
	_ = json.Unmarshal(res, &id)
	defer func() {
		_, _ = cc.call(ctx, "Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": id.Identifier})
	}()
	_, _ = cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "localStorage.clear(); sessionStorage.clear()"}) // it's to begin as it did the first time
	if _, err := cc.call(ctx, "Page.navigate", map[string]any{"url": url}); err != nil {
		return ""
	}
	for end := time.Now().Add(nanWait); time.Now().Before(end) && ctx.Err() == nil; {
		time.Sleep(250 * time.Millisecond)
		res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": nanWhoJS, "returnByValue": true, "awaitPromise": true, "timeout": 4000})
		if err != nil {
			return ""
		}
		var r struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		var w nanWhence
		if json.Unmarshal(res, &r) == nil && json.Unmarshal([]byte(r.Result.Value), &w) == nil && len(w.Things) > 0 {
			return w.words()
		}
	}
	return ""
}

func (w nanWhence) words() string {
	var out []string
	for _, t := range w.Things {
		if s := t.words(); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return ""
	}
	if w.More > 0 {
		out = append(out, countOf(w.More, "more thing is", "more things are")+" like that.")
	}
	return strings.Join(out, " ") + " Look at what that's worked out from: a name without a value, 0 / 0 or the root of a negative number gives no number."
}

func (t nanThing) words() string {
	when := "as the scene is built"
	if t.Drawn > 0 {
		when = "while it runs"
	}
	if t.Gone {
		if at := t.at(); at != "" {
			which := ""
			if t.Total > 0 {
				which = fmt.Sprintf(" (corner %d of %s)", t.First, fmtNum(t.Total))
			}
			return map[string]string{"wrote": "The first of them" + which + " is written " + when + ", on ", "changed": "The first of them" + which + " is there " + when + ", when they're marked as changed on ", "gave": "The first of them" + which + " is there " + when + ", when its shape gets them on "}[t.How] + at + "."
		}
		return ""
	}
	was := firstNonEmpty(t.Was, "NaN")
	if t.Shape != "" {
		s := fmt.Sprintf("%s of the %s corners of a %s", fmtNum(t.Bad), fmtNum(t.Total), t.Shape)
		if t.Bad == t.Total {
			s = fmt.Sprintf("None of the %s corners of a %s is anywhere", fmtNum(t.Total), t.Shape)
		} else if t.Bad == 1 {
			s += " isn't anywhere"
		} else {
			s += " aren't anywhere"
		}
		s += fmt.Sprintf(" (no number for %s, the first is corner %d)", andList(t.Axes), t.First)
		if len(t.Made) > 0 {
			s += ", since it was made with " + andList(t.Made)
		}
		if at := t.at(); at != "" {
			s += map[string]string{"wrote": ". They're written " + when + ", on ", "changed": ". They're like that when they're marked as changed, on ", "gave": ". It got them " + when + ", on "}[t.How] + at
		}
		return s + "."
	}
	if len(t.Lens) > 0 {
		return "`camera." + strings.Join(t.Lens, "` and `camera.") + "`."
	}
	if t.Part == "" || len(t.Keys) == 0 {
		return ""
	}
	name := t.Part + "." + t.Keys[0]
	if n := len(t.Keys); n > 1 { // rotation.x, .y and .z
		name = t.Part + "." + strings.Join(t.Keys[:n-1], ", .") + " and ." + t.Keys[n-1]
	}
	if t.Camera {
		name = "camera." + name
	}
	at := t.at()
	if at == "" {
		return fmt.Sprintf("`%s` %s %s.", name, map[bool]string{true: "is", false: "are"}[len(t.Keys) == 1], was)
	}
	return fmt.Sprintf("`%s` %s set to %s %s, on %s.", name, map[bool]string{true: "is", false: "are"}[len(t.Keys) == 1], was, when, at)
}

// at names the line, and the one that called it when that's another.
func (t nanThing) at() string {
	one := func(l nanLine) string {
		s := fmt.Sprintf("line %d", l.Line)
		if l.File != "" {
			s += " of `" + l.File + "`"
		}
		if l.Text != "" {
			s += ": " + inlineCode(l.Text)
		}
		return s
	}
	if len(t.At) == 0 {
		return ""
	}
	s := one(t.At[0])
	for _, l := range t.At[1:] {
		if l.Line != t.At[0].Line || l.File != t.At[0].File {
			return s + " (called from " + one(l) + ")"
		}
	}
	return s
}
