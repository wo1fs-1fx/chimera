package main

// What a thing is made of, read from the words it's asked for with: "a statue of white marble" is marble all over, and gets
// a real one (assets_coat.go). "A heavy black iron anvil on a scorched wooden stump" is two things, a crate with "iron
// banding" too, and a gravestone "with carved runes" has something on it that a stone laid over it would hide: those keep
// the paint of the 3D tool. The words are looked over by a program, not by a model: the 48 things on the user's shelf on
// Dec 27 2026 were asked for by five models, and all in the same way, one thing's name with its stuff before it, after an
// "of", or in a piece of its own between commas.

import (
	"regexp"
	"slices"
	"strings"
	"sync"
)

// aStuff is something a thing can be made of. How its surface is asked for matters: "one plate of forged iron" came as a
// ridged tread plate (Dec 27 2026), so there's no word in it that's the name of a thing with a pattern of its own.
type aStuff struct {
	name  string // "marble"
	said  string // how it's said, as a pattern
	kin   string // what sort of thing it is: two of one kin in the same words are one stuff ("marble … of white stone")
	kind  bool   // it's only the name of its kin (stone, metal, wood)
	usual string // how it looks when nobody says
	ask   string // what its surface is like, for the tool that draws it
	metal float64
	matt  float64 // how much of the roughness its picture has it keeps (0: all of it)
	rusts bool
	every float64 // how many metres one picture of it covers
	dark  float64 // how much light is left deep in a fold
	grain bool
}

const (
	kinStone = "stone"
	kinMetal = "metal"
	kinWood  = "wood"
	kinOther = "other" // each of these is a stuff of its own
	kinClear = "clear" // light goes through it: no picture laid on a thing looks like that
)

var stuffs = []aStuff{
	{name: "marble", said: `marbles?`, kin: kinStone, usual: "white marble with soft grey veins", ask: "one solid slab of marble, softly polished, fine cloudy veins", matt: 0.62, every: 2.2, dark: 0.16},
	{name: "alabaster", said: `alabaster`, kin: kinStone, usual: "warm white alabaster", ask: "one solid block of alabaster, smooth, faint honey-coloured veins", matt: 0.6, every: 1.6, dark: 0.2},
	{name: "travertine", said: `travertine`, kin: kinStone, usual: "cream travertine", ask: "one solid block of travertine, fine layers and small pits", every: 2, dark: 0.14},
	{name: "limestone", said: `limestone`, kin: kinStone, usual: "pale weathered limestone", ask: "solid natural limestone, fine grain, small pits and hairline cracks", every: 2.6, dark: 0.13},
	{name: "sandstone", said: `sandstone`, kin: kinStone, usual: "warm brown sandstone", ask: "solid carved sandstone, fine sandy grain, small pits, faint layers", every: 4, dark: 0.12},
	{name: "granite", said: `granite`, kin: kinStone, usual: "grey granite", ask: "solid granite, finely speckled, evenly rough", every: 1.8, dark: 0.12},
	{name: "slate", said: `slate`, kin: kinStone, usual: "dark grey slate", ask: "solid natural slate, thin uneven layers, matt", every: 2, dark: 0.1},
	{name: "basalt", said: `basalt`, kin: kinStone, usual: "black basalt", ask: "solid basalt, fine dark grain, tiny pores", every: 2.4, dark: 0.12},
	{name: "obsidian", said: `obsidian`, kin: kinStone, usual: "black obsidian", ask: "solid obsidian, black volcanic glass, smooth shell-shaped breaks, glossy", matt: 0.35, every: 1.6, dark: 0.14},
	{name: "jade", said: `jade|nephrite`, kin: kinStone, usual: "green jade", ask: "solid polished jade, milky green, soft darker clouds", matt: 0.45, every: 1.2, dark: 0.2},
	{name: "onyx", said: `onyx`, kin: kinStone, usual: "black onyx", ask: "solid polished onyx, fine pale bands", matt: 0.4, every: 1.2, dark: 0.16},
	{name: "concrete", said: `concrete|cement`, kin: kinStone, usual: "grey concrete", ask: "bare cast concrete, small air holes, faint stains", every: 3, dark: 0.12},
	{name: "stone", said: `stone|stonework|stony|rock|rocky`, kin: kinStone, kind: true, usual: "weathered grey stone", ask: "solid natural stone, rough hewn, small pits and hairline cracks", every: 2.8, dark: 0.12},

	{name: "cast iron", said: `cast[ -]iron`, kin: kinMetal, usual: "dark grey cast iron", ask: "an unbroken surface of cast iron, smooth, with a fine grainy skin", metal: 0.5, rusts: true, matt: 0.7, every: 1.6, dark: 0.1},
	{name: "iron", said: `(?:wrought[ -])?iron`, kin: kinMetal, usual: "dark forged iron", ask: "an unbroken surface of forged iron, smooth, with fine pits and faint dents", metal: 0.5, rusts: true, matt: 0.62, every: 1.6, dark: 0.1},
	{name: "steel", said: `(?:stainless )?steel`, kin: kinMetal, usual: "brushed steel", ask: "an unbroken surface of bare steel, smooth, with fine scratches", metal: 0.55, rusts: true, matt: 0.5, every: 1.6, dark: 0.12},
	{name: "bronze", said: `bronze`, kin: kinMetal, usual: "warm brown bronze with golden highlights", ask: "an unbroken surface of cast bronze, smooth, with a soft uneven patina", metal: 0.5, matt: 0.5, every: 1.6, dark: 0.12},
	{name: "brass", said: `brass`, kin: kinMetal, usual: "old brass", ask: "an unbroken surface of brass, smooth, with fine scratches, slightly tarnished", metal: 0.55, matt: 0.45, every: 1.4, dark: 0.14},
	{name: "copper", said: `copper`, kin: kinMetal, usual: "reddish copper", ask: "an unbroken surface of beaten copper, with soft shallow dents", metal: 0.55, matt: 0.48, every: 1.4, dark: 0.14},
	{name: "gold", said: `(?:solid |pure )?gold|golden`, kin: kinMetal, usual: "worn gold", ask: "an unbroken surface of solid gold, softly brushed, with tiny dents", metal: 0.6, matt: 0.42, every: 1.2, dark: 0.18},
	{name: "silver", said: `silver`, kin: kinMetal, usual: "old silver", ask: "an unbroken surface of solid silver, with fine scratches, a little tarnished", metal: 0.6, matt: 0.42, every: 1.2, dark: 0.14},
	{name: "pewter", said: `pewter`, kin: kinMetal, usual: "grey pewter", ask: "an unbroken surface of dull pewter, with small shallow dents", metal: 0.45, matt: 0.6, every: 1.2, dark: 0.12},
	{name: "tin", said: `tin|tinplate`, kin: kinMetal, usual: "dented tin", ask: "an unbroken surface of dull tin, with small shallow dents and scratches", metal: 0.45, rusts: true, matt: 0.55, every: 1.2, dark: 0.12},
	{name: "aluminium", said: `alumini?um`, kin: kinMetal, usual: "brushed aluminium", ask: "an unbroken surface of aluminium, finely brushed", metal: 0.55, matt: 0.5, every: 1.4, dark: 0.14},
	{name: "chrome", said: `chrome|chromium`, kin: kinMetal, usual: "polished chrome", ask: "an unbroken surface of polished chrome, very smooth, with faint scratches", metal: 0.65, matt: 0.25, every: 1.4, dark: 0.18},
	{name: "titanium", said: `titanium`, kin: kinMetal, usual: "grey titanium", ask: "an unbroken surface of titanium, finely brushed", metal: 0.55, matt: 0.5, every: 1.4, dark: 0.14},
	{name: "metal", said: `metal(?:lic)?`, kin: kinMetal, kind: true, usual: "worn dark metal", ask: "an unbroken surface of bare metal, with scratches and small shallow dents", metal: 0.5, rusts: true, matt: 0.6, every: 1.6, dark: 0.12},

	{name: "oak", said: `oak(?:en|wood)?`, kin: kinWood, usual: "old brown oak", ask: "one solid piece of oak wood, straight open grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},
	{name: "walnut", said: `walnut`, kin: kinWood, usual: "dark walnut", ask: "one solid piece of walnut wood, flowing dark grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},
	{name: "mahogany", said: `mahogany`, kin: kinWood, usual: "red-brown mahogany", ask: "one solid piece of mahogany wood, fine even grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},
	{name: "ebony", said: `ebony`, kin: kinWood, usual: "black ebony", ask: "one solid piece of ebony wood, very fine dark grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},
	{name: "pine", said: `pine ?wood|pine`, kin: kinWood, usual: "pale pine", ask: "one solid piece of pine wood, clear grain and a few knots, the grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},
	{name: "driftwood", said: `driftwood`, kin: kinWood, usual: "bleached grey driftwood", ask: "one solid piece of driftwood, deeply worn silvery grain running from top to bottom", every: 1.2, dark: 0.1, grain: true},
	{name: "bamboo", said: `bamboo`, kin: kinWood, usual: "yellow bamboo", ask: "bamboo wood, fine straight fibres running from top to bottom", every: 1, dark: 0.12, grain: true},
	{name: "wood", said: `wood(?:en|work)?|timber|(?:teak|birch|cherry|cedar|maple|ash|elm|beech)[ -]?wood|teak|cedar`, kin: kinWood, kind: true, usual: "old brown wood", ask: "one solid piece of wood, natural grain running from top to bottom", every: 1.2, dark: 0.12, grain: true},

	{name: "terracotta", said: `terra[ -]?cotta`, kin: kinOther, usual: "orange-brown terracotta", ask: "plain fired terracotta clay, fine matt grain", every: 1.6, dark: 0.14},
	{name: "clay", said: `clay|earthenware|adobe`, kin: kinOther, usual: "grey-brown clay", ask: "plain smooth clay, faint finger marks", every: 1.6, dark: 0.14},
	{name: "porcelain", said: `porcelain|china`, kin: kinOther, usual: "white porcelain", ask: "plain glazed porcelain, smooth and glossy, a fine net of hairline cracks", matt: 0.35, every: 1, dark: 0.3},
	{name: "ceramic", said: `ceramics?`, kin: kinOther, usual: "white glazed ceramic", ask: "plain glazed ceramic, smooth and glossy, tiny speckles", matt: 0.45, every: 1, dark: 0.26},
	{name: "plaster", said: `plaster|stucco|gypsum`, kin: kinOther, usual: "white plaster", ask: "plain smooth plaster, small dents and hairline cracks", every: 2.4, dark: 0.22},
	{name: "ivory", said: `ivory`, kin: kinOther, usual: "yellowed ivory", ask: "solid polished ivory, very fine lines, darker in places", matt: 0.6, every: 0.8, dark: 0.2},
	{name: "bone", said: `bone`, kin: kinOther, usual: "old yellowed bone", ask: "old bone, smooth with fine pores and hairline cracks", every: 0.8, dark: 0.14},
	{name: "wax", said: `wax(?:en)?`, kin: kinOther, usual: "cream-coloured wax", ask: "solid wax, smooth, softly uneven", matt: 0.65, every: 1, dark: 0.3},
	{name: "leather", said: `leather`, kin: kinOther, usual: "worn brown leather", ask: "one piece of leather, fine creased grain, worn lighter in places", every: 0.8, dark: 0.12},
	{name: "ice", said: `ice|icy`, kin: kinOther, usual: "pale blue ice", ask: "solid ice, frosted, fine cracks and trapped bubbles", matt: 0.4, every: 2, dark: 0.35},
	{name: "snow", said: `snow`, kin: kinOther, usual: "fresh white snow", ask: "packed snow, soft fine grain", every: 2, dark: 0.45},
	{name: "sand", said: `sand`, kin: kinOther, usual: "packed yellow sand", ask: "packed wet sand, fine even grain", every: 2, dark: 0.2},
	{name: "chocolate", said: `chocolate`, kin: kinOther, usual: "dark chocolate", ask: "solid chocolate, smooth, a few fine scratches", matt: 0.6, every: 1, dark: 0.16},
	{name: "velvet", said: `velvet`, kin: kinOther, usual: "deep red velvet", ask: "velvet cloth, short dense pile, soft shading", every: 0.8, dark: 0.1},
	{name: "cloth", said: `cloth|fabric|linen|canvas|wool(?:len)?|felt|cotton|silk(?:en)?`, kin: kinOther, usual: "plain linen cloth", ask: "one piece of cloth, fine even weave", every: 0.8, dark: 0.12},
	{name: "rubber", said: `rubber`, kin: kinOther, usual: "black rubber", ask: "plain rubber, matt, fine scuffs", every: 1, dark: 0.14},
	{name: "plastic", said: `plastic`, kin: kinOther, usual: "plain grey plastic", ask: "plain moulded plastic, smooth, tiny scratches", matt: 0.65, every: 1, dark: 0.2},
	{name: "paper", said: `paper|cardboard|papier[ -]m[aâ]ch[eé]`, kin: kinOther, usual: "cream paper", ask: "plain rough paper, fine fibres", every: 0.8, dark: 0.2},
	{name: "moss", said: `moss`, kin: kinOther, usual: "deep green moss", ask: "dense cushions of moss, small and even", every: 1.2, dark: 0.14},

	{name: "glass", said: `glass|crystal|diamond|ruby|sapphire|emerald|amber`, kin: kinClear},
	{name: "water", said: `water|smoke|mist|fire|flames?|light|lightning`, kin: kinClear},
}

// anyStuff is what's taken of one that has no name here: whatever somebody asks a thing to be of.
var anyStuff = aStuff{name: "", kin: kinOther, ask: "one even surface of it, seen from near", every: 1.6, dark: 0.14}

// itsStuff is what a thing is made of, by its words.
type itsStuff struct {
	aStuff
	words string // as it's asked for: "weathered white marble with grey streaks"
	all   bool   // the whole thing is of it: nothing else is named, nor a pattern it has
}

// stuffFind finds the stuffs in some words: patterns, and for each part of a match which stuff it is.
var stuffFind = sync.OnceValue(func() *regexp.Regexp {
	var all []string
	for _, s := range stuffs {
		all = append(all, "("+s.said+")")
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(all, "|") + `)\b`)
})

var (
	// aColourOnlyRe: what follows says that a stuff's name is only a colour, or only what grows on a thing ("slate grey",
	// "steel-blue", "moss-stained").
	aColourOnlyRe = regexp.MustCompile(`(?i)^[ -](?:gr[ea]y|blue|green|red|white|black|brown|yellow|colou?r(?:ed)?|tinted|toned|like|look(?:ing)?|stained|covered|grown|speckled)\b`)
	// notOfItRe is what a stuff's name can be the beginning of, with nothing made of it.
	notOfItRe = map[string]*regexp.Regexp{
		"water":     regexp.MustCompile(`(?i)^(?:[ -]?(?:tower|melon|fall|mill|wheel|proof|line|butt|trough|tank|pump|well|skin|colou?rs?))`),
		"snow":      regexp.MustCompile(`(?i)^[ -]?(?:globe|man|flakes?|storm|shoes?|board|plou?gh|mobile)`),
		"sand":      regexp.MustCompile(`(?i)^[ -]?(?:box|bags?|storm|paper|timer|glass)`),
		"gold":      regexp.MustCompile(`(?i)^ (?:coins?|nuggets?|fish|retriever|eagle|hour|age|hair|fur|light|lea(?:f|ves)|brown|yellow)`),
		"ice":       regexp.MustCompile(`(?i)^[ -]?(?:cream|age|box|axe|skates?|lolly)`),
		"iron":      regexp.MustCompile(`(?i)^[ -](?:age|man|curtain)`),
		"stone":     regexp.MustCompile(`(?i)^[ -](?:age|fruit)`),
		"paper":     regexp.MustCompile(`(?i)^[ -](?:weight|clip)`),
		"tin":       regexp.MustCompile(`(?i)^[ -](?:opener|whistle|soldiers?|toys?|robots?|man)`),
		"porcelain": regexp.MustCompile(`(?i)^ (?:cabinet|cupboard|hutch|closet|shop|dolls?)`),
	}
	// noStuffRe is a word in the place of a material that names none.
	noStuffRe = regexp.MustCompile(`(?i)^\W*(?:|-+|n/?a|none|null|nil|no|any|default|unknown|unspecified|other|various|varied|mixed?|multiple|several|different|assorted|realistic|standard|normal)(?: (?:materials?|stuffs?|surfaces?|textures?))?\W*$`)
	// partly are stuffs that a thing is often named by with other parts to it: a rubber duck has eyes, a leather sofa feet. All
	// of it is of them only when the words say it's made of them.
	partly   = []string{"rubber", "plastic", "paper", "cloth", "leather", "velvet"}
	madeOfRe = regexp.MustCompile(`(?i)\b(?:made|carved|cast|cut|sculpted|moulded|molded|all|entirely|solid)\b`)
	// elsewhereRe begins what isn't the thing itself any more, but what's on it, under it or with it.
	elsewhereRe = regexp.MustCompile(`(?i)(?:^|[ ,;])(?:with|on|atop|upon|in|inside|under|beside|against|over|around|above|near|between|holding|carrying|containing|full of|filled|covered|draped|wrapped|bound|tied|standing|sitting|resting|lying|hanging|surrounded|and|plus)\b`)
	// ofItRe goes right before a stuff that a thing is of.
	ofItRe = regexp.MustCompile(`(?i)(?:\bof|\bmade (?:of|from|out of|entirely of|all of)|\bmade|\b(?:carved|hewn|cut|cast|forged|sculpted|chiselled|chiseled|built|wrought|fashioned)(?: entirely)? (?:of|from|in|out of)|\bin|\bout of)(?: \S+){0,4} ?$`)
	// patternRe is something on a thing that a plain surface would hide, or a light in it.
	patternRe = regexp.MustCompile(`(?i)\b(?:paint(?:ed|ing|ings)|pattern(?:s|ed)?|strip(?:es?|ed|y)|stencil(?:s|led|ed)?|check(?:er|ered|ed)|chequered|mosaics?|til(?:es?|ed)|inlaid|inlays?|enamel(?:led|ed)?|inscri(?:bed|ptions?)|engrav(?:ed|ings?)|etched|runes?|runic|letter(?:s|ing)?|writing|written|words|numbers?|symbols?|glyphs?|hieroglyph(?:s|ics)?|signs?|sigils?|labels?|logos?|emblems?|flags?|maps?|posters?|portraits?|pictures?|tattoos?|glow(?:s|ing)?|lit|luminous|neon|rainbow|colou?rful|multi-?colou?red|colou?red|floral|flowers?|roses?|ivy|vines?|gems?|jewel(?:s|led|ed)?|rubies|emeralds|diamonds|pearls?|coins?|gilt|gilded|trim(?:med)?|studded|rivets?|nails?|banding|bands?|hinges?|planks?|bricks?|brickwork|cobbles?|cobblestones?|shingles?|thatch(?:ed)?)\b`)
	// moreRe is something else at a thing, which isn't of its stuff.
	moreRe = regexp.MustCompile(`(?i)\b(?:brush(?:es)?|books?|scrolls?|rolls|quills?|bottles?|tools?|food|fruit|bread|clothes|clothing|robes?|ropes?|strings?|chains?|hair|feathers?|fur|leaves|grass|plants?|trees?|roots?|cushions?|pillows?|blankets?|curtains?|rugs?|carpets?|mattress|sails?|wires?|cables?|screens?|glue|bandages?)\b`)
	// carvedRe is a thing in the shape of somebody or of an animal.
	carvedRe = regexp.MustCompile(`(?i)\b(?:statue|statuette|sculptures?|figure|figurine|bust|torso|idol|effigy|gargoyle|monument|carving|relief|head|face|mask|totem|chess ?(?:piece|man|king|queen|knight)|fountain|cherub|sphinx|colossus)\b`)
	// livingRe is somebody, or an animal.
	livingRe = regexp.MustCompile(`(?i)\b(?:man|woman|person|people|boy|girl|child|baby|king|queen|knight|soldier|warrior|wizard|witch|monk|priest|sailor|captain|guard|farmer|smith|zombie|skeleton|ghost|demon|angel|golem|robot|android|monster|creature|goblin|orc|elf|dwarf|troll|giant)s?\b`)
	// howRe is a word for how a stuff looks: its colour ("green and white" is one), its age, its finish.
	howRe = regexp.MustCompile(`(?i)\b(?:` + colourOf + `(?: and ` + colourOf + `)?|` + ageOf + `)\b`)
	// beforeNounRe is two such words with a comma between them, before what they're about: "old, weathered sandstone".
	beforeNounRe = regexp.MustCompile(`(?i)\b(` + colourOf + `|` + ageOf + `), (` + colourOf + `|` + ageOf + `)( [a-z])`)
	// spotsRe is what a stuff can have on it that's still its surface: "with grey streaks", "with pale lichen".
	spotsRe = regexp.MustCompile(`(?i)(?:^|\b(?:with|and|has|having) |, )(?:a few |some |many )?((?:(?:` + colourOf + `|` + ageOf + `|faint|fine|soft|thin|deep|small|tiny|dense|thick|heavy|long|large|hairline) )*` +
		`(?:veins?|veining|streaks?|cracks|stains?|spots|speckles?|flecks?|specks|pits|pores|layers|lichen|moss|rust|verdigris|patina|knots|scratches|dents))\b`)
	fillerRe  = regexp.MustCompile(`(?i)\b(?:its|her|his|a|an|the|some|few|of|and|with|in|on|from|to|at|by|as|all|over|visible|scattered|has|having)\b`)
	onlyItsRe = regexp.MustCompile(`(?i)\b(?:carved|made|solid|all|entirely|plain|natural|sculpted|hewn|built|same|single|one|piece|gothic|classical|greek|roman)\b`)
	// impliedRe are things whose name says what they're of.
	impliedRe = map[string]*regexp.Regexp{
		"stone": regexp.MustCompile(`(?i)\b(?:gravestones?|tombstones?|headstones?|obelisks?|megaliths?|menhirs?|boulders?|standing stones?|millstone|milestone)\b`),
		"iron":  regexp.MustCompile(`(?i)\b(?:anvils?|horseshoes?|cannonballs?)\b`),
	}
)

const (
	aColour  = `(?:white|black|gr[ea]y|brown|green|red|blue|yellow|pink|purple|violet|orange|cream|beige|ochre|silvery|reddish|greenish|bluish|yellowish|yellowed)`
	colourOf = `(?:(?:very |deep |dark |light |pale |warm |cold |dull |bright )?` + aColour + `(?:-` + aColour + `)?)`
	ageOf    = `(?:dark|pale|light|old|ancient|aged|antique|weathered|worn|weather-?beaten|time-?worn|eroded|crumbling|cracked|chipped|pitted|scratched|scuffed|battered|dented|dirty|dusty|sooty|scorched|charred|burnt|stained|streaked|speckled|spotted|mottled|veined|cloudy|banded|mossy|moss-(?:stained|covered|grown)|lichen-(?:covered|stained)|rusty|rusted|corroded|tarnished|oxidi[sz]ed|patinated|verdigris(?:ed)?|polished|glossy|shiny|matte?|satin|brushed|hammered|beaten|forged|smooth|rough|rough-?hewn|raw|bare|bleached|varnished|waxed|oiled|lacquered|knotty|gnarled|wet|damp|frosted|frozen|glazed|unglazed)`
)

// stuffAt is a stuff named somewhere in some words.
type stuffAt struct {
	*aStuff
	from, to int
	own      bool // it's what the thing itself is of, and not something at it
}

// stuffsIn finds what stuffs some words name, and where.
func stuffsIn(text string) (found []stuffAt) {
	for _, m := range stuffFind().FindAllStringSubmatchIndex(text, -1) {
		for i := range stuffs {
			if m[2*i+2] < 0 {
				continue
			}
			after := text[m[1]:]
			if not := notOfItRe[stuffs[i].name]; !aColourOnlyRe.MatchString(after) && (not == nil || !not.MatchString(after)) {
				found = append(found, stuffAt{aStuff: &stuffs[i], from: m[0], to: m[1]})
			}
			break
		}
	}
	return found
}

// pieceOf is the piece of a look that a place is in, between commas and the like, and where it begins.
func pieceOf(look string, at int) (piece string, from int) {
	from = strings.LastIndexAny(look[:at], ",;:.(") + 1
	to := strings.IndexAny(look[at:], ",;:.)")
	if to < 0 {
		to = len(look) - at
	}
	return look[from : at+to], from
}

// itselfIn is how far the words are about the thing itself, before what's on it, under it or with it.
func itselfIn(words string) string {
	joined := howRe.ReplaceAllStringFunc(words, func(w string) string { return strings.ReplaceAll(w, " and ", "_and_") }) // "green and white marble"
	if i := elsewhereRe.FindStringIndex(joined); i != nil {
		return words[:i[0]]
	}
	return words
}

// stuffOfThing reads what a thing is made of from how it's said to look. ok is false when nothing says.
func stuffOfThing(look string) (m itsStuff, ok bool) {
	look = strings.Join(strings.Fields(look), " ")
	for range 3 {
		look = beforeNounRe.ReplaceAllString(look, "$1 $2$3")
	}
	found := stuffsIn(look)
	for i := range found {
		f := &found[i]
		piece, from := pieceOf(look, f.from)
		before, after := piece[:f.from-from], piece[f.to-from:]
		switch about := itselfIn(before); {
		case from == 0 && about == before: // "an old iron gate"
			f.own = true
		case from == 0: // "a shrine in black marble", "a throne carved from obsidian"
			of := ofItRe.FindStringIndex(before)
			f.own = of != nil && itselfIn(before[:of[0]]) == before[:of[0]]
		default: // a piece that says only this: "…, weathered white marble", "…, carved stone with grey streaks"
			rest := howRe.ReplaceAllString(before+" "+spotsRe.ReplaceAllString(after, " "), " ")
			f.own = strings.Trim(onlyItsRe.ReplaceAllString(fillerRe.ReplaceAllString(rest, " "), " "), " -") == ""
		}
	}
	var main *stuffAt
	for i := range found {
		if f := &found[i]; f.own && (main == nil || main.kind && !f.kind && f.kin == main.kin) {
			main = f
		}
	}
	if main == nil {
		for i := range stuffs { // its name says it; whoever asked didn't
			if re := impliedRe[stuffs[i].name]; re != nil {
				if at := re.FindStringIndex(itselfIn(look)); at != nil {
					m.aStuff = stuffs[i]
					m.words = stuffWords(look, &stuffAt{aStuff: &stuffs[i], from: at[0], to: at[1]})
					return m, true
				}
			}
		}
		return m, false
	}
	if main.kin == kinClear {
		return m, false
	}
	m.aStuff, m.all = *main.aStuff, true
	for _, f := range found { // something of another stuff
		if f.kin != main.kin || f.kin == kinOther && f.name != main.name || !f.kind && !main.kind && f.name != main.name {
			m.all = false
		}
	}
	if patternRe.MatchString(look) || moreRe.MatchString(look) || shinesRe.MatchString(look) {
		m.all = false
	}
	if main.kind && main.kin != kinStone && !carvedRe.MatchString(look) && !strings.Contains(strings.ToLower(look), "carved") {
		m.all = false // a wooden table, a metal door: put together of planks and plates, which its paint shows
	}
	if slices.Contains(partly, main.name) && !carvedRe.MatchString(look) && !madeOfRe.MatchString(look[:main.from]) {
		m.all = false
	}
	m.words = stuffWords(look, main)
	return m, true
}

// stuffWords are how a stuff looks, from the words of a thing that's of it: its colour, age and finish, and what's on it.
func stuffWords(look string, s *stuffAt) string {
	var how, on []string
	for i, piece := range strings.FieldsFunc(look, func(r rune) bool { return strings.ContainsRune(",;:.()", r) }) {
		rest := ""
		from := 0
		for _, x := range spotsRe.FindAllStringSubmatchIndex(piece, -1) {
			if strings.HasPrefix(piece[x[1]:], "-") { // "moss-stained" is a word for how it looks
				continue
			}
			if w := strings.ToLower(piece[x[2]:x[3]]); len(on) < 2 && !slices.Contains(on, w) {
				on = append(on, w)
			}
			rest, from = rest+piece[from:x[0]]+" ", x[1]
		}
		rest += piece[from:]
		about := itselfIn(rest)
		if only := fillerRe.ReplaceAllString(howRe.ReplaceAllString(rest, " "), " "); strings.TrimSpace(only) == "" { // "…, old and cracked"
			about = rest
		}
		left := onlyItsRe.ReplaceAllString(fillerRe.ReplaceAllString(howRe.ReplaceAllString(about, " "), " "), " ")
		if i > 0 && len(stuffsIn(about)) == 0 && strings.Trim(left, " -") != "" { // about a part of it: "worn edges"
			continue
		}
		for _, w := range howRe.FindAllString(about, -1) {
			if w = strings.ToLower(w); len(how) < 5 && !slices.ContainsFunc(how, func(h string) bool { return strings.Contains(h, w) }) {
				how = append(slices.DeleteFunc(how, func(h string) bool { return strings.Contains(w, h) }), w)
			}
		}
	}
	name := s.name
	if name == "iron" && strings.Contains(strings.ToLower(look), "wrought") {
		name = "wrought iron"
	}
	out := strings.TrimSpace(strings.Join(how, " ") + " " + name)
	if len(on) > 0 {
		out += " with " + andList(on)
	}
	return out
}

// stuffNamed is what's known of a stuff that somebody asked for in words of their own ("rusty iron", "green lava").
func stuffNamed(words string) itsStuff {
	words = strings.Join(strings.Fields(strings.Trim(words, " .,;:!?\"'`“”")), " ")
	m := itsStuff{aStuff: anyStuff, words: strings.ToLower(words), all: true}
	found := stuffsIn(words)
	for i := range found {
		if f := found[i]; m.name == "" || m.kind && !f.kind && f.kin == m.kin {
			m.aStuff = *f.aStuff
		}
	}
	return m
}

// severalIn says whether a material's words name stuffs of more than one sort: "wood and iron".
func severalIn(words string) bool {
	found := stuffsIn(words)
	return slices.ContainsFunc(found, func(f stuffAt) bool {
		return f.kin != found[0].kin || f.kin == kinOther && f.name != found[0].name
	})
}

// covers says whether something of the stuff that of names is what was asked for: the same, however it's said. One that's
// said by its name alone looks as it usually does: "marble" is had with white marble, and white marble with one that was
// made as "marble", but neither with black.
func (m itsStuff) covers(of string) bool {
	if of == "" {
		return false
	}
	o := stuffNamed(of)
	if m.key() == o.key() {
		return true
	}
	if m.name == "" || m.name != o.name {
		return false
	}
	within := func(said itsStuff, usual string) bool {
		all := strings.Fields(itsStuff{aStuff: m.aStuff, words: usual}.key())
		return !slices.ContainsFunc(strings.Fields(said.key()), func(w string) bool { return !slices.Contains(all, w) })
	}
	switch strings.ToLower(m.name) {
	case m.key():
		return within(o, m.usual)
	case o.key(): // without what's on it: "white marble with soft grey veins" is no grey marble
		short, _, _ := strings.Cut(m.usual, " with ")
		return within(m, short)
	}
	return false
}

// key is what a stuff is known by, however it's said: "marble, white" is "white marble".
func (m itsStuff) key() string {
	words := strings.FieldsFunc(strings.ToLower(m.words), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) })
	words = slices.DeleteFunc(words, func(w string) bool {
		return fillerRe.MatchString(w) || slices.Contains([]string{"solid", "real", "pure", "plain", "very", "made", "carved", "surface", "material", "texture", "looking", "like", "wood", "stone"}, w) && w != m.name
	})
	slices.Sort(words)
	return strings.Join(slices.Compact(words), " ")
}

// surfaceAsked is how a stuff's surface is asked for: by its own words, or as it usually looks when they say no more than
// its name, and what a surface of it is like.
func (m itsStuff) surfaceAsked() string {
	words := m.words
	if m.usual != "" && m.key() == strings.ToLower(m.name) {
		words = m.usual
	}
	return words + ", " + m.ask
}

// coat is a made surface as it's laid on a thing of this stuff.
func (m itsStuff) coat(colour []byte, also []assetFile, every float64) (c coat, ok bool) {
	c = coat{Name: m.words, Colour: colour, Every: every, Metal: m.metal, Matt: m.matt, Rusts: m.rusts, Dark: m.dark, Grain: m.grain}
	for _, f := range also {
		switch f.End {
		case reliefEnd:
			c.Relief = f.Data
		case roughEnd:
			c.Rough = f.Data
		}
	}
	if c.Name == "" {
		c.Name = "surface"
	}
	return c, len(c.Colour) > 0 && len(c.Relief) > 0 && len(c.Rough) > 0
}

// livingThing says whether what's asked for is somebody or an animal, and not a statue of one: those keep their paint.
func livingThing(a assetAsk) bool {
	what := itself(a)
	return a.Kind == kindCharacter || !carvedRe.MatchString(what) && (beastRe.MatchString(what) || livingRe.MatchString(what)) && !stuffBefore(what)
}

// stuffBefore says whether a living thing's name has a stuff right before it: a bronze lion is a statue.
func stuffBefore(what string) bool {
	for _, f := range stuffsIn(what) {
		if rest := strings.TrimSpace(what[f.to:]); f.kin != kinClear && rest != "" && (beastRe.MatchString(firstWords(rest, 2)) || livingRe.MatchString(firstWords(rest, 2))) {
			return true
		}
	}
	return false
}

func firstWords(s string, n int) string {
	w := strings.Fields(s)
	return strings.Join(w[:min(n, len(w))], " ")
}
