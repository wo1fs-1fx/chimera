package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// More of what an engine that sees is shown (engine_pictures.go): what Compact counts of the
// pictures, the other tools' words when a reply can't show any, a Stop while they're readied,
// check_page with no screenshot to show, the cap on a message's pictures, what a reply counts of
// a copy that's gone, a chat that starts again keeping its sight, and the reply's notes.

// Compact's figure for the part it sums up counts the pictures as the chat's own engine is to get
// them next, as the page counts them (spanTokens): as pictures while it sees, else as
// the lines in their place; a call's picture only with the chat's tools; none for a chat whose
// start isn't an engine's.
func TestCompactCountsPicturesAsTheChatSendsThem(t *testing.T) {
	a, _, proj, _, _ := seeingApp(t, nil)
	look := ToolCall{ID: "c1", Name: "look_at", Args: json.RawMessage(`{"path":"a.png"}`), Result: "Above is `a.png`.",
		Picture: &SentPicture{Sum: strings.Repeat("c", 64), W: 640, H: 480, Tokens: 302}}
	chat := func(st *ChatStart, pictures bool) *Session {
		files := []AttachedFile{{Path: "a.png", Kind: "picture", Seen: SentPicture{N: 1, Sum: strings.Repeat("a", 64), W: 1024, H: 1024, Tokens: 1026}},
			{Path: "b.png", Kind: "picture", Seen: SentPicture{N: 2, Sum: strings.Repeat("b", 64), W: 1024, H: 768, Tokens: 770}}, {Path: "c.txt", Kind: "text"}}
		call := look
		if !pictures {
			files[0].Seen, files[1].Seen, call.Picture = SentPicture{}, SentPicture{}, nil
		}
		return &Session{Start: st, Messages: []SessionMessage{{Role: "user", Content: "first"}, {Role: "assistant", Content: "ok"},
			{Role: "user", Content: "look at these", Attached: files}, {Role: "assistant", Content: "Two pictures.", Rounds: []ToolRound{{Calls: []ToolCall{call}}}},
			{Role: "user", Content: "next"}, {Role: "assistant", Content: "two"}}}
	}
	adds := func(st *ChatStart) int {
		return a.compactBefore(chat(st, true), 4) - a.compactBefore(chat(st, false), 4)
	}
	seeing := &ChatStart{Engine: "fake", Tools: toolSetVersion, Sees: true}
	noTools := &ChatStart{Engine: "fake", Sees: true}
	if n := adds(seeing); n != 1026+770+302 {
		t.Fatalf("a chat that sees, on an engine that sees: %d", n)
	}
	if n := adds(noTools); n != 1026+770 {
		t.Fatalf("without its tools, its rounds don't go: %d", n)
	}
	if n := adds(&ChatStart{Engine: "fake", Tools: toolSetVersion}); n != 23+19 {
		t.Fatalf("a chat begun blind: %d", n)
	}
	// Its engine can't see now (its projector's drive is gone): the lines in their place.
	if err := os.Rename(proj, proj+".away"); err != nil {
		t.Fatal(err)
	}
	if n := adds(seeing); n != 23+19 {
		t.Fatalf("its engine can't see now: %d", n)
	}
	if n := adds(noTools); n != 23 {
		t.Fatalf("its engine can't see now, without tools: %d", n)
	}
	for name, st := range map[string]*ChatStart{"never on an engine": {Tools: toolSetVersion, Sees: true}, "from before notes": nil} {
		if n := adds(st); n != 0 {
			t.Errorf("a chat %s: %d", name, n)
		}
	}
}

// When a chat sees and this reply's server can't, look_at refuses every call in the reply, so the
// other tools don't send the model to it: they say why, as they do when a look had no room.
func TestABlindReplysToolsDontSendTheModelToLookAt(t *testing.T) {
	folder, _ := toolFolder(t)
	work := t.TempDir()
	png, err := os.ReadFile(filepath.Join(folder, "logo.png"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(work, "render.png"), png, 0o644)
	pic := []scriptMade{{rel: "render.png", size: int64(len(png)), kind: "picture"}}
	const why = "its server is running without its vision projector"
	blind := &toolSet{app: &App{}, engine: "Fake Flash", folder: folder, set: toolSetVersion, blind: why}
	if res, _, _ := toolCall(t, blind, "read_file", `{"path": "logo.png"}`); !strings.Contains(res, " look_at can't look at it in this reply either: "+why+".") || strings.Contains(res, "Look at it with look_at") {
		t.Errorf("read_file of a picture: %q", res)
	}
	if res, _, _ := toolCall(t, blind, "list_files", `{"path": "logo.png"}`); res != "`logo.png` is a file, not a folder: read it with read_file." {
		t.Errorf("list_files of a picture: %q", res)
	}
	if got := blind.copyBack(work, pic); !strings.Contains(got, " (look_at can't look at its pictures in this reply: "+why+"): `runs/1/render.png`") {
		t.Errorf("run_script's copies: %q", got)
	}
	// A reply that sees, as before.
	sees := &toolSet{app: &App{}, engine: "Fake Flash", folder: folder, set: toolSetVersion, sees: true}
	if res, _, _ := toolCall(t, sees, "read_file", `{"path": "logo.png"}`); !strings.Contains(res, " Look at it with look_at instead.") {
		t.Errorf("read_file of a picture, seeing: %q", res)
	}
	if res, _, _ := toolCall(t, sees, "list_files", `{"path": "logo.png"}`); !strings.HasSuffix(res, " (or, for a picture, look at it with look_at).") {
		t.Errorf("list_files of a picture, seeing: %q", res)
	}
	if got := sees.copyBack(work, pic); !strings.Contains(got, " (look_at can look at its pictures): `runs/2/render.png`") {
		t.Errorf("run_script's copies, seeing: %q", got)
	}
}

// A Stop while a message's pictures are readied (copies for an engine that sees, or lines by the
// vision model) keeps what was finished, and the model isn't told the time for the rest ran out:
// the note says only that they weren't shown (or looked at).
func TestAStopWhilePicturesAreReadiedIsntTheTimeRunningOut(t *testing.T) {
	a, _, _, e, _ := seeingApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	three := func(shade uint8) []AttachedFile {
		var files []AttachedFile
		for i, n := range []string{"red", "green", "blue"} {
			data := pngOf(t, flat(60+10*i, 40, color.NRGBA{shade, uint8(80 * i), 40, 255}))
			name := n + string(rune('0'+shade%10)) + ".png"
			os.WriteFile(filepath.Join(folder, name), data, 0o644)
			files = append(files, AttachedFile{Path: name, Bytes: int64(len(data)), Kind: "picture"})
		}
		return files
	}
	stopAt := func(cancel context.CancelFunc) func(string, float64) {
		return func(s string, _ float64) {
			if strings.Contains(s, ": 2 of 3") {
				cancel() // Stop, as the second is readied
			}
		}
	}
	// Copies for an engine that sees.
	files := three(201)
	ctx, cancel := context.WithCancel(context.Background())
	var ex noteExtras
	a.showPictures(ctx, sess.ID, "fake", folder, files, &ex, stopAt(cancel))
	_, note := describeAttachmentsWith(folder, files, 24000, ex)
	if shownCount(files) != 2 || strings.Contains(ex.NotShown, "ran out") || !strings.Contains(note, "The other pictures come with only their facts (they weren't shown).") {
		t.Fatalf("stopped as the pictures were shown: %d shown, why %q, the note:\n%s", shownCount(files), ex.NotShown, note)
	}
	// Lines by the vision model.
	files = three(202)
	ctx, cancel = context.WithCancel(context.Background())
	ex = noteExtras{}
	a.describePictures(ctx, "fake", folder, "", files, &ex, nil, stopAt(cancel))
	_, note = describeAttachmentsWith(folder, files, 24000, ex)
	if asked, _ := e.counts(); asked != 1 || strings.Contains(ex.NotDescribed, "ran out") ||
		!strings.Contains(note, "The pictures without one come with only their facts (they weren't looked at).") {
		t.Fatalf("stopped as the pictures were looked at: asked %d, why %q, the note:\n%s", asked, ex.NotDescribed, note)
	}
}

// check_page in a chat that sees promises a screenshot with its result: when there's none to show
// (it couldn't be kept, say), the result says so instead of saying nothing about it.
func TestCheckPageSaysWhyItShowsNoScreenshot(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	folder, _ := toolFolder(t)
	a, _ := engineApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	// Where screenshots are kept is a file, so none can be kept.
	if err := os.WriteFile(filepath.Join(a.dataDir, "page-checks"), []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(folder, "page.html"), []byte(`<!doctype html><title>Hi</title><body style="background:#246;color:#fff"><h1>Hello</h1></body>`), 0o644)
	for name, ts := range map[string]*toolSet{
		"seeing": {app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024},
		"blind":  {app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, blind: "its server is running without its vision projector", pictures: a.picturesOf(sess.ID)},
	} {
		res, shown, bad := toolCall(t, ts, "check_page", `{"path": "page.html", "wait_seconds": 0.1}`)
		if bad || !strings.Contains(res, "The screenshot couldn't be shown to you: Chimera couldn't keep it.") || ts.lastPic != nil ||
			strings.Contains(res, "Above is a screenshot") || !strings.HasPrefix(shown, "Checked `page.html`") {
			t.Errorf("%s: %q (%s)", name, res, shown)
		}
	}
	// A chat that doesn't see is told nothing new.
	plain := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion}
	if res, _, _ := toolCall(t, plain, "check_page", `{"path": "page.html", "wait_seconds": 0.1}`); strings.Contains(res, "screenshot") {
		t.Errorf("not seeing: %q", res)
	}
}

// The cap is on the pictures shown with a message: one that can't be read leaves its place to the
// next, so a message of eight with one broken shows six, and the notes say why the rest weren't.
func TestAPictureThatCantBeReadLeavesItsPlaceToTheNext(t *testing.T) {
	a, _, _, _, up := seeingApp(t, nil)
	var eight []chatAttachment
	for i, n := range []string{"apple", "boat", "cat", "door", "egg", "fox", "goat", "hat"} {
		data := pngOf(t, flat(64+i, 64, color.NRGBA{uint8(30 * i), 90, 160, 255}))
		if n == "cat" {
			data = data[:45] // its header reads; its pixels don't
		}
		eight = append(eight, up(n+".png", data))
	}
	gen, err := a.gens.Start(chatReq{Message: "and these?", Model: "engine:fake", Thinking: "off", Attachments: eight})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	m, r := sess.Messages[0], sess.Messages[1]
	n := map[string]int{}
	for _, f := range m.Attached {
		n[f.Path] = f.Seen.N
	}
	if shownCount(m.Attached) != 6 || n["goat.png"] != 6 || n["hat.png"] != 0 || n["cat.png"] != 0 || n["door.png"] != 3 {
		t.Fatalf("shown: %v", n)
	}
	if r.Content != "Hello there. I see 6 pictures." || r.Note != "Only 6 of the 8 pictures were shown to Fake Flash (a message shows up to 6; 1 that can't be read here); the rest went with their facts." {
		t.Fatalf("the reply: %q, %q", r.Content, r.Note)
	}
	if !strings.Contains(m.FilesNote, "Pictures 1 to 6 were shown to Fake Flash with this message, before its words, in that order: copies at most 1,024 px across. The other pictures come with only their facts (a message shows up to 6; 1 that can't be read here).") {
		t.Fatalf("the note:\n%s", m.FilesNote)
	}
}

// A reply counts a chat's pictures as it sends them: when a copy kept with the chat is gone, the
// message goes with the line in its pictures' place, and the room line and the reply's budget
// count that line, not the pictures; a look's picture whose copy is gone the same.
func TestARepliesRoomCountsPicturesAsTheyreSent(t *testing.T) {
	onOlderSet(t, toolSetSite)
	folder, _ := toolFolder(t)
	os.WriteFile(filepath.Join(folder, "big.png"), pngOf(t, flat(1024, 1024, color.NRGBA{90, 160, 30, 255})), 0o644)
	a, logPath, _, _, up := seeingApp(t, func(s *EngineSpec) { s.Context = 19968 }) // set 12's seventeen tools and the chat, and 8,192 for a reply
	no := false
	var six []chatAttachment
	for i, n := range []string{"a", "b", "c", "d", "e", "f"} {
		six = append(six, up(n+".png", pngOf(t, flat(1024, 1024, color.NRGBA{uint8(40 * i), 90, 160, 255}))))
	}
	gen, err := a.gens.Start(chatReq{Message: "six", Model: "engine:fake", Thinking: "off", Folder: folder, Turntables: &no, WebGLB: &no, Attachments: six})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sid := gen.sessionID
	took := regexp.MustCompile(`takes about ([\d,]+) of your`)
	next := func(msg string) (int, float64) { // what the room line says the chat takes, and the reply's budget
		t.Helper()
		g, _ := a.gens.Start(chatReq{SessionID: sid, Message: msg, Model: "engine:fake", Thinking: "off"})
		waitSaved(t, a, g)
		req := lastRequest(t, logPath)
		c := ""
		for _, m := range req["messages"].([]any) { // the newest message of yours (a tool's may come after it)
			if role, text := msgText(m); role == "user" {
				c = text
			}
		}
		m := took.FindStringSubmatch(c)
		if m == nil {
			t.Fatalf("no room line in %q", c)
		}
		n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		return n, req["max_tokens"].(float64)
	}
	before, budget := next("next")
	if budget >= 8192 {
		t.Fatalf("six pictures in a 19K window should leave less than its 8,192 for a reply: %v", budget)
	}
	sess, _ := a.sessions.Get(sid)
	os.Remove(filepath.Join(a.dataDir, "sessions", "files", sid, sess.Messages[0].Attached[0].Seen.Sum))
	after, budget := next("and now?")
	if _, first := msgText(lastRequest(t, logPath)["messages"].([]any)[1]); !strings.HasPrefix(first, picturesGoneLine) {
		t.Fatalf("the message whose copy is gone went as %.80q", first)
	}
	// Six pictures of 1,026 tokens went as a line of 23 (and the chat grew by a turn).
	if before-after < 5500 || budget != 8192 {
		t.Fatalf("with its copy gone: the room line says %d (it said %d), and the reply may use %v", after, before, budget)
	}
	// A look's picture whose copy is gone.
	next("use look_at big.png")
	sess, _ = a.sessions.Get(sid)
	look := sess.Messages[len(sess.Messages)-1].Rounds[0].Calls[0]
	if look.Picture == nil || look.Picture.Tokens != 1026 {
		t.Fatalf("the look: %+v", look)
	}
	withLook, _ := next("thanks")
	os.Remove(filepath.Join(a.dataDir, "sessions", "files", sid, look.Picture.Sum))
	withoutLook, _ := next("and now?")
	if withLook-withoutLook < 500 {
		t.Fatalf("with the look's copy gone the room line says %d (it said %d)", withoutLook, withLook)
	}
}

// More pictures than a message shows, and a Stop as they're readied: the cap isn't given as why the
// others weren't shown (the Stop is why, for most of them, and isn't told the model), so the note
// says only that they weren't, or, with none shown, that the pictures come with their facts.
// Without a Stop, the cap is still why.
func TestAStopBeforeTheCapGivesNoReason(t *testing.T) {
	a, _, _, _, _ := seeingApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	pictures := func(name string, n int) []AttachedFile {
		var files []AttachedFile
		for i := 0; i < n; i++ {
			data := pngOf(t, flat(60+i, 40, color.NRGBA{uint8(20 * i), 120, uint8(len(name) * 9), 255}))
			p := fmt.Sprintf("%s-%c.png", name, 'a'+i)
			os.WriteFile(filepath.Join(folder, p), data, 0o644)
			files = append(files, AttachedFile{Path: p, Bytes: int64(len(data)), Kind: "picture"})
		}
		return files
	}
	for _, n := range []int{7, 9} {
		files := pictures(fmt.Sprint("stopped", n), n)
		ctx, cancel := context.WithCancel(context.Background())
		var ex noteExtras
		a.showPictures(ctx, sess.ID, "fake", folder, files, &ex, func(s string, _ float64) {
			if strings.Contains(s, ": 2 of 6") {
				cancel() // Stop, as the second is readied
			}
		})
		cancel()
		_, note := describeAttachmentsWith(folder, files, 24000, ex)
		if shownCount(files) != 2 || ex.NotShown != "" || !strings.Contains(note, "\nPictures 1 to 2 were shown to Fake Flash with this message, before its words, in that order: copies at most 1,024 px across. The other pictures come with only their facts (they weren't shown).") {
			t.Fatalf("%d pictures, stopped as the second was readied: %d shown, why %q, the note:\n%s", n, shownCount(files), ex.NotShown, note)
		}
	}
	// Stopped before any was readied.
	files := pictures("none", 9)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ex noteExtras
	if notes := a.showPictures(ctx, sess.ID, "fake", folder, files, &ex, func(string, float64) {}); notes != nil {
		t.Fatalf("a note for the person: %q", notes)
	}
	if _, note := describeAttachmentsWith(folder, files, 24000, ex); shownCount(files) != 0 || ex.NotShown != "" || !strings.HasSuffix(note, "\nOnly these facts about the pictures come with this message, not what they show.") {
		t.Fatalf("stopped before any was readied: why %q, the note:\n%s", ex.NotShown, note)
	}
	// No Stop: the cap.
	files = pictures("eight", 8)
	ex = noteExtras{}
	a.showPictures(context.Background(), sess.ID, "fake", folder, files, &ex, func(string, float64) {})
	if shownCount(files) != 6 || ex.NotShown != "a message shows up to 6" {
		t.Fatalf("eight pictures: %d shown, why %q", shownCount(files), ex.NotShown)
	}
}

// A picture whose copy kept with the chat is gone goes as the line in its place until it's kept
// again: look_at of that very picture keeps it again, and the look's picture goes as a picture in
// that same reply.
func TestALookKeepsAGoneCopyAgainAndShowsIt(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _, _, up := seeingApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	sum := sess.Messages[0].Attached[0].Seen.Sum
	kept := filepath.Join(a.dataDir, "sessions", "files", sess.ID, sum)
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use look_at red.png", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	msgs := lastRequest(t, logPath)["messages"].([]any)
	if _, c := msgText(msgs[1]); !strings.HasPrefix(c, picturesGoneLine) {
		t.Fatalf("the message whose copy was gone went as %.80q", c)
	}
	tool := msgs[len(msgs)-1].(map[string]any)
	parts, _ := tool["content"].([]any)
	if tool["role"] != "tool" || len(parts) != 2 || parts[0].(map[string]any)["type"] != "image_url" || parts[1].(map[string]any)["type"] != "text" {
		t.Fatalf("the look went back as %.120v", tool["content"])
	}
	sess, _ = a.sessions.Get(sess.ID)
	c := sess.Messages[3].Rounds[0].Calls[0]
	if c.Picture == nil || c.Picture.Sum != sum || !fileExists(kept) || !strings.HasSuffix(sess.Messages[3].Content, "[+1 picture]") {
		t.Fatalf("the look kept %+v (its copy there: %v), the answer %q", c.Picture, fileExists(kept), sess.Messages[3].Content)
	}
}

// A copy kept with a chat that changed on disk without changing its size is written again when the
// same picture is kept again, so it reads back as the copy it is.
func TestKeepingAPictureAgainMendsItsCopy(t *testing.T) {
	a, _ := engineApp(t, nil)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	jpg := jpegBytes(t, flat(64, 32, color.NRGBA{200, 0, 0, 255}))
	sum, err := a.sessions.KeepCopy(sess.ID, jpg)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(a.dataDir, "sessions", "files", sess.ID, sum)
	data, _ := os.ReadFile(p)
	data[len(data)/2] ^= 0xFF // one byte changed, the same size
	os.WriteFile(p, data, 0o600)
	if _, err := a.sessions.Copy(sess.ID, sum); err == nil {
		t.Fatal("a copy that changed was read")
	}
	if again, err := a.sessions.KeepCopy(sess.ID, jpg); err != nil || again != sum {
		t.Fatalf("kept again as %q: %v", again, err)
	}
	if got, err := a.sessions.Copy(sess.ID, sum); err != nil || !bytes.Equal(got, jpg) {
		t.Fatalf("kept again, it reads back as %v", err)
	}
}

// A chat that sees keeps its sight when it starts again from its first message (Write again of its
// first reply, or that message changed) at a moment its engine can't see: that reply gets the line
// in its pictures' place and says why, and once the engine can see again its pictures go again,
// the same bytes.
func TestAChatThatSeesKeepsItsSightWhenItStartsAgain(t *testing.T) {
	a, logPath, proj, _, up := seeingApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sid := gen.sessionID
	images := func() string { // the first message's pictures, as the last request sent them
		var out []string
		parts, _ := lastRequest(t, logPath)["messages"].([]any)[1].(map[string]any)["content"].([]any)
		for _, p := range parts {
			if pm := p.(map[string]any); pm["type"] == "image_url" {
				out = append(out, pm["image_url"].(map[string]any)["url"].(string))
			}
		}
		return strings.Join(out, "|")
	}
	first := images()
	if first == "" {
		t.Fatal("its picture wasn't shown")
	}
	a.engines.Stop("fake")
	if err := os.Rename(proj, proj+".away"); err != nil {
		t.Fatal(err)
	}
	blind := "Fake Flash couldn't see this chat's pictures in this reply: its vision projector isn't at " + proj + " (is the drive plugged in?). A line saying so went in their place."
	zero := 0
	for _, req := range []chatReq{{SessionID: sid, Regenerate: true, Model: "engine:fake", Thinking: "off"},
		{SessionID: sid, Message: "look again", Model: "engine:fake", Thinking: "off", EditAt: &zero}} {
		g, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		sess, _ := a.sessions.Get(sid)
		_, c := msgText(lastRequest(t, logPath)["messages"].([]any)[1])
		if !sess.Start.Sees || sess.Messages[1].Note != blind || !strings.HasPrefix(c, picturesGoneLine+"\n\nlook") {
			t.Fatalf("started again (written again %v) while it couldn't see: sees %v, the note %q, sent %.60q", req.Regenerate, sess.Start.Sees, sess.Messages[1].Note, c)
		}
	}
	// The projector back: its pictures go again, the same bytes.
	os.Rename(proj+".away", proj)
	g, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g)
	sess, _ := a.sessions.Get(sid)
	if images() != first || lastRequest(t, logPath)["_mmproj"] != proj || sess.Messages[3].Note != "" {
		t.Fatalf("seeing again: the picture the same %v, the projector %v, the note %q", images() == first, lastRequest(t, logPath)["_mmproj"], sess.Messages[3].Note)
	}
}

// A reply's notes are added to, not put in place of each other: what a /name left out, what its
// pictures got, why the engine couldn't see them, and that its tool calls filled its room.
func TestARepliesNotesAllStay(t *testing.T) {
	onOlderSet(t, toolSetSite)                                                                      // from set 13 on one call can't fill the room by itself
	a, _, proj, _, up := seeingApp(t, func(s *EngineSpec) { s.Context, s.MaxTokens = 13220, 4096 }) // room for its note, whose list of skills grows, and one read
	a.skills.installBuiltins()
	var eight []chatAttachment
	for i, n := range []string{"apple", "boat", "cat", "door", "egg", "fox", "goat", "hat"} {
		eight = append(eight, up(n+".png", pngOf(t, flat(64+i, 64, color.NRGBA{uint8(30 * i), 90, 160, 255}))))
	}
	gen, err := a.gens.Start(chatReq{Message: "/signal /acid a page of these", Model: "engine:fake", Thinking: "off", Attachments: eight})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[1]; r.Note != "/acid left out: a message takes one style and two skills. Only 6 of the 8 pictures were shown to Fake Flash (a message shows up to 6); the rest went with their facts." {
		t.Fatalf("the /name's note and the pictures': %q", r.Note)
	}
	// Its pictures can't go to the engine now, and its tool calls fill the room the reply has.
	folder, _ := toolFolder(t)
	g2, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	a.engines.Stop("fake")
	if err := os.Rename(proj, proj+".away"); err != nil {
		t.Fatal(err)
	}
	g3, _ := a.gens.Start(chatReq{SessionID: g2.sessionID, Message: "use read_all src/big.js", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g3)
	sess, _ = a.sessions.Get(g2.sessionID)
	if r := sess.Messages[3]; !r.Cut || r.Note != "Fake Flash couldn't see this chat's pictures in this reply: its vision projector isn't at "+proj+" (is the drive plugged in?). A line saying so went in their place. "+
		"Fake Flash ran out of room before it answered: its tool calls filled the room this reply had. Give it a bigger window (Session → Context), or ask it to go on." {
		t.Fatalf("the pictures' note and the room's: cut %v, %q", r.Cut, r.Note)
	}

	// A chat that doesn't see, its picture not described for want of room beside its running
	// engine: the message's files are as they were, and the /name's note and the picture's both stay.
	b, _, _, _, upB := seeingApp(t, func(s *EngineSpec) { s.Vision = "" })
	b.skills.installBuiltins()
	if f := runHi(t, b); f.Type != "done" || !b.engines.Running("fake") {
		t.Fatalf("the engine's start: %+v", f)
	}
	defer func(f, g func() (int64, bool)) { freeBesideEngineNow, freeMemoryNow = f, g }(freeBesideEngineNow, freeMemoryNow)
	freeBesideEngineNow = func() (int64, bool) { return 3 << 30, true }
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	g4, err := b.gens.Start(chatReq{Message: "/signal /acid a page of this", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{upB("w.png", pngOf(t, flat(8, 8, color.NRGBA{255, 255, 255, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, b, g4)
	sess, _ = b.sessions.Get(g4.sessionID)
	if r := sess.Messages[1]; !strings.HasPrefix(r.Note, "/acid left out: a message takes one style and two skills. Pictures not described: Fake Flash was running and there wasn't room for ") {
		t.Fatalf("the /name's note and the picture's: %q", r.Note)
	}
}
