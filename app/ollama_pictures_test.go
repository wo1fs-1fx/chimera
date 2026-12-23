package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// picOllama is a stand-in Ollama with a model that sees (qwen3.8:27b) and one that doesn't
// (qwen3:14b). It answers a picture to describe (not streamed) with a line on a red circle,
// and chats with "ok", keeping what each was asked.
type picOllama struct {
	srv   *httptest.Server
	mu    sync.Mutex
	chats []map[string]any
	looks []map[string]any
	gates []map[string]any
	// gate, when set, answers "should a Head do this?" from what the gate was shown (the
	// Head and the request); ok false fails the question, as a model that can't answer.
	gate func(shown string) (use, ok bool)
}

func newPicOllama(t *testing.T) *picOllama {
	o := &picOllama{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[
				{"name":"qwen3.8:27b","model":"qwen3.8:27b","size":17000000000,"digest":"v","details":{"parameter_size":"27.8B"}},
				{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`))
		case "/api/show":
			var req struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			caps := `["completion","thinking"]`
			if req.Model == "qwen3.8:27b" {
				caps = `["completion","vision","thinking"]`
			}
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"x","x.context_length":40960}}`, caps)
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			defer o.mu.Unlock()
			if req["stream"] == false {
				o.looks = append(o.looks, req)
				content := `{"shows":"a red circle on white","kind":"illustration","words":"","tone":"light","text_space":"around the circle"}`
				if strings.Contains(fmt.Sprint(req["format"]), "subject") { // in detail (describe.go)
					b, _ := json.Marshal(eyesDetail)
					content = string(b)
				}
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": content}, "done": true})
				return
			}
			if req["format"] != nil { // "should a Head do this?": yes when the request is to make something
				o.gates = append(o.gates, req)
				msgs, _ := req["messages"].([]any)
				last, _ := msgs[len(msgs)-1].(map[string]any)
				use := strings.Contains(fmt.Sprint(last["content"]), "Request: make ")
				if o.gate != nil {
					var ok bool
					if use, ok = o.gate(fmt.Sprint(last["content"])); !ok {
						http.Error(w, `{"error":"the model stopped"}`, http.StatusInternalServerError)
						return
					}
				}
				b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": fmt.Sprintf(`{"use": %v}`, use)}, "done": true, "eval_count": 3})
				w.Write(append(b, '\n'))
				return
			}
			o.chats = append(o.chats, req)
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": "ok"}, "done": true,
				"eval_count": 3, "eval_duration": 1e9, "prompt_eval_count": 20})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

// last is the newest chat it was asked, and how many it was asked and how many pictures it described.
func (o *picOllama) last() (req map[string]any, chats, looks int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.chats) > 0 {
		req = o.chats[len(o.chats)-1]
	}
	return req, len(o.chats), len(o.looks)
}

// sentImages is each message's pictures in a request to Ollama, as it got them.
func sentImages(t *testing.T, req map[string]any) (contents []string, images [][]string) {
	t.Helper()
	msgs, _ := req["messages"].([]any)
	for _, m := range msgs {
		mm := m.(map[string]any)
		c, _ := mm["content"].(string)
		var imgs []string
		if list, ok := mm["images"].([]any); ok {
			for _, x := range list {
				imgs = append(imgs, x.(string))
			}
		}
		contents, images = append(contents, c), append(images, imgs)
	}
	return contents, images
}

func circlePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{255, 255, 255, 255}
			if dx, dy := x-w/2, y-h/2; dx*dx+dy*dy < (h/3)*(h/3) {
				c = color.NRGBA{220, 30, 40, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pictureApp is an app on a stand-in Ollama, with HOME in a temporary folder (chats' folders go
// in its Documents), and a way to upload a file for a message as the page does.
func pictureApp(t *testing.T, ollama string) (*App, func(name string, data []byte) chatAttachment) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, ollama)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uploads", a.handleUpload)
	return a, func(name string, data []byte) chatAttachment {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/uploads?name="+url.QueryEscape(name), bytes.NewReader(data)))
		var r struct{ ID string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
			t.Fatalf("upload %s: %d %s", name, w.Code, w.Body)
		}
		return chatAttachment{Upload: r.ID, Path: name}
	}
}

// Pictures go with a message to an Ollama model that sees (Dec 2, the user's: qwen3.8:27b said
// it couldn't read a picture, since Chimera never sent it one): copied into the chat's folder, a
// copy kept with the chat and sent as Ollama takes pictures, the same bytes on later turns and
// on Write again. A model that doesn't see gets a vision model's line on each instead, and a
// chat's earlier pictures a line in their place. Best available sends them to a model that sees
// when no Head takes the request. Too many pictures, or other files, are refused.
func TestOllamaModelsThatSeeGetThePictures(t *testing.T) {
	o := newPicOllama(t)
	a, up := pictureApp(t, o.srv.URL)
	pic := circlePNG(t, 640, 416)
	send := func(req chatReq) SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		reply := s.Messages[len(s.Messages)-1]
		if reply.Status != "" || reply.Content != "ok" {
			t.Fatalf("the reply: %+v", reply)
		}
		reply.GenID = gen.sessionID // which chat, for the checks
		return reply
	}

	// To the model that sees, here.
	r1 := send(chatReq{Message: "build a website with this as its hero picture", Model: "qwen3.8:27b", Here: true,
		Attachments: []chatAttachment{up("hero.png", pic)}})
	id := r1.GenID
	sess, _ := a.sessions.Get(id)
	user := sess.Messages[0]
	if len(user.Attached) != 1 || user.Attached[0].Seen.Sum == "" || user.Attached[0].Seen.N != 1 || user.Attached[0].Seen.W != 640 || user.Attached[0].Seen.H != 416 {
		t.Fatalf("the picture as kept: %+v", user.Attached)
	}
	if got, err := os.ReadFile(filepath.Join(sess.Folder, "hero.png")); err != nil || !bytes.Equal(got, pic) || !strings.HasPrefix(sess.Folder, os.Getenv("HOME")+string(filepath.Separator)) {
		t.Fatalf("the chat's folder %q doesn't hold the picture: %v", sess.Folder, err)
	}
	if !strings.Contains(user.FilesNote, "Picture 1 was shown to qwen3.8:27b with this message") || !strings.Contains(user.FilesNote, "hero.png") {
		t.Fatalf("what it was told:\n%s", user.FilesNote)
	}
	kept, err := a.sessions.Copy(id, user.Attached[0].Seen.Sum)
	if err != nil {
		t.Fatal(err)
	}
	want := base64.StdEncoding.EncodeToString(kept)
	req, chats, looks := o.last()
	contents, images := sentImages(t, req)
	if req["model"] != "qwen3.8:27b" || len(images[len(images)-1]) != 1 || images[len(images)-1][0] != want || looks != 0 || chats != 1 {
		t.Fatalf("sent to %v: %d pictures on the message (%d chats, %d looks)", req["model"], len(images[len(images)-1]), chats, looks)
	}
	if !strings.Contains(contents[len(contents)-1], "build a website") || !strings.Contains(contents[len(contents)-1], "hero.png") {
		t.Fatalf("the message went as %q", contents[len(contents)-1])
	}

	// A later turn sends the same bytes with the earlier message; Write again too.
	send(chatReq{SessionID: id, Message: "make the title bigger", Model: "qwen3.8:27b", Here: true})
	req, _, _ = o.last()
	_, images = sentImages(t, req)
	if n := len(images); n < 3 || len(images[n-3]) != 1 || images[n-3][0] != want || len(images[n-1]) != 0 {
		t.Fatalf("the next turn's pictures: %v", images)
	}
	send(chatReq{SessionID: id, Regenerate: true, Model: "qwen3.8:27b", Here: true})
	req, _, _ = o.last()
	_, images = sentImages(t, req)
	if n := len(images); len(images[n-3]) != 1 || images[n-3][0] != want {
		t.Fatalf("written again, its pictures: %v", images)
	}

	// The chat goes on with a model that doesn't see: the line in their place, and the reply says why.
	r3 := send(chatReq{SessionID: id, Message: "and a footer", Model: "qwen3:14b", Here: true})
	req, _, _ = o.last()
	contents, images = sentImages(t, req)
	for i, imgs := range images {
		if len(imgs) > 0 {
			t.Fatalf("a model that doesn't see got pictures on message %d", i)
		}
	}
	first := ""
	for _, c := range contents {
		if strings.Contains(c, "build a website") {
			first = c
		}
	}
	if !strings.HasPrefix(first, picturesGoneLine+"\n\nbuild a website") || !strings.Contains(r3.Note, "earlier pictures didn't go with it: qwen3:14b doesn't see pictures") {
		t.Fatalf("its first message went as %q; the note: %q", first, r3.Note)
	}

	// A new chat with a model that doesn't see: a vision model here says what each shows.
	r4 := send(chatReq{Message: "write a caption for this", Model: "qwen3:14b", Here: true, Attachments: []chatAttachment{up("circle.png", pic)}})
	req, _, looks = o.last()
	contents, images = sentImages(t, req)
	s4, _ := a.sessions.Get(r4.GenID)
	if looks != 1 || len(images[len(images)-1]) != 0 || !strings.Contains(contents[len(contents)-1], "What it shows: illustration, light: a red circle on white") ||
		s4.Messages[0].Attached[0].Seen.Sum != "" || !strings.Contains(r4.Note, "The pictures went as words: qwen3:14b doesn't see pictures, so it was told what each shows") {
		t.Fatalf("%d looks; the message went as %q; the note: %q", looks, contents[len(contents)-1], r4.Note)
	}

	// Best available, no Head here: a model that sees, here.
	send(chatReq{Message: "what colour is the circle in this picture?", Attachments: []chatAttachment{up("c.png", pic)}})
	req, _, _ = o.last()
	_, images = sentImages(t, req)
	if req["model"] != "qwen3.8:27b" || len(images[len(images)-1]) != 1 {
		t.Fatalf("Best available went to %v with %d pictures", req["model"], len(images[len(images)-1]))
	}
	// Two pictures and Best available: no Head takes several, so straight to the model.
	send(chatReq{Message: "compare these two", Attachments: []chatAttachment{up("a.png", pic), up("b.png", circlePNG(t, 320, 320))}})
	req, _, _ = o.last()
	_, images = sentImages(t, req)
	if len(images[len(images)-1]) != 2 {
		t.Fatalf("two pictures went as %d", len(images[len(images)-1]))
	}

	// Refused: more than six pictures, and files that aren't pictures.
	var seven []chatAttachment
	for i := 0; i < 7; i++ {
		seven = append(seven, up(fmt.Sprintf("p%d.png", i), pic))
	}
	if _, err := a.gens.Start(chatReq{Message: "all of these", Model: "qwen3.8:27b", Here: true, Attachments: seven}); err == nil || !strings.Contains(err.Error(), "up to 6 pictures") {
		t.Fatalf("seven pictures: %v", err)
	}
	if _, err := a.gens.Start(chatReq{Message: "read this", Model: "qwen3.8:27b", Here: true, Attachments: []chatAttachment{up("notes.txt", []byte("hi"))}}); err == nil || !strings.Contains(err.Error(), "other files go to a model on this computer that can read them") {
		t.Fatalf("a text file: %v", err)
	}
}

// The hub gives a step with pictures only to a computer whose Chimera passes them on, says so
// for one picked that can't, and says it carries them itself; the asker sends pictures to a
// model only when it sees and the computer and the hub can take them.
func TestPicturesGoOnlyToComputersThatTakeThem(t *testing.T) {
	h, asker := testHubWithPlugins(t)
	w := h.st.Devices["w"]
	w.models = []ModelInfo{{Name: "qwen3.8:27b", Caps: []string{"completion", "vision"}, CtxMax: 32768}}
	data := pictureData{"aGVsbG8="}
	step := func(target string, pics bool) *hubStep {
		st := &hubStep{Model: "qwen3.8:27b", Target: target, RequesterID: asker.ID, RequesterOwner: asker.Owner,
			Messages: []ChatMessage{{Role: "user", Content: "what is this?"}}, Exclude: map[string]bool{}}
		if pics {
			st.Messages[0].Images = &data
		}
		return st
	}
	w.can = []string{"think", "no_shift"} // a Chimera from before pictures
	if _, _, ok := h.fits(w, step("", true)); ok {
		t.Fatal("an older worker was given pictures")
	}
	if msg := h.runnableLocked(step("w", true)); msg != imagesNote("Studio Mac") {
		t.Fatalf("picked by name: %q", msg)
	}
	if _, _, ok := h.fits(w, step("", false)); !ok {
		t.Fatal("an older worker lost a step without pictures")
	}
	w.can = chimeraCan
	if _, _, ok := h.fits(w, step("", true)); !ok || h.runnableLocked(step("w", true)) != "" {
		t.Fatal("a worker that takes pictures wasn't given them")
	}
	if snap := h.snapshotLocked(asker); !contains(snap.Network.Can, "images") {
		t.Fatalf("the hub's own build: %v", snap.Network.Can)
	}

	// The asker's side, from the network's snapshot.
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "http://127.0.0.1:1", "tok" })
	vision := ModelInfo{Name: "qwen3.8:27b", Caps: []string{"completion", "vision"}, CtxMax: 32768, ParamsB: 27}
	blind := ModelInfo{Name: "qwen3:14b", Caps: []string{"completion"}, CtxMax: 32768, ParamsB: 14}
	set := func(hub, dev []string) {
		a.node.mu.Lock()
		a.node.snap = &NetSnapshot{Network: NetInfo{Can: hub}, Devices: []DeviceView{{ID: "w", Name: "FX2", Online: true, Lending: true, OllamaOK: true,
			Models: []ModelInfo{vision, blind}, Can: dev}}}
		a.node.mu.Unlock()
	}
	set(chimeraCan, chimeraCan)
	for _, c := range []struct {
		req       chatReq
		sees      bool
		why, name string
	}{
		{chatReq{Model: "qwen3.8:27b", Target: "w"}, true, "", "qwen3.8:27b"},
		{chatReq{Model: "qwen3:14b", Target: "w"}, false, "qwen3:14b doesn't see pictures", ""},
		{chatReq{}, true, "", ""},
		{chatReq{Model: "qwen3.8:27b", Here: true}, false, "qwen3.8:27b isn't on this computer", ""},
	} {
		r := a.picturesRoute(c.req)
		if r.sees != c.sees || r.why != c.why || r.model != c.name || r.local {
			t.Errorf("%+v: %+v", c.req, r)
		}
	}
	set(chimeraCan, []string{"think", "no_shift"})
	if r := a.picturesRoute(chatReq{Model: "qwen3.8:27b", Target: "w"}); r.sees || !strings.Contains(r.why, "FX2 runs an older Chimera that can't take pictures") {
		t.Fatalf("an older worker picked: %+v", r)
	}
	if r := a.picturesRoute(chatReq{}); r.sees || !strings.Contains(r.why, "no model that sees pictures") {
		t.Fatalf("Best available with only an older worker: %+v", r)
	}
	set([]string{"think", "no_shift"}, chimeraCan)
	if r := a.picturesRoute(chatReq{Model: "qwen3.8:27b", Target: "w"}); r.sees || !strings.Contains(r.why, "the computer hosting your network runs an older Chimera") {
		t.Fatalf("an older hub: %+v", r)
	}
}

// For real: pictures go through a real hub to another computer's model that sees, picked by
// name or by Best available, and its Ollama gets the copy kept with the asker's chat.
func TestPicturesGoThroughTheNetwork(t *testing.T) {
	o := newPicOllama(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, up := pictureApp(t, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	lend := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	lend.sysMu.Lock()
	lend.sys = detectSysInfo()
	lend.sysMu.Unlock()
	lend.ollama.check()
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX2", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX2", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		d := hub.st.Devices["w"]
		ok := d.lending && len(d.models) > 0 && contains(d.can, "images")
		hub.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the lending app never said it takes pictures")
		}
	}
	me.node.heartbeat() // the asker reads the network: who lends what, and who takes pictures
	pic := circlePNG(t, 640, 416)
	for _, req := range []chatReq{
		{Message: "what is in this picture?", Model: "qwen3.8:27b", Target: "w", Attachments: []chatAttachment{up("p.png", pic)}},
		{Message: "what colour is the circle?", Attachments: []chatAttachment{up("q.png", pic)}},
	} {
		gen, err := me.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, me, gen)
		s, _ := me.sessions.Get(gen.sessionID)
		reply := s.Messages[len(s.Messages)-1]
		if reply.Status != "" || reply.Content != "ok" || reply.Device != "FX2" {
			t.Fatalf("the reply: %+v", reply)
		}
		kept, err := me.sessions.Copy(gen.sessionID, s.Messages[0].Attached[0].Seen.Sum)
		if err != nil {
			t.Fatal(err)
		}
		got, _, _ := o.last()
		_, images := sentImages(t, got)
		if got["model"] != "qwen3.8:27b" || len(images[len(images)-1]) != 1 || images[len(images)-1][0] != base64.StdEncoding.EncodeToString(kept) {
			t.Fatalf("FX2's Ollama got %v with %d pictures", got["model"], len(images[len(images)-1]))
		}
	}
}

// With Best available and one picture, a Head that fits the request takes it when the gate says
// it's the Head's job ("make a 3D model of this"), and a model that sees answers otherwise: a
// request no Head fits by its words isn't even asked about, a question about the picture is
// the model's, and a picture with no words goes to the Head, as every picture did before.
func TestOnePictureWithBestAvailableMayGoToAHead(t *testing.T) {
	o := newPicOllama(t)
	a, up := pictureApp(t, o.srv.URL)
	a.tools.plugins["mesh"] = &installedPlugin{Manifest: PluginManifest{ID: "mesh", Name: "3D from a picture",
		Summary: "A textured 3D model (GLB) of the object in one picture.", WhenToUse: "Someone attaches a picture of an object and asks for a 3D model of it.",
		TaskKinds: []string{"mesh-generation"}, Tags: []string{"3d", "3d model", "mesh", "glb"}, Accepts: []string{"image/png", "image/jpeg", "image/webp"},
		Produces: []string{"model/gltf-binary"}}, Probe: pluginProbe{Have: true}}
	ctx := context.Background()
	if c := a.headForPicture(ctx, "make a 3D model of this", "image/png", pluginScope{}); c == nil || c.ID != "mesh" {
		t.Fatalf("a 3D model asked for: %+v", c)
	}
	gates := func() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.gates) }
	if c := a.headForPicture(ctx, "build a website with this as its hero picture", "image/png", pluginScope{}); c != nil || gates() != 1 {
		t.Fatalf("a website: %+v (%d gates)", c, gates())
	}
	if c := a.headForPicture(ctx, "is this 3d model good enough for a game?", "image/png", pluginScope{}); c != nil || gates() != 2 {
		t.Fatalf("a question about it: %+v (%d gates)", c, gates())
	}
	if c := a.headForPicture(ctx, "", "image/png", pluginScope{}); c == nil || c.ID != "mesh" || gates() != 2 {
		t.Fatalf("no words: %+v (%d gates)", c, gates())
	}

	// Through a chat: the Head's reply, no copies made and no model asked; then the model's.
	pic := circlePNG(t, 640, 416)
	gen, err := a.gens.Start(chatReq{Message: "make a 3D model of this", Attachments: []chatAttachment{up("toy.png", pic)}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	if r := s.Messages[1]; r.Plugin != "mesh" || s.Messages[0].Attached[0].Seen.Sum != "" {
		t.Fatalf("the Head's reply: %+v", r)
	}
	if _, chats, _ := o.last(); chats != 0 {
		t.Fatalf("a model was asked too: %d chats", chats)
	}

	// The message changed, or its reply written again after Chimera was closed on the Head's work: with its picture to the
	// Head as before, or to a model that sees it, whichever the words are for.
	zero := 0
	again := func(what string, req chatReq, head bool) {
		t.Helper()
		req.SessionID = s.ID
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ = a.sessions.Get(s.ID)
		if r := s.Messages[1]; len(s.Messages) != 2 || (r.Plugin == "mesh") != head || !head && (r.Content != "ok" || s.Messages[0].Attached[0].Seen.Sum == "") {
			t.Fatalf("%s: %+v", what, r)
		}
	}
	again("changed a little", chatReq{Message: "make a small 3D model of this", EditAt: &zero}, true)
	cutOff := func() {
		a.sessions.Update(s.ID, func(s *Session) { s.Messages[1] = SessionMessage{Role: "assistant", Status: "pending", GenID: "gone"} })
	}
	cutOff()
	again("written again", chatReq{Regenerate: true}, true)
	again("changed, for a model picked by name", chatReq{Message: "what is this?", EditAt: &zero, Model: "qwen3.8:27b", Here: true}, false)
	again("written again by a model", chatReq{Regenerate: true}, false)
	again("changed back", chatReq{Message: "make a 3D model of this", EditAt: &zero}, true)
	cutOff()
	again("written again, though a model saw it once", chatReq{Regenerate: true}, true)
	again("changed to words for a model", chatReq{Message: "build a website with this as its hero picture", EditAt: &zero}, false)
	again("and changed back", chatReq{Message: "make a 3D model of this", EditAt: &zero}, true)

	gen, err = a.gens.Start(chatReq{Message: "build a website with this as its hero picture", Attachments: []chatAttachment{up("hero.png", pic)}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ = a.sessions.Get(gen.sessionID)
	if r := s.Messages[1]; r.Plugin != "" || r.Content != "ok" || s.Messages[0].Attached[0].Seen.Sum == "" {
		t.Fatalf("the model's reply: %+v", r)
	}
}
