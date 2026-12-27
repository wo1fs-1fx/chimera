package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Only the last reply's picture, from a Head that finished, can be changed by words alone; a
// reply that made a 3D model or a video offers none (its picture is a preview, a rig's poses
// sheet or a frame).
func TestHeadPicture(t *testing.T) {
	pic := SessionFile{ID: "p1", Name: "image_1.png", MIME: "image/png"}
	glb := SessionFile{ID: "g1", Name: "chair.glb", MIME: "model/gltf-binary"}
	poses := SessionFile{ID: "r1", Name: "character_poses.png", MIME: "image/png"}
	viewer := SessionFile{ID: "r2", Name: "character_viewer.html", MIME: "text/html; charset=utf-8"}
	rigged := SessionFile{ID: "r3", Name: "character_rigged.glb", MIME: "model/gltf-binary"}
	clip := SessionFile{ID: "v1", Name: "clip.mp4", MIME: "video/mp4"}
	user := SessionMessage{Role: "user", Content: "a blue pickup"}
	head := SessionMessage{Role: "assistant", Plugin: "comfyui-image", Files: []SessionFile{pic}}
	cases := []struct {
		name string
		msgs []SessionMessage
		want string
	}{
		{"picture just made", []SessionMessage{user, head}, "p1"},
		{"no messages", nil, ""},
		{"a model's reply since", []SessionMessage{user, head, user, {Role: "assistant", Content: "Nice truck."}}, ""},
		{"head failed", []SessionMessage{user, {Role: "assistant", Plugin: "comfyui-image", Status: "error"}}, ""},
		{"head made a mesh", []SessionMessage{user, {Role: "assistant", Plugin: "hunyuan3d-mesh", Files: []SessionFile{glb}}}, ""},
		{"a 3D Head's mesh and its preview", []SessionMessage{user, {Role: "assistant", Plugin: "hunyuan3d-mac", Files: []SessionFile{glb, pic}}}, ""},
		{"a rig's poses sheet, viewer and GLB", []SessionMessage{user, {Role: "assistant", Plugin: "rig-transfer", Files: []SessionFile{poses, viewer, rigged}}}, ""},
		{"a video and its frame", []SessionMessage{user, {Role: "assistant", Plugin: "comfyui-video", Files: []SessionFile{pic, clip}}}, ""},
		{"a model known by its name alone", []SessionMessage{user, {Role: "assistant", Plugin: "x", Files: []SessionFile{pic, {ID: "g2", Name: "duck.GLB"}}}}, ""},
		{"a picture and its notes", []SessionMessage{user, {Role: "assistant", Plugin: "perspective-shadow", Files: []SessionFile{{ID: "t1", Name: "notes.txt", MIME: "text/plain"}, pic}}}, "p1"},
		{"a picture you sent, no head", []SessionMessage{{Role: "user", Files: []SessionFile{pic}}, {Role: "assistant", Content: "It's a truck."}}, ""},
	}
	for _, c := range cases {
		got := headPicture(c.msgs)
		if (got == nil) != (c.want == "") || (got != nil && got.ID != c.want) {
			t.Errorf("%s: got %+v, want %q", c.name, got, c.want)
		}
	}
}

// Heads that edit come before ones that only redraw, and 3D and video makers
// are kept apart from editors, each for its own question: a 3D Head that also
// gives back a preview (hunyuan3d-mac) or a rig that gives back its poses sheet
// (rig-transfer) makes 3D models, not changed pictures.
func TestPictureCandidates(t *testing.T) {
	cands := []PluginCandidate{
		{ID: "zimage-mac", Produces: []string{"image/png"}, Caps: []string{"image-gen"}},
		{ID: "hunyuan3d-mac", Produces: []string{"model/gltf-binary", "image/png"}},
		{ID: "comfyui-image", Produces: []string{"image/png"}, Caps: []string{"image-edit", "image-gen"}},
		{ID: "comfyui-3d", Produces: []string{"model/gltf-binary"}, Caps: []string{"image-to-3d"}},
		{ID: "comfyui-video", Produces: []string{"video/mp4"}},
		{ID: "comfyui-music", Produces: []string{"audio/*"}},
		{ID: "rig-transfer", Produces: []string{"image/png", "text/html", "model/gltf-binary"}},
		{ID: "unlimited-svg", Produces: []string{"image/png", "image/svg+xml"}, Caps: []string{"vector-drawing"}},
		{ID: "a-painter", Produces: []string{"image/png", "image/svg+xml"}, Caps: []string{"image-edit"}},
	}
	ids := func(kind string) []string {
		var out []string
		for _, u := range pictureUses {
			if u.kind == kind {
				for _, p := range pictureCandidates(cands, u) {
					out = append(out, p.ID)
				}
			}
		}
		return out
	}
	for kind, want := range map[string][]string{
		"edit":  {"comfyui-image", "a-painter", "zimage-mac"},
		"3d":    {"hunyuan3d-mac", "comfyui-3d", "rig-transfer"},
		"video": {"comfyui-video"},
		"svg":   {"unlimited-svg"},
	} {
		if got := ids(kind); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", kind, got, want)
		}
	}
	if cands[0].ID != "zimage-mac" {
		t.Errorf("the hub's list was reordered: %v", cands)
	}
}

// What the words name is asked about first; changing the picture otherwise. A hint
// counts as a word of its own or with a common ending ("rigged"), not inside another
// word ("right", "brighter", "removing", "gift").
func TestPictureUseOrder(t *testing.T) {
	for text, first := range map[string]string{
		"add a goblin driving":                "edit",
		"can u turn this duck into a 3d mesh": "3d",
		"make it a 3D model I can print":      "3d",
		"animate this":                        "video",
		"make a short video of it":            "video",
		"move the goblin to the left":         "edit",
		"move the goblin to the right":        "edit",
		"make it brighter":                    "edit",
		"try removing the hat":                "edit",
		"put a gift box on the seat":          "edit",
		"rig this character":                  "3d",
		"i want it rigged and animated":       "3d",
		"turn it into an animation":           "video",
		"3d-printed version please":           "3d",
		"Turn it into an SVG.":                "svg",
		"can i have that as a vector file":    "svg",
		"vectorize it":                        "svg",
		"trace it for my plotter":             "svg",
		"put it on a railway track":           "edit",
	} {
		if got := pictureUseOrder(text)[0].kind; got != first {
			t.Errorf("%q: asked %s first, want %s", text, got, first)
		}
	}
}

// pictureGate is a stand-in Ollama whose Head gate says yes to a use of the picture above
// only when the person's words fit it ("3d", "brighter", "video"), and to a Head for words
// alone only for "draw …"; anything else gets "ok" from the chat model.
type pictureGate struct {
	mu    sync.Mutex
	asked []string // each gate's question: "edit", "3d", "video", "svg" or "words"
	chats int
	srv   *httptest.Server
}

func newPictureGate(t *testing.T) *pictureGate {
	g := &pictureGate{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			g.mu.Lock()
			defer g.mu.Unlock()
			if req["format"] == nil {
				g.chats++
				b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": "ok"}, "done": true, "eval_count": 3})
				w.Write(append(b, '\n'))
				return
			}
			msgs, _ := req["messages"].([]any)
			last, _ := msgs[len(msgs)-1].(map[string]any)
			q := fmt.Sprint(last["content"])
			kind, use := "words", strings.Contains(q, "Request: draw ")
			if _, after, ok := strings.Cut(q, "Now the person says: \""); ok {
				words, _, _ := strings.Cut(after, "\"")
				switch {
				case strings.Contains(q, "into a 3D model, mesh or object"):
					kind, use = "3d", strings.Contains(words, "3d")
				case strings.Contains(q, "as an SVG or another vector file"):
					kind, use = "svg", strings.Contains(words, "SVG")
				case strings.Contains(q, "make a video, clip or animation"):
					kind, use = "video", strings.Contains(words, "video")
				default:
					kind, use = "edit", strings.Contains(words, "brighter")
				}
			}
			g.asked = append(g.asked, kind)
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": fmt.Sprintf(`{"use": %v}`, use)}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *pictureGate) took() (asked []string, chats int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	asked, chats = g.asked, g.chats
	g.asked, g.chats = nil, 0
	return
}

// Words alone after a Head's picture, with Best available, take that picture to the Head
// that does what they ask (patches 0010 and 0012 from FX4, Dec 3): "turn it into a 3d
// model" to the 3D Head, asked about first; "make it brighter" to the picture Head, not to
// the 3D Head that also gives back a preview; "nice!" to the chat model. Not after a 3D
// Head's reply (its preview isn't the picture above), and not with a model picked by name.
func TestWordsAfterAHeadsPictureUseIt(t *testing.T) {
	g := newPictureGate(t)
	a, _ := pictureApp(t, g.srv.URL)
	pics := []string{"image/png", "image/jpeg", "image/webp"}
	a.tools.plugins["pic"] = &installedPlugin{Manifest: PluginManifest{ID: "pic", Name: "Pictures",
		Summary: "A picture from words, or an attached picture reworked.", TaskKinds: []string{"image-generation"},
		Accepts: pics, OptionalInput: true, Produces: []string{"image/png"}}, Probe: pluginProbe{Have: true}}
	a.tools.plugins["mesh"] = &installedPlugin{Manifest: PluginManifest{ID: "mesh", Name: "3D from a picture",
		Summary: "A 3D model (GLB) of the object in one picture, with a preview.", TaskKinds: []string{"mesh-generation"},
		Accepts: pics, Produces: []string{"model/gltf-binary", "image/png"}}, Probe: pluginProbe{Have: true}}
	a.tools.plugins["svg"] = &installedPlugin{Manifest: PluginManifest{ID: "svg", Name: "A picture as an SVG",
		Summary: "A picture drawn again in vector shapes.", TaskKinds: []string{"vector-drawing"},
		Accepts: pics, Produces: []string{"image/png", "image/svg+xml"}}, Probe: pluginProbe{Have: true}}
	chatAfter := func(head string, files ...SessionFile) string {
		t.Helper()
		s := a.sessions.New()
		for i, f := range files {
			sf, err := a.sessions.SaveFile(s.ID, f.Name, f.MIME, circlePNG(t, 64, 64))
			if err != nil {
				t.Fatal(err)
			}
			files[i] = sf
		}
		s.Messages = []SessionMessage{{Role: "user", Content: "draw a red truck"}, {Role: "assistant", Plugin: head, Files: files}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	send := func(id, model, text string) SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Model: model, Message: text})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(id)
		return s.Messages[len(s.Messages)-1]
	}
	truck := SessionFile{Name: "truck.png", MIME: "image/png"}

	r := send(chatAfter("pic", truck), "", "turn it into a 3d model")
	if asked, chats := g.took(); r.Plugin != "mesh" || !strings.Contains(r.Note, "Making a 3D model from the picture above.") ||
		!slices.Equal(asked, []string{"3d"}) || chats != 0 {
		t.Fatalf("a 3D model of the picture above: %q, note %q, gates %v, %d chats", r.Plugin, r.Note, asked, chats)
	}
	r = send(chatAfter("pic", truck), "", "add a goblin driving it, and make it brighter")
	if asked, chats := g.took(); r.Plugin != "pic" || !strings.Contains(r.Note, "Changing the picture above.") ||
		!slices.Equal(asked, []string{"edit"}) || chats != 0 {
		t.Fatalf("the picture above changed: %q, note %q, gates %v, %d chats", r.Plugin, r.Note, asked, chats)
	}
	r = send(chatAfter("pic", truck), "", "Turn it into an SVG.")
	if asked, chats := g.took(); r.Plugin != "svg" || r.Note != "Drawing the picture above as an SVG." ||
		!slices.Equal(asked, []string{"svg"}) || chats != 0 {
		t.Fatalf("an SVG of the picture above: %q, note %q, gates %v, %d chats", r.Plugin, r.Note, asked, chats)
	}
	r = send(chatAfter("pic", truck), "", "nice!") // and nobody is asked about an SVG here
	if asked, chats := g.took(); r.Plugin != "" || r.Content != "ok" || !slices.Equal(asked, []string{"edit", "3d"}) || chats != 1 {
		t.Fatalf("a comment on it: %q %q, gates %v, %d chats", r.Plugin, r.Content, asked, chats)
	}
	r = send(chatAfter("mesh", SessionFile{Name: "truck.glb", MIME: "model/gltf-binary"}, SessionFile{Name: "truck_preview.png", MIME: "image/png"}), "", "make it brighter")
	if asked, chats := g.took(); r.Plugin != "" || slices.ContainsFunc(asked, func(k string) bool { return k != "words" }) || chats != 1 {
		t.Fatalf("after a 3D Head's reply: %q, gates %v, %d chats", r.Plugin, asked, chats)
	}
	r = send(chatAfter("pic", truck), "qwen3:14b", "turn it into a 3d model")
	if asked, chats := g.took(); r.Plugin != "" || len(asked) != 0 || chats != 1 {
		t.Fatalf("a model picked by name: %q, gates %v, %d chats", r.Plugin, asked, chats)
	}
}
