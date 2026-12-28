package main

// Tool set 17 (Dec 28 2026): a model in Ollama has pictures and 3D models made, and asks a model on another of the
// person's computers, as an engine can. The day before, Qwen 4 35B had done six everyday jobs twice, with a plan and a
// helper and by itself. The plan won none of them. What did was that only with it the model reached the other computer's
// picture tool and its models. By itself it wrote eight painting programs for one fox and wasn't done after twenty minutes,
// took a page's photos from other people's websites, and wrote the programs "by three models" all itself without saying so.
//
// Both tools are the engines' (engine_tools_assets.go, engine_tools_ask.go) in the short wording's few words. The full
// wording is set 16's as it was. One thing is different: here make_assets comes back once the things are there. An engine
// that writes five words a second goes on with its page meanwhile. A model in Ollama has nothing else to do, and a small
// one forgets to ask how something is going.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// reachShortNames are the short wording's tools from set 17 on.
var (
	reachShortNames    = append(slices.Clone(surfaceShortNames), "make_assets", "ask_computer")
	deskShortDefsReach = addDef(deskShortDefsSurface, makeAssetsShortDef+",\n"+askComputerShortDef)
)

const (
	makeAssetsShortDef  = `{"type":"function","function":{"name":"make_assets","description":"Have pictures painted or 3D models made, by the picture and 3D tools on this computer and the person's others. For whatever is made up or painted in a style; a real person, place or product has to be found instead. All of them in one call. A picture takes about half a minute, a 3D model a few minutes: it comes back once they're there, saved in this chat's folder and shown to the person.","parameters":{"type":"object","properties":{"assets":{"type":"array","description":"What to make.","items":{"type":"object","properties":{"name":{"type":"string","description":"A short name for its file, like \"harbour-dusk\"."},"kind":{"type":"string","enum":["picture","object","character","vehicle","weapon","plant","ground","wall","sky"],"description":"picture for anything flat. The others are for 3D pages and games."},"look":{"type":"string","description":"What it shows, in one or two full sentences: who or what, where, from how near, the light. No writing in it. Give the age of anyone under 18."},"shape":{"type":"string","enum":["wide","landscape","square","portrait","tall"],"description":"A picture's shape."},"size":{"type":"number","description":"A 3D model's longest side in metres."}},"required":["name","kind","look"]}},"style":{"type":"string","description":"How the pictures are painted, for all of them, like \"Watercolour; soft greens, morning light\" or \"Photo; warm evening light\"."}},"required":["assets"]}}}`
	askComputerShortDef = `{"type":"function","function":{"name":"ask_computer","description":"Ask a model on another of the person's computers, and get its answer in words. For when they want another model's work, or a second opinion. It gets only the words you give it: no files, no pictures, nothing of this chat. It can take minutes.","parameters":{"type":"object","properties":{"task":{"type":"string","description":"The whole job, with everything the other model needs to know."},"model":{"type":"string","description":"Which model, by its name. Leave it out for the best one free."},"computer":{"type":"string","description":"Which computer, by its name. Leave it out for whichever is free."}},"required":["task"]}}}`

	// toolsSentenceReach is how set 17's full note names its tools: words no older note holds (toolSetOfNote).
	toolsSentenceReach = "Your tools work in this chat's folder and, when the person has said yes, on the rest of this computer"
)

// reachNote is what the short note says of the two ("" where the chat has neither).
func reachNote(k toolKit) string {
	if k.set < toolSetReach {
		return ""
	}
	var s []string
	if k.has("make_assets") {
		s = append(s, "When a picture or a 3D model is wanted, have it made with make_assets. A script is for charts: it can't paint.")
	}
	if k.has("ask_computer") {
		s = append(s, "ask_computer asks a model on another of the person's computers. When they want the work of several models, ask each by its name, and say which one wrote what.")
	}
	if len(s) > 0 {
		s = append(s, "Go over what comes back before you use it, above all names, numbers and words in another language, and put right what's wrong.")
	}
	return strings.Join(s, " ")
}

// assetsMeant is what a call asks for as small models mean it (nil: nothing): one thing with no list round it, only its
// words, what it shows under another name, and a picture where it doesn't say what it is.
func assetsMeant(list, args json.RawMessage) json.RawMessage {
	var entries []map[string]any
	var words string
	if json.Unmarshal(list, &words) == nil { // the list, or only what it shows, written as words
		list = json.RawMessage(words)
	}
	var several []string
	var one, all map[string]any
	given, _ := assetEntries(list)
	switch {
	case len(given) > 0:
		entries = given
	case json.Unmarshal(list, &several) == nil:
		for _, s := range several {
			entries = append(entries, map[string]any{"look": s})
		}
	case json.Unmarshal(list, &one) == nil && len(one) > 0:
		entries = []map[string]any{one}
	case strings.TrimSpace(words) != "":
		entries = []map[string]any{{"look": words}}
	case json.Unmarshal(args, &all) == nil:
		entries = []map[string]any{all}
	}
	var out []map[string]any
	for _, m := range entries {
		text := func(keys ...string) string {
			for _, k := range keys {
				if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
					return s
				}
			}
			return ""
		}
		look := text("look", "description", "prompt", "shows", "subject", "text")
		if look == "" && text("shelf") == "" {
			continue
		}
		m["look"] = look
		if text("kind", "type") == "" {
			m["kind"] = kindPicture
		}
		if text("name") == "" { // after its first words
			m["name"] = strings.Join(strings.Fields(look)[:min(4, len(strings.Fields(look)))], " ")
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil
	}
	b, _ := json.Marshal(out)
	return b
}

// makeNowMost is how long one call waits (a variable, for tests). What isn't there by then comes into the folder by
// itself, and the reply isn't over before it has (settle).
var makeNowMost = engineAssetsWaitMax * time.Second

// othersFirst is how long the other computers have to take what they can make before this one helps (a variable, for
// tests). Its model would have to give way for that, and be read in again after.
var othersFirst = 2 * time.Second

// makeNow is make_assets in the short wording. args are the call's as they came.
func (ts *toolSet) makeNow(ctx context.Context, a toolArgs, args json.RawMessage) (string, string, bool) {
	if a.Assets = assetsMeant(a.Assets, args); a.Assets == nil {
		return `make_assets needs what to make, like {"assets": [{"name": "fox", "kind": "picture", "look": "A red fox on a snowy hill at dusk."}]}.`, "Asked for something to be made without saying what", true
	}
	said, shown, bad := ts.makeAssets(a)
	ea := ts.assets
	if bad || ea == nil {
		return said, shown, bad
	}
	ea.mu.Lock()
	job := ea.jobs[len(ea.jobs)-1]
	ea.mu.Unlock()
	what := assetCount(job.asks)
	ts.say("Having " + what + " made…")
	ea.gen.standBy(true) // its model has nothing to do meanwhile, and a tool here may need the memory
	select {
	case <-job.over:
	case <-ctx.Done():
	case <-time.After(othersFirst):
	}
	ea.waitFor(ctx, []*engineAssetJob{job}, makeNowMost)
	ea.gen.standBy(false)
	if ctx.Err() != nil {
		return "Stopped.", "Stopped having " + what + " made", true
	}
	text, ready, all := ea.report([]*engineAssetJob{job}, true)
	text += ts.showNewPictures([]*engineAssetJob{job})
	switch {
	case ready == all:
		return text, "Had " + what + " made", false
	case ready == 0 && jobsOver([]*engineAssetJob{job}):
		return text, "Couldn't have " + what + " made", true
	}
	return text, fmt.Sprintf("Had %d of %s made", ready, what), false
}

// madeHow is how to go on, at the end of what make_assets says there: kinds are those that are ready.
func madeHow(kinds map[string]bool, ready, being, failed int) string {
	s := ""
	if slices.ContainsFunc([]string{kindObject, kindCharacter, kindVehicle, kindWeapon, kindPlant}, func(k string) bool { return kinds[k] }) {
		s = "\nA page loads the models with three.js's GLTFLoader, by these paths. Sizes are in metres; +Y is up."
	}
	s += surfacesSaid(kinds)
	if ready > 0 {
		s += "\nWhat's ready is in this chat's folder, and the person sees it under your reply."
	}
	switch {
	case being > 0:
		s += "\nThe rest comes into the folder by itself: don't ask for it again."
	case failed > 0:
		s += "\nGo on without what wasn't made, and tell the person."
	}
	return s
}

// standBy says that a reply's model has nothing to do until something it asked for is made, so Ollama may let go of it
// when a tool on this computer needs the memory (usingLocal). The next round loads it again.
func (gen *generation) standBy(on bool) {
	if gen == nil {
		return
	}
	gen.mu.Lock()
	gen.waits = on
	gen.mu.Unlock()
}

// wantsMade begins a request for a picture or a 3D model, and wantsAnother one for another model's work. inCode is one
// that a model writes itself. They're for the chip that offers a model in Ollama its tools (ollama_tools_offer.go): in
// English only, and rather silent than wrong.
var (
	wantsMade = regexp.MustCompile(`^(?:paint (?:me |us )?(?:an?|some|two|three|four|\d+) |(?:(?:paint|draw|sketch|make|create|generate|render)(?: me| us)?|i(?:'d like| want| need)) (?:an?|some|another|two|three|four|five|six|\d+) ` +
		`(?:[\w'-]+ ){0,4}?(?:pictures?|photos?|images?|illustrations?|paintings?|watercolou?rs?|drawings?|portraits?|sketch(?:es)?|wallpapers?|3d models?)(?: (?:of|showing|with|for|in|where|from|as|like)\b|[.,!?]|$))`)
	wantsAnother = regexp.MustCompile(`^(?:(?:ask|have|let|get) (?:another|a different|a second|one of my other|(?:two|three|four|several)(?: other| different)?) (?:local |ai |language )*(?:models?|computers?|ais?|llms?)\b|(?:get|give me|i(?:'d like| want| need)) a second opinion (?:from|by) (?:another|a different) )`)
	inCode       = regexp.MustCompile(`\b(?:svg|ascii|emojis?|html|css|canvas|three\.?js|webgl|python|matplotlib|javascript|code|scripts?|charts?|graphs?|diagrams?|plots?|flow ?charts?|mind ?maps?|pixel|tables?|galler(?:y|ies)|sites?|websites?|pages?|apps?|games?|d2|mermaid|blender)\b`)
)

// asksToReach is which of the two a message plainly asks for, of those a chat would have ("": neither). named: the
// person picked the model. Best available has a picture made by itself, by the tool for it.
func asksToReach(text string, named bool, has func(string) bool) string {
	s := notInChat(notQuoted(askText(text)))
	if s == "" || howToAsk.MatchString(s) || askHeld.MatchString(s) {
		return ""
	}
	_, wants := plainAsks(s)
	for _, w := range wants {
		switch {
		case named && has("make_assets") && wantsMade.MatchString(w) && !inCode.MatchString(s):
			return "make_assets"
		case has("ask_computer") && wantsAnother.MatchString(w):
			return "ask_computer"
		}
	}
	return ""
}

// askNamesMost is how many of a computer's models a message names. One that writes fewer tokens a second than askSlow is
// said to be slow: free to choose, Qwen 4 asked the slowest there was, for one word (Dec 28 2026).
const askNamesMost, askSlow = 6, 20.0

// whomToAsk begins what a model is told, with a message, of whom ask_computer can ask now.
const whomToAsk = "[Chimera: whom ask_computer can ask now: "

// whomLine is that line ("": nobody).
func whomLine(lend []DeviceView, pace *JobPaceStore) string {
	var can []string
	for _, d := range lend {
		first, ok := jobModelOn(d, pace)
		if !ok {
			continue
		}
		called := func(m ModelInfo) string {
			if t := firstPositive(m.TokS, m.EstTokS); t > 0 && t < askSlow {
				return m.Name + " (slow)"
			}
			return m.Name
		}
		names, more := []string{called(first)}, 0
		for _, m := range d.Models {
			switch {
			case m.Name == first.Name || !m.ForChat() || m.Remote != "" || m.Fits == "too_big" || !d.OllamaOK && !m.Engine:
			case len(names) == askNamesMost:
				more++
			default:
				names = append(names, called(m))
			}
		}
		if more > 0 {
			names = append(names, fmt.Sprintf("%d more", more))
		}
		can = append(can, d.Name+" has "+andList(names))
	}
	if len(can) == 0 {
		return ""
	}
	return whomToAsk + strings.Join(can, "; ") + ".]"
}
