package main

// What a message's words say by themselves of whether a tool that makes pictures, 3D models, videos or music should take it.
// With Model on Best available every message goes past those Heads first (headFor, plugin_chat.go). They were ranked by the words
// they share with it, and then a small model said yes or no. On Dec 30 2026 it said yes for a whole scene that was to be
// built in Blender, and a tool that makes one object made one object of it. By the words alone, which
// decide when no model answers, "a picture of a red fox" went to a 3D tool, since "red" stands in "textured".
//
// So a program decides first what can be told for sure: what's to be built in a program ("in Blender"), a whole scene, a
// question, a page or a plan, and a 3D model that nobody asked for. All of it only ever takes a Head away: a yes still takes
// the small model, or words that are plain. A Head that was asked for by its name stays, and so does one that gives back words,
// which a person may have made for just such a question.
//
// It reads the five languages the pixel games read (hydra_game_asks.go), and knows the most words in English, as the Heads'
// own words are.

import (
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// headAsk is what a message's words say of it.
type headAsk struct {
	text    string
	program string // it's to be made in this one: "Blender"
	scene   bool   // it wants a whole place, or several things that stand by themselves
	words   bool   // a model writes what it wants: an answer, a story, a page, a plan
	solid   int    // it asks for something in 3D: 0 no, 1 perhaps, 2 with a word for it
	kind    string // what it asks for by its name, as the first half of a file's type: "image", "model", "video", "audio"
	made    bool   // and it's to be made: "draw …", "a picture of …", and not "the best picture of the year"
}

// readHeadAsk reads a message.
func readHeadAsk(text string) headAsk {
	w := headWords(text)
	first := firstAsked(w)
	return headAsk{text: text, program: programIn(w), scene: sceneIn(w, first.thing), solid: solidIn(w), kind: first.kind(), made: first.made,
		words: wantsTelling(text) || !first.made && first.kind() == "" && asksWithin.MatchString(askText(text)) || first.written(solidIn(w) == 2) || first.explained()}
}

// left are the Heads the message may be a job for. withPicture: it came with one, and what the words say of that is the small
// model's to judge, but for what a Head that makes one object can't do.
func (m headAsk) left(cands []PluginCandidate, withPicture bool) []PluginCandidate {
	var not []string
	out := slices.DeleteFunc(slices.Clone(cands), func(p PluginCandidate) bool {
		why := m.notFor(p, withPicture)
		if why != "" {
			not = append(not, p.Name+" ("+why+")")
		}
		return why != ""
	})
	if len(not) > 0 { // (never the message's words: they're the person's)
		log.Printf("heads: not asked about a message, by its words: %s", strings.Join(not, ", "))
	}
	return out
}

// notFor is why the message isn't a job for a Head, "" when that isn't sure.
func (m headAsk) notFor(p PluginCandidate, withPicture bool) string {
	one := makesOneModel(p)
	if strings.TrimSpace(m.text) == "" || !makesMedia(p) || namesHead(m.text, p) {
		return ""
	}
	switch {
	case m.program != "" && (one || !withPicture) && !strings.Contains(strings.ToLower(p.Name+" "+p.ID), strings.ToLower(m.program)): // (somebody's own Head may work in it)
		return "it's to be made in " + m.program
	case m.scene && one:
		return "it's a whole scene"
	case withPicture:
		return ""
	case m.words:
		return "a model writes that"
	case one && m.solid == 0:
		return "it doesn't ask for a 3D model"
	case drawsSVG(p) && !vectorRe.MatchString(m.text):
		return "it doesn't ask for an SVG"
	case m.kind != "" && !strings.HasPrefix(mainProduct(p), m.kind+"/"):
		return "it asks for something else"
	}
	return ""
}

// names says whether the message names what's to be made, and that's what a Head makes: "draw me a cat". Where no model could
// be asked, that's enough.
func (m headAsk) names(p PluginCandidate) bool {
	return m.kind != "" && m.made && strings.HasPrefix(mainProduct(p), m.kind+"/")
}

// headWordsSure is how well a Head's words have to fit any other message there.
const headWordsSure = 0.75

// ---------- the Heads ----------

// mainProduct is the type of file a Head makes, where it says several: the first.
func mainProduct(p PluginCandidate) string {
	if len(p.Produces) == 0 {
		return ""
	}
	return p.Produces[0]
}

// makesMedia says whether a Head makes pictures, 3D models, videos or sounds, and not words.
func makesMedia(p PluginCandidate) bool {
	kind, _, _ := strings.Cut(mainProduct(p), "/")
	return kind == "image" || kind == "model" || kind == "video" || kind == "audio"
}

// vectorRe are the words for what a Head that draws SVGs is for.
var vectorRe = regexp.MustCompile(`(?i)\b(?:svgs?|vector\w*|vecteur\w*|vettorial\w*|vektor\w*|logos?|icons?|stickers?|badges?|decals?)\b`)

var wholeSceneRe = regexp.MustCompile(`(?i)\b(?:scenes?|rooms?|environments?|worlds?|levels?)\b`)

// makesOneModel says whether a Head makes a 3D model of one thing: not one that builds a whole scene, as the one from a photo
// does, nor one whose model only comes along with its pictures (a texture's, a rig's).
func makesOneModel(p PluginCandidate) bool {
	return shapesOneThing(p) || strings.HasPrefix(mainProduct(p), "model/") && !wholeSceneRe.MatchString(p.Name)
}

// The makers' names that Heads are called by. (Dust's own way of being named is dustAskedRe: it's an everyday word too.)
var makerNames = regexp.MustCompile(`(?i)\b(?:trellis|hunyuan|z-?image|comfy ?ui|flux|ace-?step|omni-?svg|unlimited-?svg|ltx|pixal ?3d|chimera ?3d)`)

// namesHead says whether a message names a Head itself: "use TRELLIS for a chair".
func namesHead(text string, p PluginCandidate) bool {
	if p.ID == dustHead {
		return dustAskedRe.MatchString(text)
	}
	low, plain := strings.ToLower(text), func(s string) string { return strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(s)) }
	if name := strings.ToLower(strings.TrimSpace(p.Name)); len(name) > 3 && strings.Contains(low, name) {
		return true
	}
	return slices.ContainsFunc(makerNames.FindAllString(text, 5), func(s string) bool { return strings.Contains(plain(p.ID+" "+p.Name), plain(s)) })
}

// ---------- words ----------

// coloringPages is what a page to color in is called.
const coloringPages = `(?:colou?ring[ -](?:book[ -])?(?:page|sheet)s?|page (?:de coloriage|à colorier)|coloriages?|página (?:para|de) colorear|pagina da colorare|ausmal(?:bild(?:er)?|seiten?)|malvorlagen?)`

var (
	headWordRe = regexp.MustCompile(`[\pL\pN]+(?:['.+#&-]+[\pL\pN]+)*|[^\s\pL\pN]`)
	elisionRe  = regexp.MustCompile(`(^|[^\pL])(d|l|un|qu|nell|dell|all|dall|sull)'(\pL)`)
	lowPolyRe  = regexp.MustCompile(`(?i)\b(low) (poly)\b`)
	// coloringRe is a page to color in: a picture, and nothing that somebody writes. coloredThere is one that's to be colored on a screen, by what's
	// done there, what it has and what it's for, or one that's here already: a model writes those. "A teddy bear with buttons for eyes" and "a cat on
	// a computer" only say what's on the picture, and "so she can pick the colors herself, I'll print it on my computer" is for paper.
	coloringRe   = regexp.MustCompile(`(?i)\b` + coloringPages + `\b`)
	coloredThere = gameWords(`(?:an)?(?:cli(?:ck|qu|c)|klick)\pL*|(?:can|could|by|where(?: \pL+){0,4}) (?:tap|touch)\pL*|where(?: \pL+){1,4} (?:pick|choose|select)s? (?:\pL+ )?colou?rs?|colou?r(?:ed)?(?: it)? online`,
		`(?:colou?r|fill)s?(?: \pL+){0,2} with (?:an?|the|my|his|her|their|your) (?:mouse|finger|stylus)|intera[ck]ti\pL*|interattiv\pL*|online colou?ring|undo|colou?r (?:palette|picker)|`+coloringPages+` with [^,.:;]*\b(?:eraser|paint bucket)s?`,
		`buttons? (?:for (?:\pL+ )?colou?rs?|(?:to|that) (?:pick|choose|select|change|fill|clear|undo|save|print|reset))|(?:page|sheet|clear|reset|save|print|colou?r)s?(?: with(?: \pL+)?)? buttons?`,
		`browser|html5?|javascript|web ?(?:page|site|app)s?|apps?`,
		`(?:for|(?:colou?r\pL*|fill|do|use|play|works?|runs?)(?: \pL+){0,2} (?:on|in)|für|auf|pour|sur|para|en|per|sul?) (?:(?:an?|the|my|our|his|her|their|dem|das|ein|une?|la|el|il) )?(?:ipads?|tablet\pL*|phones?|computers?|laptops?|screens?|bildschirm)`,
		`(?:code|program) (?:me |us )?(?:an?|some) (?:[\pL-]+ )?`+coloringPages, `(?:the|this|that|my|die|das|dieses?|meine?|la|cette|ma|esta|mi|questa) `+coloringPages+`(?:$|[.,!?;)]| \pL+)`) // (not "make this coloring page: a fox")
	solidOfRe = regexp.MustCompile(`\b(3-?d)-(\pL)`) // "3D-Modell"
)

// coloringAs has a page to color in called what it is: as, where that's one for paper, and a web page else.
func coloringAs(text, as string) string {
	if !coloringRe.MatchString(text) {
		return text
	}
	if coloredThere.MatchString(text) {
		as = "webpage"
	}
	return coloringRe.ReplaceAllString(text, as)
}

// headWords are a message's words and marks in small letters, without its code and what it quotes.
func headWords(text string) []string {
	text = lowPolyRe.ReplaceAllString(text, "$1-$2") // "low poly", as many write it
	text = coloringAs(text, "coloring-page")
	return headWordRe.FindAllString(solidOfRe.ReplaceAllString(elisionRe.ReplaceAllString(notQuoted(askText(text)), "$1$2 $3"), "$1 $2"), -1)
}

func headSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(s) {
		set[w] = true
	}
	return set
}

var (
	// theWords stand before a thing, and howManyWords say how many of it.
	theWords = headSet(`a an the my our your this that these those another some any every each one its his her their whole entire
		ein eine einen einem einer eines der die das den dem mein meine meinen meinem meines meiner dieser diese dieses unser unsere
		un une le la les l des mon ma mes ce cet cette ces notre
		una uno el los las unos unas mi mis este esta estos estas nuestro nuestra
		il lo gli i mio mia miei questo questa`)
	howManyWords = headSet(`two three four five six seven eight nine ten zwei drei vier fünf sechs deux trois quatre cinq dos tres cuatro cinco due tre quattro cinque`)
	// aroundWords say where something is or what it's for: what follows isn't what's asked for.
	aroundWords = headSet(`for in on at near beside between among by from through inside outside behind under against around along across within above over with without and or next like
		für im am auf neben bei aus vor hinter unter mit ohne und oder fürs vom beim
		pour dans sur près chez devant derrière sous avec sans et ou au aux depuis
		para en sobre cerca junto con sin y o al desde
		per nel nella sul sulla vicino con senza e da dal dalla`)
	// smallWords are all the others that end what a thing is called: "a street with cars", and not "a street lamp".
	smallWords = headSet(`of to into onto as is are was were be been that which who whose where when while if so but than then i you we they he she it me us please can could should would will may might must
		has have had do does did not made full using via about during per showing containing including surrounded filled complete plus
		von zu zum zur ist sind wie als dass wo wenn aber ich du wir sie er es mir bitte kann soll voller voll davon machen malen zeichnen bauen erstellen erzeugen generieren schreiben
		de d du à qui que est sont comme je tu nous il elle moi rempli pleine plein
		del della dei degli di che è sono come quando lleno llena pieno piena es son
		3d 3-d`)
)

// endsName says whether the word at i is the last of what a thing is called.
func endsName(w []string, i int) bool {
	if i+1 >= len(w) {
		return true
	}
	next := w[i+1]
	r := []rune(next)
	return !unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0]) || smallWords[next] || aroundWords[next] || theWords[next] || len(next) > 5 && strings.HasSuffix(next, "ing")
}

// wantedAt says whether what the word at i ends is what's asked for or a part of it, and not where it stands or what it's for:
// "a 3D model of a kitchen", but not "a chair for my kitchen".
func wantedAt(w []string, i int) bool {
	i--
	for n := 0; i >= 0 && n < 5 && !smallWords[w[i]] && !aroundWords[w[i]] && !theWords[w[i]]; n++ {
		i--
	}
	for i >= 0 && (theWords[w[i]] && !aroundWords[w[i]] || howManyWords[w[i]] || w[i] == "3d") {
		i--
	}
	return i < 0 || !aroundWords[w[i]]
}

// ---------- in a program ----------

// builtIn are the programs things are built in, and what people write them with. "In a blender" there's fruit.
var builtIn = map[string]string{"blender": "Blender", "unreal": "Unreal", "ue5": "Unreal", "unity": "Unity", "godot": "Godot", "maya": "Maya", "houdini": "Houdini", "zbrush": "ZBrush", "c4d": "Cinema 4D",
	"cinema 4d": "Cinema 4D", "3ds max": "3ds Max", "3dsmax": "3ds Max", "sketchup": "SketchUp", "freecad": "FreeCAD", "openscad": "OpenSCAD", "fusion 360": "Fusion 360", "solidworks": "SolidWorks", "autocad": "AutoCAD",
	"tinkercad": "Tinkercad", "roblox studio": "Roblox Studio", "photoshop": "Photoshop", "illustrator": "Illustrator", "gimp": "GIMP", "krita": "Krita", "inkscape": "Inkscape", "figma": "Figma", "after effects": "After Effects",
	"davinci resolve": "DaVinci Resolve", "three.js": "three.js", "threejs": "three.js", "three js": "three.js", "webgl": "WebGL", "babylon.js": "Babylon.js", "p5.js": "p5.js", "p5js": "p5.js", "css": "CSS", "html": "HTML", "javascript": "JavaScript",
	"python": "Python", "matplotlib": "Matplotlib"}

var (
	inProgram = headSet(`in inside within with using via through mit mittels dans avec sous en con usando tramite mediante su`)
	itsOpen   = headSet(`my our open new empty current live mein meinem unserem mon notre mi nuestro mio`)
	// itsVersion may stand behind a program's name.
	itsVersion = regexp.MustCompile(`^(?:engine|version|editor|studio|v?\d+(?:\.\d+)*)$`)
	itsLook    = headSet(`style styled look looks looking like stil look-alike`)
	// itsThings are made in the program they're named after: "a Blender scene".
	itsThings = headSet(`scene scenes file project script scripts animation addon add-on nodes setup viewport szene datei projekt skript scène fichier projet escena archivo proyecto animación scena progetto animazione`)
	runsIt    = headSet(`use open start launch run nutze benutze verwende öffne starte utilise ouvre lance usa utiliza abre apri avvia`)
	toDoIt    = headSet(`to and for , um und pour et para y per e`)
	// What's done there with something made elsewhere: "that I can open in Blender", "zum Öffnen in Blender".
	usesIt = headSet(`use used using open opened opening import imported importing load loaded loading edit edited editing put place drop bring view finish work continue texture animate pose render rig tweak modify refine change adjust light play add`)
	usedIt = headSet(`usable importable editable ready opens works loads compatible import export verwendung nutzung gebrauch öffnen importieren verwenden nutzen benutzen laden bearbeiten weiterverwenden weiterbearbeiten weiterarbeiten einsetzen
		ouvrir importer utiliser charger modifier éditer retoucher utilisable abrir abrirlo abrirla importar importarlo importarla usar usarlo usarla utilizar utilizarlo editar editarlo editarla cargar utilizable
		aprire aprirlo aprirla importare importarlo usare usarlo usarla utilizzare utilizzarlo modificare modificarlo caricare usabile`)
	mayUse   = headSet(`can could to may might will ll for be ready i'll we'll`)
	betweens = headSet(`it them this that later then directly easily right straight on up further myself again afterwards zu lo la`)
)

// programIn is the program a message wants something made in, "" for none. What's only to be opened there afterwards may be
// made anywhere.
func programIn(w []string) string {
	for i := range w {
		name, n := "", 0
		for _, k := range []int{2, 1} {
			if i+k <= len(w) && builtIn[strings.Join(w[i:i+k], " ")] != "" {
				name, n = builtIn[strings.Join(w[i:i+k], " ")], k
				break
			}
		}
		if n == 0 {
			continue
		}
		next := i + n
		for next < len(w) && itsVersion.MatchString(w[next]) {
			next++
		}
		at := func(i int) string {
			if i < 0 || i >= len(w) {
				return ""
			}
			return w[i]
		}
		if itsLook[at(next)] || name == "Maya" && !endsName(w, next-1) { // a temple in Maya style, and one of a Maya city
			continue
		}
		before := i - 1
		for itsOpen[at(before)] || at(before) == "the" && itsThings[at(next)] {
			before--
		}
		switch {
		case inProgram[at(before)] && meansOther(name, w, before):
		case inProgram[at(before)] && !usedThere(w, before, next) && at(before-1) != "rendered": // (that's how a picture is to look)
			return name
		case itsThings[at(next)]:
			for theWords[at(before)] {
				before--
			}
			if !forWords[at(before)] && !(before >= 0 && usedThere(w, before, next)) { // "for my Blender scene" it may be made anywhere
				return name
			}
		case itsThings[at(i-1)] || (at(i-1) == "de" || at(i-1) == "di") && itsThings[at(i-2)]: // "une scène Blender", "una escena de Blender"
			return name
		case runsIt[at(i-1)] && toDoIt[at(next)], i == 0 && at(next) == ":":
			return name
		}
	}
	return ""
}

var (
	// oneTogether is who or what is in unity, and what they do there that nothing in the program does. shownOn is what they'd be on.
	oneTogether = headSet(`hands hand fists arms fingers hearts people men women children kids faces friends families family nations countries flags communities community neighbors workers nurses citizens cultures religions faiths generations
		stand standing stands stood united joined joining join holding hold held together sing singing dance dancing march marching`)
	shownOn = headSet(`poster posters mural murals banner banners logo logos flyer flyers card cards cover sticker stickers mosaic plakat wandbild affiche fresque cartel locandina`)
	// workThere is what somebody wants done who names such a program, and thingsThere what's made in it.
	workThere   = headSet(`build rebuild recreate reconstruct model animate rig sculpt design render code program develop write baue bau modelliere gestalte construis modélise construye modela costruisci modella`)
	thingsThere = headSet(`game games level levels scene scenes project script scripts prefab prefabs shader shaders asset assets character characters controller physics terrain animation simulation vr ar app plugin tool rig`)
	besideIt    = headSet(`with mit avec con`)
)

// meansOther says whether a program's name means something else where it stands: "with Maya at the beach" is somebody, and two
// hands in unity are together. in is where the word before it stands.
func meansOther(name string, w []string, in int) bool {
	if name != "Unity" && (name != "Maya" || !besideIt[w[in]]) {
		return false
	}
	switch first := firstAsked(w); {
	case slices.ContainsFunc(w, func(x string) bool { return thingsThere[x] || solidRe.MatchString(x) }):
		return false
	case pictures[first.noun] || videos[first.noun] || songs[first.noun] || first.drawn: // the person's on it, or it shows them so
		return true
	case name == "Unity" && (shownOn[first.noun] || first.verb == "" && (first.made || howManyWords[w[0]] || oneTogether[w[0]])): // nothing is built there: "two hands in unity"
		return slices.ContainsFunc(w[max(0, in-3):in], func(x string) bool { return oneTogether[x] })
	default: // ("two cars in unity" are most likely in the program)
		return name == "Maya" && !workThere[first.verb]
	}
}

// usedThere says whether something is only to be used in the program: in stands at the word that leads to its name, and next
// is what follows it.
func usedThere(w []string, in, next int) bool {
	for _, x := range w[min(next, len(w)):min(next+3, len(w))] { // "das ich in Blender öffnen kann"
		if usedIt[x] {
			return true
		}
	}
	i := in - 1
	for i >= 0 && betweens[w[i]] {
		i--
	}
	return i >= 0 && usedIt[w[i]] || i > 0 && usesIt[w[i]] && mayUse[w[i-1]]
}

// ---------- a whole scene ----------

var (
	// sceneNames are what's made of many things, whatever is said to be in it, and placeNames are where: a model of one is a
	// whole scene, but much else stands in one ("the statue at the end of the street").
	sceneNames = headSet(`scene scenes diorama dioramas environment environments landscape landscapes cityscape battlefield level levels interior interiors
		szene szenen landschaft umgebung scène scènes paysage environnement escena escenas paisaje entorno scena paesaggio ambiente`)
	placeNames = headSet(`room rooms bedroom kitchen bathroom classroom office street streets city cities town village neighborhood neighbourhood forest jungle
		zimmer wohnzimmer schlafzimmer kinderzimmer klassenzimmer raum küche straße strasse stadt dorf wald
		salon chambre cuisine rue ville forêt habitación dormitorio cocina oficina calle ciudad pueblo bosque
		stanza soggiorno cucina ufficio strada città villaggio foresta bosco`)
	notThatLevel = headSet(`spirit water bubble laser sea eye high low`)
	// ownThings stand by themselves, and aren't parts of something: more than one of them, or a crowd.
	ownThings = headSet(`cars trucks buses trains bikes bicycles motorcycles boats ships planes airplanes vehicles tanks people crowd crowds audience spectators soldiers knights warriors players children kids animals horses cows sheep dogs cats dragons monsters zombies robots
		trees bushes houses buildings skyscrapers huts tents benches chairs tables lamps mountains hills rocks islands
		autos menschen leute zuschauer publikum soldaten ritter kinder tiere pferde kühe schafe hunde katzen drachen roboter bäume büsche häuser gebäude zelte bänke stühle tische lampen berge felsen schiffe boote züge
		voitures camions gens foule public spectateurs soldats chevaliers enfants animaux chevaux vaches moutons chiens chats dragons arbres maisons bâtiments tentes bancs chaises tables lampes montagnes rochers bateaux
		coches carros camiones gente multitud público espectadores soldados caballeros niños animales caballos vacas ovejas perros gatos dragones árboles casas edificios tiendas bancos sillas mesas lámparas montañas rocas barcos
		auto macchine camion persone folla pubblico spettatori soldati cavalieri bambini animali cavalli mucche pecore cani gatti draghi alberi case edifici tende panchine sedie tavoli lampade montagne rocce barche navi`)
	// ownThing is one of them by itself.
	ownThing = headSet(`car truck bus train bike bicycle motorcycle boat ship plane airplane tank tractor person man woman child soldier knight horse cow dog cat dragon robot tree house building barn tower castle church tent bench chair table sofa couch bed desk lamp fireplace bookshelf mountain
		auto lastwagen zug fahrrad boot schiff flugzeug panzer traktor mann frau kind soldat ritter pferd kuh hund katze drache roboter baum haus scheune turm burg schloss kirche zelt bank stuhl tisch sofa bett schreibtisch lampe kamin
		voiture camion train vélo bateau avion char tracteur homme femme enfant soldat chevalier cheval vache chien chat arbre maison grange tour château église tente banc chaise canapé lit bureau lampe cheminée
		coche camión tren bicicleta barco avión tanque hombre mujer niño soldado caballero caballo vaca perro gato dragón árbol casa granero torre castillo iglesia tienda silla mesa sofá cama escritorio lámpara chimenea
		macchina treno bicicletta barca nave aereo trattore uomo donna bambino soldato cavaliere cavallo mucca cane gatto drago albero casa fienile torre castello chiesa tenda panchina sedia tavolo divano letto scrivania lampada camino`)
	germanOwn = regexp.MustCompile(`(?:autos|bäume|häuser|zuschauer|menschen|tiere|pferde|schiffe|boote|soldaten)$`)
	forWords  = headSet(`for für pour para per`)
)

// sceneIn says whether a message asks for a whole place, or for several things that stand by themselves: besides thing, which
// it's about, some of a kind and another, or three. One that names the parts of a thing doesn't, and nor does "a carousel with
// horses".
func sceneIn(w []string, thing string) bool {
	some, one := 0, 0
	seen := map[string]bool{thing: true}
	for i, x := range w {
		if forWords[x] { // what it's for says nothing of what's in it
			break
		}
		if !endsName(w, i) {
			continue
		}
		if x == thing && placeNames[x] || sceneNames[x] && wantedAt(w, i) && !(strings.HasPrefix(x, "level") && i > 0 && notThatLevel[w[i-1]]) {
			return true
		}
		if seen[x] {
			continue
		}
		seen[x] = true
		if ownThings[x] || germanOwn.MatchString(x) {
			some++
		} else if ownThing[x] {
			one++
		}
	}
	return some > 0 && some+one >= 2 || one >= 3
}

// ---------- a 3D model ----------

var (
	solidRe    = regexp.MustCompile(`^(?:3-?d(?:-.+)?|.+-3-?d|3-?dimensional|three-?dimensional|dreidimensional\pL*|tridimension\pL*|mesh|meshes|glb|gltf|stl|fbx|usdz|low-?poly|parametric|cad|obj|ply)$`)
	perhapsRe  = regexp.MustCompile(`^(?:print|prints|printable|printed|printing|sculpt|sculpture|figurine|asset|assets|prop|props|druck\pL*|drucken|imprim\pL*|stampa\pL*|figur|figurine)$`)
	modelWords = headSet(`model models modell modelle modèle modèles modelo modelos modello modelli maquette maqueta`)
	modelsIt   = headSet(`model modelliere modélise modela modella sculpt`)
	// What's modeled with figures and not with a shape.
	noShape = headSet(`budget budgets finances cash cashflow data database problem scenario growth forecast behavior behaviour process epidemic economy market relationship system business language financial pricing revenue costs climate network statistical regression cost role threat
		haushalt finanzen daten wachstum wirtschaft geschäft sprache economía datos negocio économie données entreprise economia dati`)
)

// solidIn says how plainly a message asks for something in 3D: 0 not at all, 1 perhaps, 2 with a word for it.
func solidIn(w []string) (sure int) {
	for i, x := range w {
		switch {
		case solidRe.MatchString(x):
			return 2
		case perhapsRe.MatchString(x):
			sure = 1
		case forWords[x] && slices.ContainsFunc(w[i:min(i+5, len(w))], func(x string) bool {
			return x == "game" || x == "spiel" || x == "jeu" || x == "juego" || x == "gioco" || builtIn[x] != ""
		}):
			sure = 1 // "a treasure chest for my game"
		case modelWords[x] || modelsIt[x]:
			if !slices.ContainsFunc(w[max(0, i-1):min(i+5, len(w))], func(x string) bool { return noShape[x] }) {
				sure = max(sure, 1)
			}
		}
	}
	return sure
}

// ---------- what a model writes ----------

var (
	headManners = headSet(`please hey hi hello ok okay now so well also then just and can could would will you i i'd i'll we want need wanna gonna like love to let's lets go try
		bitte hallo kannst könntest du ich möchte will hätte gern gerne brauche mal
		s'il te plaît peux-tu pourrais-tu tu je veux voudrais j'aimerais
		por favor puedes podrías quiero quisiera necesito me gustaría
		per favore puoi potresti voglio vorrei ho bisogno`)
	makingWords = headSet(`make build rebuild recreate reconstruct turn convert transform create draw paint sketch generate render design model write code program develop give show get compose animate produce craft sculpt sing record prepare do
		mach mache baue bau erstelle erzeuge zeichne male generiere gestalte schreibe schreib programmiere entwickle gib zeig zeige modelliere komponiere
		fais fais-moi crée créer dessine dessine-moi peins génère construis écris donne montre modélise compose
		haz hazme crea créame dibuja dibújame pinta genera construye escribe dame muestra modela compón
		fai fammi disegna disegnami dipingi costruisci scrivi dammi mostra modella componi`)
	// paintingWords ask for a picture whatever is to be on it, but for noPicture.
	paintingWords = headSet(`draw paint sketch zeichne male dessine dessine-moi peins dibuja dibújame pinta disegna disegnami dipingi`)
	noPicture     = headSet(`map maps line lines conclusion conclusions attention parallel parallels comparison distinction lots straws circuit schematic blueprint timeline sql`)
	forWhom       = headSet(`me us mir uns moi nous mi noi ci`)
	romance       = headSet(`un une des le la les una uno el los las unos unas il lo gli`)
	pictures      = headSet(`picture pictures photo photos image images illustration illustrations painting paintings watercolor watercolour drawing drawings portrait portraits sketch wallpaper artwork render renders rendering coloring-page
		bild bilder foto fotos zeichnung gemälde illustration image photo dessin peinture imagen foto dibujo pintura immagine disegno dipinto`)
	videos = headSet(`video videos clip clips animation film vidéo vídeo filmato`)
	songs  = headSet(`song songs music tune melody jingle anthem lullaby ballad soundtrack instrumental lied musik melodie chanson musique mélodie canción música melodía canzone musica melodia`)
	// writes are what a model writes or codes by itself. It may have pictures in it, but no tool for pictures makes it.
	writes = headSet(`game games page pages webpage website websites site app apps application program script code function dashboard calculator quiz widget plugin extension bot simulator simulation visualizer visualization chart charts graph graphs diagram diagrams flowchart mindmap infographic
		schedule timetable itinerary list checklist playlist spreadsheet presentation powerpoint slides slideshow deck document report essay letter email mail story poem speech summary outline recipe workout budget resume cv article post caption captions prompt prompts description biography review
		lesson course curriculum tutorial manual names title titles slogan slogans idea ideas tips questions answers explanation overview comparison analysis translation lyrics chapter dialogue joke riddle plan plans guide menu text table form pdf
		spiel webseite seite programm skript tabelle liste diagramm brief geschichte gedicht rezept bericht aufsatz zusammenfassung übersicht präsentation rechner
		jeu page programme liste diagramme lettre histoire poème recette résumé présentation calculatrice appli
		juego página sitio web programa guion tabla lista diagrama carta historia poema receta resumen presentación calculadora aplicación
		gioco pagina sito programma tabella diagramma lettera storia poesia ricetta riassunto presentazione calcolatrice applicazione piano`)
	writesDe = regexp.MustCompile(`.(?:spiel|seite|plan|liste|tabelle|diagramm|rechner|geschichte|programm)$`)
	// aroundSolid have 3D in their name and no shape that's asked for.
	aroundSolid = headSet(`printer printers printing scanner movie movies glasses tv artist artists software engine viewer editor modeling modelling design effect effects shooter drucker logo logos banner poster icon icons background cover thumbnail flyer card tattoo`)
	// inSolid of these there may be one with a shape as well: "a 3D table", "a 3D text that says Hello".
	inSolid = headSet(`table text plan form menu guide deck post course letter title titles widget extension bot slides page`)
	// papers are drawn up, or sketched out, by whoever writes: "draw up a contract". papersSeen are only drawn up: who has one sketched out wants to
	// look at it, "an ad with a surfer on a wave". ("My last will" and "a power of attorney" end in last and power here, since "will" and "of" end a
	// name.)
	papers = headSet(`contract contracts agreement agreements testament lease proposal proposals policy policies rules terms conditions invoice bill quote offer petition statement charter constitution strategy strategies roadmap specification specifications spec specs
		requirements roster rota memo minutes brief draft itinerary shortlist scheme syllabus storyline plot script scenario process procedure workflow concept pitch route
		nda prenup waiver warranty deed affidavit treaty bylaws guidelines paperwork estimate complaint apology agenda questionnaire survey diet`)
	papersSeen = headSet(`last power settlement deal papers receipt order notice note release ad ads advert`)
	// drawnUp of what's drawn a model writes too: a tool that paints makes up what stands in it.
	drawnUp  = headSet(`chart charts graph graphs diagram diagrams flowchart mindmap infographic plan plans schedule timetable timeline schematic blueprint circuit diagramm diagramme diagrama diagramma`)
	howWords = headSet(`how why wie warum wieso comment pourquoi cómo come perché`)
	showsHow = headSet(`of showing shows that which explaining explains illustrating about on von das zeigt davon , de d qui montre que muestra di che mostra to`)
	// ofWords lead to what a picture or a model is of, and oneOfThem say that there's to be one.
	ofWords   = headSet(`of von vom de d du di del della`)
	oneOfThem = headSet(`a an another some ein eine einen un une una uno`)
)

// firstAsk is what a message asks for first.
type firstAsk struct {
	noun  string   // the last word of what it's called: "picture" for "please draw me a nice picture of a fox" (in French, Spanish and Italian the first)
	thing string   // what that's of, "fox"; else the noun
	after []string // the words behind its name
	solid bool     // a word for 3D is in its name
	made  bool     // it's to be made: there's a verb for that, or it's "a …"
	verb  string   // that verb
	drawn bool     // and drawn or painted
	upOut bool     // or drawn up, or sketched out
	shown bool     // or rendered
}

// firstAsked reads it.
func firstAsked(w []string) (f firstAsk) {
	i := 0
	for i < len(w) && (headManners[w[i]] || w[i] == ",") {
		i++
	}
	if i < len(w) && makingWords[w[i]] && !(i+1 < len(w) && smallWords[w[i+1]] && !theWords[w[i+1]] && !forWhom[w[i+1]]) {
		f.made, f.verb, f.drawn, f.shown = w[i] != "show", w[i], paintingWords[w[i]], w[i] == "render" // ("show me pictures of Paris" may mean real ones)
		if i++; f.drawn && i < len(w) && (w[i] == "up" || w[i] == "out") {
			f.upOut = true
			i++
		}
	}
	for i < len(w) && forWhom[w[i]] {
		i++
	}
	f.made = f.made || i < len(w) && oneOfThem[w[i]] && !slices.Contains(w[:i], "show")
	f.noun, f.solid, i = thingAt(w, i)
	if f.thing, f.after = f.noun, w[i:]; i+1 < len(w) && ofWords[w[i]] && (modelWords[f.noun] || pictures[f.noun] || videos[f.noun] || f.solid) {
		if of, _, _ := thingAt(w, i+1); of != "" {
			f.thing = of
		}
	}
	return f
}

// thingAt is what a thing is called whose name begins at i, with "a" or "my" before it, whether a word for 3D is in its name,
// and where that ends.
func thingAt(w []string, i int) (noun string, solid bool, end int) {
	first := false
	for i < len(w) && (theWords[w[i]] || howManyWords[w[i]]) {
		first = first || romance[w[i]]
		i++
	}
	var name []string
	for from := i; i < len(w) && (i == from || !endsName(w, i-1) || solidRe.MatchString(w[i])); i++ {
		if solidRe.MatchString(w[i]) {
			noun, solid = w[i], true
		} else if smallWords[w[i]] || aroundWords[w[i]] || !unicode.IsLetter([]rune(w[i])[0]) && !unicode.IsDigit([]rune(w[i])[0]) {
			break
		} else {
			name = append(name, w[i])
		}
	}
	switch {
	case len(name) == 0: // "a mesh", "a GLB"
		return noun, solid, i
	case first:
		return name[0], solid, i
	}
	return name[len(name)-1], solid, i
}

// written says whether it's something a model writes. solid: the message asks for something in 3D.
func (f firstAsk) written(solid bool) bool {
	switch {
	case f.drawn:
		return drawnUp[f.noun] || f.upOut && (f.noun == "" || writes[f.noun] || papers[f.noun] || f.verb == "draw" && papersSeen[f.noun]) // ("draw up a will": that word ends a name)
	case solid && inSolid[f.noun]:
		return false
	case f.noun == "table": // one to sit at has no columns
		return len(f.after) > 0 && slices.Contains([]string{"of", "comparing", "showing", "listing", "that"}, f.after[0])
	}
	return writes[f.noun] || writesDe.MatchString(f.noun)
}

// explained says whether it's a picture or a video that is to say how something works: a tool that paints makes that up.
func (f firstAsk) explained() bool {
	if !pictures[f.noun] && !videos[f.noun] {
		return false
	}
	for i, x := range f.after[:min(5, len(f.after))] {
		if howWords[x] {
			return i > 0 // ("ein Bild wie dieses" is one like this)
		}
		if !showsHow[x] {
			break
		}
	}
	return false
}

// kind is what it is, in the first half of a file's type, "" where its name doesn't say.
func (f firstAsk) kind() string {
	named := modelWords[f.noun] || solidRe.MatchString(f.noun)
	switch {
	case pictures[f.noun]:
		return "image"
	case videos[f.noun]:
		return "video"
	case songs[f.noun]:
		return "audio"
	case f.noun == "" || noPicture[f.noun] || f.drawn && named || f.shown && f.solid: // "draw a 3D model", "render a 3D castle": the one or the other
		return ""
	case f.drawn:
		return "image"
	case named && f.solid || f.solid && !aroundSolid[f.noun]:
		return "model"
	}
	return ""
}

var (
	// asksToKnow begins a message that wants to know something, or to have something written.
	asksToKnow = regexp.MustCompile(`^(?:(?:the )?(?:best|cheapest|top \d+)|(?:what|which|who|whose|whom|when|where|why|how)(?:'s|'re|s)?|is|are|was|were|does|did|has|am|isn't|aren't|doesn't|should|(?:do|have) (?:i|you|we|they|people|models?)|(?:can|could|would|might|may|will) (?:i|we|they|people|the|these|those|models?|anyone|anybody|it|this|that)|` +
		`explain|tell me|describe|define|summari[sz]e|translate|compare|recommend|suggest|list|name (?:\d+|an?|the|some|all|me|two|three|five|ten)|teach|proofread|rewrite|rephrase|paraphrase|correct|review|analy[sz]e|discuss|brainstorm|solve|calculate|find|look (?:up|for)|search|research|google (?:for|it|the|this|what|how|who|where)|` +
		`show me how|help me (?:with|understand|study|learn|find|choose|decide|write|plan|pick)|come up with|` +
		`(?:give|show|get|send) me (?:(?:an?|some|the|\d+|two|three|five|ten|few|more|good|short|quick|great) )*(?:ideas?|tips?|advice|list|names?|words?|examples?|facts?|info|information|recipes?|suggestions?|reasons?|books?|movies?|links?|steps?|instructions?|overview|summary|explanation))(?:$|[^\pL\pN])` +
		`|^(?:wie|was|wer|wen|wem|wann|wo|woher|wohin|warum|wieso|weshalb|welche[rsnm]?|erklär(?:e|en)?|beschreib(?:e)?|übersetz(?:e)?|nenn(?:e)?|vergleich(?:e)?|ist|sind|gibt es)(?:$|[^\pL\pN])` +
		`|^(?:comment|pourquoi|quel(?:le)?s?|qui|quand|où|combien|qu'est-ce|explique|décris|traduis|résume|est-ce)(?:$|[^\pL\pN])` +
		`|^(?:cómo|por qué|qué|cuál(?:es)?|quién(?:es)?|cuándo|dónde|cuánt[oa]s?|explica|traduce|resume)(?:$|[^\pL\pN])` +
		`|^(?:come|perché|cosa|qual(?:e|i)?|chi|quando|dove|quant[oiae]|spiega|descrivi|traduci|riassumi)(?:$|[^\pL\pN])`)
	// asksWithin does so after it has said what it's about: "that band's early records, what was on the covers, how many songs".
	asksWithin = regexp.MustCompile(`[,:;.]\s*(?:and |und |et |y |e )?(?:what|who|why|how (?:many|much|long|old|big|did|does|do|is|are)|was|wer|warum|wie viele?|quel(?:le)?s?|combien|qué|cuánt[oa]s?|cosa|quant[oiae])(?:$|[^\pL\pN])`)
	// stillAsksFor: it's said as a question, and may want something made. What something that isn't there would look like may be
	// worth a picture.
	stillAsksFor = regexp.MustCompile(`^(?:(?:how|what) about|why (?:not|don't (?:you|we))|what if|(?:can|could|may) (?:i|we) (?:have|get|see)|wie w(?:ä|ae)r|qué tal)(?:$|[^\pL])|\bwould\b[^.?!\n]*\blook\b`)
	// writesIt has something written, and alsoSung is a song, which a tool may make with its words.
	writesIt = regexp.MustCompile(`^(?:write|schreib(?:e)?|écris|escribe|scrivi)(?:$|[^\pL\pN])`)
	alsoSung = regexp.MustCompile(`(?:^|[^\pL])(?:songs?|music|track|tune|melody|beat|jingle|rap|anthem|lullaby|ballad|soundtrack|instrumental|lied|musik|chanson|musique|canción|música|canzone|musica)(?:$|[^\pL])`)
	// notSung: what's wanted are its words, its name or what somebody thinks of it, and not the song.
	notSung = regexp.MustCompile(`^(?:write|schreib(?:e)?|écris|escribe|scrivi)(?: (?:me|us|mir|uns|moi|nous|some|the|an?|new|good|funny|short|few|\d+|two|three|five|ten|song|einen?|die|den|das|les|des|une?|la|las|los|una?|il|le|gli))* (?:lyrics|titles?|names?|reviews?|songtexte?|liedtexte?|paroles|letras?|testo|testi)(?:$|[^\pL\pN])|(?:^|[^\pL])about (?:the|this|that) (?:song|track|music)(?:$|[^\pL])`)
	// thenMakes: another sentence of the message wants something made, so it isn't only a question.
	thenMakes = regexp.MustCompile(`(?:[.?!\n]\s*(?:(?:please|then|now|and|also|bitte|dann|(?:can|could|would|will) (?:you|we|u)) )*|,\s*(?:and )?(?:can|could|would|will) (?:you|we|u) (?:please )?)(?:draw|paint|sketch|make|create|generate|render|design|compose|sing|animate|zeichne|male|erstelle|mach|dessine|peins|fais|crée|dibuja|pinta|haz|crea|disegna|dipingi|fai|fammi)(?:$|[^\pL])`)
	// politely stands before what somebody wants made, and sounds like a question: "is it possible to make a picture of …", "can we
	// draw …". What follows says what it is.
	politely = regexp.MustCompile(`^(?:(?:can|could|may|might|would) (?:we|i|you|u)(?: (?:please|also|just|maybe|perhaps))*|(?:is|would) it (?:be )?possible(?: for you)? to|is there (?:a|any) way (?:to|(?:you|we) (?:can|could)|for you to)|(?:are|would) you (?:be )?able to|do you think (?:you|we|u) (?:can|could)|est-ce que (?:tu|vous) (?:peux|pouvez|pourrais|pourriez)(?: (?:me|nous))?)(?: please)? ((?:get|have|make|draw|paint|create|generate|render|design|build|sketch|compose|sing|animate|sculpt|model|produce|faire|dessiner|peindre|créer)(?:$|[^\pL]))`)
)

// wantsTelling says whether a message wants to know something or have something written, and nothing made besides.
func wantsTelling(text string) bool {
	s := askManners.ReplaceAllString(strings.TrimLeft(notQuoted(askText(text)), " ¿¡\n\t"), "")
	s = politely.ReplaceAllString(s, "$1")
	switch {
	case thenMakes.MatchString(s) || stillAsksFor.MatchString(s):
		return false
	case writesIt.MatchString(s):
		first, _, _ := strings.Cut(s, "\n")
		return !alsoSung.MatchString(first) || notSung.MatchString(first)
	}
	return asksToKnow.MatchString(s)
}
