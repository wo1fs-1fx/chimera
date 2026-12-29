package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the page draws of the big models, checked with Node on what it really gets (testdata/web_big_models_test.js).
func TestThePageShowsTheBigModels(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	view := func(sys SysInfo, why, engines string) BigModelsView {
		dir := t.TempDir()
		if engines != "" {
			if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(engines), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		ssd := newFakeSSD(t, t.TempDir())
		ssd.why = why
		a := bigApp(t, dir, ssd)
		a.sys = sys
		return a.bigs.View()
	}
	mac := func(chip string, ram float64) SysInfo {
		return SysInfo{OS: "macOS", OSVersion: "26.2", Chip: chip, Arch: "arm64", RAMGB: ram}
	}
	b, err := json.Marshal(map[string]BigModelsView{
		"mac8":  view(mac("Apple M2", 8), "", ""),
		"mac24": view(mac("Apple M4 Pro", 24), "", ""),
		"mac96": view(mac("Apple M3 Ultra", 96), "", ""),
		"cant":  view(mac("Apple M1", 16), "Needs macOS 15 or newer", ""),
		"theirs": view(mac("Apple M4 Pro", 24), "",
			`[{"id":"flash","name":"My <b>quick</b> one","command":["/nowhere/run"],"port":8081,"model_paths":["/nowhere/Qwen3.8-Flash-Next-IQ4_XS/a.gguf"]}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "views.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_big_models_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

// A person's way through it, in a real (hidden) browser and with real clicks: Download, Stop, Go on, a first answer,
// Remove, a drive to pick, and a model's file of their own.
func TestAPersonGetsABigModel(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	quickBig(t)
	t.Setenv("HOME", t.TempDir())
	h, dir := newBigHub(t), t.TempDir()
	first, second := h.offerOf("first-1b", "First 1B", 300, 3_000_000, 300_000), h.offerOf("second-2b", "Second 2B", 310, 600_000, 90_000)
	theseOffers(t, first, second)
	h.hold.Store(2_000_000)
	dlStall, bigQuietAfter = bigTestMost, bigTestMost // meanwhile the page doesn't say that it waits for the internet
	ssd := newFakeSSD(t, t.TempDir())
	a := bigApp(t, dir, ssd)
	srv := httptest.NewServer(a.routes())
	defer func() { srv.CloseClientConnections(); srv.Close() }()
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true`)

	// Models → Browse → Download, and yes.
	p.press(`.modes [data-view="models"]`)
	p.press(`[data-mtab="browse"]`)
	card := func(id string) string { return `#bigs .cat:has([data-big-id="` + id + `"])` }
	p.press(card("first-1b") + ` [data-big="get"]`)
	if q := p.asked(); !strings.HasPrefix(q, "Download First 1B? It takes 3 MB on this computer's drive, which has ") || !strings.HasSuffix(q, " free. You can keep using Chimera meanwhile, and it goes on after a restart.") {
		t.Errorf("it asked %q", q)
	}
	p.until(card("first-1b")+" .big-line", regexp.MustCompile(`^[0-9.]+ MB of 3 MB( at [0-9.]+ [KM]B/s, about a minute to go)?$`))
	p.untilTrue(`document.querySelector("#bigs .big .pull-bar span").getBoundingClientRect().width > 0`, "its bar moves")

	// Stop keeps what came; Go on picks it up, also from the list of what's here.
	p.press(card("first-1b") + ` [data-big="stop"]`)
	p.until(card("first-1b")+" .big-line", regexp.MustCompile(`^Stopped at [0-9]+ MB of 3 MB\. Go on picks it up from there\.$`))
	p.press(`[data-mtab="mine"]`)
	p.until("#owned .own.big .sub", regexp.MustCompile(`^Big model · stopped$`))
	h.hold.Store(0)
	p.press(`#owned [data-big="on"]`)
	p.until("#toast", regexp.MustCompile(`^First 1B is here\. Pick it in a chat, and it starts with your first message\.$`))
	p.until("#owned .own .sub", regexp.MustCompile(`^Run from this computer's drive · stopped · 32K window`))
	p.press(`[data-mtab="browse"]`)
	p.until("#bigs .cat .have", regexp.MustCompile(`^Installed$`))

	// In the picker like any other, and the first message starts it.
	p.press(`.modes [data-view="chat"]`)
	if got := p.eval(`(()=>{const s=document.querySelector("#sel-model");s.value="engine:first-1b";s.dispatchEvent(new Event("change",{bubbles:true}));return s.value+" "+s.selectedOptions[0].textContent})()`); !strings.HasPrefix(got, "engine:first-1b First 1B") {
		t.Fatalf("the picker: %q", got)
	}
	p.eval(`document.querySelector("#prompt").focus()`)
	p.write("hi")
	p.key("Enter")
	p.until("#messages .msg.assistant .body", regexp.MustCompile(`\S`))
	p.untilTrue(`(S.engines || []).some((e) => e.id === "first-1b" && e.status === "ready" && !e.busy)`, "done with its answer")

	// Remove: it runs, so it's stopped first.
	p.press(`.modes [data-view="models"]`)
	p.press(`[data-mtab="mine"]`)
	p.press(`#owned [data-big="remove"]`)
	if q := p.asked(); q != "Remove First 1B from this computer? Its 3 MB on disk is freed for good. You can download it again from Browse.\n\nIt's running now, so it's stopped first." {
		t.Errorf("it asked %q", q)
	}
	p.until("#toast", regexp.MustCompile(`^Removed First 1B: 3 MB is free again$`))
	if got := inFolder(t, filepath.Join(dir, "models")); len(got) != 0 {
		t.Errorf("left: %q", got)
	}

	// Another drive that could take it: which one is asked, and it goes there.
	mount, _ := aDrive(t, "Fast One")
	p.press(`[data-mtab="browse"]`)
	p.press(card("second-2b") + ` [data-big="get"]`)
	p.until(".drv-dialog h2", regexp.MustCompile(`^Where should Second 2B go\?$`))
	p.press(`.drv-dialog .big-place:nth-of-type(2)`)
	p.press(`.drv-dialog [data-dlg="ok"]`)
	p.until("#toast", regexp.MustCompile(`^Second 2B is here\.`))
	hasAll(t, h, second, filepath.Join(mount, "Second 2B"))

	// A file of their own: a wrong one is told apart, a right one is used where it is.
	own := filepath.Join(t.TempDir(), "Kolibri-90B-Q4_K_M.gguf")
	if err := os.WriteFile(own, []byte("not a model"), 0o644); err != nil {
		t.Fatal(err)
	}
	add := func(path string) {
		p.eval(`document.querySelector("#big-path").focus()`)
		p.write(path)
		p.press("#big-add")
	}
	add(own)
	p.until("#big-said", regexp.MustCompile(`^InferSSD can't read this file\. It may be made for another program, or cut short\.$`))
	testGGUF(t, own, "qwen4exp", "Kolibri 90B", "90B", 131072, 0, 0, []testTensor{{"blk.0.ffn_up_exps.weight", 64}})
	ssd.mu.Lock()
	ssd.facts[filepath.Base(own)] = ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 2e9, Experts: 50e9, PerToken: 1e9, Thinking: []string{"off", "high"}}
	ssd.mu.Unlock()
	p.press("#big-add")
	p.until("#toast", regexp.MustCompile(`^Kolibri 90B is here\.`))
	p.press(`[data-mtab="mine"]`)
	p.until("#owned", regexp.MustCompile(`Kolibri 90B\s*Your file, run from this computer's drive`))
	if errs := p.errors(); errs != "" {
		t.Errorf("the page's own errors: %s", errs)
	}
}

// And with a model's page on Hugging Face: its card comes under the form, another build can be picked, and Download gets
// the one on the card.
func TestAPersonAddsAModelFromItsPage(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	quickLooks(t)
	t.Setenv("HOME", t.TempDir())
	h, dir, ssd := newBigHub(t), t.TempDir(), newFakeSSD(t, t.TempDir())
	theseOffers(t, h.offerOf("first-1b", "First 1B", 300, 300_000, 90_000))
	var quick, slow []bigFileSpec
	for i := range 2 {
		quick = append(quick, h.put(kolibriPage, fmt.Sprintf("Kolibri-90B-IQ2_S-%05d-of-00002.gguf", i+1), ggufBytes(t, "qwen4exp", i, 2, nil, testTensor{"blk.0.ffn_up_exps.weight", 100_000}), 0))
		slow = append(slow, h.put(kolibriPage, fmt.Sprintf("Kolibri-90B-Q4_K_M-%05d-of-00002.gguf", i+1), ggufBytes(t, "qwen4exp", i, 2, nil, testTensor{"blk.0.ffn_up_exps.weight", 200_000}), 0))
	}
	h.lists(map[string]hfPage{kolibriPage: {map[string]any{"cardData": map[string]any{"license": "apache-2.0"}}, slices.Concat(quick, slow)}})
	ssd.facts[quick[0].SaveAs] = ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 2e9, Experts: 24e9, PerToken: 5e8, Thinking: []string{"off", "high"}}
	ssd.facts[slow[0].SaveAs] = ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 4e9, Experts: 90e9, PerToken: 45e8, Thinking: []string{"off", "high"}}
	a := bigApp(t, dir, ssd)
	srv := httptest.NewServer(a.routes())
	defer func() { srv.CloseClientConnections(); srv.Close() }()
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true`)
	p.press(`.modes [data-view="models"]`)
	p.press(`[data-mtab="browse"]`)

	p.press("#big-path")
	p.write("huggingface.co/acme/Not-There")
	p.key("Enter")
	p.until("#big-said", regexp.MustCompile(`^There's no such page on Hugging Face, or it wants you to sign in first\.$`))
	p.eval(`document.querySelector("#big-path").select()`)
	p.write("https://huggingface.co/" + kolibriPage)
	p.until("#big-said", regexp.MustCompile(`^$`))
	p.press("#big-add")
	p.until("#big-look .cname", regexp.MustCompile(`(?s)^Kolibri 90B\s+Takes 1 MB on your drive and up to 12 GB of memory while it runs, and writes about 23 words a second here\.\s+Apache 2\.0\s+Build`))
	pick := func(build string) {
		p.eval(`(()=>{const s=document.querySelector("[data-big-build]");s.value="` + build + `";s.dispatchEvent(new Event("change",{bubbles:true}))})()`)
	}
	if got := p.eval(`[...document.querySelectorAll("[data-big-build] option")].map((o) => o.value + (o.selected ? "*" : "")).join(" ")`); got != "IQ2_S* Q4_K_M" {
		t.Errorf("its builds: %q", got)
	}
	pick("Q4_K_M")
	p.until("#big-look .cfit", regexp.MustCompile(`^Slow here\s+fine for work you leave running$`))
	pick("IQ2_S")
	p.until("#big-look .cfit", regexp.MustCompile(`^Fits well`))
	h.anew()
	h.hold.Store(50_000)
	p.press(`#big-look [data-big="get"]`)
	if q := p.asked(); !strings.HasPrefix(q, "Download Kolibri 90B? It takes ") {
		t.Errorf("it asked %q", q)
	}
	p.until("#big-look .big-line", regexp.MustCompile(`\S`))
	h.hold.Store(0)
	p.until("#toast", regexp.MustCompile(`^Kolibri 90B is here\.`))
	p.until("#big-look .have", regexp.MustCompile(`^Installed$`))
	hasAll(t, h, bigOffer{Builds: []bigBuild{{Files: quick}}}, filepath.Join(dir, "models", "Kolibri 90B"))
	p.press(`[data-mtab="mine"]`)
	p.press(`#owned [data-big="remove"]`)
	if q := p.asked(); !strings.HasSuffix(q, " is freed for good. You can download it again from its page, huggingface.co/"+kolibriPage+".") {
		t.Errorf("it asked %q", q)
	}
	p.until("#toast", regexp.MustCompile(`^Removed Kolibri 90B`))
	// On a phone's width nothing sticks out.
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 800, "deviceScaleFactor": 2, "mobile": false})
	p.press(`[data-mtab="browse"]`)
	p.press(`#big-look [data-big="get"]`) // the card is still there, and it can come again
	p.asked()
	if over := p.eval(`document.documentElement.scrollWidth - innerWidth`); over != "0" {
		t.Errorf("%s pixels stick out", over)
	}
	p.until("#toast", regexp.MustCompile(`^Kolibri 90B is here\.`))
	if errs := p.errors(); errs != "" {
		t.Errorf("the page's own errors: %s", errs)
	}
}

// aPage is Chimera's page in a hidden browser, with a hand that presses what's there.
type aPage struct {
	t   *testing.T
	ctx context.Context
	cc  *cdpConn

	mu     sync.Mutex
	asks   []string // what its confirm() said: each is answered yes
	thrown []string
}

func openPage(t *testing.T, url string, extra ...string) *aPage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	h, err := startHeadless(ctx, chromePath(), 1440, 900, extra...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stop)
	ws, err := h.pageSocket(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := cdpDial(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cc.close() })
	p := &aPage{t: t, ctx: ctx, cc: cc}
	go func() {
		for m := range cc.events {
			var v struct {
				Message string `json:"message"`
			}
			switch m.Method {
			case "Runtime.exceptionThrown":
				p.mu.Lock()
				p.thrown = append(p.thrown, string(m.Params))
				p.mu.Unlock()
			case "Page.javascriptDialogOpening":
				_ = json.Unmarshal(m.Params, &v)
				p.mu.Lock()
				p.asks = append(p.asks, v.Message)
				p.mu.Unlock()
				go func() { _, _ = cc.call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": true}) }()
			}
		}
	}()
	p.call("Page.enable", nil)
	p.call("Runtime.enable", nil)
	p.call("Page.navigate", map[string]any{"url": url})
	p.untilTrue(`typeof S !== "undefined" && !!S && document.readyState === "complete"`, "loaded")
	return p
}

func (p *aPage) call(method string, params map[string]any) json.RawMessage {
	p.t.Helper()
	res, err := p.cc.call(p.ctx, method, params)
	if err != nil {
		p.t.Fatalf("%s: %v\n%s", method, err, p.errors())
	}
	return res
}

// eval is an expression's value, as words.
func (p *aPage) eval(expr string) string {
	p.t.Helper()
	var v struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		Exception any `json:"exceptionDetails"`
	}
	_ = json.Unmarshal(p.call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}), &v)
	if v.Exception != nil {
		p.t.Fatalf("%s: %v", expr, v.Exception)
	}
	return fmt.Sprint(v.Result.Value)
}

func (p *aPage) untilTrue(expr, what string) {
	p.t.Helper()
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if p.eval("String(!!("+expr+"))") == "true" {
			return
		}
	}
	p.t.Fatalf("the page isn't %s\n%s", what, p.errors())
}

// until waits until the words of the first element of that kind are as wanted.
func (p *aPage) until(sel string, want *regexp.Regexp) {
	p.t.Helper()
	s, _ := json.Marshal(sel)
	var got string
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got = strings.TrimSpace(p.eval(`(document.querySelector(` + string(s) + `) || {}).innerText || ""`)); want.MatchString(got) {
			return
		}
	}
	p.t.Fatalf("%s says %q, want %s\n%s", sel, got, want, p.errors())
}

// press clicks what's there with the mouse, once it's there and nothing lies over it.
func (p *aPage) press(sel string) {
	p.t.Helper()
	s, _ := json.Marshal(sel)
	var at struct{ X, Y float64 }
	for end := time.Now().Add(bigTestMost); ; time.Sleep(20 * time.Millisecond) {
		got := p.eval(`(()=>{const e=document.querySelector(` + string(s) + `);if(!e||e.disabled)return "";e.scrollIntoView({block:"center"});const r=e.getBoundingClientRect(),x=r.x+r.width/2,y=r.y+r.height/2,o=document.elementFromPoint(x,y);return r.width&&o&&(e.contains(o)||o.contains(e))?JSON.stringify({x,y}):""})()`)
		if json.Unmarshal([]byte(got), &at) == nil {
			break
		}
		if time.Now().After(end) {
			p.t.Fatalf("nothing to press at %s\n%s", sel, p.errors())
		}
	}
	for _, kind := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		m := map[string]any{"type": kind, "x": at.X, "y": at.Y}
		if kind != "mouseMoved" {
			m["button"], m["clickCount"] = "left", 1
		}
		p.call("Input.dispatchMouseEvent", m)
	}
}

func (p *aPage) write(words string) {
	p.t.Helper()
	p.call("Input.insertText", map[string]any{"text": words})
}

func (p *aPage) key(name string) {
	p.t.Helper()
	for _, kind := range []string{"keyDown", "keyUp"} {
		m := map[string]any{"type": kind, "key": name, "code": name}
		if name == "Enter" {
			m["windowsVirtualKeyCode"] = 13
			if kind == "keyDown" {
				m["text"] = "\r"
			}
		}
		p.call("Input.dispatchKeyEvent", m)
	}
}

// asked is what the page has just asked the person, who said yes.
func (p *aPage) asked() string {
	p.t.Helper()
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		p.mu.Lock()
		if n := len(p.asks); n > 0 {
			q := p.asks[n-1]
			p.asks = nil
			p.mu.Unlock()
			return q
		}
		p.mu.Unlock()
	}
	p.t.Fatalf("it asked nothing\n%s", p.errors())
	return ""
}

func (p *aPage) errors() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.thrown, "\n")
}
