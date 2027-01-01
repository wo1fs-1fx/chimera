package main

// A chat message that comes with a picture is a job for a plugin. The app asks
// the hub which plugins fit the request (the most relevant first, the best rated
// among those that match about as well; rankPluginCandidates) and
// runs the plugin on whichever computer has it. That computer also lets a model
// of its own turn the request's words into the plugin's options ("light from
// the left, darker shadow"), so asking for someone else's plugin never spins up
// the asker's GPU. The pictures the plugin makes come back into the chat, and
// the stars you give the reply go to that plugin.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type pluginChoice struct {
	PluginCandidate
	local bool   // installed on this computer; run it here
	why   string // why this one, for the reply's note ("2 Heads could do this; …")
	use   string // for the picture above: "edit", "3d" or "video" (headForEdit); "song" for the song above (headForSong)
}

// pluginScope is where the request may run, for picking its Head.
func (r chatReq) pluginScope() pluginScope {
	return pluginScope{Target: r.Target, Private: r.Private, Offline: r.Offline}
}

// elsewhere says whether scope pins the request to another computer, so a
// Head installed here mustn't stand in.
func (a *App) elsewhere(scope pluginScope) bool {
	return scope.Target != "" && scope.Target != a.config().DeviceID
}

// headRunsHere says whether a Head is installed on this computer and able to
// run here. Only such a Head is the person's own, which may use this
// computer's GPU; an installed copy that can't run here doesn't count.
func (a *App) headRunsHere(id string) bool {
	p := a.tools.Plugin(id)
	return p != nil && p.Probe.Have && p.Err == ""
}

// runPlugin answers a message with a Head. img is nil for a request made of words alone.
func (g *GenManager) runPlugin(gen *generation, req chatReq, text string, img *SessionFile, data []byte, picked *pluginChoice) {
	gen.factsLeft() // a Head makes it, and no page that facts would go into
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far (while an engine gave way, say)
		cancel()
	}
	gen.mu.Unlock()
	final := g.app.runPluginChat(ctx, gen, req, text, img, data, picked)
	gen.emit(final)
	g.saveResult(gen)
	g.forgetLater(gen)
}

func (a *App) runPluginChat(ctx context.Context, gen *generation, req chatReq, text string, img *SessionFile, data []byte, picked *pluginChoice) genEvent {
	var choice pluginChoice
	var why string
	if picked != nil {
		choice, why = *picked, picked.why
	} else {
		mime := ""
		if img != nil {
			mime = img.MIME
		}
		var err error
		if choice, why, err = a.choosePlugin(ctx, text, mime, req.pluginScope()); err != nil {
			return genEvent{Type: "error", Error: err.Error()}
		}
	}
	gen.emit(genEvent{Type: "plugin", Plugin: choice.ID, Model: choice.Name})
	// The reply shows one note, so each new line is added to it rather than
	// replacing it. Lines from the computer running the plugin go when the step
	// is retried on another one.
	var mine, theirs []string
	showNotes := func() {
		gen.emit(genEvent{Type: "note", Reason: strings.Join(append(append([]string{}, mine...), theirs...), " ")})
	}
	add := func(to *[]string, s string) {
		s = strings.TrimSpace(s)
		if s == "" || slices.Contains(mine, s) || slices.Contains(theirs, s) { // a reconnect replays the worker's note
			return
		}
		*to = append(*to, s)
		showNotes()
	}
	note := func(s string) { add(&mine, s) }
	note(why)
	// No options: the computer that runs the plugin reads them from the request
	// with its own model (withPluginOptions).
	if img != nil && choice.use == "" && shapesOneThing(choice.PluginCandidate) { // (the picture above was readied before: pictureAbove)
		gen.emit(genEvent{Type: "status", Reason: "Looking at what's in the picture…"})
		cut, said := thingAlone(ctx, data)
		if cut != nil {
			f := *img
			f.Name, f.MIME = strings.TrimSuffix(f.Name, path.Ext(f.Name))+".png", "image/png"
			img, data = &f, cut
		}
		note(said)
	}
	in := map[string]any{
		"request": text,
		"return":  "files", // Chimera reads the files from the output folder
	}
	if img != nil {
		in["image"] = map[string]string{"name": img.Name, "data_base64": base64.StdEncoding.EncodeToString(data)}
	}
	input, _ := json.Marshal(in)
	input, no := childSafeInput(input, drawsOrFilms(choice.Produces)) // pictures_children.go
	if no != "" {
		return genEvent{Type: "error", Error: no}
	}

	saved := map[string]bool{} // a reconnect replays the files; keep each once
	keep := func(f *StepFile, mime string, data []byte, said string) {
		sf, err := a.sessions.SaveFile(gen.sessionID, f.Name, mime, data)
		if err != nil {
			note("Couldn't save " + f.Name + ": " + err.Error())
			return
		}
		if said != "" {
			sf.Note = said
		}
		gen.emit(genEvent{Type: "file", File: &sf})
	}
	// Its models are kept once it's through: a look at which way up one stands may take some seconds, and what a tool
	// says is read as it comes.
	type aModel struct {
		*StepFile
		mime string
	}
	var models []aModel
	finish := func(final genEvent) genEvent {
		for _, f := range models {
			glb, said := oneSided(paintUpright(f.Data)), ""
			if !isGLB(StepFile{Data: data}) { // a model that was handed in lies as its person wants it
				glb, said = standsRight(ctx, glb, data, func(ctx context.Context, sheet []byte) (int, bool) {
					gen.emit(genEvent{Type: "status", Reason: "Looking at which way up it stands…"})
					return a.askWay(ctx, req.pluginScope(), sheet)
				})
			}
			if boarded(f.Data) { // (then its paint is no patchwork's fault)
				said = strings.TrimSpace(said + " " + boardSaid)
			} else if quilted(glb) {
				said = strings.TrimSpace(said + " " + quiltSaid)
			} else if data == nil {
				said = strings.TrimSpace(said + " " + realSaid(text))
			}
			keep(f.StepFile, f.mime, glb, said)
		}
		return final
	}
	emit := func(ev genEvent) {
		switch ev.Type {
		case "note": // from the computer running the plugin: the options it read
			add(&theirs, ev.Reason)
			return
		case "requeued":
			if len(theirs) > 0 {
				theirs = nil
				showNotes()
			}
		case "file":
			f := ev.raw
			if f == nil || len(f.Data) == 0 || saved[f.SHA256+f.Name] {
				return
			}
			saved[f.SHA256+f.Name] = true
			mime := sniffMIME(f.Name, f.Data) // .glb and the like detect as octet-stream by bytes alone
			if len(choice.Produces) > 0 && !acceptsType(choice.Produces, mime) {
				note(fmt.Sprintf("Left out %s: %s says it makes %s, not %s.",
					f.Name, choice.Name, strings.Join(choice.Produces, ", "), mime))
				return
			}
			if isGLB(*f) {
				models = append(models, aModel{f, mime})
				return
			}
			keep(f, mime, f.Data, "")
			return
		}
		gen.emit(ev)
	}

	if choice.waits {
		err := a.waitForHead(ctx, choice.ID, req.pluginScope(), func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) })
		if ctx.Err() != nil {
			return genEvent{Type: "cancelled"}
		} else if err != nil {
			return genEvent{Type: "error", Error: err.Error()}
		}
	}
	if !choice.local {
		c, err := a.node.client()
		if err == nil {
			sreq := submitReq{Kind: "run_plugin", Plugin: choice.ID, Input: input, Target: req.Target, Private: req.Private,
				Purpose: "Head: " + choice.Name, Person: !gen.led, Led: gen.led} // (as a chat's and a run's: the hub doesn't give them up behind a message that waits there)
			id, serr := c.HandIn(ctx, sreq, 30*time.Second)
			if serr != nil && ctx.Err() != nil {
				return finish(genEvent{Type: "cancelled"})
			}
			if serr == nil {
				gen.mu.Lock()
				gen.stepID = id
				gen.mu.Unlock()
				return finish(a.followStep(ctx, c, id, emit))
			}
			if !a.headRunsHere(choice.ID) || req.Target != "" {
				return genEvent{Type: "error", Error: friendlyNetErr(serr, "the hub")}
			}
			note("Nobody else could run " + choice.Name + " right now, so it ran on your computer.")
		} else if !a.headRunsHere(choice.ID) {
			return genEvent{Type: "error", Error: err.Error()}
		}
	}
	return finish(a.runPluginHere(ctx, gen, choice.PluginCandidate, input, emit))
}

// runPluginHere runs a plugin on this computer (not through the network): one
// installed here, so the person's own, and this computer reads its options too.
func (a *App) runPluginHere(ctx context.Context, gen *generation, p PluginCandidate, input []byte, emit func(genEvent)) genEvent {
	cfg := a.config()
	emit(genEvent{Type: "assigned", Device: cfg.DeviceID, DeviceName: cfg.DeviceName, Owner: cfg.Owner, Model: p.Name, Local: true})
	progress := func(msg string, f float64) {
		if f < 0 {
			f = 0
		}
		emit(genEvent{Type: "status", Reason: msg, Fraction: f})
	}
	read := false
	input, optNote, _ := a.withPluginOptions(ctx, p.ID, input, true, func(msg string) { read = true; progress(msg, 0) })
	if optNote != "" {
		emit(genEvent{Type: "note", Reason: optNote})
	}
	if read {
		progress("Starting "+p.Name, 0)
	}
	res := a.runPlugin(ctx, "here-"+gen.id, p.ID, input, progress)
	switch {
	case res.Cancelled:
		return genEvent{Type: "cancelled", Local: true}
	case !res.OK:
		return genEvent{Type: "error", Error: res.Error}
	}
	if res.Summary == "" {
		res.Summary = fmt.Sprintf("%s made %s.", p.Name, plural(len(res.Files), "file"))
	}
	emit(genEvent{Type: "delta", Content: res.Summary})
	for i := range res.Files {
		emit(genEvent{Type: "file", raw: &res.Files[i]})
	}
	return genEvent{Type: "done", Free: true, Local: true}
}

// choosePlugin picks the plugin for a request: the network's answer when this
// computer is in one (relevant plugins on the devices the request may run on,
// ranked by rankPluginCandidates), otherwise the best of those installed here,
// ranked the same way.
func (a *App) choosePlugin(ctx context.Context, text, mime string, scope pluginScope) (pluginChoice, string, error) {
	if a.askHub(scope.Offline) { // not while the hub is out of reach (hub_reach.go)
		if c, err := a.node.client(); err == nil {
			sctx, sc := context.WithTimeout(ctx, 10*time.Second)
			cands, err := a.headsInNetwork(sctx, c, text, mime, scope)
			sc()
			if err == nil && len(cands) > 0 && (!cands[0].waits || a.elsewhere(scope) || len(a.localPluginCandidates(text, mime)) == 0) {
				best := cands[0]
				why := ""
				if len(cands) > 1 {
					why = fmt.Sprintf("%d Heads could do this; %s fits it best.", len(cands), best.Name)
				}
				return pluginChoice{PluginCandidate: best}, why, nil
			}
		}
	}
	if a.elsewhere(scope) {
		return pluginChoice{}, "", errors.New("The computer picked in Run on has no Head that can do that. Pick another one, or Best available.")
	}
	local := a.localPluginCandidates(text, mime)
	if len(local) > 0 {
		return pluginChoice{PluginCandidate: local[0], local: true}, "", nil
	}
	if mime == "" {
		return pluginChoice{}, "", errors.New("No Head in the pool can make that yet.")
	}
	return pluginChoice{}, "", errors.New("No Head in the pool can do that with a picture yet. Install one (Settings → Heads) or ask without the picture.")
}

// headForText decides whether a message made of words alone is a job for a Head
// (an image generator, a 3D mesh maker, …) rather than a chat model. It is the
// "should a tool handle this?" check: first, are there Heads online that run
// from words and match the request at all; then a quick yes/no from the fastest
// model, with the Head's own description in front of it, so Heads don't take
// over ordinary conversation ("how does image generation work?" stays a chat).
// On a no, the next Head is asked about, up to headGateHeads. With no model to
// ask, or none that answers in time (gateMost), only a very strong word match
// counts, or a message that names what's to be made, for the first Head. What the
// words rule out for sure is never asked about (head_words.go). Returns the
// Head when one should run.
func (a *App) headForText(ctx context.Context, text string, scope pluginScope) *pluginChoice {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return a.headFor(ctx, text, "", scope)
}

// headForPicture is headForText for a message with one picture (of type mime) and Best
// available (Dec 2): the first Head the gate says the request is a job for ("add a soft
// studio shadow"), else nil and a model that sees answers ("build a site with this as its
// hero"). A picture with no words goes to the Head that takes it, as every picture did
// before.
func (a *App) headForPicture(ctx context.Context, text, mime string, scope pluginScope) *pluginChoice {
	return a.headFor(ctx, text, mime, scope)
}

func (a *App) headFor(ctx context.Context, text, mime string, scope pluginScope) *pluginChoice {
	ctx = (*generation)(nil).gateTime(ctx) // its questions share their time, if they don't yet
	asks := readHeadAsk(text)              // what the words say for sure comes before anybody is asked (head_words.go)
	var cands []PluginCandidate
	local := false
	if a.askHub(scope.Offline) { // not while the hub is out of reach (hub_reach.go)
		if c, err := a.node.client(); err == nil {
			sctx, sc := context.WithTimeout(ctx, 8*time.Second)
			cands, _ = a.headsInNetwork(sctx, c, text, mime, scope)
			cands = asks.left(cands, mime != "")
			sc()
		}
	}
	if (len(cands) == 0 || cands[0].waits) && !a.elsewhere(scope) {
		if own := asks.left(a.localPluginCandidates(text, mime), mime != ""); len(own) > 0 { // rather than wait for another computer's
			cands, local = own, true
		}
	}
	if len(cands) == 0 {
		return nil
	}
	best := cands[0]
	if strings.TrimSpace(text) == "" { // a picture alone: nothing to ask about
		choice := &pluginChoice{PluginCandidate: best, local: local}
		if len(cands) > 1 {
			choice.why = fmt.Sprintf("%d Heads could do this; %s fits it best.", len(cands), best.Name)
		}
		return choice
	}
	// The gate is asked about the Heads in order until one is a yes, up to
	// headGateHeads. Someone else's Head is decided on another computer, never this
	// one; a Head that runs here is the person's own, and this computer may help decide.
	for i, p := range cands[:min(len(cands), headGateHeads)] {
		mine := local || a.headRunsHere(p.ID)
		use, asked := a.headGate(ctx, p, text, !mine, scope.Offline)
		if !asked { // no model around to ask, or none that answered in time: only a request that plainly names the Head's job
			if i == 0 {
				use = ctx.Err() == nil && (best.Relevance >= headWordsSure || mime == "" && asks.names(best))
			}
			if !use {
				return nil // and no other Head is asked about
			}
		}
		if use {
			choice := &pluginChoice{PluginCandidate: p, local: local}
			if len(cands) > 1 {
				choice.why = fmt.Sprintf("%d Heads could do this; %s fits it best.", len(cands), p.Name)
			}
			return choice
		}
	}
	return nil
}

// headGateHeads is how many Heads the gate is asked about for one request, in the hub's
// order, until one is a yes. The first can be a no for something the next one does: with a
// photo, "make this car a game asset" was a no for comfyui-3d and a yes for hunyuan3d-mac
// (Hydra 1.0 on FX4, 3 Dec). A question is a no for each, so this keeps what that costs to a
// few quick checks (about 0.1 s each there). Every Head the gate said yes to on FX4 was the
// first or second asked.
const headGateHeads = 3

// headPicture is the picture the chat's last reply was, when a Head made it and it
// finished: the one a message of words alone may be asking to change. nil otherwise,
// so a picture from further back is never picked up again.
func headPicture(msgs []SessionMessage) *SessionFile {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "assistant" {
			continue
		}
		if m.Plugin == "" || m.Status != "" {
			return nil
		}
		if slices.ContainsFunc(m.Files, modelOrVideo) {
			return nil // a 3D Head's preview or a rig's poses sheet isn't the picture the reply was
		}
		for j := len(m.Files) - 1; j >= 0; j-- {
			switch m.Files[j].MIME {
			case "image/png", "image/jpeg", "image/webp":
				f := m.Files[j]
				return &f
			}
		}
		return nil
	}
	return nil
}

// modelOrVideo says whether a Head's file is a 3D model or a video (by its type, or its
// name when the type is unknown).
func modelOrVideo(f SessionFile) bool {
	if strings.HasPrefix(f.MIME, "model/") || strings.HasPrefix(f.MIME, "video/") {
		return true
	}
	name := strings.ToLower(f.Name)
	for _, ext := range []string{".glb", ".gltf", ".obj", ".fbx", ".stl", ".ply", ".usdz", ".mp4", ".webm", ".mov"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// pictureUse is one thing a message after a picture may ask for, with the
// words a gate judges it by: change the picture, make a 3D model or a video from
// it, or draw it again as an SVG.
type pictureUse struct {
	kind  string // "edit", "3d", "video" or "svg"
	frame string // the question for the gate, with %q for the person's words
	why   string // the note shown with the reply
	hints []string
	named bool // asked about only when one of the hints is in the message: nobody asks for an SVG without a word for it
	fits  func(PluginCandidate) bool
}

const pictureBefore = "The reply just before in this chat was a picture. Now the person says: %q. "

var pictureUses = []pictureUse{
	{kind: "edit", why: "Changing the picture above.",
		frame: pictureBefore + "Answer yes only if they are asking to change that picture (add, remove, replace, " +
			"move, recolour or restyle something in it), not if they ask a question about it, comment on it, " +
			"or want something else made from it, such as a 3D model or a video.",
		fits: editsPictures},
	{kind: "3d", why: "Making a 3D model from the picture above.",
		frame: pictureBefore + "Answer yes only if they are asking to turn that picture, or what is in it, into a 3D " +
			"model, mesh or object, not if they ask a question about it or want the picture changed.",
		hints: []string{"3d", "3-d", "mesh", "model", "glb", "gltf", "obj", "sculpt", "print", "rig"},
		fits:  func(p PluginCandidate) bool { return producesKind(p, "model/") }},
	{kind: "video", why: "Making a video from the picture above.",
		frame: pictureBefore + "Answer yes only if they are asking to make a video, clip or animation from that " +
			"picture (bring it to life, make it move), not if they ask a question about it or want a still picture changed.",
		hints: []string{"video", "animat", "clip", "moving", "motion", "alive", "gif", "mp4", "film", "movie"},
		fits:  func(p PluginCandidate) bool { return producesKind(p, "video/") }},
	{kind: "svg", why: "Drawing the picture above as an SVG.", named: true,
		frame: pictureBefore + "Answer yes only if they are asking to have that picture as an SVG or another vector file " +
			"(vectorized or traced), not if they ask a question about it, want it changed, or want something else drawn.",
		hints: []string{"svg", "vector", "vectoris", "vectoriz", "trac"},
		fits:  drawsSVG},
}

// pictureUseOrder puts the uses whose words appear in the message first, so
// "turn it into a 3D model" is asked about 3D before an editor that could
// restyle the picture says yes to it. Editing stays first otherwise.
func pictureUseOrder(text string) []pictureUse {
	low := strings.ToLower(text)
	out := slices.Clone(pictureUses)
	slices.SortStableFunc(out, func(x, y pictureUse) int {
		return boolRank(mentions(low, y.hints)) - boolRank(mentions(low, x.hints))
	})
	return out
}

// hintEndings are what may follow a hint in a word of the message: "rigged", "animation",
// "meshes", "3d-printed".
var hintEndings = []string{"", "s", "es", "e", "d", "ed", "er", "ers", "ing", "ion", "ions", "able",
	"ped", "ping", "ged", "ging", "led", "ling", "ure", "or"}

// mentions says whether one of the hints is a word of the message (low, in lower case), or
// starts one with a common ending: "rig" in "rig it" and "rigged", not in "right" or
// "brighter"; "moving", not "removing"; "gif", not "gift".
func mentions(low string, hints []string) bool {
	for _, h := range hints {
		for i := 0; i < len(low); {
			j := strings.Index(low[i:], h)
			if j < 0 {
				break
			}
			at, end := i+j, i+j+len(h)
			if at == 0 || !wordByte(low[at-1]) {
				rest := end
				for rest < len(low) && wordByte(low[rest]) {
					rest++
				}
				if slices.Contains(hintEndings, low[end:rest]) {
					return true
				}
			}
			i = at + 1
		}
	}
	return false
}

// wordByte says whether a byte is a letter or digit of a word (ASCII).
func wordByte(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' }

// pictureCandidates splits the Heads that take the picture by what they would
// make from it; editors that say so ("image-edit") come first among editors.
// Heads keep the hub's order (relevance, then rating) otherwise.
func pictureCandidates(cands []PluginCandidate, use pictureUse) []PluginCandidate {
	out := slices.DeleteFunc(slices.Clone(cands), func(p PluginCandidate) bool { return !use.fits(p) })
	if use.kind == "edit" {
		slices.SortStableFunc(out, func(x, y PluginCandidate) int {
			return boolRank(slices.Contains(y.Caps, "image-edit")) - boolRank(slices.Contains(x.Caps, "image-edit"))
		})
	}
	return out
}

// headForEdit decides whether a message of words alone, sent right after a picture
// a Head made, asks for something done with that picture: changed ("add a goblin
// driving"), turned into a 3D model, made into a video, or drawn as an SVG. If so it returns a
// Head that takes the picture (mime) and makes that. For each kind of thing the
// best Head is asked (by the gate) in the order pictureUseOrder gives; the first
// yes wins. nil when the words are about something else, or no Head takes
// pictures. The words say what to do with the picture ("add a goblin driving"),
// not which tool does it, so every Head that takes the picture counts: those its
// own words match come first, then the rest. A Head that can only draw is asked
// about a change as one that draws it anew when it will (redraws, gateWords).
func (a *App) headForEdit(ctx context.Context, text, mime string, scope pluginScope, redraws bool) *pluginChoice {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	ctx = (*generation)(nil).gateTime(ctx)
	var cands []PluginCandidate
	local := false
	if a.askHub(scope.Offline) { // not while the hub is out of reach (hub_reach.go)
		if c, err := a.node.client(); err == nil {
			sctx, sc := context.WithTimeout(ctx, 8*time.Second)
			cands, _ = a.headsInNetwork(sctx, c, text, mime, scope)
			if all, err := a.headsInNetwork(sctx, c, "", mime, scope); err == nil {
				cands = withRest(cands, all)
			}
			sc()
		}
	}
	if len(cands) == 0 && !a.elsewhere(scope) {
		cands, local = withRest(a.localPluginCandidates(text, mime), a.localPluginCandidates("", mime)), true
	}
	asks := readHeadAsk(text)
	for _, use := range pictureUseOrder(text) {
		group := pictureCandidates(cands, use)
		if use.kind == "3d" { // "now build that in Blender" isn't for a tool that makes one object (head_words.go)
			group = asks.left(group, true)
		}
		if len(group) == 0 || use.named && !mentions(strings.ToLower(text), use.hints) {
			continue
		}
		best := group[0]
		mine := local || a.headRunsHere(best.ID)
		ok, asked := a.headGate(ctx, gateWords(best, use.kind, redraws), fmt.Sprintf(use.frame, text), !mine, scope.Offline)
		if !asked { // no model to ask: words after a picture stay a conversation
			return nil
		}
		if !ok {
			continue
		}
		choice := &pluginChoice{PluginCandidate: best, local: local, why: use.why, use: use.kind}
		if len(group) > 1 {
			reason := "fits it best"
			if use.kind == "edit" && slices.Contains(best.Caps, "image-edit") {
				reason = "edits pictures"
			}
			choice.why = fmt.Sprintf("%s %d Heads could do this; %s %s.", use.why, len(group), best.Name, reason)
		}
		return choice
	}
	return nil
}

// withRest is first, then the candidates of all that first doesn't have, in all's order.
func withRest(first, all []PluginCandidate) []PluginCandidate {
	out := slices.Clone(first)
	for _, p := range all {
		if !slices.ContainsFunc(out, func(q PluginCandidate) bool { return q.ID == p.ID }) {
			out = append(out, p)
		}
	}
	return out
}

// producesPictures says whether a Head gives back pictures.
func producesPictures(p PluginCandidate) bool { return producesKind(p, "image/") }

// editsPictures says whether a Head gives back pictures and nothing it makes from them: a 3D
// Head's preview (hunyuan3d-mac) and a rig's poses sheet (rig-transfer) are pictures too, but
// those Heads aren't ones to change a picture with. Nor is one that draws it again as an SVG and
// gives a picture of that too (unlimited-svg).
func editsPictures(p PluginCandidate) bool {
	return producesPictures(p) && !producesKind(p, "model/") && !producesKind(p, "video/") && !drawsSVG(p)
}

// drawsSVG says whether a Head makes an SVG of a picture, and isn't one that changes pictures.
func drawsSVG(p PluginCandidate) bool {
	return producesKind(p, "image/svg") && !slices.Contains(p.Caps, "image-edit")
}

// producesKind says whether a Head gives back files of a kind ("image/", "model/", "video/").
func producesKind(p PluginCandidate, prefix string) bool {
	for _, t := range p.Produces {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

const headGatePrompt = `You decide whether a request should be handled by a tool or by a conversational AI model.
Say yes only when the person is asking for the thing the tool makes or does — not when they are asking a question about it, talking about it, or want text. Reply with JSON only: {"use": true} or {"use": false}.`

var headGateSchema = json.RawMessage(`{"type":"object","properties":{"use":{"type":"boolean"}},"required":["use"]}`)

// gateMost is how long a message waits for all of its "should a Head do this?" questions together, before the words alone
// decide: for a computer to take one, for its model to be loaded and for the answer. On Dec 30 2026 each could take 45
// seconds, and with Ollama's queue at a standstill every message with Best available did (a variable, for tests).
var gateMost = 8 * time.Second

type gateLeft struct{}

// gateTime has all the questions that are asked with this context share gateMost, and with it those of a reply, whoever asks
// them (gen nil: none's written yet).
func (gen *generation) gateTime(ctx context.Context) context.Context {
	if _, ok := ctx.Value(gateLeft{}).(*time.Duration); ok {
		return ctx
	}
	left := gateMost
	if gen == nil {
		return context.WithValue(ctx, gateLeft{}, &left)
	}
	gen.mu.Lock()
	defer gen.mu.Unlock()
	if gen.gates == nil {
		gen.gates = &left
	}
	return context.WithValue(ctx, gateLeft{}, gen.gates)
}

// headGate asks the helper model (Hydra 1.0), or else the fastest model,
// whether the Head should handle the request, on another computer when notHere
// is set. Those may all be busy (a Head job takes minutes), or have to load the
// model first, so nobody waits longer than gateMost for it. asked is false when
// no model answered by then. The questions of one message are asked one after the
// other, never side by side.
func (a *App) headGate(ctx context.Context, p PluginCandidate, text string, notHere, offline bool) (use, asked bool) {
	desc := p.Name + ": " + p.Summary
	if p.WhenToUse != "" {
		desc += "\nUse it when: " + p.WhenToUse
	}
	msgs := []ChatMessage{
		{Role: "system", Content: headGatePrompt},
		{Role: "user", Content: "Tool: " + desc + "\n\nRequest: " + text + "\n\nShould this tool handle the request?"},
	}
	req := submitReq{Messages: msgs, Format: headGateSchema, Prefer: "fastest", NeedCtx: historyTokens(msgs) + 256,
		Options: map[string]any{"temperature": 0}, Purpose: "Deciding whether " + p.Name + " should handle a request", NotHere: notHere}
	req.PreferModel = helperFor(req.NeedCtx) // Hydra 1.0 was trained for this check
	left := gateMost
	if shared, ok := ctx.Value(gateLeft{}).(*time.Duration); ok {
		if left = *shared; left <= 0 {
			return false, false
		}
		defer func(from time.Time) { *shared -= time.Since(from) }(time.Now())
	}
	gctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	ask := func(emit func(genEvent)) genEvent { return a.runPrompt(gctx, req, emit, nil) }
	if offline {
		ask = func(emit func(genEvent)) genEvent { return a.runLocalPrompt(gctx, req, "", emit) }
	}
	type answer struct {
		said string
		ok   bool
	}
	got := make(chan answer, 1)
	go func() { // on its own: calling a step off may take as long again where the network's host doesn't answer
		var reply strings.Builder
		final := ask(func(ev genEvent) {
			switch ev.Type {
			case "delta":
				reply.WriteString(ev.Content)
			case "replay", "requeued":
				reply.Reset()
				reply.WriteString(ev.Content)
			}
		})
		got <- answer{reply.String(), final.Type == "done"}
	}()
	var ans answer
	select {
	case ans = <-got:
	case <-gctx.Done():
	}
	if !ans.ok {
		if gctx.Err() != nil && ctx.Err() == nil { // (never the message's words: they're the person's)
			log.Printf("heads: nobody said within %s whether %s should take a message, so its words decide", gateMost, p.Name)
		}
		return false, false
	}
	var says struct {
		Use bool `json:"use"`
	}
	if !extractJSON(ans.said, &says) {
		return false, true
	}
	return says.Use, true
}

// localPluginCandidates are the Heads installed here that could run a request,
// best first: what Offline picks from.
func (a *App) localPluginCandidates(text, mime string) []PluginCandidate {
	return pluginCandidatesFrom(a.tools.PluginInfos(), text, mime)
}

// pluginCandidatesFrom lists the Heads among ps that could run a request (its
// words, and a picture of type mime or none) the way the hub would rank them
// with no ratings: the same relevance, the same minimum, the same order.
func pluginCandidatesFrom(ps []PluginInfo, text, mime string) []PluginCandidate {
	terms := pluginTerms(text, mime != "")
	var out []PluginCandidate
	for _, p := range ps {
		if !p.Have {
			continue
		}
		if mime != "" && !acceptsType(p.Accepts, mime) {
			continue
		}
		if mime == "" && len(p.Accepts) > 0 && !p.OptionalInput {
			continue
		}
		match := pluginMatch(terms, p)
		rel := relevanceOf(match)
		if len(terms) > 0 && rel < pluginMinRelevance {
			continue
		}
		out = append(out, PluginCandidate{ID: p.ID, Name: p.Name, Version: p.Version, Summary: p.Summary,
			WhenToUse: p.WhenToUse, Accepts: p.Accepts, Produces: p.Produces, Caps: p.Caps, Options: p.Options,
			Devices: 1, Relevance: rel, Score: pluginPriorStars, match: match})
	}
	rankPluginCandidates(out)
	dustPlace(out, text, func(id string) PluginInfo {
		return ps[slices.IndexFunc(ps, func(p PluginInfo) bool { return p.ID == id })]
	})
	return out
}

// ---------- options from the request ----------

type optionSchema struct {
	Type        string                  `json:"type"`
	Description string                  `json:"description,omitempty"`
	Enum        []any                   `json:"enum,omitempty"`
	Minimum     *float64                `json:"minimum,omitempty"`
	Maximum     *float64                `json:"maximum,omitempty"`
	Pattern     string                  `json:"pattern,omitempty"`
	Items       *optionSchema           `json:"items,omitempty"`
	Properties  map[string]optionSchema `json:"properties,omitempty"`
}

const optionsPrompt = `You set the options of a tool from what a person asked for. Reply with JSON only, following the schema.
Include only the options the request asks for, in words or numbers; leave everything else out so the tool uses its defaults. An empty object {} is a fine answer.`

const (
	optionsFailed  = "(Couldn't read options from your request, so the Head used its defaults.)"
	optionsNoModel = "(The Head's computer has no model to read options from your request with, so the Head used its defaults.)"
)

// optionsWanted says whether a plugin's input still needs its options, which
// the asker leaves out for the computer that runs the plugin, and returns the
// input's fields and the request's words. Input that already has options
// (from an older Chimera) is run as it is.
func optionsWanted(input []byte) (map[string]json.RawMessage, string, bool) {
	var in map[string]json.RawMessage
	if json.Unmarshal(input, &in) != nil || in == nil {
		return nil, "", false
	}
	if _, has := in["options"]; has {
		return nil, "", false
	}
	var text string
	json.Unmarshal(in["request"], &text)
	return in, text, true
}

// withPluginOptions runs on the computer that runs the plugin, just before it:
// a model here turns the request's words into the plugin's options, which go
// into the input. own says the step is for this computer's owner, who may use
// any model here; for someone else only the models the owner shares count.
// Returns the input to run, a note for the asker and the time it took.
func (a *App) withPluginOptions(ctx context.Context, id string, input []byte, own bool, status func(string)) ([]byte, string, time.Duration) {
	in, text, ok := optionsWanted(input)
	if !ok {
		return input, "", 0
	}
	t0 := time.Now()
	opts, note := map[string]any{}, ""
	if a.headRunsHere(id) && strings.TrimSpace(text) != "" {
		opts, note = a.readPluginOptions(ctx, a.tools.Plugin(id).Manifest, text, own, status)
	}
	in["options"], _ = json.Marshal(opts)
	out, err := json.Marshal(in)
	if err != nil {
		return input, "", 0
	}
	return out, note, time.Since(t0)
}

// fastestChatModel is the chat model that fits its computer and answers
// soonest, the way the hub picks "fastest" (eta: loading it, then its speed).
// The helper model isn't one: reading options isn't one of its jobs.
func fastestChatModel(models []ModelInfo) (ModelInfo, bool) {
	var best ModelInfo
	found := false
	for _, m := range models {
		if !m.ForChat() || !autoPick(m) || m.Fits == "too_big" {
			continue
		}
		if !found || eta(m) < eta(best) {
			best, found = m, true
		}
	}
	return best, found
}

// modelInUse says whether a model is in memory or a step here is using it,
// asking Ollama now rather than trusting the last poll.
func (a *App) modelInUse(m ModelInfo) bool {
	if m.Loaded || (a.node != nil && a.node.runningModel(m.Name)) {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	loaded, err := a.ollama.Client().PS(ctx)
	if err != nil {
		return true // not sure: leave it to Ollama's usual timer
	}
	for _, l := range loaded {
		if normModel(l.Name) == normModel(m.Name) || normModel(l.Model) == normModel(m.Name) {
			return true
		}
	}
	return false
}

// ollamaHas says whether Ollama here has the model loaded now (not sure: yes).
func (a *App) ollamaHas(model string) bool {
	if a.ollama == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	loaded, err := a.ollama.Client().PS(ctx)
	if err != nil {
		return true
	}
	for _, l := range loaded {
		if normModel(l.Name) == normModel(model) || normModel(l.Model) == normModel(model) {
			return true
		}
	}
	return false
}

// readPluginOptions asks the fastest model on this computer, with thinking off,
// to turn the request into the plugin's options. Anything it can't do (no schema,
// no model, a bad answer) means the defaults. A model loaded just for this is
// unloaded straight after, so its memory is free for the plugin.
func (a *App) readPluginOptions(ctx context.Context, m PluginManifest, text string, own bool, status func(string)) (map[string]any, string) {
	out := map[string]any{}
	var schema optionSchema
	if len(m.Options) == 0 || json.Unmarshal(m.Options, &schema) != nil || len(schema.Properties) == 0 {
		return out, ""
	}
	if !a.ollama.Running() {
		return out, optionsNoModel
	}
	models := a.annotate(a.ollama.State().Models)
	if !own {
		models = a.node.sharedModels()
	}
	model, ok := fastestChatModel(models)
	if !ok {
		return out, optionsNoModel
	}
	status("Reading the options from the request")
	msgs := []ChatMessage{
		{Role: "system", Content: optionsPrompt},
		{Role: "user", Content: fmt.Sprintf("Tool: %s. %s\nOptions (JSON schema): %s\n\nRequest: %s", m.Name, m.Summary, string(m.Options), text)},
	}
	keep := "15m"
	if !a.modelInUse(model) {
		keep = "0s"
	}
	octx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var reply strings.Builder
	// Thinking off, by the levels the model's Ollama gives where it gives them: one that
	// can't stop thinks at its lowest level (gpt-oss "low"), and one that only thinks is
	// left as it is. Left as it was, qwen3.5:9b thought for 800 to 5,300 tokens before a
	// ten-token answer, 5 to 90 s, and a third of the reads ran out of the time above
	// (FX4, 4 Dec). Off, it took 2 to 3 s.
	stats, err := a.ollama.Client().ChatStreamTurn(octx, model.Name, msgs, chatTurn{
		Options:   map[string]any{"temperature": 0, "num_ctx": ctxBucket(historyTokens(msgs)+1024, model.CtxMax)},
		Format:    m.Options,
		KeepAlive: keep,
		Think:     ollamaThinkWith(model.ThinkLevels, model.Name, "off"),
	}, func(c, _ string) { reply.WriteString(c) })
	if err != nil {
		return out, optionsFailed
	}
	a.perf.Record(model.Name, stats)
	var raw map[string]any
	if !extractJSON(reply.String(), &raw) {
		return out, optionsFailed
	}
	out = withoutUnasked(cleanOptions(schema, raw), text)
	if len(out) == 0 {
		return out, ""
	}
	var parts []string
	for _, k := range sortedKeys(out) {
		v := out[k]
		if f, ok := v.(float64); ok { // JSON's numbers: Go writes a long seed as 2.29544445e+08
			v = strconv.FormatFloat(f, 'f', -1, 64)
		}
		parts = append(parts, fmt.Sprintf("%s %v", strings.ReplaceAll(k, "_", " "), v))
	}
	return out, "Options from your request: " + strings.Join(parts, ", ") + "."
}

func sortedKeys(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// knobOption is an option for how a tool works inside, which nobody means without naming it.
var knobOption = regexp.MustCompile(`(?i)(^|_)(steps?|seed|cfg|guidance|sampler|scheduler|octree)(_|$)`)

// withoutUnasked leaves out such options where the request doesn't name them. A small model fills them in all the same,
// as it has seen them everywhere: "steps 30, cfg 7.5" for a rose with "no shadow, no text", of which a picture model
// made for eight steps without guidance drew flat black shapes, and "seed 0", with which a second try is the first
// picture again. In 269 replies by tools, up to Dec 25 2026, that happened 90 times, and once a request had named one.
func withoutUnasked(opts map[string]any, request string) map[string]any {
	request = strings.ToLower(request)
	for k := range opts {
		if m := knobOption.FindStringSubmatch(k); m != nil && !strings.Contains(request, strings.TrimSuffix(strings.ToLower(m[2]), "s")) {
			delete(opts, k)
		}
	}
	return opts
}

// cleanOptions keeps only options the schema knows, with values it allows.
func cleanOptions(schema optionSchema, raw map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range raw {
		s, ok := schema.Properties[k]
		if !ok {
			continue
		}
		if cv, ok := cleanValue(s, v); ok {
			out[k] = cv
		}
	}
	return out
}

func cleanValue(s optionSchema, v any) (any, bool) {
	inEnum := func(x any) bool {
		if len(s.Enum) == 0 {
			return true
		}
		for _, e := range s.Enum {
			if fmt.Sprint(e) == fmt.Sprint(x) {
				return true
			}
		}
		return false
	}
	switch s.Type {
	case "boolean":
		b, ok := v.(bool)
		return b, ok
	case "number", "integer":
		f, ok := v.(float64)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		if s.Minimum != nil && f < *s.Minimum {
			f = *s.Minimum
		}
		if s.Maximum != nil && f > *s.Maximum {
			f = *s.Maximum
		}
		if s.Type == "integer" {
			return math.Round(f), inEnum(math.Round(f))
		}
		return f, inEnum(f)
	case "string":
		str, ok := v.(string)
		if !ok || len(str) > 200 {
			return nil, false
		}
		return str, inEnum(str)
	case "array":
		arr, ok := v.([]any)
		if !ok || s.Items == nil || len(arr) > 20 {
			return nil, false
		}
		var out []any
		for _, x := range arr {
			if cx, ok := cleanValue(*s.Items, x); ok {
				out = append(out, cx)
			}
		}
		return out, len(out) > 0
	}
	return nil, false
}
