package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The hidden Chromes a pixel game is tried in (hydra_game.go): every piece alone, then the whole game, played by the robot.
// What's tried was written by a model, so it runs as the chat shows pages, sandboxed on an origin of its own (pageRig,
// skills_check.go), and reaches nothing but its own folder. No more than four are open at once, for all games together;
// each is closed when what it's for is done, at Stop, and when Chimera quits (chromes.go). They use the processor, not the
// graphics chip: a model has that.

const gameChromes = 4

// gameGate has a place for each.
var gameGate = make(chan struct{}, gameChromes)

// gameTab is a hidden Chrome with a page of a game's folder in it.
type gameTab struct {
	ctx context.Context
	rig *pageRig
	log *pageLog
	dir string
}

// gameHangs is what a page ends with that never answers: a loop without an end, and where it was.
type gameHangs struct{ where string }

func (h *gameHangs) Error() string { return "it never comes to an end: " + h.where }

// errNoChrome is when there's none on this computer.
var errNoChrome = errors.New("there's no Chrome here to try it in")

// gameTabIn opens one for the folder. With wait it waits for a free place, else it's nil when there's none.
func gameTabIn(ctx context.Context, dir string, wait bool) (*gameTab, error) {
	if chromePath() == "" {
		return nil, errNoChrome
	}
	select {
	case gameGate <- struct{}{}:
	default:
		if !wait {
			return nil, nil
		}
		select {
		case gameGate <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	why := ""
	for try := range 3 { // one that doesn't come up must not cost a piece that's written
		if try > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
		if ctx.Err() != nil {
			break
		}
		// Held: it's kept off the internet. The second switch takes the place of the one that lets code libraries through.
		start, over := context.WithTimeout(ctx, 40*time.Second)
		rig, no := startPageRig(start, true, "--disable-gpu", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1")
		over()
		if rig != nil {
			rig.play.Store(true) // a dialog is answered: it would hold the page
			rig.focus(ctx)
			return &gameTab{ctx: ctx, rig: rig, dir: dir}, nil
		}
		why = no
	}
	<-gameGate
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, errors.New(why)
}

func (t *gameTab) close() {
	if t == nil || t.rig == nil {
		return
	}
	t.rig.cur.Store(nil)
	t.rig.stop()
	t.rig = nil
	<-gameGate
}

// gameScreen is a window a page is looked at in.
type gameScreen struct {
	w, h, scale int
	phone       bool
}

var gameDesk = gameScreen{w: 960, h: 640, scale: 1}

const gameLoads = 12 * time.Second // a page has its few files from this computer: longer is a loop in one of them, or a computer with much else to do

// open loads a page of the folder.
func (t *gameTab) open(page string, scr gameScreen) error {
	cc := t.rig.cc
	base := fmt.Sprintf("http://127.0.0.1:%d/preview/%s/", t.rig.port, t.rig.pa.previews.addFile(page, t.dir))
	t.log = &pageLog{base: base, folder: t.dir, loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, held: true}
	t.rig.cur.Store(t.log)
	if _, err := cc.call(t.ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": scr.w, "height": scr.h, "deviceScaleFactor": scr.scale, "mobile": scr.phone}); err != nil {
		return err
	}
	if _, err := cc.call(t.ctx, "Emulation.setTouchEmulationEnabled", map[string]any{"enabled": scr.phone, "maxTouchPoints": 1 + 4*map[bool]int{true: 1}[scr.phone]}); err != nil {
		return err
	}
	if _, err := cc.call(t.ctx, "Page.navigate", map[string]any{"url": base + page}); err != nil {
		return err
	}
	for try := 1; ; try++ {
		select {
		case <-t.log.loaded:
		case <-t.ctx.Done():
			return t.ctx.Err()
		case <-time.After(gameLoads):
			if try < 4 && answers(t.ctx, t.rig.cc, gameLoads/4) { // it's only slow
				continue
			}
			return t.hangs()
		}
		break
	}
	for end := time.Now().Add(gameLoads); ; time.Sleep(20 * time.Millisecond) {
		ok := false
		if err := t.ask(`document.readyState === "complete" && location.href.includes("/preview/")`, gameLoads, &ok); err != nil {
			return err
		}
		if ok {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("the page didn't load")
		}
	}
}

// hangs stops a page that doesn't answer, and says where it was.
func (t *gameTab) hangs() error {
	where, stuck := t.log.halt(t.ctx, t.rig.cc)
	if t.ctx.Err() != nil {
		return t.ctx.Err()
	}
	if !stuck || t.log.silent.Load() {
		return errors.New(silentWords)
	}
	return &gameHangs{where}
}

// ask has the page work something out, and reads what comes back into into (nil: nobody wants it).
func (t *gameTab) ask(js string, most time.Duration, into any) error {
	ctx, cancel := context.WithTimeout(t.ctx, most)
	defer cancel()
	res, err := t.rig.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true})
	switch {
	case t.ctx.Err() != nil:
		return t.ctx.Err()
	case err != nil && ctx.Err() != nil:
		return t.hangs()
	case err != nil:
		return err
	}
	var v struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &v); err != nil {
		return err
	}
	if v.Exception != nil {
		return errors.New(capRunes(firstOf(v.Exception.Exception.Description, v.Exception.Text), 400))
	}
	if into == nil || len(v.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(v.Result.Value, into)
}

// picture is what the page shows, from its upper left corner.
func (t *gameTab) picture(w, h int) ([]byte, error) {
	q := map[string]any{"format": "jpeg", "quality": 84}
	if w > 0 {
		q["clip"], q["captureBeyondViewport"] = map[string]any{"x": 0, "y": 0, "width": w, "height": h, "scale": 1}, true
	}
	res, err := t.rig.cc.call(t.ctx, "Page.captureScreenshot", q)
	if err != nil {
		return nil, err
	}
	var v struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(res, &v); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(v.Data)
}

// tap is a click there, or a finger's tap on a phone.
func (t *gameTab) tap(x, y float64, phone bool) error {
	for _, down := range []bool{true, false} {
		var err error
		if phone {
			points := []any{}
			kind := "touchEnd"
			if down {
				points, kind = []any{map[string]any{"x": x, "y": y}}, "touchStart"
			}
			_, err = t.rig.cc.call(t.ctx, "Input.dispatchTouchEvent", map[string]any{"type": kind, "touchPoints": points})
		} else {
			kind, buttons := "mouseReleased", 0
			if down {
				kind, buttons = "mousePressed", 1
			}
			_, err = t.rig.cc.call(t.ctx, "Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": "left", "buttons": buttons, "clickCount": 1})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

var gameKeys = map[string]struct {
	key  string
	code int
}{"Space": {" ", 32}, "KeyX": {"x", 88}, "ArrowRight": {"ArrowRight", 39}}

func (t *gameTab) key(code string, down bool) error {
	k, kind := gameKeys[code], "keyUp"
	if down {
		kind = "keyDown"
	}
	_, err := t.rig.cc.call(t.ctx, "Input.dispatchKeyEvent", map[string]any{"type": kind, "code": code, "key": k.key, "windowsVirtualKeyCode": k.code})
	return err
}

func (t *gameTab) wait(d time.Duration) error {
	select {
	case <-t.ctx.Done():
		return t.ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// broke is what went wrong on the page so far, in Chrome's words: what its scripts threw, and what the frame couldn't draw.
func (t *gameTab) broke() []string {
	t.log.mu.Lock()
	defer t.log.mu.Unlock()
	out := slices.Clone(t.log.exceptions)
	for _, s := range t.log.errors {
		if strings.HasPrefix(s, "the frame:") {
			out = append(out, s)
		}
	}
	return out
}
