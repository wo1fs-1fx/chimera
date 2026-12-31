package main

import (
	"cmp"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// What the models are asked for a pixel game (hydra_game.go). Only the form of an answer stands here, and what a program
// will check of it: no idea, name, color or number of a game. The samples (hydra_game/samples) come from quite another kind
// of game, a kitchen, and only show the form: a piece that repeats its sample goes back. All of it was tried out in the
// night to Dec 29 2026 with three games; the words for colors are the ones the drawing kit has (skills/pixel-art).

//go:embed hydra_game
var gameKit embed.FS

// gameFile is a file of the kit.
func gameFile(name string) string {
	b, err := gameKit.ReadFile("hydra_game/" + name)
	if err != nil {
		panic(err) // it's built in
	}
	return string(b)
}

// gameSample shows the form of a piece of that kind.
func gameSample(kind string) string { return strings.TrimSpace(gameFile("samples/" + kind + ".js")) }

// gameWord is one of the words a plan has for how a thing behaves, and what it means for whoever makes the thing.
type gameWord struct{ word, means string }

// gameShown is a line or two for each way to move, to attack and to shoot that do what the word says. They go back with a
// piece that does otherwise: told only what wasn't so, five of the twenty-four monsters and weapons of Dec 29 2026 came back
// wrong three times, with timers that held each other up. How it looks, and all else it does, stays its maker's.
var gameShown = map[string]string{
	"walks":   "m.vx = -18;",
	"runs":    "m.vx = -60;",
	"hops":    "in start: m.next = 0.3; in move: if (m.ground && m.t > m.next) { m.vy = -220; m.next = m.t + 0.7; }",
	"flies":   "m.y = G.ground - 52 + Math.sin(m.t * 4) * 12;",
	"swoops":  "in start: m.y = G.ground - 92; in move: m.y = m.t < 0.7 ? G.ground - 92 : Math.min(G.ground - 14, G.ground - 92 + (m.t - 0.7) * 110);",
	"rises":   "in start: m.y = G.ground + 40; in move: if (m.y > G.ground && !m.out) m.vy = -90; else { m.out = true; m.vy = 0; }",
	"stays":   "m.vx = 0;",
	"circles": "m.y = G.ground - 46 + Math.sin(m.t * 5) * 14; m.vx = -15 + Math.cos(m.t * 5) * 85;",
	"blinks":  "in start: m.c = 0; in move: m.c += dt; if (!m.hidden && m.c > 0.6) { m.hidden = true; m.c = 0; } else if (m.hidden && m.c > 0.4) { m.hidden = false; m.c = 0; m.x -= 40; }",

	"charges":  "m.vx = m.t < 0.8 ? -10 : -170; (and another m.pose before it rushes)",
	"shoots":   "in start: m.wait = 0.7; in move, before anything that returns: m.wait -= dt; if (m.wait <= 0 && m.x < G.W) { m.wait = 1.6; G.shoot(m, { art: 'shot', vx: -150, vy: 0 }); }",
	"lobs":     "in start: m.wait = 0.7; in move, before anything that returns: m.wait -= dt; if (m.wait <= 0 && m.x < G.W) { m.wait = 1.6; G.shoot(m, { art: 'shot', vx: -110, vy: -190, gravity: 420 }); }",
	"drops":    "in start: m.wait = 0.4; in move, before anything that returns: m.wait -= dt; if (m.wait <= 0 && m.x < G.W && m.y < G.ground - 45) { m.wait = 1.6; G.shoot(m, { art: 'shot', vx: -40, vy: 30, gravity: 300 }); }",
	"bursts":   "in start: m.wait = 0.7; in move, before anything that returns: m.wait -= dt; if (m.wait <= 0 && m.x < G.W) { m.wait = 2; for (const v of [-90, -45, 0, 30]) G.shoot(m, { art: 'shot', vx: -130, vy: v }); }",
	"guards":   "m.guard = m.t % 1.4 < 0.7; (and another m.pose while it is true)",
	"explodes": "beside move: end(m, G) { for (const v of [-120, -60, 0, 60]) G.shoot(m, { art: 'shot', vx: v, vy: -150, gravity: 300 }); }",

	"straight":  "every: 0.3; in fire: G.shot({ x, y, vx: 320, vy: 0, damage: 1, art: 'bullet' });",
	"rapid":     "every: 0.09; in fire: G.shot({ x, y, vx: 380, vy: 0, damage: 0.4, art: 'bullet' });",
	"spread":    "every: 0.45; in fire: for (const v of [-120, -60, 0, 60, 120]) G.shot({ x, y, vx: 300, vy: v, damage: 1, art: 'bullet' });",
	"arc":       "every: 0.7; in fire: G.shot({ x, y, vx: 200, vy: -200, gravity: 500, damage: 4, art: 'bullet' });",
	"pierce":    "every: 0.6; in fire: G.shot({ x, y, vx: 420, vy: 0, damage: 2, pierce: true, art: 'bullet' });",
	"homing":    "every: 0.45; in fire: G.shot({ x, y, vx: 240, vy: 0, damage: 1.5, homing: true, art: 'bullet' });",
	"boomerang": "every: 0.7; in fire: G.shot({ x, y, vx: 300, vy: 0, damage: 2, pierce: true, life: 2, art: 'bullet', step(b, dt) { b.vx -= 420 * dt; } });",
	"wave":      "every: 0.3; in fire: G.shot({ x, y, vx: 260, vy: 0, damage: 1, art: 'bullet', step(b, dt) { b.vy = Math.cos(b.t * 12) * 200; } });",
	"bounces":   "every: 0.4; in fire: G.shot({ x, y, vx: 220, vy: 60, gravity: 600, bounce: true, damage: 1.5, art: 'bullet' });",
	"splits":    "every: 0.7; in fire: G.shot({ x, y, vx: 240, vy: -60, gravity: 200, burst: 5, damage: 2, art: 'bullet' }); (the frame makes the pieces; with bounce it never breaks)",
	"chains":    "every: 0.5; in fire: G.shot({ x, y, vx: 320, vy: 0, chain: 3, damage: 1.2, art: 'bullet' });",
	"short":     "every: 0.1; in fire: G.shot({ x, y, vx: 300, vy: 0, damage: 0.5, life: 0.25, pierce: true, art: 'bullet' });",
}

func gameMeans(list []gameWord, word string) string {
	for _, w := range list {
		if w.word == word {
			return w.means
		}
	}
	return ""
}

func gameWordsOf(list []gameWord) (out []string) {
	for _, w := range list {
		out = append(out, w.word)
	}
	return out
}

// gameListed is the words with what they mean, a line each.
func gameListed(list []gameWord) string {
	var b strings.Builder
	for i, w := range list {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "  - %q: %s", w.word, w.means)
	}
	return b.String()
}

func gameQuoted(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = `"` + w + `"`
	}
	return strings.Join(q, ", ")
}

// gameMoves is how a monster moves.
var gameMoves = []gameWord{
	{"walks", `stays on the ground and comes on at the ground's own pace or a little faster: m.vx from -35 to 15`},
	{"runs", `stays on the ground and runs at the hero: m.vx = -45 to -90`},
	{"hops", `jumps again and again: when m.ground is true and a short wait is over, m.vy = -180 to -300. At least two hops of 14 points or more while it can be seen`},
	{"flies", `stays in the air and goes up and down by 8 points or more, never lower than 15 points above the ground: set m.y from m.t with Math.sin`},
	{"swoops", `comes in high (m.y at G.ground - 70 or higher), then dives 40 points or more down towards the hero, and may rise again`},
	{"rises", `starts hidden below the ground (in start: m.y = G.ground + 40), comes up out of it within its first second (m.vy = -90 until m.y <= G.ground) and then stays there`},
	{"circles", `stays in the air and flies loops or a lying eight: up and down by 15 points or more (set m.y from m.t with Math.sin, never lower than 12 above the ground), and m.vx swings between about -90 and 60 with Math.cos, so that it comes nearer and goes back at least twice while it can be seen`},
	{"blinks", `vanishes and comes back at another place: m.hidden = true for 0.3 to 0.6 seconds (the frame then doesn't draw it and nothing touches it), and before m.hidden = false it moves (m.x -= 30 to 60, or another m.y). First within 0.9 s after it can be seen, two times or more`},
	{"stays", `stands still on the ground (m.vx = 0) and lets the ground carry it along`},
}

// gameAttacks is what it does to the hero.
var gameAttacks = []gameWord{
	{"touch", `only hurts whoever runs into it`},
	{"charges", `is slow first, then rushes at the hero: its m.vx becomes at least 80 faster to the left than it was at the start (-120 to -200), about 0.8 s after it can be seen, and it shows with another picture (m.pose) that it is about to`},
	{"shoots", `shoots straight at the hero's height or aims: G.shoot(m, { art, vx: -150, vy: 0 }), first within 1.2 s after it can be seen, then every 1.2 s or slower`},
	{"lobs", `throws in an arc: G.shoot(m, { art, vx: -110, vy: -190, gravity: 420 }), first within 1.2 s after it can be seen, then every 1.4 s or slower`},
	{"drops", `lets something fall from the air: G.shoot(m, { art, vx: -40, vy: 30, gravity: 300 }) from at least 45 points above the ground, first within 1.2 s after it can be seen (only for one that flies, swoops or circles)`},
	{"bursts", `shoots three to five at once that spread out: G.shoot in a for loop with different vy, first within 1.4 s after it can be seen, then every 2 s or slower`},
	{"guards", `has a shield of some kind: while m.guard is true, shots bounce off it. It guards for about 0.7 s, then is open for about 0.7 s, again and again, and shows which by its picture (m.pose)`},
	{"explodes", `goes off when it is killed: a function end(m, G) beside move, called once at that moment, with three to five G.shoot(m, { art: "shot", vx, vy, gravity: 300 }) in a for loop that fly apart (vx from -140 to 90, vy from -200 to -60)`},
}

// gameShoots is how a weapon shoots.
var gameShoots = []gameWord{
	{"straight", `one shot straight ahead, every 0.2 to 0.4 s`},
	{"rapid", `very many small quick shots: every 0.06 to 0.12 s`},
	{"spread", `three to six shots at once that fan out (different vy)`},
	{"arc", `a heavy thing thrown in an arc that comes down 100 to 200 points ahead: vx about 180, vy about -200, gravity about 500, much damage, every 0.5 to 0.9 s`},
	{"pierce", `one strong shot that goes through everything (pierce: true), every 0.5 to 0.9 s`},
	{"homing", `shots that find their way to a monster by themselves (homing: true), every 0.35 to 0.7 s`},
	{"boomerang", `flies out and comes back: a step(b, dt) that lowers b.vx until it is below zero; pierce: true, every 0.5 to 0.9 s`},
	{"wave", `shots that go up and down on their way: a step(b, dt) that sets b.vy from b.t with Math.cos, every 0.2 to 0.5 s`},
	{"bounces", `a ball that bounces along the ground: bounce: true, vy about 60, gravity about 600, life 2, every 0.35 to 0.6 s`},
	{"splits", `one large shot that breaks into pieces when it hits or falls: burst: 5 (3 to 8 pieces), gravity about 150, every 0.5 to 0.9 s`},
	{"chains", `a shot that jumps from one monster to the next: chain: 3 (2 to 5), every 0.35 to 0.7 s`},
	{"short", `a jet that reaches only about 60 to 110 points (life 0.15 to 0.35) but hits hard, every 0.06 to 0.15 s, pierce: true`},
}

// gameDoes is what a thing that lies on the way does, and the call for it.
var gameDoes = []gameWord{
	{"heals", `G.heal(1)`},
	{"shields", `G.shield(8)`},
	{"points", `G.points(100)`},
	{"slows time", `G.slow(5)`},
	{"faster shots", `G.fury(7)`},
	{"clears the screen", `G.blast()`},
}

// gameBossAttacks is what a boss does.
var gameBossAttacks = []gameWord{
	{"shoots", `shoots straight or aims: G.shoot(m, { art, vx: -150, vy: 0 })`},
	{"lobs", `throws in an arc: G.shoot(m, { art, vx: -130, vy: -200, gravity: 420 })`},
	{"drops", `lets things fall from high up: G.shoot(m, { art, x: …, y: 20, vx: -20, vy: 80, gravity: 200 })`},
	{"bursts", `three to five shots at once that spread out, in a for loop`},
	{"charges", `rushes across to the left (m.vx = -140 to -200 for about a second) and goes back`},
	{"calls", `calls a monster: G.call(), every 5 s or slower`},
}

// gameWares is what a thing in the shop does.
var gameWares = []gameWord{
	{"heart", `one more heart for good`},
	{"damage", `every shot hits harder`},
	{"quick", `shoots faster`},
	{"jump", `one more jump in the air`},
	{"luck", `more gifts lie on the way, and more to collect`},
	{"shield", `a ward against one hit in every world`},
	{"companion", `a small friend who flies along beside the hero and shoots too`},
	{"magnet", `what lies about comes by itself`},
	{"ammo", `found weapons last longer`},
	{"life", `gets up again once after falling`},
}

const gameShapes = `PICTURES. A picture is { size: [width, height], draw(p) { … } }, one that moves { size: [width, height], frames: 8, secs: 0.7, draw(p, t) { … } }: t goes from 0 to 1 again and again, so Math.sin(t * TURN) comes back. One point is one large pixel. x goes to the right, y DOWN, 0, 0 is the upper left corner. The shapes shade themselves, and a dark outline comes around everything by itself:
- p.box(x, y, w, h, colour)  p.ball(x, y, w, h, colour): round, fills that box  p.tube(x, y, w, h, colour): an upright cylinder  p.roof(x, y, w, h, colour): a triangle, its tip at the top. x and y are always the upper left corner.
- p.poly([[x, y], …], colour, light)  p.line(x0, y0, x1, y1, colour, thickness, light)  p.dots([[x, y], …], colour, light). light goes from 0 (dark) to 1.
- p.fade(x, y, w, h, colour, light above, light below, second colour): a dithered field, like a sky  p.glow(x, y, radius, colour): light around a lamp.
- Colours: stone, iron, brass, wood, straw, brick, red, orange, amber, yellow, green, teal, blue, purple, pink, skin, bone, ice, white, black, or a code like "#c03a2b", or see-through "rgba(255, 210, 120, .3)".
Draw from the large shapes down: first the body, then what makes it that very thing (head, eyes, limbs, clothes, teeth, bands), last a few light points. 8 to 20 shapes each. Everything stays inside its size and fills nearly all of it, the feet at the bottom. No Math.random in a picture: rand(n) gives a number from 0 to 1 that is always the same for the same n. Only these functions exist.`

const gameHead = `You make one piece of a pixel art game. Other computers make the other pieces at this very moment, by the same plan. A ready frame joins them: it scrolls, spawns, checks hits, counts and draws.

THE GAME: "%s". %s The look: %s
%s
Write ONE JavaScript code block of the same form as this sample, and nothing after it. (The sample is from quite another game. It only shows the form: take nothing else from it.)

` + "```" + `js
%s
` + "```" + `
`

const gameHeroWords = `THE HERO: %s: %s

- The hero faces and runs to the RIGHT. run: moving, 8 frames, both legs swing to and fro, the body bobs. jump and hurt: one picture each, the same figure in another pose. All of the size [36, 40] or up to [44, 46], all the same.
- hand: [x, y] is where in the picture the front hand is: the frame draws the weapon there, so draw none yourself. The front arm reaches forward to that point.
- The head is large and has a face or what makes the hero known at once. The hero has to stand out from dark and light places alike: strong, light colours.
`

const gameWorldWords = `THE WORLD: "%s": %s
Its colours: sky %s, what is far %s, what is near %s, the ground %s, a bright accent %s. Keep to them.
What stands in it: %s. What floats in it: %s. The thing to jump over: %s.
The other worlds, which must not look like this one: %s

- sky(p, w, h): painted once, w is 480, h is 180. Fill ALL of it, first with p.fade(0, 0, w, h, …), then what never moves: sun or moon, stars, clouds, light, very far shapes. Dither with p.fade, and make it rich: this is what one sees most.
- ridges: two or three rows of silhouettes behind everything that the frame draws and scrolls, from far to near. shape: "hills", "peaks", "blocks" (like roofs) or "wood" (like tree tops), high in points (20 to 110), rough 2 to 8, speed .08 to .5, light 0 to 1.
- far: the names of two or three pictures of what stands far away (up to 80 x 110 points), near: one to three that stand near (up to 90 x 110), floats: one or two in the air (up to 60 x 36). The frame sets them, scrolls them and makes the far ones paler. Detailed, large, each at least 10 shapes.
- art.tiles.ground: the ground, 64 x 64 points that repeat: { colours: "four or five codes from dark to light", tone(x, y) → 0 (dark) to 1 (light) }. Ready to call: noise(x, y, across), bricks(x, y, across, down) → { id, u, v, edge }, cells(x, y, across) → { id, edge, dx, dy }, rand(id).
- art.sprites.block: the thing to jump over, at most 28 x 28 points, bright, so that one sees it.
- air: "rain", "snow", "embers", "leaves", "bubbles", "dust" or "". rim: the colour of the ground's upper edge.
- The monsters and the hero run in front of it between y = 60 and y = 150: keep that part calm, and darker or lighter than they are, not full of small bright things.
`

const gameMonsterWords = `THE MONSTER: "%s": %s
It lives in: %s
How it moves: "%s": %s.
How it attacks: "%s": %s.

- art.moving.go: how it looks as it moves, 8 frames, facing LEFT (it comes from the right, towards the hero). 28 to 60 points wide and 26 to 56 high. Its parts really move: legs, wings, jaws, arms, by 2 points or more. art.sprites: another pose for its attack if it has one, and "shot": what it shoots or throws, 8 to 16 points, if it does.
- m is this one monster: m.x its middle, m.y its FEET (G.ground is the ground's height, smaller is higher), m.vx and m.vy its own speed in points a second, m.t the seconds since it came, m.ground true while it stands, m.pose the name of the picture shown. Anything else you keep in m too.
- The frame carries it to the left with the ground at G.speed (about 115) points a second and adds m.vx and m.vy by itself: set the speed, don't add it to m.x. What is on the ground falls by itself. It can be seen for about 2.5 seconds only (m.x < G.W, G.W is about 320), so everything begins soon.
- start(m, G) once, move(m, dt, G) 60 times a second. G.hero.x, G.hero.y, G.near(m, 90), G.aim(m, 150) → { vx, vy } towards the hero, G.sound("foe").
- No setTimeout: count the time yourself, like m.wait -= dt. A picture changes with m.pose = 'its name'.
- hp 1 to 4. Somebody with quick fingers must be able to jump over it or shoot it.
`

const gameWeaponWords = `THE WEAPON: "%s": %s
How it shoots: "%s": %s.

- art.sprites.held: the weapon in the hero's hand, pointing to the RIGHT, 16 to 28 points wide and 8 to 16 high. art.sprites.bullet (or art.moving.bullet): what it shoots, 6 to 20 points, bright, so that one sees it in front of anything.
- every: seconds from one shot to the next while the key is held. ammo: how many times it can be fired after it was picked up. sound: two to four [pitch, seconds].
- fire(G, x, y): x, y is the end of the weapon. G.shot({ x, y, vx, vy, damage, art: 'bullet', gravity, life, pierce, homing, bounce, burst, chain, step }): vx to the right (200 to 450, and 130 to 220 for what is thrown in an arc, or it flies over everybody), gravity in points a second a second, life in seconds (2 if left out), step(b, dt) is called 60 times a second with b.x, b.y, b.vx, b.vy, b.t. A plain monster has 2 or 3 lives, and damage is 1 for a plain shot: less for many small ones, more for slow heavy ones. The hand is only about 17 points above the ground: a shot that sinks lower is gone (except one that bounces). G.foes is the list of all monsters there are now, each with x, y (its feet), w and h.
`

const gamePickupWords = `THE THING TO PICK UP: "%s": %s
What it does: "%s". take(G) is called when the hero takes it: %s.

- art.moving.item: 18 to 28 points large, 8 frames, it shines, turns or bobs. Bright, and known at a glance.
`

const gameBossWords = `THE BOSS at the end of the world "%s": "%s": %s
Its attacks, all of them in turn, and more often as its life sinks:
%s

- art.moving.go: %s, 8 frames, facing LEFT, at least 20 shapes, its parts move. art.sprites.shot (and others): what it throws, 10 to 18 points. Another pose for an attack if you like (m.pose = its name).
- m.x is its middle, m.y its FEET (G.ground is the ground's height, smaller is higher), m.vx and m.vy its own speed: set them, the frame adds them. The boss is not carried along by the ground. It comes in from the right by itself and stays in the right half (its home is about G.W - 60; G.W is 240 to 640), except when it charges. where: "air" at the top if it hovers; else it falls to the ground by itself.
- m.life goes from 1 to 0, m.t is the seconds since it came. Anything else you keep in m.
- start(m, G) once, move(m, dt, G) 60 times a second. G.shoot(m, { art, x, y, vx, vy, gravity }), G.hero, G.aim(m, 150) → { vx, vy }, G.call().
- No setTimeout: count the time yourself, like m.wait -= dt.
- Fair: about 1.2 to 2 seconds between two attacks, never one attack that can't be jumped over, and before each one it shows what is coming. Its body can be hit from the ground: keep it low enough.
`

const gameWareWords = `A THING TO BUY in the shop between two worlds: "%s": %s
What it does: %s.

- art.moving.item: how it lies in the shop, 20 to 30 points wide and high, 8 frames: it shines, turns or bobs, its parts move by 2 points or more. At least 7 shapes, bright, known at a glance.
%s`

const gameFriendWords = `- It is a companion, so it comes along: art.moving.go: how it flies beside the hero, facing RIGHT, 16 to 26 points wide and high, 8 frames, its wings, tail or flame really move. art.sprites.shot: what it shoots, 6 to 9 points, bright.
`

const gameCoinWords = `WHAT ONE COLLECTS all the way: "%s", a single one of it: %s

- art.moving.item: 9 to 14 points wide and high, 8 frames, it turns, glints or flickers. Very bright, 3 to 6 simple shapes: dozens of them lie on the way, in front of light and dark places.
`

const gameShopWords = `THE SHOP between two worlds: "%s": %s
Who sells there: %s

- sky(p, w, h): the whole place, painted once, w is 480, h is 180: fill ALL of it, first with p.fade(0, 0, w, h, …), then walls, shelves, wares, lamps with p.glow, a floor from y = 150 down. At least 20 shapes, warm and rich, but dark enough that light letters can be read in front of it.
- art.moving.keeper: who sells, seen from the front, 44 to 64 points wide and 64 to 90 high, 8 frames: breathes, blinks, lifts a hand, by 2 points or more. At least 12 shapes, a face one remembers.
`

const gameMusicWords = `THE MUSIC of %s Its mood: %s

- Each sign is a sixteenth of a bar; 16 signs are a bar. A note is a letter, a sharp or a flat and an octave, like F#4 or Bb2. "-" holds the note before, "." is a rest. Everything repeats.
- lead: a melody one can hum, 64 or 128 signs (4 or 8 bars), from C4 to C6, at least 6 different notes, with a beginning, an answer and rests. bass: 32, 64 or 128 signs, from C2 to C4. beat: 16 or 32 signs, x is the drum, s the snare, h the hat, . nothing. tempo: 80 to 170.
- Its key, its rhythm and its pace fit the mood, and it is unlike a plain scale up and down.
`

const gameEffectsWords = `THE SOUNDS: %s

- All twelve: jump, foe (a monster shoots), hit (a shot meets a monster), kill (a monster is gone), hurt (the hero is hit), shield, pick (something taken), world (the next world begins), boss (the boss comes), win, lose, start.
- Each is a list of 2 to 8 [pitch in hertz or a note like "C5", seconds]. The short ones (jump, foe, hit, kill, hurt, shield, pick) last 0.15 s or less in all, except hurt and kill: up to 0.3; the others are little tunes of up to 1.2 s that fit the game.
`

const gameBack = `A program tried your piece in the game. What it found:
%s
Mend that, keep the rest as it is, and send the whole piece again as one code block.`

const gameMendWords = `This is a piece of a pixel art game that a ready frame joins with others. A program tried it in the game and found something wrong with it.

HOW SUCH A PIECE IS MADE:
%s

THE PIECE AS IT IS:
` + "```" + `js
%s
` + "```" + `

WHAT THE PROGRAM FOUND:
%s

Mend exactly that and keep everything else as it is. Send the whole piece again as one code block, and nothing after it.`

// gameLookWords has a model that sees compare two pictures. What's weakest in each comes first, only so that it looks at both:
// a small one had said "the first" 20 times of 28, whichever that was, and was of the same mind both ways round for 4 of 14
// pairs, then for 8 (twice, Dec 29 2026). For the votes on plans it made no difference.
const gameLookWords = `Two pictures of the same thing, made by two people for a pixel art game: %s

%s

The first picture is number 1, the second is number 2. Which one is the better pixel art for this: known at a glance as what it should be, more detail, better shapes and colours, more alive, nothing broken or missing? Say what is weakest in each of them before you choose. Answer with JSON only, in this order: {"weakest in 1": "a few words", "weakest in 2": "a few words", "better": 1 or 2}`

const gamePartsWords = `A program read your plan. What it found:
%s

Mend that and keep the rest. Send one JSON object with only these parts of the plan, each of them whole again: %s.`

// gameSees is what the picture of a piece shows, for whoever compares two of them.
var gameSees = map[string]string{
	"hero":    "Each picture shows the hero three times as he runs, then his other poses, in front of a place of the game; below, the same large, at two moments.",
	"world":   "Each picture shows the place at three moments of the run, below each other.",
	"monster": "Each picture shows the monster in front of a place of the game, its other pictures beside it; below, the same large, at two moments.",
	"boss":    "Each picture shows the boss in front of its place, then what it throws; below, the same large, at two moments.",
	"shop":    "Each picture shows the place, with who sells there at the right.",
}

// ---------- the plan ----------

const gameNamesWords = `Somebody writes this: "%s"

Don't do what it asks for: others do that. Here it's only about names. If the message names an existing game (or film, book, series) as the kind they like, write down the names in it that you know, 24 at most, the best known first: its title, its hero, its other characters and bosses, its weapons, its places. They're needed so that a new game repeats none of them. If it names nothing that exists, the list is empty.%s

Answer with this JSON and nothing else:
{"named": "the existing title or an empty string", "maker": "who made it, or an empty string", "names": ["…", "…"]%s}`

// gameCountWords go with it when the message has numbers a program couldn't read.
const gameCountWords = `

%s may also say how much there is to be of something. Put the numbers it says into "asks for", and 0 for whatever it gives no number for: don't guess. What it says of every world goes into "in each world", and then not into the numbers for all of them.`

const gameCountForm = `, "asks for": {"worlds": 0, "monsters": 0, "weapons": 0, "bosses": 0, "in each world": {"monsters": 0, "weapons": 0, "bosses": 0}}`

// gameUnread goes before the faults when an answer with the mended parts couldn't be read.
const gameUnread = `Your last answer couldn't be read: it has to be one JSON object that begins with { and ends with }, with the parts in it. So this is still open.

`

const gamePlanWords = `Somebody asks for this: "%s"
%s
You are the director. Plan a game of your own that they would love: a pixel art game where the hero runs to the right by himself, jumps and shoots. Several computers then build its pieces at the same time, each from your plan alone. If the sentence names an existing game, that only says what kind they like: yours has a title, a hero, monsters, weapons and places of its own, and repeats none of its names.%s

What there is: %s. The frame of the game is ready: running, jumping, gaps, collisions, hearts, score, menus%s. Give the ideas.

%s

Answer with one JSON object of exactly this form and nothing else:
%s

%s`

const gameMorePlanWords = `%s This is what is in it now:
%s

Now the same person says: "%s"

You are the director. All that is there stays as it is. Plan what is ADDED, so that it goes on from there and belongs to it: the same tone and look, but new things nobody has seen in it yet. Several computers then build the pieces at the same time, each from your plan alone. The frame of the game is ready: running, jumping, a boss at the end of a world, collecting, a shop between two worlds, a map.

What is needed: %s. No name twice, and none that is in the game already.%s

%s

Answer with one JSON object of exactly this form and nothing else:
%s

%s`

// gameWays send the plans of one game in different directions.
var gameWays = []string{
	"Go for a world of ideas nobody expects, but that hangs together.",
	"Go for charm and humor: things one wants to tell a friend about.",
	"Go for mood: strong places, strong light, monsters one remembers.",
	"Go for clear shapes and strong contrasts that look good at a small size.",
}

const gameVoteWords = `Somebody asked for this: "%s"

Two people each planned a game for it.

PLAN 1
%s

PLAN 2
%s

Which of the two would make the better game for whoever asked: more ideas of its own, worlds and monsters that differ more, clearer pictures in one's mind, and more fun? Answer with JSON only: {"why": "one short sentence", "better": 1 or 2}`

const gameMoreVoteWords = `Somebody has a game and asked for this: "%s"

What the game has already:
%s

Two people each planned what is added.

PLAN 1
%s

PLAN 2
%s

Which of the two would make the better game for whoever asked: goes on from what is there, but with more that is new, things that differ more, clearer pictures in one's mind, and more fun? Answer with JSON only: {"why": "one short sentence", "better": 1 or 2}`

const gameWholeAgain = `A program read your plan. What it found:
- %s
Send the whole plan again as one JSON object, a little shorter.`

// gameForms is what each part of a plan looks like in the answer, in their order. A part with two forms has the one for a
// game that's there already behind the other.
var gameForms = []struct{ part, form, more string }{
	{"title", `"title": "the game's name, at most 22 letters"`, ""},
	{"story", `"story": "one line of story, at most 110 letters"`, `"story": "one line on how the story goes on, at most 110 letters"`},
	{"look", `"look": "one sentence on the look and mood that everything shares"`, ""},
	{"hero", `"hero": {"name": "…", "what": "who it is, what he, she or it wears and carries, with colours, in one or two sentences"}`, ""},
	{"worlds", `"worlds": [
  {"name": "at most 22 letters", "what": "the place, its light and time of day, in one or two sentences", "colours": ["#rrggbb", "#rrggbb", "#rrggbb", "#rrggbb", "#rrggbb"], "stands": ["three or four things that stand in it, far and near"], "floats": ["one or two things in its air"], "block": "one small thing on the ground one has to jump over", "music": "its mood and pace in a few words"}
 ]`, ""},
	{"monsters", `"monsters": [
  {"name": "at most 18 letters", "what": "what it looks like: shape, size, colours, what makes it special, in one or two sentences", "moves": "…", "attacks": "…", "worlds": ["the names of the worlds it lives in, one or two"]}
 ]`, ""},
	{"weapons", `"weapons": [
  {"name": "at most 16 letters", "what": "what it looks like and what it shoots, with colours", "shoots": "…"}
 ]`, ""},
	{"pickups", `"pickups": [
  {"name": "at most 16 letters", "what": "what it looks like", "does": "…"}
 ]`, ""},
	{"boss", `"boss": {"name": "at most 20 letters", "what": "what it looks like: shape, colours, what is huge about it", "attacks": ["…", "…"]}`, ""},
	{"bosses", `"bosses": [
  {"name": "at most 20 letters", "world": "the name of its world", "what": "what it looks like: shape, colours, what is special about it", "attacks": ["…", "…"]}
 ]`, ""},
	{"money", `"money": {"name": "what one collects, more than one of it, at most 12 letters", "what": "what a single one looks like: small, round or compact, bright"}`, ""},
	{"shop", `"shop": {"name": "at most 22 letters", "what": "the place where one rests and buys, its light and what stands in it", "keeper": "who sells there: shape, clothes, colours"}`, ""},
	{"wares", `"wares": [
  {"name": "at most 18 letters", "what": "what the thing looks like, with colours", "does": "…", "price": 20}
 ]`, ""},
}

// gameFormOf is the JSON a plan with these parts has.
func gameFormOf(parts []string, more bool) string {
	var out []string
	for _, f := range gameForms {
		if slices.Contains(parts, f.part) {
			form := f.form
			if more && f.more != "" {
				form = f.more
			}
			out = append(out, " "+form)
		}
	}
	return "{\n" + strings.Join(out, ",\n") + "\n}"
}

// ---------- what a director is told ----------

// gamePlanAsk has a new game planned. before is the chat so far, for a message that means something in it.
func gamePlanAsk(goal, before string, banned []string, want gameWant, way string) string {
	there := want.worlds.of("world with a look and a mood of its own", "worlds one after another, each with a look and a mood of its own")
	switch want.bosses {
	case "":
	case gameBossesEach, gameBossesNew:
		there += ", a boss at the end of each"
	case gameBossesSome:
		there += ", " + exactly(want.some).of("boss", "bosses") + ", each at the end of another world and one of them at the end of the last"
	default:
		there += ", a boss at the end of the last one"
	}
	there += ", " + want.monsters.of("monster", "monsters")
	if want.own > 0 {
		there += fmt.Sprintf(" (at least %s for each world)", numberWord(want.own))
	}
	there += ", " + want.weapons.of("weapon", "weapons")
	if want.pickups.most > 0 {
		there += ", " + want.pickups.of("thing to pick up", "things to pick up")
	}
	ready := ""
	if want.shop {
		there += ", something one collects all the way, and a shop between two worlds with " + want.wares.of("thing", "things") + " to buy"
		ready = ", collecting, a shop between two worlds, a map"
	}
	not := ""
	if len(banned) > 0 {
		not = "\nThese names exist already, use none of them: " + strings.Join(banned[:min(40, len(banned))], ", ") + "."
	}
	if before != "" {
		before = "\n" + before + "\n"
	}
	return fmt.Sprintf(gamePlanWords, goal, before, not, there, ready, way, gameFormOf(want.parts(false), false), gameRules(want, nil)+gameLettersRule(goal))
}

// gameMoreAsk has something planned for a game that's there. first is the message it was made for, "" when nobody knows.
func gameMoreAsk(first, goal string, old *gamePlan, banned []string, want gameWant, way string) string {
	begins := "There is a pixel art game, and it is good."
	if first != "" {
		begins = fmt.Sprintf("Somebody asked for a game: \"%s\"\n\nIt was made, and it is good.", first)
	}
	var need []string
	if want.worlds.most > 0 {
		need = append(need, want.worlds.of("new world after the last one", "new worlds after the last one"))
	}
	if want.monsters.most > 0 {
		s := want.monsters.of("new monster", "new monsters")
		if want.own > 0 {
			s += fmt.Sprintf(" (at least %s for each %sworld)", numberWord(want.own), map[bool]string{true: "new "}[want.worlds.most > 0])
		}
		need = append(need, s)
	}
	if want.weapons.most > 0 {
		need = append(need, want.weapons.of("new weapon", "new weapons"))
	}
	if want.pickups.most > 0 {
		need = append(need, want.pickups.of("new thing to pick up", "new things to pick up"))
	}
	var bare []string
	for _, w := range old.bare() {
		bare = append(bare, w.Name)
	}
	mine := "your new world"
	if want.worlds.most > 1 {
		mine = "each of your new worlds"
	}
	those := strings.Join(bare, ", ")
	switch {
	case want.bosses == gameBossesOne:
		need = append(need, "one boss (for one of these worlds: "+those+")")
	case want.bosses == gameBossesLast && want.worlds.most > 1:
		need = append(need, "one boss (for your last new world)")
	case want.bosses == gameBossesLast:
		need = append(need, "one boss (for your new world)")
	case want.bosses == gameBossesSome && want.worlds.most == 0:
		need = append(need, exactly(want.some).of("boss", "bosses")+" (each for another of these worlds: "+those+")")
	case want.bosses == gameBossesSome:
		n := exactly(want.some).of("boss", "bosses")
		if want.some > want.worlds.most && len(bare) > 0 {
			need = append(need, n+" (one for "+mine+", and each other one for another of these worlds: "+those+")")
		} else {
			need = append(need, n+" (each for another of your new worlds, and one of them for the last)")
		}
	case want.bosses == gameBossesEach && want.worlds.most == 0:
		need = append(need, exactly(len(bare)).of("boss", "bosses")+" (exactly one for each of these worlds: "+those+")")
	case want.bosses == gameBossesNew, want.bosses == gameBossesEach && len(bare) == 0:
		need = append(need, want.worlds.of("boss", "bosses")+" (exactly one for "+mine+")")
	case want.bosses == gameBossesEach:
		n := gameSpan{want.worlds.least + len(bare), want.worlds.most + len(bare)}
		need = append(need, n.of("boss", "bosses")+" (exactly one for each of these worlds: "+those+", and one for "+mine+")")
	}
	switch {
	case want.shop:
		need = append(need, "what one collects", "the shop", want.wares.of("thing", "things")+" to buy there")
	case want.wares.most > 0:
		need = append(need, want.wares.of("new thing", "new things")+" to buy in the shop")
	}
	not := ""
	if len(banned) > 0 {
		not = "\nThese names belong to other games, use none of them: " + strings.Join(banned[:min(40, len(banned))], ", ") + "."
	}
	return fmt.Sprintf(gameMorePlanWords, begins, old.inWords(), goal, andList(need), not, way, gameFormOf(want.parts(true), true), gameRules(want, old)+gameLettersRule(first+" "+goal))
}

// gameRules is what the words in a plan may be, and what a program will count.
func gameRules(want gameWant, old *gamePlan) string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if want.worlds.most > 0 {
		differ := "The worlds must differ clearly from each other in these colours."
		if old != nil {
			differ = "They must differ clearly from each other and from the worlds that are there already."
		}
		add(`"colours" of a world: the sky first, then what is far, what is near, the ground, and one bright accent. %s`, differ)
	}
	if want.monsters.most > 0 {
		add("\"moves\" of a monster is one of these words:\n%s", gameListed(gameMoves))
		add("\"attacks\" of a monster is one of these words:\n%s", gameListed(gameAttacks))
	}
	if want.weapons.most > 0 {
		begins := ":"
		if old == nil {
			begins = `; the first weapon is the one the hero begins with, and is "straight":`
		}
		add("\"shoots\" of a weapon is one of these words, each weapon another one%s\n%s", begins, gameListed(shootsFree(old, want.weapons.most)))
	}
	if want.pickups.most > 0 {
		free, heals := gameDoes, `, each another one, and one of them is "heals"`
		if old != nil {
			free = slices.DeleteFunc(slices.Clone(gameDoes), func(w gameWord) bool {
				return slices.ContainsFunc(old.Pickups, func(x *gamePickup) bool { return x.Does == w.word })
			})
			heals = ", each another one"
		}
		add(`"does" of a thing to pick up is one of: %s%s.`, gameQuoted(gameWordsOf(free)), heals)
	}
	if want.bosses != "" {
		attacks := gameQuoted(gameWordsOf(gameBossAttacks))
		switch {
		case want.bosses == gameBossesEach || want.bosses == gameBossesNew || want.bosses == gameBossesSome:
			last, others := "the last world", "the others are smaller, each in the spirit of its world."
			if old != nil && want.worlds.most > 0 {
				last = "your last world"
			}
			add(`"attacks" of a boss are two or three of: %s. The boss of %s is the greatest of all and ends the game; %s`, attacks, last, others)
		case want.bosses == gameBossesLast && old != nil:
			add(`"attacks" of the boss are two or three of: %s. It is the greatest of all and ends the game.`, attacks)
		default:
			add(`"attacks" of the boss are two or three of: %s.`, attacks)
		}
	}
	if want.wares.most > 0 {
		free, among := gameWares, ""
		if want.shop {
			among = `, and "heart", "damage" and "companion" are among them`
		} else if old != nil {
			free = slices.DeleteFunc(slices.Clone(gameWares), func(w gameWord) bool {
				return slices.ContainsFunc(old.Wares, func(x *gameWare) bool { return x.Does == w.word })
			})
		}
		add("\"does\" of a thing to buy is one of these words, each thing another one%s:\n%s", among, gameListed(free))
		add(`"price" is from 10 to 60: what helps more costs more.`)
	}
	if want.monsters.most > 0 {
		n := want.monsters.least
		lives := ""
		switch least := cmp.Or(want.own, perWorld(n, want.worlds.most)); {
		case want.own > 0 && old == nil:
			lives = fmt.Sprintf("Every world has at least %s of its own. ", exactly(want.own).of("monster", "monsters"))
		case want.own > 0 && want.worlds.most == 0:
			lives = fmt.Sprintf("Every world that is there gets at least %s of them. ", numberWord(want.own))
		case old == nil && n >= 3*want.worlds.most:
			lives = "Every world has at least three monsters of its own. "
		case old == nil && want.worlds.most > 1:
			lives = fmt.Sprintf("Not more than %s in all, for all worlds together: every world has at least %s of them, so some live in two worlds. ", want.monsters.of("monster", "monsters"), numberWord(least))
		case old == nil:
			lives = ""
		case want.worlds.most > 0:
			lives = fmt.Sprintf("Every new world has at least %s of the new monsters; a few of them may also visit a world that is there already. ", numberWord(least))
		default:
			lives = "They live in the worlds that are there: each names one or two of them. "
		}
		pairs := "No two monsters with the same pair of moves and attacks"
		if old != nil && len(old.Monsters) > 0 {
			var had []string
			for _, m := range old.Monsters {
				had = append(had, m.Moves+" and "+m.Attacks)
			}
			pairs = "These pairs of moves and attacks are in the game already, so take none of them: " + strings.Join(had, ", ") + ". No pair twice among yours either"
		}
		add(`%s%s, at least %s different "moves" and %s different "attacks" in all, and "drops" only for one that flies, swoops or circles. The monsters' colours have to stand out from their world's.`, lives, pairs, numberWord(kindsAmong(n, 5)), numberWord(kindsAmong(n, 4)))
	}
	return strings.Join(out, "\n")
}

// ---------- a plan in words ----------

// saysWhat is a thing's name and what it is, short enough to stand in a list.
func saysWhat(name, what string, n int) string { return name + ": " + gameCutAt(what, n) }

func gameCutAt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return cut + " …"
}

// inWords is the game that's there, as a director has to know it: names, kinds, a line each, no code.
func (p *gamePlan) inWords() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q. %s\nThe look: %s\n", p.Title, p.tale(), p.Look)
	if p.Hero != nil {
		fmt.Fprintf(&b, "The hero: %s\n", saysWhat(p.Hero.Name, p.Hero.What, 200))
	}
	b.WriteString("The worlds, one after another:\n")
	for _, w := range p.Worlds {
		fmt.Fprintf(&b, "- %s (%s)\n", saysWhat(w.Name, w.What, 170), strings.Join(w.Colours, ", "))
	}
	b.WriteString("The monsters:\n")
	for _, m := range p.Monsters {
		fmt.Fprintf(&b, "- %s (%s, %s)\n", saysWhat(m.Name, m.What, 130), m.Moves, m.Attacks)
	}
	b.WriteString("The weapons:\n")
	for _, w := range p.Weapons {
		fmt.Fprintf(&b, "- %s (%s)\n", saysWhat(w.Name, w.What, 130), w.Shoots)
	}
	if len(p.Pickups) > 0 {
		var l []string
		for _, x := range p.Pickups {
			l = append(l, fmt.Sprintf("%s (%s)", x.Name, x.Does))
		}
		fmt.Fprintf(&b, "To pick up: %s\n", strings.Join(l, ", "))
	}
	for _, x := range p.allBosses() {
		fmt.Fprintf(&b, "The boss at the end of %q: %s\n", p.worldName(x.World), saysWhat(x.Name, x.What, 130))
	}
	if p.Money != nil {
		fmt.Fprintf(&b, "What one collects: %s\n", p.Money.Name)
	}
	if p.Shop != nil {
		fmt.Fprintf(&b, "The shop between two worlds: %s\n", saysWhat(p.Shop.Name, p.Shop.What, 130))
	}
	if len(p.Wares) > 0 {
		var l []string
		for _, x := range p.Wares {
			l = append(l, fmt.Sprintf("%s (%s)", x.Name, x.Does))
		}
		fmt.Fprintf(&b, "To buy there: %s\n", strings.Join(l, ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

// toCompare is what a vote sees of a plan: all of it, or what's new in it.
func (p *gamePlan) toCompare(more bool) string {
	type field struct {
		Name string
		Says any
	}
	var out []field
	list := func(name string, l []string) {
		if len(l) > 0 {
			out = append(out, field{name, l})
		}
	}
	one := func(name, s string) {
		if s != "" {
			out = append(out, field{name, s})
		}
	}
	if !more {
		one("title", p.Title)
	}
	one("story", p.newest())
	if !more {
		one("look", p.Look)
		if p.Hero != nil {
			one("hero", p.Hero.Name+": "+p.Hero.What)
		}
	}
	var worlds, monsters, weapons, pickups, bosses, wares []string
	for _, w := range p.Worlds {
		if w.isNew || !more {
			worlds = append(worlds, fmt.Sprintf("%s: %s (%s; %s)", w.Name, w.What, strings.Join(w.Colours, ", "), w.Stands))
		}
	}
	for _, m := range p.Monsters {
		if m.isNew || !more {
			monsters = append(monsters, fmt.Sprintf("%s: %s (%s, %s)", m.Name, m.What, m.Moves, m.Attacks))
		}
	}
	for _, w := range p.Weapons {
		if w.isNew || !more {
			weapons = append(weapons, fmt.Sprintf("%s: %s (%s)", w.Name, w.What, w.Shoots))
		}
	}
	for _, x := range p.Pickups {
		if x.isNew || !more {
			pickups = append(pickups, fmt.Sprintf("%s (%s)", x.Name, x.Does))
		}
	}
	for _, x := range p.allBosses() {
		if x.isNew || !more {
			bosses = append(bosses, fmt.Sprintf("%s in %s: %s (%s)", x.Name, p.worldName(x.World), x.What, strings.Join(x.Attacks, ", ")))
		}
	}
	for _, x := range p.Wares {
		if x.isNew || !more {
			wares = append(wares, fmt.Sprintf("%s (%s, %d): %s", x.Name, gameMeans(gameWares, x.Does), x.Price, x.What))
		}
	}
	list("worlds", worlds)
	list("monsters", monsters)
	list("weapons", weapons)
	list("pickups", pickups)
	list("bosses", bosses)
	if p.Shop != nil && (p.Shop.isNew || !more) {
		one("collected", p.Money.Name+": "+p.Money.What)
		one("shop", fmt.Sprintf("%s: %s There sells: %s", p.Shop.Name, p.Shop.What, p.Shop.Keeper))
	}
	list("to_buy", wares)
	var b strings.Builder
	b.WriteString("{")
	for i, f := range out {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "\n %q: %s", f.Name, gameJSONText(f.Says, " "))
	}
	b.WriteString("\n}")
	return b.String()
}

// gameJSONText is JSON to be read: a line for each entry, and signs like < as they are.
func gameJSONText(v any, prefix string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent(prefix, " ")
	_ = e.Encode(v)
	return strings.TrimRight(b.String(), "\n")
}

// ---------- a piece ----------

// contract is what a piece of this kind is made of, and what this one is to be.
func (p *gamePlan) contract(key string) string {
	kind, id := gamePieceOf(key)
	if !p.names(key) { // somebody has taken it out of plan.js since
		return ""
	}
	switch kind {
	case "hero":
		return fmt.Sprintf(gameHeroWords, p.Hero.Name, p.Hero.What)
	case "world":
		x := p.world(id)
		var others []string
		for _, o := range p.Worlds {
			if o != x {
				others = append(others, fmt.Sprintf("%s (%s)", o.Name, strings.Join(o.Colours[:min(3, len(o.Colours))], ", ")))
			}
		}
		c := x.colours()
		return fmt.Sprintf(gameWorldWords, x.Name, x.What, c[0], c[1], c[2], c[3], c[4], x.Stands, firstOf(x.Floats, "nothing much"), x.Block, firstOf(strings.Join(others, "; "), "none"))
	case "monster":
		x := p.monster(id)
		var in []string
		for _, w := range x.Worlds {
			if o := p.world(w); o != nil {
				in = append(in, fmt.Sprintf("%s (its colours: %s; %s)", o.Name, strings.Join(o.colours(), ", "), o.behind()))
			}
		}
		moves := gameMeans(gameMoves, x.Moves)
		if x.Moves == "stays" && x.Attacks == "charges" {
			moves += " until it rushes"
		}
		return fmt.Sprintf(gameMonsterWords, x.Name, x.What, strings.Join(in, "; "), x.Moves, moves, x.Attacks, gameMeans(gameAttacks, x.Attacks))
	case "weapon":
		x := p.weapon(id)
		return fmt.Sprintf(gameWeaponWords, x.Name, x.What, x.Shoots, gameMeans(gameShoots, x.Shoots))
	case "pickup":
		x := p.pickup(id)
		return fmt.Sprintf(gamePickupWords, x.Name, x.What, x.Does, gameMeans(gameDoes, x.Does))
	case "boss":
		x := p.bossOf(id)
		size := "full of detail, 62 to 90 points wide and 60 to 88 high"
		if p.greatest(x) {
			size = "huge and full of detail, 90 to 120 points wide and 85 to 115 high"
		}
		var does []gameWord
		for _, w := range gameBossAttacks {
			if slices.Contains(x.Attacks, w.word) {
				does = append(does, w)
			}
		}
		return fmt.Sprintf(gameBossWords, p.worldName(x.World), x.Name, x.What, gameListed(does), size)
	case "ware":
		x := p.ware(id)
		friend := ""
		if x.Does == "companion" {
			friend = gameFriendWords
		}
		return fmt.Sprintf(gameWareWords, x.Name, x.What, gameMeans(gameWares, x.Does), friend)
	case "coin":
		return fmt.Sprintf(gameCoinWords, p.Money.Name, p.Money.What)
	case "shop":
		return fmt.Sprintf(gameShopWords, p.Shop.Name, p.Shop.What, p.Shop.Keeper)
	case "music":
		switch {
		case id == "shop" && p.Shop != nil:
			return fmt.Sprintf(gameMusicWords, fmt.Sprintf("the shop between two worlds, %q: %s", p.Shop.Name, p.Shop.What), "a rest: slow, warm and friendly, 64 signs.")
		case id == "boss" && len(p.allBosses()) > 0:
			all := p.allBosses()
			x := all[len(all)-1]
			return fmt.Sprintf(gameMusicWords, fmt.Sprintf("the boss, %q: %s", x.Name, x.What), "the most urgent of all, 64 or 128 signs.")
		}
		x := p.world(id)
		return fmt.Sprintf(gameMusicWords, fmt.Sprintf("the world %q: %s", x.Name, x.What), firstOf(x.Music, "what fits the place"))
	}
	var places []string
	for _, w := range p.Worlds {
		places = append(places, w.Name)
	}
	return fmt.Sprintf(gameEffectsWords, fmt.Sprintf("the small sounds of the whole game. Its places: %s. Its hero: %s.", strings.Join(places, ", "), p.Hero.Name))
}

// brief is what the maker of a piece is told. try is which of several versions it is: they're to be different.
func (p *gamePlan) brief(key string, try int) string {
	kind, id := gamePieceOf(key)
	shapes := "\n" + gameShapes + "\n"
	if kind == "music" || kind == "effects" {
		shapes = ""
	}
	more := ""
	switch try {
	case 2:
		more = "\nSomebody else makes this piece too, and the better one is taken: make it known at the first glance, with large clear shapes.\n"
	case 3:
		more = "\nTwo others make this piece too, and the best one is taken: make it rich, with more shapes, light and detail than anybody expects.\n"
	}
	return fmt.Sprintf(gameHead, p.Title, p.tale(), p.Look, shapes, gameSample(kind)) + p.contract(key) + more +
		"\nKeep the id in the first line as it is: " + gameCall(kind, id) + " Send only the code."
}

// gameCall is a piece's first line and its last.
func gameCall(kind, id string) string {
	if id == "" {
		return kind + "({ … });"
	}
	return fmt.Sprintf("%s(%q, { … });", kind, id)
}

// titleOf is a piece in the person's words, for its row in the run.
func (p *gamePlan) titleOf(key string) string {
	kind, id := gamePieceOf(key)
	if !p.names(key) {
		return "Something that isn't in the game any more"
	}
	switch kind {
	case "hero":
		return "The hero, " + p.Hero.Name
	case "world":
		return "The world " + p.world(id).Name
	case "monster":
		return "The monster " + p.monster(id).Name
	case "weapon":
		return "The weapon " + p.weapon(id).Name
	case "pickup":
		return "To pick up: " + p.pickup(id).Name
	case "boss":
		return "The boss " + p.bossOf(id).Name
	case "ware":
		return "To buy: " + p.ware(id).Name
	case "coin":
		return "What one collects: " + p.Money.Name
	case "shop":
		return "The shop, " + p.Shop.Name
	case "music":
		if w := p.world(id); w != nil {
			return "The music of " + w.Name
		}
		return "The music of the " + id
	}
	return "The small sounds"
}

// whatOf is what a piece is to show, for a pick from pictures.
func (p *gamePlan) whatOf(key string) string {
	kind, id := gamePieceOf(key)
	if !p.names(key) {
		return ""
	}
	switch kind {
	case "hero":
		return p.Hero.What
	case "world":
		return p.world(id).What
	case "monster":
		return p.monster(id).What
	case "boss":
		return p.bossOf(id).What
	case "shop":
		return p.Shop.What
	}
	return ""
}
