package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What somebody changes by hand in a pixel game's folder stays (hydra_game_version.go), whether they did it before they
// asked for more or while a version is still being made. The pieces are files of their own, and one that isn't as it was
// brought is theirs from then on. Three files are written anew with every version: the plan, the numbers and the page. So
// before each, the folder is looked at again, and what's in them that wasn't there when Hydra last looked goes into the new
// ones: a name, a price, how hard a world is, words of their own the program knows nothing of. What can't go along, like a
// comment, is in a copy: before a version takes a file's place that isn't Hydra's own, the file goes into the folder
// "before", and the reply says so.

// gameSeen is the three files as they were when Hydra last looked, or as it wrote them itself.
type gameSeen struct {
	plan, tune map[string]any // nil: it can't be read, or isn't there
	worlds     []string       // the plan's worlds in their order, by which tune.js counts them
	file       map[string][]byte
}

var gameWritten = []string{"plan.js", "tune.js", "index.html"}

func seeGame(read func(name string) []byte) *gameSeen {
	s := &gameSeen{file: map[string][]byte{}}
	for _, name := range gameWritten {
		if b := read(name); b != nil {
			s.file[name] = b
		}
	}
	s.plan, s.tune = gameWindowed(s.file["plan.js"], "window.PLAN"), gameTuneIn(s.file["tune.js"])
	for _, x := range gameList(s.plan["worlds"]) {
		if m, ok := x.(map[string]any); ok {
			s.worlds = append(s.worlds, idIn(m))
		}
	}
	return s
}

func seeFolder(dir string) *gameSeen {
	return seeGame(func(name string) []byte {
		b, err := readReal(filepath.Join(dir, name))
		if err != nil {
			return nil
		}
		return b
	})
}

// gameWindowed is what a file like plan.js puts into the window, nil when it can't be read.
func gameWindowed(b []byte, name string) map[string]any {
	_, says, _ := strings.Cut(string(b), name)
	return gameJSON(says)
}

func idIn(m map[string]any) string {
	return firstOf(gameText(m["id"], 60), gameID(gameText(m["name"], 80)))
}

// hands takes over what somebody has changed since Hydra last looked. Whether there was anything.
func (g *gameWork) hands() (news bool) {
	dir, made := g.place()
	if g.old != nil && (made == 0 || dir == "") {
		dir = g.old.from
	}
	if dir == "" || made == 0 && g.old == nil || !isGame(dir) {
		return false
	}
	now, was := seeFolder(dir), g.was
	if was == nil {
		was = now
	}
	g.was = now
	g.page = now.file["index.html"]
	news = !bytes.Equal(now.file["index.html"], was.file["index.html"])
	if now.plan == nil || now.tune == nil {
		for name, raw := range map[string]map[string]any{"plan.js": now.plan, "tune.js": now.tune} {
			if raw == nil && now.file[name] != nil && !slices.Contains(g.unread, name) {
				g.unread = append(g.unread, name)
			}
		}
		slices.Sort(g.unread)
	}
	if now.plan != nil && was.plan != nil && !reflect.DeepEqual(now.plan, was.plan) {
		mine := g.thePlan()
		if raw, ok := foldIn(was.plan, now.plan, mine.raw()).(map[string]any); ok {
			if p, err := planOf(raw); err == nil && len(p.Worlds) > 0 && p.Hero != nil {
				p.newLike(mine)
				g.planMu.Lock()
				g.plan = p
				g.planMu.Unlock()
				news = true
			}
		}
	}
	if now.tune != nil && was.tune != nil {
		had := numbersOf(was.tune, was.worlds)
		for name, v := range numbersOf(now.tune, now.worlds) {
			if o, ok := had[name]; !ok || !reflect.DeepEqual(o, v) {
				g.hand[name], news = v, true
			}
		}
	}
	return news
}

// thePlan is the plan as it is now: somebody may change a name in it while the pieces are made.
func (g *gameWork) thePlan() *gamePlan {
	g.planMu.RLock()
	defer g.planMu.RUnlock()
	return g.plan
}

// foldIn puts what changed from was to now into mine. Things in a list are known by their ids.
func foldIn(was, now, mine any) any {
	if reflect.DeepEqual(was, now) {
		return mine
	}
	switch now := now.(type) {
	case map[string]any:
		w, _ := was.(map[string]any)
		m, ok := mine.(map[string]any)
		if !ok {
			return now
		}
		out := maps.Clone(m)
		for k, v := range now {
			if o, had := w[k]; had {
				out[k] = foldIn(o, v, m[k])
			} else {
				out[k] = v
			}
		}
		for k := range w {
			if _, still := now[k]; !still {
				delete(out, k)
			}
		}
		return out
	case []any:
		w, _ := was.([]any)
		m, ok := mine.([]any)
		if !ok {
			return now
		}
		if len(now) > 0 && reflect.TypeOf(now[0]) == reflect.TypeOf(map[string]any{}) {
			return foldList(w, now, m)
		}
		out := slices.Clone(now) // a row of words: theirs, and what's new in mine
		for _, x := range m {
			if same := func(o any) bool { return reflect.DeepEqual(o, x) }; !slices.ContainsFunc(w, same) && !slices.ContainsFunc(now, same) {
				out = append(out, x)
			}
		}
		return out
	}
	return now
}

func foldList(was, now, mine []any) []any {
	at := func(list []any, id string) int {
		return slices.IndexFunc(list, func(x any) bool { m, ok := x.(map[string]any); return ok && idIn(m) == id })
	}
	in := func(list []any, id string) any {
		if i := at(list, id); i >= 0 {
			return list[i]
		}
		return nil
	}
	id := func(x any) string { m, _ := x.(map[string]any); return idIn(m) }
	var out []any
	for _, x := range now { // in the order they have them
		m := in(mine, id(x))
		if m == nil && in(was, id(x)) != nil { // it's in this version no more
			continue
		}
		out = append(out, foldIn(in(was, id(x)), x, cmpOrAny(m, x)))
	}
	for i, x := range mine { // and what's new, behind what it's behind in mine
		if in(now, id(x)) != nil || in(was, id(x)) != nil {
			continue
		}
		k := len(out)
		if i > 0 {
			if p := at(out, id(mine[i-1])); p >= 0 {
				k = p + 1
			}
		}
		out = slices.Insert(out, k, x)
	}
	return out
}

func cmpOrAny(a, b any) any {
	if a != nil {
		return a
	}
	return b
}

// ---------- words of their own in the plan ----------

func (n *gameNamed) named() *gameNamed { return n }

// planOf is the plan in a file. What it has that no program here knows is kept as it is (own).
func planOf(raw map[string]any) (*gamePlan, error) {
	p := &gamePlan{}
	b, _ := json.Marshal(raw)
	var type_ *json.UnmarshalTypeError // one part that isn't as it should be doesn't cost the others
	if err := json.Unmarshal(b, p); err != nil && !errors.As(err, &type_) {
		return nil, err
	}
	p.asPlayed(raw)
	p.own = ownIn(raw, p)
	keepOwn(raw["worlds"], p.Worlds)
	keepOwn(raw["monsters"], p.Monsters)
	keepOwn(raw["weapons"], p.Weapons)
	keepOwn(raw["pickups"], p.Pickups)
	keepOwn(raw["bosses"], p.Bosses)
	keepOwn(raw["wares"], p.Wares)
	if p.Hero != nil {
		keepOwn([]any{raw["hero"]}, []*gameHero{p.Hero})
	}
	if p.Boss != nil {
		keepOwn([]any{raw["boss"]}, []*gameBoss{p.Boss})
	}
	if p.Money != nil {
		keepOwn([]any{raw["money"]}, []*gameMoney{p.Money})
	}
	if p.Shop != nil {
		keepOwn([]any{raw["shop"]}, []*gameShop{p.Shop})
	}
	p.tidied()
	return p, nil
}

// asPlayed takes what somebody wrote as the frame does, where a plan has another form for it: 12.5 or "30" as a price, a
// monster's only world without the brackets around it. It was lost, and written back like that.
func (p *gamePlan) asPlayed(raw map[string]any) {
	for i, v := range gameList(raw["wares"]) {
		if m, ok := v.(map[string]any); ok && i < len(p.Wares) && p.Wares[i] != nil {
			n, ok := gameNumber(m["price"])
			if !ok { // what the frame takes then
				n = 20
			}
			p.Wares[i].Price = int(math.Round(min(max(n, 0), 1e6)))
		}
	}
	for i, v := range gameList(raw["monsters"]) {
		if m, ok := v.(map[string]any); ok && i < len(p.Monsters) && p.Monsters[i] != nil {
			if w, ok := m["worlds"].(string); ok {
				p.Monsters[i].Worlds = []string{w}
			}
		}
	}
}

func keepOwn[T interface{ named() *gameNamed }](raw any, list []T) {
	for i, v := range gameList(raw) {
		if m, ok := v.(map[string]any); ok && i < len(list) && !reflect.ValueOf(list[i]).IsNil() {
			list[i].named().own = ownIn(m, list[i])
		}
	}
}

// ownIn is what's in raw that a thing has no field for.
func ownIn(raw map[string]any, thing any) (own map[string]any) {
	known := map[string]bool{}
	var look func(t reflect.Type)
	look = func(t reflect.Type) {
		for i := range t.NumField() {
			if f := t.Field(i); f.Anonymous {
				look(f.Type)
			} else if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" {
				known[name] = true
			}
		}
	}
	look(reflect.TypeOf(thing).Elem())
	for k, v := range raw {
		if !known[k] {
			if own == nil {
				own = map[string]any{}
			}
			own[k] = v
		}
	}
	return own
}

// inOrder writes a plan as JSON, its fields in their order and words of somebody's own behind them.
func (p *gamePlan) inOrder() []byte {
	var b bytes.Buffer
	plain := func(v any) {
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if e.Encode(v) == nil {
			b.Truncate(b.Len() - 1) // its line break
		} else {
			b.WriteString("null")
		}
	}
	var put func(v reflect.Value)
	put = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() {
				b.WriteString("null")
				return
			}
			n := 0
			field := func(name string, value func()) {
				if n++; n > 1 {
					b.WriteByte(',')
				}
				plain(name)
				b.WriteByte(':')
				value()
			}
			var fields func(v reflect.Value)
			fields = func(v reflect.Value) {
				for i := range v.NumField() {
					f, x := v.Type().Field(i), v.Field(i)
					name, how, _ := strings.Cut(f.Tag.Get("json"), ",")
					switch {
					case f.Anonymous:
						fields(x)
					case name == "" || how == "omitempty" && (x.IsZero() || x.Kind() == reflect.Slice && x.Len() == 0):
					default:
						field(name, func() { put(x) })
					}
				}
			}
			b.WriteByte('{')
			fields(v.Elem())
			own := p.own
			if x, ok := v.Interface().(interface{ named() *gameNamed }); ok {
				own = x.named().own
			}
			for _, k := range slices.Sorted(maps.Keys(own)) {
				field(k, func() { plain(own[k]) })
			}
			b.WriteByte('}')
		case reflect.Slice:
			if v.IsNil() {
				b.WriteString("null")
				return
			}
			b.WriteByte('[')
			for i := range v.Len() {
				if i > 0 {
					b.WriteByte(',')
				}
				put(v.Index(i))
			}
			b.WriteByte(']')
		default:
			plain(v.Interface())
		}
	}
	put(reflect.ValueOf(p))
	return b.Bytes()
}

// raw is the plan as it would be read again.
func (p *gamePlan) raw() (m map[string]any) {
	_ = json.Unmarshal(p.inOrder(), &m)
	return m
}

// isNew is whether a piece is one that's to be made.
func (p *gamePlan) isNew(key string) bool {
	switch kind, id := gamePieceOf(key); kind {
	case "hero":
		return p.Hero != nil && p.Hero.isNew
	case "world", "music":
		w := p.world(id)
		return w != nil && w.isNew
	case "monster":
		m := p.monster(id)
		return m != nil && m.isNew
	case "weapon":
		w := p.weapon(id)
		return w != nil && w.isNew
	case "pickup":
		x := p.pickup(id)
		return x != nil && x.isNew
	case "boss":
		b := p.bossOf(id)
		return b != nil && b.isNew
	case "ware":
		w := p.ware(id)
		return w != nil && w.isNew
	}
	return false
}

// newLike marks what's new in another plan of the same game as new here.
func (p *gamePlan) newLike(q *gamePlan) {
	fresh := map[string]bool{}
	for _, k := range q.keys() {
		fresh[k] = q.isNew(k)
	}
	for _, x := range p.Worlds {
		x.isNew = fresh["world-"+x.ID]
	}
	for _, x := range p.Monsters {
		x.isNew = fresh["monster-"+x.ID]
	}
	for _, x := range p.Weapons {
		x.isNew = fresh["weapon-"+x.ID]
	}
	for _, x := range p.Pickups {
		x.isNew = fresh["pickup-"+x.ID]
	}
	for _, x := range p.allBosses() {
		x.isNew = fresh["boss-"+x.ID]
	}
	for _, x := range p.Wares {
		x.isNew = fresh["ware-"+x.ID]
	}
	if p.Hero != nil {
		p.Hero.isNew = q.Hero != nil && q.Hero.isNew
	}
	if p.Shop != nil {
		p.Shop.isNew = q.Shop != nil && q.Shop.isNew
	}
	if p.Money != nil {
		p.Money.isNew = q.Money != nil && q.Money.isNew
	}
}

// ---------- the numbers they set ----------

// numbersOf is what's in tune.js, each number by a name of its own: hearts, price, hard:cinderfen, boss:the-maw. The worlds
// stand there only by their order, which may be another one in the next version.
func numbersOf(raw map[string]any, worlds []string) map[string]any {
	out := map[string]any{}
	for k, v := range raw {
		switch k {
		case "hard":
			for i, x := range gameList(v) {
				if i < len(worlds) {
					out["hard:"+worlds[i]] = x
				}
			}
		case "slow", "power", "rim", "boss":
			if m, ok := v.(map[string]any); ok {
				for id, x := range m {
					out[k+":"+id] = x
				}
			}
		case "boss_hp", "boss_ease": // of the first games: readGameTune knows whose
		default:
			out[k] = v
		}
	}
	return out
}

// put sets a number by its name. No robot changes it after that.
func (t *gameTune) put(p *gamePlan, name string, v any) {
	if t.hand == nil {
		t.hand = map[string]bool{}
	}
	what, id, _ := strings.Cut(name, ":")
	n, isNumber := v.(float64)
	switch what {
	case "hard":
		if i := slices.IndexFunc(p.Worlds, func(w *gameWorld) bool { return w.ID == id }); i >= 0 && i < len(t.hard) && isNumber {
			t.hard[i] = n
		}
	case "slow":
		if isNumber {
			t.slow[id] = n
		}
	case "power":
		if isNumber {
			t.power[id] = n
		}
	case "rim":
		t.rim[id], _ = v.(bool)
	case "boss":
		if m, ok := v.(map[string]any); ok {
			hp, _ := gameNumber(m["hp"])
			ease, ok := gameNumber(m["ease"])
			if !ok {
				ease = 1
			}
			t.boss[id] = gameBossTune{hp, ease}
		}
	case "price":
		if isNumber {
			t.price = n
		}
	case "secs":
		if isNumber {
			t.secs = n
		}
	default:
		t.more[name] = v
	}
	t.hand[name] = true
}

// ---------- the page ----------

// gameBegins is where in the page the pieces have to be by: before the script that starts the game, whatever else stands in
// it. A page whose own file starts it has them behind the last one. -1: nothing there begins a game.
func gameBegins(page []byte) int {
	s := gameComments.ReplaceAllStringFunc(string(page), func(c string) string { return strings.Repeat(" ", len(c)) })
	if at := gameStartRe.FindStringIndex(s); at != nil {
		if tags := gameScriptTag.FindAllStringIndex(s[:at[0]], -1); len(tags) > 0 {
			return len(strings.TrimRight(s[:tags[len(tags)-1][0]], " \t"))
		}
	}
	if all := gamePieceTag.FindAllStringIndex(s, -1); len(all) > 0 {
		end := all[len(all)-1][1]
		if end < len(s) && s[end] == '\n' {
			end++
		}
		return end
	}
	return -1
}

var (
	gameComments  = regexp.MustCompile(`(?s)<!--.*?-->`)
	gameStartRe   = regexp.MustCompile(`\bFRAME\s*\.\s*start\s*\(`)
	gameScriptTag = regexp.MustCompile(`(?i)<script\b`)
	gamePieceTag  = regexp.MustCompile(`(?is)<script[^>]*\bsrc=["']?[^"'>]*\b(?:hero|effects|shop|coin|(?:world|monster|weapon|boss|pickup|music|ware)-[a-z0-9-]+)\.js["']?[^>]*>\s*</script>`)
)

// ---------- a copy of what was there ----------

const gameBefore = "before" // the folder in the game's, with a folder in it for each time

var gameStamp = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d$`)

// keepsBefore copies what a version is about to take the place of, but for what Hydra put there itself. An error: it couldn't
// copy all of it, and then nothing may take its place.
func (g *gameWork) keepsBefore(folder string, files map[string][]byte) error {
	g.keptNow = false
	stamp := time.Now().Format("2006-01-02 15.04.05")
	to, n := filepath.Join(folder, gameBefore, stamp), 0
	for name, b := range files {
		now, err := readReal(filepath.Join(folder, filepath.FromSlash(name)))
		if err != nil || bytes.Equal(now, b) || g.brought[name] == gameSum(now) {
			continue
		}
		if err := writeGameFiles(to, map[string][]byte{name: now}); err != nil {
			if !slices.Contains(g.kept, stamp) {
				_ = os.RemoveAll(to)
			}
			return err
		}
		n++
		if g.loses(name, now) && !slices.Contains(g.redone, name) {
			g.redone = append(g.redone, name)
		}
	}
	if n > 0 {
		slices.Sort(g.redone)
		g.kept, g.keptNow = append(g.kept, stamp), true
	}
	return nil
}

// keepsTwo leaves the copies of the last two times, once a version is in the chat.
func (g *gameWork) keepsTwo(folder string) {
	if !g.keptNow {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(folder, gameBefore))
	var old []string
	for _, e := range entries {
		if e.IsDir() && gameStamp.MatchString(e.Name()) && !slices.Contains(g.kept, e.Name()) {
			old = append(old, e.Name())
		}
	}
	slices.Sort(old)
	for _, name := range old[:max(0, len(old)-max(0, 2-len(g.kept)))] {
		_ = os.RemoveAll(filepath.Join(folder, gameBefore, name))
	}
}

// loses is whether a file has something that isn't in the one that takes its place: a comment, another order.
func (g *gameWork) loses(name string, now []byte) bool {
	if g.asWas && slices.Contains(g.changes, strings.TrimSuffix(path.Base(name), ".js")) { // that was asked for
		return false
	}
	switch name {
	case "plan.js":
		raw := gameWindowed(now, "window.PLAN")
		if raw == nil {
			return true
		}
		p, err := planOf(raw)
		return err != nil || !bytes.Equal(gamePlanFile(p), now)
	case "tune.js":
		raw := gameTuneIn(now)
		return raw == nil || !bytes.Equal(readGameTune(raw, g.thePlan()).file(), now) && !bytes.Equal(tuneAsRead(raw), now)
	}
	return name != "index.html" && path.Dir(name) != "." // a piece of theirs with the same name; the page only gets more
}

// tuneAsRead is a tune.js as it would be written with just these numbers.
func tuneAsRead(raw map[string]any) []byte {
	p := &gamePlan{Worlds: make([]*gameWorld, len(gameList(raw["hard"])))}
	return readGameTune(raw, p).file()
}

// keptWords says where what was there is, when more of it is gone than an answer would show.
func (g *gameWork) keptWords() string {
	if len(g.kept) == 0 {
		return ""
	}
	at := "`" + gameBefore + "/" + g.kept[len(g.kept)-1] + "`"
	quoted := func(names []string) string {
		var out []string
		for _, n := range names {
			out = append(out, "`"+n+"`")
		}
		return andList(out)
	}
	if len(g.unread) > 0 {
		return fmt.Sprintf(" %s couldn't be read while this was made (a comma, a quote or a bracket is wrong), so the last changes there aren't in the game. As you had it, it's in %s.", quoted(g.unread), at)
	}
	if len(g.redone) > 0 {
		they := map[bool]string{true: "it's", false: "they're"}[len(g.redone) == 1]
		return fmt.Sprintf(" %s had to be written anew. What you changed there is taken over, and word for word %s in %s.", quoted(g.redone), they, at)
	}
	return ""
}

// ---------- a folder nothing can be written in ----------

// cannotWrite tries the folder the game will go to before anybody works for it: "" when it can be written in, or why not.
func (g *gameWork) cannotWrite() string {
	dir := ""
	if s, err := g.l.app.sessions.Get(g.l.run); err == nil {
		dir = s.Folder
	}
	if g.old != nil && !g.moves {
		dir = g.old.from
	}
	if dir == "" { // it gets one of its own, which can be made
		return ""
	}
	st, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && g.old == nil { // another one is made then
			return ""
		}
		return cannotWords(dir, err)
	}
	if !st.IsDir() {
		return cannotWords(dir, errors.New("it isn't a folder"))
	}
	at := []string{dir}
	if g.old != nil && !g.moves && g.old.in != "" {
		at = append(at, filepath.Join(dir, g.old.in))
	}
	for _, dir := range at {
		if err := tryWriting(dir); err != nil {
			return cannotWords(dir, err)
		}
	}
	if keeps := filepath.Join(dir, gameBefore); g.old != nil && !g.moves { // no version comes without a copy of what was there
		if _, err := os.Lstat(keeps); err == nil {
			if err = tryWriting(keeps); err != nil {
				why := strings.TrimSuffix(osWords(err), ".")
				if st, err := os.Stat(keeps); err == nil && !st.IsDir() {
					why = "it's a file, not a folder"
				}
				return fmt.Sprintf("Nothing was begun: what's there now would be copied into `%s` in the game's folder first, and nothing can be written there: %s. Give it another name, or allow it, and ask again.", gameBefore, why)
			}
		}
	}
	return ""
}

func tryWriting(dir string) error {
	f, err := os.CreateTemp(dir, ".chimera-try-*")
	if err != nil {
		return err
	}
	_, err = f.Write(make([]byte, 4096))
	err = errors.Join(err, f.Close())
	_ = os.Remove(f.Name())
	return err
}

func cannotWords(dir string, err error) string {
	return fmt.Sprintf("Nothing can be written in this chat's folder (%s): %s. So nothing was begun. Pick another folder for the chat, or allow it, and ask again.", dir, strings.TrimSuffix(osWords(err), "."))
}
