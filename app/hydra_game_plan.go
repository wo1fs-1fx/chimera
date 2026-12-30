package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The plan of a pixel game (hydra_game.go): what there is, by what name, how each thing behaves. A model writes it, a
// program holds it against its form (readGamePlan) and against the game that's there already, and only the parts with a
// fault go back. In the finished game it's plan.js, which the frame reads (hydra_game/frame.js), and from which a later
// message goes on.

// gamePlan is that plan. A list of bosses, also an empty one, tells the frame to play the deeper way: something to collect
// on the way, and a map.
type gamePlan struct {
	Title    string         `json:"title"`
	Story    string         `json:"story"`           // on the first screen, as long as the game lives
	Later    []string       `json:"later,omitempty"` // and a line for each time more was put into it
	Look     string         `json:"look"`
	Hero     *gameHero      `json:"hero"`
	Worlds   []*gameWorld   `json:"worlds"`
	Monsters []*gameMonster `json:"monsters"`
	Weapons  []*gameWeapon  `json:"weapons"`
	Pickups  []*gamePickup  `json:"pickups"`
	Boss     *gameBoss      `json:"boss"` // the one at the end of the last world
	Bosses   []*gameBoss    `json:"bosses"`
	Money    *gameMoney     `json:"money,omitempty"`
	Shop     *gameShop      `json:"shop,omitempty"`
	Wares    []*gameWare    `json:"wares,omitempty"`

	own map[string]any // what somebody wrote into plan.js besides (hydra_game_hands.go)
}

// gameNamed is what every thing in a plan has. Its id is its file's name, after its kind.
type gameNamed struct {
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	What string `json:"what"`

	isNew bool           // it's to be made: it isn't in the game that's there
	own   map[string]any // what somebody wrote beside these
}

type gameHero struct{ gameNamed }

type gameWorld struct {
	gameNamed
	Colours []string `json:"colours"` // the sky, what's far, what's near, the ground, a bright accent
	Stands  string   `json:"stands"`
	Floats  string   `json:"floats"`
	Block   string   `json:"block"`
	Music   string   `json:"music"`
}

type gameMonster struct {
	gameNamed
	Moves   string   `json:"moves"`
	Attacks string   `json:"attacks"`
	Worlds  []string `json:"worlds"` // by their ids
}

type gameWeapon struct {
	gameNamed
	Shoots string `json:"shoots"`
}

type gamePickup struct {
	gameNamed
	Does string `json:"does"`
}

type gameBoss struct {
	gameNamed
	World   string   `json:"world,omitempty"`
	Attacks []string `json:"attacks"`
}

type gameMoney struct{ gameNamed }

type gameShop struct {
	gameNamed
	Keeper string `json:"keeper"`
}

type gameWare struct {
	gameNamed
	Does  string `json:"does"`
	Price int    `json:"price"`
}

// gameByID is a thing by its id, nil when it isn't there.
func gameByID[T interface{ id() string }](list []T, id string) (none T) {
	for _, x := range list {
		if x.id() == id {
			return x
		}
	}
	return none
}

func (n *gameNamed) id() string { return n.ID }

func (p *gamePlan) world(id string) *gameWorld     { return gameByID(p.Worlds, id) }
func (p *gamePlan) monster(id string) *gameMonster { return gameByID(p.Monsters, id) }
func (p *gamePlan) weapon(id string) *gameWeapon   { return gameByID(p.Weapons, id) }
func (p *gamePlan) pickup(id string) *gamePickup   { return gameByID(p.Pickups, id) }
func (p *gamePlan) bossOf(id string) *gameBoss     { return gameByID(p.allBosses(), id) }
func (p *gamePlan) ware(id string) *gameWare       { return gameByID(p.Wares, id) }

func (p *gamePlan) worldName(id string) string {
	if w := p.world(id); w != nil {
		return w.Name
	}
	return id
}

// deep is whether the frame plays it the deeper way.
func (p *gamePlan) deep() bool { return p.Bosses != nil }

// allBosses is the bosses in the order of their worlds.
func (p *gamePlan) allBosses() []*gameBoss {
	if p.deep() || p.Boss == nil {
		return p.Bosses
	}
	return []*gameBoss{p.Boss}
}

// greatest is whether a boss ends the game.
func (p *gamePlan) greatest(b *gameBoss) bool {
	all := p.allBosses()
	return len(all) > 0 && all[len(all)-1] == b
}

func (p *gamePlan) clone() *gamePlan {
	var q gamePlan
	b, _ := json.Marshal(p)
	_ = json.Unmarshal(b, &q)
	q.own = p.own
	for i, x := range p.Worlds {
		q.Worlds[i].isNew, q.Worlds[i].own = x.isNew, x.own
	}
	for i, x := range p.Monsters {
		q.Monsters[i].isNew, q.Monsters[i].own = x.isNew, x.own
	}
	for i, x := range p.Weapons {
		q.Weapons[i].isNew, q.Weapons[i].own = x.isNew, x.own
	}
	for i, x := range p.Pickups {
		q.Pickups[i].isNew, q.Pickups[i].own = x.isNew, x.own
	}
	for i, x := range p.Bosses {
		q.Bosses[i].isNew, q.Bosses[i].own = x.isNew, x.own
	}
	for i, x := range p.Wares {
		q.Wares[i].isNew, q.Wares[i].own = x.isNew, x.own
	}
	if p.Shop != nil {
		q.Shop.isNew, q.Shop.own = p.Shop.isNew, p.Shop.own
	}
	if p.Money != nil {
		q.Money.isNew, q.Money.own = p.Money.isNew, p.Money.own
	}
	if p.Hero != nil {
		q.Hero.isNew, q.Hero.own = p.Hero.isNew, p.Hero.own
	}
	if n := len(q.Bosses); q.deep() && n > 0 {
		q.Boss = q.Bosses[n-1]
	} else if p.Boss != nil {
		q.Boss.isNew, q.Boss.own = p.Boss.isNew, p.Boss.own
	}
	return &q
}

// gamePieceOf is a piece's kind and its id, which its key joins: monster-emberjaw.
func gamePieceOf(key string) (kind, id string) {
	kind, id, _ = strings.Cut(key, "-")
	return kind, id
}

// keys is every piece the plan names.
func (p *gamePlan) keys() (out []string) {
	if p.Hero != nil {
		out = append(out, "hero")
	}
	for _, w := range p.Worlds {
		out = append(out, "world-"+w.ID)
	}
	for _, m := range p.Monsters {
		out = append(out, "monster-"+m.ID)
	}
	for _, w := range p.Weapons {
		out = append(out, "weapon-"+w.ID)
	}
	for _, x := range p.Pickups {
		out = append(out, "pickup-"+x.ID)
	}
	for _, b := range p.allBosses() {
		out = append(out, "boss-"+b.ID)
	}
	if p.Shop != nil {
		out = append(out, "coin", "shop", "music-shop")
	} else if p.deep() && p.Money != nil {
		out = append(out, "coin")
	}
	for _, w := range p.Wares {
		out = append(out, "ware-"+w.ID)
	}
	for _, w := range p.Worlds {
		out = append(out, "music-"+w.ID)
	}
	if len(p.allBosses()) > 0 {
		out = append(out, "music-boss")
	}
	return append(out, "effects")
}

// names is whether it names a piece.
func (p *gamePlan) names(key string) bool { return slices.Contains(p.keys(), key) }

// without is the plan with only what there are pieces for. What one collects, the shop and what's in it have a plain
// picture in the frame until theirs come.
func (p *gamePlan) without(there func(key string) bool) *gamePlan {
	q := p.clone()
	has := func(kind string, id string) bool { // what was there before stays, also when somebody has taken its file away
		return there(kind+"-"+id) || !p.isNew(kind+"-"+id)
	}
	worlds := slices.DeleteFunc(slices.Clone(q.Worlds), func(w *gameWorld) bool { return !has("world", w.ID) })
	if len(worlds) > 0 {
		q.Worlds = worlds
	} else {
		q.Worlds = q.Worlds[:min(1, len(q.Worlds))]
	}
	q.Monsters = slices.DeleteFunc(q.Monsters, func(m *gameMonster) bool { return !has("monster", m.ID) })
	q.Weapons = slices.DeleteFunc(q.Weapons, func(w *gameWeapon) bool { return !has("weapon", w.ID) })
	q.Pickups = slices.DeleteFunc(q.Pickups, func(x *gamePickup) bool { return !has("pickup", x.ID) })
	gone := func(b *gameBoss) bool { return !has("boss", b.ID) || b.World != "" && q.world(b.World) == nil }
	if q.deep() {
		q.Bosses = slices.DeleteFunc(q.Bosses, gone)
		q.Boss = nil
		if n := len(q.Bosses); n > 0 {
			q.Boss = q.Bosses[n-1]
		}
	} else if q.Boss != nil && gone(q.Boss) {
		q.Boss = nil
	}
	for _, w := range q.Worlds { // a new world whose monsters didn't come gets the others
		if w.isNew && q.livingIn(w.ID) < min(2, len(q.Monsters)) {
			for _, m := range q.Monsters {
				if !slices.Contains(m.Worlds, w.ID) {
					m.Worlds = append(m.Worlds, w.ID)
				}
			}
		}
	}
	return q
}

func (p *gamePlan) livingIn(world string) (n int) {
	for _, m := range p.Monsters {
		if slices.Contains(m.Worlds, world) {
			n++
		}
	}
	return n
}

// colours is a world's five.
func (w *gameWorld) colours() []string {
	return append(slices.Clone(w.Colours), gameColours[min(len(w.Colours), len(gameColours)):]...)[:5]
}

var gameColours = []string{"#30405c", "#46506a", "#5c5a6c", "#3c342e", "#f0c060"}

// behind says what a monster stands in front of there: one in four drowned in its world, and had to be painted again.
func (w *gameWorld) behind() string {
	var sum [3]float64
	c := w.colours()[:3] // the sky, what's far and what's near
	for _, s := range c {
		n, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
		for i := range sum {
			sum[i] += float64(n>>(16-8*i)&255) / float64(len(c))
		}
	}
	light := .3*sum[0] + .59*sum[1] + .11*sum[2]
	about := fmt.Sprintf("#%02x%02x%02x", int(sum[0]), int(sum[1]), int(sum[2]))
	switch {
	case light < 95:
		return "it stands in front of something dark, about " + about + ", so its large shapes are clearly lighter than that"
	case light > 160:
		return "it stands in front of something light, about " + about + ", so its large shapes are clearly darker than that"
	}
	return "it stands in front of about " + about + ", so its large shapes are clearly lighter or darker, or of quite another colour"
}

// ---------- reading an answer ----------

var gameThought = regexp.MustCompile(`(?s)<think>.*?</think>`)

// gameBlock is a code block of an answer.
type gameBlock struct {
	lang, text string
	open       bool // its end is missing: the answer was cut off, or the last line forgotten
}

// gameBlocks is the code blocks of an answer in their order.
func gameBlocks(answer string) (out []gameBlock) {
	var now *gameBlock
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		switch {
		case now == nil && strings.HasPrefix(t, "```"):
			now, lines = &gameBlock{lang: strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "`")))}, nil
		case now != nil && t == "```":
			now.text = strings.Join(lines, "\n")
			out, now = append(out, *now), nil
		case now != nil:
			lines = append(lines, l)
		}
	}
	if now != nil {
		now.text, now.open = strings.Join(lines, "\n"), true
		out = append(out, *now)
	}
	return out
}

// gameJSON is the JSON in an answer, whatever stands around it: the largest block of it. nil when it was cut off, or is
// broken beyond what a program can put right (trailing commas, comments, line breaks in a text).
func gameJSON(answer string) map[string]any {
	answer = gameThought.ReplaceAllString(answer, "")
	tries := []string{}
	for _, b := range gameBlocks(answer) {
		if b.lang == "" || strings.HasPrefix(b.lang, "json") || strings.HasPrefix(b.lang, "js") {
			tries = append(tries, b.text)
		}
	}
	slices.SortStableFunc(tries, func(a, b string) int { return len(b) - len(a) })
	for _, s := range append(tries, answer) {
		from, to := strings.Index(s, "{"), strings.LastIndex(s, "}")
		if from < 0 || to < from {
			continue
		}
		s = s[from : to+1]
		var v map[string]any
		if json.Unmarshal([]byte(s), &v) == nil {
			return v
		}
		v = nil
		if json.Unmarshal([]byte(tidyJSON(s)), &v) == nil {
			return v
		}
	}
	return nil
}

// gameJSONOf is gameJSON for an answer that was asked for only some parts of a plan. Many leave the braces around them away:
// "monsters": [ … ], or only the list when it's one part.
func gameJSONOf(answer string, parts []string) map[string]any {
	if v := gameJSON(answer); v != nil && (len(parts) == 0 || slices.ContainsFunc(parts, func(p string) bool { return v[p] != nil })) || len(parts) == 0 {
		return v
	}
	answer = gameThought.ReplaceAllString(answer, "")
	tries := []string{answer}
	for _, b := range gameBlocks(answer) {
		tries = append(tries, b.text)
	}
	slices.SortStableFunc(tries, func(a, b string) int { return len(a) - len(b) })
	for _, s := range tries {
		at := len(s)
		for _, p := range parts {
			if m := regexp.MustCompile(`"?` + p + `"?\s*:\s*[\[{"]`).FindStringIndex(s); m != nil {
				at = min(at, m[0])
			}
		}
		var v map[string]any
		if to := strings.LastIndexAny(s, `]}"`); to > at {
			if one := "{" + s[at:to+1] + "}"; json.Unmarshal([]byte(tidyJSON(one)), &v) == nil {
				return v
			}
		}
		if from, to := strings.IndexByte(s, '['), strings.LastIndexByte(s, ']'); len(parts) == 1 && from >= 0 && to > from {
			var list []any
			if json.Unmarshal([]byte(tidyJSON(s[from:to+1])), &list) == nil && len(list) > 0 {
				return map[string]any{parts[0]: list}
			}
		}
	}
	return nil
}

// tidyJSON takes out what JSON doesn't allow and models and people write all the same: comments, a comma too many, line
// breaks and tabs in a text, names without quotes.
func tidyJSON(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"' || c == '\'':
			end := i + 1
			for end < len(s) && s[end] != c {
				if s[end] == '\\' {
					end++
				}
				end++
			}
			text := s[i+1 : min(end, len(s))]
			if c == '\'' {
				text = strings.ReplaceAll(strings.ReplaceAll(text, `\'`, `'`), `"`, `\"`)
			}
			b.WriteByte('"')
			for _, r := range text {
				switch r {
				case '\n':
					b.WriteString(`\n`)
				case '\r':
				case '\t':
					b.WriteString(`\t`)
				default:
					b.WriteRune(r)
				}
			}
			b.WriteByte('"')
			i = end + 1
		case strings.HasPrefix(s[i:], "//"):
			if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(s)
			}
		case strings.HasPrefix(s[i:], "/*"):
			if n := strings.Index(s[i:], "*/"); n >= 0 {
				i += n + 2
			} else {
				i = len(s)
			}
		case c == ',':
			rest := strings.TrimLeft(afterComments(s[i+1:]), " \t\r\n")
			if rest == "" || rest[0] == '}' || rest[0] == ']' {
				i++
				continue
			}
			b.WriteByte(c)
			i++
		case c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			end := i
			for end < len(s) && (s[end] == '_' || s[end] == '$' || s[end] >= '0' && s[end] <= '9' || s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z') {
				end++
			}
			word := s[i:end]
			if strings.HasPrefix(strings.TrimLeft(s[end:], " \t\r\n"), ":") {
				word = `"` + word + `"`
			}
			b.WriteString(word)
			i = end
		case c == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' && (i == 0 || s[i-1] < '0' || s[i-1] > '9'): // .5
			b.WriteString("0.")
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// afterComments is the text from its first sign that's neither in a comment nor a space.
func afterComments(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "//"):
			_, s, _ = strings.Cut(s, "\n")
		case strings.HasPrefix(s, "/*"):
			_, s, _ = strings.Cut(s, "*/")
		default:
			return s
		}
	}
}

// gameText is a text in one line, whatever a model gave for it: a list is joined.
func gameText(v any, most int) string {
	s := ""
	switch v := v.(type) {
	case nil:
	case string:
		s = v
	case []any:
		var l []string
		for _, x := range v {
			l = append(l, gameText(x, most))
		}
		s = strings.Join(l, ", ")
	default:
		s = fmt.Sprint(v)
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}

func gameNumber(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

// gameThings is a list of things that have a name.
func gameThings(raw map[string]any, part string, most int) (out []map[string]any) {
	list, _ := raw[part].([]any)
	for _, v := range list {
		if m, ok := v.(map[string]any); ok && gameText(m["name"], 60) != "" && len(out) < most {
			out = append(out, m)
		}
	}
	return out
}

func gameList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	if v == nil {
		return nil
	}
	return []any{v}
}

var gameHex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// plainLetters is what's left of letters like é without their signs, for a file's name.
var plainLetters = strings.NewReplacer("à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ā", "a", "æ", "ae", "ç", "c", "ć", "c", "č", "c", "ď", "d", "đ", "d", "è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ę", "e", "ě", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i", "ł", "l", "ñ", "n", "ń", "n", "ň", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ō", "o", "ő", "o", "œ", "oe", "ř", "r", "ś", "s", "š", "s", "ş", "s", "ß", "ss",
	"ť", "t", "ù", "u", "ú", "u", "û", "u", "ü", "u", "ū", "u", "ů", "u", "ű", "u", "ý", "y", "ÿ", "y", "ź", "z", "ż", "z", "ž", "z", "'", "", "’", "")

// gameID is a name as its file has it. One with letters no file's name can have gets a short sum of itself, so that two such
// names stay two.
func gameID(name string) string {
	plain := plainLetters.Replace(strings.ToLower(gameSounds.Replace(name)))
	s, most, sum := strings.Trim(pictureSlugRe.ReplaceAllString(plain, "-"), "-"), 28, ""
	if strings.ContainsFunc(plain, func(r rune) bool { return r > unicode.MaxASCII && unicode.IsLetter(r) }) {
		most, sum = 21, "-"+gameSum([]byte(plain))[:6]
	}
	if len(s) > most {
		s = strings.Trim(s[:most], "-")
	}
	return firstOf(strings.Trim(s+sum, "-"), "x")
}

// gameWordOf is one of the agreed words, also when it came in another form ("fly", "shooting").
func gameWordOf(v any, list []gameWord) string {
	s := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, gameText(v, 80)))
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	for _, w := range list {
		if w.word == s {
			return s
		}
	}
	for _, w := range list {
		if strings.Contains(s, strings.TrimRight(w.word, "s")) || len(s) >= 4 && len(w.word) >= 4 && s[:4] == w.word[:4] {
			return w.word
		}
	}
	return ""
}

// ---------- how much of everything ----------

// gameSpan is how many of something a plan is asked for.
type gameSpan struct{ least, most int }

func exactly(n int) gameSpan { return gameSpan{n, n} }

var gameNumbers = []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty"}

func numberWord(n int) string {
	if n >= 0 && n < len(gameNumbers) {
		return gameNumbers[n]
	}
	return strconv.Itoa(n)
}

func (s gameSpan) words() string {
	switch s.most - s.least {
	case 0:
		return numberWord(s.most)
	case 1:
		return numberWord(s.least) + " or " + numberWord(s.most)
	}
	return numberWord(s.least) + " to " + numberWord(s.most)
}

// of is that many of them, in words.
func (s gameSpan) of(one, many string) string {
	if s.most == 1 {
		many = one
	}
	return s.words() + " " + many
}

func (s gameSpan) are() string {
	if s.most == 1 {
		return "is"
	}
	return "are"
}

// middle is about how many it will be.
func (s gameSpan) middle() float64 { return float64(s.least+s.most) / 2 }

// gameWant is how much of everything a plan is asked for. What has 0 isn't asked for.
type gameWant struct {
	worlds, monsters, weapons, pickups, wares gameSpan
	bosses                                    string   // where there's one: gameBossesLast …
	some                                      int      // how many bosses, for gameBossesSome
	own                                       int      // how many monsters every world has at least, when the message says so (0: perWorld)
	shop                                      bool     // what one collects, a shop, and things to buy there
	less                                      []string // what was asked for and is more than is made in one go, in words
	notes                                     []string // and what else isn't as it was asked for, for the reply
}

// Where the bosses are. "" is none.
const (
	gameBossesLast = "last" // at the end of the last world
	gameBossesOne  = "one"  // of any world that has none
	gameBossesNew  = "new"  // of every new world
	gameBossesEach = "each" // of every world that has none, also of those that were there
	gameBossesSome = "some" // of so many worlds
)

// bossesIn is how many there will be: with so many new worlds, and so many old ones that have none.
func (w gameWant) bossesIn(worlds, bare int) int {
	return map[string]int{gameBossesLast: 1, gameBossesOne: 1, gameBossesNew: worlds, gameBossesEach: worlds + bare, gameBossesSome: w.some}[w.bosses]
}

// more than that isn't made in one go: a plan of it comes back cut off, and it would take hours.
const (
	gameWorldsMost   = 8
	gameMonstersMost = 24
	gameWaresMost    = 8 // as many as the shop has room for
)

// deep is whether the frame is to play it the deeper way: a boss at any world, a map, something to collect.
func (w gameWant) deep(old *gamePlan) bool {
	if old != nil {
		return w.shop || w.worlds.most > 0 || w.bosses != ""
	}
	return w.shop || w.bosses != "" && w.bosses != gameBossesLast
}

// parts is the parts a plan of this has, in their order. more: it's added to a game that's there.
func (w gameWant) parts(more bool) (out []string) {
	if !more {
		out = append(out, "title")
	}
	out = append(out, "story")
	if !more {
		out = append(out, "look", "hero")
	}
	for _, x := range []struct {
		part string
		s    gameSpan
	}{{"worlds", w.worlds}, {"monsters", w.monsters}, {"weapons", w.weapons}, {"pickups", w.pickups}} {
		if x.s.most > 0 {
			out = append(out, x.part)
		}
	}
	switch {
	case w.bosses == gameBossesLast && !more && !w.shop:
		out = append(out, "boss")
	case w.bosses != "":
		out = append(out, "bosses")
	}
	if w.shop {
		out = append(out, "money", "shop")
	}
	if w.wares.most > 0 {
		out = append(out, "wares")
	}
	return out
}

// perWorld is how many monsters each world has at least, by how many there are to share out: each lives in one or two.
func perWorld(monsters, worlds int) int {
	if worlds == 0 {
		return 0
	}
	return clampInt(min(3*monsters/(2*worlds), monsters), 1, 3) // and no more than there are: a world with two new monsters
}

// kinds is how many different ways to move, or to attack, there are to be among so many.
func kindsAmong(n, most int) int { return min(most, max(1, n-n/4)) }

// gameLadder is how large a game is when nobody says, from the smallest that's still one.
var gameLadder = []gameWant{
	{worlds: exactly(2), monsters: gameSpan{4, 5}, weapons: exactly(2), pickups: exactly(2), bosses: gameBossesLast},
	{worlds: exactly(3), monsters: gameSpan{7, 8}, weapons: gameSpan{3, 4}, pickups: exactly(3), bosses: gameBossesLast},
	{worlds: exactly(4), monsters: gameSpan{10, 12}, weapons: exactly(5), pickups: gameSpan{3, 4}, bosses: gameBossesLast},
	{worlds: gameSpan{4, 5}, monsters: gameSpan{12, 14}, weapons: gameSpan{5, 6}, pickups: gameSpan{4, 5}, bosses: gameBossesLast},
	{worlds: exactly(5), monsters: gameSpan{14, 15}, weapons: exactly(6), pickups: exactly(5), wares: gameSpan{6, 8}, bosses: gameBossesEach, shop: true},
}

// gameMoreLadder is that for what's added.
var gameMoreLadder = []gameWant{
	{worlds: exactly(1), monsters: exactly(3), weapons: exactly(1), bosses: gameBossesLast},
	{worlds: exactly(2), monsters: gameSpan{5, 6}, weapons: exactly(2), wares: exactly(6), bosses: gameBossesLast, shop: true},
	{worlds: exactly(3), monsters: gameSpan{8, 9}, weapons: gameSpan{3, 4}, wares: gameSpan{6, 8}, bosses: gameBossesEach, shop: true},
	{worlds: exactly(4), monsters: gameSpan{10, 12}, weapons: gameSpan{4, 5}, wares: gameSpan{6, 8}, bosses: gameBossesEach, shop: true},
}

// What a piece takes to write, in tokens, with what goes back and forth over its faults: the middle of the three games of
// Dec 29 2026.
var gameTokens = map[string]float64{"hero": 4000, "world": 4800, "monster": 3300, "boss": 5000, "weapon": 1200, "pickup": 850, "ware": 1500, "coin": 750, "shop": 4300, "music": 400, "effects": 1100}

// tokens is about how many a game of that size takes. bare is how many worlds have no boss yet.
func (w gameWant) tokens(first bool, bare int) float64 {
	t := gameTokens
	n := w.worlds.middle()
	sum := n*(t["world"]+t["music"]) + w.monsters.middle()*t["monster"] + w.weapons.middle()*t["weapon"] + w.pickups.middle()*t["pickup"] + w.wares.middle()*t["ware"]
	sum += float64(w.bossesIn(w.worlds.most, bare)) * t["boss"]
	if w.shop {
		sum += t["coin"] + t["shop"] + t["music"]
	}
	if first {
		sum += t["hero"] + t["effects"] + t["music"]
	}
	return sum
}

// sized puts what the message says in the place of what a program would have picked. old is the game that's there, or nil.
func (w gameWant) sized(a gameAsks, old *gamePlan) gameWant {
	tooMany := func(n int, words string) { w.less = append(w.less, numberWord(n)+" "+words) }
	put := func(s *gameSpan, what, words string, most int) {
		if n, ok := a.n[what]; ok && n >= 0 {
			if n > most {
				tooMany(n, words)
			}
			*s = exactly(min(n, most))
		}
	}
	worlds := w.worlds.most
	put(&w.worlds, "worlds", "worlds", gameWorldsMost)
	if n, ok := a.n["monsters"]; (!ok || n < 0) && w.worlds.most != worlds && w.monsters.most > 0 { // as many as so many worlds need
		w.monsters = gameSpan{clampInt(w.worlds.most*5/2, 3, gameMonstersMost-2), clampInt(w.worlds.most*3, 3, gameMonstersMost)}
	}
	put(&w.monsters, "monsters", "monsters", gameMonstersMost)
	put(&w.weapons, "weapons", "weapons", len(gameShoots))
	put(&w.pickups, "pickups", "things to pick up", len(gameDoes))

	// what's said of each world
	places := w.worlds.least
	if old != nil && w.worlds.most == 0 {
		places = len(old.Worlds)
	}
	each := func(s *gameSpan, what, words string, usual, most int) (n int) {
		n = a.each[what]
		if n < 1 || places == 0 {
			return 0
		}
		if all := a.n[what]; n > usual && all > 0 && all < n { // "six kinds of monsters, and fifteen to fight in each world"
			return 0
		}
		w.worlds.most = w.worlds.least // else nobody knows how many that is
		if all := n * places; all <= most {
			*s = exactly(all)
		} else if n > usual && !a.alone[what] { // "four worlds, each with a boss, twelve monsters and five weapons": that's for all of them together
			*s = exactly(min(n, most))
			return 0
		} else {
			tooMany(n, words+" in each world")
			*s = exactly(max(most/places*places, min(places, most)))
			n = most / places
		}
		return n
	}
	w.own = each(&w.monsters, "monsters", "monsters", 6, gameMonstersMost)
	each(&w.weapons, "weapons", "weapons", 2, len(gameShoots))
	each(&w.pickups, "pickups", "things to pick up", 2, len(gameDoes))
	if n := a.each["monsters"]; n < 0 && places > 0 { // its own monsters
		w.own = 2
		w.monsters = gameSpan{clampInt(max(w.monsters.least, 2*places), 2, gameMonstersMost), clampInt(max(w.monsters.most, 3*places), 3, gameMonstersMost)}
	}

	bare, every := 0, gameBossesEach // for a new game every world is a new one
	if old != nil {
		bare = len(old.bare())
		if w.worlds.most > 0 && !a.all {
			every = gameBossesNew
		}
	}
	n, ok := a.n["bosses"]
	if most := w.worlds.most + bare; ok && n > most && most > 0 {
		w.notes = append(w.notes, fmt.Sprintf("You asked for %s bosses: a world has one at its end, so there's room for %s.", numberWord(n), numberWord(most)))
	}
	switch {
	case a.each["bosses"] > 0, ok && n < 0: // a boss at the end of each; "bosses"
		w.bosses = every
	case ok && n == 0:
		w.bosses = ""
	case ok && n == 1:
		w.bosses = gameBossesLast
	case ok && n >= w.worlds.most+bare:
		w.bosses = gameBossesEach
	case ok && old != nil && n == w.worlds.most:
		w.bosses = gameBossesNew
	case ok:
		w.bosses, w.some = gameBossesSome, n
	}
	if a.shop && w.wares.most == 0 {
		w.shop, w.wares = true, gameSpan{6, 8}
	}
	if w.shop {
		put(&w.wares, "wares", "things to buy", gameWaresMost)
	}
	return w
}

// firstWant is how large a new game is: as large as the message says, and as large as these computers make in about half an
// hour where it doesn't. rate is how many tokens a second they write together.
func firstWant(asks gameAsks, rate float64, better bool) gameWant {
	pick := gameLadder[0].sized(asks, nil)
	for i, w := range gameLadder[1:] {
		if w = w.sized(asks, nil); i+1 <= asks.rung() && w.tokens(true, 0)*gameTimes(better)/rate <= gameMinutes(better)*60 {
			pick = w
		}
	}
	for _, s := range []*gameSpan{&pick.worlds, &pick.monsters, &pick.weapons} {
		if s.most < 1 {
			*s = exactly(1)
		}
	}
	return pick
}

// rung is how far up the ladder a game goes whose worlds or monsters the message counts: the rest is in proportion.
func (a gameAsks) rung() int {
	top := len(gameLadder) - 1
	if n := a.n["worlds"]; n > 0 {
		return clampInt(n-2, 0, top-1)
	}
	if n := a.n["monsters"]; n > 0 {
		return clampInt((n-2)/3, 0, top-1)
	}
	return top
}

// gameMinutes is how long the pieces of a game may take whose size nobody has said.
func gameMinutes(better bool) float64 {
	if better {
		return 40
	}
	return 24
}

// gameTimes is how often a piece is written, all in all, when several are made of what one sees most.
func gameTimes(better bool) float64 {
	if better {
		return 2.1
	}
	return 1
}

// beside is what a message asks for when the game has this much already: "four worlds in total" are two more for one with two,
// and so is "add world 3 and world 4". Where nothing can be read, it's some of what the message names.
func (a gameAsks) beside(old *gamePlan) gameAsks {
	if a.n = maps.Clone(a.n); a.n == nil {
		a.n = map[string]int{}
	}
	there := map[string]int{"worlds": len(old.Worlds), "monsters": len(old.Monsters), "weapons": len(old.Weapons)}
	for what, whole := range a.whole {
		if n := a.n[what]; whole && n > there[what] {
			a.n[what] = n - there[what]
		}
	}
	if n := a.upTo - len(old.Worlds); n > 0 && !a.spoken("worlds") {
		a.n["worlds"] = min(n, gameWorldsMost)
	}
	if a.nothing() {
		maps.Copy(a.n, a.named)
	}
	return a
}

// moreWant is how much is added to a game: what the message speaks of, and some of everything when it speaks of nothing.
func moreWant(asks gameAsks, old *gamePlan, rate float64, better bool) (want gameWant) {
	bare := len(old.bare())
	asks = asks.beside(old)
	for i, w := range gameMoreLadder {
		if !asks.nothing() { // only what it speaks of, and what that needs
			if !asks.spoken("worlds") {
				w.worlds = gameSpan{}
				w.monsters = gameSpan{clampInt(2+i, 2, 6), clampInt(3+i, 3, 6)}
			}
			if !asks.spoken("monsters") && !asks.spoken("worlds") {
				w.monsters = gameSpan{}
			}
			if !asks.spoken("weapons") {
				w.weapons = gameSpan{}
			}
			if asks.spoken("pickups") {
				w.pickups = exactly(2)
			}
			if !asks.spoken("bosses") && !asks.spoken("worlds") {
				w.bosses = ""
			}
			if !asks.spoken("bosses") && w.bosses == gameBossesEach {
				w.bosses = gameBossesLast
			}
			if !asks.shop && !asks.spoken("wares") {
				w.shop, w.wares = false, gameSpan{}
			}
		}
		w = w.sized(asks, old).fitting(old)
		if i == 0 || w.tokens(false, bare)*gameTimes(better)/rate <= gameMinutes(better)*60 {
			want = w
		}
	}
	return want
}

// fitting takes out what the game has already, or has no room for.
func (w gameWant) fitting(old *gamePlan) gameWant {
	if n := len(gameDoes) - len(old.Pickups); w.pickups.most > n {
		w.pickups = exactly(max(0, n))
	}
	if old.Shop != nil {
		w.shop = false
		n := min(gameWaresMost, len(gameWares)) - len(old.Wares)
		if w.wares.most > n {
			w.wares = gameSpan{min(w.wares.least, max(0, n)), max(0, n)}
		}
	}
	if n := len(shootsFree(old, 1)); len(old.Weapons) > 0 && w.weapons.most > n { // each shoots another way
		w.weapons = gameSpan{min(w.weapons.least, n), n}
	}
	if w.worlds.most == 0 && w.bosses != "" { // for the worlds that are there
		if bare := len(old.bare()); bare == 0 {
			w.bosses = ""
		} else if w.bosses == gameBossesLast {
			w.bosses = gameBossesOne
		} else if w.bosses == gameBossesSome && w.some >= bare {
			w.bosses = gameBossesEach
		}
	}
	return w
}

func (w gameWant) nothing() bool {
	return w.worlds.most+w.monsters.most+w.weapons.most+w.pickups.most+w.wares.most == 0 && w.bosses == "" && !w.shop
}

// bare is the worlds without a boss.
func (p *gamePlan) bare() (out []*gameWorld) {
	has := map[string]bool{}
	for i, b := range p.allBosses() {
		if b.World == "" && i == len(p.allBosses())-1 && len(p.Worlds) > 0 {
			has[p.Worlds[len(p.Worlds)-1].ID] = true
		}
		has[b.World] = true
	}
	for _, w := range p.Worlds {
		if !has[w.ID] {
			out = append(out, w)
		}
	}
	return out
}

// ---------- the form of a plan ----------

// gameFault is what a program found: the same key is the same fault, the text is what the model is told.
type gameFault struct {
	key, text string
	line      int
	part      string // of a plan
	small     bool   // worth one more try, and not a second one
}

func faultKeys(list []gameFault) (out []string) {
	for _, f := range list {
		out = append(out, f.key)
	}
	return out
}

func gameNoJSON() []gameFault {
	return []gameFault{{key: "json", text: "There is no complete JSON object in the answer (it is cut off, or a comma or a quote is wrong)."}}
}

// gameReader holds an answer against the form.
type gameReader struct {
	raw    map[string]any
	want   gameWant
	old    *gamePlan // the game that's there; nil: none
	plan   *gamePlan // what comes of it: old and new together
	faults []gameFault
	banned map[string]bool
	there  map[string]bool // what the game has already
	used   map[string]bool
	called map[string]string // the new worlds' ids by their names, as they were written
}

func (r *gameReader) bad(key, part, format string, args ...any) {
	r.faults = append(r.faults, gameFault{key: key, part: part, text: fmt.Sprintf(format, args...)})
}

// little is bad for what does no harm when it stays.
func (r *gameReader) little(key, part, format string, args ...any) {
	r.bad(key, part, format, args...)
	r.faults[len(r.faults)-1].small = true
}

// pairsFree says which attacks nobody has yet who moves like that.
func pairsFree(moves string, had ...map[[2]string]string) string {
	free := slices.DeleteFunc(gameWordsOf(gameAttacks), func(a string) bool {
		if a == "drops" && !slices.Contains([]string{"flies", "swoops", "circles"}, moves) {
			return true
		}
		return slices.ContainsFunc(had, func(m map[[2]string]string) bool { _, ok := m[[2]string{moves, a}]; return ok })
	})
	if len(free) == 0 {
		return fmt.Sprintf(` With "%s" there's none left: it has to move another way.`, moves)
	}
	return fmt.Sprintf(` Free with "%s": %s.`, moves, strings.Join(free, ", "))
}

// gameLifted puts the parts of a plan side by side that a model has put into one another: what's to buy into the shop, a boss
// or its monsters into the world they belong to, or all of it into a "plan". On Dec 29 2026 that cost a minute's round, in
// which all of it came again.
func gameLifted(raw map[string]any) map[string]any {
	if len(raw) == 1 {
		for _, v := range raw {
			if m, ok := v.(map[string]any); ok && (m["story"] != nil || m["worlds"] != nil || m["monsters"] != nil) {
				raw = m
			}
		}
	}
	out := maps.Clone(raw)
	none := func(part string) bool { return len(gameList(out[part])) == 0 }
	if shop, ok := out["shop"].(map[string]any); ok {
		for _, k := range []string{"wares", "things", "items", "goods", "things to buy"} {
			if l, ok := shop[k].([]any); ok && none("wares") {
				out["wares"] = l
			}
		}
		if m, ok := shop["money"].(map[string]any); ok && none("money") {
			out["money"] = m
		}
	}
	var bosses, monsters []any
	for _, x := range gameList(out["worlds"]) {
		w, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if b, ok := w["boss"].(map[string]any); ok {
			b = maps.Clone(b)
			b["world"] = w["name"]
			bosses = append(bosses, b)
		}
		for _, v := range gameList(w["monsters"]) {
			if m, ok := v.(map[string]any); ok {
				m = maps.Clone(m)
				if m["worlds"] == nil {
					m["worlds"] = []any{w["name"]}
				}
				monsters = append(monsters, m)
			}
		}
	}
	if none("bosses") && out["boss"] == nil && len(bosses) > 0 {
		out["bosses"], out["boss"] = bosses, bosses[len(bosses)-1]
	}
	if none("monsters") && len(monsters) > 0 {
		out["monsters"] = monsters
	}
	return out
}

// readGamePlan makes a plan of an answer, and says what's wrong with it. nil: there's nothing in it that can be read.
func readGamePlan(raw map[string]any, want gameWant, old *gamePlan, banned []string) (*gamePlan, []gameFault) {
	if raw == nil {
		return nil, gameNoJSON()
	}
	raw = gameLifted(raw)
	r := &gameReader{raw: raw, want: want, old: old, plan: &gamePlan{}, banned: map[string]bool{}, there: map[string]bool{}, used: map[string]bool{}, called: map[string]string{}}
	for _, b := range banned {
		if id := gameID(b); len(id) > 2 {
			r.banned[id] = true
		}
	}
	if old != nil {
		r.plan = old.clone()
		r.plan.old()
		r.there[gameID(old.Title)] = true
		for _, k := range old.keys() {
			if _, id := gamePieceOf(k); id != "" {
				r.there[id] = true
			}
		}
		if old.Hero != nil {
			r.there[old.Hero.ID] = true
		}
	}
	r.beginning()
	r.worlds()
	r.monsters()
	r.weapons()
	r.pickups()
	r.bosses()
	r.shop()
	return r.plan, r.faults
}

// old marks everything as there already.
func (p *gamePlan) old() {
	for _, x := range p.Worlds {
		x.isNew = false
	}
	for _, x := range p.Monsters {
		x.isNew = false
	}
	for _, x := range p.Weapons {
		x.isNew = false
	}
	for _, x := range p.Pickups {
		x.isNew = false
	}
	for _, x := range p.allBosses() {
		x.isNew = false
	}
	for _, x := range p.Wares {
		x.isNew = false
	}
	if p.Shop != nil {
		p.Shop.isNew = false
	}
	if p.Money != nil {
		p.Money.isNew = false
	}
	if p.Hero != nil {
		p.Hero.isNew = false
	}
}

func (r *gameReader) dict(part string) map[string]any {
	m, _ := r.raw[part].(map[string]any)
	return m
}

// name takes a thing's name: not one of a known game's, and none twice.
func (r *gameReader) name(part string, m map[string]any) gameNamed {
	n := gameText(m["name"], 40)
	said := n
	if s, drawn := gameDrawn(n); drawn {
		n = s
	} else {
		r.bad("letters "+n, part, `The name "%s" can't be drawn: the game has only the letters A to Z. Write it with them, as it sounds.`, n)
	}
	id := gameID(n)
	switch {
	case id == "x": // nothing of it can be in a file's name: a number tells them apart
	case r.banned[id]:
		r.bad("copied "+id, part, `The name "%s" is already in an existing game. Give your own.`, n)
	case r.there[id]:
		r.bad("there "+id, part, `"%s" is in the game already. Give something new with a name of its own.`, n)
	case r.used[id]:
		r.bad("twice "+id, part, `The name "%s" stands there twice.`, n)
	}
	for base, i := id, 2; r.used[id] || r.there[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	r.used[id] = true
	if part == "worlds" {
		r.called[strings.ToLower(said)] = id
	}
	return gameNamed{Name: n, ID: id, What: gameText(m["what"], 600), isNew: true}
}

// tale is the story with all that came later, newest its last line.
func (p *gamePlan) tale() string {
	return strings.TrimSpace(strings.Join(append([]string{p.Story}, p.Later...), " "))
}

func (p *gamePlan) newest() string {
	if n := len(p.Later); n > 0 {
		return p.Later[n-1]
	}
	return p.Story
}

func (r *gameReader) beginning() {
	p := r.plan
	story, drawn := gameDrawn(gameText(r.raw["story"], 170))
	if !drawn {
		r.bad("letters story", "story", `"story" can't be drawn: the game has only the letters A to Z. Write it with them, in English if need be.`)
	}
	if r.old != nil {
		if story != "" {
			p.Later = append(slices.Clone(p.Later), story)
		}
		return
	}
	p.Title, p.Story, p.Look = gameText(r.raw["title"], 60), story, gameText(r.raw["look"], 400)
	if s, drawn := gameDrawn(p.Title); drawn {
		p.Title = s
	} else {
		r.bad("letters title", "title", `The title "%s" can't be drawn: the game has only the letters A to Z. Write it with them, as it sounds.`, p.Title)
	}
	if n := len([]rune(p.Title)); n == 0 || n > 26 {
		r.bad("title", "title", `"title" has %d letters: 1 to 22 are allowed.`, n)
	}
	id := gameID(p.Title)
	copied := r.banned[id]
	for b := range r.banned {
		copied = copied || len(b) > 6 && strings.Contains(id, b)
	}
	if copied {
		r.bad("copied title", "title", `The title "%s" is that of an existing game. Give your own.`, p.Title)
	}
	if h := r.dict("hero"); gameText(h["name"], 40) != "" {
		p.Hero = &gameHero{r.name("hero", h)}
	} else {
		r.bad("hero", "hero", `"hero" is missing.`)
	}
}

func (r *gameReader) worlds() {
	if r.want.worlds.most == 0 {
		return
	}
	n := 0
	for _, m := range gameThings(r.raw, "worlds", r.want.worlds.most) {
		x := &gameWorld{gameNamed: r.name("worlds", m)}
		given := m["colours"]
		if given == nil {
			given = m["colors"]
		}
		for _, c := range gameList(given) {
			if s := gameText(c, 20); gameHex.MatchString(s) && len(x.Colours) < 5 {
				x.Colours = append(x.Colours, s)
			}
		}
		if len(x.Colours) < 5 {
			r.bad("colours "+x.ID, "worlds", `The world "%s" needs five colours as "#rrggbb"; %d were right.`, x.Name, len(x.Colours))
			x.Colours = x.colours()
		}
		x.Stands, x.Floats, x.Block, x.Music = gameText(m["stands"], 600), gameText(m["floats"], 400), gameText(m["block"], 300), gameText(m["music"], 300)
		if x.Stands == "" || x.Block == "" {
			r.bad("stands "+x.ID, "worlds", `The world "%s" lacks "stands" or "block".`, x.Name)
		}
		r.plan.Worlds = append(r.plan.Worlds, x)
		n++
	}
	if n < r.want.worlds.least {
		r.bad("worlds", "worlds", "There %s: %s asked for.", thereAre(n, r.newOne("world"), r.newOne("worlds")), r.want.worlds.words()+" "+r.want.worlds.are())
	}
}

func thereAre(n int, one, many string) string {
	if n == 1 {
		return "is 1 " + one
	}
	return fmt.Sprintf("are %d %s", n, many)
}

func (r *gameReader) newOne(word string) string {
	if r.old != nil {
		return "new " + word
	}
	return word
}

// where is the world a name means.
func (r *gameReader) where(v any) string {
	if id := r.called[strings.ToLower(gameText(v, 40))]; id != "" {
		return id
	}
	name, _ := gameDrawn(gameText(v, 80))
	id := gameID(name)
	if id == "x" {
		return ""
	}
	for _, w := range r.plan.Worlds {
		if gameID(w.Name) == id || w.ID == id {
			return w.ID
		}
	}
	for _, w := range r.plan.Worlds {
		if s := gameID(w.Name); s != "x" && (strings.Contains(id, s) || strings.Contains(s, id)) {
			return w.ID
		}
	}
	return ""
}

func (r *gameReader) monsters() {
	if r.want.monsters.most == 0 {
		return
	}
	p := r.plan
	had := map[[2]string]string{}
	for _, m := range p.Monsters {
		had[[2]string{m.Moves, m.Attacks}] = m.Name
	}
	pairs, fresh := map[[2]string]string{}, []*gameMonster{}
	for _, m := range r.shared(gameThings(r.raw, "monsters", 2*gameMonstersMost), r.want.monsters.most) {
		x := &gameMonster{gameNamed: r.name("monsters", m), Moves: gameWordOf(m["moves"], gameMoves), Attacks: gameWordOf(m["attacks"], gameAttacks)}
		for _, w := range gameList(m["worlds"]) {
			if id := r.where(w); id != "" && !slices.Contains(x.Worlds, id) {
				x.Worlds = append(x.Worlds, id)
			}
		}
		slices.SortStableFunc(x.Worlds, func(a, b string) int { return worldRank(p, a) - worldRank(p, b) })
		if x.Moves == "" {
			r.bad("moves "+x.ID, "monsters", `"moves" of "%s" is "%s": it has to be one of %s.`, x.Name, gameText(m["moves"], 40), strings.Join(gameWordsOf(gameMoves), ", "))
			x.Moves = "walks"
		}
		if x.Attacks == "" {
			r.bad("attacks "+x.ID, "monsters", `"attacks" of "%s" is "%s": it has to be one of %s.`, x.Name, gameText(m["attacks"], 40), strings.Join(gameWordsOf(gameAttacks), ", "))
			x.Attacks = "touch"
		}
		if x.Attacks == "drops" && !slices.Contains([]string{"flies", "swoops", "circles"}, x.Moves) {
			r.bad("drops "+x.ID, "monsters", `"%s" drops things, so it has to be one that flies, swoops or circles, not one that %s.`, x.Name, x.Moves)
			x.Attacks = "lobs"
		}
		if len(x.Worlds) == 0 {
			r.bad("lives "+x.ID, "monsters", `"worlds" of "%s" names none of the worlds by its name.`, x.Name)
		}
		pair := [2]string{x.Moves, x.Attacks}
		if old, ok := had[pair]; ok {
			r.little("old pair "+x.ID, "monsters", `"%s" has moves "%s" and attacks "%s", just like "%s", which is in the game already: give it another pair.%s`, x.Name, pair[0], pair[1], old, pairsFree(x.Moves, had, pairs))
		} else if other, ok := pairs[pair]; ok {
			r.little("same "+x.ID, "monsters", `"%s" and "%s" both have moves "%s" and attacks "%s": give one of them another pair.%s`, x.Name, other, pair[0], pair[1], pairsFree(x.Moves, had, pairs))
		} else {
			pairs[pair] = x.Name
		}
		fresh = append(fresh, x)
	}
	if len(fresh) < r.want.monsters.least {
		r.bad("monsters", "monsters", "There %s: %s asked for.", thereAre(len(fresh), r.newOne("monster"), r.newOne("monsters")), r.want.monsters.words()+" "+r.want.monsters.are())
	}
	moves, attacks := map[string]bool{}, map[string]bool{}
	for _, m := range fresh {
		moves[m.Moves], attacks[m.Attacks] = true, true
	}
	if least := kindsAmong(len(fresh), 5); len(fresh) > 0 && len(moves) < least {
		r.little("moves", "monsters", `Only %d different "moves": at least %s.`, len(moves), numberWord(least))
	}
	if least := kindsAmong(len(fresh), 4); len(fresh) > 0 && len(attacks) < least {
		r.little("attacks", "monsters", `Only %d different "attacks": at least %s.`, len(attacks), numberWord(least))
	}
	p.Monsters = append(p.Monsters, fresh...)
	if r.want.own == 0 && (r.want.worlds.most == 0 || r.want.monsters.least < 2*r.want.worlds.most) { // with so few a program shares them out (settled)
		return
	}
	least := cmp.Or(r.want.own, perWorld(r.want.monsters.least, r.want.worlds.most))
	for _, w := range p.Worlds {
		if !w.isNew && r.want.worlds.most > 0 {
			continue
		}
		n := 0
		for _, m := range fresh {
			if slices.Contains(m.Worlds, w.ID) {
				n++
			}
		}
		if n < least {
			r.bad("few "+w.ID, "monsters", `The %sworld "%s" has %d of the monsters: at least %s of them have to name it in "worlds".`, map[bool]string{true: "new "}[w.isNew && r.old != nil], w.Name, n, numberWord(least))
		}
	}
}

// shared takes as many of the monsters as were asked for, when there are more: one from each world in turn, so that none
// is left without. (Asked for three, a model gave three for each world on Dec 29 2026.)
func (r *gameReader) shared(list []map[string]any, most int) (out []map[string]any) {
	if len(list) <= most {
		return list
	}
	at := map[string][]int{}
	var worlds []string
	for i, m := range list {
		w := ""
		if in := gameList(m["worlds"]); len(in) > 0 {
			w = r.where(in[0])
		}
		if at[w] == nil {
			worlds = append(worlds, w)
		}
		at[w] = append(at[w], i)
	}
	var taken []int
	for len(taken) < most {
		for _, w := range worlds {
			if len(at[w]) > 0 && len(taken) < most {
				taken, at[w] = append(taken, at[w][0]), at[w][1:]
			}
		}
	}
	slices.Sort(taken)
	for _, i := range taken {
		out = append(out, list[i])
	}
	return out
}

// worldRank has a new world first: there's where a new monster is looked at.
func worldRank(p *gamePlan, id string) int {
	if w := p.world(id); w != nil && w.isNew {
		return 0
	}
	return 1
}

// shootsFree is the ways to shoot no weapon in the game has yet, or all when there are too few of those.
func shootsFree(old *gamePlan, need int) []gameWord {
	if old == nil {
		return gameShoots
	}
	free := slices.DeleteFunc(slices.Clone(gameShoots), func(w gameWord) bool {
		return slices.ContainsFunc(old.Weapons, func(x *gameWeapon) bool { return x.Shoots == w.word })
	})
	if len(free) < need {
		return gameShoots
	}
	return free
}

func (r *gameReader) weapons() {
	if r.want.weapons.most == 0 {
		return
	}
	free, seen, n := shootsFree(r.old, r.want.weapons.most), map[string]string{}, 0
	left := func() (out []string) {
		for _, w := range free {
			if seen[w.word] == "" {
				out = append(out, w.word)
			}
		}
		return out
	}
	for _, m := range gameThings(r.raw, "weapons", r.want.weapons.most) {
		x := &gameWeapon{gameNamed: r.name("weapons", m), Shoots: gameWordOf(m["shoots"], gameShoots)}
		if other := seen[x.Shoots]; other != "" {
			r.bad("same "+x.ID, "weapons", `"%s" and "%s" both shoot "%s": each weapon another way, one of %s.`, x.Name, other, x.Shoots, strings.Join(left(), ", "))
			x.Shoots = firstOf(append(left(), "rapid")...)
		} else if gameMeans(free, x.Shoots) == "" {
			r.bad("shoots "+x.ID, "weapons", `"shoots" of "%s" is "%s": it has to be one of %s, each weapon another one.`, x.Name, gameText(m["shoots"], 40), strings.Join(left(), ", "))
			x.Shoots = firstOf(append(left(), "rapid")...)
		}
		seen[x.Shoots] = x.Name
		r.plan.Weapons = append(r.plan.Weapons, x)
		n++
	}
	if n < r.want.weapons.least {
		r.bad("weapons", "weapons", "There %s: %s asked for.", thereAre(n, r.newOne("weapon"), r.newOne("weapons")), r.want.weapons.words()+" "+r.want.weapons.are())
	}
	if r.old == nil && n > 0 && r.plan.Weapons[0].Shoots != "straight" {
		r.bad("first", "weapons", `The first weapon has to be one with "shoots": "straight".`)
	}
}

func (r *gameReader) pickups() {
	if r.want.pickups.most == 0 {
		return
	}
	does, n := map[string]bool{}, 0
	for _, x := range r.plan.Pickups {
		does[x.Does] = true
	}
	for _, m := range gameThings(r.raw, "pickups", len(gameDoes)) {
		if n == r.want.pickups.most {
			break
		}
		x := &gamePickup{gameNamed: r.name("pickups", m), Does: gameWordOf(m["does"], gameDoes)}
		if x.Does == "" || does[x.Does] {
			free := slices.DeleteFunc(gameWordsOf(gameDoes), func(w string) bool { return does[w] })
			r.bad("does "+x.ID, "pickups", `"does" of "%s" has to be one of %s, each another one.`, x.Name, strings.Join(free, ", "))
			continue
		}
		does[x.Does] = true
		r.plan.Pickups = append(r.plan.Pickups, x)
		n++
	}
	if n < r.want.pickups.least {
		r.bad("pickups", "pickups", "There %s that %s right: %s asked for.", thereAre(n, "thing to pick up", "things to pick up"), map[bool]string{true: "is", false: "are"}[n == 1], r.want.pickups.words()+" "+r.want.pickups.are())
	}
	if r.old == nil && !does["heals"] {
		r.bad("heals", "pickups", `One of the things to pick up has to be one that "heals".`)
	}
}

func (r *gameReader) attacksOf(x *gameBoss, part string, given any) {
	for _, v := range gameList(given) {
		if w := gameWordOf(v, gameBossAttacks); w != "" && !slices.Contains(x.Attacks, w) && len(x.Attacks) < 3 {
			x.Attacks = append(x.Attacks, w)
		}
	}
	if len(x.Attacks) < 2 {
		r.bad("boss attacks "+x.ID, part, `"attacks" of "%s" needs two or three of: %s.`, x.Name, strings.Join(gameWordsOf(gameBossAttacks), ", "))
		for _, w := range []string{"shoots", "lobs"} {
			if !slices.Contains(x.Attacks, w) && len(x.Attacks) < 2 {
				x.Attacks = append(x.Attacks, w)
			}
		}
	}
}

func (r *gameReader) bosses() {
	p, want := r.plan, r.want
	if len(p.Worlds) == 0 {
		return
	}
	last := p.Worlds[len(p.Worlds)-1]
	deeper := want.deep(r.old)
	if deeper && !p.deep() { // from now on any world may have one
		p.Bosses = []*gameBoss{}
		if r.old != nil && p.Boss != nil {
			p.Boss.World = r.old.Worlds[len(r.old.Worlds)-1].ID
			p.Bosses = append(p.Bosses, p.Boss)
		}
	}
	if want.bosses == "" {
		return
	}
	given := gameThings(r.raw, "bosses", 2*gameWorldsMost)
	if b := r.dict("boss"); len(given) == 0 && gameText(b["name"], 40) != "" { // the only one
		given = []map[string]any{b}
	}
	if !deeper {
		if len(given) == 0 {
			r.bad("boss", "boss", `"boss" is missing.`)
			return
		}
		p.Boss = &gameBoss{gameNamed: r.name("boss", given[0]), World: last.ID}
		r.attacksOf(p.Boss, "boss", given[0]["attacks"])
		return
	}
	need, fresh := p.bare(), 0
	switch want.bosses {
	case gameBossesLast:
		need = slices.DeleteFunc(need, func(w *gameWorld) bool { return w != last })
	case gameBossesNew:
		need = slices.DeleteFunc(need, func(w *gameWorld) bool { return !w.isNew })
	}
	so := len(need) // how many
	switch want.bosses {
	case gameBossesOne:
		so = min(so, 1)
	case gameBossesSome:
		so = min(so, want.some)
	}
	ends := slices.Contains(need, last) // the last world is where the game ends, so it's one of them
	for _, m := range given {
		if fresh == so {
			break
		}
		w := r.where(m["world"])
		if w == "" && len(need) == 1 && len(given) == 1 {
			w = need[0].ID
		}
		switch {
		case w == "":
			r.bad("boss of "+gameID(gameText(m["name"], 40)), "bosses", `"%s": its world "%s" is none of the worlds.`, gameText(m["name"], 40), gameText(m["world"], 40))
			continue
		case !slices.ContainsFunc(need, func(x *gameWorld) bool { return x.ID == w }):
			if want.bosses != gameBossesLast && want.bosses != gameBossesOne { // one more than was asked for does no harm: it's left out
				r.bad("boss of "+gameID(gameText(m["name"], 40)), "bosses", `"%s": its world "%s" has a boss already, or is to have none. One for each of the others.`, gameText(m["name"], 40), p.worldName(w))
			}
			continue
		case want.bosses == gameBossesSome && ends && fresh == so-1 && w != last.ID && !slices.ContainsFunc(p.Bosses, func(b *gameBoss) bool { return b.World == last.ID }):
			continue // the last place is kept for the end
		}
		x := &gameBoss{gameNamed: r.name("bosses", m), World: w}
		r.attacksOf(x, "bosses", m["attacks"])
		need = slices.DeleteFunc(need, func(o *gameWorld) bool { return o.ID == w })
		p.Bosses = append(p.Bosses, x)
		fresh++
	}
	if fresh < so {
		var names []string
		for _, w := range need {
			names = append(names, w.Name)
		}
		each := "Each needs exactly one"
		if left := so - fresh; left < len(need) {
			each = fmt.Sprintf("%s of them %s one", upperFirst(numberWord(left)), map[bool]string{true: "needs", false: "need"}[left == 1])
			if want.bosses == gameBossesSome && slices.Contains(need, last) {
				each = fmt.Sprintf(`%s, and "%s" is among them`, each, last.Name)
			}
		}
		r.bad("no boss", "bosses", `These worlds have no boss yet: %s. %s, whose "world" is its name.`, strings.Join(names, ", "), each)
	}
	p.sortBosses()
}

func (p *gamePlan) sortBosses() {
	at := func(b *gameBoss) int {
		return slices.IndexFunc(p.Worlds, func(w *gameWorld) bool { return w.ID == b.World })
	}
	slices.SortStableFunc(p.Bosses, func(a, b *gameBoss) int { return at(a) - at(b) })
	p.Boss = nil
	if n := len(p.Bosses); n > 0 {
		p.Boss = p.Bosses[n-1]
	}
}

func (r *gameReader) shop() {
	p := r.plan
	if r.want.shop {
		m, h := r.dict("money"), r.dict("shop")
		if gameText(m["name"], 20) == "" || gameText(m["what"], 20) == "" {
			r.bad("money", "money", `"money" needs a "name" and a "what".`)
		}
		if gameText(h["name"], 20) == "" || gameText(h["what"], 20) == "" || gameText(h["keeper"], 20) == "" {
			r.bad("shop", "shop", `"shop" needs a "name", a "what" and a "keeper".`)
		}
		p.Money = &gameMoney{gameNamed{Name: firstOf(gameText(m["name"], 16), "coins"), What: firstOf(gameText(m["what"], 600), "a small round shining coin"), isNew: true}}
		p.Shop = &gameShop{gameNamed: gameNamed{Name: firstOf(gameText(h["name"], 26), "The shop"), What: firstOf(gameText(h["what"], 600), "a small shop by the way, lit by lamps"), isNew: true},
			Keeper: firstOf(gameText(h["keeper"], 600), "somebody old and friendly in a long coat")}
	}
	if r.want.wares.most == 0 {
		return
	}
	does, n := map[string]bool{}, 0
	for _, x := range p.Wares {
		does[x.Does] = true
	}
	free := func() []string {
		return slices.DeleteFunc(gameWordsOf(gameWares), func(w string) bool { return does[w] })
	}
	for _, m := range gameThings(r.raw, "wares", len(gameWares)) {
		if n == r.want.wares.most {
			break
		}
		x := &gameWare{gameNamed: r.name("wares", m), Does: gameWordOf(m["does"], gameWares), Price: 25}
		if v, ok := gameNumber(m["price"]); ok {
			x.Price = clampInt(int(math.Round(v)), 5, 80)
		} else {
			r.bad("price "+x.ID, "wares", `"price" of "%s" has to be a number from 10 to 60.`, x.Name)
		}
		if x.Does == "" || does[x.Does] {
			r.bad("does "+x.ID, "wares", `"does" of "%s" is "%s": it has to be one of %s, each thing another one.`, x.Name, gameText(m["does"], 40), strings.Join(free(), ", "))
			continue
		}
		does[x.Does] = true
		p.Wares = append(p.Wares, x)
		n++
	}
	needs := true
	if r.want.shop {
		for _, w := range []string{"heart", "damage", "companion"} {
			needs = needs && does[w]
		}
	}
	if n < r.want.wares.least || !needs {
		also := ""
		if r.want.shop {
			also = `, with "heart", "damage" and "companion" among them`
		}
		r.bad("wares", "wares", "There %s to buy that %s right: %s asked for%s.", thereAre(n, "thing", "things"), map[bool]string{true: "is", false: "are"}[n == 1], r.want.wares.words()+" "+r.want.wares.are(), also)
	}
}

// lacks is what was asked for and isn't in a plan either, for the reply.
func (p *gamePlan) lacks(want gameWant, old *gamePlan) (out []string) {
	worlds, monsters, weapons, bosses, wares := p.counts(old != nil)
	bare := 0
	if old != nil {
		bare = len(old.bare())
	}
	for _, x := range []struct {
		has, least int
		one, many  string
	}{{worlds, want.worlds.least, "world", "worlds"}, {monsters, want.monsters.least, "monster", "monsters"}, {weapons, want.weapons.least, "weapon", "weapons"}, {bosses, want.bossesIn(worlds, bare), "boss", "bosses"}, {wares, want.wares.least, "thing to buy", "things to buy"}} {
		if n := x.least - x.has; n > 0 {
			out = append(out, exactly(n).of(x.one, x.many))
		}
	}
	return out
}

// settled puts right what nobody mended any more, without an idea of its own: worlds with too few monsters get those of
// their neighbors, and what still has the name of an existing game goes, as long as there's enough without it. nil when
// there's too little in it for a game.
func (p *gamePlan) settled(want gameWant, faults []gameFault) *gamePlan {
	p = p.clone()
	for _, f := range faults {
		id, copied := strings.CutPrefix(f.key, "copied ")
		if !copied {
			continue
		}
		if len(p.Monsters) > 3 {
			p.Monsters = slices.DeleteFunc(p.Monsters, func(x *gameMonster) bool { return x.isNew && x.ID == id })
		}
		if len(p.Weapons) > 1 {
			p.Weapons = slices.DeleteFunc(p.Weapons, func(x *gameWeapon) bool { return x.isNew && x.ID == id })
		}
		p.Pickups = slices.DeleteFunc(p.Pickups, func(x *gamePickup) bool { return x.isNew && x.ID == id })
		p.Wares = slices.DeleteFunc(p.Wares, func(x *gameWare) bool { return x.isNew && x.ID == id })
	}
	fresh, monsters := []*gameWorld{}, []*gameMonster{}
	for _, w := range p.Worlds {
		if w.isNew {
			fresh = append(fresh, w)
		}
	}
	for _, m := range p.Monsters {
		if m.isNew {
			monsters = append(monsters, m)
		}
	}
	p.plainNames()
	first := p.Hero != nil && p.Hero.isNew
	switch {
	case p.Hero == nil || len(p.Worlds) == 0 || len(p.Monsters) == 0 || len(p.Weapons) == 0:
		return nil
	case len(fresh) == 0 && want.worlds.most > 0, len(monsters) == 0 && want.monsters.most > 0:
		return nil
	}
	if first {
		if r := []rune(firstOf(p.Title, "The Run")); len(r) > 26 {
			p.Title = strings.TrimSpace(string(r[:26]))
		} else {
			p.Title = string(r)
		}
		slices.SortStableFunc(p.Weapons, func(a, b *gameWeapon) int {
			return map[bool]int{true: 0, false: 1}[a.Shoots == "straight"] - map[bool]int{true: 0, false: 1}[b.Shoots == "straight"]
		})
	}
	for i, m := range monsters {
		if len(m.Worlds) == 0 {
			at := p.Worlds
			if len(fresh) > 0 {
				at = fresh
			}
			m.Worlds = []string{at[i%len(at)].ID}
		}
	}
	pool := slices.Clone(monsters) // the new ones first
	for _, m := range p.Monsters {
		if !m.isNew {
			pool = append(pool, m)
		}
	}
	for i, w := range fresh {
		for k := i; p.livingIn(w.ID) < min(3, len(pool)); k++ {
			if m := pool[k%len(pool)]; !slices.Contains(m.Worlds, w.ID) {
				m.Worlds = append(m.Worlds, w.ID)
			}
		}
	}
	return p
}
