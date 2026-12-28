package main

// A scene full of things. On Dec 26 2026 the user graded scenes that had three or four 3D models among shapes built in code,
// and they came off worse than those all in code: "I think for using fx4s 3d models they work it just contrasts with the
// simple threejs scenes maybe? I think if it had way more objects/assets it could be a lot better". It is: with seventeen
// models between walls and on a floor of real materials a MacBook's small model built a wizard's workshop in two minutes.
//
// So a skill whose header says "assets: scene" (/atmosphere) has its chats ask for the scene's things first, when two
// computers or more can make them: many things and hardly any characters, where a game asks for a few of each. With one
// alone, or when the message wants it all in code, it writes its page at once and builds everything itself. What the writer
// gets of each thing is what it can't see: how wide, how high and how deep it is, and where something can stand on it.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
)

// sceneBudgets is what a scene may ask for with each Detail that a script may send; without one autoBudget says. One thing
// takes a computer three to five minutes, so with one Mac alone medium is half an hour. What's on the shelf counts for nothing.
var sceneBudgets = map[string]assetBudget{
	"medium": {1, 6, 3, 0},
	"high":   {2, 12, 4, 0},
	"max":    {3, 24, 6, 0},
}

// sceneShelfListed is how many of the shelf's things a scene's writer is told of.
const sceneShelfListed = 150

// ofScene says whether a skill's scenes are filled with things Chimera makes. One computer alone would be at it for half
// an hour, and a few things among shapes in code look worse than none: then everything is built in code.
func ofScene(sk Skill, detail string) bool {
	detail = detailOf(detail)
	_, ok := sceneBudgets[detail]
	if shapes, _, auto := autoOf(detail); auto {
		ok = shapes > 1
	}
	return sk.Scene && ok
}

// sceneChat says whether what a chat with these skills asks for is a scene's: a game's skill has its own counts.
func (a *App) sceneChat(names []string, detail string) bool {
	if a.skills == nil {
		return false
	}
	scene := false
	for _, n := range names {
		if sk, ok := a.skills.Get(n); ok {
			if sk.Characters || sk.Assets {
				return false
			}
			scene = scene || ofScene(sk, detail)
		}
	}
	return scene
}

// budgetFor is what a request may ask for.
func budgetFor(scene bool, detail string) assetBudget {
	if shapes, paints, auto := autoOf(detail); auto {
		return autoBudget(scene, shapes, paints)
	}
	if scene {
		return sceneBudgets[detail]
	}
	return detailBudgets[detail]
}

// sceneWords is what a model is told, after such a skill's notes and template, of the things it can have made: it asks with
// a block and stops, or with make_assets when it has tools ("": nothing can be made and there's nothing on the shelf).
func (a *App) sceneWords(detail string, scope pluginScope, folder string, tools bool) string {
	detail = detailOf(detail)
	picture, mesh, character, names := assetAbilities(a.assetMakers(scope))
	if _, why := a.turntableBlender(); why != "" {
		mesh = false
	}
	var shelf []shelfItem
	if a.shelf != nil {
		for _, it := range a.shelf.List() {
			torn := it.Rig != nil && *it.Rig != "" // whoever's skin is pulled apart as he moves isn't offered: every scene would take him
			if it.Kind != kindSky && it.Kind != kindPicture && it.Kind != kindPlant && !torn {
				shelf = append(shelf, it)
			}
		}
	}
	if !mesh && len(shelf) == 0 {
		return ""
	}
	b := budgetFor(true, detail)
	var s strings.Builder
	fmt.Fprintf(&s, "[Chimera: %s this scene can be full of real 3D models with their own textures, on floors and between walls of real materials. Chimera has them made before you write the page.", allowedBy(detail))
	if have := assetsInFolder(folder); len(have) > 0 {
		fmt.Fprintf(&s, " This chat's folder already has %s: use those by their paths, and ask only for what's still lacking.", andList(have))
	} else if tools {
		s.WriteString(" Ask for all of them in one call of make_assets, first of all, with a list like this:")
	} else {
		s.WriteString(" This chat has none yet. So answer with one or two sentences and one block like this, and then stop, with no page yet:")
	}
	fmt.Fprintf(&s, "\n\n```%s\n", assetsFence)
	s.WriteString(`[{"name": "desk", "kind": "object", "look": "a heavy oak writing desk with drawers, papers and a quill on it", "size": 1.6},
 {"name": "skull", "kind": "object", "look": "an old yellowed human skull", "size": 0.2},
 {"name": "wizard", "kind": "character", "look": "an old wizard with a long grey beard and a dark blue robe", "size": 1.85},
 {"name": "slabs", "kind": "ground", "look": "worn grey stone slabs", "size": 3},
 {"name": "blocks", "kind": "wall", "look": "a wall of old rough stone blocks", "size": 3}]`)
	s.WriteString("\n```\n\n")
	fmt.Fprintf(&s, "Up to %s, %s and %d grounds and walls can be made. Ask for that many where the scene has room for them (an open sea needs two or three good ones): the big things that close the picture off at the back, what the scene is about, and small ones with character. What comes in numbers (shelves, barrels, gravestones, crates) you ask for once and place often. A `character` is somebody on two legs who stands and walks; an animal, or whoever sits, lies or sleeps, is an `object`. `look` is one thing alone in plain words, with what it's made of and how old it is; `size` is its longest side in metres, and of a ground or a wall how many metres one picture of it shows. A thing that's all of one stuff, such as a statue, a column or a gate, can have a `material` too, like \"weathered white marble\" or \"rusty iron\": then it gets a real one, with its own relief and gloss. No sky, water, mist, light or fire: the kit has those.",
		plural(b.Characters, "character"), plural(b.Props, "thing"), b.Flats)
	if !mesh {
		s.WriteString(" No 3D tool is online now, so take what fits from the shelf and build the rest in code.")
	}
	if !character {
		s.WriteString(" No computer can make characters now, so don't ask for any.")
	}
	if !picture {
		s.WriteString(" No picture tool is online, so don't ask for a ground or a wall that isn't on the shelf.")
	}
	if len(names) > 0 {
		fmt.Fprintf(&s, " Chimera makes them on %s.", andList(names))
	}
	if len(shelf) > 0 {
		s.WriteString(" And there's a shelf of things made before. They cost no time and don't count, so take every one that fits: give its id as \"shelf\" in its entry, with a name of your own.")
		more := len(shelf) - sceneShelfListed
		for _, it := range shelf[:min(len(shelf), sceneShelfListed)] {
			fmt.Fprintf(&s, "\n- %s (%s): %s", it.ID, it.Kind, it.told(60))
		}
		if more > 0 {
			fmt.Fprintf(&s, "\n- and %d more", more)
		}
	}
	if tools {
		s.WriteString("\nThen write the page while they're made, and call asset_status with wait_seconds before you check it.")
	}
	s.WriteString("]")
	return s.String()
}

// forAScene is what a scene's asks become. A character is given a person's bones and made to walk, so what isn't somebody on
// two legs who's up and about is a thing: a cat curled up asleep was rigged in two minutes (Dec 27 2026). What's taken from
// the shelf is what it is there: its entry needs no kind, and somebody asked for like that wasn't found.
func (app *App) forAScene(asks []assetAsk) []assetAsk {
	out := slices.Clone(asks)
	for i, a := range out {
		if a.Shelf != "" && app.shelf != nil {
			if it, ok := app.shelf.Get(a.Shelf); ok {
				out[i].Kind = it.Kind
				continue
			}
		}
		if a.Kind == kindCharacter && (restsRe.MatchString(a.Look) || beastRe.MatchString(itself(a))) {
			out[i].Kind = kindObject
		}
	}
	return out
}

// scenePath is where an asset of a scene goes: all of them into assets/, since that's where a page's writer looks for them.
// One that was told of characters/cat.glb wrote assets/cat.glb (Dec 27 2026).
func scenePath(a assetAsk) string { return "assets/" + path.Base(assetPath(a)) }

var (
	restsRe = regexp.MustCompile(`(?i)\b(?:asleep|sleep(?:s|ing)|slumped|curled|lying|lies|reclin(?:es|ing)|sitting|sits|seated|perched|crouch(?:es|ed|ing)|kneel(?:s|ing))\b`)
	beastRe = regexp.MustCompile(`(?i)\b(?:cat|kitten|dog|hound|puppy|horse|pony|donkey|mule|cow|ox|goat|sheep|lamb|pig|deer|stag|fox|wolf|bear|lion|tiger|camel|elephant|bird|owl|raven|crow|gull|seagull|parrot|hen|rooster|duck|goose|swan|rat|mouse|rabbit|hare|squirrel|snake|lizard|crocodile|turtle|tortoise|frog|toad|fish|whale|shark|octopus|crab|spider|bat|dragon)s?\b`)
	// shinesRe is a look that says something in it gives light.
	shinesRe = regexp.MustCompile(`(?i)\b(?:lamps?|lanterns?|candles?|candelabra|chandelier|torch(?:es)?|(?:camp)?fires?|fireplace|flames?|burning|glow(?:s|ing)?|lit|lighthouse|embers?|brazier|neon|illuminated)\b`)
	// noTableRe is one that's level somewhere, and yet nothing is put down there. It goes by what the thing is, not by what
	// is on it: "a stone fireplace, a wood fire in it" has a mantelpiece.
	noTableRe = regexp.MustCompile(`(?i)\b(?:cauldron|kettle|bowls?|basin|vases?|jars?|bottles?|potions?|fire|campfire|fountain|baskets?|pond|globe|lamps?|lanterns?|candle\w*|candelabra|chandelier|boat|ship|cart|wagon|bird|raven|crow|owl|cat|dog|horse|helmet|skulls?)\b`)
)

// itself is what a thing is called, without what's in it, on it or round it.
func itself(a assetAsk) string {
	look := partsOfItRe.Split(a.Look, 2)[0]
	return strings.ReplaceAll(a.Name, "_", " ") + " " + look
}

var partsOfItRe = regexp.MustCompile(`(?i)[,;:.]| (?:with|holding|carrying|full of|filled|covered|in|on|under) `)

// flatTop is where things can stand on a model: how high, and from where to where across and in depth.
type flatTop struct{ y, x0, x1, z0, z1 float64 }

// topOf finds a model's level place, seen from above: the height most of it is at, in metres above its foot, and where that
// is from its middle. ok is false when there's no such place, or the file can't be read here.
func topOf(glb []byte) (top flatTop, ok bool) {
	points, order, ok := solidOf(glb)
	if !ok {
		return top, false
	}
	lo, hi := points[0], points[0]
	for _, p := range points {
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], p[a]), max(hi[a], p[a])
		}
	}
	size := [3]float64{hi[0] - lo[0], hi[1] - lo[1], hi[2] - lo[2]}
	if size[0] <= 0 || size[1] <= 0 || size[2] <= 0 {
		return top, false
	}
	const n = 40 // looked at in so many places across and in depth
	var high [n * n]float64
	for i := range high {
		high[i] = -1
	}
	place := func(v, from, long float64) int { return min(max(int((v-from)/long*n), 0), n-1) }
	fine := min(size[0], size[2]) / n
	for f := 0; f+2 < len(order); f += 3 {
		a, b, c := points[order[f]], points[order[f+1]], points[order[f+2]]
		longest := 0.0
		for _, e := range [3][2]vec3{{a, b}, {b, c}, {c, a}} {
			longest = max(longest, math.Hypot(e[0][0]-e[1][0], e[0][2]-e[1][2]))
		}
		steps := min(max(int(math.Ceil(longest/fine)), 1), 3*n)
		for i := 0; i <= steps; i++ {
			for j := 0; j <= steps-i; j++ {
				u, v := float64(i)/float64(steps), float64(j)/float64(steps)
				at := func(k int) float64 { return a[k]*(1-u-v) + b[k]*u + c[k]*v }
				cell := place(at(2), lo[2], size[2])*n + place(at(0), lo[0], size[0])
				high[cell] = max(high[cell], at(1)-lo[1])
			}
		}
	}
	seen, most, at := 0, 0, 0.0
	for _, h := range high {
		if h >= 0 {
			seen++
		}
	}
	step := max(0.015, size[1]*0.015)
	for y := 0.25 * size[1]; y <= size[1]+step; y += step / 2 { // not on its foot
		k := 0
		for _, h := range high {
			if math.Abs(h-y) <= step {
				k++
			}
		}
		if k > most {
			most, at = k, y
		}
	}
	if float64(most) < 0.3*float64(seen) || at > 1.9 { // round, peaked or ragged on top, or out of reach
		return top, false
	}
	var there []float64
	var across, deep [n]int
	for i, h := range high {
		if math.Abs(h-at) <= step {
			there = append(there, h)
			across[i%n]++
			deep[i/n]++
		}
	}
	slices.Sort(there)
	span := func(of [n]int, long float64) (a, b float64) { // without what only sticks out of it
		i, j := 0, n-1
		for i < n-1 && of[i] < n/8 {
			i++
		}
		for j > i && of[j] < n/8 {
			j--
		}
		return (float64(i)/n - 0.5) * long, (float64(j+1)/n - 0.5) * long
	}
	top.y = there[len(there)/2]
	top.x0, top.x1 = span(across, size[0])
	top.z0, top.z1 = span(deep, size[2])
	return top, top.x1-top.x0 >= 0.3 && top.z1-top.z0 >= 0.3 // more than somebody's arms, or the back of a chair
}

// solidOf is a GLB's triangles as its scene has them: every corner's place, and which three make one.
func solidOf(glb []byte) (points []vec3, order []uint32, ok bool) {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		return nil, nil, false
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > len(glb) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return nil, nil, false
	}
	var d skinDoc
	var g gltfDoc
	if json.Unmarshal(glb[20:20+n], &d) != nil || json.Unmarshal(glb[20:20+n], &g) != nil || len(g.Scenes) == 0 {
		return nil, nil, false
	}
	first := 0
	if g.Scene != nil {
		first = *g.Scene
	}
	if first < 0 || first >= len(g.Scenes) {
		return nil, nil, false
	}
	bin, ok := glb[20+n+8:], true
	var walk func(i int, parent [16]float64, depth int)
	walk = func(i int, parent [16]float64, depth int) {
		if !ok || i < 0 || i >= len(g.Nodes) || depth > 40 || len(points) > 4e6 {
			ok = false
			return
		}
		node := g.Nodes[i]
		m := mat4Mul(parent, nodeMatrix(node.Matrix, node.Translation, node.Rotation, node.Scale))
		if node.Mesh != nil {
			if *node.Mesh < 0 || *node.Mesh >= len(d.Meshes) {
				ok = false
				return
			}
			for _, p := range d.Meshes[*node.Mesh].Primitives {
				at, has := p.Attributes["POSITION"]
				if !has || p.Indices == nil || p.Mode != nil && *p.Mode != 4 || len(p.Extensions) > 0 {
					ok = false
					return
				}
				some, ok1 := d.points(at, bin)
				three, ok2 := d.indices(*p.Indices, bin)
				if !ok1 || !ok2 || slices.ContainsFunc(three, func(i uint32) bool { return int(i) >= len(some) }) {
					ok = false
					return
				}
				from := uint32(len(points))
				for _, v := range some {
					points = append(points, mat4Point(m, vec3{float64(v[0]), float64(v[1]), float64(v[2])}))
				}
				for _, i := range three {
					order = append(order, from+i)
				}
			}
		}
		for _, c := range node.Children {
			walk(c, m, depth+1)
		}
	}
	for _, i := range g.Scenes[first].Nodes {
		walk(i, mat4Identity(), 0)
	}
	return points, order, ok && len(points) > 0 && len(order) > 2
}

// sceneLine is what a scene's writer hears of one thing.
func sceneLine(m assetMade) string {
	look := strings.TrimRight(m.Look, ". ")
	switch {
	case isSurface(m.Kind):
		return fmt.Sprintf("`%s`: %s. One picture of it covers %s m.", fileBeside(m.Path, ""), look, fmtMetres(m.every()))
	case m.Kind == kindSky:
		return fmt.Sprintf("`%s`: %s: %s", m.Path, look, skyWords)
	case m.Kind == kindCharacter:
		s := fmt.Sprintf("`%s`: %s.", m.Path, look)
		if c := m.Facts.Character; c != nil {
			s += fmt.Sprintf(" %.2f m high, about 0.8 m wide with its arms down.", c.Height)
			if clips := clipNames(c.Clips); len(clips) > 0 {
				s += " It moves: `play` takes " + andList(clips) + " (Idle is what it does by itself)."
			}
		}
		return s
	}
	d := m.Facts.Size
	s := fmt.Sprintf("`%s`: %s.", m.Path, look)
	if d[1] > 0 {
		s += fmt.Sprintf(" %.2f m high, %.2f m wide, %.2f m deep.", d[1], d[0], d[2])
	}
	if m.Kind == kindWeapon {
		s += " It lies level, its tip toward the front."
	}
	if m.Kind == kindObject && !noTableRe.MatchString(itself(m.assetAsk)) {
		if t, ok := topOf(m.Data); ok {
			s += fmt.Sprintf(" Things can stand on it, %.2f m up, from %.1f to %.1f across and %.1f to %.1f in depth.", t.y, t.x0, t.x1, t.z0, t.z1)
		}
	}
	return s
}

// clipNames are the names of a character's animations, without how long they are ("Idle 1.33 s").
func clipNames(clips []string) (names []string) {
	for _, c := range clips {
		if n := clipTimeRe.ReplaceAllString(c, ""); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names[:min(len(names), 8)]
}

var clipTimeRe = regexp.MustCompile(` [\d.]+ s$`)

// sceneSheet is Chimera's message once a scene's things are made.
func sceneSheet(made []assetMade, failed []string) string {
	var b strings.Builder
	b.WriteString("[Chimera: the things for this scene are ready. They lie in this chat's folder, beside your page, each at its real size and with its own textures. Place them with the kit's `glb()`, and build none of them a second time in code:")
	surfaces, noted := false, false
	for _, m := range made {
		if isSurface(m.Kind) {
			surfaces = true
			continue
		}
		b.WriteString("\n- " + sceneLine(m))
		if m.Warning != "" {
			b.WriteString(" Note: " + m.Warning)
			noted = true
		}
	}
	if surfaces {
		b.WriteString("\nAnd these materials, for `surface()`:")
		for _, m := range made {
			if isSurface(m.Kind) {
				b.WriteString("\n- " + sceneLine(m))
			}
		}
	}
	for _, f := range failed {
		b.WriteString("\n- " + f)
	}
	if len(failed) > 0 {
		b.WriteString("\nLoad only the files listed above: what wasn't made has no file, so build it in code or leave it out.")
	}
	if noted { // one wrote forty lines to sew a cat's skin together, and they broke its page (Dec 27 2026)
		b.WriteString("\n" + sceneNoted)
	}
	b.WriteString(shinesSaid(made) + "\n\n" + sceneHow + "\n\nNow write the whole page, as one complete HTML file in a single ```html code block.]")
	return b.String()
}

const sceneNoted = "What a note says of a thing can't be mended in the page, so don't try: stand it where that shows least."

// shinesSaid names the things that give light, and how a scene has them do so.
func shinesSaid(made []assetMade) string {
	var lights []string
	for _, m := range made {
		if shinesRe.MatchString(m.Look) && m.Kind != kindCharacter && !isSurface(m.Kind) && m.Kind != kindSky {
			lights = append(lights, "`"+strings.TrimSuffix(path.Base(m.Path), path.Ext(m.Path))+"`")
		}
	}
	if len(lights) == 0 {
		return ""
	}
	return fmt.Sprintf("\nWith `shine: 2` the flames, lamp glass and lit windows of %s glow. For the light they give hang a `lamp()` into each, where its flame is.", andList(lights))
}

// sceneHow is how a film set is dressed. Without it models put their things in a row, or in a ring round the middle. The
// example keeps all things of a file under its name: when it kept the last alone, two models of three gave their second
// bookshelf a name of its own ("bookshelf2"), and loaded a file of that name (Dec 26 2026).
const sceneHow = "Build it like a film set, not like a shop:\n" +
	"- Fill it. Use every one of them, and what comes in numbers several times, each a little larger or smaller (`scale`) and turned another way: 30 to 70 pieces in all, written as a list, so that it stays short:\n" +
	"```js\n" +
	"const set = {}; // set.desk[0] is the first desk, set.barrel[1] the second barrel\n" +
	"for (const [file, x, z, turn, scale, shine] of [[\"desk\", -0.4, -1.5, 0.1], [\"chair\", -0.3, -2.5, 0], [\"lantern\", 2.1, -1.2, 0.4, 1.1, 2], [\"barrel\", 2.6, -2.1, 1.9, 0.9], [\"barrel\", 3.1, -1.6, 0.3]]) {\n" +
	"  const thing = glb(`assets/${file}.glb`, { at: [x, 0, z], turn, scale, shine });\n" +
	"  scene.add(thing);\n" +
	"  (set[file] ||= []).push(thing);\n" +
	"}\n" +
	"glb(\"assets/skull.glb\", { on: set.desk[0], at: [0.4, 0.05], turn: 0.5 }); // 0.4 m right of the desk's middle, on its top\n" +
	"set.lantern[0].add(lamp({ at: [0, 0.2, 0], strength: 0.9, bulb: false, flicker: 0.2 }));\n" +
	"```\n" +
	"- The big ones close the picture off at the back and at the sides. The middle ones stand where the story is. The small ones lie on them (`on`), lean against them or stand right before the camera.\n" +
	"- Things stand together the way somebody left them, in groups with some way between them to walk, never in a row, in a ring or in one another. You know how wide and how deep each is.\n" +
	"- The camera stands inside of it, at the height of a person's eyes, close to something, and looks past that to what the scene is about. What was asked for has to be in the picture: reckon what it sees from there.\n" +
	"- Several warm lights where the flames are, strong enough to see everybody's face by, one cool light from outside, and dark corners."
