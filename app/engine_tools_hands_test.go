package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// handsTools is a tool set of set 15 in a chat of its own, on the stand-in Wikipedia and web.
func handsTools(t *testing.T) (*toolSet, *pictureWorld) {
	t.Helper()
	w := newPictureWorld(t)
	resetWikiPace()
	a, _ := pictureApp(t, w.ollama.URL)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	return &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetHands, sees: true, pictures: a.picturesOf(sess.ID), asked: "Make me a page about things to see."}, w
}

// find_pictures finds pictures of the things it's given and saves them in the chat's folder, asking nobody.
func TestFindPicturesSavesThemInTheFolder(t *testing.T) {
	ts, w := handsTools(t)
	os.MkdirAll(filepath.Join(ts.folder, "pictures"), 0o755)
	os.WriteFile(filepath.Join(ts.folder, "pictures/harbor-tower.jpg"), []byte("somebody's own"), 0o644)
	res, shown, bad := toolCall(t, ts, "find_pictures", `{"pictures": [{"of": "The Long Orbit (2026 film)", "save_as": "covers/orbit.png"}, "Harbor Tower", {"of": "Quiet Unfindable Thing"}, {"of": "Brass Kettle Lamp", "large": true}, {"of": "a red fox"}]}`)
	if bad || shown != "Found 4 of 5 pictures on the web" || strings.Contains(res, "the same picture") {
		t.Fatalf("%q %v:\n%s", shown, bad, res)
	}
	for file, size := range map[string][2]int{"covers/orbit.jpg": {300, 450}, "pictures/harbor-tower-2.jpg": {600, 800}, "pictures/brass-kettle-lamp.jpg": {400, 300}, "pictures/a-red-fox.jpg": {960, 640}} {
		b, err := os.ReadFile(filepath.Join(ts.folder, file))
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		if c, kind, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || kind != "jpeg" || c.Width != size[0] || c.Height != size[1] {
			t.Errorf("%s: a %s of %d × %d, %v", file, kind, c.Width, c.Height, err)
		}
		if ts.lastSaved[file] != bytesSum(b) || ts.wrote[file] != bytesSum(b) {
			t.Errorf("%s isn't kept as what the model left there", file)
		}
		if !strings.Contains(res, fmt.Sprintf("`%s`: ", file)) || !strings.Contains(res, fmt.Sprintf("%d × %d, from ", size[0], size[1])) {
			t.Errorf("the answer lacks %s:\n%s", file, res)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(ts.folder, "pictures/harbor-tower.jpg")); string(b) != "somebody's own" {
		t.Error("somebody's own file was written over")
	}
	for _, want := range []string{"from Wikipedia (\"The Long Orbit (2026 film)\"", "Not found, so don't use a file for these (another name for the thing may find one):\n- Quiet Unfindable Thing: ", "on one sheet, each under its number", "say in what you make where they're from"} {
		if !strings.Contains(res, want) {
			t.Errorf("the answer lacks %q:\n%s", want, res)
		}
	}
	if ts.lastPic == nil || !ts.webSeen || !readTheWeb([]SessionMessage{{Role: "assistant", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "find_pictures"}}}}}}) {
		t.Errorf("the sheet %v, the web seen %v", ts.lastPic, ts.webSeen)
	}
	// The same thing again goes over the model's own, not beside it.
	res, _, bad = toolCall(t, ts, "find_pictures", `{"pictures": ["The Long Orbit (2026 film)"], "x": 1}`)
	if bad || !strings.Contains(res, "`pictures/the-long-orbit-2026-film.jpg`") || !strings.Contains(res, ". It's the same picture as `covers/orbit.jpg`\n") || strings.Count(res, "Where two files are the same picture") != 1 {
		t.Errorf("%s", res)
	}
	os.Remove(filepath.Join(ts.folder, "covers/orbit.jpg"))
	if res, _, _ = toolCall(t, ts, "find_pictures", `{"pictures": "The Long Orbit (2026 film)"}`); !strings.Contains(res, "`pictures/the-long-orbit-2026-film.jpg`") || strings.Contains(res, "the same picture") {
		t.Errorf("again: %s", res)
	}
	w.mu.Lock()
	searched, asked := len(w.searched), len(w.wikiAsked)
	w.mu.Unlock()
	if res, _, bad = toolCall(t, ts, "find_pictures", `{"pictures": [{"of": "Nightfall (2016 film) poster"}, {"of": "cover art for Lantern (2023 film)"}]}`); bad {
		t.Errorf("under their covers' names: %s", res)
	}
	w.mu.Lock()
	if len(w.searched) != searched || len(w.wikiAsked) > asked+2 {
		t.Errorf("a cover asked for by name took %d requests of Wikipedia and %d searches", len(w.wikiAsked)-asked, len(w.searched)-searched)
	}
	w.mu.Unlock()
	ts.sees = false
	if res, _, _ = toolCall(t, ts, "find_pictures", `{"pictures": [{"of": "The Long Orbit (2026 film)"}]}`); strings.Contains(res, "sheet") {
		t.Errorf("a model that doesn't see is told of a sheet: %s", res)
	}
	w.mu.Lock()
	before := len(w.wikiRead) + len(w.searched)
	w.mu.Unlock()
	for args, want := range map[string]string{
		`{"pictures": [{"of": "Harbor Tower", "save_as": "../out.jpg"}]}`:    "can't leave the chat's folder",
		`{"pictures": [{"of": "Harbor Tower", "save_as": ".hidden/a.jpg"}]}`: "won't do",
		`{"pictures": []}`:    "say what the pictures are to show",
		`{}`:                  "say what the pictures are to show",
		`{"pictures": [{}]}`:  "say what the pictures are to show",
		`{"pictures": "[1]"}`: "couldn't be read",
	} {
		if res, _, bad := toolCall(t, ts, "find_pictures", args); !bad || !strings.Contains(res, want) || !strings.HasPrefix(res, "Nothing was looked for") {
			t.Errorf("%s: %s", args, res)
		}
	}
	ts.offline = true
	if res, _, bad := toolCall(t, ts, "find_pictures", `{"pictures": ["Harbor Tower"]}`); !bad || !strings.Contains(res, offlineWeb) {
		t.Errorf("offline: %s", res)
	}
	ts.offline = false
	ts.app.cfg.WebOff = true
	if res, _, bad := toolCall(t, ts, "find_pictures", `{"pictures": ["Harbor Tower"]}`); !bad || !strings.Contains(res, errWebOff.Error()) {
		t.Errorf("the web off: %s", res)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := len(w.wikiRead) + len(w.searched); n != before {
		t.Errorf("%d requests went out for what was refused", n-before)
	}
}

// A chat with no folder gets one, and a job's list of more than it takes is cut with a word.
func TestFindPicturesMakesAFolderAndTakesSoMany(t *testing.T) {
	ts, _ := handsTools(t)
	was := lookForPictures
	defer func() { lookForPictures = was }()
	var asked []pictureAsk
	lookForPictures = func(ctx context.Context, a *App, chat, message string, asks []pictureAsk, searched *int, tell func(int)) []ReplyPicture {
		asked = asks
		out := make([]ReplyPicture, len(asks))
		for i := range asks {
			sum, err := a.sessions.KeepCopy(chat, testPicture(t, "jpeg", 30, 40))
			if err != nil {
				t.Fatal(err)
			}
			out[i] = ReplyPicture{State: "shown", Sum: sum, W: 30, H: 40, Page: "https://pics.example.org/" + slugOf(asks[i].Of), Title: "A page"}
			tell(i + 1)
		}
		return out
	}
	folder := filepath.Join(t.TempDir(), "made")
	ts.folder, ts.makeFolder = "", func() (string, error) { return folder, os.MkdirAll(folder, 0o755) }
	var list []map[string]any
	for i := range 55 {
		list = append(list, map[string]any{"of": fmt.Sprintf("Thing %d", i%53+1), "large": true})
	}
	args, _ := json.Marshal(map[string]any{"pictures": list})
	res, shown, bad := ts.run(context.Background(), "find_pictures", args)
	if bad || shown != "Found 50 of 50 pictures on the web" || !strings.Contains(res, "Only the first 50 were looked for") || !strings.Contains(res, "from pics.example.org (\"A page\", https://pics.example.org/thing-7)") {
		t.Errorf("%q %v: %s", shown, bad, res[max(0, len(res)-600):])
	}
	if made, _ := os.ReadDir(filepath.Join(folder, "pictures")); len(made) != 50 {
		t.Errorf("%d files", len(made))
	}
	large := 0
	for _, k := range asked {
		if k.Large {
			large++
		}
	}
	if large != findPicturesLarge {
		t.Errorf("%d large ones", large)
	}
	// One whose page has another name comes with a word on it, unless a model that sees has looked.
	lookForPictures = func(ctx context.Context, a *App, chat, message string, asks []pictureAsk, searched *int, tell func(int)) []ReplyPicture {
		wide := 30
		at := func(title string, checked bool) ReplyPicture {
			wide++ // each a picture of its own
			sum, _ := a.sessions.KeepCopy(chat, testPicture(t, "jpeg", wide, 41))
			return ReplyPicture{State: "shown", Sum: sum, W: 30, H: 40, From: "wikipedia", Page: "https://w.example.org/x", Title: title, Checked: checked}
		}
		return []ReplyPicture{at("Night Patrol: Harbor", false), at("Night Patrol: Harbor", true), at("Night Patrol (video game)", false), at("Night Patrol 4", false)}
	}
	res, _, _ = toolCall(t, ts, "find_pictures", `{"pictures": ["Night Patrol: Collected Expansions", "Night Patrol: Every Expansion", "Night Patrol (2003) box art", "Night Patrol 4 2026 box art"]}`)
	if lines := strings.Split(res, "\n"); len(lines) < 4 || !strings.HasSuffix(lines[1], "from Wikipedia (\"Night Patrol: Harbor\", https://w.example.org/x). Its page has another name, so it may show something else") || strings.Count(res, "it may show something else") != 1 {
		t.Errorf("a picture of something named otherwise: %s", res)
	}
	ts.folder, ts.makeFolder = "", func() (string, error) { return "", errors.New("no room") }
	if res, _, bad := toolCall(t, ts, "find_pictures", `{"pictures": ["x"]}`); !bad || !strings.Contains(res, "couldn't make one (no room)") {
		t.Errorf("no folder to be had: %s", res)
	}
}

// A reply that has made all its searches is told what it can still do, as far as it has the tools for it.
func TestWhatIsLeftOnceTheSearchesAreMade(t *testing.T) {
	ts, _ := handsTools(t)
	ts.webSearches = webSearchesMax
	for _, c := range []struct {
		say  string
		do   func()
		want string
	}{
		{"alone", func() {}, "the most one reply can. look_up still gives how Wikipedia's articles on many things begin, and read_url reads the links you have."},
		{"with other computers", func() { ts.jobs = &engineJobs{} }, "read_url reads the links you have. A job with web (start_jobs) makes searches of its own."},
		{"an older chat", func() { ts.set = toolSetPart }, "the most one reply can. Answer with what you have."},
	} {
		c.do()
		if res, _, bad := toolCall(t, ts, "web_search", `{"query": "more"}`); !bad || !strings.HasSuffix(res, c.want) {
			t.Errorf("%s: %s", c.say, res)
		}
	}
}

// While DuckDuckGo has searches paused, a model's go to Wikipedia's own search, and it's told so.
func TestSearchesGoToWikipediaWhileTheyArePaused(t *testing.T) {
	ts, w := handsTools(t)
	ddgPause.Lock()
	ddgPause.until = time.Now().Add(4 * time.Minute)
	ddgPause.Unlock()
	res, shown, bad := toolCall(t, ts, "web_search", `{"query": "red foxes"}`)
	if bad || shown != `Searched Wikipedia for "red foxes": 2 results` || !strings.Contains(res, "from Wikipedia's own search (DuckDuckGo has asked this computer to slow down its searches, and Chimera has paused them for about 4 more minutes") ||
		!strings.Contains(res, "[1] Red fox\n"+wikiPageURL("Red fox")+"\n") || !strings.Contains(res, "The red fox & its kin") || !strings.Contains(res, "[2] Fox\n") || !strings.Contains(res, webLeftOut) || strings.Contains(res, "foxes are cats") {
		t.Errorf("%q %v: %s", shown, bad, res)
	}
	if !ts.webLinks[webKeyOf(wikiPageURL("Red fox"))] || !ts.webSeen {
		t.Error("its results can't be read")
	}
	if res, _, bad = toolCall(t, ts, "web_search", `{"query": "nobody knows"}`); !bad || !strings.HasPrefix(res, "Not searched: DuckDuckGo has asked this computer to slow down") {
		t.Errorf("nothing there either: %s", res)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.searched) != 0 {
		t.Errorf("DuckDuckGo was asked all the same: %q", w.searched)
	}
}

// A picture's file that Wikimedia turns away for a moment is asked for again after the pause it names, one at a time.
func TestAPicturesFileIsAskedForAgain(t *testing.T) {
	oldHost, oldWait, oldOK := wikiFilesHost, wikiFileWait, webLoopbackOK
	defer func() {
		wikiFilesHost, wikiFileWait, webLoopbackOK, wikiFilesFrom = oldHost, oldWait, oldOK, time.Time{}
	}()
	for in, want := range map[string]time.Duration{"": 2 * time.Second, "7": 7 * time.Second, "900": 20 * time.Second, "x": 2 * time.Second} {
		if got := wikiFileWait(in); got != want {
			t.Errorf("Retry-After %q: %v, want %v", in, got, want)
		}
	}
	if !wikiFilesHost("upload.wikimedia.org") || wikiFilesHost("upload.wikimedia.org.example.com") || wikiFilesHost("thumb.wikimedia.org") {
		t.Error("whose files they are")
	}
	var mu sync.Mutex
	asked, now, most, early := map[string]int{}, 0, 0, 0
	var pause time.Time // no file is asked for before this
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		n := asked[r.URL.Path]
		now++
		most = max(most, now)
		if time.Now().Before(pause) {
			early++
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
		if r.URL.Path == "/never.jpg" || r.URL.Path != "/ok.jpg" && n == 1 {
			mu.Lock()
			pause = time.Now().Add(80 * time.Millisecond)
			mu.Unlock()
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(testPicture(t, "jpeg", 300, 400))
	}))
	defer site.Close()
	webLoopbackOK = true
	wikiFilesHost = func(string) bool { return true }
	var waited []string
	wikiFileWait = func(s string) time.Duration {
		mu.Lock()
		waited = append(waited, s)
		mu.Unlock()
		return 100 * time.Millisecond
	}
	var wg sync.WaitGroup
	for _, p := range []string{"/ok.jpg", "/a.jpg", "/b.jpg", "/c.jpg", "/d.jpg"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c, err := readPicture(context.Background(), site.URL+p, ""); err != nil || c.w != 300 {
				t.Errorf("%s: %d across, %v", p, c.w, err)
			}
		}()
	}
	wg.Wait()
	if most > 1 || early > 0 || len(waited) != 4 || waited[0] != "3" {
		t.Errorf("%d at once, %d in a pause, waited %q", most, early, waited)
	}
	if _, err := readPicture(context.Background(), site.URL+"/never.jpg", ""); err == nil || !strings.Contains(err.Error(), "answered 429") || asked["/never.jpg"] != wikiFileTries {
		t.Errorf("never: %v after %d", err, asked["/never.jpg"])
	}
}

// All the pictures of a reply take so many searches of the web and no more, over all its calls.
// While Wikimedia's file server turns a file away, that one and the next ones come from the server for thumbnails, at once.
func TestARefusedPictureComesFromTheThumbnails(t *testing.T) {
	for in, want := range map[string]string{
		"https://upload.wikimedia.org/wikipedia/en/0/06/A_cover.jpg?utm_source=x 267":           "https://thumb.wikimedia.org/wikipedia/en/thumb/0/06/A_cover.jpg/330px-A_cover.jpg",
		"https://upload.wikimedia.org/wikipedia/en/0/06/A_cover.jpg 250":                        "https://thumb.wikimedia.org/wikipedia/en/thumb/0/06/A_cover.jpg/250px-A_cover.jpg",
		"https://upload.wikimedia.org/wikipedia/commons/8/85/Tour%C3%A9.PNG 1200":               "https://thumb.wikimedia.org/wikipedia/commons/thumb/8/85/Tour%C3%A9.PNG/960px-Tour%C3%A9.PNG",
		"https://upload.wikimedia.org/wikipedia/commons/8/85/Fox.jpg 0":                         "https://thumb.wikimedia.org/wikipedia/commons/thumb/8/85/Fox.jpg/500px-Fox.jpg",
		"https://upload.wikimedia.org/wikipedia/commons/thumb/8/85/Fox.jpg/960px-Fox.jpg?x=y 0": "https://thumb.wikimedia.org/wikipedia/commons/thumb/8/85/Fox.jpg/960px-Fox.jpg",
		"https://thumb.wikimedia.org/wikipedia/commons/thumb/8/85/Fox.jpg/960px-Fox.jpg 0":      "",
		"https://upload.wikimedia.org/wikipedia/commons/8/85/Map.svg 300":                       "", "https://upload.wikimedia.org/Fox.jpg 300": "", "https://example.org/wikipedia/en/0/06/A.jpg 300": "", "nonsense 1": "",
	} {
		var link string
		var width int
		fmt.Sscan(in, &link, &width)
		if got := wikiThumbOf(link, width); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}

	oldHost, oldWait, oldOK, oldFrom := wikiFilesHost, wikiFileWait, webLoopbackOK, wikiFilesFrom
	defer func() { wikiFilesHost, wikiFileWait, webLoopbackOK, wikiFilesFrom = oldHost, oldWait, oldOK, oldFrom }()
	webLoopbackOK, wikiFilesFrom = true, time.Time{}
	wikiFileWait = func(string) time.Duration { return 300 * time.Millisecond }
	var files, thumbs []string
	pic := func(w http.ResponseWriter, wide int) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(testPicture(t, "jpeg", wide, 200))
	}
	fileServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files = append(files, r.URL.Path); len(files) == 1 {
			w.WriteHeader(429)
			return
		}
		pic(w, 300)
	}))
	defer fileServer.Close()
	thumbServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if thumbs = append(thumbs, r.URL.Path); r.URL.Path == "/none.jpg" {
			w.WriteHeader(404)
			return
		}
		pic(w, 330)
	}))
	defer thumbServer.Close()
	host := strings.TrimPrefix(fileServer.URL, "http://")
	wikiFilesHost = func(string) bool { return true }
	get := func(p, alt string) int {
		c, err := readPicture(context.Background(), fileServer.URL+p, alt)
		if err != nil {
			t.Errorf("%s: %v", p, err)
		}
		return c.w
	}
	t0 := time.Now()
	if a, b := get("/a.jpg", thumbServer.URL+"/a.jpg"), get("/b.jpg", thumbServer.URL+"/b.jpg"); a != 330 || b != 330 || time.Since(t0) > 250*time.Millisecond || len(files) != 1 {
		t.Errorf("%d and %d across after %v, asked of %s: %q", a, b, time.Since(t0), host, files)
	}
	if c := get("/none.jpg", thumbServer.URL+"/none.jpg"); c != 300 || time.Since(t0) < 250*time.Millisecond { // it isn't there either: once the pause is over
		t.Errorf("%d across after %v", c, time.Since(t0))
	}
	if d := get("/d.jpg", thumbServer.URL+"/d.jpg"); d != 300 || !slices.Equal(thumbs, []string{"/a.jpg", "/b.jpg", "/none.jpg"}) {
		t.Errorf("after the pause: %d across, from the thumbnails: %q", d, thumbs)
	}
}

func TestAReplysPicturesTakeSoManySearches(t *testing.T) {
	ts, w := handsTools(t)
	ts.picSearches = findPicturesWeb - 1
	res, _, _ := toolCall(t, ts, "find_pictures", `{"pictures": ["Quiet Unfindable Thing", "Another Unfindable Thing", "A Third Unfindable Thing"]}`)
	w.mu.Lock()
	n := len(w.searched)
	w.mu.Unlock()
	if n != 1 || ts.picSearches != findPicturesWeb || !strings.Contains(res, "searches the web for at most 16 of") {
		t.Errorf("%d searches, %d counted: %s", n, ts.picSearches, res)
	}
	toolCall(t, ts, "find_pictures", `{"pictures": [{"of": "Brass Kettle Lamp", "large": true}]}`)
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.searched) != 1 {
		t.Errorf("a call after that searched: %q", w.searched)
	}
}

// A picture that was found and whose file its server won't hand over is said so, not what became of the searches after it.
// A server that doesn't say what a picture is isn't turned away for it: its bytes say so.
func TestAPictureWithoutItsKind(t *testing.T) {
	was := webLoopbackOK
	defer func() { webLoopbackOK = was }()
	webLoopbackOK = true
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := map[string]string{"/cover": "application/octet-stream", "/other": "binary/octet-stream", "/program": "application/octet-stream", "/page": "text/html", "/drawing": "image/svg+xml"}[r.URL.Path]
		w.Header()["Content-Type"] = nil
		if kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		switch r.URL.Path {
		case "/program":
			w.Write(bytes.Repeat([]byte{0x7f, 'E', 'L', 'F', 2}, 400))
		case "/words":
			w.Write([]byte("<html>Not found</html>"))
		default:
			w.Write(testPicture(t, "jpeg", 300, 400))
		}
	}))
	defer site.Close()
	for p, want := range map[string]string{"/cover": "", "/other": "", "/unsaid": "", "/program": "gave application/octet-stream, not a picture", "/words": "gave text/html", "/page": "gave text/html", "/drawing": "gave image/svg+xml"} {
		c, err := readPicture(context.Background(), site.URL+p, "")
		if want == "" && (err != nil || c.w != 300) || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %d across, %v", p, c.w, err)
		}
	}
}

func TestAPictureWhoseFileCantBeHad(t *testing.T) {
	ts, w := handsTools(t)
	w.kept = map[string]bool{"/upload/nightfall.jpg": true}
	res, _, _ := toolCall(t, ts, "find_pictures", `{"pictures": ["Nightfall (2016 film)", "Quiet Unfindable Thing"]}`)
	if !strings.Contains(res, "- Nightfall (2016 film): there's one at 127.0.0.1, but its file couldn't be had (127.0.0.1 answered 429)") || !strings.Contains(res, "- Quiet Unfindable Thing: no picture of it was found on Wikipedia, Wikimedia Commons or the web") {
		t.Errorf("%s", res)
	}
}

func TestAThingWithoutTheWordsForItsCover(t *testing.T) {
	for in, want := range map[string]string{
		"Call of Duty: Modern Warfare 3 box art": "Call of Duty: Modern Warfare 3", "Tetris (cover art)": "Tetris", "Dune (2021 film) poster": "Dune (2021 film)", "Doom – official key art": "Doom",
		"the poster for Dune (2021 film)": "Dune (2021 film)", "Box art of Tetris": "Tetris", "Abbey Road album cover": "Abbey Road album", "Night Patrol mobile game cover": "Night Patrol", "Night Patrol video game box art": "Night Patrol", "Tetris front cover image": "Tetris", "Night Patrol: Black Tide III (2015) box cover": "Night Patrol: Black Tide III (2015)", "the box cover of Tetris": "Tetris",
		"The Picture of Dorian Gray": "The Picture of Dorian Gray", "Pop art": "Pop art", "Eiffel Tower at night": "Eiffel Tower at night", "Poster": "Poster", "Undercover": "Undercover", "Discover": "Discover", "Cover": "Cover", "Street art in Berlin": "Street art in Berlin",
	} {
		if got := plainThing(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestAPicturesNameAsAFile(t *testing.T) {
	for in, want := range map[string]string{"Dune (2021 film)": "dune-2021-film", "  Amélie ": "amxlie", "...": "picture", "Call of Duty®: Black Ops II": "call-of-duty-black-ops-ii",
		strings.Repeat("long name ", 12): "long-name-long-name-long-name-long-name-long-name-long-name"} {
		if got := slugOf(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// look_up gives how Wikipedia's articles on many things begin, in a request or two for all of them.
func TestLookUpGivesHowArticlesBegin(t *testing.T) {
	ts, w := handsTools(t)
	res, shown, bad := toolCall(t, ts, "look_up", `{"names": ["The Long Orbit (2026 film)", "red fox", "Nightfall (film)", "Mercury", "Nobody Knows This Thing", "Nightfall (2016 film)", "Glass Pier box cover"]}`)
	if bad || shown != "Looked up 7 things in Wikipedia: 5 found" {
		t.Fatalf("%q %v:\n%s", shown, bad, res)
	}
	for _, want := range []string{
		"## The Long Orbit (2026 film)\n" + wikiPageURL("The Long Orbit (2026 film)") + "\nThe Long Orbit is a 2026 drama film by a made-up director.", "It is slow and long. …",
		"## red fox\n", "The red fox is the largest of the true foxes.", "It lives in the north.", webLeftOut,
		"## Nightfall (film) (its article: Nightfall (2016 film))\n", "Nightfall is a 2016 film.",
		"## Mercury\nNot found: several things share that name: say which", "## Nobody Knows This Thing\nNot found: Wikipedia has no article under that name.",
		"## Nightfall (2016 film)\nThe same article as Nightfall (film).",
	} {
		if !strings.Contains(res, want) {
			t.Errorf("lacks %q:\n%s", want, res)
		}
	}
	if strings.Contains(res, "fox oil") || strings.Contains(res, "The end.") {
		t.Errorf("it holds what it shouldn't:\n%s", res)
	}
	if !ts.webLinks[webKeyOf(wikiPageURL("Red fox"))] || ts.webLinks[webKeyOf(wikiPageURL("Mercury"))] || !ts.webSeen {
		t.Errorf("links it may read: %v", ts.webLinks)
	}
	titles, _, _ := w.asked()
	if len(titles) > 3 { // under their names, as such things are titled, and how they begin
		t.Errorf("%d requests: %q", len(titles), titles)
	}
	var many []string
	for i := range 60 {
		many = append(many, fmt.Sprintf("Thing %d", i))
	}
	args, _ := json.Marshal(map[string]any{"names": many})
	if res, _, _ := ts.run(context.Background(), "look_up", args); !strings.Contains(res, "Only the first 50 were looked up: ask for the other 10") {
		t.Errorf("sixty names: %s", res[max(0, len(res)-300):])
	}
	if res, shown, bad := toolCall(t, ts, "look_up", `{"names": "red fox"}`); bad || shown != `Looked up "red fox" in Wikipedia` || !strings.HasPrefix(res, "How Wikipedia's articles on it begin.") {
		t.Errorf("one name: %q %s", shown, res)
	}
	if res, _, bad := toolCall(t, ts, "look_up", `{}`); !bad || !strings.Contains(res, "say what to look up") {
		t.Errorf("none: %s", res)
	}
	ts.offline = true
	if res, _, bad := toolCall(t, ts, "look_up", `{"names": ["red fox"]}`); !bad || !strings.Contains(res, offlineWeb) {
		t.Errorf("offline: %s", res)
	}
	old := &toolSet{app: ts.app, engine: "Fake Flash", folder: ts.folder, set: toolSetPart}
	for _, name := range []string{"look_up", "find_pictures"} {
		if res, _, bad := toolCall(t, old, name, `{"names": ["red fox"], "pictures": ["red fox"]}`); !bad || !strings.Contains(res, name) || strings.Contains(res, "true foxes") {
			t.Errorf("a chat of set 14 has %s: %s", name, res)
		}
	}
}

// look_at takes several pages of a PDF at once from set 15 on.
func TestLookAtSeveralPagesOfAPDF(t *testing.T) {
	ts, _ := handsTools(t)
	pdfHelperIn(t, ts.app.dataDir)
	var pages [][]string
	for i := range 20 {
		pages = append(pages, []string{fmt.Sprintf("This is page %d", i+1)})
	}
	os.WriteFile(filepath.Join(ts.folder, "book.pdf"), linesPDF(pages...), 0o644)
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "3-8"}`)
	if bad || shown != "Looked at pages 3 to 8 of `book.pdf`" || !strings.Contains(res, "Above are pages 3 to 8 of `book.pdf` (it has 20 pages), side by side") || ts.lastPic == nil || pictureTokens(ts.lastPic.W, ts.lastPic.H, 0) > sheetTokens+2 {
		t.Errorf("%q %v %+v: %s", shown, bad, ts.lastPic, res)
	}
	if res, shown, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "5,10,17,30"}`); bad || shown != "Looked at pages 5, 10 and 17 of `book.pdf`" || !strings.Contains(res, "Above are pages 5, 10 and 17 of `book.pdf` (it has 20 pages)") {
		t.Errorf("some of them: %q %s", shown, res)
	}
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "1-9 and 11-20"}`); bad || !strings.Contains(res, "ask for page 18 and those after it next") {
		t.Errorf("too many of them: %s", res)
	}
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "all"}`); bad || !strings.Contains(res, "pages 1 to 16") || !strings.Contains(res, `pages "17-32" gives the next ones`) {
		t.Errorf("all: %s", res)
	}
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "18-30"}`); bad || !strings.Contains(res, "pages 18 to 20") {
		t.Errorf("past its end: %s", res)
	}
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "30-40"}`); !bad || !strings.Contains(res, "20 pages") {
		t.Errorf("no such pages: %s", res)
	}
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "7"}`); bad || !strings.Contains(res, "page 7 of `book.pdf`") {
		t.Errorf("one page: %s", res)
	}
	ts.sees, ts.blind = false, "it can't see now"
	if res, _, bad = toolCall(t, ts, "look_at", `{"path": "book.pdf", "pages": "3-8"}`); !bad || !strings.Contains(res, "it can't see now") {
		t.Errorf("a lead that can't see now: %s", res)
	}
	old := &toolSet{app: ts.app, engine: "Fake Flash", folder: ts.folder, set: toolSetPart, sees: true, pictures: ts.pictures}
	if res, _, bad = toolCall(t, old, "look_at", `{"path": "book.pdf", "pages": "3-8", "page": 2}`); bad || !strings.Contains(res, "page 2 of `book.pdf`") {
		t.Errorf("a chat of set 14: %s", res)
	}
}

// Set 15 is set 14 with six definitions reworded and two tools more. Chats begin with these very bytes from 1.3.4 on.
func TestToolSetFifteen(t *testing.T) {
	if toolSetVersion < toolSetHands || newChatSet < toolSetHands {
		t.Fatal("new chats get less than set 15")
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for which, k := range map[string]toolKit{"full": {}, "seeing": {sees: true}, "short": {short: true}} {
		was, is := k, k
		was.set, is.set = toolSetPart, toolSetHands
		a, b := lines(was.defs()), lines(is.defs())
		more := []string{"look_up", "find_pictures"}
		if which == "short" {
			more = append(more, "check_page")
		}
		if len(b) != len(a)+len(more) || !slices.Equal(is.list(), append(slices.Clone(was.list()), more...)) {
			t.Fatalf("%s: %d tools, and set 14 has %d", which, len(b), len(a))
		}
		changed := []string{"look_at", "download_file"}
		if which != "short" {
			changed = append(changed, "start_jobs", "ask_computer")
		}
		for i := range a {
			x, y := strings.TrimRight(a[i], ",]"), strings.TrimRight(b[i], ",]")
			if name := toolOfDef(a[i]); name != "" && (x != y) != slices.Contains(changed, name) {
				t.Errorf("%s: %s changed: %v", which, name, x != y)
			}
		}
		var defs []deskDef
		if err := json.Unmarshal(is.defs(), &defs); err != nil {
			t.Errorf("%s: %v", which, err)
		}
	}
	region := paperRegion
	defer func() { paperRegion = region }()
	paperRegion = func() string { return "US" }
	s := EngineSpec{Name: "Fake Flash"}
	note := func(set int, sees, short bool) string {
		return s.noteFor(toolKit{set: set, sees: sees, short: short}, true, "FACTS", []string{"- platformer: a game"}, "NOTES")
	}
	for name, c := range map[string][2]string{
		"full definitions":   {sha(string(engineToolDefsHands)), "2f29e09aa82d6c9501db8aaa2e15f156582c0ae26acf53778bcc69c7314c81fb"},
		"seeing definitions": {sha(string(engineToolDefsSeesHands)), "270fd50da10f1bc05ec9f7a588f5d9deccf6568ad363dfa94e430d3e66b985a7"},
		"short definitions":  {sha(string(deskShortDefsHands)), "0c9501a8301479baa27cf04ed3780e444901431f5bd09f81f9d5a01dd0765372"},
		// a chat from 1.3.4 or 1.3.5 goes on with the very bytes it had: its names have no check_page
		"short, begun before 1.3.6":       {sha(string(toolKit{set: toolSetHands, short: true, names: append(slices.Clone(deskShortNames), "look_up", "find_pictures")}.defs())), "68c587525ab3f8807fdb305c2d7a8271d58c4f1d562f9d5e192fdd1989e26872"},
		"full note":                       {sha(note(toolSetHands, false, false)), "fd59880d1e9d8965c2ac6346a186f0a7c520ccab92251bf9ec3226dd1ace2325"},
		"seeing note":                     {sha(note(toolSetHands, true, false)), "f65c5da5c45d828b3eb7f7bd8e8ff60c8e55edfb26af4ee190ef45e4599512ca"},
		"short note, 13's and a sentence": {strings.Replace(note(toolSetHands, false, true), " When they want it saved, write it into the folder with write_file, open it with check_page and put right what you find.", "", 1), note(toolSetDesk, false, true)},
	} {
		if c[0] != c[1] {
			t.Errorf("set 15's %s changed: %s", name, c[0])
		}
	}
	paperRegion = func() string { return "DE" }
	if n := note(toolSetHands, false, false); !strings.Contains(n, "@page { size: A4; margin: 0 }") || strings.Contains(note(toolSetPart, false, false), "@page") {
		t.Errorf("how a PDF is to be made: %s", n)
	}
	for _, sees := range []bool{false, true} {
		n := note(toolSetHands, sees, false)
		if toolSetOfNote(n) != toolSetHands || noteSees(n) != sees || toolSetOfNote(note(toolSetPart, sees, false)) != toolSetPart {
			t.Errorf("seeing %v: its note reads as set %d", sees, toolSetOfNote(n))
		}
		// Chimera 1.2.0 has saved the chat since, and dropped what it doesn't know.
		var st ChatStart
		b, _ := json.Marshal(map[string]any{"note": n, "tools": toolSetSite})
		if err := json.Unmarshal(b, &st); err != nil || st.Tools != toolSetHands || st.Short {
			t.Errorf("saved by 1.2.0: set %d, short %v, %v", st.Tools, st.Short, err)
		}
	}
}
