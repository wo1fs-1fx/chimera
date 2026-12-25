package main

// What attached pictures show. The engines read only text, so before one is asked, a
// vision model on this computer (qwen3.8, which the look uses) writes one line on each
// picture: what it shows, what kind of picture it is (photo, cut-out, logo…), whether
// it's light or dark, any words in it, and where a heading could sit. A numbered run
// (a turntable's frames) gets one line, from its first frame.
//
// The model sees a small copy (at most 1,024 px across), made here: Go reads PNG, JPEG
// and GIF, and on a Mac sips reads the rest (WebP, HEIC, TIFF…), which Ollama either
// can't read or fills in black where it's see-through, so a black logo on a clear
// background came back as "dark grey text on black". See-through parts are filled
// with a grey that stands out from the picture, and the model is told so. Light or
// dark is measured from the pixels, not asked.
//
// Memory: this runs before the engine is asked, so with the engine stopped the model
// is loaded first and let go after, and the engine starts on a free Ollama. With the
// engine already running (DeepSeek holds tens of GB), it runs only if there's room
// beside it for the model (the user's choice, Nov 9).
//
// All of that is for engines that read only text. A chat whose engine sees pictures
// (Dec 1: Qwen3.8 Flash Next with its vision projector) is shown the pictures
// themselves instead: engineCopy makes the copy it gets, from the same readers.
//
// The line is for a picture a page will use. A message that asks for something made like
// what its pictures show (asksForLikeness: recreate, model, design, copy or match it) gets
// its first few described in detail instead (Dec 11: for "make the skid steer model designed
// more like this attached photo", qwen4-uncensored:q8, which can't see, got only "A white and
// black compact track loader with a front bucket, shown in profile", and it was a three-quarter
// view): where the camera is, every part and where it sits, rough proportions, colours with hex
// codes, materials and finish, any writing, and what the view hides (describeDetailPrompt).

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	describeMax    = 40              // pictures looked at in one message
	describeTime   = 3 * time.Minute // for all of them, those described in detail too
	describeEach   = 90 * time.Second
	describePx     = 1024
	describePixMax = 60_000_000 // bigger pictures are shrunk by sips first, or skipped
	// Described in detail, for a message that asks for something made like them: the first
	// describeDetailMax pictures of the list, fewer when the engine's window has room for
	// fewer (describeDetailRoom characters each, out of its TextBudget). On the Studio one took
	// qwen3.8:27b 12.8 s (Dec 11, a 1500 × 1500 photo, 2,301 characters; its line 4-6 s), so
	// four fit in describeTime with room to spare on a slower Mac; each may take
	// describeDetailEach, and answer in up to describeDetailTokens tokens, kept to
	// describeDetailChars characters.
	describeDetailMax    = 4
	describeDetailRoom   = 3000
	describeDetailEach   = 2 * time.Minute
	describeDetailTokens = 1600
	describeDetailChars  = 4500
	// For an engine that sees: the pictures shown with one message (a numbered run or a
	// turntable counts once, by its first frame), and how long making their copies may take.
	showMax  = 6
	showTime = time.Minute
)

const describeSystem = "You describe pictures for a web designer who can't see them. Be short, concrete and plain, and say only what you can see."

const describePrompt = `Describe this picture for a web page that will use it.
- shows: what is in it, in at most 20 words. Don't say what kind of picture it is.
- kind: photo, cut-out (one thing on its own, no background), logo, illustration, render, screenshot, icon, pattern or other.
- words: the words written in it, exactly as written, or "" if there are none.
- tone: light, dark or mixed, overall.
- text_space: where a heading could go on it without covering what matters, in at most 10 words, or "nowhere".`

const describeFilled = "\nIts see-through parts are filled with plain %s grey here: that grey isn't part of the picture, so leave it out."

var describeFormat = json.RawMessage(`{"type":"object","properties":{"shows":{"type":"string"},"kind":{"type":"string","enum":["photo","cut-out","logo","illustration","render","screenshot","icon","pattern","other"]},"words":{"type":"string"},"tone":{"type":"string","enum":["light","dark","mixed"]},"text_space":{"type":"string"}},"required":["shows","kind","words","tone","text_space"]}`)

type describeAnswer struct {
	Shows     string `json:"shows"`
	Kind      string `json:"kind"`
	Words     string `json:"words"`
	Tone      string `json:"tone"`
	TextSpace string `json:"text_space"`
}

// The description in detail, for a message that asks for something made like what the picture
// shows. Left and right are the picture's own, so the view can't be read the other way round.
const describeDetailSystem = "You describe pictures in detail for someone who can't see them and has to make what they show, as a 3D model, a drawing or a page that looks just like it. Be concrete and plain, say only what you can see, and give your best estimate where you must."

const describeDetailPrompt = `Describe this picture in detail, so someone who can't see it can make what it shows look just like it. Say left and right as they are in the picture.
- subject: what it shows, in one sentence: the main thing or scene and what kind of thing it is (a make or model only if it's written on it).
- kind: photo, cut-out (one thing on its own, no background), logo, illustration, render, screenshot, icon, pattern or other.
- view: where the camera is: which sides of the main thing face it (front, back, left or right side, top), how far it's turned (head-on, three-quarter, in profile), from how high (above, eye level, below), how near and how wide the lens looks, which way the main thing faces in the picture, and what the edges cut off.
- parts: every part you can see, big and small (down to lights, handles, buttons, labels, hoses, grilles and mesh), each once, the biggest first: what it is, its shape, where it is relative to the parts around it, its colour and what it's made of.
- proportions: the rough sizes of the main parts against each other, and how long, wide and tall the whole thing is, one against another (as ratios, or "about as tall as…").
- colours: each main colour once, as a name, a hex code (your best estimate) and where it is, like "white #F2F2F0: the body".
- materials: what each kind of surface looks made of and its finish (matte or glossy paint, bare, brushed or worn metal, rubber, glass, plastic, fabric, wood…), with any dirt, wear or reflections.
- words: every writing, number or logo on it, exactly as written, with where it is, or "" if there are none.
- hidden: what this view can't show (the far side, underneath, behind, what's cut off) and what it most likely looks like there, said as a guess.
- setting: the background, the ground, and the light: where it comes from, hard or soft, and the shadows.
Write each part and colour once, in all at most about 500 words.`

var describeDetailFormat = json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"},"kind":{"type":"string","enum":["photo","cut-out","logo","illustration","render","screenshot","icon","pattern","other"]},"view":{"type":"string"},"parts":{"type":"array","items":{"type":"string"}},"proportions":{"type":"string"},"colours":{"type":"array","items":{"type":"string"}},"materials":{"type":"string"},"words":{"type":"string"},"hidden":{"type":"string"},"setting":{"type":"string"}},"required":["subject","kind","view","parts","proportions","colours","materials","words","hidden","setting"]}`)

type describeDetailAnswer struct {
	Subject     string   `json:"subject"`
	Kind        string   `json:"kind"`
	View        string   `json:"view"`
	Parts       []string `json:"parts"`
	Proportions string   `json:"proportions"`
	Colours     []string `json:"colours"`
	Materials   string   `json:"materials"`
	Words       string   `json:"words"`
	Hidden      string   `json:"hidden"`
	Setting     string   `json:"setting"`
}

// seenCache remembers what pictures showed, by their bytes, the model that looked and how
// (a line, or in detail), in describe-cache.json in the data folder, so a folder attached
// again, in this chat or another, isn't looked at again.
type seenCache struct {
	mu    sync.Mutex
	path  string
	items map[string]seenItem
	dirty bool
}

// seenItem is what a picture shows: its line, and when it was described in detail, that
// description (the line then sums it up: it has no room for a heading).
type seenItem struct {
	Line   string    `json:"line"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

const (
	seenCacheMax = 5000
	// Raise it when a prompt changes, so pictures are looked at again. 2 (Dec 11): the key
	// names how it was described, a line or in detail (version 1's lines are kept as lines).
	describeVersion = "2"
)

var seenCaches = struct {
	sync.Mutex
	m map[string]*seenCache
}{m: map[string]*seenCache{}}

func seenCacheFor(dataDir string) *seenCache {
	seenCaches.Lock()
	defer seenCaches.Unlock()
	if c := seenCaches.m[dataDir]; c != nil {
		return c
	}
	c := &seenCache{path: filepath.Join(dataDir, "describe-cache.json"), items: map[string]seenItem{}}
	if b, err := os.ReadFile(c.path); err == nil {
		_ = json.Unmarshal(b, &c.items)
	}
	for k, it := range c.items {
		if strings.HasPrefix(k, describeVersion+" ") {
			continue
		}
		// Version 1's were all lines, asked for as a line still is, byte for byte, so they're
		// kept as lines; anything older is never asked for again.
		if rest, ok := strings.CutPrefix(k, "1 "); ok && it.Line != "" {
			if _, have := c.items[describeVersion+" line "+rest]; !have {
				c.items[describeVersion+" line "+rest] = it
			}
		}
		delete(c.items, k)
		c.dirty = true
	}
	seenCaches.m[dataDir] = c
	return c
}

// seenKey is a picture's place in the cache: the version, how it was described ("line" or
// "detail"), the model and the picture's SHA-256.
func seenKey(model, sum string, detail bool) string {
	how := "line"
	if detail {
		how = "detail"
	}
	return describeVersion + " " + how + " " + model + " " + sum
}

// get is what model said a picture shows, as a line, or in detail (then with its line too).
func (c *seenCache) get(model, sum string, detail bool) (seenItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[seenKey(model, sum, detail)]
	return it, ok && it.Line != "" && (!detail || it.Detail != "")
}

func (c *seenCache) put(model, sum string, detail bool, it seenItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it.At = time.Now().UTC()
	c.items[seenKey(model, sum, detail)] = it
	c.dirty = true
	if len(c.items) > seenCacheMax { // the oldest go
		keys := make([]string, 0, len(c.items))
		for k := range c.items {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return c.items[keys[i]].At.Before(c.items[keys[j]].At) })
		for _, k := range keys[:len(keys)-seenCacheMax] {
			delete(c.items, k)
		}
	}
}

func (c *seenCache) save() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return
	}
	b, err := json.Marshal(c.items)
	if err != nil {
		return
	}
	tmp := c.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil && os.Rename(tmp, c.path) == nil {
		c.dirty = false
	}
}

// fileSum is a file's SHA-256 ("" if it can't be read).
func fileSum(full string) string {
	f, err := openFile(full)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// visionModel is this computer's model whose name starts with prefix that can see:
// the largest that fits.
func (a *App) visionModel(prefix string) (ModelInfo, bool) {
	if a.ollama == nil {
		return ModelInfo{}, false
	}
	var eyes []ModelInfo
	for _, m := range a.annotate(a.ollama.State().Models) {
		if strings.HasPrefix(m.Name, prefix) {
			eyes = append(eyes, m)
		}
	}
	return pickLocalModel(eyes, "", []string{"vision"}, "largest", "")
}

// lookers is the models that look at pictures for Chimera, best first, by how their names begin. Qwen 4 since
// Dec 22 2026: with qwen3.8 taken off this Mac for it, nothing had looked at a drawing any more, and nothing said so.
// Measured that day, straight to Ollama: qwen4-uncensored:q8 counted the arms right on all 21 drawings kept for it,
// the 4 with an extra pair or a third arm among them, and saw which of 8 pictures had a child not dressed (1).
var lookers = []string{"qwen3.8:", "qwen4"}

// describeModel is the model that describes attached pictures and looks at what Chimera made
// (CHIMERA_DESCRIBE_MODEL tries another).
func (a *App) describeModel() (ModelInfo, bool) {
	if name := os.Getenv("CHIMERA_DESCRIBE_MODEL"); name != "" {
		return a.visionModel(name)
	}
	for _, name := range lookers {
		if m, ok := a.visionModel(name); ok {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// roomFor is the memory a model of size bytes on disk needs: loaded, it takes some more.
func roomFor(size int64) int64 { return size + size/4 + 4<<30 }

// roomBeside says whether a model of size bytes fits in memory beside what's running
// now, and if not, why.
func roomBeside(size int64, free int64, known bool) (bool, string) {
	if !known {
		return false, "how much memory is free can't be told on this computer"
	}
	need := roomFor(size)
	if free >= need {
		return true, ""
	}
	return false, fmt.Sprintf("it needs about %s and %s is free", humanBytes(need), humanBytes(free))
}

// freeMemoryNow is how much memory could be had without pushing anything out: what's
// free, plus caches the system can drop (a variable, for tests).
var freeMemoryNow = freeMemory

func freeMemory() (int64, bool) {
	switch runtime.GOOS {
	case "darwin":
		out := runOut(5*time.Second, "/usr/bin/vm_stat")
		return vmStatFree(out)
	case "linux":
		b, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return 0, false
		}
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemAvailable:" {
				if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil {
					return kb << 10, true
				}
			}
		}
	}
	return 0, false
}

// freeBesideEngineNow is how much memory a model could have beside a running engine without
// taking any of the engine's (a variable, for tests). On a Mac only free, speculative and
// purgeable pages count. The inactive pages freeMemoryNow also counts are mostly the engine's
// own: InferSSD sizes its expert cache to what is free when it starts, and pages of that cache
// go inactive between uses. A model loaded on them pushes the cache into the compressor and
// swap, and the engine's next prompt and tokens wait while it comes back (Nov 30: each look
// with qwen3.8:27b beside Qwen3.8 Flash Next took the engine from 70 to 16 GB resident, the
// next prompt 13-15 s longer, and swap up 10-12 GB).
var freeBesideEngineNow = freeBesideEngine

func freeBesideEngine() (int64, bool) {
	if runtime.GOOS == "darwin" {
		return vmStatBesideEngine(runOut(5*time.Second, "/usr/bin/vm_stat"))
	}
	return freeMemory()
}

// vmStatBesideEngine reads macOS's vm_stat for a model beside a running engine: free,
// speculative and purgeable pages, not inactive ones (freeBesideEngineNow says why). vm_stat
// prints "Pages free" without the speculative ones, so the three don't overlap.
func vmStatBesideEngine(out string) (int64, bool) {
	return vmStatPages(out, "Pages free", "Pages speculative", "Pages purgeable")
}

// roomBesideEngines says whether a model of size bytes can load now beside the engines running
// here, and if not, why. While one is starting there's no room: what's free then is what its
// cache is about to take (InferSSD sizes and commits it as it loads). Otherwise only free,
// speculative and purgeable pages count (freeBesideEngineNow).
func (a *App) roomBesideEngines(size int64) (bool, string) {
	if name := a.engines.Starting(); name != "" {
		return false, name + " is starting, and its cache is about to take the memory that's free"
	}
	free, known := freeBesideEngineNow()
	if ok, _ := roomBeside(size, free, known); !ok && a.comfy.LetGo(nil) { // Chimera's own ComfyUI held some, idle (comfy.go)
		free, known = freeBesideEngineNow()
	}
	return roomBeside(size, free, known)
}

// roomToLoad says whether a model of size bytes can load now: beside a running engine as
// roomBesideEngines says, else by the usual reading (freeMemoryNow).
func (a *App) roomToLoad(size int64) (bool, string) {
	if a.engines.AnyRunning() {
		return a.roomBesideEngines(size)
	}
	free, known := freeMemoryNow()
	if ok, _ := roomBeside(size, free, known); !ok && a.comfy.LetGo(nil) {
		free, known = freeMemoryNow()
	}
	return roomBeside(size, free, known)
}

// vmStatFree reads macOS's vm_stat: free, inactive, speculative and purgeable pages.
func vmStatFree(out string) (int64, bool) {
	return vmStatPages(out, "Pages free", "Pages inactive", "Pages speculative", "Pages purgeable")
}

// vmStatPages adds up the bytes of the given kinds of pages in vm_stat's output.
func vmStatPages(out string, kinds ...string) (int64, bool) {
	page := int64(0)
	if i := strings.Index(out, "page size of "); i >= 0 {
		f := strings.Fields(out[i+len("page size of "):])
		if len(f) > 0 {
			page, _ = strconv.ParseInt(f[0], 10, 64)
		}
	}
	if page <= 0 {
		return 0, false
	}
	var pages int64
	got := 0
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		if slices.Contains(kinds, strings.TrimSpace(k)) {
			if n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), "."), 10, 64); err == nil {
				pages += n
				got++
			}
		}
	}
	if got == 0 {
		return 0, false
	}
	return pages * page, true
}

// visionCopy is a picture as the vision model gets it: at most describePx across, as a
// JPEG, with any see-through parts filled with a grey that stands out ("dark" or
// "light", or "" when there were none). tone is how light the picture is, measured
// ("" when it couldn't be). A file that can't be read here gives an error.
func visionCopy(ctx context.Context, full string, x fileFacts) (data []byte, filled, tone string, err error) {
	var small *image.NRGBA
	small, filled, tone, err = visionPicture(ctx, full, x)
	if errors.Is(err, errOnlyWebP) {
		// Ollama reads WebP itself; only its see-through parts come out black.
		b, rerr := readFile(full)
		if rerr != nil || len(b) > 32<<20 {
			return nil, "", "", errors.New("it can't be read here")
		}
		return b, "", "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 88}); err != nil {
		return nil, "", "", err
	}
	return buf.Bytes(), filled, tone, nil
}

// errOnlyWebP is a WebP that only sips could have read here, and didn't (or there's no sips).
var errOnlyWebP = errors.New("it can't be read here")

// visionPicture is a picture as both kinds of copy start (visionCopy, engineCopy): at most
// describePx across, turned the way a JPEG says, its see-through parts filled with a grey that
// stands out (filled: "dark" or "light", or "" when there were none), and how light it is.
func visionPicture(ctx context.Context, full string, x fileFacts) (small *image.NRGBA, filled, tone string, err error) {
	var img image.Image
	switch x.Format {
	case "PNG", "JPEG", "GIF":
		if x.Width*x.Height <= describePixMax {
			img, err = decodeFile(full)
		} else if img, err = sipsCopy(ctx, full, x); err != nil {
			return nil, "", "", errors.New("it's too big to look at here")
		}
	case "SVG":
		return nil, "", "", errors.New("an SVG's code goes with it instead")
	default:
		img, err = sipsCopy(ctx, full, x)
		if err != nil && x.Format == "WebP" {
			return nil, "", "", errOnlyWebP
		}
	}
	if err != nil {
		return nil, "", "", err
	}
	small = shrink(img, describePx)
	if x.Format == "JPEG" { // as a browser shows it: turned the way the camera said
		small = orient(small, exifOrientation(readHead(full, 64<<10)))
	}
	filled, tone = onGrey(small)
	return small, filled, tone, nil
}

// onGrey fills a picture's see-through parts with a grey it stands out on (dark behind light things, light behind dark
// ones; filled is "" when it has none), and says how light it is.
func onGrey(small *image.NRGBA) (filled, tone string) {
	lum, clear := lightness(small)
	switch {
	case lum < 0.38:
		tone = "dark"
	case lum > 0.62:
		tone = "light"
	default:
		tone = "mid-toned"
	}
	if clear {
		bg, word := color.NRGBA{R: 216, G: 216, B: 214, A: 255}, "light"
		if lum >= 0.5 {
			bg, word = color.NRGBA{R: 40, G: 40, B: 42, A: 255}, "dark"
		}
		fillBehind(small, bg)
		filled = word
	}
	return filled, tone
}

// engineCopy is a picture as an engine that sees gets it (Dec 1): visionPicture's copy, at
// most describePx across with its see-through parts on grey (the engine's server reads only
// a picture's colours, so they'd come out as whatever the file keeps there, often black),
// each side made the nearest multiple of 32 pixels (Qwen3-VL's 16-pixel patches, merged 2 ×
// 2: its server pads any other size with black bars, which the model then describes), as a
// JPEG. Never a WebP passed through as it is: the server reads only JPEG and PNG. w and h are
// the copy's size.
func engineCopy(ctx context.Context, full string, x fileFacts) (data []byte, w, h int, filled string, err error) {
	var small *image.NRGBA
	small, filled, _, err = visionPicture(ctx, full, x)
	if err != nil {
		return nil, 0, 0, "", err
	}
	b := small.Bounds()
	w, h = side32(b.Dx()), side32(b.Dy())
	if w != b.Dx() || h != b.Dy() {
		small = resample(small, w, h)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 88}); err != nil {
		return nil, 0, 0, "", err
	}
	return buf.Bytes(), w, h, filled, nil
}

// side32 is a side of an engine's copy: the nearest multiple of 32 pixels, at least 32 (a
// side of at most describePx stays within it).
func side32(n int) int { return max(32, int(math.Round(float64(n)/32))*32) }

// pictureTokens is about what a picture w × h pixels takes of an engine's window (Qwen3-VL): a
// token for each 32 × 32 pixels, at least 8 and at most limit (what its server is told one
// picture may take; 0: no limit), and 2 for the marks around it.
func pictureTokens(w, h, limit int) int {
	n := max(1, int(math.Round(float64(w)/32))) * max(1, int(math.Round(float64(h)/32)))
	n = max(n, 8)
	if limit > 0 {
		n = min(n, limit)
	}
	return n + 2
}

func decodeFile(full string) (image.Image, error) {
	f, err := openFile(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Its size first: a header can claim a size that would take all the memory to decode.
	c, _, err := image.DecodeConfig(f)
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width*c.Height > describePixMax {
		return nil, errors.New("it can't be read as a picture here")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, errors.New("it can't be read as a picture")
	}
	return img, nil
}

// orient turns a picture the way a JPEG's EXIF orientation (1 to 8) says to show it.
func orient(img *image.NRGBA, o int) *image.NRGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			sx, sy := x, y
			switch o {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			out.SetNRGBA(x, y, img.NRGBAAt(sx, sy))
		}
	}
	return out
}

// sipsPath is macOS's sips (a variable, for tests: a computer without it).
var sipsPath = "/usr/bin/sips"

// sipsCopy reads a picture Go can't (WebP, HEIC, TIFF, BMP…) with macOS's sips, as a
// PNG at most describePx across, never enlarged.
func sipsCopy(ctx context.Context, full string, x fileFacts) (image.Image, error) {
	return sipsCopyAt(ctx, full, x, describePx)
}

// sipsCopyAt is sipsCopy at most px across.
func sipsCopyAt(ctx context.Context, full string, x fileFacts, px int) (image.Image, error) {
	if runtime.GOOS != "darwin" || !fileExists(sipsPath) {
		return nil, errors.New("it can't be read here")
	}
	dir, err := os.MkdirTemp("", "chimera-look-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "copy.png")
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if full, err = forProgram(cctx, full, dir); err != nil {
		return nil, errors.New("it can't be read here")
	}
	// sips also enlarges, so it's told the most only when the picture is bigger: a size the facts
	// don't know (a TIFF's) is asked of sips first, and only one it can't say is taken as big.
	w, h := x.Width, x.Height
	if w == 0 || h == 0 {
		w, h = sipsSize(cctx, full)
	}
	args := []string{"-s", "format", "png"}
	if w == 0 || h == 0 || max(w, h) > px {
		args = append(args, "-Z", strconv.Itoa(px))
	}
	cmd := exec.CommandContext(cctx, sipsPath, append(args, full, "--out", out)...)
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return nil, errors.New("it can't be read here")
	}
	if st, err := os.Lstat(out); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("it can't be read here")
	}
	return decodeFile(out)
}

// sipsSize is a picture's size in pixels as sips reads it (0, 0 when it can't say).
func sipsSize(ctx context.Context, full string) (w, h int) {
	cmd := exec.CommandContext(ctx, sipsPath, "-g", "pixelWidth", "-g", "pixelHeight", full)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0
	}
	return sipsSaid(out)
}

// sipsSaid is the size in what sips says of a picture.
func sipsSaid(out []byte) (w, h int) {
	for _, l := range strings.Split(string(out), "\n") { // its path, then "  pixelWidth: 300"…
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if !ok || err != nil || n <= 0 {
			continue
		}
		switch k {
		case "pixelWidth":
			w = n
		case "pixelHeight":
			h = n
		}
	}
	return w, h
}

// shrink is img at most side pixels across, each pixel the average of the ones it
// covers (sampled when it covers many), see-through parts kept.
func shrink(img image.Image, side int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	scale := math.Max(1, float64(max(w, h))/float64(side))
	return resample(img, max(1, int(math.Round(float64(w)/scale))), max(1, int(math.Round(float64(h)/scale))))
}

// resample is img at nw × nh pixels: each pixel the average of the ones it covers (sampled
// when it covers many), or the nearest one where it's made larger; see-through parts kept.
func resample(img image.Image, nw, nh int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	if w <= 0 || h <= 0 {
		return out
	}
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		sy := max(1, (y1-y0)/4)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			sx := max(1, (x1-x0)/4)
			var r, g, bl, a, n uint64
			for yy := y0; yy < y1; yy += sy {
				for xx := x0; xx < x1; xx += sx {
					cr, cg, cb, ca := img.At(b.Min.X+xx, b.Min.Y+yy).RGBA() // alpha-premultiplied
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			if a == 0 {
				continue
			}
			out.SetNRGBA(x, y, color.NRGBA{R: uint8(r * 255 / a), G: uint8(g * 255 / a), B: uint8(bl * 255 / a), A: uint8(a / n >> 8)})
		}
	}
	return out
}

// lightness is how light a picture's visible parts are (0 black, 1 white), and
// whether any of it is see-through.
func lightness(img *image.NRGBA) (float64, bool) {
	var sum, weight float64
	clear := 0
	px := img.Pix
	for i := 0; i+3 < len(px); i += 4 {
		a := float64(px[i+3]) / 255
		if px[i+3] < 250 {
			clear++
		}
		sum += a * (0.2126*float64(px[i]) + 0.7152*float64(px[i+1]) + 0.0722*float64(px[i+2])) / 255
		weight += a
	}
	n := len(px) / 4
	if weight == 0 {
		return 0, n > 0
	}
	return sum / weight, clear*200 >= n // see-through in at least half a percent of it
}

// fillBehind puts the picture on bg.
func fillBehind(img *image.NRGBA, bg color.NRGBA) {
	px := img.Pix
	for i := 0; i+3 < len(px); i += 4 {
		a := uint32(px[i+3])
		for c, v := range []uint8{bg.R, bg.G, bg.B} {
			px[i+c] = uint8((uint32(px[i+c])*a + uint32(v)*(255-a)) / 255)
		}
		px[i+3] = 255
	}
}

// askDescribe asks the vision model about one picture (data: a JPEG, or a WebP as it is).
func askDescribe(ctx context.Context, client *OllamaClient, model string, data []byte, filled string) (describeAnswer, error) {
	var ans describeAnswer
	prompt := describePrompt
	if filled != "" {
		prompt += fmt.Sprintf(describeFilled, filled)
	}
	reply, err := client.ChatImage(ctx, model, describeSystem, prompt, data, describeFormat)
	if err != nil {
		return ans, err
	}
	if err := json.Unmarshal([]byte(reply), &ans); err != nil {
		return ans, errors.New("its answer wasn't readable")
	}
	if strings.TrimSpace(ans.Shows) == "" {
		return ans, errors.New("it said nothing about it")
	}
	return ans, nil
}

// askDescribeDetail asks the vision model to describe one picture in detail (data as for
// askDescribe), for a message that asks for something made like it.
func askDescribeDetail(ctx context.Context, client *OllamaClient, model string, data []byte, filled string) (describeDetailAnswer, error) {
	var ans describeDetailAnswer
	prompt := describeDetailPrompt
	if filled != "" {
		prompt += fmt.Sprintf(describeFilled, filled)
	}
	reply, err := client.ChatImageN(ctx, model, describeDetailSystem, prompt, data, describeDetailFormat, describeDetailTokens)
	if err != nil {
		return ans, err
	}
	if err := json.Unmarshal([]byte(reply), &ans); err != nil {
		return ans, errors.New("its answer wasn't readable") // cut off at describeDetailTokens, say
	}
	if strings.TrimSpace(ans.Subject) == "" || detailText(ans) == "" {
		return ans, errors.New("it said nothing about it")
	}
	return ans, nil
}

// asksForLikeness says whether a message's words ask for something made like what its pictures
// show: recreated, modelled, designed, copied or matched, or built in 3D (three.js, Blender, a
// 3D model), where the picture is what to follow. Then they're described in detail. A picture
// a page will use isn't ("build a website with this as its hero picture"), nor one asked about
// ("what's in this photo?"), nor "like" as in liking ("I'd like this page darker").
func asksForLikeness(words string) bool {
	s := strings.Join(strings.Fields(strings.ToLower(strings.NewReplacer("’", "'", "‘", "'").Replace(words))), " ")
	for _, re := range likenessRes {
		if re.MatchString(s) {
			return true
		}
	}
	for _, re := range likeRes {
		for _, m := range re.FindAllStringIndex(s, -1) {
			before := strings.Fields(s[:m[0]])
			if len(before) == 0 || !liker(before[len(before)-1]) {
				return true
			}
		}
	}
	return false
}

// The words that ask for a likeness, said in lowercase on one line.
var likenessRes = []*regexp.Regexp{
	// making it again
	regexp.MustCompile(`\b(?:re-?creat|replicat|reproduc|remak|imitat|mimic|emulat|resembl|vectori[sz])\w*|\bclon(?:e|es|ed|ing)\b`),
	// looking like it: "make it look more like the photo", "this is what it should look like"
	regexp.MustCompile(`\b(?:look|looks|looking|looked|appear|appears)(?: \w+){0,2} like\b`),
	// matching it, copying its look, the same as it, like it in some way
	regexp.MustCompile(`\b(?:match|matches|matching|matched) (?:this|that|these|those|it|them|the|its|my|your)\b`),
	regexp.MustCompile(`\bcop(?:y|ies|ying|ied) (?:the |this |that |its |their )?(?:look|style|design|shape|layout|colou?rs?|proportions|details?)\b`),
	regexp.MustCompile(`\b(?:copy|replica|clone|recreation|reproduction|rendition|version|model|mock-?up|likeness|look-?alike) of (?:this|that|these|those|it|them)\b`),
	regexp.MustCompile(`\bsame as (?:in )?(?:this|that|these|those|the|my|your|it|them)\b|\bexactly the same\b|\bidentical\b|\bspitting image\b|\bsimilar\b|\bas close as (?:possible|you can)\b`),
	regexp.MustCompile(`\b(?:based|modell?ed|designed|patterned) (?:on|off|after) (?:this|that|these|those|the|my|your|it|them)\b|\binspired by\b|\b(?:true|faithful|accurate) to\b`),
	regexp.MustCompile(`\bin the style of\b|\b(?:as|for) (?:a |the |my |your )?(?:visual )?reference\b|\breference (?:photo|picture|image|pic|shot|render|sheet|drawing)s?\b`),
	// asking for it in detail: "view this screenshot; then describe it in detail"
	regexp.MustCompile(`\bin (?:great |more |full |fine )?detail\b`),
	regexp.MustCompile(`\bcloser to (?:this|that|the|my|your)(?: \w+){0,2} (?:photo|picture|image|pic|reference|original|real (?:thing|one))\b`),
	// drawing it, or making what's in it: "build the car in this picture", "a site from this screenshot"
	regexp.MustCompile(`\b(?:draw|paint|sketch|illustrate|trace|sculpt) (?:this|that|these|those|it|them)\b|\b(?:as|in|into) (?:an? )?(?:svg|vector)\b`),
	regexp.MustCompile(`\b(?:build|make|create|design|model|sculpt|draw|paint|code|render)\b(?: \S+){0,4} in (?:this|that|these|those|the|my|your)(?: \S+)? (?:photo|picture|image|pic|screenshot|render|drawing|sketch)s?\b`),
	regexp.MustCompile(`\b(?:build|make|create|design|code)\b(?: \S+){0,4} (?:from|off|after) (?:this|that|these|those|the|my|your)(?: \S+)? (?:screenshot|mock-?up|wireframe|design|sketch|drawing|blueprint|layout|template)s?\b`),
	regexp.MustCompile(`\b(?:build|make|create|design|model|code)\b(?: \S+){0,2} (?:one|some|a pair) of (?:these|those|them)\b`),
	// in 3D: three.js, Blender, a 3D model (not "3D printing")
	regexp.MustCompile(`\b(?:three\.?js|three js|webgl|blender|babylon(?:\.?js)?|unreal engine|godot)\b|\bin 3d\b|\b3d (?:model|models|modell?ing|scene|version|replica|copy|asset|object|print|render|mesh|game)\b`),
	regexp.MustCompile(`\bmodel (?:it|this|that|these|those|them|one)\b|\bmodell?(?:ed|ing)\b|\b(?:sculpt\w*|low[- ]?poly|voxel\w*|mesh|meshes|gltf|glb|cad)\b`),
}

// "like this", "like the attached photo": a likeness unless the word before says liking it.
var likeRes = []*regexp.Regexp{
	regexp.MustCompile(`\blike (?:this|that|these|those)\b`),
	regexp.MustCompile(`\blike (?:the|my|your|its|their|in the|on the|in my|in this|in that)(?: \S+){0,2} (?:photo|picture|image|pic|screenshot|shot|reference|ref|render|drawing|sketch|example|original|attachment|one|ones|design|model|version)s?\b`),
}

// liker is a word before "like" that makes it liking: "I'd like this", "do you like this?".
func liker(w string) bool {
	w = strings.Trim(w, `,.;:!?"()`)
	switch w {
	case "i", "we", "you", "they", "he", "she", "would", "do", "does", "did", "don't", "doesn't", "didn't",
		"really", "also", "still", "to", "might", "may", "will", "won't", "feel", "feels", "felt", "u", "ya":
		return true
	}
	return strings.HasSuffix(w, "'d")
}

// detailLine sums a description in detail up as a line, as showsLine writes one (the tone
// measured when it was), with no words and no room for a heading: those are in the detail, or
// not asked.
func detailLine(ans describeDetailAnswer, tone string) string {
	return showsLine(describeAnswer{Shows: ans.Subject, Kind: ans.Kind}, tone)
}

// detailText is a description in detail as the model is told it, a part to a line:
//
//	View: …
//	Parts:
//	- …
//	Proportions: …
//	Colours (the hex codes are estimates):
//	- …
//	Materials and finish: …
//	Writing on it: …
//	Not seen from here: …
//	Background and light: …
//
// A list's item said twice goes once, and the whole is kept to describeDetailChars, ending at a
// line ("" when it says nothing).
func detailText(ans describeDetailAnswer) string {
	var lines []string
	say := func(head, s string, n int) {
		if s = strings.TrimSuffix(shortLine(s, n), "."); s != "" {
			if !strings.HasSuffix(s, "…") {
				s += "."
			}
			lines = append(lines, head+": "+upperFirst(s))
		}
	}
	list := func(head string, items []string, most int) {
		seen := map[string]bool{}
		var out []string
		for _, it := range items {
			it = strings.TrimLeft(strings.TrimSuffix(shortLine(it, 240), "."), "-•* ")
			if it == "" || seen[strings.ToLower(it)] || len(out) == most {
				continue
			}
			seen[strings.ToLower(it)] = true
			out = append(out, "- "+it)
		}
		if len(out) > 0 {
			lines = append(append(lines, head+":"), out...)
		}
	}
	say("View", ans.View, 700)
	list("Parts", ans.Parts, 30)
	say("Proportions", ans.Proportions, 600)
	list("Colours (the hex codes are estimates)", ans.Colours, 12)
	say("Materials and finish", ans.Materials, 600)
	if w := shortLine(ans.Words, 300); strings.Trim(w, `"' .`) != "" && !strings.EqualFold(strings.Trim(w, `"' .`), "none") {
		lines = append(lines, "Writing on it: "+w)
	}
	say("Not seen from here", ans.Hidden, 600)
	say("Background and light", ans.Setting, 500)
	out := ""
	for _, l := range lines {
		if len(out)+len(l)+1 > describeDetailChars {
			out += "\n…"
			break
		}
		if out != "" {
			out += "\n"
		}
		out += l
	}
	return out
}

// showsLine is what the model is told a picture shows: "photo, light: a branch
// building under a blue sky; the words "ACME Rentals"; room for a heading: the sky at
// the top". tone, when measured, is used over the model's.
func showsLine(ans describeAnswer, tone string) string {
	kind := strings.TrimSpace(ans.Kind)
	switch kind {
	case "photo", "cut-out", "logo", "illustration", "render", "screenshot", "icon", "pattern":
	default:
		kind = "picture"
	}
	if tone == "" {
		switch t := strings.TrimSpace(ans.Tone); t {
		case "light", "dark":
			tone = t
		case "mixed":
			tone = "light and dark"
		}
	}
	head := kind
	if tone != "" {
		head += ", " + tone
	}
	line := head + ": " + strings.TrimSuffix(shortLine(ans.Shows, 200), ".")
	if w := strings.Trim(shortLine(ans.Words, 120), `"' `); w != "" && !strings.EqualFold(w, "none") {
		line += fmt.Sprintf("; the words %q", w)
	}
	if s := strings.TrimSuffix(shortLine(ans.TextSpace, 100), "."); s != "" {
		if strings.EqualFold(s, "nowhere") || strings.EqualFold(s, "none") {
			line += "; no room for a heading on it"
		} else {
			line += "; room for a heading: " + lowerFirstWord(s)
		}
	}
	return line
}

// shortLine is s on one line, at most n characters, cut at a word.
func shortLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		cut := string(r[:n])
		if i := strings.LastIndex(cut, " "); i > n/2 {
			cut = cut[:i]
		}
		s = strings.TrimRight(cut, ",;:") + "…"
	}
	return s
}

func lowerFirstWord(s string) string {
	r := []rune(s)
	if len(r) > 1 && r[0] >= 'A' && r[0] <= 'Z' && !(r[1] >= 'A' && r[1] <= 'Z') {
		r[0] += 'a' - 'A'
	}
	return string(r)
}
