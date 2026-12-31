package main

// Words that ask for a 3D model in the chat to be of another material: "make the statue marble", "make the gate rusty
// iron". Asked of a model with no tools they came to nothing: it can't open the file, and had the whole thing been made
// again, it would have been another statue. So Chimera reads such a message itself, in a chat whose reply would come from
// a model without tools, and lays the material on the very model that's there (assets_coat.go). A model with tools has
// change_surface for it (engine_tools_surface.go).
//
// Only a message that says this and nothing else is taken without asking anybody. One that says it in a longer way goes to
// the gate first, as words after a picture do (picture_above.go). The model that was there is kept, and "put the old one
// back" brings it back.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// surfacePlugin is what a reply is by that Chimera wrote for having changed a model's surface.
const surfacePlugin = "chimera-surfaces"

// SurfaceChange is what a reply did to a model's surface, so that it can be put back.
type SurfaceChange struct {
	File string `json:"file"`           // the model as it is now, among the reply's files
	Old  string `json:"old"`            // and as it was: a file kept with the chat
	Name string `json:"name"`           // its name, without the ending
	Path string `json:"path,omitempty"` // where it lies in the chat's folder
	Of   string `json:"of,omitempty"`   // what it's covered with now ("": the old one was put back)
	Was  string `json:"was,omitempty"`  // and what with before
	// First: it was put back as it was at first, past every change before.
	First bool `json:"first,omitempty"`
}

// surfaceAsk is what a message asks of a model's surface.
type surfaceAsk struct {
	thing string // which model, in the message's words: "statue" ("": the one just made)
	of    string // what it's to be of
	tint  bool   // of only says how it looks ("black"), for a model whose material is known
	back  bool   // the old one is wanted back
	first bool   // the very first one, not only the one before
	sure  bool   // the message says nothing else
}

const (
	whichThing = `(it|this|that|this one|that one|this thing|(?:the|this|that|my|our|his|her|its) [a-z0-9][a-z0-9 _'’-]{0,60}?)`
	whichStuff = `(.{2,90}?)`
)

var (
	askOpening = regexp.MustCompile(`^(?:(?:ok(?:ay)?|now|please|and|so|hey|hi|great|nice|perfect|cool|good|thanks|thank you|then|next|also|actually|hmm+|yes|no)\b[,.! ]*)*(?:(?:(?:can|could|would|will) (?:you|we)|let['’]?s|i(?:['’]d| would) like (?:you )?to|i want (?:you )?to|i want you to|try to|just) )?(?:please )?`)
	askEnding  = regexp.MustCompile(`(?:[, ]+(?:please|now|instead|too|again|this time|for me|thanks|thank you|then|entirely|completely|all over))*[ .!?]*$`)
	askChanges = []struct {
		re        *regexp.Regexp
		thing, of int // which part of it says so (0: none)
	}{
		{regexp.MustCompile(`^(?:change|set|switch|make) (?:the|its) (?:material|surface|texture|skin|finish|look) of ` + whichThing + ` (?:in)?to (?:be )?` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^(?:change|set|switch|make) ` + whichThing + `(?:['’]s)? (?:material|surface|texture|skin|finish) (?:(?:in)?to |be )?` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^(?:change|set|switch|make) (?:the|its) (?:material|surface|texture|skin|finish) (?:(?:in)?to |be )?` + whichStuff + `$`), 0, 1},
		{regexp.MustCompile(`^(?:turn|change|switch|convert|transform|make) ` + whichThing + ` (?:in)?to ` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^(?:cover|coat|clad|dress|wrap|plate|do|redo|remake) ` + whichThing + ` (?:in|with|out of|as) ` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^give ` + whichThing + ` (?:a |an )?` + whichStuff + ` (?:surface|material|texture|finish|skin|look|coat(?:ing)?)$`), 1, 2},
		{regexp.MustCompile(`^(?:make|have|build|do) ` + whichThing + ` (?:look like (?:it['’]?s |it is |it were )?|(?:be )?made (?:entirely )?(?:out )?of |be |out of |of |from |in )?` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^` + whichThing + ` (?:should|must|has to|needs to|ought to|could) (?:be|look like) (?:made )?(?:out of |of |in |from )?` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^i(?: want|['’]d like| would like|['’]d prefer) ` + whichThing + ` (?:in|made (?:out )?of|out of|of|to be(?: made)?(?: of)?|as) ` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^(?:how|what) about ` + whichThing + ` in ` + whichStuff + `$`), 1, 2},
		{regexp.MustCompile(`^use ` + whichStuff + ` (?:for|on) ` + whichThing + `$`), 2, 1},
	}
	// "make the old oak door iron": where the thing ends and its stuff begins only the words themselves tell.
	makesItRe = regexp.MustCompile(`^(?:make|have|do|paint|colou?r) (.+)$`)
	aThingRe  = regexp.MustCompile(`^` + whichThing + `$`)
	theOldRe  = regexp.MustCompile(`^(?:old|original|first|previous|earlier)\b`)
	theFirst  = regexp.MustCompile(`\b(?:original|first)\b`)
	noNameRe  = regexp.MustCompile(`^(?:img|image|photo|picture|pic|screenshot|screen|shot|pasted|untitled|file|input|download|dsc|pxl|unnamed|at|am|pm|textured|mesh|rigged|model|template|preview|png|jpe?g|webp|[a-z]|[a-z]?[0-9]+|[0-9a-f]*[0-9][0-9a-f]*)$`) // (a bed's no number)
	askBack   = regexp.MustCompile(`^(?:undo (?:that|it|this|the last one)|(?:put|bring|change|turn|switch|set|take) ` + whichThing + ` back(?: (?:to )?(?:how|the way|as|what) (?:it|he|she) was(?: before)?| to (?:the (?:old|original|first)(?: one| surface| material| paint)?|before))?|(?:put|bring|give|get|take)(?: me| it)?(?: back)? the (?:old|original|first|previous|earlier)(?: one| surface| material| paint| look| version)?(?: back)?|i (?:liked|like|prefer(?:red)?|want) the (?:old|original|first|previous|earlier) one(?: better| more| back)?)$`)
	// notAboutRe is a message that's about something else than what a model is made of, whatever else it names.
	notAboutRe = regexp.MustCompile(`(?i)\b(?:what|why|how (?:do|does|did|is|are|can|much|many|long)|when|who|where|which|did you|is (?:it|this|that|there)|are (?:they|there)|tell me|explain|write|code|button|title|heading|text|font|page|website|background|sky|floor|ground|wall|level|enem(?:y|ies)|player|score|and (?:add|make|put|change|remove|give|build|create|turn|move|place|also|let|have))\b`)
)

// readSurfaceAsk reads what a message asks of a model's surface. ok is false when it doesn't.
func readSurfaceAsk(text string) (a surfaceAsk, ok bool) {
	t := strings.ToLower(strings.Join(strings.Fields(text), " "))
	if t == "" || len(t) > 240 {
		return a, false
	}
	plain := askEnding.ReplaceAllString(askOpening.ReplaceAllString(t, ""), "")
	if m := askBack.FindStringSubmatch(plain); m != nil {
		if a = (surfaceAsk{thing: thingNamed(m[1]), back: true, first: theFirst.MatchString(plain), sure: true}); theOldRe.MatchString(a.thing) {
			a.thing = ""
		}
		return a, true
	}
	for _, p := range askChanges {
		m := p.re.FindStringSubmatch(plain)
		if m == nil {
			continue
		}
		of := stuffPhrase(m[p.of])
		if of == "" {
			continue
		}
		a = surfaceAsk{of: of, sure: true}
		if p.thing > 0 {
			a.thing = thingNamed(m[p.thing])
		}
		return a, true
	}
	if m := makesItRe.FindStringSubmatch(plain); m != nil {
		words := strings.Fields(m[1])
		for i := 1; i < len(words); i++ {
			thing, of := strings.Join(words[:i], " "), strings.Join(words[i:], " ")
			if !aThingRe.MatchString(thing) || strings.HasPrefix(of, "of ") || slices.Contains([]string{"of", "in", "with", "on", "from", "to", "and"}, words[i-1]) {
				continue // "hold a sword of iron"
			}
			if s := stuffPhrase(of); s != "" {
				return surfaceAsk{thing: thingNamed(thing), of: s, sure: true}, true
			}
			if left := fillerRe.ReplaceAllString(howRe.ReplaceAllString(of, " "), " "); strings.TrimSpace(left) == "" && howRe.MatchString(of) {
				return surfaceAsk{thing: thingNamed(thing), of: of, tint: true, sure: true}, true
			}
		}
	}
	if strings.ContainsAny(t, "?\n") || notAboutRe.MatchString(t) {
		return a, false
	}
	for _, f := range stuffsIn(t) { // it's somewhere in there: "I think that one would look great in old bronze"
		if of := stuffPhrase(stuffAround(t, f)); of != "" && f.kin != kinClear {
			return surfaceAsk{of: of}, true
		}
	}
	return a, false
}

// thingNamed is a model's name as a message says it, without "the"; "" for "it".
func thingNamed(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "", "it", "this", "that", "this one", "that one", "this thing":
		return ""
	}
	_, name, _ := strings.Cut(s, " ")
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(name), "'s"), "’s")
}

// stuffPhrase is a stuff as somebody says it, "rusty iron" or "white marble with green veins", or "" for words that say
// more than that ("a marble statue of a lion") or none.
func stuffPhrase(s string) string {
	s = strings.TrimSpace(regexp.MustCompile(`^(?:made (?:out )?of |out of |some |a |an |the |real |solid |pure |plain |like )+`).ReplaceAllString(strings.TrimSpace(s), ""))
	found := stuffsIn(s)
	if len(found) == 0 {
		return ""
	}
	rest := spotsRe.ReplaceAllString(s, " ")
	for i := len(found) - 1; i >= 0; i-- {
		if f := found[i]; f.to <= len(rest) && strings.EqualFold(rest[f.from:f.to], s[f.from:f.to]) {
			rest = rest[:f.from] + " " + rest[f.to:]
		}
	}
	rest = fillerRe.ReplaceAllString(howRe.ReplaceAllString(rest, " "), " ")
	rest = regexp.MustCompile(`\b(?:real|solid|pure|plain|very|really|more|much|like|look(?:ing)?|made|material|surface|please|natural|fine|coarse|thin|thick|carved|cast|wrought|bare|texture|soft|hard|faint|deep|bright)\b`).ReplaceAllString(rest, " ")
	if strings.Trim(rest, " ,.-!") != "" {
		return ""
	}
	return strings.Trim(s, " ,.-!")
}

// stuffAround is a stuff with the words right before it that say how it looks.
func stuffAround(t string, f stuffAt) string {
	from := f.from
	for {
		before := strings.TrimRight(t[:from], " ")
		i := strings.LastIndexAny(before, " ,") + 1
		if i >= len(before) || !howRe.MatchString(before[i:]) {
			break
		}
		from = i
	}
	return t[from:f.to]
}

// ---------- which model ----------

// chatModel is a 3D model in a chat, as it is now.
type chatModel struct {
	name  string      // without its ending
	file  SessionFile // its file on a reply ("" for one that lies in the folder alone)
	rel   string      // where it lies in the chat's folder ("" for one that doesn't)
	words string      // what was said right before it was made
	last  bool        // it's on the chat's last reply
}

// modelsIn are the models of a chat: the newest of each on its replies, and those in its folder.
func modelsIn(sess *Session) []chatModel {
	var out []chatModel
	said, last := "", -1
	for i := len(sess.Messages) - 1; i >= 0 && last < 0; i-- { // one of ours that changed nothing doesn't stand between: "say “make it gold”"
		if m := sess.Messages[i]; m.Role == "assistant" && m.Status != "pending" && (m.Plugin != surfacePlugin || len(m.Files) > 0) {
			last = i
		}
	}
	for i, m := range sess.Messages {
		if m.Role == "user" {
			if m.By == "" {
				said = capRunes(m.Content, 400)
			}
			continue
		}
		for _, f := range m.Files {
			if !strings.EqualFold(path.Ext(f.Name), ".glb") {
				continue
			}
			n := chatModel{name: strings.TrimSuffix(f.Name, path.Ext(f.Name)), file: f, rel: f.Path, words: said, last: i == last}
			if at := slices.IndexFunc(out, func(o chatModel) bool { return o.name == n.name && (o.rel == n.rel || o.rel == "" || n.rel == "") }); at >= 0 {
				n.words = out[at].words + " " + n.words
				n.rel = firstNonEmpty(n.rel, out[at].rel)
				out = slices.Delete(out, at, at+1)
			}
			out = append(out, n)
		}
	}
	if sess.Folder != "" {
		for _, dir := range []string{"assets", "characters", "."} {
			entries, err := os.ReadDir(filepath.Join(sess.Folder, dir))
			if err != nil {
				continue
			}
			for _, e := range entries {
				rel := path.Join(dir, e.Name())
				if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(path.Ext(rel), ".glb") || slices.ContainsFunc(out, func(o chatModel) bool { return o.rel == rel }) {
					continue
				}
				out = append(out, chatModel{name: strings.TrimSuffix(e.Name(), path.Ext(rel)), rel: rel})
			}
		}
	}
	return out
}

var (
	modelWordRe  = regexp.MustCompile(`[a-z]+|[0-9]+`)
	anyThingRe   = regexp.MustCompile(`^(?:(?:3d )?(?:model|object|thing|figure|shape|mesh|sculpture|asset|glb)|one)$`)
	notANameWord = []string{"of", "the", "a", "and", "with", "textured", "mesh", "glb", "model", "old", "new", "big", "small", "little", "whole", "entire", "other", "first", "second", "last"}
)

// whichModel finds the model that a message means. several are those it could be, when it's not clear. A thing that none of
// them is called by may be a part of the only one there is: then part is that model.
func whichModel(models []chatModel, thing string) (one *chatModel, several []string, part *chatModel) {
	var lasts []*chatModel
	for i := range models {
		if models[i].last {
			lasts = append(lasts, &models[i])
		}
	}
	if thing == "" || anyThingRe.MatchString(thing) {
		if len(lasts) == 1 {
			return lasts[0], nil, nil
		}
		for _, m := range lasts {
			several = append(several, m.name)
		}
		return nil, several, nil
	}
	want := slices.DeleteFunc(modelWordRe.FindAllString(howRe.ReplaceAllString(thing, " "), -1), func(w string) bool {
		return slices.Contains(notANameWord, w) || len(stuffsIn(w)) > 0 // "the marble statue" is the statue
	})
	if len(want) == 0 {
		return nil, nil, nil
	}
	best := 0
	var fit []*chatModel
	for i := range models {
		m := &models[i]
		name, words := modelWordRe.FindAllString(strings.ToLower(m.name), -1), modelWordRe.FindAllString(strings.ToLower(m.words), -1)
		has := func(in []string, w string) bool {
			return slices.ContainsFunc(in, func(x string) bool { return x == w || strings.TrimSuffix(x, "s") == strings.TrimSuffix(w, "s") })
		}
		score := 0
		for _, w := range want {
			switch {
			case has(name, w):
				score += 3
			case has(words, w):
				score++
			default:
				score -= 100
			}
		}
		if score <= 0 {
			continue
		}
		if m.last {
			score++
		}
		if score > best {
			best, fit = score, nil
		}
		if score == best {
			fit = append(fit, m)
		}
	}
	switch {
	case len(fit) == 1:
		return fit[0], nil, nil
	case len(fit) > 1:
		for _, m := range fit {
			several = append(several, m.name)
		}
	case len(lasts) == 1 && len(models) == 1 && !notAboutRe.MatchString(thing):
		if !slices.ContainsFunc(modelWordRe.FindAllString(strings.ToLower(models[0].name), -1), func(w string) bool { return !noNameRe.MatchString(w) }) {
			return &models[0], nil, nil // its file has no name to go by: "IMG_2041"
		}
		return nil, nil, &models[0]
	}
	return nil, several, nil
}

// ---------- the change ----------

// aCoverJob is a change of a model's surface that a message asks for.
type aCoverJob struct {
	ask     surfaceAsk
	model   chatModel
	several []string       // it isn't clear which of these is meant
	undo    *SurfaceChange // the change to undo
	why     string         // why nothing can be done, for the person
}

// coverAsked says what a message asks of a model's surface in this chat, or nil when it doesn't, or when that goes to a
// model with tools.
func (g *GenManager) coverAsked(ctx context.Context, sess *Session, req chatReq, text string) *aCoverJob {
	ask, ok := readSurfaceAsk(text)
	if ask.back {
		return coverToUndo(sess, ask)
	}
	models := modelsIn(sess)
	if !ok {
		ask, ok = whichAnswered(sess, models, text)
	}
	if !ok || len(models) == 0 {
		return nil
	}
	one, several, part := whichModel(models, ask.thing)
	if !ask.sure { // it says it in passing: only of the model right above, and only when that's what is meant
		if one, several, part = whichModel(models, ""); one == nil || !g.app.wantsSurface(ctx, text, req.pluginScope()) {
			return nil
		}
	}
	job := &aCoverJob{ask: ask, several: several}
	switch {
	case one != nil:
		job.model = *one
	case part != nil && !ask.tint:
		job.model = *part
		here := "The model here is"
		if name := spoken(part.name); name != "model" {
			here += " the " + name + ". It's"
		}
		job.why = fmt.Sprintf("%s one piece, so it can only be %s all over. If that's what you'd like, say “make it %s”.", here, ask.of, ask.of)
		return job
	case len(several) == 0:
		return nil // of something else than a model
	}
	if ask.tint { // only of one whose material Chimera knows
		b, _, err := g.app.modelBytes(sess, job.model)
		if one == nil || err != nil || coveredWith(b) == "" {
			return nil
		}
	}
	if s := stuffNamed(ask.of); s.kin == kinClear {
		job.why = "Light goes through " + s.name + ", and a surface that's laid on a model can't do that. Name something solid, like marble, iron or oak."
	}
	return job
}

// whichAnswered is what was asked before, now that a message says which model was meant: "the jug", to "Which one do you
// mean: cup or jug?".
func whichAnswered(sess *Session, models []chatModel, text string) (ask surfaceAsk, ok bool) {
	i := len(sess.Messages) - 1
	for ; i > 0; i-- {
		if m := sess.Messages[i]; m.Role == "assistant" && m.Status != "pending" {
			break
		}
	}
	if i <= 0 || sess.Messages[i].Plugin != surfacePlugin || sess.Messages[i].Surface != nil || sess.Messages[i].Status != "" || sess.Messages[i-1].Role != "user" {
		return ask, false
	}
	if ask, ok = readSurfaceAsk(sess.Messages[i-1].Content); !ok {
		return ask, false
	}
	_, several, _ := whichModel(models, ask.thing)
	name := askEnding.ReplaceAllString(askOpening.ReplaceAllString(strings.ToLower(strings.Join(strings.Fields(text), " ")), ""), "")
	name = strings.TrimPrefix(strings.TrimPrefix(name, "i mean "), "the ")
	for _, m := range models {
		if slices.Contains(several, m.name) && (name == strings.ToLower(m.name) || name == strings.ToLower(spoken(m.name))) {
			ask.thing = name
			return ask, true
		}
	}
	return ask, false
}

// coverToUndo is the change of a model's surface to undo, when the message comes right after it or names the model. Asked
// again, it goes back one more: what's there by then was made by an earlier change, and that one is undone.
func coverToUndo(sess *Session, ask surfaceAsk) *aCoverJob {
	job := &aCoverJob{ask: ask}
	var now *SurfaceChange // the last change of that model, or its undoing: what's there now
	undone := 0            // how many of the changes before it were undone since
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		m := sess.Messages[i]
		s := m.Surface
		if m.Role != "assistant" || m.Status == "pending" {
			continue
		}
		if s == nil || m.Status != "" {
			if now == nil && ask.thing == "" && m.Plugin != surfacePlugin { // one that changed nothing may come between
				return nil
			}
			continue
		}
		if now == nil && (ask.thing == "" || strings.Contains(strings.ToLower(s.Name), strings.ToLower(ask.thing))) {
			now = s
		}
		if now == nil || s.Name != now.Name || s.Path != now.Path {
			continue
		}
		switch {
		case s.First: // back to its beginning: nothing before that counts
			undone = -1
		case s.Of == "":
			undone++
		case undone > 0:
			undone--
		default:
			if job.undo == nil {
				back := *s
				back.File, back.First = now.File, false
				job.undo = &back
			}
			if job.undo.Old = s.Old; !ask.first {
				job.model = chatModel{name: now.Name, rel: now.Path}
				return job
			}
			job.undo.First = true
		}
		if undone < 0 {
			break // out of the messages
		}
	}
	if now == nil {
		return nil
	}
	if job.model = (chatModel{name: now.Name, rel: now.Path}); job.undo != nil {
		return job
	}
	job.why = fmt.Sprintf("The %s is as it was at first: there's none before it.", spoken(now.Name))
	return job
}

// surfaceGate is the gate's question about words after a 3D model.
const surfaceGate = "The reply just before in this chat was a 3D model. Now the person says: %q. " +
	"Answer yes only if they are asking to change what that model is made of (its material or surface, such as marble, " +
	"iron or wood), not if they ask a question about it, comment on it, want its shape changed, or want something else made."

// wantsSurface asks the gate whether a message is about the material of the model above.
func (a *App) wantsSurface(ctx context.Context, text string, scope pluginScope) bool {
	p := PluginCandidate{Name: "Surfaces", Summary: "Changes what a 3D model is made of: lays a real material on it, such as marble, iron or oak, and leaves its shape as it is.",
		WhenToUse: "Someone asks for a 3D model that was just made to be of another material."}
	yes, asked := a.headGate(ctx, p, fmt.Sprintf(surfaceGate, text), false, scope.Offline)
	return yes && asked
}

// coverFirst answers a message that asks for a model of the chat to be of another material, and says whether it was one.
func (g *GenManager) coverFirst(gen *generation, req chatReq, text string) bool {
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far
		cancel()
	}
	gen.mu.Unlock()
	job := g.coverAsked(gen.gateTime(ctx), sess, req, text)
	if job == nil || ctx.Err() != nil {
		return false
	}
	g.runCover(gen, req, job)
	return true
}

// runCover answers a message by changing a model's surface.
func (g *GenManager) runCover(gen *generation, req chatReq, job *aCoverJob) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled {
		cancel()
	}
	gen.mu.Unlock()
	gen.emit(genEvent{Type: "plugin", Plugin: surfacePlugin, Model: "Chimera"})
	cfg := g.app.config()
	gen.emit(genEvent{Type: "assigned", Device: cfg.DeviceID, DeviceName: cfg.DeviceName, Owner: cfg.Owner, Model: "Chimera", Local: true})
	said, err := g.cover(ctx, gen, req, job)
	switch {
	case err != nil && ctx.Err() != nil: // (stopped when it was done already, it says what it did, so that it can be undone)
		gen.emit(genEvent{Type: "cancelled", Local: true})
	case err != nil:
		gen.emit(genEvent{Type: "error", Error: upperFirst(strings.TrimSuffix(err.Error(), ".")) + "."})
	default:
		gen.emit(genEvent{Type: "delta", Content: said})
		gen.emit(genEvent{Type: "done", Free: true, Local: true})
	}
	g.saveResult(gen)
	g.forgetLater(gen)
}

func (g *GenManager) cover(ctx context.Context, gen *generation, req chatReq, job *aCoverJob) (string, error) {
	a := g.app
	switch {
	case job.why != "":
		return job.why, nil
	case len(job.several) > 0 && job.model.name == "":
		return "Which one do you mean: " + orList(spokenOf(job.several)) + "?", nil
	}
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		return "", err
	}
	if job.undo != nil {
		return g.uncover(gen, sess, job.undo)
	}
	was, old, err := a.modelBytes(sess, job.model)
	if err != nil {
		return "", err
	}
	stuff := stuffNamed(newStuff(job.ask.of, coveredWith(was)))
	if stuff.covers(coveredWith(was)) {
		return fmt.Sprintf("The %s is %s already, so it stays as it is.", spoken(job.model.name), coveredWith(was)), nil
	}
	c, made, err := a.coatFor(ctx, req.pluginScope(), stuff, func(s string, f float64) { gen.emit(genEvent{Type: "status", Reason: s, Fraction: f}) })
	if err != nil {
		return "", err
	}
	gen.emit(genEvent{Type: "status", Reason: "Laying it on…"})
	now, facts, err := covered(was, c, false)
	if err != nil {
		return "", fmt.Errorf("%s keeps the surface it has: %w", job.model.name, err)
	}
	now = oneSided(now)
	change := &SurfaceChange{Name: job.model.name, Path: job.model.rel, Of: stuff.words, Was: coveredWith(was)}
	if old == "" { // it's only in the folder: kept before anything is written over it
		kept, err := a.sessions.SaveFile(sess.ID, job.model.name+".glb", "model/gltf-binary", was)
		if err != nil {
			return "", err
		}
		old = kept.ID
	}
	change.Old = old
	f, err := a.sessions.SaveFile(sess.ID, job.model.name+".glb", "model/gltf-binary", now)
	if err != nil {
		return "", err
	}
	f.Path, change.File = job.model.rel, f.ID
	if ctx.Err() != nil { // the last moment at which Stop leaves it as it was
		return "", ctx.Err()
	}
	where := ""
	if job.model.rel != "" {
		if where, err = putInPlace(sess.Folder, job.model.rel, was, now); err != nil {
			return "", err
		}
	}
	gen.emit(genEvent{Type: "file", File: &f})
	gen.mu.Lock()
	gen.surface = change
	gen.mu.Unlock()
	a.shelveCovered(was, now, stuff, facts)
	how := "That's a material Chimera had already."
	if made != "" {
		how = "Chimera made that material on " + made + "."
	}
	return fmt.Sprintf("The %s is %s now. Its shape, its size and its place are as they were, only the surface is new. %s%s\n\nThe one before is kept: say “put the old one back” to have it again.",
		spoken(job.model.name), stuff.words, how, where), nil
}

// uncover puts the model back that was there before a change of its surface.
func (g *GenManager) uncover(gen *generation, sess *Session, s *SurfaceChange) (string, error) {
	a := g.app
	was, err := readPlainFile(a.sessions.FilePath(sess.ID, s.Old), edit3dMax)
	if err != nil {
		return "", errors.New("the one before isn't there any more")
	}
	f, err := a.sessions.SaveFile(sess.ID, s.Name+".glb", "model/gltf-binary", was)
	if err != nil {
		return "", err
	}
	f.Path = s.Path
	where := ""
	if s.Path != "" {
		now, err := readPlainFile(a.sessions.FilePath(sess.ID, s.File), edit3dMax)
		if err != nil {
			return "", err
		}
		if where, err = putInPlace(sess.Folder, s.Path, now, was); err != nil {
			return "", err
		}
	}
	gen.emit(genEvent{Type: "file", File: &f})
	gen.mu.Lock()
	gen.surface = &SurfaceChange{File: f.ID, Old: s.File, Name: s.Name, Path: s.Path, First: s.First, Was: s.Of}
	gen.mu.Unlock()
	return fmt.Sprintf("The %s is as it was before.%s", spoken(s.Name), where), nil
}

// spoken is a model's name as one says it: its file's, without what a tool has put to that. "model" is for one that's no name
// ("IMG_2041", "Screenshot 2026-11-30 at 3 53 53 AM") or half a sentence.
func spoken(name string) string {
	words := slices.DeleteFunc(strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("_- .", r) }), func(w string) bool { return noNameRe.MatchString(strings.ToLower(w)) })
	if len(words) > 1 && slices.Contains([]string{"an", "the", "my"}, strings.ToLower(words[0])) {
		words = words[1:]
	}
	if len(words) == 0 || len(words) > 4 {
		return "model"
	}
	return strings.Join(words, " ")
}

// spokenOf are several models' names as one says them, or as their files have them where two would be called the same.
func spokenOf(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		if out[i] = spoken(n); slices.Contains(out[:i], out[i]) {
			return names
		}
	}
	return out
}

// newStuff is what's asked for with what the model is of by now: "make it black" of a white marble statue is black marble.
func newStuff(of, was string) string {
	if len(stuffsIn(of)) > 0 || was == "" {
		return of
	}
	if s := stuffNamed(was); s.name != "" {
		return of + " " + s.name
	}
	return of
}

// coveredWith is the material Chimera laid on a model ("": none).
func coveredWith(glb []byte) string {
	d, ok := glbDoc(glb)
	if !ok || len(d.Materials) == 0 {
		return ""
	}
	var m struct {
		Name   string `json:"name"`
		Extras struct {
			Covered bool `json:"chimera_covered"`
		} `json:"extras"`
	}
	if json.Unmarshal(d.Materials[0], &m) == nil && m.Extras.Covered {
		return m.Name
	}
	return ""
}

// modelBytes reads a chat's model as it is now: in the folder, where a game loads it, else on its reply. old is the file
// kept with the chat that holds the same ("": none does).
func (a *App) modelBytes(sess *Session, m chatModel) (data []byte, old string, err error) {
	var kept []byte
	if m.file.ID != "" {
		kept, _ = readPlainFile(a.sessions.FilePath(sess.ID, m.file.ID), edit3dMax)
	}
	if m.rel != "" && sess.Folder != "" {
		full, err := insideFolder(sess.Folder, m.rel)
		if err == nil {
			if data, err = readPlainFile(full, edit3dMax); err == nil {
				if kept != nil && sumOf(kept) == sumOf(data) {
					return data, m.file.ID, nil
				}
				return data, "", nil
			}
		}
	}
	if kept == nil {
		return nil, "", errors.New("the model isn't there any more")
	}
	return kept, m.file.ID, nil
}

// putInPlace puts a model in the place of the one that was read from there, unless it has been changed since. said tells
// which pages load it.
func putInPlace(folder, rel string, was, now []byte) (said string, err error) {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", nil // the folder is gone: the reply has the model all the same
	}
	dst, err := saveTarget(root, rel, true)
	if err != nil {
		return "", err
	}
	if have, err := readReal(dst); err != nil {
		return "", nil
	} else if sumOf(have) != sumOf(was) {
		return "", fmt.Errorf("%s was changed meanwhile, so it's left as it is", rel)
	}
	if err := writeReal(dst, now, 0o644); err != nil {
		return "", err
	}
	said = " `" + rel + "` in the chat's folder is changed too"
	if pages := pagesLoading(folder, rel); len(pages) > 0 {
		said += ", so " + andList(pages) + " shows it the next time it's opened"
	}
	return said + ".", nil
}

// shelveCovered puts a covered model on the shelf beside the one it was made from, when that is there.
func (a *App) shelveCovered(was, now []byte, s itsStuff, facts coatFacts) {
	if a.shelf == nil {
		return
	}
	it, ok := a.shelfTwin(was, sumOf(was))
	if !ok {
		return
	}
	look := it.Look
	if it.Of != "" {
		look = strings.TrimSuffix(look, coveredLook(it.Of))
	}
	m := assetMade{assetAsk: assetAsk{Name: it.Name, Kind: it.Kind, Look: look + coveredLook(s.words), Size: it.Size}, Data: now, MIME: "model/gltf-binary", Facts: it.Facts, Of: s.words}
	if it.Thumb != "" {
		if p, ok := a.shelf.Path(it.ID, true); ok {
			m.Picture, _ = readPlainFile(p, shelfFileMax)
		}
	}
	m.Facts.Triangles = facts.Triangles
	if _, err := a.shelf.Add(m); err != nil {
		log.Printf("assets: %s in %s isn't on the shelf: %v", it.Name, s.words, err)
	}
}

func coveredLook(of string) string { return ", all of " + of }

// ---------- the material ----------

// coatMakeTime is the longest a material may take, its wait for the graphics chip among it.
const coatMakeTime = 20 * time.Minute

// coatFor is a material to cover a model with: one that's kept, or a new one, made by whichever computer has a tool for it.
// made is where it was made ("": it was there).
func (a *App) coatFor(ctx context.Context, scope pluginScope, s itsStuff, progress func(string, float64)) (c coat, made string, err error) {
	if no := childUndressed(s.words); no {
		return c, "", errors.New(strings.TrimSuffix(childRefusal, "."))
	}
	if c, ok := a.shelfCoat(s); ok {
		return c, "", nil
	}
	makers := a.assetMakers(scope)
	if picture, _, _, _ := assetAbilities(makers); !picture && !slices.ContainsFunc(makers, func(m assetMaker) bool { return m.Surface != "" }) {
		return c, "", fmt.Errorf("there's no %s kept here yet, and no tool that could make it is online: a picture tool or one for materials, on this computer or in the network (Models → Browse installs them)", s.words)
	}
	select {
	case a.charactersTurn <- struct{}{}:
	default:
		progress("Waiting for other things being made…", 0)
		select {
		case a.charactersTurn <- struct{}{}:
		case <-ctx.Done():
			return c, "", ctx.Err()
		}
	}
	defer func() { <-a.charactersTurn }()
	mctx, cancel := context.WithTimeout(ctx, coatMakeTime)
	defer cancel()
	run := &assetRun{run: a.assetStep, makers: makers, taken: a.cardTaken, progress: func(_ string, f float64) { progress("Making "+s.words+"…", f) }}
	jobs := run.Make(mctx, []assetAsk{{Name: s.words, Kind: kindWall, Look: s.surfaceAsked(), Size: s.every}})
	j := jobs[0]
	switch {
	case ctx.Err() != nil:
		return c, "", ctx.Err()
	case mctx.Err() != nil:
		return c, "", fmt.Errorf("%s wasn't made within %s", s.words, durWords(coatMakeTime))
	case j.err != nil:
		return c, "", fmt.Errorf("%s couldn't be made: %w", s.words, j.err)
	}
	c, ok := s.coat(j.made.Data, j.made.Also, j.made.every())
	if !ok {
		return c, "", fmt.Errorf("%s came without its files", s.words)
	}
	a.keepCoat(s, j.made)
	return c, andList(j.where), nil
}
