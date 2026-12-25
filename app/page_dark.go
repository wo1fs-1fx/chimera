package main

// Why the picture of a page's 3D scene is black, burnt out or all one colour (Dec 25 2026, from a night in which seven
// models made the same six scenes). Twelve of 42 pages ended black, eight of them without an error that said why.
// One had drawn its knight under a burning sun, on a canvas it never put into the page. Another's scene was brightly lit,
// but one wrong letter in a loop had left the glass of its flower without normals: 0.3% of its points weren't numbers,
// the glow spread those over the whole picture, and its model turned the lights up and down for its last quarter of an
// hour. A third looked at black 22 times and wrote light meters of its own, which were broken too.
//
// All of it can be measured. page_dark.js follows one frame of the page's own, draw by draw, and then draws the scene a
// few other ways; what it finds is told here, with what would put it right.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed page_dark.js
var darkJS string

// nothingSeen is what a screenshot is like in which hardly anything can be seen: "black", "dark" (all but a fiftieth of it
// is as good as black), "one colour" or "pale" (half of it white, or nearly). It's "" for one with something in it. A
// title of a few letters is nothing.
func nothingSeen(img image.Image) string {
	light := lightIn(img)
	if len(light) == 0 {
		return ""
	}
	slices.Sort(light)
	at := func(q float64) int { return light[min(len(light)-1, int(q*float64(len(light))))] }
	switch {
	case at(.995) <= 20:
		return "black"
	case at(.98) <= 20:
		return "dark"
	case at(.98)-at(.02) <= 10:
		return "one colour"
	case at(.5) >= 200:
		return "pale"
	}
	return ""
}

// lightIn is how light a picture is at every fourth point across and down, 0 to 255.
func lightIn(img image.Image) (light []int) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			light = append(light, int((299*r+587*g+114*bl)/1000>>8))
		}
	}
	return light
}

// comesUp says whether a page in which nothing was seen is getting lighter: some fade in slowly, and are right to.
func comesUp(ctx context.Context, cc *cdpConn, was image.Image, since time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(1500*time.Millisecond - time.Since(since)):
	}
	res, err := cc.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
	var r struct {
		Data []byte `json:"data"` // (base64, as JSON has it)
	}
	if err != nil || json.Unmarshal(res, &r) != nil {
		return false
	}
	now := decoded(r.Data)
	return now != nil && lighter(was, now)
}

func lighter(was, now image.Image) bool {
	mean := func(img image.Image) float64 {
		sum, all := 0, lightIn(img)
		for _, l := range all {
			sum += l
		}
		return float64(sum) / float64(max(len(all), 1))
	}
	a, b := mean(was), mean(now)
	return b > 1.2*a && b > a+.8
}

// lightOf is how light a picture is, or the part of it that has things on it: 0 is black and 1 white, before a screen
// makes the dark tones lighter (seenAs).
type lightOf struct {
	Mean float64 `json:"mean"`
	Mid  float64 `json:"mid"`
	Top  float64 `json:"top"`  // the lightest 2% begins there
	Peak float64 `json:"peak"` // and the lightest thousandth
	Bad  int     `json:"bad"`  // points that aren't numbers
	All  int     `json:"all"`
}

type darkStep struct { // one draw of a frame
	What   string `json:"what"`
	Main   bool   `json:"main"`   // the scene itself
	Glow   bool   `json:"glow"`   // one of UnrealBloomPass's own pictures
	Screen bool   `json:"screen"` // on the canvas
	lightOf
}

type darkThing struct { // a material, and the things made of it
	Type    string   `json:"type"`
	Shape   string   `json:"shape"`
	Name    string   `json:"name"`
	N       int      `json:"n"`
	Points  int      `json:"points"`
	Many    int      `json:"many"`  // instances
	Own     bool     `json:"own"`   // with GLSL of the page's
	Added   bool     `json:"added"` // its light is added to what's behind it
	Corners int      `json:"corners"`
	Flat    int      `json:"flat"`  // corners whose normal has no length
	NaN     int      `json:"nan"`   // and whose place or normal isn't a number
	Loose   int      `json:"loose"` // and that are in no triangle
	Light   *lightOf `json:"light"` // the picture without it
}

type darkKinds struct { // how many of its things are made of what
	All   int `json:"all"`
	Metal int `json:"metal"` // with nothing to mirror
	Glass int `json:"glass"` // with nothing around it to show
	Black int `json:"black"`
	Own   int `json:"own"`   // drawn by GLSL of the page's
	Plain int `json:"plain"` // in a colour that needs no light
}

type darkLook struct {
	Loose  bool       `json:"loose"`  // the canvas isn't in the page
	Hidden string     `json:"hidden"` // why it doesn't show there
	Over   string     `json:"over"`   // what lies over it, and its colour
	Size   []int      `json:"size"`   // it, and the window
	Steps  []darkStep `json:"steps"`
	Alone  *lightOf   `json:"alone"`  // the scene, without the page's effects
	Fill   *float64   `json:"fill"`   // how much of the picture has things on it
	Things *lightOf   `json:"things"` // and how light those are
	Place  *struct {
		All    int        `json:"all"`
		Inside int        `json:"inside"` // of them, how many are in the camera's view, or partly
		At     [3]float64 `json:"at"`
		Eye    [3]float64 `json:"eye"`
		Size   float64    `json:"size"`
		Far    float64    `json:"far"`
		Off    int        `json:"off"` // degrees away from where the camera looks
		Reach  float64    `json:"reach"`
	} `json:"place"`
	Wall *struct { // the middle of the picture is one flat thing, much nearer than most of the scene
		Far   float64 `json:"far"`
		Share float64 `json:"share"`
	} `json:"wall"`
	Fog *struct {
		Exp     bool    `json:"exp"`
		Density float64 `json:"density"`
		Near    float64 `json:"near"`
		Far     float64 `json:"far"`
	} `json:"fog"`
	Clear  *lightOf   `json:"clear"` // without the fog
	Times  float64    `json:"times"` // its lights times this
	Lit    *lightOf   `json:"lit"`
	Even   *lightOf   `json:"even"` // with one more light that reaches everything, an AmbientLight of 3
	Lamps  int        `json:"lamps"`
	Lights []struct { // the strongest, those that are alike together
		N     int     `json:"n"`
		Type  string  `json:"type"`
		Power float64 `json:"power"`
		Ends  float64 `json:"ends"`
		Away  float64 `json:"away"`
	} `json:"lights"`
	Kinds darkKinds   `json:"kinds"`
	Bare  *lightOf    `json:"bare"` // its background is white
	Past  bool        `json:"past"` // it was measured where white isn't the most there is
	Who   []darkThing `json:"who"`
}

// whyDark says why the picture of the page's 3D scene shows hardly anything (kind: nothingSeen's, of img, taken just now),
// and whether that's a fault of the page: "" when the page draws no scene, or its canvas is only a part of it.
func whyDark(ctx context.Context, cc *cdpConn, kind string, img image.Image) (why string, fault bool) {
	began := time.Now()
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": darkJS, "returnByValue": true, "awaitPromise": true, "timeout": 9000})
	if err != nil {
		return "", false
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	var d darkLook
	if json.Unmarshal(res, &r) != nil || json.Unmarshal([]byte(r.Result.Value), &d) != nil || d.Alone == nil {
		return "", false
	}
	if why, fault = d.why(kind); fault && kind != "pale" && comesUp(ctx, cc, img, began) {
		return "It's getting lighter, so it may only be fading in: look again with a longer wait_seconds.", false
	}
	return why, fault && kind != "dark"
}

// darkWords is what a page's check says of it.
func darkWords(kind, why string) string {
	if kind == "pale" {
		return why
	}
	s := "Its picture is nearly all " + kind + "."
	if kind == "dark" {
		s = "Its picture is very dark."
	}
	if why != "" {
		s += " Why, as measured: " + why
	}
	return s
}

// seenAs is a light as the screen shows it, in parts of a hundred of white.
func seenAs(l float64) string {
	return fmt.Sprintf("%.0f%% of white", 100*math.Pow(min(max(l, 0), 1), 1/2.2))
}

func (d darkLook) why(kind string) (string, bool) {
	if len(d.Size) == 4 && !d.Loose && d.Hidden == "" && float64(d.Size[0]*d.Size[1]) < .5*float64(d.Size[2]*d.Size[3]) {
		return "", false
	}
	if kind == "pale" {
		return d.whyPale()
	}
	if d.Loose {
		return "The scene is drawn, but on a canvas that isn't in the page, so nobody sees it. Put it there once: document.body.appendChild(renderer.domElement).", true
	}
	if d.Hidden != "" {
		return "The scene is drawn, but its canvas doesn't show: " + d.Hidden + ".", true
	}
	if s := d.broken(); s != "" {
		return s, true
	}
	scene := d.Alone
	if d.Things != nil && d.Fill != nil && *d.Fill >= .003 {
		scene = d.Things
	}
	if scene.Peak >= .05 && scene.Top >= .02 { // light enough by itself
		i := slices.IndexFunc(d.Steps, func(s darkStep) bool { return s.Main })
		if i >= 0 {
			was := d.Steps[i]
			for _, s := range d.Steps[i+1:] {
				if s.Glow {
					continue
				}
				if was.Peak >= .05 && s.Peak < .02 && s.Peak < .2*was.Peak {
					return fmt.Sprintf("The scene itself is light enough (its lightest parts at %s), but the step `%s` leaves nothing of it.", seenAs(was.Top), s.What), true
				}
				was = s
			}
			if last := d.Steps[len(d.Steps)-1]; last.Screen && last.Peak >= .05 && last.Top >= .02 {
				if d.Over != "" {
					return fmt.Sprintf("What's on the canvas is light enough, but `%s` lies over all of it.", d.Over), true
				}
				return "What's drawn on the canvas is light enough, but the page shows none of it: something lies over the canvas, or it's drawn over or cleared after that.", true
			}
		}
		if d.Fill != nil {
			return fmt.Sprintf("Its things fill %s of the picture and are light enough; the rest is its background.", share(*d.Fill)), false
		}
		return "", false
	}
	if d.Fill != nil && (*d.Fill < .003 || *d.Fill < .2 && d.Place != nil && d.Place.Inside*4 < d.Place.All) {
		return d.unseen(), true
	}
	if d.Clear != nil && d.Clear.Top > .05 && d.Clear.Top > 4*scene.Top && d.Fog != nil {
		fog, thin := fmt.Sprintf("from %v to %v units", d.Fog.Near, d.Fog.Far), ""
		if d.Fog.Exp {
			fog = fmt.Sprintf("FogExp2 of %v", d.Fog.Density)
		}
		if p := d.Place; p != nil && p.Far > 0 { // where most things are, a third of them in it
			thin = fmt.Sprintf(" Most things are %v units away: let it begin there and end at %v.", p.Far, 4*p.Far)
			if d.Fog.Exp {
				thin = fmt.Sprintf(" Most things are %v units away, where a density of %.1g leaves two thirds of them.", p.Far, .6/p.Far)
			}
		}
		return fmt.Sprintf("Its fog (%s) swallows everything: without it the lightest parts would be at %s, not %s.", fog, seenAs(d.Clear.Top), strings.TrimSuffix(seenAs(scene.Top), " of white")) + thin, true
	}
	if scene.Top >= .05 || d.Things == nil && d.Even == nil {
		return "", false
	}
	return d.dim(), true
}

// broken is about points that aren't numbers: whose they are, and what made them.
func (d darkLook) broken() string {
	first := slices.IndexFunc(d.Steps, func(s darkStep) bool { return s.Bad > 0 })
	var at lightOf
	switch {
	case first >= 0:
		at = d.Steps[first].lightOf
	case d.Alone.Bad > 0:
		at = *d.Alone
	default:
		return ""
	}
	glow := slices.ContainsFunc(d.Steps, func(s darkStep) bool { return s.Glow })
	if last := len(d.Steps) - 1; !glow && at.Bad < at.All/2 && (last < 0 || d.Steps[last].Bad < d.Steps[last].All/2) {
		return "" // black where they are, and nowhere else
	}
	var b strings.Builder
	if at.Bad >= at.All/2 {
		b.WriteString("Most of what it draws isn't a number (NaN), and shows as black.")
	} else {
		fmt.Fprintf(&b, "The scene is light enough, but %s of its %s points aren't numbers (NaN)", fmtNum(at.Bad), fmtNum(at.All))
		if glow {
			b.WriteString(", and the glow (UnrealBloomPass) spreads them over the whole picture: that's the black.")
		} else {
			b.WriteString(", and the steps after it spread them over the picture: that's the black.")
		}
	}
	const look = "look in it for pow() of something below 0, a division by 0, sqrt(), log() or acos() of something out of range, and normalize() of nothing"
	if len(d.Who) == 0 {
		if first >= 0 && !d.Steps[first].Main {
			return b.String() + fmt.Sprintf(" They begin in the step `%s`: %s.", d.Steps[first].What, look)
		}
		return b.String()
	}
	w := d.Who[0]
	fmt.Fprintf(&b, " They come from %s: ", w.words())
	_, one := w.counted()
	its := map[bool]string{true: "its", false: "their"}[one]
	switch {
	case w.NaN > 0:
		fmt.Fprintf(&b, "%s of %s %s corners have a place or a normal that isn't a number.", fmtNum(w.NaN), its, fmtNum(w.Corners))
	case w.Flat > 0 && w.Loose > w.Corners/20:
		fmt.Fprintf(&b, "%s of the %s corners of %s shape have a normal of length 0, and %s are in no triangle at all, so its index doesn't go with its corners (is the length of a row right?).", fmtNum(w.Flat), fmtNum(w.Corners), its, fmtNum(w.Loose))
	case w.Flat > 0:
		fmt.Fprintf(&b, "%s of the %s corners of %s shape have a normal of length 0: its triangles have no area there, or computeVertexNormals() came before they were right.", fmtNum(w.Flat), fmtNum(w.Corners), its)
	case w.Own:
		fmt.Fprintf(&b, "the page has GLSL of its own in that shader; %s.", look)
	default:
		b.WriteString("look at what its material is given (a number that's missing, a texture that never came).")
	}
	return b.String() + " More or less light changes nothing about it."
}

// counted is how many things it is, in words, and whether it's just one.
func (w darkThing) counted() (string, bool) {
	switch {
	case w.Points > 0 && w.N == 1:
		return fmtNum(w.Points) + " points", false
	case w.Many > 1 && w.N == 1:
		return fmtNum(w.Many) + " copies of one thing", false
	case w.N == 1:
		return "one thing", true
	}
	return fmtNum(w.N) + " things", false
}

func (w darkThing) words() string {
	n, _ := w.counted()
	s := n + " (" + w.Type
	if w.Shape != "" {
		s += " on a " + w.Shape
	}
	if s += ")"; w.Name != "" {
		s = "`" + w.Name + "`, " + s
	}
	return s
}

func spot(v [3]float64) string { return fmt.Sprintf("%v, %v, %v", v[0], v[1], v[2]) }

// share is a part of the picture.
func share(x float64) string {
	if x < .01 {
		return fmt.Sprintf("%.1f%%", 100*x)
	}
	return fmt.Sprintf("%.0f%%", 100*x)
}

// unseen: hardly any of its things are in the picture.
func (d darkLook) unseen() string {
	p := d.Place
	if p == nil {
		return "There's nothing in the picture but the background."
	}
	s := "None of its things is in the picture."
	switch {
	case p.Inside*4 < p.All && p.Inside > 0:
		s = fmt.Sprintf("Only %s of its %s things are in the camera's view.", fmtNum(p.Inside), fmtNum(p.All))
	case d.Fill != nil && *d.Fill >= .0003:
		s = fmt.Sprintf("Its things fill hardly any of the picture (%s).", share(*d.Fill))
	}
	s += fmt.Sprintf(" The camera is at %s, and most of them are around %s, %v units away", spot(p.Eye), spot(p.At), p.Far)
	switch {
	case p.Off >= 120:
		s += ", behind it: turn it round with camera.lookAt()."
	case p.Off >= 40:
		s += fmt.Sprintf(" and %d degrees to the side of where it looks. Turn it there with camera.lookAt(), or see why they're there.", p.Off)
	case p.Reach > 0 && p.Far-p.Size > p.Reach:
		s += fmt.Sprintf(", beyond the camera's far plane (%v).", p.Reach)
	default:
		s += ", where it looks. From there they're too small or too thin to be seen: bring the camera much nearer or make them bigger (a point's size counts, too)."
	}
	return s
}

// dim: its things are in the picture, and dark. Either they give back too little light, or too little falls on them.
func (d darkLook) dim() string {
	var b strings.Builder
	fill := ""
	if d.Fill != nil {
		fill = fmt.Sprintf(" (on %s of it)", share(*d.Fill))
	}
	now := d.Things
	if now == nil {
		now = d.Alone
	}
	fmt.Fprintf(&b, "Its things are in the picture%s, only too dark: 98 of every 100 points of them are under %s.", fill, seenAs(now.Top))
	if d.Wall != nil && d.Place != nil { // a street at night was black in 22 looks: its camera stood beside it and faced the back of a house
		fmt.Fprintf(&b, " But the middle of the picture is all one flat thing, %v units in front of the camera, in a scene about %v units wide: the camera (at %s) may face a wall or the back of something. See to that first. If that's how it should be:", d.Wall.Far, 2*d.Place.Size, spot(d.Place.Eye))
	}
	back, reached := -1.0, 1.0 // how much of the light on them they give back; how much of a good even light falls on them
	if d.Even != nil {
		back = d.Even.Mid * math.Pi / 3
		if d.Even.Mid > 0 {
			reached = now.Mid / d.Even.Mid
		}
	}
	dull := back >= 0 && back < .03
	k := d.Kinds
	if d.Even != nil && k.Own+k.Plain > 0 && d.Even.Top < now.Top*1.2 && (d.Lit == nil || d.Lit.Top < now.Top*1.2) {
		return b.String() + " Light changes nothing about them: they're drawn by GLSL of the page's own (ShaderMaterial) or in a colour that needs no light (MeshBasicMaterial, points). Look at what those give out."
	}
	if dull {
		fmt.Fprintf(&b, " They hardly give any light back, about %s of what falls on them (dark asphalt gives back 5%%).", tenth(100*back))
		some := func(n int) bool { return n*10 >= k.All && n > 0 }
		if some(k.Black) || !some(k.Metal) && !some(k.Glass) {
			if some(k.Black) {
				fmt.Fprintf(&b, " %s of %s have a colour near black.", fmtNum(k.Black), fmtNum(k.All))
			}
			b.WriteString(" Give them lighter colours first.")
		}
		const around = "give the scene an environment (RoomEnvironment from three/addons, through PMREMGenerator)"
		if some(k.Metal) {
			fmt.Fprintf(&b, " %s of %s are metal with nothing to mirror: %s, or take their metalness down to 0.2.", fmtNum(k.Metal), fmtNum(k.All), around)
		}
		if some(k.Glass) {
			fmt.Fprintf(&b, " %s of %s are glass (transmission), which shows what's around it, and nothing is: %s, and light behind it.", fmtNum(k.Glass), fmtNum(k.All), around)
		}
	}
	if !dull || reached < .3 {
		var lamps []string
		for _, l := range d.Lights {
			s := fmt.Sprintf("%s %v", l.Type, l.Power)
			if l.N > 1 {
				s = fmt.Sprintf("%d times %s", l.N, s)
			}
			if l.Ends > 0 {
				s += fmt.Sprintf(" that ends after %v units", l.Ends)
			}
			if l.Away > 0 {
				s += fmt.Sprintf(", %v units from most things", l.Away)
			}
			lamps = append(lamps, s)
		}
		s := " Too little light reaches them"
		if dull {
			s = " And too little light reaches them"
		}
		if len(lamps) > 0 {
			s += fmt.Sprintf(" (%s: %s)", countOf(d.Lamps, "light", "lights"), strings.Join(lamps, "; "))
		}
		b.WriteString(s)
		switch {
		case d.Lit != nil && d.Lit.Top > .25 && d.Times > 0:
			fmt.Fprintf(&b, ". With %s %v times as strong they'd go up to %s.", map[bool]string{true: "that light", false: "all of them"}[d.Lamps == 1], d.Times, seenAs(d.Lit.Top))
		case d.Even != nil && d.Even.Top > .1:
			fmt.Fprintf(&b, ", and stronger ones wouldn't: they shine elsewhere. One AmbientLight of 3 would bring them to %s.", seenAs(d.Even.Top))
		default:
			b.WriteString(".")
		}
	}
	return b.String()
}

func tenth(x float64) string {
	if x < 1 {
		return fmt.Sprintf("%.1f%%", x)
	}
	return fmt.Sprintf("%.0f%%", x)
}

// whyPale: half of the picture or more is white, or nearly. Many a page is meant to be; this says only what's lighter
// than white can be: a glow over everything, or a scene that's too light before any effect.
func (d darkLook) whyPale() (string, bool) {
	if d.Bare != nil {
		return "", false // its background is white
	}
	if d.Alone.Mid > 1.2 || !d.Past && d.Alone.Mid > .99 {
		s := "Half of the picture is burnt out to pure white. The scene itself is that light, before any effect"
		if d.Past {
			s += fmt.Sprintf(": its middle tone is at %s times white", tenfold(d.Alone.Mid))
		}
		switch {
		case len(d.Who) > 0 && d.Who[0].Light != nil:
			w := d.Who[0]
			_, one := w.counted()
			s += ". It comes from " + w.words()
			if w.Added {
				s += ", whose light adds up where they lie over each other (AdditiveBlending)"
			}
			s += fmt.Sprintf(": without %s it would be at %s", map[bool]string{true: "it", false: "them"}[one], seenAs(w.Light.Mid))
		case d.Lit != nil && d.Times > 0:
			s += fmt.Sprintf(". With its lights at %v of their strength it would be at %s", d.Times, seenAs(d.Lit.Mid))
		}
		return s + ".", true
	}
	i := slices.IndexFunc(d.Steps, func(s darkStep) bool { return s.Main })
	if i < 0 {
		return "", false
	}
	was, glow := d.Steps[i], ""
	for _, s := range d.Steps[i+1:] {
		if s.Glow {
			glow += " " + s.What
			continue
		}
		if s.Mid > 1.1 && s.Mid > 2.5*was.Mid && !s.Screen {
			if glow == "" {
				return fmt.Sprintf("Half of the picture is burnt out by the step `%s`: before it the middle tone is at %s, after it at %s times white.", s.What, seenAs(was.Mid), tenfold(s.Mid)), true
			}
			set := ""
			for _, u := range [][2]string{{"luminosityThreshold", "threshold"}, {"bloomStrength", "strength"}} {
				if m := regexp.MustCompile(u[0] + ` ([\d.]+)`).FindStringSubmatch(glow); m != nil {
					set += ", " + u[1] + " " + m[1]
				}
			}
			return fmt.Sprintf("Half of the picture is washed out by the glow (UnrealBloomPass%s): before it the middle tone is at %s, after it at %s times white. So much of the scene is lighter than the threshold that all of it glows. Raise the threshold to 1 or more, so that only what's lighter than white does, or take the strength down to a tenth. Less light in the scene is not what it needs.",
				set, seenAs(was.Mid), tenfold(s.Mid)), true
		}
		was = s
	}
	return "", false
}

func tenfold(x float64) string {
	if x < 10 {
		return fmt.Sprintf("%.1f", x)
	}
	return fmtNum(int(x))
}

// decoded is a screenshot as a picture; nil for one that can't be read.
func decoded(png []byte) image.Image {
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return nil
	}
	return img
}
