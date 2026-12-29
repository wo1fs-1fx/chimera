package main

// Picking skills for a chat whose model has no tools (Ollama models, here or on the
// person's other computers; skills.go). Chimera reads the message itself: only when
// its words point at a skill (the skill's name or keywords) does it ask a model which
// of those the message wants, if any, with the fastest chat model already in memory
// here, else the chat's own model when it runs here. With no model here to ask, a
// message that asks to make something takes the skill its words point at most. What's
// picked goes after the message (skillLine): each skill's notes and its templates
// whole, kept with the message so later turns send it the same, and shown under it.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	skillLineMax  = 48_000 // characters of the skills that go with one message
	skillPickTime = 30 * time.Second
	skillAskMax   = 4000 // characters of the message the picker reads
	skillsPerMsg  = 2
)

// skillJob is a message whose words point at skills, to pick from before the reply, or
// that calls skills by name (skills_command.go).
type skillJob struct {
	text    string
	cands   []Skill
	model   string // the chat's model, when it runs on this computer
	biggest int    // tokens the biggest candidate's line would add
	need    int    // tokens the reply would need with it (set before picking)

	// What the message called with /names: its style and skills, those the chat was given
	// before, and what couldn't be given (said on the reply). A called message asks to
	// make something, so the words needn't (pickByWords).
	style  *Skill
	called []Skill
	again  []Skill
	notes  []string
	onto   bool // all it called adds to a page, and the chat has one: that's where it goes
	whole  bool // with onto: that page stands in a reply, where tools can't change it, so it's sent again whole
	offer  bool // it's for the page to suggest (suggestSkills): nothing goes with the message by itself
}

// commanded says whether the message called anything by name.
func (j *skillJob) commanded() bool {
	return j.style != nil || len(j.called)+len(j.again)+len(j.notes) > 0
}

// skillWords is text as lowercase words for matching, one space apart, padded.
func skillWords(s string) string {
	var b strings.Builder
	b.WriteByte(' ')
	space := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}
	return b.String()
}

// skillHits are a skill's name and keywords found in a message's words (a term with
// an s after it counts too). A name of two letters says too little: "sound fx" isn't /fx.
func skillHits(sk Skill, words string) []string {
	var hits []string
	for i, t := range append([]string{strings.ReplaceAll(sk.Name, "-", " ")}, sk.Keywords...) {
		w := skillWords(t)
		if strings.TrimSpace(w) == "" || i == 0 && len(t) < 3 {
			continue
		}
		if strings.Contains(words, w) || strings.Contains(words, strings.TrimSuffix(w, " ")+"s ") || phraseSpread(words, w) {
			hits = append(hits, strings.TrimSpace(w))
		}
	}
	return hits
}

// phraseSpread says whether a phrase's words come in order in a message with at most two
// other words between each ("first person zombie shooter" has "first person shooter"; a
// real test chat on Nov 28 missed its skill without this), one for a phrase of two words
// ("kanban style board", but not "the links on the page" for "links page"). A word may
// have an s on it.
func phraseSpread(words, phrase string) bool {
	pw, mw := strings.Fields(phrase), strings.Fields(words)
	if len(pw) < 2 {
		return false
	}
	reach := 3
	if len(pw) == 2 {
		reach = 2
	}
	same := func(m, p string) bool { return m == p || m == p+"s" }
	for i := range mw {
		if !same(mw[i], pw[0]) {
			continue
		}
		at, ok := i, true
		for _, p := range pw[1:] {
			found := -1
			for j := at + 1; j < len(mw) && j <= at+reach; j++ {
				if same(mw[j], p) {
					found = j
					break
				}
			}
			if found < 0 {
				ok = false
				break
			}
			at = found
		}
		if ok {
			return true
		}
	}
	return false
}

// skillJobFor is the skills a message's words point at, of those offered and not given
// to this chat already (in what it still sends); nil when there are none. One that adds to a page (/fx) is suggested
// (offer) again and again, since each call changes the page the chat has; by itself it goes only with a new one.
func (a *App) skillJobFor(sess *Session, text string, req chatReq, offer bool) *skillJob {
	if a.skills == nil || strings.TrimSpace(text) == "" || asksForFix(text) || forAnotherProgram(text) {
		return nil
	}
	offered := a.skills.Offered()
	if len(offered) == 0 {
		return nil
	}
	given, page := givenSkills(sess), hasPage(compactedMessages(sess))
	game := a.gameChat(sess)
	words := skillWords(text)
	var cands []Skill
	characters := -1 // whether some computer can make characters, asked once
	for _, sk := range offered {
		had := given[sk.Name]
		if sk.Adds {
			had = page && !offer
		}
		if !sk.Style && !had && !(game && sk.Game) && len(skillHits(sk, words)) > 0 { // a style only when called
			if sk.Characters || sk.Assets || sk.Layers {
				if detailOf(req.Detail) == "off" {
					continue // nothing is to be made
				}
			}
			if sk.Characters {
				if characters < 0 {
					characters = 0
					if _, _, ok, _ := assetAbilities(a.assetMakers(req.pluginScope())); ok {
						characters = 1
					}
				}
				if characters == 0 {
					continue // nothing could make its characters
				}
			}
			if sk.Layers && !a.canPaint(req) {
				continue // nor paint its layers
			}
			cands = append(cands, sk)
		}
	}
	if len(cands) == 0 {
		return nil
	}
	j := &skillJob{text: text, cands: cands, offer: offer}
	if req.Here && req.Model != "" {
		j.model = req.Model
	}
	j.biggest = biggestSkill(cands)
	return j
}

// forAnotherProgram says whether a message asks for something to use in a program of its own: a script for Blender, a colour
// table for DaVinci Resolve. Chimera's skills make pages, whatever else the words are about ("film grain", "a vignette").
func forAnotherProgram(text string) bool {
	return otherProgram.MatchString(text) && !forAPage.MatchString(text)
}

var (
	otherProgram = regexp.MustCompile(`(?i)\b(?:in|inside|with|using|via) (?:blender|bpy|ffmpeg|imagemagick|opencv|after effects|photoshop|photopea|premiere|davinci|houdini|unreal|unity|godot|mixxer)\b` +
		`|\b(?:python|blender|bpy|ffmpeg|bash|shell|powershell|applescript|after effects|photoshop|premiere|davinci|houdini|unreal|unity|godot|mixxer)(?: resolve| engine| pro)?(?: \w+)? (?:scripts?|renders?|scenes?|projects?|files?|add-?ons?|plug-?ins?|macros?|programs?|commands?|functions?|nodes?|node setups?|shaders?|materials?|luts?|presets?|projects?)\b` +
		`|\b(?:scripts?|add-?ons?|plug-?ins?|macros?|commands?|node setups?|shaders?|materials?|luts?|presets?|cube files?) (?:for|in) (?:\w+ )?(?:python|blender|ffmpeg|after effects|photoshop|premiere|davinci|houdini|unreal|unity|godot|mixxer)\b`)
	forAPage = regexp.MustCompile(`(?i)\b(?:web ?)?(?:page|site|app|game|html|browser|dashboard|canvas|three\.?js)s?\b`)
)

// suggestSkills is the skill a message's words point at, for the page to offer as a /name
// (Dec 2: skills go only when called, unless Settings lets them be picked): the one picking by
// words would choose among skillJobFor's candidates, for a message that asks to make something
// and calls none yet. Nothing is asked of a model.
func (a *App) suggestSkills(sessionID, text string, req chatReq) []string {
	if a.skills == nil || strings.TrimSpace(text) == "" || len(text) > 200<<10 || len(calledIn(text, a.skills.List())) > 0 {
		return nil
	}
	sess := &Session{}
	if sessionID != "" {
		if s, err := a.sessions.Get(sessionID); err == nil {
			sess = s
		}
	}
	j := a.skillJobFor(sess, text, req, true)
	if j == nil {
		return nil
	}
	var out []string
	for _, sk := range pickByWords(j) {
		out = append(out, sk.Name)
	}
	return out
}

// gameChat says whether the chat started from a game: its later messages get no other
// game's starting point by their words (one saying "zombies" pulled the top-down
// shooter's 19K characters into a third-person shooter, Nov 29). A /name still adds one.
func (a *App) gameChat(sess *Session) bool {
	for _, m := range sess.Messages {
		for _, n := range m.Skills {
			if sk, ok := a.skills.Get(n); ok && sk.Game {
				return true
			}
		}
	}
	return false
}

// asksForFix says whether a message is Ask it to fix that's own words (pageFixAsk): it
// asks to mend the page the chat has, so no starting point is picked for it.
func asksForFix(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, pageFixAsk) || strings.HasPrefix(text, pageOffAsk)
}

// fixWholeAsk is how Ask it to fix that's message ended before edits, asking for the whole page in
// its own words; it still does under a page a change doesn't go into (app.js).
const fixWholeAsk = "Fix that and send the whole page again, as one HTML file."

// fixAsksWholePage says whether Ask it to fix that's message asks for the whole page in its own
// words: as the version before edits wrote it (fixWholeAsk, from a chat saved then, or a tab not
// reloaded since), as it's written under a page a change doesn't go into, or in words added to it
// ("Then rewrite the whole page"). It goes as it is, with the thinking picked: not as a change
// answered with edits, nor with a line asking for the whole page again (page_edit.go). The problems
// it lists, one per "- " line, don't count.
func fixAsksWholePage(text string) bool {
	if !asksForFix(text) {
		return false
	}
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "- ") {
			continue
		}
		for _, m := range wholePageAskRe.FindAllStringSubmatchIndex(l, -1) {
			clause := l[:m[2]] // the words of its sentence before its verb
			if i := strings.LastIndexAny(clause, ".!?;:"); i >= 0 {
				clause = clause[i+1:]
			}
			if !sayNotToRe.MatchString(clause) {
				return true
			}
		}
	}
	return false
}

var (
	// wholePageAskRe is a sentence asking for the whole page to be sent: "send the whole page again, as
	// one HTML file", "then rewrite the whole page", "can you send the full page again?", "I need the
	// whole page back", "send the whole page again with the fix, please". Its verb begins the sentence
	// or follows "and", "then", "please", "can you" or "I need", and the page ends it, but for words
	// asking for it again or with the fix ("from scratch", "please"): so not "give the whole page a
	// dark background", "make the menu show on the whole page" or "don't send the whole page". Any line
	// with send, give or show before "whole page" counted; then only a verb that began a sentence did,
	// with only "again" or "as one HTML file" after the page.
	wholePageAskRe = regexp.MustCompile(`(?i)(?:^\s*|[.!?;:,]\s+|\b(?:and|then|please|also|just|so|now)\s+)(` +
		`(?:(?:can|could|would|will)\s+(?:you|u)\s+)?(?:please\s+)?` +
		`(?:send|write|rewrite|re-write|redo|regenerate|give|return|show|output|paste)(?:\s+(?:me|us|back))?(?:\s+out)?\s+` +
		`|i(?:'d|\s+would)?\s+(?:need|want|like)\s+(?:you\s+to\s+(?:send|write|rewrite|give|return|show|output|paste)(?:\s+(?:me|us|back))?\s+)?)` +
		`(?:the\s+|a\s+)?(?:whole|full|entire|complete)\s+(?:[a-z-]+\s+)?(?:page|file|html|thing|document|code)\b` +
		`(?:\s+(?:again|back|out|in full|from scratch|once more))*` +
		`(?:,?\s+(?:with|including)\s+(?:the\s+|these\s+|those\s+|that\s+|your\s+|my\s+|all\s+the\s+)?(?:fix|fixes|changes?|edits?|corrections?))?` +
		`(?:,?\s+as\s+(?:one|a|a single)\s+html\s+file)?(?:,?\s+(?:not|instead of)\s+(?:just\s+)?(?:the\s+)?(?:edits|changes))?` +
		`(?:,?\s+please)?\s*(?:[.!?]|$)`)
	// sayNotToRe is the words before such a verb that say not to: "do not, under any circumstances,"
	sayNotToRe = regexp.MustCompile(`(?i)(?:\bnot|\bnever|\bdont|n['’]t)\s*(?:,[^,]*,\s*)?$`)
)

// givenSkills are the skills a chat's messages went with, of those it still sends.
func givenSkills(sess *Session) map[string]bool {
	given := map[string]bool{}
	for _, m := range compactedMessages(sess) {
		for _, n := range m.Skills {
			given[n] = true
		}
	}
	return given
}

// biggestSkill is about how many tokens the biggest of these would add.
func biggestSkill(list []Skill) int {
	most := 0
	for _, sk := range list {
		n := 0
		for _, f := range sk.Files {
			if f.Path == "SKILL.md" || strings.HasPrefix(f.Path, "templates/") {
				n += int(f.Bytes)
			}
		}
		most = max(most, n/3+200)
	}
	return most
}

// skillPicker is the model that picks: the chat's own when it runs here (it's loaded
// for the reply anyway, so nothing else is), else the fastest chat model already in
// Ollama's memory here, else "". And the window to ask it with: the one it's loaded
// with, so asking doesn't make Ollama load it again, else the one the reply would want.
func (a *App) skillPicker(ctx context.Context, chatModel string, need int) (string, int) {
	if a.ollama == nil || !a.ollama.Running() {
		return "", 0
	}
	// A model busy with another reply or step isn't asked: Ollama would answer it only
	// after that one, so the pick waited out its 30 s and the words decided anyway (FX4's
	// chats behind the Studio's qwen3.8 replies, Nov 28).
	models := a.annotate(a.ollama.State().Models)
	pick, found := ModelInfo{}, false
	for _, m := range models {
		if chatModel != "" && normModel(m.Name) == normModel(chatModel) && m.ForChat() && autoPick(m) && !a.ollamaBusy(m.Name) {
			pick, found = m, true
			break
		}
	}
	if !found {
		for _, m := range models {
			if m.Loaded && m.ForChat() && m.ParamsB >= 3 && (!found || m.Speed() > pick.Speed()) && !a.ollamaBusy(m.Name) {
				pick, found = m, true
			}
		}
	}
	if !found {
		return "", 0
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if ps, err := a.ollama.Client().PS(pctx); err == nil {
		for _, p := range ps {
			if normModel(p.Name) == normModel(pick.Name) && p.Context >= 2048 {
				return pick.Name, p.Context
			}
		}
	}
	return pick.Name, ctxBucket(need, pick.CtxMax)
}

const skillPickPrompt = `You choose which of Chimera's skills fit a person's message. A skill is a tested starting point for making one kind of thing: notes, and a template that runs. Choose a skill only when the message asks to make, build, write, design or change that kind of thing, so the reply should be built from its template; not when the message only asks about it, or wants something else. Choose at most two, and two only when both are needed (a game and a look for it, say). Answer only with JSON: {"skills": ["name"]}, or {"skills": []} when none fits.`

// askSkillPicker asks a model which candidates the message wants.
func (a *App) askSkillPicker(ctx context.Context, model string, numCtx int, j *skillJob) ([]string, error) {
	var b strings.Builder
	b.WriteString("The skills:\n")
	names := make([]string, 0, len(j.cands))
	for _, sk := range j.cands {
		fmt.Fprintf(&b, "- %s: %s\n", sk.Name, sk.Description)
		names = append(names, sk.Name)
	}
	fmt.Fprintf(&b, "\nThe message:\n\"\"\"\n%s\n\"\"\"", capRunes(strings.TrimSpace(j.text), skillAskMax))
	format, _ := json.Marshal(map[string]any{"type": "object", "required": []string{"skills"},
		"properties": map[string]any{"skills": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": names}}}})
	pctx, cancel := context.WithTimeout(ctx, skillPickTime)
	defer cancel()
	out, err := a.ollama.Client().ChatJSON(pctx, model, []ChatMessage{{Role: "system", Content: skillPickPrompt}, {Role: "user", Content: b.String()}},
		map[string]any{"temperature": 0, "num_predict": 80, "num_ctx": numCtx}, format)
	if err != nil {
		return nil, err
	}
	var v struct {
		Skills []string `json:"skills"`
	}
	out = strings.TrimSpace(out)
	if i, k := strings.Index(out, "{"), strings.LastIndex(out, "}"); i >= 0 && k > i {
		out = out[i : k+1]
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, fmt.Errorf("its answer wasn't the JSON asked for: %q", capRunes(out, 120))
	}
	return v.Skills, nil
}

// pickNamed is the candidates named, in the order named, at most two.
func pickNamed(cands []Skill, names []string) []Skill {
	var out []Skill
	for _, n := range names {
		for _, sk := range cands {
			if sk.Name == strings.TrimSpace(n) && len(out) < skillsPerMsg && !hasSkill(out, sk.Name) {
				out = append(out, sk)
			}
		}
	}
	return out
}

func hasSkill(list []Skill, name string) bool {
	for _, sk := range list {
		if sk.Name == name {
			return true
		}
	}
	return false
}

// changeWordsRe finds one asking to add to what's there, or to change how it looks: enough for a skill that adds to a page.
var changeWordsRe = regexp.MustCompile(`(?i)\b(add|put|give|use|apply|turn|change|want|try|needs?)\b`)

// makeWordsRe finds a message asking to make something.
var makeWordsRe = regexp.MustCompile(`(?i)\b(make|making|build|create|write|code|program|design|develop|generate|remake|i want|i need|give me|can you do|let'?s do)\b`)

// pickGeneric are keywords that turn up in most requests and so count half when the
// words decide (singular, as pickByWords counts a word and its plural once).
var pickGeneric = map[string]bool{"game": true, "app": true, "page": true, "site": true, "website": true, "web site": true,
	"ui": true, "style": true, "styling": true, "css": true, "component": true, "menu": true}

// pickByWords is the pick without a model: for a message that asks to make something,
// the candidate its words point at most (a word no other candidate has counts double).
// A message that called a style is asking to make something, whatever its words.
func pickByWords(j *skillJob) []Skill {
	text := strings.TrimSpace(j.text)
	if strings.HasSuffix(text, "?") && !regexp.MustCompile(`(?i)^(can|could|would|will) you\b`).MatchString(text) {
		return nil
	}
	if !makeWordsRe.MatchString(text) && !j.commanded() {
		if !j.offer || !changeWordsRe.MatchString(text) {
			return nil
		}
		c := *j // "add a VHS look to my game"
		if c.cands = slices.DeleteFunc(slices.Clone(j.cands), func(sk Skill) bool { return !sk.Adds }); len(c.cands) == 0 {
			return nil
		}
		j = &c
	}
	words := skillWords(j.text)
	seen := map[string]int{}
	hits := make([][]string, len(j.cands))
	for i, sk := range j.cands {
		// A word and its plural ("zombie", "zombies") are one hit.
		one := map[string]bool{}
		for _, h := range skillHits(sk, words) {
			if k := strings.TrimSuffix(h, "s"); !one[k] {
				one[k] = true
				hits[i] = append(hits[i], k)
			}
		}
		for _, h := range hits[i] {
			seen[h]++
		}
	}
	type scored struct {
		i, score int
	}
	var list []scored
	for i := range j.cands {
		s := 0
		for _, h := range hits[i] {
			n := 2 * len(strings.Fields(h))           // a longer phrase says more: "first person shooter" over "shooter"
			if pickGeneric[h] || pickGeneric[h+"s"] { // h has lost a last s: "css" is "cs" here
				n = 1 // "game" says less than "minesweeper" (canvas-game took "a minesweeper game" on a tie)
			}
			s += n
			if seen[h] == 1 {
				s += n
			}
		}
		list = append(list, scored{i, s})
	}
	sort.SliceStable(list, func(x, y int) bool { return list[x].score > list[y].score })
	if len(list) == 0 || list[0].score == 0 {
		return nil
	}
	best := j.cands[list[0].i]
	alone := artAlone.MatchString(text)
	// "A pixel art platformer": the game's own starting point, and what its pictures are drawn with. "Sprites for my
	// platformer": those alone.
	for _, o := range list[1:] {
		switch sk := j.cands[o.i]; {
		case o.score == 0:
		case alone && best.Game && sk.WithGames:
			return []Skill{sk}
		case alone:
		case best.WithGames && sk.Game:
			return []Skill{sk, best}
		case best.Game && sk.WithGames:
			return []Skill{best, sk}
		}
	}
	return []Skill{best}
}

// artAlone finds a message that wants pictures for a game, not the game: "sprites for my platformer".
var artAlone = regexp.MustCompile(`(?i)\b(art|sprites?|sprite ?sheets?|textures?|tiles?|tile ?sets?|icons?|graphics|pictures?|characters?|items?)\b[^.!?\n]{0,80}?\bfor\b`)

// pickSkills decides which skills go with a message.
func (a *App) pickSkills(ctx context.Context, j *skillJob, status func(string)) []Skill {
	if model, numCtx := a.skillPicker(ctx, j.model, j.need); model != "" {
		status("Seeing whether one of Chimera's skills fits…")
		names, err := a.askSkillPicker(ctx, model, numCtx, j)
		if err == nil {
			return pickNamed(j.cands, names)
		}
		if ctx.Err() != nil {
			return nil
		}
		log.Printf("skills: %s couldn't pick (%v), so the message's words decide", model, err)
	}
	return pickByWords(j)
}

// skillLine is what goes after a message for the skills picked: each one's notes and
// templates whole, in fences they can't close, up to skillLineMax characters.
func (a *App) skillLine(picked []Skill, message string) (string, []string) {
	var b strings.Builder
	var names []string
	for _, sk := range picked {
		if part := a.skillSection(sk, message, b.Len(), sk.Adds && len(picked) > 1); part != "" {
			b.WriteString(part)
			names = append(names, sk.Name)
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	which := "a tested skill from Chimera fits this message: " + names[0]
	if len(names) > 1 {
		which = "tested skills from Chimera fit this message: " + strings.Join(names, " and ")
	}
	head := "[Chimera: " + which + ". Its notes and template follow; the template was run in a browser and works as it is. " +
		"Build your answer from it: keep what works and change what the message asks for. Plan in a few lines; don't write the code out while you think, " +
		"write it once, in your answer, as one complete HTML file in a single ```html code block, and say which skill you started from. " +
		"This is a starting point from Chimera, not something the person wrote.]"
	return head + b.String(), names
}

// skillSection is one skill's part of the line: its notes and the templates that go with
// this message, given what's in the line already; "" when there's no room for any.
// bare leaves the templates out: a skill that adds to a page has another to go onto.
func (a *App) skillSection(sk Skill, message string, before int, bare bool) string {
	notes := fmt.Sprintf("\n\n## The skill %s: its notes\n\n%s", sk.Name, strings.TrimSpace(a.skills.Body(sk.Name)))
	if bare {
		return notes
	}
	templates, others := skillTemplatesFor(sk, message)
	named := len(others) > 0
	// The templates that fit, in order; one that doesn't is left out and named, so a
	// skill of three 16,000-character games still goes with its first two (Nov 28).
	var blocks []string
	var crowded []string
	used := before + len(notes) + 300
	for _, p := range templates {
		text, err := a.skills.Read(sk.Name, p)
		if err != nil {
			continue
		}
		fence := tickFence(text)
		block := fmt.Sprintf("\n\n## The skill %s: %s, tested as it is\n\n%s%s\n%s\n%s", sk.Name, p, fence, fenceLang(p), strings.TrimRight(text, "\n"), fence)
		if used+len(block) > skillLineMax {
			crowded = append(crowded, p)
			continue
		}
		used += len(block)
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return "" // too much with what's there already
	}
	var part strings.Builder
	part.WriteString(notes)
	switch {
	case named && len(crowded) == 0:
		fmt.Fprintf(&part, "\n\n(It also has %s, left out here: the message names the one below.)", strings.Join(others, ", "))
	case len(crowded) > 0:
		fmt.Fprintf(&part, "\n\n(It also has %s, left out here for room: a message that names one gets it.)", strings.Join(append(others, crowded...), ", "))
	}
	for _, bl := range blocks {
		part.WriteString(bl)
	}
	return part.String()
}

// skillRoomFor is the room a reply needs to rewrite the biggest template a skill goes
// with for this message.
func skillRoomFor(sk Skill, message string) int {
	send, _ := skillTemplatesFor(sk, message)
	most := 0
	for _, f := range sk.Files {
		if contains(send, f.Path) {
			most = max(most, int(f.Bytes)/3)
		}
	}
	return most
}

// tickFence is a run of backticks longer than any in text, so text can't close it
// (attach.go's codeFence uses ~, which a model might copy into a reply the page won't preview).
func tickFence(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

// chatWindow is the window of the model a chat names outright, with where it runs: this
// computer's (here), or another computer's (target), as the network reports it there.
// 0 when the network picks the model.
func (a *App) chatWindow(req chatReq) (int, string) {
	m, where, ok := a.chatModel(req)
	switch {
	case !ok:
		return 0, ""
	case where == "":
		return m.CtxMax, m.Name + " here"
	}
	return m.CtxMax, m.Name + " on " + where
}

// chatModel is the model a chat names, run here (where "") or on the computer picked
// (where is its name); false when the chat leaves the choice to the network.
func (a *App) chatModel(req chatReq) (ModelInfo, string, bool) {
	if req.Model == "" {
		return ModelInfo{}, "", false
	}
	if req.Here {
		for _, m := range a.annotate(a.ollama.Offered()) {
			if normModel(m.Name) == normModel(req.Model) {
				return m, "", true
			}
		}
		return ModelInfo{}, "", false
	}
	if req.Target != "" && a.node != nil {
		for _, d := range a.node.devices() {
			if d.ID != req.Target {
				continue
			}
			for _, m := range d.Models {
				if normModel(m.Name) == normModel(req.Model) {
					return m, d.Name, true
				}
			}
		}
	}
	return ModelInfo{}, "", false
}

// applySkills picks skills for a reply's message, keeps the line with the message
// and puts it on the history's newest message. It gives the history as it goes, and
// the room the answer needs besides (it rewrites the templates sent), for the window.
// A model named outright whose window can't hold all that isn't given the skill: its
// answer would be cut off (FX4's gemma4:12b holds 8K, Nov 28), and the reply says so.
func (g *GenManager) applySkills(ctx context.Context, gen *generation, j *skillJob, history []ChatMessage, req chatReq) ([]ChatMessage, int) {
	if j == nil || len(history) == 0 || g.app.skills == nil {
		return history, 0
	}
	if j.commanded() {
		return g.applyCalled(ctx, gen, j, history, req)
	}
	j.need = historyTokens(history) + 2048 + j.biggest
	picked := g.app.pickSkills(ctx, j, func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) })
	if len(picked) == 0 || ctx.Err() != nil {
		return history, 0
	}
	line, names := g.app.skillLine(picked, j.text)
	if line == "" {
		return history, 0
	}
	// What Chimera can make goes with a skill that asks for models: assets, or characters
	// alone (third-person-duel), whose chat may ask for its sky and ground too, as an
	// engine reading that skill is told (read_skill).
	if g.app.layersChat(names) { // a painting in layers (assets_layers.go)
		line += "\n\n" + g.app.layersWords(req.Detail, req.pluginScope(), g.chatFolder(gen), false, false)
	} else if slices.ContainsFunc(picked, func(sk Skill) bool { return (sk.Assets || sk.Characters) && contains(names, sk.Name) }) {
		line += "\n\n" + g.app.assetsWords(req.Detail, req.pluginScope(), g.chatFolder(gen))
	} else if g.app.sceneChat(names, req.Detail) { // a scene full of things (assets_scene.go)
		if words := g.app.sceneWords(req.Detail, req.pluginScope(), g.chatFolder(gen), false); words != "" {
			line += "\n\n" + words
		}
	}
	// The answer rewrites one template of each skill, so its room is the biggest one sent.
	room := 512
	for _, sk := range picked {
		if contains(names, sk.Name) {
			room += skillRoomFor(sk, j.text)
		}
	}
	if w, who := g.app.chatWindow(req); w > 0 {
		if need := historyTokens(history) + estimateTokens(line) + room + 1024; need > w {
			gen.emit(genEvent{Type: "note", Reason: fmt.Sprintf("Chimera's skill %s was left out: with it, this message and its answer would need about %s tokens, and %s holds %s. Pick a model with a bigger window to have it start from the skill.",
				strings.Join(names, " and "), fmtK(need), who, fmtK(w))})
			return history, 0
		}
	}
	if !g.giveSkills(gen, history, line, names, "") {
		return history, 0
	}
	gen.emit(genEvent{Type: "status", Reason: "Starting from the skill " + strings.Join(names, " and ") + "…"})
	return history, room
}

// giveSkills keeps the line with the message and puts it on the history's newest one:
// the skills it went with, their names, and the style among them (if called).
func (g *GenManager) giveSkills(gen *generation, history []ChatMessage, line string, names []string, style string) bool {
	if words := g.putSkillsBeside(gen, names); words != "" { // duo.js beside the page (skills_beside.go)
		line += "\n\n" + words
	}
	edit := "" // the line on the page it went with, which stays last (page_edit.go)
	_, err := g.app.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if s.Messages[i].GenID == gen.id && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].SkillLine, s.Messages[i-1].Skills, s.Messages[i-1].Style = line, names, style
				edit = s.Messages[i-1].EditLine
			}
		}
	})
	if err != nil {
		return false
	}
	g.app.skills.MarkUsed(names...)
	for _, n := range names { // its page is played once it's written (page_play.go)
		if !contains(gen.skillNames, n) {
			gen.skillNames = append(gen.skillNames, n)
		}
	}
	history[len(history)-1].Content = beforeEditLine(history[len(history)-1].Content, line, edit)
	gen.emit(genEvent{Type: "attached"})
	return true
}

// skillTemplatesFor is which of a skill's templates go with a message: of a skill with
// several (grid-games has snake and tic-tac-toe), the ones whose names the message uses,
// else all of them; and the ones left out.
func skillTemplatesFor(sk Skill, message string) (send, left []string) {
	var all []string
	for _, f := range sk.Files {
		if strings.HasPrefix(f.Path, "templates/") {
			all = append(all, f.Path)
		}
	}
	if len(all) < 2 {
		return all, nil
	}
	words := strings.Fields(skillWords(message))
	for _, p := range all {
		if templateNamed(strings.TrimSuffix(path.Base(p), path.Ext(p)), words) {
			send = append(send, p)
		} else {
			left = append(left, p)
		}
	}
	if len(send) == 0 {
		return all, nil
	}
	return send, left
}

// templateGeneric are words a template's name may have that don't tell it apart
// ("game-2048" is named by "a 2048 game" and by "2048").
var templateGeneric = map[string]bool{"game": true, "games": true, "app": true, "page": true, "site": true, "template": true}

// templateNamed says whether a message's words name a template: all the words of its
// name but the generic ones, in any order ("2048" for game-2048), or its name written
// as one word or split ("tic tac toe" or "tictactoe" for tic-tac-toe, "mine sweeper" for
// minesweeper); a word may have an s on it, or lack the name's ("checker" for checkers).
func templateNamed(base string, words []string) bool {
	same := func(a, b string) bool {
		return a == b || a == b+"s" || a+"s" == b
	}
	has := func(w string) bool {
		for _, m := range words {
			if same(m, w) {
				return true
			}
		}
		return false
	}
	parts := strings.Fields(skillWords(strings.NewReplacer("-", " ", "_", " ").Replace(base)))
	if len(parts) == 0 {
		return false
	}
	var telling []string
	for _, w := range parts {
		if !templateGeneric[w] {
			telling = append(telling, w)
		}
	}
	if len(telling) > 0 {
		all := true
		for _, w := range telling {
			all = all && has(w)
		}
		if all {
			return true
		}
	}
	joined := strings.Join(parts, "")
	for i := range words {
		run := ""
		for k := i; k < len(words) && k < i+3; k++ {
			run += words[k]
			if same(run, joined) {
				return true
			}
		}
	}
	return false
}
