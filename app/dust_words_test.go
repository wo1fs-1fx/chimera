package main

import (
	"slices"
	"strings"
	"testing"
)

// Which requests reach Dust's Head (its words in heads/dust-3d/plugin.json, dustPlace in asset_tools_dust.go).

// switchDustOn has the row, its Head and its place among the Heads there for one test, whatever dustTried says.
func switchDustOn(t *testing.T) {
	was := dustOn
	dustOn = true
	t.Cleanup(func() { dustOn = was })
}

// Requests that name it, in the ways people do.
var dustNamedRequests = []string{"use dust to make a low-poly wooden chair", "use dust to make a red toy tractor", "dust: a lighthouse on a rock",
	"ask dust for a small cabin", "with dust, a garden gate", "make a chair with sand3d", "a sand3d program for a shelf bracket", "have dust make a water tower",
	"make a coffee table with dust 3d", "use the dust head for a mailbox", "make a 3d model of a bench with dust"}

// A stranger's Mac with every row of Chimera's installed.
func strangersMac(t *testing.T, more ...string) (heads []PluginInfo) {
	t.Helper()
	for _, id := range append([]string{"zimage-mac", "hunyuan3d-mac", "trellis-3d", "room-3d", "rig-transfer"}, more...) {
		heads = append(heads, headInRepo(t, id))
	}
	return heads
}

// Asked for by name it comes first, on one computer and in a network, with a picture and without, whatever the stars say.
func TestDustComesFirstWhenItsNamed(t *testing.T) {
	switchDustOn(t)
	heads := append(poolHeads(t), fx2Heads...)
	heads = append(heads, poolHead{Device: "FX3", PluginInfo: headInRepo(t, dustHead)}, poolHead{Device: "FX3", PluginInfo: headInRepo(t, "trellis-3d")})
	h, asker := poolHub(t, heads, true)
	for range 3 {
		h.ratePluginLocked("comfyui-3d", 5)
		h.ratePluginLocked(dustHead, 2)
	}
	mac := strangersMac(t, dustHead)
	for _, q := range dustNamedRequests {
		for _, mime := range []string{"", "image/jpeg"} {
			if cs := h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{}); firstID(cs) != dustHead {
				t.Errorf("%q %s in the network: %s", q, mime, showRanked(cs))
			}
			if cs := pluginCandidatesFrom(mac, q, mime); firstID(cs) != dustHead {
				t.Errorf("%q %s on a Mac: %s", q, mime, showRanked(cs))
			}
		}
	}
	// So does what only a model written as a program can be.
	for _, q := range []string{"make a cad model of a plate with four holes", "make a parametric 3d bookshelf", "an editable 3d model of a table"} {
		if cs := h.pluginCandidatesLocked(asker, q, "", false, pluginScope{}); firstID(cs) != dustHead {
			t.Errorf("%q: %s", q, showRanked(cs))
		}
	}
}

// Words for a 3D model of an object, with no picture: where a Head makes one from words (TRELLIS.2 on another computer), it
// goes on doing that. Where none does, Dust may take them: Hunyuan3D and TRELLIS.2 as Chimera installs them need a picture.
func TestDustTakesWordsWhereNothingElseMakesModelsFromThem(t *testing.T) {
	switchDustOn(t)
	pool := append(poolHeads(t), poolHead{Device: "FX3", PluginInfo: headInRepo(t, "trellis-3d")})
	before, asker0 := poolHub(t, pool, true)
	after, asker := poolHub(t, append(slices.Clone(pool), poolHead{Device: "FX3", PluginInfo: headInRepo(t, dustHead)}), true)
	mac := strangersMac(t, dustHead)
	for _, stars := range []int{0, 5} {
		for range 3 * stars / 5 {
			after.ratePluginLocked(dustHead, stars)
		}
		for _, q := range []string{"make a 3d model of a chair", "make a 3d model of a wooden stool", "a 3d model of a lighthouse on a rock", "make me a low-poly 3d tree",
			"generate a glb of a red toy tractor", "create a 3d mesh of a mug", "model a park bench in 3d", "design a bracket with two screw holes for 3d printing",
			"make a 3d printable phone stand", "make a 3d asset of a treasure chest for my game", "can you make a 3d castle", "3d model of a skid steer",
			"i need a 3d model of a desk lamp, 45 cm tall", "build a 3d windmill", "make a glb of a street lamp", "make a 3d spaceship"} {
			was, is := before.pluginCandidatesLocked(asker0, q, "", false, pluginScope{}), after.pluginCandidatesLocked(asker, q, "", false, pluginScope{})
			if firstID(was) != firstID(is) || firstID(is) != "comfyui-3d" && firstID(is) != "comfyui-image" {
				t.Errorf("%q went to %s, and with Dust rated %d to %s", q, showRanked(was), stars, showRanked(is))
			}
			if cs := pluginCandidatesFrom(mac, q, ""); firstID(cs) != dustHead {
				t.Errorf("%q on a Mac where only Dust makes models from words: %s", q, showRanked(cs))
			}
		}
	}
}

// A picture to be made into a 3D model goes to Hunyuan3D or TRELLIS.2 where they are, and to Dust where they aren't. Having
// Dust changes nothing else: not who draws, rigs, rebuilds a room or makes a game's props.
func TestDustLeavesTheOthersTheirRequests(t *testing.T) {
	switchDustOn(t)
	pool := append(append(poolHeads(t), fx2Heads...), poolHead{Device: "FX3", PluginInfo: headInRepo(t, "trellis-3d")})
	dust := headInRepo(t, dustHead)
	before, asker0 := poolHub(t, pool, true)
	after, asker := poolHub(t, append(slices.Clone(pool), poolHead{Device: "FX3", PluginInfo: dust}), true)
	for range 3 {
		after.ratePluginLocked(dustHead, 5)
	}
	mac, macDust := strangersMac(t), strangersMac(t, dustHead)
	models := []string{"make a 3d model of this chair", "turn this into a 3d model", "turn this into 3d", "3d print this", "make this car a game asset", "make a glb of this", "turn this duck into a 3D model"}
	for _, q := range append(append(slices.Clone(models), roomRequests...), "", "rig this character", "make this knight a playable character", "make this picture move", "make a video of this",
		"add a hat to this dog", "make it look like a watercolour painting", "remove the background", "make it brighter", "what is in this picture", "turn this street into a 3d scene",
		"rebuild this castle in blender", "make a photo of this at night", "add a red car") {
		others := func(cs []PluginCandidate) string {
			return showRanked(slices.DeleteFunc(slices.Clone(cs), func(c PluginCandidate) bool { return c.ID == dustHead }))
		}
		was, is := before.pluginCandidatesLocked(asker0, q, "image/jpeg", false, pluginScope{}), after.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})
		if firstID(was) != firstID(is) || others(was) != others(is) {
			t.Errorf("%q in the network was %s, and with Dust it's %s", q, showRanked(was), showRanked(is))
		}
		wasMac, isMac := pluginCandidatesFrom(mac, q, "image/jpeg"), pluginCandidatesFrom(macDust, q, "image/jpeg")
		if firstID(wasMac) != firstID(isMac) || others(wasMac) != others(isMac) {
			t.Errorf("%q on a Mac was %s, and with Dust it's %s", q, showRanked(wasMac), showRanked(isMac))
		}
	}
	// Each Head that makes 3D models from pictures goes before it on its own too.
	for _, id := range []string{"hunyuan3d-mac", "trellis-3d", "hunyuan3d-win"} {
		for _, q := range models {
			if cs := pluginCandidatesFrom([]PluginInfo{dust, headInRepo(t, id)}, q, "image/jpeg"); firstID(cs) != id {
				t.Errorf("%q with %s: %s", q, id, showRanked(cs))
			}
		}
	}
	alone := []PluginInfo{headInRepo(t, "zimage-mac"), dust}
	for _, q := range models[:4] {
		if cs := pluginCandidatesFrom(alone, q, "image/jpeg"); firstID(cs) != dustHead {
			t.Errorf("%q where nothing else makes 3D models: %s", q, showRanked(cs))
		}
	}
	if meshHead(dust) || texturedHead(dust) {
		t.Error("it counts as a Head that makes a game's props, which want a picture's own look")
	}
}

// Everyday requests hardly ever bring it up: each time one does, a small model is asked whether it's for this Head.
func TestDustStaysOutOfEverydayRequests(t *testing.T) {
	switchDustOn(t)
	alone := []PluginInfo{headInRepo(t, dustHead)}
	var brought []string
	for _, q := range everydayRequests {
		if cs := pluginCandidatesFrom(alone, q, ""); len(cs) > 0 {
			brought = append(brought, q)
		}
	}
	if len(everydayRequests) < 120 || len(brought) > 9 {
		t.Errorf("%d of %d everyday requests bring it up:\n%s", len(brought), len(everydayRequests), strings.Join(brought, "\n"))
	}
	for _, q := range brought { // about dust itself, a shop for furniture, or a mesh of another kind
		if !strings.Contains(q, "dust") && !strings.Contains(q, "furniture") && !strings.Contains(q, "mesh") && !strings.Contains(q, "chair") {
			t.Errorf("%q brings it up", q)
		}
		if dustAskedRe.MatchString(q) {
			t.Errorf("%q counts as asking for it by name", q)
		}
	}
	for _, q := range dustNamedRequests {
		if !dustAskedRe.MatchString(q) {
			t.Errorf("%q doesn't count as asking for it by name", q)
		}
	}
}

var everydayRequests = strings.Split(strings.TrimSpace(`
what's the capital of australia
give me 10 movies to watch i might like
write a poem about autumn leaves
how do i get dust out of my pc fans
what's a good name for a coffee shop
make a playlist for a road trip
plan a 3 day trip to a big city
write an email to my landlord about the broken heater
summarize this article for me
what's the best language model for coding
explain how a hash map works
write a python program that sorts a list of names
build me a landing page for a bakery
make a kanban board for planning my videos
create a snake game
make a platformer game where a fox collects gems
fix this error: undefined is not a function
what are the parts of a cell
how do i change a tire
write a cover letter for a design job
what size table fits a 10 by 12 dining room
arrange the furniture in my living room
list the tools i need to build a deck
how much does a washing machine weigh
why is my washing machine leaking
write a short story about a lighthouse keeper
write a story about a dragon and a castle
what's the weather tomorrow here
convert 45 cm to inches
how tall is the eiffel tower
what is the size of a football field
make a workout plan for beginners
low carb recipes for dinner
write an ad for my furniture shop
write a product description for a wooden chair
give me 10 words that rhyme with chair
translate this into spanish
make a table of the planets and their sizes
create a chart of monthly sales
what does cad stand for
best mesh wifi for a big house
write a sql query that joins two tables
build a rest api in go
make a logo for my company
draw a picture of a cat
paint a watercolour of a mountain lake
generate an image of a red car
make a photo of a wooden chair by a window
a cinematic photo of a lighthouse at night
make a wallpaper with neon lights
generate a dubstep song
make a song about rain
make a short video of waves on a beach
animate a bouncing ball in css
how do i render an animation in blender
how do i add a material in blender
write a blender script that scatters rocks on a plane
write a blender python script to rename objects
what's the difference between eevee and cycles
what gpu do i need for blender
how do i unwrap a mesh in blender
why does my mesh have black spots
make a todo app
make a calculator
make a quiz about the solar system
write a resume for a mechanic
what are the best power tools for a beginner
how do i sharpen a kitchen knife
how do i fix a wobbly chair
what wood is best for a table
how do i clean a leather sofa
help me name my cat
what is a lathe
who invented the steam engine
how does a car engine work
what's a good budget car
is it safe to use a microwave with metal
make me a grocery list
what should i cook tonight
write a birthday card for my mom
make this sentence sound better
proofread my essay
write a speech for a wedding
how do i learn guitar
what's 17 times 23
solve x squared minus 4 equals 0
write unit tests for this function
refactor this code to use classes
explain docker to me
how do i center a div
make a dark theme for my website
write a readme for my project
design a database schema for a library
design a poster for a concert
design a t-shirt
come up with a design for a tattoo
give me ideas for a small kitchen
how do i build a shed
how big is a shipping container
what tools does a plumber use
write a haiku about dust
the history of the dust bowl
why is my house so dusty
what's a good vacuum for pet hair and dust
make a budget spreadsheet
what are good gifts for a 5 year old
toy ideas for toddlers
write a python script that prints a chess board
make a chess game
who won the world series
tell me a joke
what are the best books of 2026
give me a list of dinosaurs
how do plants make oxygen
what plants grow well in shade
how do i repot a plant
identify the parts of a flower
compare a truck and a van
what does a camshaft do
write assembly code for a loop
make a flowchart of the login process
make a timeline of world war 2
help me study for my anatomy exam
make a card game
create a character for my d&d campaign
write a scene between two characters
describe a medieval village
write a prompt for an image of a castle
`), "\n")
