package main

// diagram.go: a diagram a model wrote in a reply (a ```d2 block), drawn for the page as a picture (web/diagrams.js).
//
// D2 draws it (https://github.com/d2lang/d2, MPL-2.0), a program of its own that Chimera fetches from its makers' release
// the first time a chat holds a diagram: 18 MB, held to its size and SHA-256. What the model wrote is read and written
// out again first (diagram_text.go), so nothing in it can bring in a file or an address, and D2 runs in the scripts'
// sandbox all the same: no internet, no home folder. The page shows what comes back as a picture, in which no script runs
// and nothing is loaded.
//
// D2 has two ways of laying a diagram out, each sideways or downwards, and which one reads best depends on the diagram
// and on how wide the chat is. So all four are drawn (a tenth of a second each) and the one with the largest words is
// kept. The version is held on purpose: 0.12 changed parts of the language, and models know the older one.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const d2Version = "0.11.0"

type d2Release struct {
	what string
	size int64
	sum  string
}

// d2Releases are the makers' own files for each system (variables, for tests).
var d2Releases = map[string]d2Release{
	"darwin/arm64":  {"macos-arm64", 18255563, "d36b9d028b62578224aae55c102a1919ef9dc77fb404723e488456aebafa676b"},
	"darwin/amd64":  {"macos-amd64", 19918161, "bc9c3629aa76873f99049e6e2b82302856b2f99f44db8ddeaec3bb4a11d9994b"},
	"linux/amd64":   {"linux-amd64", 19676794, "ea30b3d25ff70632f54f57d53970c8e782d50ae5448f3328897feea1fc280460"},
	"linux/arm64":   {"linux-arm64", 17674480, "8720aed8dde8b69508fb6d4dd860db1788bf22732cd2e08c127c1e7cdff59d8e"},
	"windows/amd64": {"windows-amd64", 19911729, "a6a0c400a561bd10d4cecea772a3f61b301314ff5b22714de36a1073e50a2440"},
}

const (
	diagramTextMax = 40_000 // letters of a diagram's text
	diagramBoxes   = 150    // boxes and arrows that can still be read in one picture
	diagramHigh    = 800    // how high one may be in a chat, to be seen whole
	diagramSmall   = 0.8    // but not at the price of its words: where they'd be smaller than this,
	diagramTall    = 1200   // it may be higher
	diagramKept    = 60     // drawings kept, so that a chat opened again shows them at once
)

var (
	diagramTime  = 20 * time.Second // for one drawing
	diagramEnd   = 2 * time.Second  // for D2 to stop by itself once it's told to
	diagramFetch = 10 * time.Minute // for getting D2
	diagramAgain = time.Minute      // before it's tried again after it couldn't be had
)

// diagramPicture is a diagram as the page shows it.
type diagramPicture struct {
	SVG     string `json:"svg,omitempty"`
	W       int    `json:"w,omitempty"` // its size in the chat
	H       int    `json:"h,omitempty"`
	Words   string `json:"words,omitempty"`   // what's in it, for somebody who can't see it
	Problem string `json:"problem,omitempty"` // or what's wrong with its text
	Getting string `json:"getting,omitempty"` // or that the program is still being fetched
}

type diagramDrawer struct {
	mu     sync.Mutex
	get    chan struct{} // closed once the fetching under way is over
	err    error         // how the last one ended
	tried  time.Time
	prog   dlProgress
	kept   map[[32]byte]diagramPicture
	order  [][32]byte
	drawer chan struct{} // four drawings at a time
}

func (a *App) d2Dir() string { return filepath.Join(a.dataDir, "d2", d2Version) }

func (a *App) d2Exe() string {
	exe := filepath.Join(a.d2Dir(), "bin", "d2")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	return exe
}

// canDrawDiagrams says whether this computer can: then models are told of diagrams (diagramNote).
func canDrawDiagrams() bool { return d2Releases[runtime.GOOS+"/"+runtime.GOARCH].size > 0 }

// diagramNote tells a chat's model that its reply can hold a diagram, when one helps, and how it's written.
const diagramNote = "Your reply can hold a small diagram, too: a ```d2 code block is drawn here as a picture. When you're asked how something works, and the answer is about parts that connect, who sends what to whom, or what leads to what, put one after your words. " +
	"What a word means, a fact, advice, steps to follow, code and stories need none, and then don't mention it. D2 is written like this:\n" +
	"```d2\nuser: \"You\"\nserver: \"Web server\"\nstore: \"Database\" { shape: cylinder }\nuser -> server: \"asks for a page\"\nserver -> store: \"looks it up\"\n```\n" +
	"Each box has a short name of letters only and its words in double quotes. Use 4 to 10 boxes with a few words on each arrow, and no colours, styles or icons. A group is a box with other boxes in its braces."

// diagramsFor is what an engine's note says of them: a line where its window is small.
func diagramsFor(kit toolKit) string {
	if kit.short {
		return diagramLine
	}
	return diagramNote
}

// diagramLine is the short wording, for a model in Ollama with tools and an engine with a small window.
const diagramLine = "When you explain how something works and it's about parts that connect or what leads to what, add one small diagram after your words in a ```d2 code block, which is drawn here. One line a box, then one line an arrow: a: \"First part\", b: \"Second part\", a -> b: \"what happens\". 4 to 10 boxes, no colours. Most answers need none."

// withDiagrams puts what a note says of diagrams before the person's own notes.
func withDiagrams(words, notes string) string {
	switch {
	case !canDrawDiagrams():
		return notes
	case notes == "":
		return words
	}
	return words + "\n\n" + notes
}

// d2Program is D2 on this computer, fetched when it isn't there yet. It waits for that no longer than wait.
func (a *App) d2Program(ctx context.Context, wait time.Duration) (exe string, still bool, err error) {
	exe = a.d2Exe()
	if sizeIsMore(exe) {
		return exe, false, nil
	}
	if !canDrawDiagrams() {
		return "", false, errors.New("Chimera can't draw diagrams on this kind of computer")
	}
	d := &a.diagrams
	d.mu.Lock()
	if d.get == nil {
		if d.err != nil && time.Since(d.tried) < diagramAgain {
			defer d.mu.Unlock()
			return "", false, d.err
		}
		over := make(chan struct{})
		d.get, d.err = over, nil
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), diagramFetch)
			defer cancel()
			err := a.fetchD2(ctx)
			if err != nil {
				log.Printf("diagrams: D2 couldn't be fetched: %v", err)
				why, _, _ := strings.Cut(err.Error(), " (install again")
				err = errors.New("Chimera couldn't get D2, the program that draws diagrams. " + firstOf(fetchWords(err), upperFirst(why)+"."))
			}
			d.mu.Lock()
			d.get, d.err, d.tried = nil, err, time.Now()
			d.mu.Unlock()
			close(over)
		}()
	}
	over := d.get
	d.mu.Unlock()
	select {
	case <-over:
		d.mu.Lock()
		defer d.mu.Unlock()
		return exe, false, d.err
	case <-time.After(wait):
		return "", true, nil
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
}

// fetchD2 downloads D2's release, takes the program and its licences out of it and has it say its version.
func (a *App) fetchD2(ctx context.Context) error {
	rel := d2Releases[runtime.GOOS+"/"+runtime.GOARCH]
	root := filepath.Dir(a.d2Dir())
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	file := "d2-v" + d2Version + "-" + rel.what + ".tar.gz"
	archive := filepath.Join(root, file)
	a.diagrams.prog.reset(rel.size)
	log.Printf("diagrams: getting D2 %s (%s)", d2Version, decimalBytes(rel.size))
	if err := fetchChecked(ctx, githubBase+"/d2lang/d2/releases/download/v"+d2Version+"/"+file, archive, rel.size, rel.sum, false, &a.diagrams.prog); err != nil {
		return err
	}
	tmp := a.d2Dir() + ".partial"
	_ = os.RemoveAll(tmp)
	defer os.RemoveAll(tmp)
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	err = untarStrip(f, tmp, func(p string) bool {
		return p == "bin" || strings.HasPrefix(p, "bin/d2") || p == "LICENSE.txt" || p == "THIRD_PARTY_NOTICES.txt"
	})
	f.Close()
	if err != nil {
		return err
	}
	exe := filepath.Join(tmp, "bin", filepath.Base(a.d2Exe()))
	_ = os.Chmod(exe, 0o755)
	out, err := runD2(ctx, exe, "", "version")
	if err != nil || !strings.Contains(string(out), d2Version) {
		return fmt.Errorf("it doesn't start on this computer: %v", firstOf(lastLines(string(out), 2), fmt.Sprint(err)))
	}
	_ = os.RemoveAll(a.d2Dir())
	if err := os.Rename(tmp, a.d2Dir()); err != nil {
		return err
	}
	_ = os.Remove(archive)
	return nil
}

// runD2 runs D2 on a text, in the scripts' sandbox and a folder of its own that's gone afterwards.
func runD2(ctx context.Context, exe, text string, args ...string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "chimera-d2-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	argv, _, ok := sandboxedWith(exe, args, dir)
	if !ok { // no sandbox on this computer: the text holds nothing it could fetch or read (readDiagram)
		argv = append([]string{exe}, args...)
	}
	cctx, cancel := context.WithTimeout(ctx, diagramTime)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, scriptEnv(dir)
	cmd.Stdin = strings.NewReader(text)
	var out bytes.Buffer
	said := &tailBuffer{max: 4000}
	cmd.Stdout, cmd.Stderr = &out, said
	hideWindow(cmd)
	newProcessGroup(cmd)
	cmd.Cancel = func() error { return terminateGroup(cmd) }
	cmd.WaitDelay = diagramEnd
	defer killGroup(cmd)
	if err := runGuarded(cmd); err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case cctx.Err() != nil:
			return nil, errors.New("it took too long to lay out")
		case errors.Is(err, errTooBig):
			return nil, err
		}
		return nil, errors.New(firstOf(d2Says(said.String()), err.Error()))
	}
	return out.Bytes(), nil
}

var (
	d2Colours = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	d2Where   = regexp.MustCompile(`^(?:err: )?(?:failed to (?:fully )?compile[^:]*: )?(?:-: ?)?(?:-?:?\d+:\d+: )?`)
)

// d2Says is what D2 says is wrong, without where in the text: that's Chimera's own wording of it.
func d2Says(out string) string {
	for _, l := range strings.Split(d2Colours.ReplaceAllString(out, ""), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "err: ") {
			return d2Where.ReplaceAllString(l, "")
		}
	}
	return ""
}

// diagramLook is Chimera's greys for D2 (theme 200 is its dark one), put after the text so that it has the last word.
const diagramLook = `
vars: {
  d2-config: {
    theme-id: 200
    theme-overrides: {
      N1: "#e6e8ea"; N2: "#c4c9ce"; N3: "#aab1b8"; N4: "#4a5159"; N5: "#343a40"; N6: "#2a2f34"; N7: "#1e2124"
      B1: "#9fc3dc"; B2: "#9fc3dc"; B3: "#4a5b68"; B4: "#262b30"; B5: "#2a3036"; B6: "#2f363d"
      AA2: "#9fc3dc"; AA4: "#2f363d"; AA5: "#2a3036"; AB4: "#2f363d"; AB5: "#2a3036"
    }
  }
}
`

// diagramClose has D2's layout "elk" leave less room between boxes than it does by itself. A diagram is made smaller until
// it fits, so room between boxes is taken from the words: of 28 that models drew, 14 had letters under 9 pixels, and 1 has now.
var diagramClose = []string{"--elk-nodeNodeBetweenLayers=40", "--elk-edgeNodeBetweenLayers=20", "--elk-padding=[top=44,left=30,bottom=30,right=30]"}

// drawDiagram draws a diagram's text for a chat that is wide pixels wide.
func (a *App) drawDiagram(ctx context.Context, src string, wide int) (diagramPicture, error) {
	if utf8.RuneCountInString(src) > diagramTextMax {
		return diagramPicture{Problem: "It's too long to draw as one picture."}, nil
	}
	wide = min(max(wide, 280), 1600) / 20 * 20
	d := &a.diagrams
	key := sha256.Sum256([]byte(strconv.Itoa(wide) + "\n" + src))
	d.mu.Lock()
	pic, had := d.kept[key]
	if d.drawer == nil {
		d.drawer, d.kept = make(chan struct{}, 4), map[[32]byte]diagramPicture{}
	}
	d.mu.Unlock()
	if had {
		return pic, nil
	}
	g := readDiagram(src)
	boxes, arrows := g.boxes()
	switch {
	case boxes == 0:
		return diagramPicture{Problem: "There's no box in it to draw."}, nil
	case boxes+arrows > diagramBoxes:
		return diagramPicture{Problem: fmt.Sprintf("It has %d boxes and arrows, too many to read in one picture.", boxes+arrows)}, nil
	}
	exe, still, err := a.d2Program(ctx, 1500*time.Millisecond)
	if err != nil {
		return diagramPicture{}, err
	}
	if still {
		done, _, _ := d.prog.get()
		return diagramPicture{Getting: fmt.Sprintf("Getting the program that draws diagrams, once (%s of %s)…", decimalBytes(done), decimalBytes(d2Releases[runtime.GOOS+"/"+runtime.GOARCH].size))}, nil
	}
	pic, err = a.bestDrawing(ctx, exe, g, wide)
	if err != nil {
		if ctx.Err() != nil {
			return diagramPicture{}, ctx.Err()
		}
		return diagramPicture{Problem: "D2 couldn't draw it: " + strings.TrimSuffix(err.Error(), ".") + "."}, nil
	}
	pic.Words = g.words()
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, had := d.kept[key]; !had {
		if d.order = append(d.order, key); len(d.order) > diagramKept {
			delete(d.kept, d.order[0])
			d.order = d.order[1:]
		}
	}
	d.kept[key] = pic
	return pic, nil
}

// bestDrawing draws a diagram each way there is and keeps the one that reads best.
func (a *App) bestDrawing(ctx context.Context, exe string, g dgStmt, wide int) (diagramPicture, error) {
	type way struct{ layout, says string }
	ways := []way{{"elk", "direction: right"}, {"elk", "direction: down"}, {"dagre", "direction: right"}, {"dagre", "direction: down"}}
	args := append([]string{"--pad", "24", "--bundle=false", "--no-xml-tag", "--omit-version"}, diagramClose...)
	switch {
	case g.get("shape") == "sequence_diagram":
		ways = []way{{"dagre", ""}}
	case g.get("shape") != "":
		g.sets = nil // the whole drawing isn't a cylinder
	case g.backAndForth():
		ways = []way{{"dagre", "shape: sequence_diagram"}}
	}
	text := g.text(wide)
	type drawn struct {
		svg string
		w   float64
		h   float64
		k   float64 // how large it's shown
		bad int     // words on top of each other
		err error
	}
	all := make([]drawn, len(ways))
	var wg sync.WaitGroup
	for i, w := range ways {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.diagrams.drawer <- struct{}{}
			defer func() { <-a.diagrams.drawer }()
			out, err := runD2(ctx, exe, text+"\n"+w.says+"\n"+diagramLook, slices.Concat([]string{"--layout", w.layout}, args, []string{"-", "-"})...)
			x := drawn{svg: string(out), err: err}
			if err == nil {
				if m := svgBox.FindStringSubmatch(x.svg); m == nil {
					x.err = errors.New("nothing came of it")
				} else {
					x.w, _ = strconv.ParseFloat(m[1], 64)
					x.h, _ = strconv.ParseFloat(m[2], 64)
					x.k = min(1, float64(wide)/max(x.w, 1), max(diagramHigh/max(x.h, 1), min(diagramSmall, diagramTall/max(x.h, 1))))
					x.bad = svgClashes(x.svg)
				}
			}
			all[i] = x
		}()
	}
	wg.Wait()
	best, most := -1, 0.0
	for i, x := range all {
		if x.err != nil {
			continue
		}
		k := x.k
		if ways[i].layout == "dagre" { // elk keeps a group's name inside its box
			k *= 0.75
		}
		if best < 0 || x.bad < all[best].bad || x.bad == all[best].bad && k > most {
			best, most = i, k
		}
	}
	if best < 0 {
		return diagramPicture{}, all[0].err
	}
	x := all[best]
	return diagramPicture{SVG: x.svg, W: int(x.w*x.k + 0.5), H: int(x.h*x.k + 0.5)}, nil
}

var (
	svgBox    = regexp.MustCompile(`viewBox="0 0 ([\d.]+) ([\d.]+)"`)
	svgText   = regexp.MustCompile(`(?s)<text x="([\d.-]+)" y="([\d.-]+)"[^>]*?font-size:(\d+)px[^>]*>(.*?)</text>`)
	svgSpan   = regexp.MustCompile(`(?s)<tspan[^>]*>(.*?)</tspan>`)
	svgEntity = regexp.MustCompile(`<[^>]*>|&[#\w]+;`)
)

// svgClashes counts the pairs of words in a drawing that lie on top of each other.
func svgClashes(svg string) (n int) {
	type box struct{ l, t, r, b float64 }
	var all []box
	for _, m := range svgText.FindAllStringSubmatch(svg, -1) {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[2], 64)
		f, _ := strconv.ParseFloat(m[3], 64)
		var lines []string
		for _, s := range svgSpan.FindAllStringSubmatch(m[4], -1) {
			lines = append(lines, s[1])
		}
		if lines == nil {
			lines = []string{m[4]}
		}
		long := 0
		for _, l := range lines {
			long = max(long, cells(svgEntity.ReplaceAllString(l, "x")))
		}
		w := float64(long) * f * 0.5
		b := box{x - w/2, y - f, x + w/2, y + f*1.2*float64(len(lines)-1)}
		for _, o := range all {
			if o.l < b.r && b.l < o.r && o.t < b.b && b.t < o.b {
				n++
			}
		}
		all = append(all, b)
	}
	return n
}

// words says what's in a diagram: its boxes' names, a dozen at most.
func (s dgStmt) words() string {
	labels, seen, names := map[string]string{}, map[string]bool{}, []string(nil)
	s.each("", func(k dgStmt, in string) {
		if len(k.ids) == 1 && k.label != "" {
			labels[dgKey(in, k.ids[0])] = strings.ReplaceAll(k.label, "\n", " ")
		}
	})
	s.each("", func(k dgStmt, in string) {
		for _, p := range k.ids {
			if key := dgKey(in, p); !seen[key] {
				seen[key] = true
				names = append(names, firstOf(labels[key], p[len(p)-1]))
			}
		}
	})
	more := ""
	if len(names) > 12 {
		names, more = names[:12], fmt.Sprintf(", and %d more", len(names)-12)
	}
	return "A diagram: " + strings.Join(names, ", ") + more
}

func (a *App) handleDiagram(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
		Wide int    `json:"wide"`
	}
	if err := readJSON(r, &req, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "That diagram can't be read.")
		return
	}
	pic, err := a.drawDiagram(r.Context(), req.Text, req.Wide)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pic)
}
