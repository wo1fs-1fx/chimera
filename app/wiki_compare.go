package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A text held to the articles on what it's about. Two helpers that search the web were asked to check the entries on 44
// games: they confirmed each one's date and studio, and called every entry right, one with a mission that doesn't exist
// and one with a team from the wrong countries among them (Dec 24 2026). Those names stand in no article on these games, and
// that takes no model to see: each part of a text whose heading has an article of its own on Wikipedia is held to it, a
// whole book in seconds, and what isn't there is named.

const (
	heldLeast  = 4   // parts with an article of their own: with fewer the text is about something else
	heldMost   = 120 // parts that are looked at
	heldShort  = 160 // characters under a heading: fewer say too little
	heldAtOnce = 3
	heldTime   = 45 * time.Second
)

// articlesNamed and articleWords are how articles are found and read, heldGap the wait between two that have to be fetched
// (variables, for tests).
var (
	heldGap       = 100 * time.Millisecond
	articlesNamed = wikiArticles
	articleWords  = func(ctx context.Context, a *App, title string) (string, error) {
		p, err := a.webFetch(ctx, wikiPageURL(title))
		return p.Content, err
	}
)

var (
	heldNumberRe = regexp.MustCompile(`^(?:\d{1,3}[.):]|[-–•#])\s+`)
	heldYearRe   = regexp.MustCompile(`\b(?:1[89]|20)\d{2}\b`)
	heldParenRe  = regexp.MustCompile(`\s*\(((?:1[89]|20)\d{2})\)$`)
)

// heldPart is a part of a text: what it's about, by its heading, and the titles that would have an article on it.
type heldPart struct {
	name, text string
	titles     []string
}

// heldParts are the parts of a text whose headings may name a thing.
func heldParts(text string) (parts []heldPart) {
	begins := []rune(text)
	kind := pictureKindIn(string(begins[:min(len(begins), 6000)]))
	for _, s := range sectionsOf(text) {
		head := firstLine(s)
		n := len(mdHeadingRe.FindString(head))
		if n == 0 || len(s)-len(head) < heldShort || len(parts) == heldMost {
			continue
		}
		name := strings.Trim(heldNumberRe.ReplaceAllString(strings.TrimSpace(strings.Trim(head[n:], "*_ ")), ""), "*_ ")
		year := heldYearRe.FindString(s[len(head):min(len(s), len(head)+500)])
		if m := heldParenRe.FindStringSubmatch(name); m != nil {
			year, name = m[1], strings.TrimSuffix(name, m[0])
		}
		if len(name) < 3 || len(name) > 120 {
			continue
		}
		p := heldPart{name: name, text: s}
		if kind != nil && !strings.HasSuffix(name, ")") { // Wikipedia tells things of one name apart this way
			if year != "" {
				p.titles = append(p.titles, fmt.Sprintf("%s (%s %s)", name, year, kind.name))
			}
			p.titles = append(p.titles, fmt.Sprintf("%s (%s)", name, kind.name))
		}
		p.titles = append(p.titles, name)
		parts = append(parts, p)
	}
	return parts
}

// metOnline are the parts whose names have come from the web: this computer read them there in the last hours, or the chat
// had them from there before. Any other may be the person's own, a customer's name say, and nobody asked for those to go
// to Wikipedia.
func (ts *toolSet) metOnline(parts []heldPart) (met []heldPart) {
	var texts []string
	for _, m := range ts.chatBefore() {
		for _, r := range m.toolRounds() {
			for _, c := range r.Calls {
				if c.Web || slices.Contains(goesApart, c.Name) {
					var args any
					_ = json.Unmarshal(c.Args, &args)
					texts = append(append(texts, c.Result), stringsIn(args)...)
				}
			}
		}
	}
	webCache.Lock()
	for _, c := range webCache.m {
		if time.Since(c.at) < webCacheFor {
			texts = append(texts, c.page.Title, c.page.Content, string(c.raw))
			for _, r := range c.results {
				texts = append(texts, r.Title, r.Content)
			}
		}
	}
	webCache.Unlock()
	names := map[int]string{} // those not met yet
	for i, p := range parts {
		if n := squashed(p.name); n != "" {
			names[i] = n
		}
	}
	known := make([]bool, len(parts))
	for _, s := range texts {
		if len(names) == 0 {
			break
		}
		s = squashed(s)
		for i, n := range names {
			if strings.Contains(s, n) {
				known[i] = true
				delete(names, i)
			}
		}
	}
	for i, p := range parts {
		if known[i] {
			met = append(met, p)
		}
	}
	return met
}

// holdToArticles holds each part of a text that has an article of its own to that article: the names and figures that
// aren't in it, and how many of how many parts were held. prose: as lookFor takes it. mine: the person wants just this
// text checked, so any of its headings may be looked up. A part whose article lacks a third of all it names is about
// something else.
func (ts *toolSet) holdToArticles(ctx context.Context, text string, prose, mine bool) (found []saidClaim, held, of int) {
	parts := heldParts(text)
	if of = len(parts); of < heldLeast || ts.offline || ts.webForJobs() != "" {
		return nil, 0, of
	}
	if !mine {
		parts = ts.metOnline(parts)
	}
	if len(parts) < heldLeast {
		return nil, 0, of
	}
	ctx, cancel := context.WithTimeout(ctx, heldTime)
	defer cancel()
	var titles, names []string
	for _, p := range parts {
		titles, names = append(titles, p.titles...), append(names, p.name)
	}
	arts, err := articlesNamed(ctx, titles)
	if err != nil {
		log.Printf("articles: %v", err)
		return nil, 0, of
	}
	about := make([]string, len(parts)) // each part's article
	words := map[string]string{}
	var ask []string
	for i, p := range parts {
		for _, t := range p.titles {
			if a := arts[t]; a != nil && a.Props.Disambiguation == nil {
				if about[i] = a.Title; !slices.Contains(ask, a.Title) {
					ask = append(ask, a.Title)
				}
				break
			}
		}
	}
	if len(ask) < heldLeast {
		return nil, 0, of
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, heldAtOnce)
	for _, t := range ask {
		if pageAsRead(wikiPageURL(t)) == "" && ctx.Err() == nil {
			time.Sleep(heldGap)
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if w, err := articleWords(ctx, ts.app, t); err == nil {
				mu.Lock()
				words[t] = w
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	known := strings.Join(names, "\n") // what the other parts are about
	for i, p := range parts {
		w := words[about[i]]
		if w == "" {
			continue
		}
		missing, all := newStock(w, known).lookFor(p.text, prose)
		if len(missing)*3 > all {
			continue
		}
		held++
		found = append(found, missing...)
		ts.keepRead(w)
	}
	if held < heldLeast {
		return nil, 0, of
	}
	return found, held, of
}

const jobApart = "\n\nChimera held each part of the text that has an article of its own on Wikipedia to that article (%d of %d parts). These names and figures aren't in it:\n%s\n" +
	"Some are right and stand elsewhere, others were made up or belong to something else. Begin with them: look each up, and say of each whether it's right, what's right instead, or that nothing has it. " +
	"Then check what the text claims: a name that's in the article can still stand in a wrong sentence."

const docApart = "\n[Chimera: held each part of it that has an article of its own on Wikipedia to that article (%d of %d parts). These names and figures aren't in it:\n%s\n" +
	"Some will be right and stand elsewhere, others were made up or belong to something else. Look up the ones you aren't sure of, put right what's wrong, and take out what no page has. A name that's in the article can still stand in a wrong sentence.%s]"

// apartFromArticles is what a model hears of a document it made of its own page, after the chat has read the web.
func (ts *toolSet) apartFromArticles(ctx context.Context, name string, a toolArgs) string {
	text, _ := ts.madeDocument(name, a)
	if text == "" || name == "convert_file" && !ts.itsOwn(a.Path) || !ts.webRead() && len(ts.jobs.readings()) == 0 {
		return ""
	}
	ts.say("Holding it to Wikipedia's articles on what it's about…")
	found, held, of := ts.holdToArticles(ctx, text, true, false)
	if len(found) == 0 {
		return ""
	}
	var fresh []saidClaim
	for _, c := range found {
		if !ts.toldApart[c.what] {
			fresh = append(fresh, c)
		}
	}
	if len(fresh) == 0 {
		return ""
	}
	if ts.toldApart == nil {
		ts.toldApart = map[string]bool{}
	}
	for _, c := range fresh[:min(len(fresh), memoryInDoc)] {
		ts.toldApart[c.what] = true
	}
	still := ""
	if n := len(found) - len(fresh); n > 0 {
		still = fmt.Sprintf(" %s that you were told of before %s still in it.", fmtNum(n), map[bool]string{true: "is", false: "are"}[n == 1])
	}
	return fmt.Sprintf(docApart, held, of, listMissing(fresh, memoryInDoc), still)
}

// jobChecksRe is a task that has a text's facts checked.
var jobChecksRe = regexp.MustCompile(`(?i)\bfact-?check|\b(?:verif(?:y|ies|ied|ying)|double-?check(?:s|ed|ing)?|check(?:s|ed|ing)?|compare[sd]?|correct(?:s|ed|ing)?)\b[^.\n]{0,80}\b(?:facts?|claims?|entr(?:y|ies)|dates?|names?|numbers?|figures?|statements?|details?|text|sentences?|against|wikipedia|articles?|sources?|true|accurate)\b|\b(?:what|which|anything|facts?|claims?)\b[^.\n]{0,60}\b(?:wrong|contradict\w*|false|untrue|incorrect|made up|invented)\b`)

// textToCheck is the text that a job with the web is to check: the words of its files, or its task when that holds the text.
func (j *remoteJob) textToCheck() string {
	if !jobChecksRe.MatchString(j.Task) || j.sees {
		return ""
	}
	if text := unfenced(j.Files); text != "" {
		return text
	}
	return j.Task
}

// unfenced are the words of the files that go with a job, without what stands around them (jobFiles).
func unfenced(files string) string {
	var out []string
	fence, named := "", false
	for _, l := range strings.Split(files, "\n") {
		switch {
		case fence == "" && named && tickLineRe.MatchString(l):
			fence = l
		case fence != "" && l == fence:
			fence = ""
		case fence != "":
			out = append(out, l)
		}
		named = strings.HasPrefix(l, "The file `") && strings.HasSuffix(l, "`:")
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// passedOver is what of the names and figures it was to look up a job's answer says nothing of, for its lead.
func passedOver(apart []saidClaim, answer string) string {
	answer = strings.ToLower(answer)
	var say []string
	for _, c := range apart {
		if !strings.Contains(answer, strings.ToLower(c.what)) {
			say = append(say, c.quoted())
		}
	}
	if len(say) == 0 {
		return ""
	}
	if n := len(say) - memoryForLead; n > 0 {
		say = append(say[:memoryForLead], fmt.Sprintf("%d more", n))
	}
	return "\n  Not in Wikipedia's articles on what the text is about, and it says nothing of them: " + strings.Join(say, ", ") + ". Look them up, or take them out."
}

// madeDocument is the text of a document a call makes, its titles marked as Markdown's are, and the document's path.
func (ts *toolSet) madeDocument(name string, a toolArgs) (text, to string) {
	to = a.SaveAs
	switch {
	case name == "write_file":
		text, to = a.Content, a.Path
	case name != "convert_file" || len(a.Join) > 0:
		return "", ""
	default:
		text = ts.sourceWords(a.Path)
	}
	if !slices.Contains([]string{".pdf", ".docx", ".pptx", ".odt", ".rtf", ".epub"}, strings.ToLower(path.Ext(to))) {
		return "", ""
	}
	return text, to
}
