package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A pixel game's folder (hydra_game.go): the page, the kit, the plan, the numbers, and a file for each piece with a name
// that says what it is. So a person or a model can change one thing by hand, and a later message goes on from what's there
// (readGame), whoever wrote it. The robot that tries it isn't in it.
//
//	index.html         the page
//	plan.js            what there is, by what name (hydra_game_plan.go)
//	tune.js            how hard it is (gameTune)
//	frame.js pixel.js  the kit: the frame, and the shapes of /pixel-art
//	pieces/            hero.js, world-cinderfen.js, monster-emberjaw.js …

// gamePieces is a game's pieces by their keys.
type gamePieces map[string]gameCode

// gameCode is a piece: its code, or its whole file as it was found, for one that isn't Hydra's to change.
type gameCode struct {
	js   string
	file []byte
}

// gameLaid is a game with all that goes into its folder.
type gameLaid struct {
	plan   *gamePlan
	pieces gamePieces
	tune   *gameTune
	in     string            // where in the folder its pieces lie
	kit    map[string][]byte // what somebody changed in the kit, by its file
	index  []byte            // the page as it was found (nil: there's none yet)
	from   string            // the folder it was found in: what else lies there goes along to a try
	redone map[string]bool   // the pieces that were changed: whether one sees them has to be looked at again
	had    map[string]bool   // the pieces the page has had already: one whose line somebody took out of it stays out
	hand   map[string]any    // the numbers a robot leaves alone: what the game had, and what somebody has set (numbersOf)
}

const gameIn = "pieces"

func (g *gameLaid) with(p *gamePlan, t *gameTune) *gameLaid {
	q := *g
	q.plan, q.tune = p, t
	return &q
}

// gamePieceFile is a piece as its file: a line before and a line after, so that its lines keep their numbers and two
// pieces may use the same names. Its setTimeout is the frame's, which counts the game's own time.
func gamePieceFile(p *gamePlan, key string, code gameCode) []byte {
	if code.file != nil {
		return code.file
	}
	return []byte("/* " + strings.ReplaceAll(p.titleOf(key), "*/", "") + ". Change here what you like, and load the page again. */ ((setTimeout) => { " + code.js + "\n})(FRAME.soon);\n")
}

// files is all of it, by the paths in the folder. For a try there's a page with the robot besides (try.html).
func (g *gameLaid) files(try bool) (map[string][]byte, error) {
	pixel, err := gamePixel()
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{"pixel.js": pixel, "frame.js": []byte(gameFile("frame.js")), "plan.js": gamePlanFile(g.plan), "tune.js": g.tune.file()}
	maps.Copy(out, g.kit)
	srcs := g.srcs()
	for _, src := range srcs {
		k := strings.TrimSuffix(path.Base(src), ".js")
		out[src] = gamePieceFile(g.plan, k, g.pieces[k])
	}
	out["index.html"] = gameIndex(g.index, g.plan.Title, slices.DeleteFunc(slices.Clone(srcs), func(src string) bool { return g.index != nil && g.had[src] }))
	if try {
		out["robot.js"], out["try.html"] = []byte(gameFile("robot.js")), gameTryPage(srcs)
	}
	return out, nil
}

// srcs is where its pieces lie, in the order the page reads them.
func (g *gameLaid) srcs() (out []string) {
	for _, k := range gameOrder(g.pieces) {
		out = append(out, path.Join(g.in, k+".js"))
	}
	return out
}

// write puts all of it into a folder.
func (g *gameLaid) write(ctx context.Context, dir string, try bool) error {
	files, err := g.files(try)
	if err != nil {
		return err
	}
	if g.from != "" && try {
		g.goAlong(ctx, dir, files)
	}
	return writeGameFiles(dir, files)
}

// writeGameFiles writes all it can: one that can't be written doesn't keep the others from it.
func writeGameFiles(dir string, files map[string][]byte) (err error) {
	for name, b := range files {
		at := filepath.Join(dir, filepath.FromSlash(name))
		werr := os.MkdirAll(filepath.Dir(at), 0o755)
		if werr == nil {
			werr = os.WriteFile(at, b, 0o644)
		}
		err = errors.Join(err, werr)
	}
	return err
}

// goAlong copies what else lies in the game's folder, like a picture somebody's piece loads. A folder with more than a game
// has is left where it is.
func (g *gameLaid) goAlong(ctx context.Context, dir string, but map[string][]byte) {
	var names []string
	size := int64(0)
	err := walkDir(g.from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != g.from && (strings.HasPrefix(d.Name(), ".") || d.IsDir() && p == filepath.Join(g.from, gameBefore)) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(g.from, p)
		if err != nil {
			return err
		}
		if _, ours := but[filepath.ToSlash(rel)]; ours {
			return nil
		}
		if st, err := d.Info(); err == nil {
			size += st.Size()
		}
		if names = append(names, rel); len(names) > 300 || size > 200<<20 {
			return errors.New("too much")
		}
		return nil
	})
	if err != nil {
		return
	}
	for _, rel := range names {
		if at := filepath.Join(dir, rel); os.MkdirAll(filepath.Dir(at), 0o755) == nil {
			_ = ownCopy(ctx, filepath.Join(g.from, rel), at)
		}
	}
}

func gameTag(src string) string { return `<script src="` + src + `"></script>` }

// gamePixel is the drawing kit, the one /pixel-art has.
func gamePixel() ([]byte, error) { return builtinSkills.ReadFile("skills/pixel-art/assets/pixel.js") }

// gameIndex is the page. One that's there keeps what somebody changed in it, and gets the new pieces before the game begins.
func gameIndex(was []byte, title string, srcs []string) []byte {
	if at := gameBegins(was); at >= 0 {
		var tags strings.Builder
		for _, src := range srcs {
			if !bytes.Contains(was, []byte(`"`+src+`"`)) {
				tags.WriteString(gameTag(src) + "\n")
			}
		}
		return slices.Concat(was[:at], []byte(tags.String()), was[at:])
	}
	var tags strings.Builder
	for _, src := range srcs {
		tags.WriteString(gameTag(src) + "\n")
	}
	return []byte(strings.Replace(strings.Replace(gameFile("index.html"), "<!--TITLE-->", htmlText(title), 1), "<!--PIECES-->\n", tags.String(), 1))
}

// gameTryPage is the page for a try. It writes down what breaks while a piece is read: with crossorigin a page on an origin
// of its own is told what and where, too.
func gameTryPage(srcs []string) []byte {
	var b strings.Builder
	b.WriteString("<!doctype html><meta charset=\"utf-8\"><body>\n<script>window.BAD = []; addEventListener(\"error\", (e) => BAD.push({ what: String(e.message), file: String(e.filename).split(\"/\").pop(), line: e.lineno || 0, stack: String(e.error && e.error.stack || \"\") }));</script>\n")
	for _, s := range slices.Concat([]string{"pixel.js", "plan.js", "tune.js", "frame.js"}, srcs, []string{"robot.js"}) {
		b.WriteString(`<script crossorigin="anonymous" src="` + s + "\"></script>\n")
	}
	return []byte(b.String())
}

// gameOrder is the pieces in the order they stand in the page: the hero first, then the worlds and who lives there.
func gameOrder(pieces gamePieces) []string {
	kinds := []string{"hero", "world", "monster", "boss", "weapon", "pickup", "coin", "shop", "ware", "music", "effects"}
	keys := slices.Collect(maps.Keys(pieces))
	rank := func(k string) int { kind, _ := gamePieceOf(k); return slices.Index(kinds, kind) }
	slices.SortFunc(keys, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return keys
}

func htmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func gamePlanFile(p *gamePlan) []byte {
	var b bytes.Buffer
	_ = json.Indent(&b, p.inOrder(), "", " ")
	return []byte("// What there is in the game: names, colors, which monster lives in which world, what a thing does. How each looks and\n// moves is in a file of its own. A name or a price may be changed here; an id is a file's name.\nwindow.PLAN = " + b.String() + ";\n")
}

// ---------- a game that's there ----------

// The kit as Chimera has put it into games' folders: a file that's one of these was changed by nobody, and gets the newest.
// When you change hydra_game/frame.js, add its new sum here and leave the older ones: people's games have them.
var gameKits = map[string][]string{
	"frame.js": {"9474e02e8bc997b1c78187183a0661df163411405294a6a92b151095a45aa5eb", "81316643d8b84894f7eb9815c43170839abc65f28cf5030b4164d156f730344a", // of the two scripts of Dec 29 2026
		"159afb46c5cdeb6ea6a64832f31270861ad09882a690127deac64635fdbbfd75"},
	"pixel.js": {"0e4a24ebabee7cc595f6f47d0765875a350ba493f8d93836ce1256212b995f3c"},
}

func gameSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

var gamePieceRe = regexp.MustCompile(`^(?:hero|effects|shop|coin|(?:world|monster|weapon|boss|pickup|music|ware)-[a-z0-9-]+)\.js$`)

// isGame is whether a folder has a game of this kind in it.
func isGame(dir string) bool {
	for _, name := range []string{"index.html", "plan.js", "frame.js"} {
		if st, err := os.Stat(filepath.Join(dir, name)); err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// readGame reads a game as it is in its folder now. The person or a model may have changed any of it.
func readGame(dir string) (*gameLaid, error) {
	g := &gameLaid{pieces: gamePieces{}, kit: map[string][]byte{}, from: dir}
	read := func(name string) ([]byte, error) { return readReal(filepath.Join(dir, filepath.FromSlash(name))) }
	b, err := read("plan.js")
	if err != nil {
		return nil, fmt.Errorf("its plan.js can't be opened: %s", osWords(err))
	}
	_, says, _ := strings.Cut(string(b), "window.PLAN")
	raw := gameJSON(says)
	if raw == nil {
		return nil, errors.New("its plan.js can't be read: a comma, a quote or a bracket in it is wrong")
	}
	if g.plan, err = planOf(raw); err != nil {
		return nil, err
	}
	if len(g.plan.Worlds) == 0 || g.plan.Hero == nil {
		return nil, errors.New("its plan.js names no world, or no hero")
	}
	numbers := map[string]any{} // a game without its tune.js plays with the frame's
	if b, err = read("tune.js"); err == nil {
		if numbers = gameTuneIn(b); numbers == nil {
			return nil, errors.New("its tune.js can't be read: a comma, a quote or a bracket in it is wrong")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("its tune.js can't be opened: %s", osWords(err))
	}
	g.tune = readGameTune(numbers, g.plan)
	if g.index, err = read("index.html"); err != nil {
		return nil, fmt.Errorf("its page can't be opened: %s", osWords(err))
	}
	if gameBegins(g.index) < 0 {
		return nil, errors.New("its index.html has no script any more that begins the game (FRAME.start) or loads one of its pieces")
	}
	for name, known := range gameKits {
		b, err := read(name)
		if err != nil {
			continue // it gets a new one
		}
		ours := []byte(gameFile("frame.js"))
		if name == "pixel.js" {
			ours, _ = gamePixel()
		}
		if !bytes.Equal(b, ours) && !slices.Contains(known, gameSum(b)) {
			g.kit[name] = b
		}
	}
	for _, in := range []string{gameIn, ""} { // the first games had them beside the page
		entries, _ := os.ReadDir(filepath.Join(dir, in))
		for _, e := range entries {
			if !gamePieceRe.MatchString(e.Name()) {
				continue
			}
			if b, err := read(path.Join(in, e.Name())); err == nil {
				g.pieces[strings.TrimSuffix(e.Name(), ".js")] = gameCode{file: b}
				g.in = in
			}
		}
		if len(g.pieces) > 0 {
			break
		}
	}
	if len(g.pieces) == 0 {
		return nil, errors.New("there are no pieces in its folder")
	}
	return g, nil
}

// tidied puts right what a plan needs whoever wrote in it: an id for everything, worlds that are there.
func (p *gamePlan) tidied() {
	id := func(n *gameNamed) { n.ID = firstOf(n.ID, gameID(n.Name)); n.isNew = false }
	if p.Shop != nil && p.Money == nil { // the frame goes on without it, and calls them coins
		p.Money = &gameMoney{gameNamed{Name: "coins", What: "a small round shining coin"}}
	}
	if p.Hero != nil {
		id(&p.Hero.gameNamed)
	}
	p.Worlds = slices.DeleteFunc(p.Worlds, func(x *gameWorld) bool { return x == nil })
	for _, x := range p.Worlds {
		id(&x.gameNamed)
	}
	p.Monsters = slices.DeleteFunc(p.Monsters, func(x *gameMonster) bool { return x == nil })
	for _, x := range p.Monsters {
		id(&x.gameNamed)
	}
	p.Weapons = slices.DeleteFunc(p.Weapons, func(x *gameWeapon) bool { return x == nil })
	for _, x := range p.Weapons {
		id(&x.gameNamed)
	}
	p.Pickups = slices.DeleteFunc(p.Pickups, func(x *gamePickup) bool { return x == nil })
	for _, x := range p.Pickups {
		id(&x.gameNamed)
	}
	p.Wares = slices.DeleteFunc(p.Wares, func(x *gameWare) bool { return x == nil })
	for _, x := range p.Wares {
		id(&x.gameNamed)
	}
	if p.Boss != nil {
		if id(&p.Boss.gameNamed); p.Boss.World == "" && len(p.Worlds) > 0 {
			p.Boss.World = p.Worlds[len(p.Worlds)-1].ID
		}
	}
	if p.deep() {
		p.Bosses = slices.DeleteFunc(p.Bosses, func(x *gameBoss) bool { return x == nil })
		for _, x := range p.Bosses {
			id(&x.gameNamed)
		}
		p.sortBosses()
	}
}

// ---------- the numbers ----------

// gameTune is what makes a game hard or easy (tune.js). A program finds most of it by playing (hydra_game_play.go).
type gameTune struct {
	hard  []float64 // for each world
	slow  map[string]float64
	power map[string]float64
	rim   map[string]bool
	boss  map[string]gameBossTune
	price float64
	secs  float64

	more map[string]any  // the rest of a file that's there: what a person may have changed
	hand map[string]bool // the numbers no robot changes, by their names (numbersOf)
}

type gameBossTune struct {
	HP   float64 `json:"hp"`
	Ease float64 `json:"ease"`
}

func newGameTune(worlds int) *gameTune {
	t := &gameTune{slow: map[string]float64{}, power: map[string]float64{}, rim: map[string]bool{}, boss: map[string]gameBossTune{}, price: 1, more: map[string]any{}}
	t.secs = float64(clampInt(125/max(1, worlds), 26, 38))
	for range worlds {
		t.hard = append(t.hard, 1)
	}
	return t
}

func (t *gameTune) clone() *gameTune {
	q := *t
	q.hard, q.slow, q.power, q.rim, q.boss = slices.Clone(t.hard), maps.Clone(t.slow), maps.Clone(t.power), maps.Clone(t.rim), maps.Clone(t.boss)
	return &q
}

// gameTuneLines is what's in tune.js, in its order, and what each number does.
var gameTuneLines = []struct {
	key, says string
	usual     any // what the frame takes when it isn't there
}{
	{"hearts", "how many hearts the hero begins with", 3},
	{"speed", "how fast the ground goes by in the first world, in points a second", 112},
	{"faster", "how much faster in each world after it", 9},
	{"secs", "how many seconds a world takes to its end", nil},
	{"hard", "how hard each world is, one after another: 1 is even, more is harder", nil},
	{"gap", "seconds between two things that come, more or less", 1.25},
	{"drop", "seconds until the next weapon lies on the way", 13},
	{"gift", "seconds until the next thing to pick up does", 11},
	{"boss", "what a boss takes (hp), and how quick it is (ease: 1 is as it was written)", nil},
	{"price", "all prices in the shop times this", nil},
	{"power", "a weapon's damage times this", nil},
	{"slow", "how quick a monster is: 1 is as it was written", nil},
	{"rim", "who gets a light line around, and where, because the background would swallow it", nil},
}

func (t *gameTune) values() map[string]any {
	v := map[string]any{}
	for _, l := range gameTuneLines {
		if l.usual != nil {
			v[l.key] = l.usual
		}
	}
	maps.Copy(v, t.more)
	v["secs"], v["hard"], v["boss"], v["price"], v["power"], v["slow"], v["rim"] = t.secs, t.hard, t.boss, t.price, t.power, t.slow, t.rim
	return v
}

func (t *gameTune) js() string { b, _ := json.Marshal(t.values()); return string(b) }

func (t *gameTune) file() []byte {
	var b strings.Builder
	b.WriteString("// How hard the game is. A program found these numbers by playing it. Change one, and load the page again.\nwindow.TUNE = {\n")
	v := t.values()
	line := func(k, says string) {
		x, _ := json.Marshal(v[k])
		delete(v, k)
		if says != "" {
			b.WriteString(" // " + says + "\n")
		}
		fmt.Fprintf(&b, " %q: %s,\n", k, x)
	}
	for _, l := range gameTuneLines {
		line(l.key, l.says)
	}
	for _, k := range slices.Sorted(maps.Keys(v)) {
		line(k, "")
	}
	b.WriteString("};\n")
	return []byte(b.String())
}

// gameTuneIn is what a tune.js says. The frame takes a number in quotes as one, so here it is one too.
func gameTuneIn(b []byte) map[string]any {
	raw := gameWindowed(b, "window.TUNE")
	var plain func(v any) any
	plain = func(v any) any {
		switch v := v.(type) {
		case string:
			if n, ok := gameNumber(v); ok {
				return n
			}
		case []any:
			for i := range v {
				v[i] = plain(v[i])
			}
		case map[string]any:
			for k := range v {
				v[k] = plain(v[k])
			}
		}
		return v
	}
	for _, l := range gameTuneLines {
		if v, ok := raw[l.key]; ok {
			raw[l.key] = plain(v)
		}
	}
	return raw
}

// readGameTune takes the numbers of a game that's there.
func readGameTune(raw map[string]any, p *gamePlan) *gameTune {
	t := newGameTune(len(p.Worlds))
	b, _ := json.Marshal(raw)
	var v struct {
		Hard  []float64               `json:"hard"`
		Slow  map[string]float64      `json:"slow"`
		Power map[string]float64      `json:"power"`
		Rim   map[string]bool         `json:"rim"`
		Boss  map[string]gameBossTune `json:"boss"`
		Price float64                 `json:"price"`
		Secs  float64                 `json:"secs"`
		HP    float64                 `json:"boss_hp"` // as the first games had it, with one boss
		Ease  float64                 `json:"boss_ease"`
	}
	_ = json.Unmarshal(b, &v)
	copy(t.hard, v.Hard)
	maps.Copy(t.slow, v.Slow)
	maps.Copy(t.power, v.Power)
	maps.Copy(t.rim, v.Rim)
	maps.Copy(t.boss, v.Boss)
	if p.Boss != nil && v.HP > 0 {
		if _, ok := t.boss[p.Boss.ID]; !ok {
			t.boss[p.Boss.ID] = gameBossTune{v.HP, cmp.Or(v.Ease, 1)}
		}
	}
	t.price, t.secs = cmp.Or(v.Price, 1), cmp.Or(v.Secs, t.secs)
	for k, x := range raw {
		if !slices.Contains([]string{"hard", "slow", "power", "rim", "boss", "price", "secs", "boss_hp", "boss_ease"}, k) {
			t.more[k] = x
		}
	}
	return t
}

// gameLineIn is the line a stack names in a piece's file, 0 for none.
func gameLineIn(key, stack string) int {
	m := regexp.MustCompile(`\b` + regexp.QuoteMeta(key) + `\.js(?:` + "`" + `, line |:)(\d+)`).FindStringSubmatch(stack)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}
