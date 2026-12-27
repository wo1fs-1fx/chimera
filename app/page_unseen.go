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
	Eye    [3]float64  `json:"eye"`
	Way    [3]float64  `json:"way"`
	Things []viewThing `json:"things"`
	Views  []otherView `json:"views"` // from other places, if something isn't seen
	All    int         `json:"all"`   // how many points the picture has
}

type viewThing struct {
	Name  string     `json:"name"`
	Seen  int        `json:"seen"`
	Where string     `json:"where"`
	At    [3]float64 `json:"at"` // its middle, for one that isn't seen
}

// otherView is the scene from another place: how many points each kind of thing has there.
type otherView struct {
	At   [3]float64     `json:"at"`
	To   [3]float64     `json:"to"`
	Seen map[string]int `json:"seen"`
	Near int            `json:"near"` // what speaks against it: things right before it, and that it's outside of the room the camera is in
}

const (
	viewKinds = 8    // so many different things make a scene of which something can be missed
	viewShare = 3    // and one in three of them has to be in the picture
	viewWell  = 2500 // one in so many of the picture's points, and a thing is seen well
	viewSpeck = 2    // so few points are none, here and in page_unseen.js
	viewFills = 3    // one in so many, and a single kind of thing fills the picture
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

// viewKind is what's known of one kind of thing in a scene.
type viewKind struct {
	name, where string
	at          [3]float64
	points      int
	wanted      bool // asked for by name
}

func (v cameraView) kinds(asked string) (out []*viewKind) {
	names := namesIn(asked)
	for _, t := range v.Things {
		if t.Name == "" {
			continue
		}
		i := slices.IndexFunc(out, func(k *viewKind) bool { return k.name == t.Name })
		if i < 0 {
			i, out = len(out), append(out, &viewKind{name: t.Name, wanted: names.has(t.Name)})
		}
		if k := out[i]; t.Seen > 0 {
			k.points += t.Seen
		} else if k.where == "" {
			k.where, k.at = t.Where, t.At
		}
	}
	last := func(k *viewKind) string { w := thingWords(k.name); return w[len(w)-1] }
	for _, k := range out { // a second crow needn't be seen where the first one is
		k.wanted = k.wanted && (k.points > 0 || !slices.ContainsFunc(out, func(o *viewKind) bool { return o.wanted && o.points > 0 && last(o) == last(k) }))
	}
	return out
}

// better is the place from which most of what was asked for shows, and of the rest: nil when none of those that were tried
// shows more than the camera sees, and all it sees of what was asked for. shows are the kinds one sees from there.
func (v cameraView) better(kinds []*viewKind) (best *otherView, shows int) {
	well := max(v.All/viewWell, 1)
	worth := func(points func(k *viewKind) int) (w float64, wanted, all int) {
		for _, k := range kinds {
			p := points(k)
			if p*viewFills > v.All { // nobody wants to look at a wardrobe's back
				w -= 4
			}
			part := min(float64(p)/float64(well), 1)
			if w += part; k.wanted {
				w += 3 * part
			}
			if p >= well {
				if all++; k.wanted {
					wanted++
				}
			}
		}
		return w, wanted, all
	}
	now, wantedNow, allNow := worth(func(k *viewKind) int { return k.points })
	for i := range v.Views {
		o := &v.Views[i]
		w, wanted, all := worth(func(k *viewKind) int { return o.Seen[k.name] })
		if w -= 2 * float64(o.Near); w <= now || wanted <= wantedNow && all <= allNow ||
			slices.ContainsFunc(kinds, func(k *viewKind) bool { return k.wanted && k.points >= well && o.Seen[k.name] < well }) {
			continue
		}
		best, now, shows = o, w, 0
		for _, k := range kinds {
			if o.Seen[k.name] > viewSpeck {
				shows++
			}
		}
	}
	return best, shows
}

// words says what's missing in the picture, and from where it would show; "" when it's as it should be. asked is what the
// person wrote.
func (v cameraView) words(asked string) string {
	kinds := v.kinds(asked)
	seen, behind := 0, map[string]int{}
	var places []string             // where those that are missed are, in the order they're met
	missed := map[string][]string{} // and which
	for _, k := range kinds {
		if k.points > 0 {
			seen++
			continue
		}
		if by, ok := strings.CutPrefix(k.where, "hidden "); ok {
			behind[by]++
		}
		if k.wanted {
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
	place := func(p [3]float64) string { return fmt.Sprintf("%v, %v, %v", p[0], p[1], p[2]) }
	fmt.Fprintf(&s, "The camera stands at %s and looks along %s. ", place(v.Eye), place(v.Way))
	best, shows := v.better(kinds)
	var still []string // what doesn't show from there either, or from anywhere
	for _, k := range kinds {
		if k.points == 0 && k.wanted && (best == nil || best.Seen[k.name] == 0) {
			still = append(still, fmt.Sprintf("`%s` at %s", k.name, place(k.at)))
		}
	}
	switch {
	case best == nil && len(still) == 0:
		s.WriteString("Move it, or what's in its way, so that they show.")
	case best == nil:
		fmt.Fprintf(&s, "Put them where it sees them: %s now. Or move it, or what's in its way.", andList(still))
	default:
		fmt.Fprintf(&s, "From %s one sees %d of the %d kinds, tried out: camera.position.set(%s); camera.lookAt(%s); (with OrbitControls, controls.target.set(%s) too).", place(best.At), shows, len(kinds), place(best.At), place(best.To), place(best.To))
		if len(still) > 0 {
			fmt.Fprintf(&s, " Still not to be seen from there: %s. Put it where nothing hides it.", andList(still))
		}
	}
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
