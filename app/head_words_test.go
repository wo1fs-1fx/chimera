package main

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// toolPool is a network with every kind of tool that works from words, most of them twice.
func toolPool(t *testing.T) []poolHead {
	t.Helper()
	switchDustOn(t)
	pool := append(poolHeads(t), poolHead{Device: "Gaming laptop", PluginInfo: headInRepo(t, dustHead)}, poolHead{Device: "Studio", PluginInfo: headInRepo(t, "songs")},
		poolHead{Device: "Studio", PluginInfo: headInRepo(t, "room-3d")}, poolHead{Device: "Studio", PluginInfo: PluginInfo{ID: "surface-maker", Name: "Textures with their maps", Have: true,
			Summary:   "A seamless, tileable texture from words (stone, mud, bark, metal, cloth) with the material maps games and Blender use, a lit preview and a GLB that holds the material.",
			WhenToUse: "Someone asks for a texture, a tileable or seamless surface or a PBR material.", Tags: []string{"texture", "seamless", "tileable", "material", "pbr"},
			TaskKinds: []string{"texture-generation"}, Produces: []string{"image/png", "model/gltf-binary"}}})
	return pool
}

// What happens to a message with Best available, by its words: "" no tool is asked about it, and a model answers; else what
// the tool makes that's asked about first ("image", "model", "video", "audio", "texture").
var headMessages = []struct{ text, to string }{
	// to be built in a program, whatever it is
	{"Build a harbor in blender with sail boats and a crowd on the pier", ""},
	{"i want you to build a harbor in Blender 5.2, with boats", ""},
	{"use blender to build a chair", ""},
	{"blender: a small castle on a hill", ""},
	{"make a donut in blender and render it", ""},
	{"render a sports car in blender", ""},
	{"animate a bouncing ball in Blender", ""},
	{"make a blender scene of a kitchen", ""},
	{"add a chair to my blender scene", ""},
	{"make a low poly hand in unity", ""},
	{"create a dance animation in unity", ""},
	{"model a house in unreal engine 5", ""},
	{"make a solar system in three.js", ""},
	{"write a blender script that scatters rocks on a plane", ""},
	{"Baue einen Hafen in Blender mit Schiffen und Zuschauern", ""},
	{"construis un port dans Blender avec des bateaux et une foule", ""},
	{"construye un puerto en Blender con barcos y gente", ""},
	{"costruisci un porto in Blender con barche e una folla", ""},
	// a whole scene, or several things: not for a tool that makes one
	{"create a 3D scene of a village with houses, trees and people", ""},
	{"a 3d living room with a sofa, a lamp and a fireplace", ""},
	{"a 3d harbor with sail boats and a crowd", ""},
	{"a 3d model of a castle with knights and a dragon", ""},
	{"make a 3d city", ""},
	{"baue mir eine 3D-Stadt", ""},
	{"a 3d model of my kitchen", ""},
	{"mach mir eine 3D-Szene von einem Dorf mit Häusern und Bäumen", ""},
	{"crea una escena 3D de un pueblo con casas y árboles", ""},
	// everyday messages with a word a tool likes
	{"how do I model a budget", ""},
	{"model a budget for a family of four", ""},
	{"build me a plan for the garden", ""},
	{"a drawing of how a heat pump works", ""},
	{"make a picture that shows how a lock works", ""},
	{"what does the cover of the second album look like", ""},
	{"the early records of that band: which songs, which years, and what was painted on the sleeves", ""},
	{"explain how image generation works", ""},
	{"which 3d model format should i use for my game", ""},
	{"the best 3d printer under 500 dollars", ""},
	{"what style of painting is this", ""},
	{"old lighthouse on a cliff, which looks out on the sea, oil painting", "image"}, // told, and not asked
	{"what's the best model for coding", ""},
	{"compare these two models", ""},
	{"write lyrics for a sad song", ""},
	{"write a photo caption for my cat", ""},
	{"write a prompt for an image of a castle", ""},
	{"write a scene between two characters", ""},
	{"give me ideas for a painting", ""},
	{"make me a workout plan with pictures", ""},
	{"make a web page with a picture gallery", ""},
	{"make a 3d game with cars and a track", ""},
	{"make a website for my 3d printing business", ""},
	{"make a table of the planets and their sizes", ""},
	{"find a picture of a lion", ""},
	{"wie funktioniert eine Wärmepumpe im Bild erklärt", ""},
	{"Baue mir ein 3D-Spiel mit Autos", ""},
	{"make a 3d graph of x squared plus y squared", ""},
	{"draw a flowchart of the login process", ""},
	{"name 5 animals with a mesh of fur", ""},
	{"draw up a contract", ""}, // drawn up, it's written
	{"can you draw up a rental agreement between two friends", ""},
	{"draw up a list of things to pack", ""},
	{"please draw up a will for my family", ""},
	{"sketch out a plan", ""},
	{"sketch out a story about a fox", ""},
	{"sketch out a survey for the neighbors", ""},
	{"draw up my last will and testament", ""},
	{"draw up an NDA for my contractor", ""},
	{"draw up a power of attorney", ""},
	{"draw up a receipt for 200 dollars", ""},
	{"draw up a questionnaire about lunch", ""},
	{"draw up a job ad for a baker", ""},
	{"draw up an agenda for the meeting on Monday", ""},
	{"make a web page with coloring pages for kids", ""},
	{"make a coloring page where my kid can click to fill in the colors", ""}, // to be colored on a screen, or here already: a model writes that
	{"make a coloring page with buttons for the colors and a clear button", ""},
	{"build me a coloring page my daughter can color in the browser", ""},
	{"code a coloring page for kids with 5 pictures", ""},
	{"the coloring page is blank, fix it", ""},
	{"make an interactive coloring page", ""},
	{"make a simple coloring page for the iPad", ""},
	{"a coloring page where you pick a color and fill the shapes", ""},
	{"mach mir ein interaktives Ausmalbild mit einem Drachen", ""},
	{"make a coloring page with a brush and an eraser", ""},
	{"build a coloring page with 12 colors and a paint bucket", ""},
	{"make a coloring page I can color with my mouse", ""},
	{"make a coloring page where my son can choose the colors", ""},
	{"a coloring page where kids tap a shape to fill it", ""},
	{"make a coloring page she can color on her tablet", ""},
	{"make a coloring page with a dragon and buttons to change the color", ""},
	{"make the coloring page bigger", ""},
	{"fix the coloring page", ""},
	// one object, also one that's to be used in a program afterwards
	{"a 3D model of a chair", "model"},
	{"a low-poly tractor as a GLB for Blender", "model"},
	{"a chair I can print", "model"},
	{"a chair to use in my blender scene, as a glb", "model"},
	{"a low-poly tractor with a front loader that I can open in Blender, as a GLB", "model"},
	{"make a 3d model of a lighthouse on a rock", "model"},
	{"make a 3d model of a carousel with horses and lights", "model"},
	{"a 3d model of a table with four chairs", "model"},
	{"a 3D model of a chair for my living room", "model"},
	{"make a glb of a street lamp", "model"},
	{"a 3d model of a kitchen chair", "model"},
	{"a 3d model of the lamp in the middle of the room", "model"},
	{"make a parametric 3d bookshelf", "model"},
	{"a fence post in 3d", "model"},
	{"name tag in 3d for my dog", "model"},
	{"a 3d letter A with flowers on it", "model"},
	{"use dust to make a chair in blender", "model"}, // it's named
	{"ein 3D-Modell von einem Stuhl, das ich in Blender öffnen kann", "model"},
	{"un modèle 3D d'une chaise à ouvrir dans Blender", "model"},
	{"un modelo 3D de una silla para imprimir", "model"},
	{"un modello 3D di una sedia da aprire in Blender", "model"},
	// pictures, also with a word a 3D tool likes, or a blender one cooks with
	{"make a picture of a red fox in the snow", "image"},
	{"draw me a cat", "image"},
	{"draw a 3d castle", "image"},
	{"draw a fence post in the rain", "image"},
	{"a 3d render of a perfume bottle", "image"},
	{"make a picture of a 3d printer", "image"},
	{"generate an image of a harbor with sail boats and a crowd", "image"},
	{"a picture of fruit in a blender", "image"},
	{"a photo of a castle, rendered in unreal engine 5", "image"},
	{"a picture of a castle in minecraft style", "image"},
	{"What does a heat pump look like? Draw me one.", "image"},
	{"how about a picture of a cat in a hat", "image"},
	{"Erstelle ein Bild von einem Fuchs im Schnee", "image"},
	{"draw up a cute dragon", "image"},
	{"sketch out a castle for me", "image"},
	{"draw up a power plant", "image"},
	{"sketch out an ad with a surfer on a wave", "image"}, // to be looked at
	{"sketch out a settlement by a river", "image"},
	{"sketch out an order of knights around a table", "image"},
	{"sketch out some papers flying in the wind", "image"},
	{"a coloring page of a unicorn", "image"},
	{"make a colouring sheet with a cat for my son", "image"},
	{"mach mir ein Ausmalbild mit einem Einhorn", "image"},
	{"une page de coloriage avec un dragon", "image"},
	{"a coloring page with big shapes to fill in, that I can print", "image"},
	{"make a coloring page of a frog on a lily pad", "image"}, // what's on it says nothing of a screen
	{"a coloring page of a snowman with three buttons and a scarf", "image"},
	{"a coloring page of a phone", "image"},
	{"a coloring page of a football player scoring a touchdown", "image"},
	{"make a coloring page of a teddy bear with buttons for eyes", "image"},
	{"make a coloring page of a jacket with big buttons to color", "image"},
	{"a coloring page of a cat on a computer with a mouse", "image"},
	{"a coloring page of a painter with a brush and a paint bucket", "image"},
	{"make a simple coloring page of a butterfly, so my daughter can pick the colors herself", "image"}, // on paper
	{"make a coloring page of a dragon, I'll print it on my computer", "image"},
	{"Create this coloring page: a fox in a scarf under a big leaf", "image"},
	{"a picture of my daughter with Maya at the beach", "image"}, // somebody, and not the program
	{"paint Leo with Maya in the garden", "image"},
	{"a picture of two hands in unity", "image"}, // together, and not in the program
	{"draw people standing in unity", "image"},
	// the other tools
	{"make a song about rain", "audio"},
	{"write a song about my dog", "audio"},
	{"compose a soundtrack for my game", "audio"},
	{"techno song. When the beat drops it gets loud, what a night", "audio"},
	{"write a birthday song for my niece, her name is Ada", "audio"},
	{"write a song with lyrics about the sea", "audio"},
	{"write the lyrics for a song about rain", ""},
	{"write me a title for my song", ""},
	// asked politely, which sounds like a question
	{"can we make a picture of my dog as an astronaut", "image"},
	{"can I please get a picture of a dragon", "image"},
	{"is it possible to make a 3D model of a chair", "model"},
	{"could we make a song about rain", "audio"},
	{"What does a quokka look like? Can you draw me one?", "image"},
	{"what does a quokka look like, can you please draw me one?", "image"},
	{"can we talk about how a 3D printer works", ""},
	{"is it possible to build a harbor in Blender", ""},
	{"make a low poly tree", "model"},
	{"make a short video of waves on a beach", "video"},
	{"a seamless mossy stone texture", "texture"},
	{"make a texture of rusty metal for blender", "texture"},
}

func kindOfHead(p PluginCandidate) string {
	if p.ID == "surface-maker" {
		return "texture"
	}
	kind, _, _ := strings.Cut(mainProduct(p), "/")
	return kind
}

// Dec 30 2026: a whole scene that was to be built in Blender went to a tool that makes one object. By its
// words alone a program says which messages no such tool is asked about, and keeps out none that is for one.
func TestAToolTakesOnlyWhatsItsOwn(t *testing.T) {
	h, asker := poolHub(t, toolPool(t), true)
	brought := 0
	for _, c := range headMessages {
		m := readHeadAsk(c.text)
		cands := h.pluginCandidatesLocked(asker, c.text, "", false, pluginScope{})
		left := m.left(cands, false)
		if len(cands) > 0 && c.to == "" {
			brought++
		}
		switch {
		case c.to == "" && len(left) > 0:
			t.Errorf("%q is asked about with %s (%+v)", c.text, showRanked(left), m)
		case c.to != "" && (len(left) == 0 || kindOfHead(left[0]) != c.to):
			t.Errorf("%q isn't asked about with a tool for %s first: %s (%+v)", c.text, c.to, showRanked(left), m)
		}
	}
	if len(headMessages) < 80 || brought < 30 {
		t.Errorf("%d messages, of which %d that aren't for a tool would bring one up", len(headMessages), brought)
	}
}

// Maya is a name, too, and "in unity" is together: what's asked for then isn't to be made in a program, and Work in … isn't
// offered for it. Where something is built, they're the programs.
func TestAProgramsNameMayMeanSomethingElse(t *testing.T) {
	for text, want := range map[string]string{
		"two hands in unity": "", "a poster with hands joined in unity": "", "a mural of people of all ages standing together in unity": "", "a picture of my daughter with Maya at the beach": "", "my dog with Maya on the beach, as a photo": "", "render a picture of my daughter with Maya": "",
		"make a car in unity": "Unity", "build a house in Unity 6": "Unity", "a 3d car in unity": "Unity", "a game in unity where two hands catch apples": "Unity", "make a character controller in unity": "Unity", "two robots in unity": "Unity", "make an animation in unity": "Unity",
		"make a moving platform in unity": "Unity", "make my character move in unity": "Unity", "make people walk around in unity": "Unity", "set up a scene with people in unity": "Unity", "make a low poly hand in unity": "Unity", "add hand tracking in unity": "Unity",
		"make a working elevator in unity": "Unity", "create a dance animation in unity": "Unity", "make two hands clap in unity": "Unity", "I need a moving platform in unity": "Unity",
		"make a poster with hands joined in unity": "", "design a logo of two hands in unity": "", "people of all colors standing in unity": "",
		"build a castle with Maya": "Maya", "make a 3d model of a chair with maya": "Maya", "make a chair in maya": "Maya", "animate a ball with Maya": "Maya", "use maya to build a chair": "Maya", "baue eine Burg mit Maya": "Maya",
	} {
		if got := readHeadAsk(text).program; got != want {
			t.Errorf("%q: %q, not %q", text, got, want)
		}
	}
}

// The same through the chat's own way in, with a small model that says yes to everything: it isn't even asked about them.
func TestNoYesBringsASceneToAToolForOneObject(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 2)
	o.gate = func(string) (bool, bool) { return true, true }
	for _, q := range []string{"Build a harbor in blender with sail boats and a crowd on the pier", "make a 3d scene of a village with houses and trees", "which 3d mesh is best for a game asset",
		"make a 3d game with cars", "make a mesh gate in Unreal"} {
		if c := a.headForText(t.Context(), q, pluginScope{}); c != nil {
			t.Errorf("%q went to %s", q, c.Name)
		}
	}
	if got := o.askedAbout(); len(got) > 0 {
		t.Errorf("a model was asked about %v", got)
	}
	for _, q := range []string{"a 3D model of a chair", "a low-poly tractor as a 3d asset for Blender", "a 3d chair I can print"} {
		if c := a.headForText(t.Context(), q, pluginScope{}); c == nil || c.ID != "a-mesh" {
			t.Errorf("%q went to %+v", q, c)
		}
	}
	// With a picture too: a chair of it is that tool's, and building it in Blender isn't.
	if c := a.headForPicture(t.Context(), "make a 3d model of this chair", "image/png", pluginScope{}); c == nil {
		t.Error("a chair in a picture went to no tool")
	}
	if c := a.headForPicture(t.Context(), "make a 3d model of the statue on the left side of the street", "image/png", pluginScope{}); c == nil {
		t.Error("a statue that stands in a street went to no tool")
	}
	for _, q := range []string{"rebuild this 3d chair in blender", "make a 3d scene of this street", "rebuild this office in 3d", "turn my bedroom into a 3d model"} {
		if c := a.headForPicture(t.Context(), q, "image/png", pluginScope{}); c != nil {
			t.Errorf("%q with a picture went to %s", q, c.Name)
		}
	}
	// And after a picture that a tool made.
	if c := a.headForEdit(t.Context(), "now build a 3d model of that in blender", "image/png", pluginScope{}, true); c != nil {
		t.Errorf("after a picture it went to %s", c.Name)
	}
	if c := a.headForEdit(t.Context(), "turn it into a 3d model", "image/png", pluginScope{}, true); c == nil || c.use != "3d" {
		t.Errorf("after a picture: %+v", c)
	}
}

// And the same for a tool on another computer, as it was that evening: with no model to ask, a scene that fits its words well
// stays with a model, and a castle goes there.
func TestAToolOnAnotherComputerTakesOnlyWhatsItsOwn(t *testing.T) {
	switchDustOn(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, _ := pictureApp(t, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) {
		c.DeviceID, c.HubAddress, c.Token, c.DeviceName, c.Owner = "a", hubSrv.URL, "tok-a", "Studio", "Sam"
	})
	dust := headInRepo(t, dustHead)
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "Gaming laptop", Owner: "Sam", Token: "tok-w", online: true, lastSeen: time.Now().Add(time.Minute), lending: true, lendPlugins: true, ollamaOK: true,
		profile: DeviceProfile{Plugins: []PluginInfo{dust}, Tools: []ToolInfo{{ID: "plugin:" + dustHead, Have: true}}}}
	hub.tokens["tok-a"] = "a"
	hub.mu.Unlock()
	me.node.heartbeat()
	for q, want := range map[string]string{"make a 3d castle": dustHead, "a low-poly tractor as a GLB for Blender": dustHead, "a 3d tractor and a lighthouse in Blender, as a low-poly GLB": "", "a low-poly 3D scene of furniture, chairs and lamps in a room": ""} {
		id := ""
		if c := me.headForText(t.Context(), q, pluginScope{}); c != nil {
			id = c.ID
		}
		if id != want {
			t.Errorf("%q went to %q, not %q", q, id, want)
		}
	}
}

// A tool somebody made for words, and one whose name is the program's, are left to the small model as before.
func TestSomebodysOwnToolsAreLeftAlone(t *testing.T) {
	m := readHeadAsk("what's the temperature in the greenhouse")
	if why := m.notFor(PluginCandidate{ID: "greenhouse", Name: "Greenhouse", Produces: []string{"text/plain"}}, false); why != "" {
		t.Errorf("a tool that answers questions isn't asked: %s", why)
	}
	m = readHeadAsk("render a turntable of a mug in blender")
	if why := m.notFor(PluginCandidate{ID: "turntable", Name: "Blender turntables", Produces: []string{"video/mp4"}}, false); why != "" {
		t.Errorf("a tool that works in Blender isn't asked: %s", why)
	}
	if why := m.notFor(PluginCandidate{ID: "clips", Name: "Clips", Produces: []string{"video/mp4"}}, false); why != "it's to be made in Blender" {
		t.Errorf("a tool that makes videos: %q", why)
	}
}

// Without a model to ask, a message that names what's to be made goes to the tool that makes it, and no other by a word that
// happens to stand in its description ("red" in "textured").
func TestWithNobodyToAskThePlainWordsDecide(t *testing.T) {
	h, asker := poolHub(t, toolPool(t), true)
	for q, want := range map[string]string{"make a picture of a red fox in the snow": "image", "draw me a cat": "image", "a 3D model of a chair": "model", "make a song about rain": "audio", "make a glb of a street lamp": "model",
		"make a video of the sea": "video", "Crea un modello 3D di una sedia": "model"} {
		m := readHeadAsk(q)
		left := m.left(h.pluginCandidatesLocked(asker, q, "", false, pluginScope{}), false)
		if len(left) == 0 || !m.names(left[0]) || kindOfHead(left[0]) != want {
			t.Errorf("%q: %s", q, showRanked(left))
		}
	}
	for _, q := range []string{"show me pictures of the old harbor", "a chair I can print", "make a treasure chest for my game"} {
		m := readHeadAsk(q)
		if left := m.left(h.pluginCandidatesLocked(asker, q, "", false, pluginScope{}), false); len(left) > 0 && m.names(left[0]) {
			t.Errorf("%q goes to %s without a question", q, left[0].Name)
		}
	}
}

// All of the network's own requests for one kind of thing keep reaching a tool for it.
func TestRequestsForAToolStillReachOne(t *testing.T) {
	h, asker := poolHub(t, toolPool(t), true)
	for want, qs := range map[string][]string{
		"audio": {"make me a lofi hip hop beat to study to", "a jingle for my bakery", "generate a dubstep song", "sing me a lullaby", "make an instrumental piano track", "I need background music for a video",
			"make a birthday song for Alex", "a sad piano ballad in A minor", "techno, 130 bpm", "theme tune for my podcast"},
		"image": {"draw a red car", "generate an image of a piano", "a picture of a singer on stage", "make a picture of a band playing a song", "draw me a watercolour of a fox", "a painting of a castle at night", "make a wallpaper with neon lights",
			"a cinematic photo of a lighthouse at night", "could you please draw me a picture of our dog", "do a painting of a lighthouse"},
		"model": {"make a 3d model of a wooden stool", "make me a low-poly 3d tree", "generate a glb of a red toy tractor", "create a 3d mesh of a mug", "design a bracket with two screw holes for 3d printing", "make a 3d printable phone stand",
			"make a 3d asset of a treasure chest for my game", "can you make a 3d castle", "3d model of a skid steer", "build a 3d windmill", "make a 3d spaceship", "make a game asset of a red car"},
	} {
		for _, q := range append(slices.Clone(qs), map[string][]string{"model": dustNamedRequests}[want]...) {
			left := readHeadAsk(q).left(h.pluginCandidatesLocked(asker, q, "", false, pluginScope{}), false)
			if !slices.ContainsFunc(left[:min(len(left), headGateHeads)], func(p PluginCandidate) bool { return kindOfHead(p) == want }) {
				t.Errorf("%q isn't asked about with a tool for %s: %s", q, want, showRanked(left))
			}
		}
	}
}
