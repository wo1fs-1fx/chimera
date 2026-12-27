package main

// What the camera of a scene doesn't see (Dec 26 2026). A small model filled a wizard's workshop with 53 pieces, each in a
// good place, and stood its camera behind the front wall: all one saw was stone, and the check said that the page ran. In
// another the cat that was asked for lay behind the camera. A model can't tell without looking, and most small ones don't
// look. So the play of a page whose things come from the kit of /atmosphere (glb() in air-kit.js) finds out which of them are
// in the picture, and says of those that were asked for by name and aren't, where they are; and it says so when hardly any
// of all the things is. It's a hint: the page ran. A camera that moves is left alone, and so is a game.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

//go:embed page_unseen.js
var unseenJS string

// cameraView is what the camera of a page's scene sees of its things: where it stands, which way it looks, and each thing,
// by the name of its file, with how many points of the picture are of it and, if none, where it is.
type cameraView struct {
	Eye    [3]float64 `json:"eye"`
	Way    [3]float64 `json:"way"`
	Things []struct {
		Name  string `json:"name"`
		Seen  int    `json:"seen"`
		Where string `json:"where"`
	} `json:"things"`
}

const (
	viewKinds = 8 // so many different things make a scene of which something can be missed
	viewShare = 3 // and one in three of them has to be in the picture
)

func whatItSees(ctx context.Context, cc *cdpConn) (v cameraView) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": unseenJS, "returnByValue": true, "awaitPromise": true, "timeout": 15000})
	if err != nil {
		return v
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) == nil {
		_ = json.Unmarshal([]byte(r.Result.Value), &v)
	}
	return v
}

// words says what's missing in the picture, "" when it's as it should be. asked is what the person wrote.
func (v cameraView) words(asked string) string {
	type kind struct {
		name, where string
		seen        bool
	}
	var kinds []*kind
	for _, t := range v.Things {
		if t.Name == "" {
			continue
		}
		i := slices.IndexFunc(kinds, func(k *kind) bool { return k.name == t.Name })
		if i < 0 {
			i, kinds = len(kinds), append(kinds, &kind{name: t.Name})
		}
		if k := kinds[i]; t.Seen > 0 {
			k.seen = true
		} else if k.where == "" {
			k.where = t.Where
		}
	}
	names := namesIn(asked)
	seen, behind := 0, map[string]int{}
	var places []string             // where those that are missed are, in the order they're met
	missed := map[string][]string{} // and which
	for _, k := range kinds {
		if k.seen {
			seen++
			continue
		}
		if by, ok := strings.CutPrefix(k.where, "hidden "); ok {
			behind[by]++
		}
		if names.has(k.name) {
			if missed[k.where] == nil {
				places = append(places, k.where)
			}
			missed[k.where] = append(missed[k.where], "`"+k.name+"`")
		}
	}
	few := len(kinds) >= viewKinds && seen*viewShare < len(kinds)
	if !few && len(places) == 0 {
		return ""
	}
	var s strings.Builder
	if few {
		fmt.Fprintf(&s, "Of the %d different 3D models it places its camera sees %d. ", len(kinds), seen)
		for by, n := range behind {
			if 2*n >= len(kinds)-seen {
				fmt.Fprintf(&s, "Most of the others are %s. ", by)
			}
		}
	}
	if len(places) > 0 {
		for i, p := range places {
			places[i] = andList(missed[p]) + " (" + p + ")"
		}
		fmt.Fprintf(&s, "Asked for and placed, but not in its picture: %s. ", strings.Join(places, "; "))
	}
	fmt.Fprintf(&s, "The camera stands at %v, %v, %v and looks along %v, %v, %v. Move it, or what's in its way, so that they show.", v.Eye[0], v.Eye[1], v.Eye[2], v.Way[0], v.Way[1], v.Way[2])
	return s.String()
}

// missed adds to what's off in a page what its camera doesn't see and should.
func (pc *PageCheck) missed(asked string) {
	if s := pc.view.words(asked); s != "" {
		pc.Hints = append(pc.Hints, s)
	}
}

// namedThings are the things a text speaks of: its words, each alone and joined with the next one, in the singular.
type namedThings map[string]bool

func namesIn(text string) namedThings {
	out := namedThings{}
	last := ""
	for _, w := range thingWords(text) {
		out[w] = true
		if last != "" {
			out[last+w] = true
		}
		last = w
	}
	return out
}

// has says whether a file's name is that of one of them: "old-oak_desk2" is a desk.
func (n namedThings) has(name string) bool {
	w := thingWords(name)
	if len(w) == 0 {
		return false
	}
	return n[w[len(w)-1]] || n[strings.Join(w, "")]
}

// thingWords are a text's words in small letters and in the singular, without numbers.
func thingWords(text string) []string {
	w := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return (r < 'a' || r > 'z') && r != '\'' })
	out := w[:0]
	for _, s := range w {
		s = strings.TrimSuffix(strings.Trim(s, "'"), "'s")
		if t, ok := strings.CutSuffix(s, "ves"); ok && len(t) > 2 { // shelves, wolves
			s = t + "f"
		} else {
			s = pictureSingular(s)
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
