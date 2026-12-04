package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Only the last reply's song, from a Head that finished, can be changed by words alone, the same
// rule as the picture above: a song known by its name counts when its type isn't known, and one
// the person sent, or one from further back, doesn't.
func TestHeadSong(t *testing.T) {
	mp3 := SessionFile{ID: "s1", Name: "riddim_3555269157.mp3", MIME: "audio/mpeg"}
	cover := SessionFile{ID: "p1", Name: "cover.png", MIME: "image/png"}
	user := SessionMessage{Role: "user", Content: "a heavy riddim"}
	head := SessionMessage{Role: "assistant", Plugin: "comfyui-music", Files: []SessionFile{mp3}}
	cases := []struct {
		name string
		msgs []SessionMessage
		want string
	}{
		{"song just made", []SessionMessage{user, head}, "s1"},
		{"no messages", nil, ""},
		{"a model's reply since", []SessionMessage{user, head, user, {Role: "assistant", Content: "Glad you like it."}}, ""},
		{"head failed", []SessionMessage{user, {Role: "assistant", Plugin: "comfyui-music", Status: "error"}}, ""},
		{"a picture, no song", []SessionMessage{user, {Role: "assistant", Plugin: "comfyui-image", Files: []SessionFile{cover}}}, ""},
		{"a song and its cover", []SessionMessage{user, {Role: "assistant", Plugin: "x", Files: []SessionFile{mp3, cover}}}, "s1"},
		{"a song known by its name alone", []SessionMessage{user, {Role: "assistant", Plugin: "x", Files: []SessionFile{{ID: "s2", Name: "take.WAV"}}}}, "s2"},
		{"notes, no song", []SessionMessage{user, {Role: "assistant", Plugin: "x", Files: []SessionFile{{ID: "t1", Name: "notes.txt", MIME: "text/plain"}}}}, ""},
		{"a song you sent, no head", []SessionMessage{{Role: "user", Files: []SessionFile{mp3}}, {Role: "assistant", Content: "Nice drop."}}, ""},
	}
	for _, c := range cases {
		got := headSong(c.msgs)
		if (got == nil) != (c.want == "") || (got != nil && got.ID != c.want) {
			t.Errorf("%s: got %+v, want %q", c.name, got, c.want)
		}
	}
}

func TestSongMIME(t *testing.T) {
	for _, c := range []struct{ name, mime, want string }{
		{"a.mp3", "audio/mpeg", "audio/mpeg"},
		{"a.bin", "audio/wave; codecs=1", "audio/wave"},
		{"a.mp3", "", "audio/mpeg"},
		{"a.mp3", "application/octet-stream", "audio/mpeg"},
		{"a.flac", "", "audio/flac"},
		{"a.WAV", "", "audio/wav"},
		{"a.mp3", "image/png", ""},
		{"a.mp4", "video/mp4", ""},
		{"a.txt", "", ""},
	} {
		if got := songMIME(SessionFile{Name: c.name, MIME: c.mime}); got != c.want {
			t.Errorf("%s (%q): got %q, want %q", c.name, c.mime, got, c.want)
		}
	}
}

// songGate is a stand-in Ollama whose Head gate says yes to a change to the song above only when
// the person's words ask for one ("rap", "drop", "longer"), no to anything about a picture above
// and no to a Head for words alone; anything else gets "ok" from the chat model.
type songGate struct {
	mu    sync.Mutex
	asked []string // each gate's question: "song", "picture" or "words"
	chats int
	srv   *httptest.Server
}

func newSongGate(t *testing.T) *songGate {
	g := &songGate{}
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
			kind, use := "words", false
			if _, after, ok := strings.Cut(q, "Now the person says: \""); ok {
				words, _, _ := strings.Cut(after, "\"")
				kind = "picture"
				if strings.Contains(q, "was a song") {
					kind = "song"
					use = strings.Contains(words, "rap") || strings.Contains(words, "drop") || strings.Contains(words, "longer")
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

func (g *songGate) took() (asked []string, chats int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	asked, chats = g.asked, g.chats
	g.asked, g.chats = nil, 0
	return
}

// Words alone after a Head's song, with Best available, take that song to a Head that changes songs
// (FX4, Dec 4: "add a lil wayne style rap vocal over it" went to a chat model that couldn't open the
// MP3): "add a rap vocal over it" and "make the drop heavier" to the music Head, not to one that takes
// songs but gives back words; "what key is it in?" to the chat model. Not after a picture, not for a
// song the person sent, and not with a model picked by name.
func TestWordsAfterAHeadsSongUseIt(t *testing.T) {
	g := newSongGate(t)
	a, _ := pictureApp(t, g.srv.URL)
	a.tools.plugins["music"] = &installedPlugin{Manifest: PluginManifest{ID: "music", Name: "Music",
		Summary: "A song from words, or a change to a song it's given.", TaskKinds: []string{"music-generation"},
		Accepts: []string{"audio/*"}, OptionalInput: true, Produces: []string{"audio/*"}}, Probe: pluginProbe{Have: true}}
	a.tools.plugins["notes"] = &installedPlugin{Manifest: PluginManifest{ID: "notes", Name: "Song notes",
		Summary: "The chords and lyrics of a song it's given, as text.", TaskKinds: []string{"transcription"},
		Accepts: []string{"audio/*"}, Produces: []string{"text/plain"}}, Probe: pluginProbe{Have: true}}
	a.tools.plugins["pic"] = &installedPlugin{Manifest: PluginManifest{ID: "pic", Name: "Pictures",
		Summary: "A picture from words, or an attached picture reworked.", TaskKinds: []string{"image-generation"},
		Accepts: []string{"image/png", "image/jpeg", "image/webp"}, OptionalInput: true, Produces: []string{"image/png"}}, Probe: pluginProbe{Have: true}}
	song := []byte("ID3\x04\x00\x00\x00\x00\x00\x00 not really an mp3")
	chatWith := func(msgs []SessionMessage, data []byte) string {
		t.Helper()
		s := a.sessions.New()
		for i := range msgs {
			for j, f := range msgs[i].Files {
				sf, err := a.sessions.SaveFile(s.ID, f.Name, f.MIME, data)
				if err != nil {
					t.Fatal(err)
				}
				msgs[i].Files[j] = sf
			}
		}
		s.Messages = msgs
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	afterSong := func() string {
		return chatWith([]SessionMessage{{Role: "user", Content: "a heavy riddim, no vocals"},
			{Role: "assistant", Plugin: "music", Files: []SessionFile{{Name: "riddim_3555269157.mp3", MIME: "audio/mpeg"}}}}, song)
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

	for _, words := range []string{"can u take this existing song we just made and add a rap vocal over it?", "make the drop heavier"} {
		r := send(afterSong(), "", words)
		if asked, chats := g.took(); r.Plugin != "music" || !strings.Contains(r.Note, songAboveWhy) || !slices.Equal(asked, []string{"song"}) || chats != 0 {
			t.Fatalf("%q: %q, note %q, gates %v, %d chats", words, r.Plugin, r.Note, asked, chats)
		}
	}
	r := send(afterSong(), "", "what key is it in?")
	if asked, chats := g.took(); r.Plugin != "" || r.Content != "ok" || len(asked) == 0 || asked[0] != "song" || chats != 1 {
		t.Fatalf("a question about it: %q %q, gates %v, %d chats", r.Plugin, r.Content, asked, chats)
	}
	r = send(chatWith([]SessionMessage{{Role: "user", Content: "draw a red truck"},
		{Role: "assistant", Plugin: "pic", Files: []SessionFile{{Name: "truck.png", MIME: "image/png"}}}}, circlePNG(t, 64, 64)), "", "add a rap vocal over it")
	if asked, _ := g.took(); r.Plugin == "music" || slices.Contains(asked, "song") {
		t.Fatalf("after a picture: %q, gates %v", r.Plugin, asked)
	}
	r = send(chatWith([]SessionMessage{{Role: "user", Content: "what do you think?", Files: []SessionFile{{Name: "mine.mp3", MIME: "audio/mpeg"}}},
		{Role: "assistant", Content: "Nice drop."}}, song), "", "add a rap vocal over it")
	if asked, _ := g.took(); r.Plugin == "music" || slices.Contains(asked, "song") {
		t.Fatalf("after a song the person sent: %q, gates %v", r.Plugin, asked)
	}
	r = send(afterSong(), "qwen3:14b", "add a rap vocal over it")
	if asked, chats := g.took(); r.Plugin != "" || len(asked) != 0 || chats != 1 {
		t.Fatalf("a model picked by name: %q, gates %v, %d chats", r.Plugin, asked, chats)
	}
}

// The song above goes to its Head as it was saved, with its type: a Head's song kept under
// another type is sent as the song its name says.
func TestSongForHeadSendsTheSongAsSaved(t *testing.T) {
	g := newSongGate(t)
	a, _ := pictureApp(t, g.srv.URL)
	a.tools.plugins["music"] = &installedPlugin{Manifest: PluginManifest{ID: "music", Name: "Music",
		Summary: "A song from words, or a change to a song it's given.", Accepts: []string{"audio/*"}, OptionalInput: true,
		Produces: []string{"audio/*"}}, Probe: pluginProbe{Have: true}}
	s := a.sessions.New()
	data := []byte("ID3\x04\x00\x00\x00\x00\x00\x00 a song")
	sf, err := a.sessions.SaveFile(s.ID, "take.mp3", "application/octet-stream", data)
	if err != nil {
		t.Fatal(err)
	}
	gen := &generation{sessionID: s.ID}
	f, got, choice := a.gens.songForHead(t.Context(), gen, chatReq{}, "make it longer", &sf)
	if choice == nil || choice.ID != "music" || f == nil || f.MIME != "audio/mpeg" || f.Name != "take.mp3" || !bytes.Equal(got, data) {
		t.Fatalf("choice %+v, file %+v, %d bytes", choice, f, len(got))
	}
	if f, _, choice := a.gens.songForHead(t.Context(), gen, chatReq{}, "nice one", &sf); choice != nil || f != nil {
		t.Fatalf("a comment took the song to %+v", choice)
	}
}
