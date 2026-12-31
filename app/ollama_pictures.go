package main

// Pictures for Ollama models that see (Dec 2, the user's "Yes, start", after asking why
// qwen3.8:27b said it couldn't read a picture: Chimera sent a picture with an Ollama model
// picked to a Head, never to the model). Now a message's pictures go with it to a model that
// sees, here or on another computer, the way they go to an engine that sees (engine_pictures.go):
// copied into the chat's folder (so a page the model writes can show them), a JPEG copy of
// each kept with the chat by its SHA-256 and sent as Ollama's chat takes pictures (base64 in
// the message's "images"), the same bytes on every later turn. A model that doesn't see gets a
// line on what each shows from the vision model here instead (describe.go), as engines did
// before they saw. A network step carries pictures only through a hub and to a computer whose
// Chimera says it can ("images" in chimeraCan); an older one would drop them.
//
// With Best available, a picture may still be a Head's to work on: Hydra 1.0 (or the fastest
// model) is asked, as for words alone, whether the best Head for it should take the request
// ("add a soft studio shadow"), or a model that sees ("build a site with this as its hero").

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
)

const (
	// ollamaPicturesMax is how many pictures one message takes for an Ollama model.
	ollamaPicturesMax = showMax
	// ollamaRequestPictures is how many go in one request: the newest messages' first. An older
	// message whose pictures don't fit gets the fixed line in their place.
	ollamaRequestPictures = 8
	// ollamaPictureLimit is the most one picture is counted at, in tokens (a 1,024 px copy).
	ollamaPictureLimit = 1024
)

// pictureFile says whether an attachment is a picture a message can take to an Ollama model,
// by its name: what engineCopy can read here (Go's own decoders, or sips on a Mac).
func pictureFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".heic", ".heif", ".avif", ".tif", ".tiff", ".bmp":
		return true
	}
	return false
}

// pictureRoute is how a chat's pictures reach the model that answers it.
type pictureRoute struct {
	sees  bool   // as pictures, to a model that sees; Best available then needs one (NeedCaps vision)
	local bool   // run here: a model here sees, and the network can't carry pictures to one
	model string // the model they're shown to, when it's known before the reply
	why   string // why they go as a vision model's lines instead, for the reply's note
}

// picturesRoute decides where pictures go for a chat request: the model it names, if it sees and
// its computer (and the hub between) can take them; for Best available, a model that sees in the
// network, else here.
func (a *App) picturesRoute(req chatReq) pictureRoute {
	visionHere := func() (ModelInfo, bool) { return a.bestLocalModel("", []string{"vision"}, "", "") }
	here := req.Offline || req.Here || req.Model != "" && req.Target == "" && !a.config().Joined()
	switch {
	case req.Model != "" && here:
		for _, m := range a.annotate(a.ollama.State().Models) {
			if normModel(m.Name) == normModel(req.Model) {
				if m.HasCap("vision") {
					return pictureRoute{sees: true, local: true, model: m.Name}
				}
				return pictureRoute{why: m.Name + " doesn't see pictures"}
			}
		}
		return pictureRoute{why: req.Model + " isn't on this computer"}
	case req.Model != "":
		var d *DeviceView
		if a.node != nil {
			for _, x := range a.node.devices() {
				if req.Target == "" || x.ID == req.Target {
					for _, m := range x.Models {
						if normModel(m.Name) == normModel(req.Model) {
							if d == nil || m.HasCap("vision") && contains(x.Can, "images") {
								x := x
								d = &x
							}
						}
					}
				}
			}
		}
		if d == nil {
			return pictureRoute{why: "Chimera couldn't tell whether " + req.Model + " sees pictures"}
		}
		var m ModelInfo
		for _, x := range d.Models {
			if normModel(x.Name) == normModel(req.Model) {
				m = x
			}
		}
		switch {
		case !m.HasCap("vision"):
			return pictureRoute{why: m.Name + " doesn't see pictures"}
		case !contains(d.Can, "images"):
			return pictureRoute{why: d.Name + " runs an older Chimera that can't take pictures (update Chimera on " + d.Name + " to send them)"}
		case !a.node.hubCan("images"):
			return pictureRoute{why: "the computer hosting your network runs an older Chimera that can't pass pictures on (update it to send them)"}
		}
		return pictureRoute{sees: true, model: m.Name}
	}
	// Best available: a model that sees, lending in the network, through a hub that carries pictures.
	if !here && a.node != nil && a.config().Joined() && a.node.hubCan("images") {
		for _, d := range a.node.devices() {
			if !d.Online || !d.Lending || d.Draining || !d.OllamaOK || !contains(d.Can, "images") {
				continue
			}
			if req.Private && !sameOwner(d.Owner, a.config().Owner) {
				continue
			}
			for _, m := range d.Models {
				if m.ForChat() && autoPick(m) && m.HasCap("vision") && m.Fits != "too_big" {
					return pictureRoute{sees: true}
				}
			}
		}
	}
	if m, ok := visionHere(); ok {
		return pictureRoute{sees: true, local: true, model: m.Name}
	}
	return pictureRoute{why: "no model that sees pictures is on this computer or lending in your network"}
}

// hubCan says whether the network's hub carries what a word of chimeraCan names (NetInfo.Can).
func (n *Node) hubCan(word string) bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.snap != nil && contains(n.snap.Network.Can, word)
}

// ollamaPictures gives a chat's messages their pictures as an Ollama model gets them. To one
// that sees: each message's copies, kept with the chat, newest messages first, up to
// ollamaRequestPictures in all; a message whose pictures don't all fit, or whose copy is gone,
// gets the fixed line in their place. To one that doesn't: the fixed line, as an engine that
// doesn't see gets it. A message's visual memory's brief's pictures (Brief) come after its own
// and count among the same 8: to a model that sees, all of them or their own fixed line; to one
// that doesn't, nothing (the brief's words carry it). It gives the history and what the
// pictures sent take of the window.
func ollamaPictures(history []ChatMessage, load *picLoader, sees bool) ([]ChatMessage, int) {
	out := append([]ChatMessage(nil), history...)
	left, tokens := ollamaRequestPictures, 0
	for i := len(out) - 1; i >= 0; i-- {
		own, brief := splitBrief(out[i].pictures())
		if out[i].Role != "user" || len(own) == 0 && len(brief) == 0 {
			continue
		}
		var data pictureData
		var lead []string // the fixed lines that go before the words, in place of pictures
		if len(own) > 0 {
			if got, n := ollamaTake(own, load, sees, left); len(got) > 0 {
				data, left, tokens = append(data, got...), left-len(got), tokens+n
			} else {
				lead = append(lead, picturesGoneLine)
			}
		}
		if len(brief) > 0 && sees {
			if got, n := ollamaTake(brief, load, sees, left); len(got) > 0 {
				data, left, tokens = append(data, got...), left-len(got), tokens+n
			} else {
				lead = append(lead, briefPicturesGoneLine)
			}
		}
		if len(lead) > 0 {
			out[i].Content = strings.Join(lead, "\n\n") + "\n\n" + out[i].Content
		}
		if len(data) > 0 {
			out[i].Images = &data
		}
	}
	return out, tokens
}

// ollamaTake is pictures as Ollama takes them, and their tokens, when they all go: to a model that
// sees, with room for them among the left a request takes, every copy read; else none.
func ollamaTake(pics []SentPicture, load *picLoader, sees bool, left int) (pictureData, int) {
	if !sees || len(pics) > left {
		return nil, 0
	}
	var data pictureData
	n := 0
	for _, p := range pics {
		b, ok := load.base64(p)
		if !ok {
			return nil, 0
		}
		data = append(data, b)
		n += p.Tokens
	}
	return data, n
}

// hasChatPictures says whether a chat as sent has pictures shown with any message.
func hasChatPictures(history []ChatMessage) bool {
	for _, m := range history {
		if len(m.pictures()) > 0 {
			return true
		}
	}
	return false
}

// base64 is a kept copy as Ollama's chat takes a picture: its bytes in base64, no data: prefix.
func (l *picLoader) base64(p SentPicture) (string, bool) {
	u, ok := l.url(p)
	if !ok {
		return "", false
	}
	return strings.TrimPrefix(u, "data:image/jpeg;base64,"), true
}

// runPicturesOrHead answers a message with one picture and Best available: with the Head that
// fits it when Hydra 1.0 (or the fastest model) says the request is that Head's job, or a picture
// alone with no words (as a picture always went to a Head before Dec 2), else with a model that
// sees it.
func (g *GenManager) runPicturesOrHead(gen *generation, req chatReq, text string, history []ChatMessage, pic AttachedFile, folder string) {
	ctx, cancel := context.WithCancel(context.Background())
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far (while an engine gave way, say)
		cancel()
	}
	gen.mu.Unlock()
	data, mime, ok := pictureForHead(folder, pic.Path)
	var choice *pluginChoice
	if ok {
		choice = g.app.headForPicture(gen.gateTime(ctx), text, mime, req.pluginScope())
	}
	stopped := ctx.Err() != nil
	cancel()
	if stopped {
		gen.emit(genEvent{Type: "cancelled", Local: true})
		g.saveResult(gen)
		g.forgetLater(gen)
		return
	}
	if choice == nil {
		g.run(gen, req, history)
		return
	}
	gen.mu.Lock()
	gen.pics = nil // the Head takes the picture: no copies for a model
	gen.mu.Unlock()
	img := &SessionFile{Name: path.Base(pic.Path), MIME: mime}
	g.runPlugin(gen, req, text, img, data, choice)
}

// pictureForHead reads an attached picture as a Head takes one: a PNG, JPEG or WebP up to
// chatImageMax, from the chat's folder.
func pictureForHead(folder, rel string) ([]byte, string, bool) {
	full, err := insideFolder(folder, rel)
	if err != nil {
		return nil, "", false
	}
	data, err := readCapped(full, chatImageMax)
	if err != nil {
		return nil, "", false
	}
	switch mime := sniffMIME(rel, data); mime {
	case "image/png", "image/jpeg", "image/webp":
		return data, mime, true
	}
	return nil, "", false
}

// readCapped reads a regular file of at most max bytes.
func readCapped(full string, max int64) ([]byte, error) {
	st, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("not a file that size")
	}
	return os.ReadFile(full)
}

// picturesAsWords is the reply's note when a message's pictures went as words to a model that
// doesn't see them, or can't be sent them: why, and what it got instead.
func picturesAsWords(why string, files []AttachedFile) string {
	lines, detailed := 0, 0 // in detail: the message asks for something made like them (describe.go)
	for _, f := range files {
		if f.Shows != "" {
			lines++
		}
		if f.ShowsDetail != "" {
			detailed++
		}
	}
	switch {
	case detailed > 0 && detailed == lines:
		return "The pictures went as words: " + why + ", so it was told what each shows in detail, as a vision model on this computer saw it, since your message asks for something made like them."
	case detailed > 0:
		return fmt.Sprintf("The pictures went as words: %s, so it was told what each shows, as a vision model on this computer saw it (%d of them in detail, since your message asks for something made like them).", why, detailed)
	case lines > 0:
		return "The pictures went as words: " + why + ", so it was told what each shows, as a vision model on this computer saw it."
	}
	return "The pictures went as words: " + why + ", so it got only what Chimera could read from each (its kind and size)."
}
