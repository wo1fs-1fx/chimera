package main

// Romulus & Remus for an engine, and for a model in Ollama that may use this computer (twins.go). Such a model's work
// is mostly in files, and it can change them itself. So when it has answered, and before the person gets that, Remus
// reads through what the reply made, and what he finds is one more round for it to go on from, after the answer it's
// about (goneOver). It then answers anew.
//
// Remus is another computer's model when one is up to it, else the same model on the same server, asked in a request
// of its own while its reply waits.

import (
	"context"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// twinPlay plays a page (a variable, for tests).
var twinPlay = playPage

// twinLineMark begins the line such a reply goes on from (the page tells it by this: roundHTML).
const twinLineMark = "[Chimera: before the person gets this, "

// goneOver says whether a round is an answer that was gone over before the person got it. It goes again with the line
// it went on from, which is about it (roundMessagesWith), unlike the other rounds with such a line.
func (r ToolRound) goneOver() bool { return r.Text != "" && strings.HasPrefix(r.PickUp, twinLineMark) }

const twinOnlyNew = ": the person sees only the new one, so not a word about this line."

// twinLine is what a model with tools is told of Remus's finds. files: they're about files it wrote, which it can
// change with its tools, and not about its answer.
func twinLine(finds []twinFind, files bool) string {
	s := twinLineMark + "Remus has gone over it. He didn't write it, and sees what you made, not how. He found:" + findsList(finds) + "\n\nHe may be wrong, so look at each place first. Put right what he's right about"
	if files {
		s += " with your tools, in as few changes as that takes, see that it works, and leave the rest. Then give your answer again, whole"
	} else {
		s += ", leave the rest as it is, and give your whole answer again"
	}
	return s + twinOnlyNew + " If he's wrong about all of it, give your answer again as it was.]"
}

// twinPlayLine is what it's told when the page it wrote (rel; "": in its answer) broke as Chimera played it.
func twinPlayLine(rel string, faults []twinFind, played string) string {
	page, then := "the page in your answer", " Find what causes it, put that right, and give your whole answer again with it"
	if rel != "" {
		page, then = "`"+rel+"`", " Find what causes it and put that right with your tools. Then give your answer again, whole"
	}
	return twinLineMark + "Chimera opened " + page + " in a hidden browser and used it for a few seconds" + inBrackets(played) + ". This went wrong:" + findsList(faults) + "\n\n" + strings.TrimSpace(then) + twinOnlyNew + "]"
}

// twinCodeExts are files a reply wrote that are code to test; a page's own script and style sheets come with it.
var twinCodeExts = []string{".js", ".mjs", ".ts", ".tsx", ".jsx", ".py", ".go", ".rs", ".swift", ".c", ".cpp", ".h", ".cs", ".java", ".rb", ".php", ".sh", ".sql", ".lua", ".gd", ".glsl"}

// twinWrote is the files a reply's rounds left in the chat's folder, each once, in the order they came.
func twinWrote(rounds []ToolRound) (rels []string) {
	for _, r := range rounds {
		for _, c := range r.Calls {
			if c.File != "" && !c.Error && !strings.HasPrefix(c.File, "/") && !slices.Contains(rels, c.File) {
				rels = append(rels, c.File)
			}
		}
	}
	return rels
}

// twinFolderPiece is what Remus reads of the files a reply wrote (empty: nothing worth it, or too much).
func twinFolderPiece(folder string, rels []string) twinPiece {
	var p twinPiece
	var words []string
	script := 0
	for _, rel := range rels {
		ext := strings.ToLower(path.Ext(rel))
		if isPageFile(rel) {
			files, js, _ := pageCode(folder, rel)
			script += js
			p.page = true
			for _, f := range files {
				if !slices.ContainsFunc(p.files, func(o codeFile) bool { return o.Name == f.Name }) {
					p.files = append(p.files, f)
				}
			}
			continue
		}
		code := slices.Contains(twinCodeExts, ext)
		if !code && ext != ".md" && ext != ".txt" || slices.ContainsFunc(p.files, func(o codeFile) bool { return o.Name == rel }) {
			continue
		}
		b, err := readInside(folder, rel)
		if err != nil || len(b) > twinMost || !utf8.Valid(b) {
			continue
		}
		if code {
			script += len(b)
			p.files = append(p.files, codeFile{rel, string(b)})
		} else {
			words = append(words, "# "+rel+"\n\n"+strings.TrimSpace(string(b)))
		}
	}
	if script < twinScript { // to read, not to test
		for _, f := range p.files {
			words = append(words, "# "+f.Name+"\n\n"+strings.TrimSpace(f.Text))
		}
		p = twinPiece{text: strings.Join(words, "\n\n"), site: p.page}
		if len(p.text) < twinWords {
			return twinPiece{}
		}
	}
	if p.size() > twinMost {
		return twinPiece{}
	}
	return p
}

func usedTools(rounds []ToolRound) bool {
	return slices.ContainsFunc(rounds, func(r ToolRound) bool { return len(r.Calls) > 0 })
}

// checkedSince says whether the model opened a page itself (check_page, check_site) after it last wrote to the folder.
func checkedSince(rounds []ToolRound, rel string) (ok bool) {
	for _, r := range rounds {
		for _, c := range r.Calls {
			switch {
			case c.File != "" && !c.Error:
				ok = false
			case c.Error:
			case c.Name == "check_site":
				ok = true
			case c.Name == "check_page":
				var a struct {
					Path string `json:"path"`
				}
				_ = json.Unmarshal(c.Args, &a)
				a.Path, _, _ = strings.Cut(strings.TrimPrefix(a.Path, "./"), "#")
				ok = ok || strings.EqualFold(a.Path, rel)
			}
		}
	}
	return ok
}

// twinRounds is engineRun.Twin for a chat's reply.
func (g *GenManager) twinRounds(gen *generation, req chatReq) func(context.Context, string, []ToolRound, string, int, twinOnce) string {
	var t *twins
	from, was := 0, ""    // the rounds before the newest turn, and the answer then
	var played []twinFind // what went wrong the last time Chimera played its page
	files := false        // the newest turn was about files
	return func(ctx context.Context, folder string, rounds []ToolRound, answer string, room int, self twinOnce) string {
		_, _, wrote := gen.Snapshot()
		sess, err := g.app.sessions.Get(gen.sessionID)
		if err != nil {
			return ""
		}
		rels := twinWrote(rounds[min(from, len(rounds)):])
		if t != nil { // what came of the turn before
			switch {
			case files && len(rels) > 0:
				t.last().Fixed = "He changed " + andList(rels[:min(len(rels), 4)]) + "."
			case !files && strings.TrimSpace(answer) != was:
				t.last().Fixed = "He wrote his answer anew."
			default:
				t.last().Not = "Romulus looked at it and left it as it is."
				t.over("kept", "")
				return ""
			}
		}
		if room < twinRoom+2048 { // none for another round
			if t != nil {
				t.over("turns", "")
			}
			return ""
		}
		p := twinFolderPiece(folder, rels)
		if len(rels) == 0 {
			if p = twinPieceOf(answer); p.empty() && t != nil {
				p.text = strings.TrimSpace(answer)
			}
		}
		if p.empty() {
			if t != nil {
				t.over("turns", "")
			}
			return ""
		}
		if t == nil {
			who := twinWho{Model: wrote.Model}
			t = &twins{began: time.Now(), work: TwinWork{Romulus: who, Remus: who},
				show: func(w TwinWork) { gen.emit(genEvent{Type: "twins", Twins: &w}) },
				say:  func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }}
			t.asked, t.near = twinAsked(sess, gen.id, p.text != "" && len(rels) == 0)
			if usedTools(rounds) || slices.ContainsFunc(sess.Messages, func(m SessionMessage) bool { return usedTools(m.Rounds) }) {
				t.near = strings.TrimSpace(t.near + "\n\n(The one who wrote it had tools: what it read or looked up isn't shown to you, so something isn't wrong only because you can't see where it's from.)")
			}
		}
		goOn := func(line string) string {
			t.mends++
			from, was, files = len(rounds)+1, strings.TrimSpace(answer), len(rels) > 0
			t.doing("fixes", "")
			return line
		}
		t.turn = time.Now()
		// A page it hasn't opened itself since is played: what breaks is a fact, and goes first.
		page, rel := "", ""
		if len(rels) == 0 {
			page, _ = pageInReply(answer)
		} else if i := slices.IndexFunc(rels, func(r string) bool { return isPageFile(r) && !strings.Contains(r, "/") }); i >= 0 && !checkedSince(rounds, rels[i]) {
			if b, err := readInside(folder, rels[i]); err == nil {
				page, rel = string(b), rels[i]
			}
		}
		if page != "" && runsCode(page) && t.mends < twinMends {
			t.doing("runs", "Playing the page he wrote in a hidden Chrome…")
			read := append([]SessionMessage{{Rounds: rounds}}, sess.Messages...)
			pc := twinPlay(ctx, page, folder, readTheWeb(read) || readPast(read))
			var faults []twinFind
			if pc.Why == "" && !pc.OK {
				for _, s := range pc.Problems[:min(len(pc.Problems), twinFinds)] {
					faults = append(faults, twinFind{Wrong: s})
				}
			}
			switch {
			case ctx.Err() != nil:
				t.over("stopped", "")
				return ""
			case len(faults) > 0 && slices.Equal(faults, played):
				t.over("broken", "")
				return ""
			case len(faults) > 0:
				played = faults
				t.add("run", faults, 0)
				return goOn(twinPlayLine(rel, faults, pc.Played))
			}
		}
		if !t.mayRead() || t.mends == twinMends {
			t.over("turns", "")
			return ""
		}
		once := self
		if !req.Offline {
			size := 0.0
			if m, ok := g.app.answeredBy(wrote); ok {
				size = m.ParamsB
			} else if id, ok := engineID(req.Model); ok {
				size = g.app.engines.paramsOf(id)
			}
			if d, m, ok := g.app.remusElsewhere(req.Private || g.app.config().AutoJoin, "", size, p.size()/3+len(t.asked+t.near)/3+1500+twinThinks+twinSays); ok {
				t.work.Remus = twinWho{Model: m.Name, Device: d.Name}
				once = g.app.askOn(d, m, "A reply on "+g.app.config().DeviceName+", read through by Remus")
			}
		}
		finds, over, why := t.remusReads(ctx, p, once)
		if over != "" {
			t.over(over, why)
			return ""
		}
		return goOn(twinLine(finds, len(rels) > 0))
	}
}

// twinKeep ends what a reply's two were at when it ends. Romulus was to give his answer again and was stopped, failed
// or ran out of room first: the answer he had given stands.
func (g *GenManager) twinKeep(gen *generation, final genEvent) {
	content, thinking, _ := gen.Snapshot()
	gen.mu.Lock()
	pair := gen.twins
	gen.mu.Unlock()
	if pair == nil || pair.Over != "" {
		return
	}
	w := *pair
	w.Doing, w.Over = "", "stopped"
	gen.emit(genEvent{Type: "twins", Twins: &w})
	if final.Type == "done" && final.DoneReason != "length" && strings.TrimSpace(content) != "" {
		return
	}
	rounds := gen.Rounds()
	for i := len(rounds) - 1; i >= 0; i-- {
		if strings.HasPrefix(rounds[i].PickUp, twinLineMark) {
			gen.emit(genEvent{Type: "replay", Content: rounds[i].Text, Thinking: thinking})
			return
		}
	}
}

// thinkALittle is the least thinking an engine's model can do and still think ("": as it does by itself).
func (s EngineSpec) thinkALittle() string {
	if s.Ollama != nil {
		return "low"
	}
	for _, l := range []string{"minimal", "low", "on", "medium", "high"} {
		if slices.Contains(s.Thinking, l) {
			return l
		}
	}
	return ""
}

// askAside asks a reply's own server one thing in a request of its own, while the reply waits for its next round.
func (m *EngineManager) askAside(e *engine, spec EngineSpec, window int, adopted bool) twinOnce {
	return func(ctx context.Context, prompt string, think bool, room int, emit func(genEvent)) (int, string, string) {
		if room = min(room, window-estimateTokens(prompt)-512); room < 1024 {
			return 0, "", "it's too long for " + spec.Name + "'s window"
		}
		body := map[string]any{"messages": []map[string]any{{"role": "user", "content": prompt}}, "stream": true, "max_tokens": room,
			"stream_options": map[string]any{"include_usage": true}}
		if spec.ModelName != "" {
			body["model"] = spec.ModelName
		}
		level := "off"
		if think {
			level = spec.thinkALittle()
		}
		spec.thinkingFields(level, body)
		part, failed := m.ask(ctx, e, spec, body, false, adopted, func(string) {}, emit, nil)
		if failed != nil {
			return 0, "", firstOf(failed.Error, "it stopped")
		}
		return part.completion, part.finish, ""
	}
}
