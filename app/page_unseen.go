package main

// What the camera of a scene doesn't see (Dec 26 2026). A small model filled a wizard's workshop with 53 pieces, each in a
// good place, and stood its camera behind the front wall: all one saw was stone, and the check said that the page ran. In
// another the cat that was asked for lay behind the camera. A model can't tell without looking, and most small ones don't
// look. So the play of a page whose things come from the kit of /atmosphere (glb() in air-kit.js) finds out which of them are
// in the picture, and says of those that were asked for by name and aren't, where they are; and it says so when hardly any
// of all the things is. It's a hint: the page ran. A camera that moves is left alone, and so is a game.
//
// Told only what's missing, models did nothing right. Told a better place for the camera, tried out here, they had it in the
// picture, and twice a worse picture: the place was behind the market, or forty meters away. A camera is where it is for a
// reason. So what's missing is moved to where the picture has room for it, which is tried out as well, and told by numbers
// that stand in the page like that (atWords): five scenes of five were mended in one step (Dec 27 2026).

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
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
	At    [3]float64 `json:"at"` // for one that isn't seen: its position, as the page gives it
	// Spot is where it would show, tried out (nil: no such place was found). It's known of the first of its kind.
	Spot *[3]float64 `json:"spot"`
	On   string      `json:"on"`  // what the kit has put it on, from where At is measured then
	Off  bool        `json:"off"` // Spot isn't on that any more, and is a place in the scene
	// Along is what it stands on, if it shows once that's moved to its own Spot.
	Along string `json:"along"`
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
	viewLarge = 40   // one in so many, and it needn't be larger; half as wide and high as now is a quarter of the points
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
	first       viewThing // of those that aren't seen
	points      int
	wanted      bool // asked for by name
}

// atWords is a place as a person says it, by its axes: a page may keep a thing's place as two numbers or three, and a small
// model that was told three wrote them all where two belong (Dec 27 2026). high says the height even if it's the ground.
func atWords(p [3]float64, high bool) string {
	if high || math.Abs(p[1]) >= 0.05 {
		return fmt.Sprintf("x %v, y %v, z %v", p[0], p[1], p[2])
	}
	return fmt.Sprintf("x %v, z %v", p[0], p[2])
}

// moves says where to put it so that it shows, and from where.
func (k *viewKind) moves() string {
	from, to := k.first.At, *k.first.Spot
	switch {
	case k.first.Off:
		return fmt.Sprintf("`%s` off `%s` to %s (so without `on`, and added to the scene like the others)", k.name, k.first.On, atWords(to, true))
	case k.first.On != "":
		return fmt.Sprintf("`%s` on `%s` from at: [%v, %v] to at: [%v, %v]", k.name, k.first.On, from[0], from[2], to[0], to[2])
	}
	high := math.Abs(from[1]-to[1]) >= 0.05
	return fmt.Sprintf("`%s` from %s to %s", k.name, atWords(from, high), atWords(to, high))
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
			k.where, k.first = t.Where, t
		}
	}
	last := func(k *viewKind) string { w := thingWords(k.name); return w[len(w)-1] }
	for _, k := range out { // a second crow needn't be seen where the first one is
		k.wanted = k.wanted && (k.points > 0 || !slices.ContainsFunc(out, func(o *viewKind) bool { return o.wanted && o.points > 0 && last(o) == last(k) }))
	}
	return out
}

// better is the place from which most of what was asked for shows, and of the rest: nil when none of those that were tried
// shows more than the camera sees, and all it sees of what was asked for, about as large: from forty meters away one sees a
// whole market, as a row of dots (Dec 26 2026). shows are the kinds one sees from there.
func (v cameraView) better(kinds []*viewKind) (best *otherView, shows int) {
	well := max(v.All/viewWell, 1)
	worth := func(points func(k *viewKind) int) (w float64, all int) {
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
				all++
			}
		}
		return w, all
	}
	now, allNow := worth(func(k *viewKind) int { return k.points })
	for i := range v.Views {
		o := &v.Views[i]
		w, all := worth(func(k *viewKind) int { return o.Seen[k.name] })
		found := slices.ContainsFunc(kinds, func(k *viewKind) bool { return k.wanted && k.points == 0 && o.Seen[k.name] >= well })
		if w -= 2*float64(o.Near) + 3*v.turned(o); w <= now || !found && all <= allNow*3/2 ||
			slices.ContainsFunc(kinds, func(k *viewKind) bool {
				return k.wanted && k.points >= well && o.Seen[k.name] < max(well, min(k.points, v.All/viewLarge)/4)
			}) {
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

// turned is how far another view is turned from the camera's: 0 is the same way, 1 a right angle, 2 the opposite way, from
// where one sees the backs of all that was made to face the camera.
func (v cameraView) turned(o *otherView) float64 {
	var dot, a, b float64
	for i := range o.To {
		d := o.To[i] - o.At[i]
		dot, a, b = dot+d*v.Way[i], a+d*d, b+v.Way[i]*v.Way[i]
	}
	if a*b == 0 {
		return 0
	}
	return 1 - dot/math.Sqrt(a*b)
}

// words says what's missing in the picture, and where to put it, or from where it would show; "" when it's as it should be.
// asked is what the person wrote.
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
	var put, open, still []string  // what has a place in the picture, what hasn't, and what the other place doesn't show either
	along := map[string][]string{} // what comes into it with what it stands on, which needn't be asked for
	for _, k := range kinds {
		if a := k.first.Along; k.points == 0 && k.wanted && a != "" {
			along[a] = append(along[a], "`"+k.name+"`")
		}
	}
	for _, k := range kinds {
		if with := along[k.name]; k.points == 0 && k.first.Spot != nil && with != nil {
			put = append(put, k.moves()+", with "+andList(with)+" on it")
			continue
		} else if k.points > 0 || !k.wanted || k.first.Along != "" {
			continue
		}
		at := fmt.Sprintf("`%s` at %s", k.name, atWords(k.first.At, false))
		if k.first.On != "" {
			at = fmt.Sprintf("`%s` on `%s`", k.name, k.first.On)
		}
		if k.first.Spot != nil {
			put = append(put, k.moves())
		} else {
			open = append(open, at)
		}
		if best != nil && best.Seen[k.name] <= viewSpeck {
			still = append(still, at)
		}
	}
	// A camera that's moved makes another picture: what's missed comes into this one, if it can and the rest is there.
	if best != nil && (seen*2 < len(kinds) || len(open) > len(put)) {
		fmt.Fprintf(&s, "From %s one sees %d of the %d kinds, tried out: camera.position.set(%s); camera.lookAt(%s); (with OrbitControls, controls.target.set(%s) too).", place(best.At), shows, len(kinds), place(best.At), place(best.To), place(best.To))
		if len(still) > 0 {
			fmt.Fprintf(&s, " Still not to be seen from there: %s. Put it where nothing hides it.", andList(still))
		}
		return s.String()
	}
	if len(put) > 0 {
		it := "it"
		if len(put) > 1 {
			it = "them"
		}
		fmt.Fprintf(&s, "Leave the camera as it is, and move %s: tried out, one sees %s there.", strings.Join(put, "; "), it)
	}
	if len(open) > 0 {
		fmt.Fprintf(&s, " Put %s where nothing hides it.", andList(open))
	}
	if len(put)+len(open) == 0 {
		s.WriteString("Move it, or what's in its way, so that they show.")
	}
	return strings.ReplaceAll(s.String(), "  ", " ")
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
