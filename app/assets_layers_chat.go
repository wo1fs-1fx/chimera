package main

// assets_layers_chat.go: which of what a chat asks for is a layer of its painting (assets_layers.go), and which layers that
// has. A chat goes on after /parallax: somebody calls /atmosphere in it, wants a portrait for a card, or has the boat painted
// again. At first whatever such a chat asked for came out as a layer, cut off magenta (its review, Dec 29 2026).
//
// So a message that calls a skill goes by that one. While a chat is about its painting, what has the name of a layer takes that
// one's place, and what's asked for as the skill's notes say joins them. The rest is made as in any other chat.

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// keptLayer is what a chat knows of a layer, kept with its file on the reply that had it made.
type keptLayer struct {
	Is    string  `json:"is"` // layerBack, layerBand or layerThing
	Depth float64 `json:"depth"`
	Size  float64 `json:"size,omitempty"`
	Style string  `json:"style,omitempty"`
	Lamps bool    `json:"lamps,omitempty"`
}

// kept is that of something asked for (nil: it's no layer).
func (a assetAsk) kept() *keptLayer {
	if a.Layer == "" {
		return nil
	}
	return &keptLayer{a.Layer, a.Depth, a.Size, a.Style, a.Lamps}
}

// painting is what a reply's requests are read with, in a chat that has a painting in layers or is to get one.
type painting struct {
	called bool                 // its message called the skill for it
	read   bool                 // its model read that skill, and none for other things since
	goesOn bool                 // the chat is about its painting
	solid  bool                 // its words ask for something in 3D
	had    map[string]keptLayer // the layers there are, by name
}

// speaksOf says whether words mean a layer that's there: "the boat", for boat and for fishing-boat. "A boat" is another one.
func (p painting) speaksOf(words string) bool {
	for n := range p.had {
		whole := regexp.QuoteMeta(strings.ReplaceAll(n, "-", " "))
		last := regexp.QuoteMeta(n[strings.LastIndex(n, "-")+1:])
		if regexp.MustCompile(`\b(?:the|this|that|these|those|my|our|its|his|her|their) (?:[\w'-]+ ){0,2}?(?:` + whole + `|` + last + `)s?\b`).MatchString(words) {
			return true
		}
	}
	return false
}

var (
	paintsNow   = regexp.MustCompile(`\b(?:re)?paint(?:ed|ing|s)?\b`)
	paintsAgain = regexp.MustCompile(`\brepaint(?:ed)?\b|\bpaint(?:ed)?\b[^.!?\n]*\bagain\b|\b(?:of|in|to|into|on|from) (?:the|my|our|this|that) painting\b`)
)

// inPainting is for a chat that works in a program too, Blender say (programs_chat.go), whose tools paint no layer. its: the message
// is about one of its painting's layers, "paint the boat again, larger", and goes that way as /parallax does. may: it may be, like
// "add a lighthouse", so it's no order for that program (programs_slips.go). What names the program, its scene or something in 3D is for
// that, and so is what follows once a script has run there since the painting.
func (a *App) inPainting(sess *Session, text string) (its, may bool) {
	if len(sess.WorkIn) == 0 {
		return false, false
	}
	p, words := a.paintingIn(sess.Messages, nil, text), askText(text)
	if !p.goesOn || p.solid || inThere.MatchString(words) || slices.ContainsFunc(sess.WorkIn, func(id string) bool {
		in := a.programs.program(id)
		return in != nil && strings.Contains(words, strings.ToLower(in.Name))
	}) {
		return false, false
	}
	there := false // it has been at work there since
	for _, m := range sess.Messages {
		if a.layersChat(m.Skills) || slices.ContainsFunc(m.Files, func(f SessionFile) bool { return f.Layer != nil }) {
			there = false
		}
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				if in, tool := programToolNamed(c.Name); in != nil && tool == in.Runs && !c.Error {
					there = true
				}
			}
		}
	}
	speaks := p.speaksOf(words)
	return speaks && (paintsAgain.MatchString(words) || !there && paintsNow.MatchString(words)), speaks || !there
}

// solidAsked is a message that wants something in 3D, or a game.
var solidAsked = regexp.MustCompile(`(?i)\b(?:3-?d|three-?dimensional|three\.?js|webgl|games?|shooter|platformer|models?|mesh(?:es)?|glb|gltf|stl|blender|unity|unreal|godot|rigged)\b`)

// paintingIn is that for a message with these words and skills, which comes after the others. A chat is about its painting until
// a skill for something else is called in it, or a 3D thing is made. After another page's skill the names of its layers are
// that page's: a boat there is a picture. A style, or what only adds to a page, changes nothing.
func (a *App) paintingIn(before []SessionMessage, skills []string, text string) painting {
	p := painting{called: a.layersChat(skills), solid: solidAsked.MatchString(text), had: map[string]keptLayer{}}
	calls := func(names []string) {
		if a.skills == nil {
			return
		} else if a.layersChat(names) {
			p.goesOn = true
			return
		}
		for _, n := range names {
			if sk, ok := a.skills.Get(n); ok && !sk.Adds && !sk.Style {
				if p.goesOn = false; !sk.Assets && !sk.Characters && !sk.Scene {
					p.had = map[string]keptLayer{}
				}
			}
		}
	}
	for _, m := range before {
		calls(m.Skills)
		for _, f := range m.Files {
			if f.Layer != nil {
				p.had[strings.TrimSuffix(f.Name, path.Ext(f.Name))], p.goesOn = *f.Layer, true
			} else if strings.HasSuffix(f.Path, ".glb") {
				p.goesOn = false
			}
		}
	}
	calls(skills)
	return p
}

// all says whether whatever is asked for is a layer.
func (p painting) all() bool { return p.called || p.read || p.goesOn && len(p.had) == 0 }

// onceMore is what a model adds to a layer's name when it has it painted again: boat-2, larger-boat.
var onceMore = regexp.MustCompile(`^(?:the|new|larger|bigger|smaller)-|-(?:v?\d+|new|again|larger|bigger|smaller)$`)

// same is the layer there is that a name means ("": it's a new one).
func (p painting) same(name string) string {
	for _, n := range []string{name, onceMore.ReplaceAllString(name, "")} {
		if _, ok := p.had[n]; ok {
			return n
		}
	}
	return ""
}

// inMetres is a thing with a size of its own, which a layer has none of: it fills a share of the picture's height.
func inMetres(a assetAsk) bool { return a.Size > 1 && a.Size != assetDefaultSize[a.Kind] }

// layersIn says which of these are layers. A picture is one by its name, by the share of the height it's to fill, which no
// other picture is asked for with, or in a list with a sky, which is another painting. A thing or a sky is one while the chat
// is about its painting: "add a lighthouse" is, "a 3D model of it" isn't, nor is what's on the shelf.
func (p painting) layersIn(asks []assetAsk) []bool {
	flat := p.goesOn && !p.solid && !slices.ContainsFunc(asks, func(a assetAsk) bool { return inMetres(a) || a.Shelf != "" })
	whole := flat && len(asks) > 2 && slices.ContainsFunc(asks, func(a assetAsk) bool { return a.Kind == kindSky })
	out := make([]bool, len(asks))
	for i, a := range asks {
		if a.Kind == kindPicture {
			out[i] = p.all() || whole || p.same(a.Name) != "" || p.goesOn && a.Size > 0 && a.Size < 1
		} else {
			out[i] = p.all() || flat
		}
	}
	return out
}

// block says whether what a reply without tools asks for in a block is for the painting. It knows no other such request in a
// chat that's about one. Later in the chat only a list of nothing but that painting's pictures is.
func (p painting) block(asks []assetAsk) bool {
	return p.all() || p.goesOn || len(asks) > 0 && !slices.ContainsFunc(asks, func(a assetAsk) bool { return !isPicture(a) || p.same(a.Name) == "" })
}

// take makes layers of those that are some, the farthest first, and leaves the rest as it is. n says how many they are, and
// whole that they're a painting of their own, not a change to the one there is.
func (p painting) take(asks []assetAsk, style string) (out []assetAsk, n int, whole bool) {
	var mine, rest []assetAsk
	for i, is := range p.layersIn(asks) {
		if is {
			mine = append(mine, asks[i])
		} else {
			rest = append(rest, asks[i])
		}
	}
	if len(mine) == 0 {
		return asks, 0, false
	}
	names := map[string]bool{}
	for _, a := range asks {
		names[a.Name] = true
	}
	for i, a := range mine {
		if was := p.same(a.Name); was != "" && !names[was] {
			mine[i].Name, names[was] = was, true
		}
	}
	mine, whole = forLayers(mine, p.had, style)
	return append(mine, rest...), len(mine), whole
}

// leavesPainting is said once a model has read a skill for other things: what it asks for next is for that. The skill its
// message called stays the one that counts.
func (ea *engineAssets) leavesPainting() {
	if ea != nil {
		ea.painting.read, ea.painting.goesOn = false, false
	}
}

// layered is what an engine asks for with its layers made such, those among them that this reply has asked for before.
func (ea *engineAssets) layered(asks []assetAsk) (out []assetAsk, n int, whole bool) {
	p := ea.painting
	if p.had = maps.Clone(p.had); p.had == nil {
		p.had = map[string]keptLayer{}
	}
	ea.mu.Lock()
	style := ea.style
	for _, j := range ea.jobs {
		j.mu.Lock()
		for _, a := range j.asks {
			if l := a.kept(); l != nil {
				p.had[a.Name] = *l
			}
		}
		j.mu.Unlock()
	}
	ea.mu.Unlock()
	return p.take(asks, style)
}

// layersNow is what an engine is told of the layers these calls had made, ready for its page ("": there are none). A layer
// that was painted again stands there once, as it is now.
func (ea *engineAssets) layersNow(jobs []*engineAssetJob) string {
	var made []assetMade
	whole := false
	for _, j := range jobs {
		j.mu.Lock()
		if j.whole { // the paintings before it are over
			made, whole = nil, true
		}
		for _, a := range j.asks {
			if m, ok := j.made[a.Name]; ok && m.Layer != "" {
				made = append(slices.DeleteFunc(made, func(o assetMade) bool { return o.Name == m.Name }), m)
			}
		}
		j.mu.Unlock()
	}
	if len(made) == 0 {
		return ""
	}
	how, then := "This is their list for the page, from the farthest to the nearest", "Add what the scene needs of `rain`, `snow`, `mist`, `dust`, `embers` and `wind`."
	if !whole {
		how, then = "These are for the page that has the painting, as its list takes them", layersInto(made)+" Put that into the page now."
	}
	return "\n" + how + ", with what was measured in them (`edge` is a layer's upper outline, `lamps` are the lights painted in it, which flicker). " + then + "\n" + layersList(made)
}

// layersInto says where these go in the list of a page that has its painting already.
func layersInto(made []assetMade) string {
	var again, added []string
	for _, m := range made {
		if name := "`" + m.Name + "`"; m.Again {
			again = append(again, name)
		} else {
			added = append(added, name)
		}
	}
	var s []string
	if len(again) == 1 {
		s = append(s, "In the page's own list "+again[0]+" takes the place of the one it was made for, and keeps that one's depth, `moves` and place.")
	} else if len(again) > 1 {
		s = append(s, "In the page's own list "+andList(again)+" each take the place of the one they were made for, and keep that one's depth, `moves` and place.")
	}
	if len(added) == 1 {
		s = append(s, added[0]+" is new and joins that list, at the depth where it belongs.")
	} else if len(added) > 1 {
		s = append(s, andList(added)+" are new and join that list, each at the depth where it belongs.")
	}
	return strings.Join(append(s, "The others stay."), " ")
}
