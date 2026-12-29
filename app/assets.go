package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// assets.go: things a model asks Chimera to make for a game, beyond the characters of
// characters.go: props (3D meshes), plants (picture cards), the ground and the sky. A
// skill that uses them tells the model to ask with a ```chimera-assets block and stop.
// How much it may ask for goes by the computers that can make it. Chimera makes each one (assets_make.go),
// on this computer and on any other lending one with an image or a 3D Head, saves it
// into the chat's folder, keeps it on the shelf (shelf.go) to use again, and writes the
// next message saying what each file holds.

const (
	assetsFence = "chimera-assets"

	kindCharacter = "character"
	kindWeapon    = "weapon"
	kindVehicle   = "vehicle"
	kindObject    = "object"
	kindPlant     = "plant"
	kindGround    = "ground"
	kindSky       = "sky"
)

// assetAsk is one thing asked for.
type assetAsk struct {
	Name  string  `json:"name"`
	Kind  string  `json:"kind"`
	Look  string  `json:"look"`
	Size  float64 `json:"size,omitempty"`  // metres, the longest side (plants: the height)
	Shelf string  `json:"shelf,omitempty"` // one made before, to use again
	Shape string  `json:"shape,omitempty"` // a page's picture: one of pictureShapes (assets_picture.go)
	Style string  `json:"style,omitempty"` // and how it's painted, the same for all of a page's
	// In a painting of layers (assets_layers.go): what it is there, how deep it stands, whether lights are looked for in it, and
	// whether it takes the place of one of its name.
	Layer string  `json:"layer,omitempty"`
	Depth float64 `json:"depth,omitempty"`
	Lamps bool    `json:"lamps,omitempty"`
	Again bool    `json:"again,omitempty"`
	// Material is what a thing is made of all over, when whoever asked says so in a word of its own (assets_covered.go).
	Material string `json:"material,omitempty"`
}

// kindWords are other words a model may use for a kind.
var kindWords = map[string]string{
	"character": kindCharacter, "person": kindCharacter, "enemy": kindCharacter, "npc": kindCharacter, "player": kindCharacter, "creature": kindCharacter,
	"weapon": kindWeapon, "gun": kindWeapon, "rifle": kindWeapon, "pistol": kindWeapon, "sword": kindWeapon, "melee": kindWeapon, "tool": kindWeapon,
	"vehicle": kindVehicle, "car": kindVehicle, "truck": kindVehicle, "tank": kindVehicle, "ship": kindVehicle, "aircraft": kindVehicle,
	"object": kindObject, "prop": kindObject, "item": kindObject, "furniture": kindObject, "crate": kindObject, "building": kindObject, "rock": kindObject, "mesh": kindObject,
	"plant": kindPlant, "tree": kindPlant, "bush": kindPlant, "grass": kindPlant, "foliage": kindPlant, "flower": kindPlant,
	"ground": kindGround, "floor": kindGround, "terrain": kindGround,
	"wall": kindWall, "walls": kindWall, "ceiling": kindWall, "roof": kindWall, "facade": kindWall, "material": kindWall, "texture": kindWall, "surface": kindWall, "pattern": kindWall, "wallpaper": kindWall, "tile": kindWall,
	"picture": kindPicture, "image": kindPicture, "photo": kindPicture, "photograph": kindPicture, "illustration": kindPicture, "painting": kindPicture, "artwork": kindPicture, "art": kindPicture,
	"layer": kindPicture, "band": kindPicture, "scene": kindPicture, "portrait": kindPicture, "poster": kindPicture, "banner": kindPicture, "hero": kindPicture, "key art": kindPicture,
	"sky": kindSky, "skybox": kindSky, "backdrop": kindSky, "background": kindSky, "panorama": kindSky,
}

// assetDefaultSize is each kind's size when the model gives none, in metres.
var assetDefaultSize = map[string]float64{kindCharacter: 1.8, kindWeapon: 0.9, kindVehicle: 4.2, kindObject: 1.0, kindPlant: 4.0, kindGround: 4.0, kindWall: 3.0}

// assetBudget is what one request may ask for: characters, 3D props (weapon, vehicle,
// object), flat things (plant cards, ground, sky) and pictures for a page.
type assetBudget struct{ Characters, Props, Flats, Pictures int }

// byClass is a budget's parts as budgetClass numbers them.
func (b assetBudget) byClass() [4]int { return [4]int{b.Characters, b.Props, b.Flats, b.Pictures} }

func budgetOf(c [4]int) assetBudget { return assetBudget{c[0], c[1], c[2], c[3]} }

// How much a message may have made goes by the computers that can make it now: about as much as they get done in a quarter
// of an hour. Until Dec 28 2026 a menu beside Thinking said it, from off to max. In the user's own window it stood at off,
// so no model there could have anything made ("do we still need the detail option now that we are kinda always running the
// 3d model generators when we can?"). What's left of it is for scripts, which may still send one of its levels.
const detailDefault = "auto"

var detailLevels = []string{"off", "low", "medium", "high", "max"}

var detailBudgets = map[string]assetBudget{
	"off":    {},
	"low":    {2, 1, 0, 6},
	"medium": {2, 3, 3, 12},
	"high":   {3, 6, 5, 20},
	"max":    {4, 12, 8, 30},
}

// detailOf is a Detail value as sent, or the default.
func detailOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if _, _, auto := autoOf(s); auto || slices.Contains(detailLevels, s) {
		return s
	}
	return detailDefault
}

// detailNow is the Detail a message goes on with: what a script said, off when its words want nothing made, and else how
// many computers can make 3D models and paint at this moment ("auto 4 3").
func (a *App) detailNow(req chatReq, text string) string {
	if d := detailOf(req.Detail); d != detailDefault {
		return d
	}
	if wantsNoneMade(text) {
		return "off"
	}
	shapes, paints := 0, 0
	for _, m := range a.assetMakers(req.pluginScope()) {
		if m.Mesh != "" {
			shapes++
		}
		if m.Image != "" {
			paints++
		}
	}
	return fmt.Sprintf("%s %d %d", detailDefault, shapes, paints)
}

// autoOf reads what detailNow says: how many computers can make 3D models, and how many can paint.
func autoOf(detail string) (shapes, paints int, ok bool) {
	if detail == detailDefault {
		return 1, 1, true
	}
	n, err := fmt.Sscanf(detail, detailDefault+" %d %d", &shapes, &paints)
	return shapes, paints, err == nil && n == 2
}

// autoBudget is what that many computers get done in about a quarter of an hour. A 3D model takes one of them three minutes
// or so, somebody who walks five, a picture half a minute.
func autoBudget(scene bool, shapes, paints int) assetBudget {
	n, p := max(1, shapes), max(1, paints)
	if scene {
		return assetBudget{min(3, 1+n/2), min(24, 2+4*n), min(6, 2+n), 0}
	}
	return assetBudget{min(4, 1+n), min(12, 3*n), min(8, 1+2*n), min(30, 4+8*p)}
}

// noneMade is a message that wants nothing made for it: "all in code", "without 3D models", "don't make any assets".
var noneMade = regexp.MustCompile(`(?i)\b(?:all|only|entirely|purely|completely|everything|just)\s+(?:\w+\s+)?in\s+(?:pure\s+|plain\s+)?code\b|\b(?:pure|plain|only|just)\s+code\b|\bcode\s+(?:only|alone)\b|` +
	`\b(?:without|don'?t\s+(?:use|make|generate|add|want)|do\s+not\s+(?:use|make|generate|add)|no\s+need\s+for)\s+(?:any\s+|ready[- ]made\s+|generated\s+|extra\s+|real\s+)*(?:3d\s+)?(?:models|assets|meshes)\b|` +
	`\bno\s+(?:ready[- ]made\s+|generated\s+|extra\s+)*(?:3d\s+)?(?:models|assets|meshes)\s*(?:[,.;:!)]|please\b|$)`)

func wantsNoneMade(text string) bool {
	return noneMade.MatchString(strings.ReplaceAll(text, "’", "'"))
}

// allowedBy begins the sentence that says how much may be made, for a model.
func allowedBy(detail string) string {
	if _, _, auto := autoOf(detail); auto {
		return "with the computers that are here now"
	}
	return "this chat's Detail is " + detail + ", so"
}

// budgetClass is which part of a budget a kind counts against.
func budgetClass(kind string) int {
	switch kind {
	case kindCharacter:
		return 0
	case kindWeapon, kindVehicle, kindObject:
		return 1
	case kindPicture:
		return 3
	}
	return 2
}

// assetKindOf reads a kind word, defaulting to a 3D object.
func assetKindOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if k, ok := kindWords[s]; ok {
		return k
	}
	if k, ok := kindWords[strings.TrimSuffix(s, "s")]; ok {
		return k
	}
	return kindObject
}

// fencedBlocks is every fenced block in content whose language is lang, in order, not one
// quoted inside another block.
func fencedBlocks(content, lang string) []string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var blocks []string
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "```") && !strings.HasPrefix(l, "~~~") {
			continue
		}
		ch := l[:1]
		fence := l[:len(l)-len(strings.TrimLeft(l, ch))]
		word := strings.ToLower(strings.TrimSpace(strings.TrimLeft(l, ch)))
		j := i + 1
		for ; j < len(lines); j++ {
			if t := strings.TrimSpace(lines[j]); strings.HasPrefix(t, fence) && strings.Trim(t, ch) == "" {
				break
			}
		}
		if word == lang {
			blocks = append(blocks, strings.Join(lines[i+1:min(j, len(lines))], "\n"))
		}
		i = j
	}
	return blocks
}

const assetsUnreadable = "The request for assets couldn't be read: it has to be a list like [{\"name\": \"rifle\", \"kind\": \"weapon\", \"look\": \"…\", \"size\": 0.9}]."

// assetsAsked is what a reply asks for: its ```chimera-assets block, else its
// ```chimera-characters one. asked is false when it has neither; note says what couldn't
// be used; legacy says it was a characters block.
func assetsAsked(content string) (asks []assetAsk, note string, asked, legacy bool) {
	blocks := fencedBlocks(content, assetsFence)
	if len(blocks) == 0 {
		chars, note, asked := charactersAsked(content)
		for _, c := range chars {
			asks = append(asks, assetAsk{Name: c.Name, Kind: kindCharacter, Look: c.Look})
		}
		return asks, note, asked, asked
	}
	// A reply may ask in more than one block: on Dec 14 2026 the FX2 + FX1 pair wrote its
	// list of eleven, then "Plus the shelf skeleton:" in a second block, and only the second
	// was read. Each block adds to the ones before it, and an entry named like one of an
	// earlier block takes its place, so a corrected list still works.
	var raw []map[string]any
	unread := 0
	for _, b := range blocks {
		entries, ok := assetEntries([]byte(b))
		if !ok {
			unread++
			continue
		}
		raw = mergeAskedEntries(raw, entries)
	}
	asks = assetsFrom(raw)
	if len(asks) == 0 {
		return nil, assetsUnreadable, true, false
	}
	if unread > 0 {
		note = fmt.Sprintf("%d of its %d lists of assets couldn't be read, so only the others were made: a list looks like [{\"name\": \"rifle\", \"kind\": \"weapon\", \"look\": \"…\", \"size\": 0.9}].", unread, len(blocks))
	}
	return asks, note, true, false
}

// mergeAskedEntries adds a later block's entries to the earlier blocks': one named like an
// earlier block's entry takes its place (once), and two of one name in the same block stay
// two, as they do in one block (assetsFrom names the second "oak-2").
func mergeAskedEntries(have, more []map[string]any) []map[string]any {
	at := map[string]int{}
	for i, m := range have {
		at[askedName(m)] = i
	}
	replaced := map[int]bool{}
	for _, m := range more {
		if i, ok := at[askedName(m)]; ok && !replaced[i] {
			have[i], replaced[i] = m, true
			continue
		}
		have = append(have, m)
	}
	return have
}

// askedName is the name assetsFrom gives an entry before making it its own: its name, else
// its kind.
func askedName(m map[string]any) string {
	s := func(k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }
	given := s("name")
	if given == "" {
		kind := s("kind")
		if kind == "" {
			kind = s("type")
		}
		given = assetKindOf(kind)
	}
	return characterName(given)
}

// assetEntries reads a list of things asked for: a list, or an object of them
// ({"assets": [...]} or {"characters": [...], "props": [...], …}, each key a kind).
func assetEntries(b []byte) ([]map[string]any, bool) {
	var raw []map[string]any
	if json.Unmarshal(b, &raw) == nil {
		return raw, true
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil {
		return nil, false
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var list []map[string]any
		if json.Unmarshal(obj[k], &list) != nil {
			var one map[string]any
			if json.Unmarshal(obj[k], &one) != nil {
				continue
			}
			list = []map[string]any{one}
		}
		for _, m := range list {
			if _, has := m["kind"]; !has && k != "assets" {
				m["kind"] = k
			}
			raw = append(raw, m)
		}
	}
	return raw, true
}

// assetsFrom is the things asked for, cleaned: each with a kind, a look (or a shelf id)
// and a name of its own.
func assetsFrom(raw []map[string]any) (asks []assetAsk) {
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.Join(strings.Fields(cleanNoteText(s, false)), " ")
			}
		}
		return ""
	}
	seen := map[string]bool{}
	for _, m := range raw {
		kind := assetKindOf(str(m, "kind", "type"))
		look := str(m, "look", "description")
		shelf := str(m, "shelf")
		if look == "" && shelf == "" {
			continue
		}
		most := characterLookMax
		if kind == kindPicture {
			most = pictureLookMax
		}
		if r := []rune(look); len(r) > most {
			look = string(r[:most])
		}
		given := str(m, "name")
		if given == "" {
			given = kind
		}
		base := characterName(given)
		name := base
		for n := 2; seen[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		seen[name] = true
		ask := assetAsk{Name: name, Kind: kind, Look: look, Size: assetSize(m["size"], kind), Shelf: shelf, Style: capRunes(str(m, "style"), pictureStyleMax)}
		if budgetClass(kind) == 1 {
			ask.Material = capRunes(str(m, "material", "made_of"), materialMax)
		}
		if kind == kindPicture {
			size := str(m, "size") // "16:9", or what kind of picture it is
			ask.Size, ask.Shape = 0, shapeAsked(str(m, "shape", "format", "aspect", "ratio"), size, str(m, "kind", "type"))
			if share, ok := m["size"].(float64); ok && share > 0 && share <= 1 { // of a layer: how much of the height it fills
				ask.Size = share
			}
		}
		asks = append(asks, ask)
	}
	return asks
}

var sizeNumberRe = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*(m|metres?|meters?|cm|ft|feet)?\s*$`)

// assetSize reads a size in metres (a number, or "0.9 m", "90 cm"), kept to something sane.
func assetSize(v any, kind string) float64 {
	n := 0.0
	switch x := v.(type) {
	case float64:
		n = x
	case string:
		if m := sizeNumberRe.FindStringSubmatch(strings.ToLower(x)); m != nil {
			n, _ = strconv.ParseFloat(m[1], 64)
			switch m[2] {
			case "cm":
				n /= 100
			case "ft", "feet":
				n *= 0.3048
			}
		}
	}
	if n <= 0 {
		return assetDefaultSize[kind]
	}
	return min(60, max(0.05, n))
}

// withinBudget keeps what a budget allows, in the order asked, and says what was left
// out. Things used again from the shelf cost no time, so they don't count. The first
// ground, wall and sky take their places before any plant: a scene is set in them,
// and the first watched run lost its sky to a tree (Nov 29).
func withinBudget(asks []assetAsk, b assetBudget, free func(assetAsk) bool) (kept []assetAsk, note string) {
	limit := b.byClass()
	var used [4]int
	var refused []string
	asks = slices.DeleteFunc(slices.Clone(asks), func(a assetAsk) bool { // pictures_children.go
		no := childUndressed(a.Look + ". " + a.Style)
		if no {
			refused = append(refused, a.Name)
		}
		return no
	})
	keep := make([]bool, len(asks))
	var order []int
	backdrop := map[string]bool{}
	for i, a := range asks {
		if (isSurface(a.Kind) || a.Kind == kindSky) && !backdrop[a.Kind] {
			backdrop[a.Kind] = true
			order = append(order, i)
		}
	}
	for i := range asks {
		if !slices.Contains(order, i) {
			order = append(order, i)
		}
	}
	for _, i := range order {
		a := asks[i]
		if free != nil && free(a) {
			keep[i] = true
			continue
		}
		if c := budgetClass(a.Kind); used[c] < limit[c] {
			used[c]++
			keep[i] = true
		}
	}
	var left []string
	for i, a := range asks {
		if keep[i] {
			kept = append(kept, a)
		} else {
			left = append(left, a.Name)
		}
	}
	if len(left) > 0 {
		allows := budgetWords(b)
		if allPictures(asks) {
			allows = plural(b.Pictures, "picture")
		} else if slices.ContainsFunc(asks, isPicture) {
			allows += ", and " + plural(b.Pictures, "picture") + " for a page"
		}
		note = fmt.Sprintf("Left out %s: more than a message may have made here (%s).", andList(left), allows)
	}
	if len(refused) > 0 {
		note = strings.TrimSpace(fmt.Sprintf("Left out %s: %s %s", andList(refused), childRefusal, note))
	}
	return kept, note
}

func budgetWords(b assetBudget) string {
	flats := "no plants, ground, walls or sky"
	if b.Flats > 0 {
		flats = fmt.Sprintf("%d of plants, ground, walls and sky", b.Flats)
	}
	return fmt.Sprintf("%s, %s and %s", plural(b.Characters, "character"), plural(b.Props, "3D prop"), flats)
}

// ---------- what the picture Head is asked ----------

const (
	assetBackdrop     = "isolated on a plain pure white background"
	assetBackdropGrey = "isolated on a plain flat medium grey background"
	assetPhoto        = "Only this one object, %s, the whole object in frame with a margin around it, centred, soft even studio light, no cast shadow, no ground, photorealistic product photo"
)

// lightThing is a look that would vanish against white.
var lightThing = regexp.MustCompile(`(?i)\b(white|ivory|snow(?:y|-covered)?|pale|silver|chrome|cream|marble|porcelain)\b`)

// lowerArticle makes a look read inside a sentence ("A rusty car" → "a rusty car").
func lowerArticle(s string) string {
	for _, a := range []string{"A ", "An ", "The "} {
		if strings.HasPrefix(s, a) {
			return strings.ToLower(a) + s[len(a):]
		}
	}
	return s
}

// assetPicture is the words the picture Head gets for an asset, and its options.
func assetPicture(a assetAsk) (words string, opts map[string]any) {
	photo, look, wide := productPhoto(a), strings.TrimRight(dressChildren(a.Look), ". "), pictureShapes["wide"]
	switch a.Kind {
	case kindPicture:
		if a.Layer != "" {
			return layerWords(a, false)
		}
		return pageWords(a)
	case kindWeapon: // Z-Image draws side on for "side profile … exactly from the side" (Nov 29)
		return "Side profile view of " + lowerArticle(look) + ", photographed exactly from the side, lying horizontal, the tip or muzzle pointing to the right. " + photo, map[string]any{}
	case kindVehicle:
		return "Side profile view of " + lowerArticle(look) + ", photographed exactly from the side, seen straight from the side, wheels perfect circles, dark tinted windows, the front pointing to the right. " + photo, map[string]any{}
	case kindPlant:
		return look + ", the whole plant from the ground up, front view. " + plantPhoto(a), map[string]any{}
	case kindGround:
		return "Top-down photo of " + look + ", looking straight down, flat even light, no shadows, the surface fills the whole picture, a seamless repeating texture", map[string]any{}
	case kindWall:
		return "Photo of " + look + ", seen exactly from the front, flat even light, no shadows, the surface fills the whole picture edge to edge, no floor, no ceiling, no other objects, a seamless repeating texture", map[string]any{}
	case kindSky:
		return "Wide panorama of " + look + ", the distant horizon in the lower third, nothing in the foreground, no people, wide picture", map[string]any{"shape": "wide", "width": wide[0], "height": wide[1]} // some tools know only numbers: a square one stretched round the horizon has a flat moon
	}
	return look + ", exact front view. " + photo, map[string]any{}
}

// productPhoto is how one object alone is drawn, on a backdrop it stands out from.
func productPhoto(a assetAsk) string {
	if lightThing.MatchString(a.Look) {
		return fmt.Sprintf(assetPhoto, assetBackdropGrey)
	}
	return fmt.Sprintf(assetPhoto, assetBackdrop)
}

// What has a colour that's mixed of the two a plant can be drawn on, and what has one of them.
var (
	violetThing = regexp.MustCompile(`(?i)\b(violet|purple|lavender|lilac|mauve|amethyst|wisteria|heather|iris(?:es)?|indigo)\b`)
	blueThing   = regexp.MustCompile(`(?i)\b(blue\w*|azure|turquoise|teal|cyan|sapphire|cobalt|cornflowers?|hydrangeas?|forget-me-nots?|ic[ey]|frozen|crystals?|glowing)\b`)
)

// plantPhoto is how a plant is drawn: on a strong colour that it has nothing of, so that it can be cut out by that
// colour (cutPlant). A violet one has some of both, and is drawn as other things are.
func plantPhoto(a assetAsk) string {
	on := "bright blue background (#0050FF)"
	if violetThing.MatchString(a.Look) {
		return productPhoto(a)
	} else if blueThing.MatchString(a.Look) {
		on = "pure magenta background (#FF00FF)"
	}
	return "Cut-out photo of only this, on a perfectly flat, solid, " + on + ", the whole plant in frame with a margin around it, centred, soft even light, no shadow, no ground, no text"
}

// cornerPicture asks for a vehicle seen from its front corner, for a 3D tool that brings its own textures. Drawn exactly
// from the side, as Chimera's own painting needs it, a picture hides how deep things are: a travelling wagon came with a
// second pair of wheels out to one side (Dec 25 2026).
func cornerPicture(a assetAsk) string {
	return "Three-quarter view of " + lowerArticle(strings.TrimRight(dressChildren(a.Look), ". ")) + ", any windows of black opaque glass, photographed from its front right corner and from a little above, so that its front, its side and its roof all show, the front pointing towards the lower right. " + productPhoto(a)
}

// ---------- Chimera's message about them ----------

type assetFacts struct {
	Size      [3]float64      `json:"size,omitempty"`      // width (x), height (y), depth (z) as three.js sees it
	Triangles int             `json:"triangles,omitempty"` //
	Grip      bool            `json:"grip,omitempty"`      // a weapon whose grip is at the origin
	Character *characterFacts `json:"character,omitempty"`
	Pixels    [2]int          `json:"pixels,omitempty"` // a page's picture
	Every     float64         `json:"every,omitempty"`  // a surface: one repeat of it, as a share of what was drawn (0: all of it; assets_surface.go)
	Air       string          `json:"air,omitempty"`    // a painting's sky: its colour at the horizon (assets_layers.go)
	Lights    []layerLight    `json:"lights,omitempty"` // a painting's layer: the lamps in it
	Edge      string          `json:"edge,omitempty"`   // and its upper outline
}

// materialMax is how many characters a thing's material takes.
const materialMax = 80

type assetMade struct {
	assetAsk
	Path    string // in the chat's folder
	Data    []byte
	MIME    string
	Also    []assetFile // what goes with that file: a surface's relief and roughness
	Picture []byte      // what it was built from
	Poses   []byte      // a character's pose sheet
	Facts   assetFacts
	Warning string
	ShelfID string
	Reused  bool
	Of      string // the material it's covered with, or, of a surface, the stuff it was made to cover things with (assets_covered.go)
	Cut     string // a painting's layer: by what it was cut out (cutLayer)
}

// assetPath is where an asset goes in the chat's folder.
func assetPath(a assetAsk) string {
	switch a.Kind {
	case kindCharacter:
		return "characters/" + a.Name + ".glb"
	case kindPicture, kindSky, kindGround, kindWall:
		if a.Layer == layerBand || a.Layer == layerThing { // cut out
			return "assets/" + a.Name + ".png"
		}
		return "assets/" + a.Name + ".jpg"
	}
	return "assets/" + a.Name + ".glb"
}

// assetLine is what one made file holds and how to use it.
func assetLine(m assetMade) string {
	var b strings.Builder
	size := m.Facts.Size
	switch m.Kind {
	case kindPicture:
		return pictureLine(m)
	case kindCharacter:
		fmt.Fprintf(&b, "%s (character %q: %s): rigged and painted, %.2f m tall, stands on y = 0, faces +Z, nothing in its hands.", m.Path, m.Name, m.Look, size[1])
		if c := m.Facts.Character; c != nil {
			if len(c.Clips) > 0 {
				fmt.Fprintf(&b, " Animations by name: %s. They play in place.", strings.Join(c.Clips, ", "))
			}
			var bones []string
			for _, n := range []string{"hand_r", "hand_l", "Head", "spine_02"} {
				if c.Bones[n] {
					bones = append(bones, n)
				}
			}
			if len(bones) > 0 {
				fmt.Fprintf(&b, " Bones include %s.", strings.Join(bones, ", "))
			}
		}
	case kindWeapon:
		grip := "its grip at the origin"
		if !m.Facts.Grip {
			grip = "centred on the origin"
		}
		fmt.Fprintf(&b, "%s (weapon %q: %s): %.2f m long, the tip or muzzle points +Z, top +Y, %s, %s triangles.", m.Path, m.Name, m.Look, size[2], grip, fmtNum(m.Facts.Triangles))
	case kindVehicle:
		fmt.Fprintf(&b, "%s (vehicle %q: %s): %.2f m long (z), %.2f wide, %.2f high, front faces +Z, stands on y = 0 at the origin, %s triangles. Its wheels don't turn: it's scenery or cover.", m.Path, m.Name, m.Look, size[2], size[0], size[1], fmtNum(m.Facts.Triangles))
	case kindObject:
		fmt.Fprintf(&b, "%s (object %q: %s): %.2f × %.2f × %.2f (x, y, z), faces +Z, stands on y = 0 at the origin, %s triangles.", m.Path, m.Name, m.Look, size[0], size[1], size[2], fmtNum(m.Facts.Triangles))
	case kindPlant:
		fmt.Fprintf(&b, "%s (plant %q: %s): %.2f tall, %.2f wide, two crossed picture cards with alphaTest, stands on y = 0; only %s triangles, so clone it freely.", m.Path, m.Name, m.Look, size[1], size[0], fmtNum(m.Facts.Triangles))
	case kindGround, kindWall:
		return surfaceLine(m.Path, m.assetAsk, m.every())
	case kindSky:
		fmt.Fprintf(&b, "%s (sky %q: %s): %s", m.Path, m.Name, m.Look, skyWords)
	}
	b.WriteString(m.coveredWords())
	return b.String()
}

// assetSheet is Chimera's message after making them: what each file holds and how to use it.
func assetSheet(made []assetMade, failed []string) string {
	var b strings.Builder
	b.WriteString("[Chimera: your assets are ready. They're in this chat's folder, which your page runs from, so load them by these relative paths (models with three.js's GLTFLoader, pictures with TextureLoader, set colorSpace = THREE.SRGBColorSpace). Sizes are in metres; +Y is up.")
	kinds := map[string]bool{}
	for _, m := range made {
		kinds[m.Kind] = true
		b.WriteString("\n- " + assetLine(m))
		if m.Reused {
			b.WriteString(" (From the shelf.)")
		}
		if m.Warning != "" {
			fmt.Fprintf(&b, " Note: %s", m.Warning)
		}
	}
	for _, f := range failed {
		b.WriteString("\n- " + f)
	}
	if len(failed) > 0 {
		b.WriteString("\nLoad only the files listed above: what wasn't made has no file, so leave it out of the game.")
	}
	if kinds[kindCharacter] && kinds[kindWeapon] {
		b.WriteString("\nTo put a weapon in a character's hand: clone it, add it to hand_r, and set its world rotation so its +Z points the way the character faces while aiming (keep that local rotation).")
	}
	b.WriteString(surfacesSaid(kinds))
	b.WriteString("\nNow write the whole game with these files, as one complete HTML file in a single ```html code block.]")
	return b.String()
}
