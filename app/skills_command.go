package main

// Calling a skill or a style by name with "/" (the user's ask, Nov 29): "/signal a page for
// my farm" gives the model the Signal look, "/kanban-board" that skill, without Chimera
// having to guess from the message's words. A name counts where it stands as a word of its
// own, outside code, and only when it's exactly a skill's, so paths and other slashes are
// left alone. A style (metadata.style) is only ever given this way; with one, a skill to
// build with may still be picked from the words. A called skill goes even if it's switched
// off: the person asked for it. Ollama chats get it before the reply (applyCalled), engines
// with the message (Start).

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	calledStyles = 1 // a message takes one style
	calledSkills = 2 // and two skills
)

var (
	commandRe = regexp.MustCompile(`(?:^|\s)/([A-Za-z0-9][A-Za-z0-9._-]*)`)
	codeRes   = []*regexp.Regexp{regexp.MustCompile("(?s)```.*?(?:```|$)"), regexp.MustCompile(`(?s)~~~.*?(?:~~~|$)`), regexp.MustCompile("`[^`\n]*`")}
	cssRe     = regexp.MustCompile(`(?s)<style[^>]*>(.*?)</style>`)
)

type commandSpan struct {
	from, to int // the "/" and the end of the name, in the message
	name     string
}

// commandSpans are the /names in a message that are known names, outside code.
func commandSpans(text string, known map[string]bool) []commandSpan {
	plain := text
	for _, re := range codeRes {
		plain = re.ReplaceAllStringFunc(plain, func(m string) string { return strings.Repeat(" ", len(m)) })
	}
	var out []commandSpan
	for _, m := range commandRe.FindAllStringSubmatchIndex(plain, -1) {
		name := strings.TrimRight(plain[m[2]:m[3]], ".") // "use /signal."
		end := m[2] + len(name)
		if end < len(plain) && !strings.ContainsRune(" \t\r\n.,;:!?)]}\"'", rune(plain[end])) {
			continue // a path, like /signal/x
		}
		if n := strings.ToLower(name); known[n] {
			out = append(out, commandSpan{m[2] - 1, end, n})
		}
	}
	return out
}

// calledIn is the skills a message calls by name, in the order called, once each.
func calledIn(text string, list []Skill) []Skill {
	byName, known := map[string]Skill{}, map[string]bool{}
	for _, sk := range list {
		if sk.Problem == "" {
			byName[sk.Name], known[sk.Name] = sk, true
		}
	}
	var out []Skill
	for _, s := range commandSpans(text, known) {
		if !hasSkill(out, s.name) {
			out = append(out, byName[s.name])
		}
	}
	return out
}

// calledNames are the names of some skills.
func calledNames(list []Skill) []string {
	var out []string
	for _, sk := range list {
		out = append(out, sk.Name)
	}
	return out
}

// withoutCalls is a message with its /names taken out, for the chat's title and the picker.
func withoutCalls(text string, called []Skill) string {
	known := map[string]bool{}
	for _, sk := range called {
		known[sk.Name] = true
	}
	var b strings.Builder
	last := 0
	for _, s := range commandSpans(text, known) {
		b.WriteString(text[last:s.from])
		last = s.to
	}
	b.WriteString(text[last:])
	return strings.Join(strings.Fields(b.String()), " ")
}

// withoutNames is a text with those /names taken out, as it stands otherwise.
func withoutNames(text string, known map[string]bool) string {
	var b strings.Builder
	last := 0
	for _, s := range commandSpans(text, known) {
		b.WriteString(text[last:s.from])
		if last = s.to; last < len(text) && text[last] == ' ' {
			last++
		}
	}
	b.WriteString(text[last:])
	return b.String()
}

// calledJob is the job for a message that called skills: its style and skills, those the
// chat was given already, and, when it called a style and no skill, the skills its words
// point at, to pick one to build with (never a style, or one that's mostly a look).
func (a *App) calledJob(sess *Session, text string, req chatReq, called []Skill) *skillJob {
	given := givenSkills(sess)
	j := &skillJob{text: withoutCalls(text, called)}
	if req.Here && req.Model != "" {
		j.model = req.Model
	}
	styles, skills := 0, 0
	var over []string
	for _, sk := range called {
		sk := sk
		if sk.Style && styles == calledStyles || !sk.Style && skills == calledSkills {
			over = append(over, "/"+sk.Name)
			continue
		}
		if sk.Style {
			styles++
		} else {
			skills++
		}
		if given[sk.Name] {
			j.again = append(j.again, sk)
			continue
		}
		if sk.Characters {
			if why := a.noCharactersWhy(req); why != "" {
				j.notes = append(j.notes, fmt.Sprintf("/%s was left out: %s.", sk.Name, strings.TrimSuffix(why, ".")))
				continue
			}
		}
		if sk.Style {
			j.style = &sk
		} else {
			j.called = append(j.called, sk)
		}
	}
	if len(over) > 0 {
		j.notes = append(j.notes, fmt.Sprintf("%s left out: a message takes one style and two skills.", strings.Join(over, " and ")))
	}
	if styles > 0 && skills == 0 && !asksForFix(j.text) {
		words := skillWords(j.text)
		game := a.gameChat(sess)
		for _, sk := range a.skills.Offered() {
			if sk.Style || sk.Look || sk.Adds || given[sk.Name] || game && sk.Game || len(skillHits(sk, words)) == 0 {
				continue
			}
			if (sk.Characters || sk.Assets || sk.Layers) && detailOf(req.Detail) == "off" || sk.Characters && a.noCharactersWhy(req) != "" || sk.Layers && !a.canPaint(req) {
				continue
			}
			j.cands = append(j.cands, sk)
		}
		j.biggest = biggestSkill(j.cands)
	}
	msgs := compactedMessages(sess)
	j.onto, j.whole = allAdd(called) && hasPage(msgs), newestPage(msgs).Page != ""
	return j
}

// allAdd says whether everything a message called goes onto a page (/fx).
func allAdd(called []Skill) bool {
	return len(called) > 0 && !slices.ContainsFunc(called, func(sk Skill) bool { return !sk.Adds })
}

// hasPage says whether a reply of the chat holds a page, or wrote one into its folder.
func hasPage(msgs []SessionMessage) bool {
	return newestPage(msgs).Page != "" || slices.ContainsFunc(msgs, func(m SessionMessage) bool { return m.Role == "assistant" && wrotePage(m) })
}

// noCharactersWhy is why no computer can make characters for this chat ("" when one can).
func (a *App) noCharactersWhy(req chatReq) string {
	if _, _, ok, _ := assetAbilities(a.assetMakers(req.pluginScope())); ok {
		return ""
	}
	if _, why := a.characterMakers(); why != "" {
		return why
	}
	return "no computer can make characters now"
}

// styleTitle is how a style is named to a person and a model.
func styleTitle(sk Skill) string {
	if sk.Title != "" {
		return sk.Title
	}
	return sk.Name
}

// stylePage is a style's sample page (its first template) and that page's style sheet.
func (a *App) stylePage(sk Skill) (page, css string) {
	for _, f := range sk.Files {
		if strings.HasPrefix(f.Path, "templates/") && (path.Ext(f.Path) == ".html" || path.Ext(f.Path) == ".htm") {
			text, err := a.skills.Read(sk.Name, f.Path)
			if err != nil {
				continue
			}
			if m := cssRe.FindStringSubmatch(text); m != nil {
				css = strings.TrimSpace(m[1])
			}
			return text, css
		}
	}
	return "", ""
}

// calledLine is what goes after a message for what it called, and any skills picked to
// build with: the style's notes, with its sample page when the style is all there is or
// its style sheet beside a skill's template, then the skills. compact leaves the style's
// page and style sheet out (its notes have its CSS's main parts). It gives the names that
// went, and the room the answer needs for the page it writes.
func (a *App) calledLine(j *skillJob, picked []Skill, compact bool) (string, []string, int) {
	var b strings.Builder
	var names []string
	skills := append(append([]Skill(nil), j.called...), picked...)
	build := slices.ContainsFunc(skills, func(sk Skill) bool { return !sk.Adds }) // one of them is something to build with
	room := 0
	if j.style != nil {
		st := *j.style
		title := styleTitle(st)
		notes, _, _ := strings.Cut(a.skills.Body(st.Name), "\n## Verification")
		fmt.Fprintf(&b, "\n\n## The %s style: its notes\n\n%s", title, strings.TrimSpace(notes))
		names = append(names, st.Name)
		page, css := a.stylePage(st)
		switch {
		case compact || page == "":
			room = 3500 // a page of its own, from the notes
		case !build:
			fence := tickFence(page)
			fmt.Fprintf(&b, "\n\n## The %s style: a sample page in it, tested as it is\n\n%shtml\n%s\n%s", title, fence, strings.TrimRight(page, "\n"), fence)
			room = len(page) / 3
		default:
			fence := tickFence(css)
			fmt.Fprintf(&b, "\n\n## The %s style: its style sheet, from its sample page\n\n%scss\n%s\n%s", title, fence, css, fence)
			room = len(css) / 3
		}
	}
	var went []string
	most := 0
	for _, sk := range skills {
		bare := sk.Adds && (j.onto || build || j.style != nil)
		if part := a.skillSection(sk, j.text, b.Len(), bare); part != "" {
			b.WriteString(part)
			names = append(names, sk.Name)
			went = append(went, sk.Name)
			if !bare {
				most = max(most, skillRoomFor(sk, j.text))
			}
		}
	}
	if len(names) == 0 && len(j.again) == 0 {
		return "", nil, 0
	}
	if len(names) > 0 {
		room += most + 512
	}
	head := calledHead(j, went, compact)
	for _, sk := range j.again {
		names = append(names, sk.Name)
	}
	return head + b.String(), names, room
}

// calledHead says what was asked for and how to use what follows.
func calledHead(j *skillJob, skills []string, compact bool) string {
	var asked, slashes []string
	if j.style != nil {
		asked, slashes = append(asked, "the "+styleTitle(*j.style)+" style"), append(slashes, "/"+j.style.Name)
	}
	var picked []string
	for _, n := range skills {
		if hasSkill(j.called, n) {
			asked, slashes = append(asked, "the "+n+" skill"), append(slashes, "/"+n)
		} else {
			picked = append(picked, n)
		}
	}
	var again []string
	for _, sk := range j.again {
		again = append(again, "/"+sk.Name)
	}
	head := "[Chimera: "
	if len(asked) > 0 {
		head += "the person asked for " + strings.Join(asked, " and ") + " with " + strings.Join(slashes, " ") + "."
	}
	if len(again) > 0 {
		if len(asked) > 0 {
			head += " They also asked for "
		} else {
			head += "the person asked for "
		}
		head += strings.Join(again, " and ") + " again: keep to what came with it earlier in this chat."
		if j.style == nil && len(skills) == 0 {
			return head + " This is from Chimera, not something the person wrote.]"
		}
	}
	if len(picked) > 0 {
		head += " Chimera also picked the " + strings.Join(picked, " and ") + " skill to build with."
	}
	build := slices.ContainsFunc(skills, func(n string) bool { // beside what only adds to a page
		return !slices.ContainsFunc(j.called, func(sk Skill) bool { return sk.Name == n && sk.Adds })
	})
	switch {
	case j.onto && len(asked) > 0:
		how := "put in the lines its notes give with a small change, and leave everything else in that page as it is. Don't build the same thing yourself, and never write that page out again."
		if j.whole {
			how = "it stands in your reply, where nothing can be changed in its place, so send it again as one HTML file, with the lines its notes give put in and everything else in it as it is. Don't build the same thing yourself."
		}
		return head + " Its notes follow. It goes onto the page this chat has already: " + how + " Plan in a line or two. If they're only asking something, answer that instead. This is from Chimera, not something the person wrote.]"
	case j.style != nil && !build:
		what := "its notes follow, then a sample page in it that was run in a browser and works"
		if compact {
			what = "its notes follow, with the main parts of its CSS"
		}
		head += " Make what they ask for in this style: " + what + ". Use its colours, type, layout and components; write your own words and content for what they ask (the sample's name and figures are made up), and use their pictures if they gave any, else keep the CSS picture slots. If they asked for nothing else, give the page made earlier in this chat this style."
	case j.style != nil:
		head += " Make what they ask for: start from the skill's template, which was run in a browser and works as it is, keep its working parts and the CSS that lays them out (sizes, grids, scrolling), and give it the " + styleTitle(*j.style) + " look (its colours, type, corners, buttons and cards) instead of the template's own. The style's notes come first, then the skill."
	default:
		head += " Its notes and template follow; the template was run in a browser and works as it is. Build your answer from it: keep what works and change what the message asks for."
	}
	return head + " Plan in a few lines; don't write the code out while you think, write it once, in your answer, as one complete HTML file in a single ```html code block, and say what you started from. If they're only asking something, answer that instead. This is from Chimera, not something the person wrote.]"
}

// calledStyle is the style among what a message called (new or again), or nil.
func calledStyle(j *skillJob) *Skill {
	if j.style != nil {
		return j.style
	}
	for i := range j.again {
		if j.again[i].Style {
			return &j.again[i]
		}
	}
	return nil
}

// startingFrom is the status while a reply that called skills starts.
func startingFrom(names []string, style *Skill) string {
	var out []string
	for _, n := range names {
		if style != nil && n == style.Name {
			out = append(out, "the "+styleTitle(*style)+" style")
		} else {
			out = append(out, "the skill "+n)
		}
	}
	return "Starting from " + strings.Join(out, " and ") + "…"
}

// applyCalled is applySkills for a message that called skills by name: a skill to build
// with is picked when only a style was called, and when the model named can't hold it all,
// the style goes without its page, then without the picked skill.
func (g *GenManager) applyCalled(ctx context.Context, gen *generation, j *skillJob, history []ChatMessage, req chatReq) ([]ChatMessage, int) {
	for _, n := range j.notes {
		gen.addNote(n)
	}
	var picked []Skill
	if len(j.cands) > 0 {
		j.need = historyTokens(history) + 2048 + j.biggest + 4000
		picked = g.app.pickSkills(ctx, j, func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) })
		if ctx.Err() != nil {
			return history, 0
		}
	}
	type form struct {
		picked  []Skill
		compact bool
	}
	forms := []form{{picked, false}}
	if j.style != nil {
		forms = append(forms, form{picked, true})
		if len(picked) > 0 {
			forms = append(forms, form{nil, true})
		}
	}
	w, who := g.app.chatWindow(req)
	var line string
	var names []string
	room := 0
	for i, f := range forms {
		line, names, room = g.app.calledLine(j, f.picked, f.compact)
		if line == "" {
			return history, 0
		}
		if room == 0 {
			break // only asked for again: a sentence, which goes
		}
		need := historyTokens(history) + estimateTokens(line) + room + 1024
		if w == 0 || need <= w {
			if i > 0 {
				what := "without its sample page"
				if len(picked) > 0 && len(f.picked) == 0 {
					what += " and without the skill picked to build with"
				}
				gen.addNote(fmt.Sprintf("%s holds %s, so the %s style went %s.", who, fmtK(w), styleTitle(*j.style), what))
			}
			break
		}
		if i == len(forms)-1 {
			var asked []string
			for _, n := range names {
				if !hasSkill(j.again, n) {
					asked = append(asked, "/"+n)
				}
			}
			gen.addNote(fmt.Sprintf("%s was left out: with it, this message and its answer would need about %s tokens, and %s holds %s. Pick a model with a bigger window.",
				strings.Join(asked, " "), fmtK(need), who, fmtK(w)))
			return history, 0
		}
	}
	style, name := calledStyle(j), ""
	if style != nil {
		name = style.Name
	}
	if g.app.layersChat(names) { // a painting in layers: then that's all it asks for (assets_layers_chat.go)
		line += "\n\n" + g.app.layersWords(req.Detail, req.pluginScope(), g.chatFolder(gen), false, false)
	} else if slices.ContainsFunc(append(append([]Skill(nil), j.called...), picked...), func(sk Skill) bool { return (sk.Assets || sk.Characters) && contains(names, sk.Name) }) { // as applySkills
		line += "\n\n" + g.app.assetsWords(req.Detail, req.pluginScope(), g.chatFolder(gen))
	} else if g.app.sceneChat(names, req.Detail) {
		if words := g.app.sceneWords(req.Detail, req.pluginScope(), g.chatFolder(gen), false); words != "" {
			line += "\n\n" + words
		}
	}
	if !g.giveSkills(gen, history, line, names, name) {
		return history, 0
	}
	if room > 0 {
		gen.emit(genEvent{Type: "status", Reason: startingFrom(names, style)})
	}
	return history, room
}
