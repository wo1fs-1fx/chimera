package main

import (
	"strings"
	"testing"
	"time"
)

// headChat is a chat like the user's "Picture above test 4" (Dec 3): a picture asked for and
// made by the Z-Image Turbo Head, a change it drew anew, and the person's next words.
func headChat(at time.Time) []SessionMessage {
	return []SessionMessage{
		{Role: "user", Content: "generate a picture of a red pickup truck on a dirt road at sunset", At: at, TimeLine: timeLine(at)},
		{Role: "assistant", Content: "Z-Image Turbo made 1 picture in 28s (1024×1024, 9 steps, seed 1243068663). Its words: “a red pickup truck on a dirt road at sunset”. Not used, since your words didn't ask: keep.",
			Model: "Z-Image Turbo pictures", Plugin: "zimage-mac", At: at.Add(time.Minute), Note: "Options from your request: count 1, keep 0.4, steps 9.",
			Files: []SessionFile{{ID: "b7363c489e423452", Name: "a_red_pickup_truck_on_1243068663.png", MIME: "image/png", Bytes: 1136898, Width: 1024, Height: 1024}}},
		{Role: "user", Content: "is that a Ford?", At: at.Add(2 * time.Minute), TimeLine: timeLine(at.Add(2 * time.Minute))},
		{Role: "assistant", Content: "It could be any pickup: the picture shows no badge.", Model: "qwen3.8:27b", At: at.Add(3 * time.Minute)},
		{Role: "user", Content: "make it a 3D model", At: at.Add(4 * time.Minute), TimeLine: timeLine(at.Add(4 * time.Minute))},
		{Role: "assistant", Content: "Hunyuan3D 2.1 made truck_textured.glb (2.3 MB, 40,000 faces, textured) in 2m15s.", Model: "Hunyuan3D textured 3D model from a picture", Plugin: "hunyuan3d-mac", At: at.Add(5 * time.Minute),
			Files: []SessionFile{{ID: "c1", Name: "truck_textured.glb", MIME: "model/gltf-binary", Bytes: 2300000}, {ID: "c2", Name: "truck_preview.png", MIME: "image/png", Bytes: 90000, Width: 512, Height: 512}}},
		{Role: "user", Content: "again", At: at.Add(6 * time.Minute), TimeLine: timeLine(at.Add(6 * time.Minute))},
		{Role: "assistant", Content: "Z-Image Turbo stopped.", Model: "Z-Image Turbo pictures", Plugin: "zimage-mac", Status: "error", Error: "stopped", At: at.Add(7 * time.Minute)},
	}
}

// A chat model given a chat that holds a Head's reply took it for its own words and answered
// in its form, claiming a picture that was never made (deepseek-r1:70b, Dec 3). In a chat with
// a start, a Head's reply goes as Chimera's line after the message it answered, and the system
// note says the Heads' work isn't the model's; chats from before notes and engines get what they
// always got.
func TestAHeadsReplyGoesToAChatModelAsChimerasLine(t *testing.T) {
	at := time.Date(2026, 12, 3, 20, 46, 0, 0, time.Local)
	msgs := headChat(at)
	st := &ChatStart{Version: noteVersion, At: at, ToolsSince: at}

	h := chatHistoryFor(msgs, st)
	if len(h) != 5 || h[0].Role != "user" || h[1].Role != "user" || h[2].Role != "assistant" || h[3].Role != "user" || h[4].Role != "user" {
		t.Fatalf("sent %d messages: %+v", len(h), h)
	}
	want := "[Chimera: this message went to Z-Image Turbo pictures, one of Chimera's tools (a Head), not to you. It made a_red_pickup_truck_on_1243068663.png (a 1024×1024 picture) and said: “Z-Image Turbo made 1 picture in 28s (1024×1024, 9 steps, seed 1243068663). Its words: “a red pickup truck on a dirt road at sunset”. Not used, since your words didn't ask: keep.”]"
	if h[0].Content != msgs[0].Content+"\n\n"+msgs[0].TimeLine+"\n\n"+want {
		t.Fatalf("the Head's reply went as %q", h[0].Content)
	}
	want3d := "[Chimera: this message went to Hunyuan3D textured 3D model from a picture, one of Chimera's tools (a Head), not to you. It made truck_textured.glb (a 3D model) and truck_preview.png (a 512×512 picture) and said: “Hunyuan3D 2.1 made truck_textured.glb (2.3 MB, 40,000 faces, textured) in 2m15s.”]"
	if h[3].Content != "make it a 3D model\n\n"+msgs[4].TimeLine+"\n\n"+want3d {
		t.Fatalf("the 3D Head's reply went as %q", h[3].Content)
	}
	if h[2].Content != msgs[3].Content || h[1].Content != "is that a Ford?\n\n"+msgs[2].TimeLine || h[4].Content != "again\n\n"+msgs[6].TimeLine {
		t.Fatalf("a model's reply or the person's words changed: %+v", h)
	}
	for _, m := range h {
		if strings.Contains(m.Content, "Z-Image Turbo stopped") {
			t.Fatal("a Head's reply that failed went")
		}
	}
	// A Head's reply with nothing of the person's before it (as a compacted chat could start)
	// goes as a line of its own.
	if h := chatHistoryFor([]SessionMessage{msgs[1], msgs[2]}, st); len(h) != 2 || h[0].Role != "user" || h[0].Content != want {
		t.Fatalf("a Head's reply first went as %+v", h)
	}

	// A chat from before notes sends what it always sent: the Head's own words, no note.
	old := chatHistory(msgs)
	if len(old) != 7 || old[1].Role != "assistant" || old[1].Content != msgs[1].Content || old[5].Content != msgs[5].Content {
		t.Fatalf("a chat from before notes got %+v", old)
	}
	if chatHistoryFor(msgs, nil)[1].Content != msgs[1].Content {
		t.Fatal("no start isn't a chat from before notes")
	}
	// Engines keep what they always got (their chats are kept as the server read them).
	if e := engineHistory(msgs, "Fake Flash", time.Time{}); e[1].Content != msgs[1].Content || e[5].Content != msgs[5].Content {
		t.Fatalf("an engine got %q", e[1].Content)
	}

	// The system note: the sentence only in a chat that holds a Head's finished reply.
	if !hasHeadReply(msgs) || hasHeadReply(msgs[:1]) || hasHeadReply([]SessionMessage{msgs[0], msgs[7]}) {
		t.Fatal("hasHeadReply reads the chat wrong")
	}
	plain := chatSystemNoteFor(st, true)
	if strings.Contains(plain, chatHeadsNote) || chatSystemNoteHeads(st, true, false) != plain {
		t.Fatal("a chat with no Head's reply got the sentence")
	}
	with := chatSystemNoteHeads(st, true, true)
	if with != plain+"\n\n"+chatHeadsNote+chatHeadsPicturesNote+chatHeadsAskedNote {
		t.Fatalf("a chat with a Head's reply was told %q", strings.TrimPrefix(with, plain))
	}
	if off := chatSystemNoteHeads(st, false, true); !strings.HasSuffix(off, chatHeadsNote+chatHeadsAskedNote) || strings.Contains(off, "![name](picture)") {
		t.Fatalf("a chat kept off the web was told %q", off)
	}
	if chatSystemNoteHeads(nil, true, true) != "" {
		t.Fatal("a chat from before notes got a system message")
	}

	// Compacting such a chat: the summarizer reads the Head's reply as the tool's, not the model's.
	tr := compactTranscript(&Session{Messages: msgs}, 0, 4, compactReadMax)
	if !strings.Contains(tr, "Chimera's tool Z-Image Turbo pictures (a Head), not the model") || !strings.Contains(tr, "The model (qwen3.8:27b)") || strings.Contains(tr, "The model (Z-Image") {
		t.Fatalf("the summarizer read:\n%s", tr)
	}
}

// Through the chat page's path to a stand-in Ollama: a chat with a start and a Head's reply
// goes with the sentence and the line, one from before notes as it always went.
func TestAChatModelHearsTheHeadsWorkIsntItsOwn(t *testing.T) {
	o := newChatOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()

	at := time.Now().Add(-time.Hour)
	msgs := headChat(at)[:2]
	sess := &Session{ID: randomID(6), Title: "Picture above", Created: at, Messages: append([]SessionMessage(nil), msgs...),
		Start: &ChatStart{Version: noteVersion, At: at, ToolsSince: at}}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "add a goblin driving it", Model: "gemma4:12b"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	got := o.last()
	if len(got) != 3 || got[0].Role != "system" || !strings.Contains(got[0].Content, chatHeadsNote) {
		t.Fatalf("the chat went as %+v", got)
	}
	if got[1].Role != "user" || got[1].Content != msgs[0].Content+"\n\n"+msgs[0].TimeLine+"\n\n"+headReplyLine(msgs[1]) || got[2].Role != "user" || !strings.HasPrefix(got[2].Content, "add a goblin driving it\n\n[Chimera: on the person's computer") {
		t.Fatalf("the Head's reply went as %q, the message as %q", got[1].Content, got[2].Content)
	}

	// A chat from before notes: no system message, the Head's own words, as always.
	oldSess := &Session{ID: randomID(6), Title: "An older picture", Created: at, Messages: append([]SessionMessage(nil), msgs...)}
	oldSess.Messages[0].TimeLine = ""
	if err := a.sessions.Save(oldSess); err != nil {
		t.Fatal(err)
	}
	g2, err := a.gens.Start(chatReq{SessionID: oldSess.ID, Message: "add a goblin driving it", Model: "gemma4:12b"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	got = o.last()
	if len(got) != 3 || got[0].Role != "user" || got[0].Content != msgs[0].Content || got[1].Content != msgs[1].Content || got[2].Content != "add a goblin driving it" {
		t.Fatalf("a chat from before notes went as %+v", got)
	}
}
