package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Facts by the others. When one computer builds a page, an app or a game about real things, the person's other computers look up the
// facts for it on the web meanwhile: the heights of ten mountains, the dates of sixteen earthquakes, each value with the page it stands
// on. (The user's yes to that, Dec 31 2026: "The Studio builds while the others look up facts on the web for it.") That day one model
// alone had built a globe of sixteen earthquakes and eruptions, and six of them had never happened. It had read the right lists. Then its
// window was full, all it had read was taken out, and it wrote the events from memory.
//
// The chat's own model gets one short question first: what should be looked up (hydraFactsWords)? Each list then is a table of Hydra's own
// (hydra_table.go), in a chat that shows only through this reply. Its rows go into facts.js beside the page, which reads them as it runs
// (hydra_facts_out.go): so nobody types them over, and none is lost when a window fills. With nobody else there, off the web, in a chat
// without tools or with Hydra off all is as it was before, and nobody is asked anything.
//
// Who calls what:
//
//	hydraTakes (hydra_lead.go)           looksUp, once it's clear that one computer writes the reply
//	a table (hydra_table.go)             plans with its columns, brings with its rows, time
//	the reply (hydra_facts_reply.go)     line with the message, back with a tool's result, before the person gets its page, left and note at its
//	                                     end, ends whatever became of it; and now for the panel under it

// hydraFactsWords asks what to look up. It was tried with 115 real messages on Dec 31 2026: lists came for 19 of the 20 pages that needed some, and for
// none of 86 that didn't. That holds for these words and with what a program sees to: wantsFacts before it's asked, and factsIn with the answer.
const hydraFactsWords = `Somebody's request is below. When it asks for a web page, an app, a game or a 3D scene, one computer builds that, and several others can look up facts for it on the web meanwhile, each value with the page it stands on. Say what they should look up.

It's for lists of things that really exist, with the same few facts about each, which will be shown, drawn, sorted or compared in what's built: places, people, events, machines, buildings, works, animals, companies, and also the gods and creatures of old myths.

Answer with this JSON and nothing else, in this order:
{"builds": "a page with lighthouses to compare", "words": "the 12 tallest lighthouses in the world with their real heights", "lists": [{"name": "lighthouses", "ask": "A table of the 12 tallest lighthouses in the world: country, height in meters, the year it was first lit, what it's built of."}]}

- "builds" is what's to be built, in a few words. When the request wants something else than a page, an app, a game or a 3D scene, like an answer, a text, a table, a plan or a picture, it's "nothing", "words" is "" and "lists" is [].
- "words" are the words of the request that want real facts shown, copied exactly as they stand there. Real facts are what somebody could look up and find wrong: a figure, a date, a name, a result. Things that only have to look right, like the plants in a greenhouse, a gate in a garden or the machines in an old factory, are no such words, and neither is what the game or the page makes up. When there are no such words, it's "", and "lists" is [].
- "ask" is for somebody who doesn't know the request. It says which things, how many of them, and the three to eight facts about each that what's built needs most. Take the number from the request. If it gives none, take as many as it needs, 12 at most. Write it in the language of the request.
- If it's clear which things are meant, name every one of them in "ask". If that has to be found out first, like the newest, the largest or last year's, say how many there should be and what they have to be.
- Things that need different facts are two lists. Two is the most, and the one that's needed most comes first.
- "name" is one plain English word for the things, in small letters.
- Leave out what's made up for this request, like the price of a ticket to a festival that doesn't exist or how strong a card in a game is. Leave out links and places on a map as well: those come by themselves.
- "lists" is [] as well when fewer than five real things are in it.

The request:
%s`

const (
	factsTokens = 400 // its answer's
	factsLists  = 2   // at most: one answer had four
)

// What's shown or played, in the seven languages that Chimera knows by their words (hydra_pile_tongue.go): a page, what only a page or the like can be, and the rest.
// Only what means one of them: "a museum" is built, and "the ten most visited museums" are asked about.
const (
	factsPages = `(?:(?:web|home|landing|start|internet)[- ]?)?page|(?:web[- ]?)?site|(?:(?:web|internet|start)[- ]?)?seite|homepage|p[aá]gina|s[ií]tio|una web|sito|(?:(?:web|home)[- ]?)?pagina`
	factsSure  = `three[-. ]?js|web-?gl|html5?|interacti(?:ve|f|fs)|interaktiv\pL*|interactiv[oa]s?|interattiv[oaei]|interativ[oa]s?`
	factsElse  = `3[- ]?d|(?:three|3)[- ]dimensional|(?:web[- ]?)?app|browser|dashboard|globe|atlas|simulator|viewer|showroom|museum|scene|game|map|explorer|simulation|visuali[sz](?:ation|er)|exhibition|exhibit` +
		`|(?:(?:browser|video|computer|lern|quiz|karten|brett|strategie|rate)[- ]?)?spiel|(?:(?:welt|land|stadt|stern|sternen|see)[- ]?)?karte|(?:welt|erd)kugel|globus|szene|betrachter|ausstellung|visualisierung` +
		`|appli|application|jeu|carte|mappemonde|planisphère|tableau de bord|explorateur|simulateur|musée|visionneuse|scène|navigateur|exposition` +
		`|aplicaci[oó]n|aplicativo|aplicação|(?:v[ií]deo)?(?:juego|jogo)|globo|mapa|mapamundi|mapa-?m[uú]ndi|panel|painel|explorador|simulador|simulaci[oó]n|simulação|museo|museu|visor|visualizador|escena|cena|navegador|exposici[oó]n|exposição` +
		`|applicazione|(?:video)?gioco|mappa|mappamondo|cruscotto|esploratore|simulatore|simulazione|atlante|visualizzatore|scena` +
		`|spel(?:letje)?|(?:(?:wereld|land)[- ]?)?kaart|wereldbol|verkenner|simulatie|sc[eè]ne|tentoonstelling`
)

// factsShownRe is a word for any of it. Without one nobody is asked, so a letter or a report doesn't wait for one more question.
var factsPageRe, factsSureRe, factsShownRe = gameWords(factsPages), gameWords(factsSure), gameWords(factsPages, factsSure, factsElse)

// factsAskedRe is how a question begins, which wants an answer and no page.
var factsAskedRe = regexp.MustCompile(`(?i)^[^\pL\pN]*(?:how|what|why|which|when|where|who|whose|is|are|was|were|does|did|wie|warum|welche[nmrs]?|wann|wo|wer|ist|sind|gibt|comment|pourquoi|quel(?:le)?s?|est-ce|combien|qui|où` +
	`|c[oó]mo|por qu[eé]|cu[aá]l(?:es)?|qu[eé]|cu[aá]nt[oa]s|quién|dónde|qual|quais|quant[oa]s|quem|onde|perché|quale|quali|quant[ie]|chi|dove|hoe|wat|welke?|waarom|wanneer|waar)(?:$|[^\pL\pN])`)

// factsFileRe is a wish for all in one file, which a page with its facts beside it isn't. (What's said of files in English fromOneHand knows.)
var factsFileRe = gameWords(`self[- ]?contained`, `(?:single|one|stand-?alone)[- ]html5?|stand-?alone (?:web ?)?page|(?:einzigen?|einzelnen?|un seul|une seule|un solo|una sola|um único|uma única|um só|uma só|één) html`, `datei(?:en)?|fichiers?|archivos?|ficheros?|arquivos?|ficheiros?|bestand(?:en)?`)

// factsApartRe is what no browser shows: a scene in Blender, a print. (Games for other programs gameElsewhereRe knows.)
var factsApartRe = gameWords(`blender|(?:unity|unreal) (?:scene|level|world|map)|stl`, `3[- ]?d[- ]?(?:print(?:s|ed|er|ers|ing)?|druck\pL*)|(?:impression|impresi[oó]n|impressão|stampa) 3d`)

// wantsFacts is whether a message may want something built that shows facts, as far as a program can say.
func wantsFacts(message string) bool {
	return mayBeMore(message) && factsShownRe.MatchString(message) && !slices.ContainsFunc([]*regexp.Regexp{factsAskedRe, factsFileRe, factsApartRe, gameElsewhereRe}, func(re *regexp.Regexp) bool { return re.MatchString(message) })
}

// factsBuilt is whether a message asked for what a model says is built. Of a list or a question it makes "a page with the ten largest cities to compare" itself: of the 86
// messages that wanted none twelve became one. So where that's first of all a page, the message has to speak of one.
func factsBuilt(builds, message string) bool {
	shown, page := factsShownRe.FindStringSubmatchIndex(builds), factsPageRe.FindStringSubmatchIndex(builds)
	return shown != nil && (page == nil || page[2] > shown[2] || factsPageRe.MatchString(message) || factsSureRe.MatchString(message))
}

// factAsk is one list to look up, in the model's words.
type factAsk struct{ name, ask string }

// factsIn reads what should be looked up. None, when it isn't a page or the like that's built, or the words that are said to want facts aren't the
// message's: a model that makes those up makes up the things as well.
func factsIn(answer, message string) (asks []factAsk) {
	var a struct {
		Builds, Words string
		Lists         []struct{ Name, Ask string }
	}
	if !readJSONOf(answer, &a) || !factsStand(a.Words, message) || !factsBuilt(a.Builds, message) {
		return nil
	}
	for _, x := range a.Lists[:min(len(a.Lists), factsLists)] {
		if ask := factNamed(strings.TrimSpace(x.Ask)); ask != "" {
			asks = append(asks, factAsk{firstOf(shortLine(strings.ToLower(strings.TrimSpace(x.Name)), 40), "things"), ask})
		}
	}
	return asks
}

// factNamed has the things that an ask names stand between commas, since that's where a table cuts such a list (ownThings): of "…, and Vinson Massif—plus K2, Annapurna I" two mountains had
// one row, and for "Puncak Jaya / Carstensz Pyramid" no page was found (Jan 1 2027).
func factNamed(ask string) string {
	return factItemRe.ReplaceAllStringFunc(factPlusRe.ReplaceAllString(ask, ", "), func(item string) string {
		if m := factSlashRe.FindStringSubmatch(item); m != nil {
			return m[1] + " (" + m[2] + ")" + m[3]
		}
		return item
	})
}

var (
	factPlusRe  = regexp.MustCompile(`,?\s*[–—]\s*(?:plus|and|as well as|und|sowie|et|y|e|en)\s+|,?\s+plus\s+`)
	factItemRe  = regexp.MustCompile(`[^,;:()–—\n]+`)
	factSlashRe = regexp.MustCompile(`^(\s*(?:(?:and|und|et|y|e|en)\s+)?\p{Lu}[^/]*?)\s+/\s+(\p{Lu}[^/]*?)((?:\s+(?:and|und|et|y|e|en)\s[^/]*)?[\s.]*)$`) // one thing by two names: of "Tokyo / Osaka / Kyoto" each is one
)

var factsWordRe = regexp.MustCompile(`\pL+|\pN+`)

// factsStand is whether six in ten of the words that were copied out of a message stand in it, or more: those of four letters or more, and the
// numbers. One that begins as a word of the message does counts as there.
func factsStand(words, message string) bool {
	has, n, all := factsWordRe.FindAllString(strings.ToLower(message), -1), 0, 0
	for _, w := range factsWordRe.FindAllString(strings.ToLower(words), -1) {
		r := []rune(w)
		if len(r) < 4 && (w[0] < '0' || w[0] > '9') {
			continue
		}
		all++
		begins := string(r[:min(len(r), 5)])
		if slices.ContainsFunc(has, func(h string) bool { return strings.HasPrefix(h, begins) }) {
			n++
		}
	}
	return all > 0 && 10*n >= 6*all
}

// Tests shorten these.
var (
	factsTime = 15 * time.Minute // for all of it
	factsPlan = 90 * time.Second // until it's known which columns there are: so long the page isn't begun
	factsEnds = 3 * time.Second  // for what's there to be put into the file, once it's ended
)

// hydraFacts is what the person's other computers look up for a reply while it's written. Its methods do nothing for a reply that has none (nil).
type hydraFacts struct {
	g     *GenManager
	gen   *generation
	kit   toolKit // what the model that builds can do
	web   *tableWeb
	began time.Time
	until time.Time
	names []string // the other computers that were there as it began
	lists []*factsList
	begun bool // the reply's page was begun with them (factsBegin)

	mu    sync.Mutex
	has   map[string]*factsList // whose each computer is now, by its id,
	out   map[string]int        // and how many prompts it has there
	late  bool                  // the time was up before all of it was there,
	gone  bool                  // or none of the others had been there for too long,
	alone time.Time             // which has been so since then (zero: one is there)
	stood bool                  // the page is there, and its reply waits for the rows (waits)
	shut  bool                  // nothing goes into the file any more
	heard bool                  // the model that builds has been told that all of it is there,
	gave  bool                  // its tools know the links and the file,
	held  bool                  // and its page was held against the file, which is done once (before);
	was   string                // its answer until then, when it was sent back for it
	tells func()                // told whenever something changes, for whoever shows it (hears)

	filing sync.Mutex // the file, one version at a time (hydra_facts_out.go)
	folder func() (string, error)
	made   bool                // the chat had none before the file was made
	dir    string              // the chat's folder, once the file is in it,
	file   string              // the file's name there,
	sum    string              // what it held as it was written here last,
	kept   map[string][]string // and every row that was ever written, as it stood there, by its list and name
}

// factsList is one list of it: a table that's made for the page.
type factsList struct {
	f         *hydraFacts
	l         *hydraLead // leads its table,
	chat      string     // in this chat
	name, ask string
	key       string // FACTS has it by this
	began     time.Time
	ready     chan struct{} // closed once its columns are known,
	done      chan struct{} // and once it's over
	turn      nudge         // tells it that a computer may be free for it

	// with hydraFacts.mu held:
	planned   bool
	over      bool
	at        time.Time // when that was
	stopped   bool      // it ended before its table was done
	asked     bool      // another computer was asked about its things, and not only about its columns,
	heard     bool      // and one has answered
	naught    string    // why nothing came of it
	about     string    // what a row is, as a sentence
	most      int       // how many were asked for, 0: nobody said
	cols      []factCol
	rows      []factRow
	full, all int            // values that are there, and that there could be
	late      []string       // what else came up for it, and nobody got to read about
	first     []string       // which of them to hold against another page, and what's missing for want of a figure
	who       map[string]int // the computers that worked for it, and how often each was asked

	where map[string]*factPlace // where its things are, by their articles: its table alone looks at it (placesOf)
}

// ---------- from the message to the lists ----------

// others is the computers that could look something up while this one builds. This one may be among those that take part as one that lends.
func (l *hydraLead) others() []hydraLane {
	own := l.app.config().DeviceID
	return slices.DeleteFunc(slices.Clone(l.lanes()), func(on hydraLane) bool { return l.idOf(on) == own })
}

// mayLookUp is whether facts may be looked up for a message that one computer does, as far as a program can say. Its model has to write files with
// its tools, and hears with them of what has come. The message has to stand by itself, since only such were tried: what "these cities" are
// only the chat before it says.
func (l *hydraLead) mayLookUp(gen *generation, s *Session) bool {
	kit, now := kitOf(s.Start), *s
	if itsOwnFolder(s) { // a reply that's written again has the one that was made for it, and nobody has put anything there
		now.Folder = ""
	}
	return (gen.tools != nil || l.onEngine()) && kit.set >= toolSetFacts && kit.has("write_file") && !l.req.Orchestra &&
		!l.req.NoWeb && !s.NoWeb && l.app.webOn() &&
		l.before == "" && wantsFacts(l.goal) && l.fromOneHand(gen, &now) == "" && l.filed == "" && len(l.others()) > 0
}

// itsOwnFolder is whether a chat's folder is the one that Chimera made for it (folderMaker), and not one that the person picked. In a chat from before it was kept the name tells.
func itsOwnFolder(s *Session) bool {
	home, err := os.UserHomeDir()
	in := filepath.Dir(s.Folder)
	return err == nil && (in == filepath.Join(home, "Documents", "Chimera") || in == filepath.Join(home, "Chimera")) && (s.OwnFolder || strings.HasPrefix(filepath.Base(s.Folder), folderNameFrom(s.Title)))
}

// looksUp has the other computers look up what the page needs that a message asks for. It comes back once their columns are known, when the page can be
// written for them. nil: there's nothing to look up, nobody to do it, or nobody could say in time what goes into it. Then all is as without it.
func (g *GenManager) looksUp(ctx context.Context, gen *generation, l *hydraLead, s *Session, m hydraMessage) *hydraFacts {
	if !l.mayLookUp(gen, s) {
		return nil
	}
	gen.emit(genEvent{Type: "status", Reason: "Seeing whether your other computers can look something up for it…"})
	asks := l.asksFacts(ctx, gen, m)
	if len(asks) == 0 || ctx.Err() != nil {
		return nil
	}
	now := time.Now()
	f := &hydraFacts{g: g, gen: gen, kit: kitOf(s.Start), web: newTableWeb(l), began: now, until: now.Add(factsTime), has: map[string]*factsList{}, out: map[string]int{}, folder: g.folderMaker(gen, s), made: s.Folder == ""}
	if s.Folder != "" { // the one it had the first time
		f.folder = func() (string, error) { return s.Folder, os.MkdirAll(s.Folder, 0o755) }
	}
	for _, on := range l.others() {
		if !slices.Contains(f.names, on.name) {
			f.names = append(f.names, on.name)
		}
	}
	taken, names := map[string]bool{}, []string{}
	for _, x := range asks {
		f.web.goal += "\n" + x.ask // what's in it may be searched for: whoever wrote it had only the message, and not the person's name or their computers'
		f.lists = append(f.lists, &factsList{f: f, name: x.name, ask: x.ask, key: factKey(x.name, "things", taken), began: now, ready: make(chan struct{}), done: make(chan struct{}), who: map[string]int{}, where: map[string]*factPlace{}})
		names = append(names, x.name)
	}
	gen.emit(genEvent{Type: "status", Reason: "Your other computers are getting ready to look up: " + strings.Join(names, ", ") + "…"})
	for _, x := range f.lists {
		if err := x.begins(l, s); err != nil {
			log.Printf("hydra: %s couldn't be looked up for a page: %v", x.name, err)
			x.ends(hydraEnd{Why: "its chat couldn't be written"})
		}
	}
	time.AfterFunc(factsTime, f.timeUp)
	wait, stop := context.WithTimeout(ctx, factsPlan)
	defer stop()
	for _, x := range f.lists {
		select {
		case <-x.ready:
		case <-x.done:
		case <-wait.Done():
		}
	}
	if f.pageBegins() && ctx.Err() == nil {
		return f
	}
	f.made = f.made && ctx.Err() != nil // a reply that goes on without them may be using that folder by now
	f.undone()
	return nil
}

// asksFacts asks the chat's own model what should be looked up, with thinking off. None, when it gives no clear answer.
func (l *hydraLead) asksFacts(ctx context.Context, gen *generation, m hydraMessage) []factAsk {
	question := fmt.Sprintf(hydraFactsWords, truncate(l.goal, 12_000))
	ask, over := l.asking(ctx, gen, m, estimateTokens(question)+1024)
	if ask == nil {
		return nil
	}
	defer over()
	said, ok := ask(submitReq{Messages: []ChatMessage{{Role: "user", Content: question}}, Options: map[string]any{"num_predict": factsTokens, "temperature": 0}})
	if !ok {
		return nil
	}
	return factsIn(said, l.goal)
}

// begins has a list's table begun, as becomesRun does, in a chat of its own. That one is kept as a step of the reply's chat: the list of chats leaves it
// out, and its folder goes where those of all steps are.
func (x *factsList) begins(lead *hydraLead, s *Session) error {
	f, a := x.f, x.f.g.app
	chat, way := a.sessions.New(), hydraTableWay()
	l := a.newHydraLead(chat.ID, chatReq{Model: lead.req.Model, Target: lead.req.Target, Here: lead.req.Here, Private: lead.req.Private}, x.ask)
	l.waits, l.web, l.noNote, l.began = x, f.web, s.NoNotes, x.began
	there, send := l.lanes, l.send
	l.lanes = func() []hydraLane { return f.free(x.share(there())) }
	l.send = func(ctx context.Context, on hydraLane, q hydraPrompt) (hydraSaid, error) {
		if !x.takes(on) {
			return hydraSaid{Chat: q.Chat}, errHydraAway // it works for the other list now
		}
		defer x.gives(on)
		x.hears(on, q, false)
		said, err := send(ctx, on, q)
		if err == nil {
			x.hears(on, q, true)
		}
		return said, err
	}
	x.l, x.chat = l, chat.ID
	way.work = func(l *hydraLead) (end hydraEnd) {
		end = hydraEnd{Why: "something in it broke off"}
		defer func() { x.ends(end) }() // also when something did
		x.waitsTurn()
		end = l.aTable()
		return end
	}
	run := &LongRun{Hydra: true, Kind: "hydra-" + way.id, Title: way.name, State: "working", Began: x.began, Phases: way.phases(l), Web: way.web}
	a.runTimes().usual(run.Kind, run.Phases)
	chat.Title, chat.Named, chat.StepOf = "Facts: "+x.name, true, s.ID
	chat.Messages = []SessionMessage{{Role: "user", Content: x.ask, At: x.began}, {Role: "assistant", At: x.began, LongRun: run}}
	a.startOlder(chat, x.began)
	a.hydraGoing.Store(chat.ID, l) // before anybody reads the chat (becomesRun)
	if err := a.sessions.Save(chat); err != nil {
		a.hydraGoing.Delete(chat.ID)
		l.stop()
		return err
	}
	go func() {
		defer hydraNet("what's looked up for a page", nil)
		l.lead(way)
	}()
	return nil
}

// pageBegins gives up the lists whose columns nobody could say yet, and has this computer for the page alone from here on. false: that's all of them. (One
// that's over already counts: its model hears with its first tool's result what came of it.)
func (f *hydraFacts) pageBegins() (some bool) {
	for _, x := range f.lists {
		f.mu.Lock()
		if f.file == "" { // the chat's folder isn't there yet (macOS may be asking about it), so nobody can say where the page finds them
			x.planned = false
		}
		late := !x.planned && x.endsLocked(hydraEnd{Why: "nobody could say in time what goes into it"}) // at once: its columns may come this very moment
		some = some || x.planned
		f.mu.Unlock()
		if late {
			_ = f.g.app.stopRun(x.chat)
			f.turns()
		}
	}
	own := f.g.app.config().DeviceID
	for end := time.Now().Add(hydraLetsGo); time.Now().Before(end); time.Sleep(10 * time.Millisecond) { // a prompt that was called off here
		f.mu.Lock()
		n := f.out[own]
		f.mu.Unlock()
		if n == 0 {
			break
		}
	}
	return some
}

// undone ends it and leaves nothing of it, neither the file, with the folder that was made for it, nor the lists' chats: the reply is written as if there had been none, or was stopped before it began.
func (f *hydraFacts) undone() {
	if f == nil {
		return
	}
	f.ends()
	go func() {
		defer hydraNet("what wasn't looked up for a page", nil)
		f.takesBack()
		for _, x := range f.lists {
			if err := f.g.app.deleteChat(x.chat); err != nil {
				log.Printf("hydra: the chat of a list that wasn't looked up couldn't be deleted: %v", err)
			}
		}
	}()
}

// ---------- who works for which list ----------

// free is a list's computers without those that are at a picture or a 3D model for this reply, as long as it has another one to look things up.
func (f *hydraFacts) free(mine []hydraLane) []hydraLane {
	f.gen.mu.Lock()
	makers := slices.Clone(f.gen.helpers.makers)
	f.gen.mu.Unlock()
	own := f.g.app.config().DeviceID
	free := slices.DeleteFunc(slices.Clone(mine), func(on hydraLane) bool {
		return slices.ContainsFunc(makers, func(m makerNow) bool { return m.Doing != "" && m.On == on.name })
	})
	if slices.ContainsFunc(free, func(on hydraLane) bool { return !on.here && on.device != own }) {
		return free
	}
	return mine
}

// share is which of the computers that are there work for this list now. None ever does for two at once: each list has its own places at it
// (hydraShare), so it would get twice what it can take, and whoever then says nothing for a minute counts as silent. While both lists are
// going each has every second one, and all of them once the other is over. With only one, they go one after the other. This computer helps to
// say what goes into them, as long as the page isn't begun: its model has nothing else to do then, and knows best.
func (x *factsList) share(there []hydraLane) []hydraLane {
	f, own := x.f, x.f.g.app.config().DeviceID
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case slices.ContainsFunc(there, func(on hydraLane) bool { return x.l.idOf(on) != own }):
		f.alone = time.Time{}
	case f.alone.IsZero():
		f.alone = time.Now()
	case time.Since(f.alone)+2*hydraLook > hydraNobody && !f.gone && x.planned: // each step of a table waits as long for somebody (so this comes first), one after another, and its page would be held up for all of that
		f.gone = true
		go f.ends()
	}
	ids := map[string]bool{}
	for _, on := range there {
		ids[x.l.idOf(on)] = true
	}
	for id, y := range f.has {
		if f.out[id] == 0 && (y.over || !ids[id]) {
			delete(f.has, id)
		}
	}
	for _, on := range there {
		if id := x.l.idOf(on); f.has[id] == nil {
			if y := f.nextLocked(id, own); y != nil {
				f.has[id] = y
			}
		}
	}
	some, read := f.sharedLocked(own)
	for _, y := range f.lists {
		for _, on := range there {
			if id := x.l.idOf(on); !y.over && !some[y] && id != own && f.out[id] == 0 && read[f.has[id]] > 1 { // its only one has left: it gets one of the other's
				f.has[id] = y
				break
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(there), func(on hydraLane) bool { return f.has[x.l.idOf(on)] != x })
}

// nextLocked is the list that a free computer goes to: one that nobody is there for to say what goes into it, else the one that has the fewest to read
// with, which this computer (own) isn't, and of two alike the one that's needed most.
func (f *hydraFacts) nextLocked(id, own string) (to *factsList) {
	some, read := f.sharedLocked(own)
	waits := func(y *factsList) bool { return !y.planned && !some[y] }
	for _, y := range f.lists {
		if y.over || id == own && y.planned {
			continue
		}
		if to == nil || waits(y) && !waits(to) || waits(y) == waits(to) && read[y] < read[to] {
			to = y
		}
	}
	return to
}

// sharedLocked is which lists have a computer, and how many each has to read with.
func (f *hydraFacts) sharedLocked(own string) (some map[*factsList]bool, read map[*factsList]int) {
	some, read = map[*factsList]bool{}, map[*factsList]int{}
	for id, y := range f.has {
		if some[y] = true; id != own {
			read[y]++
		}
	}
	return some, read
}

// takes has a prompt of this list's go to a computer, unless that isn't the list's any more.
func (x *factsList) takes(on hydraLane) bool {
	f, id, own := x.f, x.l.idOf(on), x.f.g.app.config().DeviceID
	f.mu.Lock()
	if f.has[id] != x || x.over {
		f.mu.Unlock()
		return false
	}
	f.out[id]++
	isNew := false
	if id != own {
		x.who[on.name]++
		isNew = x.who[on.name] == 1
	}
	f.mu.Unlock()
	if isNew {
		f.tell()
	}
	return true
}

// hears takes that another computer is asked about the list's things, or has answered.
func (x *factsList) hears(on hydraLane, q hydraPrompt, answered bool) {
	if q.Phase == "columns" || x.l.idOf(on) == x.f.g.app.config().DeviceID {
		return
	}
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	x.asked, x.heard = true, x.heard || answered
}

func (x *factsList) gives(on hydraLane) {
	f := x.f
	f.mu.Lock()
	f.out[x.l.idOf(on)]--
	f.mu.Unlock()
	f.turns()
}

// factsGone is why nothing came of a list that nobody was there for, factsBusy of one that they were asked about and never answered.
const (
	factsGone = "no other computer was there for it any more"
	factsBusy = "none of the other computers got to answer"
)

// waitsTurn waits until a computer is there for the list. Once none has been there for a while, for the other list neither, it's over, as all else of Hydra's is then: its page would be held up for
// nobody.
func (x *factsList) waitsTurn() {
	for since := time.Now(); len(x.l.lanes()) == 0 && !x.l.stopped(); {
		if x.f.somebody() {
			since = time.Now()
		} else if time.Since(since) > hydraNobody {
			x.ends(hydraEnd{Why: factsGone})
			x.l.stop()
			return
		}
		select {
		case <-x.turn.C():
		case <-time.After(hydraLook): // one may have come
		case <-x.l.ctx.Done():
		}
	}
}

// somebody is whether a list has a computer, as last looked.
func (f *hydraFacts) somebody() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.has) > 0
}

// turns tells the lists that a computer may be free for them.
func (f *hydraFacts) turns() {
	for _, x := range f.lists {
		x.turn.give()
	}
}

// ---------- what its table says ----------

// plans takes the columns a list's table has, as soon as somebody has said them. From here on they stay as they are, since the page is written for them.
// The computers that helped are free again, and it comes back once the list has one to be read with.
func (x *factsList) plans(p *tablePlan) {
	f := x.f
	f.mu.Lock()
	if x.over { // given up meanwhile
		f.mu.Unlock()
		x.l.stop()
		return
	}
	x.about, x.most, x.cols = p.Row, p.many, factCols(p)
	if x.most == 0 && len(p.Listed) > 1 {
		x.most = len(p.ownThings())
	}
	x.planned = true
	for id, y := range f.has {
		if y == x && f.out[id] == 0 {
			delete(f.has, id)
		}
	}
	f.mu.Unlock()
	if err := f.write(); err != nil { // without the file there's nothing to build with
		log.Printf("hydra: the facts for a page couldn't be written: %v", err)
		f.mu.Lock()
		x.planned = false
		f.mu.Unlock()
		x.ends(hydraEnd{Why: "its file couldn't be written"})
		x.l.stop()
		return
	}
	close(x.ready)
	f.turns()
	f.tell()
	x.waitsTurn()
}

// time is how long a list's table may take: what's left of the time for all of them, and half of that where the other list still waits for this one's
// computer. The last of it is for what comes behind the rows (twins, looksOver).
func (x *factsList) time() time.Duration {
	f := x.f
	left := time.Until(f.until)
	f.mu.Lock()
	some, _ := f.sharedLocked("")
	for _, y := range f.lists {
		if y != x && !y.over && !some[y] {
			left /= 2
		}
	}
	f.mu.Unlock()
	return max(left-tableSaysTime, left/2)
}

// brings takes the rows that are there by now, each time a version of the table is written, and puts them into the file. out is what isn't in the table: where not so many were asked
// for, or not so many are there, its page has to hear of those nobody got to read about. The list looks whole without them.
func (x *factsList) brings(r *tableRun, in []*tableThing, out []tableLeft) {
	f := x.f
	in = r.sorted(in)
	rows, late := x.rowsOf(r, in), []string{}
	full, all := 0, len(rows)*len(x.cols)
	for _, row := range rows {
		full += len(x.cols) - len(row.not)
	}
	first := slices.Clone(r.first)
	for i := range first {
		first[i] = factSays(first[i]) // (they name the rows as the file does)
	}
	for _, t := range out {
		if (r.p.many == 0 || len(in) < r.p.many) && (t.why == tableNoTime || t.why == tableNoAnswer || strings.HasPrefix(t.why, tableUnlooked)) {
			late = append(late, t.name)
		}
	}
	f.mu.Lock()
	if f.shut { // it was ended, and this one took too long over its end
		f.mu.Unlock()
		return
	}
	x.about, x.rows, x.full, x.all, x.first, x.late = r.p.Row, rows, full, all, first, late
	f.mu.Unlock()
	if err := f.write(); err != nil {
		log.Printf("hydra: the facts for a page couldn't be written: %v", err) // the next version may be, and back says what isn't in it
	}
	f.tell()
}

// ends takes that a list is over, and why nothing came of it, if nothing did.
func (x *factsList) ends(end hydraEnd) {
	x.f.mu.Lock()
	now := x.endsLocked(end)
	x.f.mu.Unlock()
	if now {
		x.f.turns()
		x.f.tell()
	}
}

// endsLocked says whether it wasn't over yet.
func (x *factsList) endsLocked(end hydraEnd) bool {
	if x.over {
		return false
	}
	x.over, x.at, x.stopped = true, time.Now(), x.l != nil && x.l.stopped()
	if len(x.rows) == 0 {
		x.naught = lowerFirstWord(strings.TrimSuffix(strings.TrimPrefix(firstOf(end.Why, "nothing came of it"), "There's no table: "), "."))
		if x.f.gone {
			x.naught, x.stopped = factsGone, false
		} else if x.stopped {
			x.naught = map[bool]string{true: "the time was up", false: "it was stopped"}[x.f.late]
		} else if x.asked && !x.heard && end.Why != factsGone {
			x.naught = factsBusy
		}
	}
	close(x.done)
	return true
}

// ---------- how it stands ----------

// hears has somebody told whenever something changes: a list has its columns or more rows, somebody new works for it, or it's over (now).
func (f *hydraFacts) hears(tell func()) {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.tells = tell
	f.mu.Unlock()
	f.tell()
}

func (f *hydraFacts) tell() {
	f.mu.Lock()
	tell := f.tells
	f.mu.Unlock()
	if tell != nil {
		tell()
	}
}

// over is whether nothing is looked up any more: all of it is there, or it was ended.
func (f *hydraFacts) over() bool {
	if f == nil {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return !slices.ContainsFunc(f.lists, func(x *factsList) bool { return !x.over })
}

// wait waits until it's over, factsTime at the longest. false: whoever waits was called off before.
func (f *hydraFacts) wait(ctx context.Context) bool {
	if f != nil {
		for _, x := range f.lists {
			select {
			case <-x.done:
			case <-ctx.Done():
				return false
			}
		}
	}
	return ctx.Err() == nil
}

// timeUp ends it when it has taken too long. The reply goes on, and its model hears what there is.
func (f *hydraFacts) timeUp() {
	if !f.over() {
		f.mu.Lock()
		f.late = true
		f.mu.Unlock()
		f.ends()
	}
}

// ends ends what's still being looked up, when the reply it's for is over. What was there by then is in the file, and nothing goes into it after that. It's
// over then in any case: a list that doesn't come to its end holds nobody up, nor does a disk.
func (f *hydraFacts) ends() {
	if f == nil {
		return
	}
	a := f.g.app
	for _, x := range f.lists {
		f.mu.Lock()
		over := x.over // its table is done, and its chat is just being told so: stopped now it would say that it was stopped
		f.mu.Unlock()
		if !over && a.hydraLeads(x.chat) {
			if err := a.stopRun(x.chat); err != nil && !errors.Is(err, errRunOver) && !errors.Is(err, os.ErrNotExist) { // (deleted with its reply's chat)
				a.logRun(x.chat, err)
			}
		}
	}
	for end, i := time.Now().Add(factsEnds), 0; i < len(f.lists); i++ {
		a.hydraGone(f.lists[i].chat, time.Until(end))
	}
	last := f.filing.TryLock() // a version that's on its way is the last. (macOS may be asking about the folder just then, for as long as nobody answers.)
	for end := time.Now().Add(factsEnds); !last && time.Now().Before(end); last = f.filing.TryLock() {
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	f.shut = true
	f.mu.Unlock()
	if last {
		f.filing.Unlock()
	}
	for _, x := range f.lists {
		x.ends(hydraEnd{})
	}
}

// chats is the lists' own chats. They show nowhere but on the reply, so they're deleted with it.
func (f *hydraFacts) chats() (ids []string) {
	if f != nil {
		for _, x := range f.lists {
			ids = append(ids, x.chat)
		}
	}
	return ids
}

// factNow is a list as it stands, for a row in the panel under the reply.
type factNow struct {
	Key, Name string
	Chat      string   // all of it, with the words each value was taken from
	Who       []string // the computers that work for it, or did, the one that did most first
	State     string   // planning, waiting (for the other list's computer), working, done, nothing, stopped
	Says      string   // "9 rows so far", "67 of 80 values"
	Began     time.Time
	Ended     time.Time // zero while it's going
}

// now is how each list stands.
func (f *hydraFacts) now() (all []factNow) {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	some, _ := f.sharedLocked("")
	for _, x := range f.lists {
		n := factNow{Key: x.key, Name: x.name, Chat: x.chat, Who: x.whoLocked(), Began: x.began, Ended: x.at}
		values := fmt.Sprintf("%s of %s", fmtNum(x.full), countOf(x.all, "value", "values"))
		if len(x.late) > 0 {
			values += fmt.Sprintf(", %s more not looked up", fmtNum(len(x.late)))
		}
		switch {
		case x.over && len(x.rows) == 0:
			n.State, n.Says = map[bool]string{true: "stopped", false: "nothing"}[x.stopped], x.naught
		case x.over && x.stopped:
			n.State, n.Says = "stopped", values+", then "+f.whyLocked()
		case x.over:
			n.State, n.Says = "done", values
		case !x.planned:
			n.State, n.Says = "planning", "getting ready"
		case len(x.rows) > 0:
			n.State, n.Says = "working", countOf(len(x.rows), "row", "rows")+" so far"
		case some[x]:
			n.State, n.Says = "working", "looking things up"
		case len(some) > 0:
			n.State, n.Says = "waiting", "its turn comes after the other list"
		default:
			n.State, n.Says = "waiting", "no other computer is there for it just now"
		}
		all = append(all, n)
	}
	return all
}

// whyLocked is why lists ended that weren't done.
func (f *hydraFacts) whyLocked() string {
	switch {
	case f.gone:
		return "no other computer was there any more"
	case f.late:
		return "the time was up"
	}
	return "it was stopped"
}

func (x *factsList) whoLocked() (names []string) {
	for name := range x.who {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return 1000*(x.who[b]-x.who[a]) + strings.Compare(a, b) })
	return names
}

// why is the line on why one computer writes the reply, with what the others do meanwhile.
func (f *hydraFacts) why(one string) string {
	const others = "Your other computers look up the facts for it meanwhile."
	if one == "" {
		return others
	}
	return sentence(one) + " " + others
}
