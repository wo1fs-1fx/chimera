package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// assets_check.go: a character's drawing is looked at before it's rigged. Drawn over the
// rig's pose, a character sometimes gets a second pair of arms: on Dec 8 the tidecaller,
// drawn by FX4's ComfyUI tool, kept the pose's arms out to the sides and hung another
// pair down by its body. Rigged, such a model can't move its extra arms, and it looks
// wrong in the game. So a vision model counts the arms and hands on each drawing, and a
// drawing with more than two of either is drawn again, up to characterRedraws times,
// unless the character's look asks for more arms.
//
// The model is this computer's own qwen3.8 when it has room (as for a prop's look), else
// a qwen3.8 another computer lends: beside a running engine this computer seldom has
// room, and the engines are where characters are asked for most. That computer lets the
// model go straight after (KeepAlive), so it isn't left beside its next 3D job.

const (
	characterRedraws     = 2 // more drawings after the first, when one has extra arms
	characterCheckPrompt = "You look at one picture of a character drawn for a 3D game. Reply with JSON only."
	// characterCheckWait is how long a check on another computer may take, its wait for
	// that computer included (it may be making a 3D shape for the same request).
	characterCheckWait = 6 * time.Minute
)

// characterCheckQuestion is what the vision model is asked about a drawing.
const characterCheckQuestion = "Count this character's arms and hands. Count every arm you can see: arms held out to the sides, arms hanging down by the body, and any extra arm coming out of a shoulder or the body. Count every hand you can see too."

var characterCheckSchema = json.RawMessage(`{"type":"object","properties":{"arms":{"type":"integer"},"hands":{"type":"integer"}},"required":["arms","hands"]}`)

// characterCount is what a vision model counted on a character's drawing.
type characterCount struct {
	Arms, Hands int
	By          string // the model and computer that looked, for the log
}

// extra says whether the drawing has more arms or hands than a person.
func (c characterCount) extra() bool { return c.Arms > 2 || c.Hands > 2 }

var (
	armNumbers = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8,
		"multi": 3, "multiple": 3, "many": 3, "extra": 3, "additional": 3, "several": 3, "more": 3}
	// pairWords count pairs of arms: "a second pair of arms" is four in all.
	pairWords = map[string]int{"second": 2, "extra": 2, "additional": 2, "another": 2, "two": 2, "three": 3, "four": 4}
)

// armsAsked is how many arms a character's look asks for: 0 when it says nothing of them,
// 3 for "multi-armed" or "extra arms" (more than two, how many not said). The number may
// have two words between it and "arms" ("four long arms").
func armsAsked(look string) int {
	words := strings.FieldsFunc(strings.ToLower(look), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	most := 0
	for i, w := range words {
		if w != "arm" && w != "arms" && w != "armed" {
			continue
		}
		j, pair := i-1, false
		if j >= 1 && words[j] == "of" && (words[j-1] == "pair" || words[j-1] == "pairs") {
			j, pair = j-2, true
		}
		for k := j; k >= 0 && k >= j-2; k-- {
			n := 0
			switch v, err := strconv.Atoi(words[k]); {
			case pair:
				n = 2 * pairWords[words[k]]
			case err == nil && v > 0 && v < 100:
				n = v
			default:
				n = armNumbers[words[k]]
			}
			if n > 0 {
				most = max(most, n)
				break
			}
		}
	}
	return most
}

// characterCheckJPEG is the copy of a drawing the vision model sees: at most 1,024 pixels
// across, any see-through parts on grey.
func characterCheckJPEG(drawing []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(drawing))
	if err != nil {
		return nil, err
	}
	img := shrinkNRGBA(toNRGBA(src), 1024)
	flat := image.NewRGBA(img.Rect)
	draw.Draw(flat, flat.Rect, image.NewUniform(color.Gray{128}), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, img, img.Rect.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// readCharacterCount reads the vision model's answer.
func readCharacterCount(reply, by string) (characterCount, bool) {
	var ans struct {
		Arms  *int `json:"arms"`
		Hands *int `json:"hands"`
	}
	if !extractJSON(reply, &ans) || ans.Arms == nil || ans.Hands == nil || *ans.Arms < 0 || *ans.Hands < 0 || *ans.Arms > 50 || *ans.Hands > 50 {
		return characterCount{}, false
	}
	return characterCount{Arms: *ans.Arms, Hands: *ans.Hands, By: by}, true
}

// checkModelName says whether a model's name is one that counts arms: one of lookers (gemma4
// flagged more than twice as many good renders as qwen3.8 in Hydra's look, Nov 1), or the model
// CHIMERA_DESCRIBE_MODEL names.
func checkModelName(name string) bool {
	want := lookers
	if s := os.Getenv("CHIMERA_DESCRIBE_MODEL"); s != "" {
		want = []string{s}
	}
	n := strings.ToLower(name)
	return slices.ContainsFunc(want, func(w string) bool {
		w = strings.TrimSuffix(strings.ToLower(w), ":")
		return strings.HasPrefix(n, w) || strings.Contains(n, "/"+w) || strings.Contains(n, w+"-")
	})
}

type characterChecker struct {
	Device, Name, Model string
	engine              bool // a model outside Ollama, whose server can't be held to a form of answer
}

// characterCheckersElsewhere is the computers in the network that can count a drawing's arms
// for a request with this scope, best first (characterCheckersIn).
func (a *App) characterCheckersElsewhere(scope pluginScope) []characterChecker {
	cfg := a.config()
	if !cfg.Joined() || scope.Offline || a.node == nil {
		return nil
	}
	return characterCheckersIn(a.node.devices(), cfg.DeviceID, cfg.Owner, scope.Private, scope.writer)
}

// characterCheckersIn is the computers among devs (not me) that can count a drawing's arms,
// best first: each lends a qwen3.8 that sees (never a cloud model such as gemini-3-flash,
// which would send the picture off the network) and passes pictures on (chimeraCan);
// with private, only the owner's. A qwen3.8 of Ollama's own naming comes first, then a
// computer with nothing to do, then a model that's in memory. The model that asked for what's
// being made counts too while its computer has it in memory, a big one outside Ollama and one
// lent by its name only as well: it waits for these things, and nothing has to start for it
// (Dec 25 2026: FX2's writer sat idle while a cart waited six minutes for a busy FX0 to look
// at it).
func characterCheckersIn(devs []DeviceView, me, owner string, private bool, writer characterChecker) []characterChecker {
	type pick struct {
		characterChecker
		exact, free, loaded bool
	}
	ours := func(name string) bool { return strings.HasPrefix(strings.ToLower(name), "qwen3.8:") }
	var picks []pick
	for _, d := range devs {
		if d.ID == me || !d.Online || !d.Lending || d.Draining || !d.OllamaOK || !slices.Contains(d.Can, "images") {
			continue
		}
		if private && !sameOwner(d.Owner, owner) {
			continue
		}
		best, better := ModelInfo{}, func(x, y ModelInfo) bool {
			if ours(x.Name) != ours(y.Name) {
				return ours(x.Name)
			}
			return x.Loaded && !y.Loaded
		}
		for _, m := range d.Models {
			wrote := m.Loaded && d.ID == writer.Device && normModel(m.Name) == normModel(writer.Model)
			if (m.Engine || !autoPick(m)) && !wrote || !slices.Contains(m.Caps, "vision") || !checkModelName(m.Name) {
				continue
			}
			if best.Name == "" || better(m, best) {
				best = m
			}
		}
		if best.Name != "" {
			picks = append(picks, pick{characterChecker{Device: d.ID, Name: d.Name, Model: best.Name, engine: best.Engine}, ours(best.Name), d.Busy == 0 && d.Elsewhere == 0, best.Loaded})
		}
	}
	first := func(x, y bool) int { // the one that is comes first
		if x == y {
			return 0
		} else if x {
			return -1
		}
		return 1
	}
	slices.SortStableFunc(picks, func(x, y pick) int {
		return cmp.Or(first(x.exact, y.exact), first(x.free, y.free), first(x.loaded, y.loaded), strings.Compare(x.Name, y.Name))
	})
	out := make([]characterChecker, 0, len(picks))
	for _, p := range picks {
		out = append(out, p.characterChecker)
	}
	return out
}

// canCheckCharacters says whether a vision model could count a character's arms for a
// request with this scope: this computer's, or one another computer lends.
func (a *App) canCheckCharacters(scope pluginScope) bool {
	if _, ok := a.describeModel(); ok {
		return true
	}
	return len(a.characterCheckersElsewhere(scope)) > 0
}

// couldLook says whether a vision model could look at a drawing as things are now: one here that's loaded or has room
// (none beside a big engine that's writing), or another computer's.
func (a *App) couldLook(scope pluginScope) bool {
	if m, ok := a.describeModel(); ok && a.ollama != nil && a.ollama.Running() {
		if a.modelInUse(m) {
			return true
		}
		if room, _ := a.roomToLoad(m.SizeBytes); room {
			return true
		}
	}
	return len(a.characterCheckersElsewhere(scope)) > 0
}

// checkCharacter counts the arms and hands on a character's drawing. ok is false when no
// vision model could look at it.
func (a *App) checkCharacter(ctx context.Context, scope pluginScope, drawing []byte) (c characterCount, ok bool) {
	ok = a.askOfPicture(ctx, scope, drawing, armsQuestion, func(reply, by string) (read bool) {
		c, read = readCharacterCount(reply, by)
		return read
	})
	return c, ok
}

// pictureQuestion is one thing a vision model is asked about one drawing, answered in JSON.
type pictureQuestion struct {
	system, ask, purpose string
	schema               json.RawMessage
	keep                 string        // how long the other computer keeps its model for the next one ("": not at all)
	wait                 time.Duration // how long another computer may take over it (characterCheckWait when 0)
}

var armsQuestion = pictureQuestion{system: characterCheckPrompt, ask: characterCheckQuestion, purpose: "Counting the arms on a character's drawing", schema: characterCheckSchema}

// askOfPicture asks this computer's vision model, else one another computer lends, until read can read an
// answer; false when none could look.
func (a *App) askOfPicture(ctx context.Context, scope pluginScope, drawing []byte, q pictureQuestion, read func(reply, by string) bool) bool {
	jpg, err := characterCheckJPEG(drawing)
	if err != nil {
		return false
	}
	if reply, by, ok := a.askOfPictureHere(ctx, jpg, q); ok && read(reply, by) || ctx.Err() != nil {
		return ctx.Err() == nil
	}
	for _, ch := range a.characterCheckersElsewhere(scope) {
		if reply, by, ok := a.askOfPictureOn(ctx, ch, jpg, q); ok && read(reply, by) || ctx.Err() != nil {
			return ctx.Err() == nil
		}
	}
	return false
}

// askOfPictureHere asks this computer's vision model, when it's loaded or has room
// (beside a running engine only memory that isn't the engine's counts, roomToLoad).
func (a *App) askOfPictureHere(ctx context.Context, jpg []byte, q pictureQuestion) (reply, by string, ok bool) {
	m, ok := a.describeModel()
	if !ok || a.ollama == nil || !a.ollama.Running() {
		return "", "", false
	}
	was := a.modelInUse(m)
	if !was {
		if ok, why := a.roomToLoad(m.SizeBytes); !ok {
			log.Printf("assets: no room here to check a drawing: %s", why)
			return "", "", false
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	reply, err := a.ollama.Client().ChatImageN(cctx, m.Name, q.system, q.ask, jpg, q.schema, 100)
	if !was {
		uctx, uc := context.WithTimeout(context.Background(), 10*time.Second)
		_ = a.ollama.Client().Unload(uctx, m.Name)
		uc()
	}
	if err != nil {
		log.Printf("assets: checking a drawing here failed: %v", err)
		return "", "", false
	}
	return reply, m.Name + " on this computer", true
}

// askOfPictureOn asks a vision model another computer lends, through the hub.
func (a *App) askOfPictureOn(ctx context.Context, ch characterChecker, jpg []byte, q pictureQuestion) (answer, by string, ok bool) {
	pics := pictureData{base64.StdEncoding.EncodeToString(jpg)}
	msgs := []ChatMessage{
		{Role: "system", Content: q.system},
		{Role: "user", Content: q.ask, Images: &pics},
	}
	req := submitReq{Model: ch.Model, Target: ch.Device, NotHere: true, NeedCaps: []string{"vision"}, Messages: msgs,
		Format: q.schema, Options: map[string]any{"temperature": 0, "num_predict": 100}, Think: "off", KeepAlive: firstOf(q.keep, "0s"),
		NeedCtx: historyTokens(msgs) + 1600, Purpose: q.purpose}
	if ch.engine {
		req.Format = nil
		msgs[1].Content += " Answer with JSON only, by this schema: " + string(q.schema)
	}
	cctx, cancel := context.WithTimeout(ctx, cmp.Or(q.wait, characterCheckWait))
	defer cancel()
	var reply strings.Builder
	final := a.runPrompt(cctx, req, func(ev genEvent) {
		switch ev.Type {
		case "delta":
			reply.WriteString(ev.Content)
		case "replay", "requeued":
			reply.Reset()
			reply.WriteString(ev.Content)
		}
	}, nil)
	if final.Type != "done" {
		log.Printf("pictures: looking at one on %s failed: %s", ch.Name, firstNonEmpty(final.Error, final.Type))
		return "", "", false
	}
	return reply.String(), fmt.Sprintf("%s on %s", ch.Model, ch.Name), true
}
