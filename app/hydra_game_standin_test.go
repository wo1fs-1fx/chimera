package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// gameStand stands in for the models of a pixel game: answers in the right forms, made of colored boxes and balls with
// made-up names, with the mistakes such models make where a test asks for them. What it can't know it reads out of the
// question, as a model would.
type gameStand struct {
	mu    sync.Mutex
	chats map[string]*gameStood
	n     int
	asked []gameAsked
	// wrong is the mistake in the nth answer (from 1) for a piece or a plan, "" for none.
	wrong func(key string, n int) string
	// wish is what it says is to be changed in a game that's there: one answer after another, the last one again.
	wish []string
	// counts is what it reads out of the message when it's asked for the numbers in it.
	counts string
	// before is called before each answer, for a test that holds one up. An error is what the answer ends with.
	before func(ctx context.Context, on hydraLane, q hydraPrompt) error
}

type gameStood struct {
	first string
	n     int
}

type gameAsked struct {
	on    hydraLane
	q     hydraPrompt
	key   string
	reply string
}

func (s *gameStand) send(ctx context.Context, on hydraLane, q hydraPrompt) (hydraSaid, error) {
	if s.before != nil {
		if err := s.before(ctx, on, q); err != nil {
			return hydraSaid{Chat: q.Chat}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return hydraSaid{Chat: q.Chat}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chats == nil {
		s.chats = map[string]*gameStood{}
	}
	chat := q.Chat
	if chat == "" {
		s.n++
		chat = fmt.Sprint("chat", s.n)
		s.chats[chat] = &gameStood{first: q.Words}
	}
	c := s.chats[chat]
	c.n++
	key, reply := s.answer(c.first, q.Words, c.n)
	s.asked = append(s.asked, gameAsked{on, q, key, reply})
	return hydraSaid{Text: reply, Chat: chat, Msg: SessionMessage{Role: "assistant", Content: reply}}, nil
}

// of is what was asked for a piece, one message after another.
func (s *gameStand) of(key string) (out []gameAsked) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if a.key == key {
			out = append(out, a)
		}
	}
	return out
}

var (
	standPiece = regexp.MustCompile(`Keep the id in the first line as it is: (\w+)\((?:"([^"]*)")?`)
	standMend  = regexp.MustCompile("(?s)THE PIECE AS IT IS:\n```js\n(\\w+)\\((?:\"([^\"]*)\")?")
	standParts = regexp.MustCompile(`only these parts of the plan, each of them whole again: (.*?)\.`)
)

func (s *gameStand) answer(first, last string, n int) (key, reply string) {
	mistake := func(key string) string {
		if s.wrong == nil {
			return ""
		}
		return s.wrong(key, n)
	}
	switch {
	case strings.Contains(first, "Here it's only about names"):
		if strings.Contains(first, `"asks for"`) {
			return "names", `{"named": "", "maker": "", "names": [], "asks for": ` + firstOf(s.counts, "{}") + "}"
		}
		return "names", "Sure!\n```json\n{\"named\": \"Example Run\", \"maker\": \"Nobody\", \"names\": [\"Exampleman\", \"Corda Place A\",]}\n```"
	case strings.Contains(first, "These are its parts, each with its key"):
		if len(s.wish) == 0 {
			return "which", `{"parts": [], "why not": "It's about nothing in it."}`
		}
		return "which", "```json\n" + s.wish[min(n, len(s.wish))-1] + "\n```"
	case strings.Contains(first, "WHAT IS TO BE DIFFERENT ABOUT THIS PIECE"):
		m := standMend.FindStringSubmatch(first)
		if key = m[1]; m[2] != "" {
			key += "-" + m[2]
		}
		_, js, _ := strings.Cut(first, "THE PIECE AS IT IS:\n```js\n")
		js, _, _ = strings.Cut(js, "\n```")
		switch mistake(key) {
		case "same":
		case "breaks":
			js = strings.Replace(js, "draw(p, t) {", "draw(p, t) { p.nobody();", 1)
		default: // everything red is blue
			js = strings.NewReplacer("#d04a3a", "#2040e0", "'red'", "'blue'", "#f0c860", "#2040e0", "#e06a4a", "#2040e0", "#c080d8", "#2040e0").Replace(js)
		}
		return key, "Here it is:\n```js\n" + js + "\n```"
	case strings.Contains(first, "You are the director"):
		p := standPlan(first, mistake("plan"))
		if m := standParts.FindStringSubmatch(last); m != nil {
			some := map[string]any{}
			for _, part := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(m[1], -1) {
				some[part[1]] = p[part[1]]
			}
			p = some
		}
		b, _ := json.MarshalIndent(p, "", " ")
		if mistake("plan") == "cut" {
			return "plan", "```json\n" + string(b[:len(b)/2])
		}
		return "plan", "Here is the plan:\n```json\n" + string(b) + "\n```\nHave fun!"
	case strings.Contains(last, "Which of the two") || strings.Contains(last, "Which one is the better"):
		return "vote", `{"why": "clearer", "better": 1}`
	}
	m := standPiece.FindStringSubmatch(first)
	if m == nil {
		m = standMend.FindStringSubmatch(first)
	}
	if m == nil {
		return "", "I don't know."
	}
	key = m[1]
	if m[2] != "" {
		key += "-" + m[2]
	}
	wrong := mistake(key)
	js := standCode(m[1], m[2], first, wrong)
	switch wrong {
	case "none":
		return key, "I would begin with the body, and then the legs."
	case "cut off":
		return key, "```js\n" + js[:len(js)/2]
	}
	return key, "Here is your piece, as you asked:\n\n```js\n" + js + "\n```\nIt has eight frames."
}

var standRange = regexp.MustCompile(`(?:What there is|What is needed): (.*)`)

// standCount reads out of a director's order how many of something are asked for: the least.
func standCount(order, noun string) int {
	m := regexp.MustCompile(`(\w+)(?: (?:or|to) \w+)? (?:new )?` + noun).FindStringSubmatch(order)
	if m == nil {
		return 0
	}
	return max(slices.Index(gameNumbers, m[1]), 0)
}

// standPlan is a plan of made-up words, as many as the order says.
func standPlan(first, wrong string) map[string]any {
	order := ""
	if m := standRange.FindStringSubmatch(first); m != nil {
		order = m[1]
	}
	set := "Alba"
	more := strings.Contains(order, "new ") || strings.Contains(first, "What is needed")
	if more {
		set = "Brix"
	}
	name := func(kind string, i int) string { return fmt.Sprintf("%s %s %c", set, kind, 'A'+i) }
	colours := [][]string{{"#1c2348", "#2c3a64", "#36506c", "#3c3430", "#f0c060"}, {"#d8a070", "#a86a58", "#7a4a4c", "#5a3a34", "#fff0b0"}, {"#0e2a2c", "#1c4a48", "#2c6458", "#28382c", "#a0f0c0"}, {"#401a30", "#5c2840", "#7a3a48", "#38242c", "#ffb0a0"}}
	p := map[string]any{"title": "Alba Run", "story": "A made-up line on how it goes.", "look": "Boxes and balls.", "hero": map[string]any{"name": "Alba", "what": "a round figure in a red coat"}}
	if more {
		p["story"] = "And then it goes on"
	}
	var worlds, monsters, weapons, pickups, bosses, wares []any
	var names, all []string
	for i := range standCount(order, "worlds?") {
		names = append(names, name("Place", i))
		worlds = append(worlds, map[string]any{"name": names[i], "what": "A place.", "colours": colours[i%4], "stands": []string{"a post", "a wall", "a tree"}, "floats": []string{"a kite"}, "block": "a box", "music": "calm"})
	}
	all = names
	if len(names) == 0 { // they live in the worlds that are there
		for _, m := range regexp.MustCompile(`(?m)^- ([^:\n]+): [^\n]*\(#`).FindAllStringSubmatch(first, -1) {
			all = append(all, m[1])
		}
	}
	had := map[string]bool{}
	if m := regexp.MustCompile(`take none of them: (.*?)\. No pair`).FindStringSubmatch(first); m != nil {
		for _, x := range strings.Split(m[1], ", ") {
			had[x] = true
		}
	}
	pairs := slices.DeleteFunc([][2]string{{"walks", "touch"}, {"flies", "shoots"}, {"hops", "lobs"}, {"runs", "guards"}, {"swoops", "drops"}, {"stays", "bursts"}, {"circles", "shoots"}, {"blinks", "touch"}, {"hops", "explodes"}, {"flies", "drops"}, {"walks", "lobs"}, {"rises", "shoots"}},
		func(x [2]string) bool { return had[x[0]+" and "+x[1]] })
	for i := range standCount(order, "monsters?") {
		x := pairs[i%len(pairs)]
		monsters = append(monsters, map[string]any{"name": name("Beast", i), "what": "A round thing.", "moves": x[0], "attacks": x[1], "worlds": []string{all[i%len(all)], all[(i+1)%len(all)]}})
	}
	if m := regexp.MustCompile(`"shoots" of a weapon[^\n]*\n((?:  - [^\n]*\n?)+)`).FindStringSubmatch(first); m != nil {
		for i, x := range regexp.MustCompile(`  - "([\w ]+)":`).FindAllStringSubmatch(m[1], standCount(order, "weapons?")) {
			weapons = append(weapons, map[string]any{"name": name("Tool", i), "what": "A tube.", "shoots": x[1]})
		}
	}
	does := []string{"heals", "shields", "points", "slows time", "faster shots", "clears the screen"}
	if more {
		does = does[2:]
	}
	for i := range standCount(order, "things? to pick up") {
		pickups = append(pickups, map[string]any{"name": name("Gift", i), "what": "a ball", "does": does[i]})
	}
	attacks := [][]string{{"shoots", "lobs"}, {"bursts", "charges"}, {"drops", "shoots"}, {"lobs", "calls"}}
	need := names
	if m := regexp.MustCompile(`for (?:each|one) of these worlds: (.*?)(?:, and one for|\))`).FindStringSubmatch(order); m != nil {
		need = append(strings.Split(m[1], ", "), names...)
	}
	for i, w := range need {
		bosses = append(bosses, map[string]any{"name": name("Giant", i), "world": w, "what": "A large box.", "attacks": attacks[i%4]})
	}
	for i := range standCount(order, "(?:things?|new things?) to buy") {
		wares = append(wares, map[string]any{"name": name("Ware", i), "what": "a ball", "does": gameWares[[]int{0, 1, 6, 2, 4, 5, 3, 9}[i]].word, "price": 20 + 5*i})
	}
	if len(bosses) > 0 {
		p["boss"] = bosses[len(bosses)-1]
	}
	p["worlds"], p["monsters"], p["weapons"], p["pickups"], p["bosses"], p["wares"] = worlds, monsters, weapons, pickups, bosses, wares
	p["money"], p["shop"] = map[string]any{"name": "bits", "what": "a small round bright thing"}, map[string]any{"name": "The Den", "what": "shelves and a lamp", "keeper": "a round figure with a hat"}
	if wrong == "one boss" {
		p["bosses"] = bosses[len(bosses)-1:]
	}
	if wrong == "faults" { // as real ones have them
		monsters[0].(map[string]any)["moves"] = "teleports"
		if len(monsters) > 2 {
			monsters[2].(map[string]any)["moves"], monsters[2].(map[string]any)["attacks"] = "flies", "shoots"
		}
		if len(worlds) > 0 {
			worlds[0].(map[string]any)["colours"] = []string{"blue", "red"}
		}
	}
	return p
}

func standPic(w, h int, c, d string, moves bool) string {
	head, a := fmt.Sprintf("{ size: [%d, %d], draw(p) { const a = 0;", w, h), ""
	if moves {
		head = fmt.Sprintf("{ size: [%d, %d], frames: 8, secs: .8, draw(p, t) { const a = Math.sin(t * TURN) * 3;", w, h)
	}
	f := func(v float64) string { return fmt.Sprintf("%.0f", v) }
	W, H := float64(w), float64(h)
	a = fmt.Sprintf(" p.line(%s, %d, %s - a, %d, 'iron', 4, .5); p.line(%s, %d, %s + a, %d, 'iron', 4, .6); p.ball(1, 1 + Math.abs(a) / 2, %d, %d, '%s'); p.box(%s, %s, %s, %s, '%s'); p.box(%s, %s, 3, 3, 'black'); p.box(%s, %s, %s, 4, '%s'); } }",
		f(W*.3), h-10, f(W*.3), h-2, f(W*.7), h-10, f(W*.7), h-2, w-2, h-9, c, f(W*.2), f(H*.25), f(W*.2), f(H*.16), d, f(W*.24), f(H*.3), f(W*.3), f(H*.55), f(W*.4), d)
	return head + a
}

// standCode is a piece that does what the question asks for, but for the mistake.
func standCode(kind, id, text, wrong string) string {
	c := []string{"#e06a4a", "#f0c860", "#7ac07a", "#6aaae0", "#c080d8", "#f09ac0", "#f0f0e0", "#70d0c8"}[len(id)*7%8]
	quoted := func(re string) string {
		if m := regexp.MustCompile(re).FindStringSubmatch(text); m != nil {
			return m[1]
		}
		return ""
	}
	switch kind {
	case "hero":
		run := standPic(36, 40, "#e8d8a0", "#d04a3a", true)
		if wrong == "far out" { // its shapes go beyond its size: the frame makes room
			run = strings.Replace(run, "p.ball(1,", "p.ball(-7,", 1)
		}
		return "hero({\n  hand: [28, 22],\n  art: {\n    moving: { run: " + run + " },\n    sprites: { jump: " + standPic(36, 40, "#e8d8a0", "#d04a3a", false) + ", hurt: " + standPic(36, 40, "#d07a6a", "#ffffff", false) + " },\n  },\n});"
	case "world":
		k := regexp.MustCompile(`Its colours: sky (#\w+), what is far (#\w+), what is near (#\w+), the ground (#\w+), a bright accent (#\w+)`).FindStringSubmatch(text)
		far, sky := "post", "p.fade(0, 0, w, h, '"+k[1]+"', .3, .7, '"+k[2]+"');"
		if wrong == "names" {
			far = "postt"
		}
		if wrong == "paint" {
			sky = ""
		}
		if wrong == "fills" { // x is never counted up
			sky += "\n    const hills = []; let x = 0; while (x <= w) hills.push([x, 90 + Math.sin(x / 40) * 20]);"
		}
		return strings.NewReplacer("ID", id, "FAR", far, "SKY", sky, "C1", k[2], "C2", k[3], "C4", k[5]).Replace(`world("ID", {
  air: "dust", rim: "C4",
  ridges: [ { shape: "peaks", colour: "C1", light: .4, high: 90, rough: 4, speed: .1 }, { shape: "hills", colour: "C2", light: .4, high: 45, rough: 3, speed: .25 } ],
  far: ["FAR", "wall"], near: ["tree"], floats: ["kite"],
  sky(p, w, h) {
    SKY
    p.ball(300, 24, 30, 30, "C4"); for (let i = 0; i < 30; i++) p.dots([[rand(i) * w, rand(i + 40) * 80]], 'white', .8);
  },
  art: {
    tiles: { ground: { colours: '14100e 3a2c24 6a5240 9a7a5c', tone(x, y) { const b = cells(x, y, 6); return .2 + rand(b.id) * .4 + b.edge * .2; } } },
    sprites: { post: { size: [14, 80], draw(p) { p.tube(4, 6, 6, 74, 'wood'); p.ball(1, 0, 12, 12, 'C4'); } }, wall: { size: [60, 50], draw(p) { p.box(1, 6, 58, 44, 'stone'); for (let i = 0; i < 5; i++) p.box(1 + i * 12, 0, 7, 8, 'stone'); p.box(24, 26, 12, 24, 'black'); } }, tree: { size: [46, 70], draw(p) { p.tube(19, 36, 8, 34, 'wood'); p.ball(2, 2, 42, 42, 'green'); p.ball(10, 8, 16, 14, 'green'); } }, block: { size: [22, 22], draw(p) { p.box(1, 1, 20, 21, 'red'); p.box(4, 4, 14, 4, 'yellow'); } } },
    moving: { kite: { size: [26, 18], draw(p, t) { const u = Math.sin(t * TURN) * 3; p.poly([[13, 1], [25, 9 + u], [13, 17], [1, 9 - u]], 'C4', .7); p.box(11, 7, 4, 4, 'black'); } } },
  },
});`)
	case "monster":
		mv, at := quoted(`How it moves: "([^"]+)"`), quoted(`How it attacks: "([^"]+)"`)
		if wrong == "moves" {
			mv = map[string]string{"walks": "flies", "flies": "walks", "hops": "walks"}[mv]
		}
		does := map[string]string{"walks": "m.vx = -18;", "runs": "m.vx = -60;", "hops": "if (m.ground && m.t > m.next) { m.vy = -220; m.next = m.t + .7; }", "flies": "m.y = G.ground - 52 + Math.sin(m.t * 4) * 12;",
			"swoops": "m.y = m.t < .7 ? G.ground - 92 : Math.min(G.ground - 14, G.ground - 92 + (m.t - .7) * 110);", "rises": "if (m.y > G.ground && !m.out) m.vy = -90; else { m.out = true; m.vy = 0; }", "stays": "m.vx = 0;",
			"circles": "m.y = G.ground - 46 + Math.sin(m.t * 5) * 14; m.vx = -15 + Math.cos(m.t * 5) * 85;", "blinks": "m.c = (m.c || 0) + dt; if (!m.hidden && m.c > .6) { m.hidden = true; m.c = 0; } else if (m.hidden && m.c > .4) { m.hidden = false; m.c = 0; m.x -= 40; }"}[mv]
		end := ""
		switch at {
		case "guards":
			does += " m.guard = m.t % 1.4 < .7; m.pose = m.guard ? 'angry' : 'go';"
		case "explodes":
			end = "\n  end(m, G) { for (const v of [-120, -60, 0, 60]) G.shoot(m, { art: 'shot', vx: v, vy: -150, gravity: 300 }); },"
		}
		shoots := map[string]string{"shoots": "G.shoot(m, { art: 'shot', vx: -150, vy: 0 });", "lobs": "G.shoot(m, { art: 'shot', vx: -110, vy: -190, gravity: 420 });", "drops": "G.shoot(m, { art: 'shot', vx: -40, vy: 30, gravity: 300 });", "bursts": "for (const v of [-90, -45, 0, 30]) G.shoot(m, { art: 'shot', vx: -130, vy: v });"}[at]
		if shoots != "" {
			shoots = "if (m.wait <= 0 && m.x < G.W) { m.wait = 1.6; " + shoots + " }"
		}
		does += map[string]string{"breaks": "\n    m.legs.forEach((l) => l.move());", "no number": "\n    m.x += m.speed * dt;", "loop": "\n    while (m.t > .5) { m.n = 1; }", "breaks late": "\n    if (G.t > 34) m.legs.move();",
			"fills": "\n    const seen = []; let k = 0; while (k <= m.t) seen.push([m.x, k]);", "fills late": "\n    if (G.t > 34) { const seen = []; let k = 0; while (k <= m.t) seen.push([m.x, k]); }", "fills in blocks": "\n    const seen = []; while (m.t >= 0) seen.push(new Float64Array(200000).fill(m.t));",
			"timer": " if (!m.told) { m.told = true; setTimeout(() => { m.pose = 'angry'; }, 300); }", "page": "\n    document.title = 'x';"}[wrong]
		go_ := standPic(38, 34, c, "#f8f0d0", true)
		if wrong == "still" {
			go_ = strings.Replace(go_, "* 3;", "* 0;", 1)
		}
		if wrong == "dot" { // a name the kit doesn't have, and the frame understands
			go_ = strings.Replace(go_, " } }", " p.dot(9, 9, 'white', 1); } }", 1)
		}
		start := map[string]string{"rises": "m.y = G.ground + 40;", "swoops": "m.y = G.ground - 92;"}[mv]
		if wrong == "sleeps" {
			start += " m.wait = 99;"
		}
		return fmt.Sprintf("monster(%q, {\n  hp: 2, points: 30, colour: %q,\n  art: {\n    moving: { go: %s },\n    sprites: { angry: %s, shot: { size: [10, 10], draw(p) { p.ball(1, 1, 8, 8, 'yellow'); p.box(3, 3, 2, 2, 'white'); } } },\n  },\n  start(m, G) { m.wait = .7; m.next = .3; %s },\n  move(m, dt, G) {\n    m.wait -= dt; %s\n    %s\n  },%s\n});",
			id, c, go_, standPic(38, 34, "#f0a030", "#ffff80", false), start, does, shoots, end)
	case "weapon":
		s := quoted(`How it shoots: "([^"]+)"`)
		x := map[string][2]string{"straight": {".3", "{ x, y, vx: 320, damage: 1 }"}, "rapid": {".09", "{ x, y, vx: 380, damage: .4 }"}, "spread": {".45", ""}, "arc": {".7", "{ x, y, vx: 200, vy: -200, gravity: 500, damage: 4 }"}, "pierce": {".6", "{ x, y, vx: 420, damage: 2, pierce: true }"},
			"homing": {".45", "{ x, y, vx: 240, damage: 1.5, homing: true }"}, "boomerang": {".7", "{ x, y, vx: 300, damage: 2, pierce: true, life: 2, step(b, dt) { b.vx -= 420 * dt; } }"}, "wave": {".3", "{ x, y, vx: 260, damage: 1, step(b) { b.vy = Math.cos(b.t * 12) * 200; } }"},
			"bounces": {".4", "{ x, y, vx: 220, vy: 60, gravity: 600, bounce: true, damage: 1.5 }"}, "splits": {".7", "{ x, y, vx: 240, vy: -60, gravity: 200, burst: 5, damage: 2 }"}, "chains": {".5", "{ x, y, vx: 320, chain: 3, damage: 1.2 }"}, "short": {".1", "{ x, y, vx: 300, damage: .5, life: .25, pierce: true }"}}[s]
		fire := "G.shot(" + x[1] + ");"
		if s == "spread" {
			fire = "for (const v of [-120, -60, 0, 60, 120]) G.shot({ x, y, vx: 300, vy: v, damage: 1 });"
		}
		switch wrong {
		case "shoots":
			fire = "G.shot({ x, y, vx: 320, damage: 1 });"
		case "silent":
			fire = "G.sound('hit');"
		}
		return fmt.Sprintf("weapon(%q, {\n  every: %s, ammo: 30, sound: [[600, .03], [300, .05]],\n  art: { sprites: { held: { size: [20, 10], draw(p) { p.tube(1, 1, 18, 8, %q); p.box(14, 0, 5, 10, 'iron'); p.box(2, 3, 4, 4, 'white'); } }, bullet: { size: [9, 7], draw(p) { p.ball(0, 0, 9, 7, 'yellow'); p.box(3, 2, 2, 2, 'white'); } } } },\n  fire(G, x, y) { %s },\n});", id, x[0], c, fire)
	case "pickup":
		does := quoted(`is called when the hero takes it: (G\.\w+\([^)]*\))`) + ";"
		if wrong == "does" {
			does = "G.sound('pick');"
		}
		return fmt.Sprintf("pickup(%q, {\n  art: { moving: { item: { size: [20, 20], draw(p, t) { const u = Math.sin(t * TURN); p.ball(2, 2 + u, 16, 16, %q); p.box(8, 5 + u, 4, 10, 'white'); p.dots([[5, 6 + u]], 'white', 1); } } } },\n  take(G) { %s },\n});", id, c, does)
	case "ware":
		goes := ""
		if strings.Contains(text, "comes along") && wrong == "" {
			goes = ", go: " + standPic(20, 20, c, "#ffffff", true)
		}
		return fmt.Sprintf("ware(%q, {\n  art: { moving: { item: %s%s }, sprites: { shot: { size: [7, 7], draw(p) { p.ball(0, 0, 7, 7, 'yellow'); p.box(2, 2, 2, 2, 'white'); } } } },\n});", id, standPic(22, 22, c, "#fff8d0", true), goes)
	case "coin":
		one, two := "yellow", "white"
		if wrong == "dark" {
			one, two = "#101018", "#101018"
		}
		return fmt.Sprintf("coin({\n  art: { moving: { item: { size: [12, 12], draw(p, t) { const w = 4 + Math.abs(Math.cos(t * TURN / 2)) * 7; p.ball(6 - w / 2, 0, w, 12, '%s'); p.box(5, 3, 2, 6, '%s'); } } } },\n});", one, two)
	case "shop":
		fade := "p.fade(0, 0, w, h, 'wood', .2, .5, 'brick');"
		if wrong == "paint" {
			fade = ""
		}
		return "shop({\n  sky(p, w, h) { " + fade + " for (let i = 0; i < 6; i++) { p.box(i * 82, 30, 74, 5, 'wood'); p.tube(i * 82 + 8, 14, 12, 16, 'teal'); p.ball(i * 82 + 32, 16, 14, 14, 'red'); } p.glow(240, 40, 60, 'amber'); p.box(0, 150, w, 30, 'wood'); },\n  art: { moving: { keeper: " + standPic(50, 70, c, "#ffffff", true) + " } },\n});"
	case "boss":
		k := 72
		if strings.Contains(text, "huge and full") {
			k = 92
		}
		var attacks []string
		for _, m := range regexp.MustCompile(`  - "(\w+)":`).FindAllStringSubmatch(text, -1) {
			attacks = append(attacks, m[1])
		}
		if wrong == "attacks" {
			attacks = attacks[:1]
		}
		does := map[string]string{"shoots": "G.shoot(m, { art: 'shot', y: G.ground - 14, vx: -140, vy: 0 });", "lobs": "G.shoot(m, { art: 'shot', vx: -120, vy: -200, gravity: 420 });", "drops": "G.shoot(m, { art: 'shot', x: G.hero.x + 60, y: 20, vx: -20, vy: 80, gravity: 200 });",
			"bursts": "for (const v of [-80, -30, 20]) G.shoot(m, { art: 'shot', vx: -130, vy: v });", "charges": "m.rush = 1.1;", "calls": "G.call();"}
		var turns []string
		for i, a := range attacks {
			turns = append(turns, fmt.Sprintf("if (m.n %% %d === %d) { %s }", len(attacks), i, does[a]))
		}
		return strings.NewReplacer("ID", id, "K-4", fmt.Sprint(k-4), "K-6", fmt.Sprint(k-6), "K-10", fmt.Sprint(k-10), "K-26", fmt.Sprint(k-26), "K+2", fmt.Sprint(k+2), "[K", fmt.Sprint("[", k), "COL", c, "TURNS", strings.Join(turns, " else ")).Replace(`boss("ID", {
  points: 200, colour: "#ff9040",
  art: { moving: { go: { size: [K, K+2], draw(p, t) { const a = Math.sin(t * TURN) * 3; p.box(6, K-10, 20, 12, 'iron'); p.box(K-26, K-10, 20, 12, 'iron'); p.ball(2, 4 + a, K-4, K-6, "COL"); p.ball(14, 24 + a, 18, 18, 'white'); p.box(18, 30 + a, 6, 6, 'black'); p.box(12, 48 + a, 40, 14, 'black'); for (let i = 0; i < 5; i++) p.roof(12 + i * 8, 48 + a, 8, 7, 'white'); p.box(40, 12 + a, 24, 8, 'brass'); } } }, sprites: { shot: { size: [14, 14], draw(p) { p.ball(1, 1, 12, 12, 'orange'); p.ball(4, 4, 6, 6, 'yellow'); } } } },
  start(m, G) { m.wait = 2; m.n = 0; m.rush = 0; },
  move(m, dt, G) {
    m.rush -= dt; m.vx = m.rush > 0 ? (m.rush > .1 ? -170 : 0) : clamp((G.W - 60 - m.x) * 2, -90, 90); m.wait -= dt * (2 - m.life);
    if (m.wait <= 0) { m.wait = 2.2; m.n++; TURNS }
  },
});`)
	case "music":
		notes := []string{"C4", "D4", "E4", "G4", "A4", "C5", "D5", "E5"}
		var lead []string
		for i := range 64 {
			if i%2 == 0 {
				lead = append(lead, notes[(i*5/2+len(id))%8])
			} else {
				lead = append(lead, "-")
			}
		}
		if wrong == "notes" {
			lead[4], lead[6] = "H5", "X2"
		}
		if wrong == "half a bar" { // the frame fills it up
			lead = lead[:60]
		}
		return fmt.Sprintf("music(%q, {\n  tempo: 110,\n  lead: %q,\n  bass: %q,\n  beat: \"x.h.s.h.x.hxs.h.\",\n});", id, strings.Join(lead, " "), strings.Repeat("C3 . . . G2 . . . A2 . . . E2 . . . ", 4))
	}
	names := []string{"jump", "foe", "hit", "kill", "hurt", "shield", "pick", "world", "boss", "win", "lose", "start"}
	if wrong == "some" {
		names = names[:9]
	}
	var b strings.Builder
	b.WriteString("effects({\n")
	for i, n := range names {
		fmt.Fprintf(&b, "  %s: [[%d, .04], [%d, .06]],\n", n, 200+40*i, 300+30*i)
	}
	b.WriteString("});")
	return b.String()
}

// ---------- a run with it ----------

// gameApp is an app with chats, whose data and home folders are the test's.
func gameApp(t *testing.T) *App {
	t.Helper()
	a, _ := toolsApp(t, newToolsOllama(t))
	look, rests, levels, fights, wholes, grace := hydraLook, hydraRests, gameLevels, gameFights, gameWholes, gameGraceLeast
	hydraLook, hydraRests, gameLevels, gameFights, gameWholes, gameGraceLeast = 20*time.Millisecond, 20*time.Millisecond, 8, 6, 3, 300*time.Millisecond
	t.Cleanup(func() {
		hydraLook, hydraRests, gameLevels, gameFights, gameWholes, gameGraceLeast = look, rests, levels, fights, wholes, grace
	})
	return a
}

var gameLanes = []hydraLane{{device: "a", name: "Mac Studio", model: "m", speed: 60, params: 35, sees: true}, {device: "a", name: "Mac Studio", model: "m", seat: 1, speed: 60, params: 35, sees: true}, {device: "b", name: "MacBook Pro", model: "m", speed: 50, params: 35, sees: true}, {device: "c", name: "Laptop", model: "m", speed: 20, params: 35}}

// gameAsksFor has a message answered by the stand-in's computers, in a new chat or the one it's given, and gives the chat
// once it's over. do gets the run's lead as soon as it has begun.
func gameAsksFor(t *testing.T, a *App, stand *gameStand, chat string, req chatReq, do func(l *hydraLead)) (*Session, *LongRun) {
	t.Helper()
	return gameAsksBy(t, a, stand, chat, req, func(s *Session) *hydraWay {
		if chat == "" {
			return hydraGameWay()
		}
		return hydraMoreGameWay(a, s)
	}, do)
}

// gameDone waits until the run in a chat is over, also on a computer with much else to do.
func gameDone(t *testing.T, a *App, chat string) (*Session, *LongRun) {
	t.Helper()
	for end := time.Now().Add(4 * time.Minute); a.hydraLeads(chat); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it's still being led")
		}
	}
	return hydraDone(t, a, chat)
}

// gameAsksBy is gameAsksFor by a way of its own.
func gameAsksBy(t *testing.T, a *App, stand *gameStand, chat string, req chatReq, by func(s *Session) *hydraWay, do func(l *hydraLead)) (*Session, *LongRun) {
	t.Helper()
	s := &Session{}
	if chat == "" {
		s = a.sessions.New()
		s.Title = "A pixel game"
	} else if got, err := a.sessions.Get(chat); err != nil {
		t.Fatal(err)
	} else {
		s = got
	}
	l := a.newHydraLead(s.ID, req, req.Message)
	l.lanes = func() []hydraLane { return gameLanes }
	l.send = stand.send
	way := by(s)
	if way == nil {
		t.Fatal("it doesn't see that the chat has a game")
	}
	now := time.Now()
	run := &LongRun{Hydra: true, Kind: "hydra-" + way.id, Title: way.name, State: "working", Began: now, Phases: way.phases(l)}
	s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: req.Message, At: now}, SessionMessage{Role: "assistant", At: now, LongRun: run})
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	a.hydraGoing.Store(s.ID, l)
	done := make(chan bool)
	go func() { defer close(done); l.lead(way) }()
	if do != nil {
		do(l)
	}
	select {
	case <-done:
	case <-time.After(4 * time.Minute): // it takes seconds, but for a computer that has forty other things to do
		l.stop()
		t.Fatal("it doesn't come to an end")
	}
	s, err := a.sessions.Get(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s, longRunOf(s)
}

var errStandIn = errors.New("the stand-in says no")
