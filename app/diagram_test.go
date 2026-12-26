package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A stand-in for D2: it draws nothing, but says which way it was asked to and how large that came out. It starts no
// program of its own, since the scripts' sandbox lets it start none.
const standInD2 = `#!/bin/bash
if [ "$1" = version ]; then echo "v` + d2Version + `"; exit 0; fi
text=""
while IFS= read -r l; do text="$text$l
"; done
way=down; w=400; h=300
case "$text" in *"direction: right"*) way=right; w=1900; h=200;; *"shape: sequence_diagram"*) way=sequence;; esac
case "$text" in *TALL*) case "$way" in down) w=300; h=4000;; right) w=900; h=300;; esac;; esac
case "$text" in *BREAK*) echo "err: failed to compile -: -:2:3: that can't be drawn" >&2; exit 1;; esac
case "$text" in *ODD*) [ "$way" = down ] && { echo "err: no way down" >&2; exit 1; };; esac
words="<text x=\"100.0\" y=\"100.0\" style=\"text-anchor:middle;font-size:16px\">One</text>"
case "$text" in *CROWDED*) [ "$2 $way" = "elk down" ] && words="$words<text x=\"104.0\" y=\"103.0\" style=\"text-anchor:middle;font-size:16px\">Two</text>";; esac
echo "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 $w $h\"><desc>$2 $way</desc>$words</svg>"
`

func standInDrawer(t *testing.T) *App {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	a := &App{dataDir: t.TempDir()}
	if err := os.MkdirAll(filepath.Dir(a.d2Exe()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.d2Exe(), []byte(standInD2), 0o755); err != nil {
		t.Fatal(err)
	}
	return a
}

// Each diagram is drawn sideways and downwards by both of D2's ways of laying out, and the one that reads best is shown.
func TestTheDrawingThatReadsBestIsShown(t *testing.T) {
	a := standInDrawer(t)
	for _, c := range []struct{ name, text, want, size string }{
		{"the one with the largest words", "a -> b", "elk down", "400 x 300"},
		{"wide rather than far too tall", "a: TALL\na -> b", "elk right", "900 x 300"},
		{"the one whose words don't lie on each other", "a: CROWDED\na -> b", "dagre down", "400 x 300"},
		{"another way when one can't be laid out", "a: ODD\na -> b", "elk right", "940 x 99"},
		{"a few that send each other things, from the top down", "a -> b: ask\nb -> a: answer\nb -> c: ask\nc -> b: answer", "dagre sequence", "400 x 300"},
	} {
		p, err := a.drawDiagram(context.Background(), c.text, 950)
		if size := fmt.Sprintf("%d x %d", p.W, p.H); err != nil || !strings.Contains(p.SVG, "<desc>"+c.want+"</desc>") || size != c.size {
			t.Errorf("%s: %s, %q %s %v\n%s", c.name, size, p.Problem, p.Getting, err, p.SVG)
		}
	}
	if p, _ := a.drawDiagram(context.Background(), "a -> b", 350); p.W != 340 || p.H != 255 {
		t.Errorf("in a narrow chat it's %d x %d", p.W, p.H)
	}
}

func TestADiagramThatCantBeDrawnSaysWhy(t *testing.T) {
	a := standInDrawer(t)
	for _, c := range []struct{ name, text, want string }{
		{"empty", "# nothing here\n", "There's no box in it to draw."},
		{"D2's own words", "a: BREAK\na -> b", "D2 couldn't draw it: that can't be drawn."},
		{"far too many", strings.Repeat("a -> b\n", diagramBoxes), "It has 152 boxes and arrows, too many to read in one picture."},
		{"far too long", "a: " + strings.Repeat("word ", diagramTextMax/5), "It's too long to draw as one picture."},
	} {
		if p, err := a.drawDiagram(context.Background(), c.text, 900); err != nil || p.Problem != c.want || p.SVG != "" {
			t.Errorf("%s: %q, %v", c.name, p.Problem, err)
		}
	}
	// As the page asks for it.
	ask := func(body string) (int, diagramPicture) {
		w := httptest.NewRecorder()
		a.handleDiagram(w, httptest.NewRequest("POST", "/api/diagram", strings.NewReader(body)))
		var p diagramPicture
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	if code, p := ask(`{"text":"sun: \"The sun\"\nhouse: \"Your house\" { panels: \"Solar panels\"; battery }\nsun -> house.panels\nhouse.panels -> grid","wide":900}`); code != http.StatusOK || p.SVG == "" ||
		p.Words != "A diagram: The sun, Your house, Solar panels, battery, grid" {
		t.Errorf("asked by the page: %d, %+v", code, p)
	}
	if code, _ := ask(`{"text":`); code != http.StatusBadRequest {
		t.Errorf("a broken question: %d", code)
	}
}

// D2 comes from its makers' release the first time it's needed, once, and only as they published it.
func TestD2ComesOnceAndIsChecked(t *testing.T) {
	if runtime.GOOS == "windows" || !canDrawDiagrams() {
		t.Skip("the stand-in is a shell script")
	}
	h := newFakeHost(t)
	pointAt(t, h)
	here := runtime.GOOS + "/" + runtime.GOARCH
	old, oldAgain := d2Releases[here], diagramAgain
	t.Cleanup(func() { d2Releases[here], diagramAgain = old, oldAgain })
	tgz := tarGz(t, "d2-v"+d2Version, map[string]string{"bin/d2": standInD2, "LICENSE.txt": "MPL", "THIRD_PARTY_NOTICES.txt": "and theirs", "README.md": "not wanted"}, nil)
	h.paths["/d2lang/d2/releases/download/v"+d2Version+"/d2-v"+d2Version+"-"+old.what+".tar.gz"] = tgz
	d2Releases[here] = d2Release{old.what, int64(len(tgz)), sha256Hex(tgz)}

	h.slow = make(chan struct{})
	a := &App{dataDir: t.TempDir()}
	p, err := a.drawDiagram(context.Background(), "a -> b", 900)
	if err != nil || !strings.HasPrefix(p.Getting, "Getting the program that draws diagrams, once (") {
		t.Fatalf("while it's fetched: %+v, %v", p, err)
	}
	if p, err := a.drawDiagram(context.Background(), "b -> c", 900); err != nil || p.Getting == "" {
		t.Errorf("another diagram meanwhile: %+v, %v", p, err)
	}
	h.mu.Lock()
	close(h.slow)
	h.slow = nil
	h.mu.Unlock()
	for end := time.Now().Add(20 * time.Second); p.SVG == "" && err == nil && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		p, err = a.drawDiagram(context.Background(), "a -> b", 900)
	}
	if err != nil || p.SVG == "" {
		t.Fatalf("once it's there: %+v, %v", p, err)
	}
	if n := h.gets.Load(); n > 2 { // its first half, then the rest
		t.Errorf("it was fetched %d times", n)
	}
	for f, want := range map[string]bool{"LICENSE.txt": true, "THIRD_PARTY_NOTICES.txt": true, "README.md": false, "../d2-v" + d2Version + "-" + old.what + ".tar.gz": false} {
		if fileExists(filepath.Join(a.d2Dir(), f)) != want {
			t.Errorf("%s: %v there", f, !want)
		}
	}

	// One that isn't what its makers published isn't used, and isn't asked for over and over.
	d2Releases[here] = d2Release{old.what, int64(len(tgz)), sha256Hex([]byte("another"))}
	b := &App{dataDir: t.TempDir()}
	_, err = b.drawDiagram(context.Background(), "a -> b", 900)
	for end := time.Now().Add(20 * time.Second); err == nil && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		_, err = b.drawDiagram(context.Background(), "a -> b", 900)
	}
	if err == nil || !strings.HasPrefix(err.Error(), "Chimera couldn't get D2, the program that draws diagrams. ") {
		t.Fatalf("a wrong one: %v", err)
	}
	gets := h.gets.Load()
	if _, err := b.drawDiagram(context.Background(), "a -> b", 900); err == nil || h.gets.Load() != gets {
		t.Errorf("asked again at once: %v, %d more", err, h.gets.Load()-gets)
	}
	diagramAgain = 0
	d2Releases[here] = d2Release{old.what, int64(len(tgz)), sha256Hex(tgz)}
	p = diagramPicture{}
	for end := time.Now().Add(20 * time.Second); p.SVG == "" && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		p, err = b.drawDiagram(context.Background(), "a -> b", 900)
	}
	if err != nil || p.SVG == "" {
		t.Errorf("tried again later: %+v, %v", p, err)
	}
}

// Whatever a model writes, reading it neither fails nor hangs, and what's written out reads the same again.
func TestAnyTextIsReadAsADiagram(t *testing.T) {
	own := []string{"label", "shape", "style", "direction: right", "source-arrowhead", "class", "shape: circle"} // D2's own words mean something else in quotes
	parts := []string{"a", "b", "house", ".", ":", " ", " ", "\n", "\n", "{", "}", "\"", "'", "->", "<-", "--", "<->", ";", "|", "|md", "`", "#", "(", ")", "[0]", "&", "*", "...@x", "$", "\\", "\\\"", "circle",
		"words with spaces", "é", "漢字", "→", "null", "\t", "&&", "sql_table"}
	r := rand.New(rand.NewSource(7))
	begun, bad := time.Now(), 0
	for i := 0; i < 8000; i++ {
		var b strings.Builder
		from := parts
		if i%2 == 1 {
			from = append(own, parts...)
		}
		for n := 1 + r.Intn(30); n > 0; n-- {
			b.WriteString(from[r.Intn(len(from))])
		}
		src := b.String()
		g := readDiagram(src)
		out := g.text(900)
		g.boxes()
		g.words()
		g.backAndForth()
		if again := readDiagram(out).text(900); i%2 == 0 && again != out {
			t.Errorf("%q\n--- gives\n%s\n--- which reads as\n%s", src, out, again)
			if bad++; bad == 4 {
				t.FailNow()
			}
		}
	}
	if d := time.Since(begun); d > 20*time.Second {
		t.Errorf("that took %v", d)
	}
}

// Chats begun from here on are told that a reply can hold a diagram; one begun before is told what it always was.
func TestNewChatsAreToldOfDiagrams(t *testing.T) {
	if !canDrawDiagrams() {
		t.Skip("this kind of computer can't draw them")
	}
	st := &ChatStart{Version: noteVersion, Notes: ChatNotes{Memory: []string{"I like short answers."}}}
	note := chatSystemNoteHeads(st, true, true)
	at := func(words string) int { return strings.Index(note, words) }
	if i := at(diagramNote); i < at(chatPicturesNote) || i > at(chatHeadsNote) || at("I like short answers.") < at(chatHeadsNote) {
		t.Errorf("a chat's note says it at %d:\n%s", i, note)
	}
	if older := chatSystemNoteHeads(&ChatStart{Version: 2}, true, true); strings.Contains(older, "```d2") {
		t.Errorf("a chat from before is told of diagrams:\n%s", older)
	}
	if n := ollamaNotes(false, "Mine."); n != diagramLine+"\n\nMine." {
		t.Errorf("a model in Ollama with tools: %s", n)
	}
	if diagramsFor(toolKit{short: true}) != diagramLine || diagramsFor(toolKit{}) != diagramNote {
		t.Error("an engine with a small window gets the line, any other the whole note")
	}
	if g := readDiagram(strings.SplitN(strings.SplitN(diagramNote, "```d2\n", 2)[1], "```", 2)[0]); !strings.Contains(g.words(), "You, Web server, Database") {
		t.Errorf("the note's own example reads as %s", g.words())
	}
}

// How the page shows a diagram's block (testdata/web_diagrams_test.js, with Node).
func TestThePageShowsDiagrams(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_diagrams_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// With the real D2, where this computer has the version Chimera uses: what models write comes out as a drawing, in
// Chimera's greys, with every word of it, and with nothing in it that runs or loads anything.
func TestTheRealD2DrawsWhatModelsWrite(t *testing.T) {
	exe := os.Getenv("CHIMERA_TEST_D2")
	if exe == "" {
		exe, _ = exec.LookPath("d2")
	}
	if exe == "" {
		t.Skip("no D2 here")
	}
	if out, _ := exec.Command(exe, "version").Output(); !strings.Contains(string(out), d2Version) {
		t.Skipf("D2 here is %s", strings.TrimSpace(string(out)))
	}
	a := &App{dataDir: t.TempDir()}
	b, err := os.ReadFile(exe)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(a.d2Exe()), 0o755)
	}
	if err == nil {
		err = os.WriteFile(a.d2Exe(), b, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text  string
		words []string
	}{
		{"direction: right\nsun: The sun: a star {shape: circle; style.fill: yellow}\npanels: Solar panels\nsun -> panels: light & heat\npanels -> battery: \"what's left {over}\"\nbattery: {shape: database}", []string{"The sun: a star", "Solar panels", "light &amp; heat", "what's left {over}", "battery"}},
		{"you -> router: ask\nrouter -> server: ask\nserver -> router: page\nrouter -> you: page", []string{"you", "router", "server", "ask", "page"}},
		{"net: Network {\n  a: This Mac\n  b: Laptop\n  a <-> b: Wi-Fi\nphone -> net.a: pairs", []string{"Network", "This Mac", "Laptop", "Wi-Fi", "phone", "pairs"}},
		{"users: {shape: sql_table; id: int {constraint: primary_key}; name: text}\norders: {shape: sql_table; id: int; user: int}\norders.user -> users.id", []string{"users", "orders", "int", "text"}},
		{"main: \"main branch\" { c1: \"Commit A\"; c2: \"Commit B\" }\nside: { f1: \"Commit C\" }\nc1 -> c2: next\nc2 -> f1: branch off", []string{"main branch", "Commit A", "Commit B", "Commit C", "branch off"}},
		{"x: @/etc/hosts\ny: { icon: https://example.com/a.png; link: javascript:alert(1); tooltip: hi }\nx -> y: <script>alert(1)</script>", []string{"@/etc/hosts", "y", "&lt;script&gt;alert(1)&lt;/script&gt;"}},
	} {
		p, err := a.drawDiagram(context.Background(), c.text, 900)
		if err != nil || p.SVG == "" {
			t.Errorf("%s\n--- %q %v", c.text, p.Problem, err)
			continue
		}
		for _, w := range c.words {
			if !strings.Contains(p.SVG, ">"+w+"<") && !strings.Contains(strings.ReplaceAll(p.SVG, "&#39;", "'"), ">"+w+"<") {
				t.Errorf("%s\n--- has no %q", c.text, w)
			}
		}
		if regexp.MustCompile(`>[cf][12]<`).MatchString(p.SVG) {
			t.Errorf("%s\n--- has an empty box for one that's in a group", c.text)
		}
		plain := strings.ReplaceAll(strings.ReplaceAll(p.SVG, "http://www.w3.org/", ""), "https://d2lang.com", "")
		for _, no := range []string{"<script", "javascript:", "<image", "<a ", "http://", "https://", "url(\"http", "#FFFFFF"} {
			if strings.Contains(plain, no) {
				t.Errorf("%s\n--- has %s in it", c.text, no)
			}
		}
		if !strings.Contains(p.SVG, "#9fc3dc") || p.W < 100 || p.W > 900 || p.H > diagramTall {
			t.Errorf("%s\n--- isn't in Chimera's colours, or %d x %d", c.text, p.W, p.H)
		}
	} // Nine in a row are higher than a screen: taller than most then, so that their words can be read. On a phone the words
	// stand in shorter lines, and the diagram is less wide for it.
	chain := "s0: \"What happens first of all\""
	for i := 1; i < 9; i++ {
		chain += fmt.Sprintf("\ns%d: \"What happens in step %d\"\ns%d -> s%d: \"and this leads to it\"", i, i+1, i-1, i)
	}
	letters := func(p diagramPicture) float64 { // how large its words are shown
		m := svgBox.FindStringSubmatch(p.SVG)
		if m == nil {
			t.Fatalf("no picture: %+v", p)
		}
		w, _ := strconv.ParseFloat(m[1], 64)
		return float64(p.W) / w
	}
	if p, err := a.drawDiagram(context.Background(), chain, 900); err != nil || letters(p) < 0.79 || p.H <= diagramHigh || p.H > diagramTall {
		t.Errorf("nine in a row are shown at %.2f, %d x %d: %v", letters(p), p.W, p.H, err)
	}
	many := "a: \"Outdoor coil, where the refrigerant takes up heat\"\nb: \"Compressor, which squeezes the gas\"\nc: \"Indoor coil, which warms the room\"\na -> b: \"cool gas with the heat in it\"\na -> c: \"nothing goes straight there\""
	if p, err := a.drawDiagram(context.Background(), many, 350); err != nil || letters(p) < 0.6 || p.W > 350 {
		t.Errorf("on a phone it's shown at %.2f, %d x %d: %v", letters(p), p.W, p.H, err)
	}
}
