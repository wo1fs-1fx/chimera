package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/draw"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// picture_above.go: what Chimera does with the picture above before a Head gets it (Dec 3, the
// user's "Yes, fix them", after "Picture above test 1" and "2" in Claude_Tests).
//
// A 3D Head's own background remover kept the toy robot's grey floor, so Hunyuan3D built a slab
// with the robot small on top: the picture is cut out of its plain backdrop here first, as game
// props are (meshCut).
//
// Z-Image Turbo, which can only draw, gave back the pickup truck as the same photo when asked to
// make it a watercolour. Straight to mflux (not through the app), reworking that photo kept it a
// photo at every keep tried, 40% down to 10%, with the words alone or the picture's own words beside
// them, and never added a goblin; a new picture from the picture's words with the change worked in
// ("A watercolour painting of a red pickup truck on a dirt road at sunset", "A goblin driving a red
// pickup truck on a dirt road at sunset") was a watercolour, and had the goblin. So a Head that can
// only draw gets such words, written by a small model here, and draws a new picture (redrawWords).

const (
	// How plain a backdrop has to be for a 3D Head to get the picture cut out: the share of the
	// picture's edge that was backdrop. On 41 pictures from the Studio's chats and shelf (Dec 3),
	// objects on a plain backdrop had 1.0 (the robot, machines, characters, every prop); scenes had
	// 0.48 to 0.74 (the sunset truck 0.49, its watercolour 0.48, a pavilion 0.63, a lighthouse 0.74,
	// a sky 0.62), and machines on a job site 0.89 to 0.98, cut with some of the ground left in: the
	// Head's own remover still runs after, on the colours as they were, so a cut only takes away.
	meshCutEdge = 0.9
	// what's left is cropped with this much of its longer side around it: the Hunyuan3D Heads shrink
	// the whole picture to 512 px before they frame the object, so a small one kept little detail
	meshCutMargin = 0.12
)

// meshCut is the picture cut out of its backdrop for a 3D Head, cropped round what's left, as a PNG
// whose see-through backdrop keeps its colours (a remover that reads the colours sees the picture as
// it was). ok is false when the backdrop isn't plain enough to cut.
func meshCut(data []byte) ([]byte, bool) {
	c, err := cutAway(data, false)
	if err != nil || c.edge < meshCutEdge {
		return nil, false
	}
	m := int(meshCutMargin * float64(max(c.box.Dx(), c.box.Dy())))
	r := c.box.Inset(-m).Intersect(c.img.Rect)
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), c.img, r.Min, draw.Src)
	b, err := encodePNG(out)
	return b, err == nil
}

const meshCutNote = "Its plain backdrop was cut away here first."

// cutsItsOwn says whether a Head cuts the object out of its picture itself: it has a
// remove_background option, as the Hunyuan3D Heads do. Its remover then runs on Chimera's cut.
// The rig Head checks a picture's outline against its template's, so it gets the picture as it is.
func cutsItsOwn(p PluginCandidate) bool { return hasOption(p.Options, "remove_background") }

// hasOption says whether a Head's options have one of that name.
func hasOption(options json.RawMessage, name string) bool {
	var schema optionSchema
	if json.Unmarshal(options, &schema) != nil {
		return false
	}
	_, ok := schema.Properties[name]
	return ok
}

// drawsAnew says whether a Head changes a picture only by drawing a new one: it makes pictures from
// words ("image-generation") and doesn't say it edits them ("image-edit").
func drawsAnew(p PluginCandidate) bool {
	return slices.Contains(p.Caps, "image-generation") && !slices.Contains(p.Caps, "image-edit")
}

// redrawHow is what the gate is told a Head that can only draw does with a change to the picture
// above, which its own words don't say (pictureAbove has it draw a new picture with the change).
// Straight to hydra:1.0 (not through the app, Dec 3, temperature 0, the question for a change):
// with zimage-mac's own words it said yes to 26 of 28 changes but no to "add a goblin driving it"
// and "give him a sword", and yes to 2 of 35 other messages ("make it my wallpaper", "make it 3d");
// with this after them, yes to 28 of 28 and to 2 of 35 ("make it 3d", "add this to the shelf").
const redrawHow = ": add, remove, replace, recolour or restyle something in it (it draws a new picture with the change)."

// gateWords is a Head as the gate reads it when asked about one use of the picture above: a Head
// that can only draw is said to change a picture by drawing a new one when it will (redraws: the
// picture's words are known).
func gateWords(p PluginCandidate, use string, redraws bool) PluginCandidate {
	if use != "edit" || !redraws || !drawsAnew(p) {
		return p
	}
	if p.WhenToUse == "" {
		p.WhenToUse = "Someone asks to change a picture it made" + redrawHow
	} else {
		p.WhenToUse += " Or asks to change a picture it made" + redrawHow
	}
	return p
}

// pictureOpening is a "make me a picture of" before what a picture shows, as the picture Heads
// drop it (zimage-mac's OPENING); a painting or a photo of something keeps its word.
var pictureOpening = regexp.MustCompile(`(?i)^(?:please\s+)?(?:(?:can|could|would) you\s+(?:please\s+)?)?` +
	`(?:make|generate|create|render|draw|show|give)(?:\s+me)?\s+(?:an?\s+)?(?:picture|image)\s+(?:of|showing)\s+`)

// headPictureWords are the words the picture above was drawn from: those Chimera wrote for it,
// else the person's message before it, with a "make me a picture of" taken off. "" when there are
// none (a message of Chimera's own, or no words).
func headPictureWords(msgs []SessionMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		if msgs[i].Drawn != "" {
			return msgs[i].Drawn
		}
		for j := i - 1; j >= 0; j-- {
			if u := msgs[j]; u.Role == "user" {
				if u.By != "" {
					return ""
				}
				return strings.TrimSpace(pictureOpening.ReplaceAllString(strings.TrimSpace(u.Content), ""))
			}
		}
		return ""
	}
	return ""
}

const redrawPrompt = `A picture tool can't change a picture: it can only draw a new one from words. A picture was drawn from the words below, and now the person asks for a change. Write the words for the new picture: describe the whole picture with the change made, in one or two sentences, the way the picture's words do. Keep everything the change doesn't touch. Leave out requests and instructions ("make", "add", "change", "can you", "keep it") and anything that isn't about what the picture shows. Reply with JSON only: {"words": "..."}`

var redrawFormat = json.RawMessage(`{"type":"object","properties":{"words":{"type":"string"}},"required":["words"]}`)

const redrawMax = 600 // characters of words a new picture is drawn from

// redrawWords are the words for a new picture: the picture's own (earlier) with the person's
// change worked in, by a small model here (qwen3:4b-instruct wrote all 16 changes tried on Dec 3
// well, in 0.2 to 2 s: "a blue pickup truck on a dirt road at sunset" for "make the truck blue"),
// else the change and the picture's words side by side. written says the model wrote them.
func (a *App) redrawWords(ctx context.Context, earlier, change string) (words string, written bool) {
	plain := cutRunes(strings.TrimRight(strings.TrimSpace(change), ".!?")+": "+earlier, redrawMax)
	if a.docs == nil || a.ollama == nil {
		return plain, false
	}
	model, numCtx := a.docs.rerankModel(ctx)
	if model == "" {
		return plain, false
	}
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	opts := map[string]any{"temperature": 0, "num_predict": 200}
	if numCtx > 0 {
		opts["num_ctx"] = numCtx
	}
	reply, err := a.ollama.Client().ChatJSON(wctx, model, []ChatMessage{{Role: "system", Content: redrawPrompt},
		{Role: "user", Content: "The picture's words: " + cutRunes(earlier, 1200) + "\nThe change: " + cutRunes(change, 600)}}, opts, redrawFormat)
	if err != nil {
		return plain, false
	}
	var ans struct {
		Words string `json:"words"`
	}
	if !extractJSON(reply, &ans) {
		return plain, false
	}
	w := strings.Join(strings.Fields(ans.Words), " ")
	w = strings.Trim(w, "\"'“”‘’ ")
	if n := utf8.RuneCountInString(w); n < 3 || n > redrawMax {
		return plain, false
	}
	return w, true
}

// pictureShape is what a new picture's words say of the picture's shape, when it isn't about
// square: the picture Heads draw a square one unless the words ask ("landscape format" is one of
// zimage-mac's).
func pictureShape(data []byte) string {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return ""
	}
	switch w, h := float64(c.Width), float64(c.Height); {
	case w >= 1.25*h:
		return " (landscape format)"
	case h >= 1.25*w:
		return " (portrait format)"
	}
	return ""
}

// pictureAbove readies the picture above for the Head headForEdit chose (choice.use): the words and
// the picture it gets, with a line added to choice.why when either changed. A 3D Head gets the thing
// cut out of a busy picture by macOS, where that's sure of it, and one that cuts out its object itself
// gets the picture cut out of a plain backdrop here first; a Head that can
// only draw gets new words (kept on the reply, gen.drawn, for a change after it) and no picture.
func (g *GenManager) pictureAbove(ctx context.Context, gen *generation, choice *pluginChoice, text string, pic *SessionFile, data []byte, earlier string) (string, *SessionFile, []byte) {
	switch {
	case choice.use == "3d" && shapesOneThing(choice.PluginCandidate):
		cut, note := thingAlone(ctx, data) // assets_lift.go
		if cut == nil && cutsItsOwn(choice.PluginCandidate) {
			if by, ok := meshCut(data); ok {
				cut, note = by, meshCutNote
			}
		}
		if note != "" {
			choice.why += " " + note
		}
		if cut != nil {
			f := *pic
			f.Name, f.MIME = strings.TrimSuffix(f.Name, filepath.Ext(f.Name))+".png", "image/png"
			return text, &f, cut
		}
	case choice.use == "edit" && drawsAnew(choice.PluginCandidate) && earlier != "":
		gen.emit(genEvent{Type: "status", Reason: "Writing the words for the new picture"})
		words, _ := g.app.redrawWords(ctx, earlier, text)
		gen.mu.Lock()
		gen.drawn = words
		gen.mu.Unlock()
		choice.why += " " + choice.Name + " can't change a picture, only draw one, so it drew a new one from the picture's words with your change: “" + words + "”."
		return words + pictureShape(data), nil, nil
	case choice.use == "edit" && choice.ID == editSpec.Head && earlier != "":
		return pictureChange(gen, text, earlier), pic, data // picture_change.go
	}
	return text, pic, data
}
