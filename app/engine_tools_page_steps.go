package main

// check_page in tool set 11 (Dec 21 2026, the user's yes after the overnight orchestration test): it
// opens the page at a phone's size, or any other (screen), and uses it as a person would before it
// looks (steps: click, type, hold keys, drag, move the mouse, scroll, wait, read a value). Until then
// it only opened a page and took its picture. That night Qwen3.8 Flash Next called it 99 times and
// wrote switches into its own pages to get past their first screen (index.html#play, #walk,
// #auto&…), since nothing could press Start, hold W or make the window narrow, and what only breaks
// once someone clicks was never seen.
//
// The steps are real input, sent through Chrome's DevTools (Input.dispatchMouseEvent,
// dispatchTouchEvent, dispatchKeyEvent): they land on whatever is at that place, as a finger would
// (a button under an overlay isn't clicked, and that's said), they count as the person's own doing
// (sound, full screen, copying), and native drag and drop works. What a hidden Chrome can't give, full
// screen and pointer lock, is stood in for as the play of a page does it (playStandIns); a mouse
// that's locked is then moved with events of the page's own (pageLookJS), since the lock isn't
// Chrome's. A step that can't be done ends them there, and the model is told what could be clicked
// instead. A link or a form may take the page to another page of the chat's folder, which is then the
// one looked at; anywhere else is called off and said (mayGo), downloads aren't saved, and a dialog is
// answered OK (in every set: a page that opened one hung its check until then).
//
// A phone here is a window 390 × 844 with touch, a phone's user agent and (pointer: coarse), not
// Chrome's own phone emulation: that one widens innerWidth to whatever sticks out and shrinks a page
// with no viewport tag, so nothing measured in it is the phone's. The viewport tag's absence is said
// instead (pageViewportJS).
//
// The older sets' check_page reads neither argument and answers as before.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	stepsMax     = 30               // steps one check_page does
	stepsTime    = 30 * time.Second // what they may ask for in all, holding, dragging and waiting
	stepHoldMax  = 10 * time.Second // and one of them
	stepSettle   = 250 * time.Millisecond
	stepStirWait = 600 * time.Millisecond // how long a click has to change something before it's said it didn't
	stepLoadWait = 10 * time.Second       // for a page a step goes to
	stepReadMax  = 800                    // characters of what a read gives back
	stepTextMax  = 2000                   // characters one step types
)

// pageScreen is the window a page is checked in.
type pageScreen struct {
	W, H  int
	Touch bool
	Kind  string // "phone" or "tablet" when it was asked for by that name
}

var deskScreen = pageScreen{W: pageW, H: pageH}

// words is the window as the result gives it: "1280 × 800", "390 × 844, a phone's, with touch".
func (s pageScreen) words() string {
	w := fmt.Sprintf("%d × %d", s.W, s.H)
	if s.Kind != "" {
		w += ", a " + s.Kind + "'s"
	}
	if s.Touch {
		w += ", with touch"
	}
	return w
}

// at is the window in the call's line on the page: "" for the usual one.
func (s pageScreen) at() string {
	switch {
	case s == deskScreen:
		return ""
	case s.Kind != "":
		return " at a " + s.Kind + "'s size"
	}
	return fmt.Sprintf(" at %d × %d", s.W, s.H)
}

var screenSizeRe = regexp.MustCompile(`(\d{2,5})\s*(?:px)?\s*(?:x|×|\*|,|by)\s*(\d{2,5})`)

// screenArg reads check_page's screen: a name (desktop, phone, tablet), a size like 1024x768, with
// touch or mouse after it, or a size as JSON. A size as narrow as a phone's has touch unless it says
// mouse. bad is what to tell the model when it can't be read.
func screenArg(raw json.RawMessage) (s pageScreen, bad string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return deskScreen, ""
	}
	say := `Not checked: screen is "desktop", "phone", "tablet" or a size like "1024x768".`
	words := strings.ToLower(strings.TrimSpace(stepValue(raw)))
	var size struct {
		Width  flexFloat `json:"width"`
		Height flexFloat `json:"height"`
		Touch  flexBool  `json:"touch"`
	}
	if json.Unmarshal(raw, &size) == nil && size.Width > 0 {
		words = fmt.Sprintf("%dx%d", int(size.Width), int(size.Height))
		if size.Height <= 0 {
			words = strconv.Itoa(int(size.Width))
		}
		if size.Touch {
			words += " touch"
		}
	}
	has := func(names ...string) bool {
		for _, n := range names {
			if strings.Contains(words, n) {
				return true
			}
		}
		return false
	}
	switch {
	case has("phone", "mobile", "android"):
		s = pageScreen{W: 390, H: 844, Touch: true, Kind: "phone"}
	case has("tablet", "ipad"):
		s = pageScreen{W: 820, H: 1180, Touch: true, Kind: "tablet"}
	case words == "" || has("desktop", "computer", "laptop", "default"):
		s = deskScreen
	}
	if m := screenSizeRe.FindStringSubmatch(words); m != nil {
		w, _ := strconv.Atoi(m[1])
		h, _ := strconv.Atoi(m[2])
		s = pageScreen{W: w, H: h, Touch: s.Touch || has("touch") || min(w, h) < 500, Kind: s.Kind}
	} else if w, err := strconv.Atoi(strings.TrimSuffix(words, "px")); err == nil { // a width alone
		s = pageScreen{W: w, H: pageH}
		if w < 500 {
			s.H, s.Touch = 844, true
		}
	} else if s.W == 0 {
		return s, say
	} else if has("landscape", "sideways") && s.H > s.W {
		s.W, s.H = s.H, s.W
	}
	if has("mouse") {
		s.Touch = false
	}
	if s.W < 200 || s.H < 200 || s.W > 2600 || s.H > 2600 {
		return s, "Not checked: a screen can be 200 to 2,600 pixels each way."
	}
	return s, ""
}

// phoneAgent is what a narrow touch screen's browser says it is, for pages that look.
const phoneAgent = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Mobile Safari/537.36"

// set makes a page's window this one, before the page is opened.
func (s pageScreen) set(ctx context.Context, cc *cdpConn) error {
	m := map[string]any{"width": s.W, "height": s.H, "deviceScaleFactor": 1, "mobile": false}
	if s.Touch {
		m["screenWidth"], m["screenHeight"] = s.W, s.H
		m["screenOrientation"] = map[string]any{"type": "portraitPrimary", "angle": 0}
		if s.W > s.H {
			m["screenOrientation"] = map[string]any{"type": "landscapePrimary", "angle": 90}
		}
	}
	if _, err := cc.call(ctx, "Emulation.setDeviceMetricsOverride", m); err != nil || !s.Touch {
		return err
	}
	if _, err := cc.call(ctx, "Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5}); err != nil {
		return err
	}
	if min(s.W, s.H) < 500 {
		_, _ = cc.call(ctx, "Emulation.setUserAgentOverride", map[string]any{"userAgent": phoneAgent, "platform": "Linux armv81",
			"userAgentMetadata": map[string]any{"platform": "Android", "platformVersion": "10", "architecture": "", "model": "", "mobile": true}})
	}
	return nil
}

// pageStep is one thing to do on the page.
type pageStep struct {
	Do      string // click, type, press, drag, move, scroll, wait or read
	On, To  string
	Key     string
	Text    string
	JS      string
	Secs    float64 // 0: as long as that takes
	Twice   bool    // a double click
	hasText bool
}

// stepVerbs are the words a step may say what to do with, and which of the eight each is.
var stepVerbs = map[string]string{
	"click": "click", "tap": "click", "clickon": "click", "dblclick": "dblclick", "doubleclick": "dblclick", "doubletap": "dblclick",
	"type": "type", "fill": "type", "input": "type", "write": "type", "select": "type", "choose": "type",
	"press": "press", "key": "press", "keypress": "press", "keydown": "press", "presskey": "press", "hold": "hold",
	"drag": "drag", "swipe": "drag", "move": "move", "hover": "move", "mousemove": "move", "movemouse": "move", "look": "move",
	"scroll": "scroll", "wheel": "scroll", "wait": "wait", "sleep": "wait", "waitfor": "wait",
	"read": "read", "eval": "read", "evaluate": "read", "js": "read", "javascript": "read", "execute": "read",
}

func stepVerb(s string) string {
	return stepVerbs[strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(s)))]
}

// stepValue is a step's value as words, however it was written: a string, a number, a place as
// [640, 400] or {"x": 640, "y": 400}.
func stepValue(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var l []json.RawMessage
	if json.Unmarshal(raw, &l) == nil {
		parts := make([]string, len(l))
		for i, x := range l {
			parts[i] = stepValue(x)
		}
		return strings.Join(parts, ",")
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) == nil {
		if o["x"] != nil && o["y"] != nil {
			return stepValue(o["x"]) + "," + stepValue(o["y"])
		}
		for _, k := range []string{"selector", "text", "on"} {
			if o[k] != nil {
				return stepValue(o[k])
			}
		}
	}
	return string(raw)
}

var stepSecsRe = regexp.MustCompile(`^\s*(\d*\.?\d+)\s*(ms|milliseconds?|s|secs?|seconds?)?\s*$`)

// stepSecs is a length of time in seconds: 2, "2", "2 s", "500ms".
func stepSecs(s string) (float64, bool) {
	m := stepSecsRe.FindStringSubmatch(strings.ToLower(s))
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if strings.HasPrefix(m[2], "m") {
		f /= 1000
	}
	return f, true
}

// stepsArg reads check_page's steps: a list, or one step, each an object ({"do": "click", "on":
// "#start"}) or words ("click #start"). bad is what to tell the model when they can't be read.
func stepsArg(raw json.RawMessage) (steps []pageStep, bad string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, ""
	}
	var words string
	if json.Unmarshal(raw, &words) == nil { // the list written into a string, or steps in words
		if words = strings.TrimSpace(words); words == "" {
			return nil, ""
		}
		if words[0] == '[' || words[0] == '{' {
			raw = json.RawMessage(words)
		} else {
			lines, _ := json.Marshal(strings.FieldsFunc(words, func(r rune) bool { return r == '\n' || r == ';' }))
			raw = lines
		}
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		if raw[0] != '{' || !json.Valid(raw) {
			return nil, `Not checked: steps is a list like [{"do": "click", "on": "#start"}, {"do": "press", "key": "w", "seconds": 2}].`
		}
		list = []json.RawMessage{raw}
	}
	total := 0.0
	for _, x := range list {
		if t := strings.TrimSpace(string(x)); t == `""` || t == "null" {
			continue
		}
		s, why := stepOf(x)
		if why != "" {
			return nil, fmt.Sprintf("Not checked: step %d %s.", len(steps)+1, why)
		}
		if s.Secs > stepHoldMax.Seconds() {
			return nil, fmt.Sprintf("Not checked: step %d takes %g seconds, and one step can take %g.", len(steps)+1, s.Secs, stepHoldMax.Seconds())
		}
		total += s.Secs
		steps = append(steps, s)
	}
	switch {
	case len(steps) > stepsMax:
		return nil, fmt.Sprintf("Not checked: there are %d steps, and it does %d at most: check in parts.", len(steps), stepsMax)
	case total > stepsTime.Seconds():
		return nil, fmt.Sprintf("Not checked: its steps take %g seconds in all, and it gives them %g at most.", math.Round(total), stepsTime.Seconds())
	}
	return steps, ""
}

// stepFields are the names each part of a step goes by, the first the one the definition gives.
var stepFields = map[string][]string{
	"on":      {"on", "selector", "target", "element", "at", "from", "locator"},
	"to":      {"to", "by", "end", "direction", "amount", "pixels"},
	"key":     {"key", "keys"},
	"text":    {"text", "value", "words", "content"},
	"js":      {"js", "code", "expression", "expr", "script", "javascript"},
	"seconds": {"seconds", "secs", "sec", "duration", "time"},
}

// stepOf reads one step. why says what's wrong with it, after "step N ".
func stepOf(raw json.RawMessage) (s pageStep, why string) {
	var words string
	if json.Unmarshal(raw, &words) == nil {
		return stepOfWords(words)
	}
	var in map[string]json.RawMessage
	if json.Unmarshal(raw, &in) != nil {
		return s, "isn't one: a step is like {\"do\": \"click\", \"on\": \"#start\"}"
	}
	m := map[string]json.RawMessage{}
	for k, v := range in {
		if string(bytes.TrimSpace(v)) != "null" {
			m[strings.ToLower(k)] = v
		}
	}
	verb, said := "", ""
	for _, k := range []string{"do", "action", "step", "type"} { // {"type": "click"} is how others write it
		if v, ok := m[k]; ok {
			w := stepValue(v)
			if verb = stepVerb(w); verb != "" {
				delete(m, k)
				break
			}
			if k != "type" && said == "" {
				said = w
			}
		}
	}
	if verb == "" && said == "" { // {"click": "#start"}, {"press": "w", "seconds": 2}
		for k, v := range m {
			if d := stepVerb(k); d != "" && k != "key" && k != "js" {
				verb = d
				into := map[string]string{"click": "on", "dblclick": "on", "type": "text", "press": "key", "hold": "key", "drag": "on", "move": "to", "scroll": "to", "wait": "seconds", "read": "js"}[d]
				delete(m, k)
				if string(bytes.TrimSpace(v)) != "true" && m[into] == nil {
					m[into] = v
				}
				break
			}
		}
		if verb == "" && m["key"] != nil {
			verb = "press"
		}
		if verb == "" && m["js"] != nil {
			verb = "read"
		}
	}
	if verb == "" {
		if said != "" {
			return s, fmt.Sprintf("says %q: a step can click, type, press, drag, move, scroll, wait or read", capRunes(said, 40))
		}
		return s, "doesn't say what to do: \"do\" is click, type, press, drag, move, scroll, wait or read"
	}
	get := func(field string) (string, bool) {
		for _, k := range stepFields[field] {
			if v, ok := m[k]; ok {
				return stepValue(v), true
			}
		}
		return "", false
	}
	s.Do = verb
	s.On, _ = get("on")
	s.To, _ = get("to")
	s.Key, _ = get("key")
	s.Text, s.hasText = get("text")
	s.JS, _ = get("js")
	if v, ok := get("seconds"); ok {
		f, ok := stepSecs(v)
		if !ok {
			return s, fmt.Sprintf("has %q for seconds, which isn't a number of them", capRunes(v, 40))
		}
		s.Secs = f
	} else if v, ok := m["ms"]; ok {
		if f, ok := stepSecs(stepValue(v)); ok {
			s.Secs = f / 1000
		}
	}
	if m["x"] != nil && m["y"] != nil && s.On == "" {
		s.On = stepValue(m["x"]) + "," + stepValue(m["y"])
	}
	if s.Do == "scroll" && s.To == "" && m["y"] != nil && m["x"] == nil {
		s.To = stepValue(m["y"])
	}
	return s.whole()
}

// stepOfWords reads a step written as words: "click #start", "hold w 2", "type hello into #name",
// "drag #card to #done", "wait 1", "read game.score".
func stepOfWords(words string) (s pageStep, why string) {
	words = strings.TrimSpace(words)
	first, rest, _ := strings.Cut(words, " ")
	rest = strings.TrimSpace(rest)
	s.Do = stepVerb(strings.TrimSuffix(first, ":"))
	unquote := func(x string) string {
		x = strings.TrimSpace(x)
		if len(x) > 1 && (x[0] == '"' || x[0] == '\'') && x[len(x)-1] == x[0] {
			return x[1 : len(x)-1]
		}
		return x
	}
	switch s.Do {
	case "":
		return s, fmt.Sprintf("says %q: a step can click, type, press, drag, move, scroll, wait or read", capRunes(words, 40))
	case "click", "dblclick":
		s.On = unquote(strings.TrimPrefix(rest, "on "))
	case "type":
		if text, on, ok := strings.Cut(rest, " into "); ok {
			s.Text, s.On = unquote(text), unquote(on)
		} else if on, text, ok := strings.Cut(rest, " "); ok {
			s.On, s.Text = unquote(on), unquote(text)
		} else {
			s.Text = unquote(rest)
		}
		s.hasText = true
	case "press", "hold":
		f := strings.Fields(strings.Replace(rest, " for ", " ", 1))
		if len(f) > 1 {
			if v, ok := stepSecs(strings.Join(f[1:], " ")); ok {
				s.Secs, f = v, f[:1]
			}
		}
		s.Key = strings.Join(f, " ")
	case "drag":
		from, to, ok := strings.Cut(rest, " to ")
		if !ok {
			from, to, _ = strings.Cut(rest, " ")
		}
		s.On, s.To = unquote(from), unquote(to)
	case "move", "scroll":
		s.To = unquote(strings.TrimPrefix(rest, "to "))
	case "wait":
		if v, ok := stepSecs(rest); ok {
			s.Secs = v
		} else {
			s.On = unquote(strings.TrimPrefix(rest, "for "))
		}
	case "read":
		s.JS = rest
	}
	return s.whole()
}

// whole settles what a step means once it's read, and says what it lacks.
func (s pageStep) whole() (pageStep, string) {
	switch s.Do {
	case "dblclick":
		s.Do, s.Twice = "click", true
	case "hold": // a key held, or a button of the page's held down
		s.Do = "press"
		if s.Key == "" && s.On != "" {
			s.Do = "click"
		}
		if s.Secs == 0 {
			s.Secs = 1
		}
	}
	s.On, s.To = strings.TrimSpace(s.On), strings.TrimSpace(s.To)
	switch s.Do {
	case "type":
		if !s.hasText {
			return s, "types, but has no text"
		}
		if utf8.RuneCountInString(s.Text) > stepTextMax {
			return s, fmt.Sprintf("types more than %s characters", fmtNum(stepTextMax))
		}
	case "press":
		if s.Key == "" {
			return s, "presses, but has no key"
		}
		if _, bad := keysOf(s.Key); bad != "" {
			return s, fmt.Sprintf("presses %q, which isn't a key it knows: say \"w\", \"Space\", \"Enter\", \"ArrowUp\", \"Escape\" or \"Shift+w\"", capRunes(bad, 40))
		}
	case "drag":
		if s.To == "" {
			return s, "drags, but doesn't say to where (to)"
		}
	case "move":
		if s.To == "" {
			s.To, s.On = s.On, ""
		}
		if s.To == "" {
			return s, "moves the mouse, but doesn't say to where (to)"
		}
	case "scroll":
		if s.To == "" {
			s.To, s.On = s.On, ""
		}
		if s.To == "" {
			s.To = "down"
		}
	case "wait":
		if s.Secs == 0 && s.On == "" {
			s.Secs = 1
		}
	case "read":
		if s.JS == "" {
			s.JS = s.Text
		}
		if strings.TrimSpace(s.JS) == "" {
			return s, "reads, but has no js"
		}
	}
	return s, ""
}

// words is a step as it's told back: "click `#start`", "press w for 2 s".
func (s pageStep) words() string {
	code := func(x string) string { return inlineCode(shortLine(x, 80)) }
	long := ""
	if s.Secs > 0 {
		long = fmt.Sprintf(" for %g s", math.Round(s.Secs*100)/100)
	}
	switch s.Do {
	case "click":
		w := "click"
		if s.Twice {
			w = "double-click"
		}
		if s.On == "" {
			return w + " the middle of the window" + long
		}
		return w + " " + code(s.On) + long
	case "type":
		w := fmt.Sprintf("type %q", capRunes(s.Text, 60))
		if s.On != "" {
			w += " in " + code(s.On)
		}
		return w
	case "press":
		w := "press " + s.Key + long
		if s.On != "" {
			w += " in " + code(s.On)
		}
		return w
	case "drag":
		from := "the middle of the window"
		if s.On != "" {
			from = code(s.On)
		}
		return "drag " + from + " to " + code(s.To)
	case "move":
		return "move the mouse to " + code(s.To)
	case "scroll":
		return "scroll " + s.To
	case "wait":
		if s.On != "" {
			return "wait for " + code(s.On)
		}
		return fmt.Sprintf("wait %g s", math.Round(s.Secs*100)/100)
	}
	return "read " + code(s.JS)
}

// keyPress is a key as DevTools presses it.
type keyPress struct {
	Key, Code string
	VK        int
	Text      string
	Mod       int // 1 Alt, 2 Control, 4 Meta, 8 Shift; 0 for a key that isn't one of them
}

var namedKeys = func() map[string]keyPress {
	m := map[string]keyPress{
		"space": {" ", "Space", 32, " ", 0}, "enter": {"Enter", "Enter", 13, "\r", 0}, "tab": {"Tab", "Tab", 9, "", 0},
		"escape": {"Escape", "Escape", 27, "", 0}, "backspace": {"Backspace", "Backspace", 8, "", 0}, "delete": {"Delete", "Delete", 46, "", 0},
		"arrowup": {"ArrowUp", "ArrowUp", 38, "", 0}, "arrowdown": {"ArrowDown", "ArrowDown", 40, "", 0},
		"arrowleft": {"ArrowLeft", "ArrowLeft", 37, "", 0}, "arrowright": {"ArrowRight", "ArrowRight", 39, "", 0},
		"home": {"Home", "Home", 36, "", 0}, "end": {"End", "End", 35, "", 0}, "pageup": {"PageUp", "PageUp", 33, "", 0}, "pagedown": {"PageDown", "PageDown", 34, "", 0},
		"insert": {"Insert", "Insert", 45, "", 0}, "capslock": {"CapsLock", "CapsLock", 20, "", 0},
		"shift": {"Shift", "ShiftLeft", 16, "", 8}, "control": {"Control", "ControlLeft", 17, "", 2}, "alt": {"Alt", "AltLeft", 18, "", 1}, "meta": {"Meta", "MetaLeft", 91, "", 4},
	}
	for i := 1; i <= 12; i++ {
		f := "F" + strconv.Itoa(i)
		m[strings.ToLower(f)] = keyPress{f, f, 111 + i, "", 0}
	}
	for also, name := range map[string]string{"spacebar": "space", " ": "space", "return": "enter", "esc": "escape", "del": "delete", "up": "arrowup", "down": "arrowdown",
		"left": "arrowleft", "right": "arrowright", "uparrow": "arrowup", "downarrow": "arrowdown", "leftarrow": "arrowleft", "rightarrow": "arrowright",
		"shiftleft": "shift", "shiftright": "shift", "ctrl": "control", "controlleft": "control", "option": "alt", "altleft": "alt", "cmd": "meta", "command": "meta", "metaleft": "meta"} {
		m[also] = m[name]
	}
	return m
}()

// punctKeys are the keys that write a sign: its code, its number and what it writes with Shift.
var punctKeys = map[rune]struct {
	code  string
	vk    int
	shift rune
}{
	'`': {"Backquote", 192, '~'}, '-': {"Minus", 189, '_'}, '=': {"Equal", 187, '+'}, '[': {"BracketLeft", 219, '{'}, ']': {"BracketRight", 221, '}'},
	'\\': {"Backslash", 220, '|'}, ';': {"Semicolon", 186, ':'}, '\'': {"Quote", 222, '"'}, ',': {"Comma", 188, '<'}, '.': {"Period", 190, '>'}, '/': {"Slash", 191, '?'},
	'1': {"Digit1", 49, '!'}, '2': {"Digit2", 50, '@'}, '3': {"Digit3", 51, '#'}, '4': {"Digit4", 52, '$'}, '5': {"Digit5", 53, '%'}, '6': {"Digit6", 54, '^'},
	'7': {"Digit7", 55, '&'}, '8': {"Digit8", 56, '*'}, '9': {"Digit9", 57, '('}, '0': {"Digit0", 48, ')'},
}

// charKey is the key that writes a character, and whether Shift is held for it. A character no key
// here writes (é, 日) has no code: it's sent as what it writes.
func charKey(r rune) (k keyPress, shift bool) {
	switch {
	case r == ' ':
		return namedKeys["space"], false
	case r == '\n' || r == '\r':
		return namedKeys["enter"], false
	case r >= 'a' && r <= 'z':
		return keyPress{string(r), "Key" + strings.ToUpper(string(r)), int(r - 'a' + 'A'), string(r), 0}, false
	case r >= 'A' && r <= 'Z':
		return keyPress{string(r), "Key" + string(r), int(r), string(r), 0}, true
	}
	if p, ok := punctKeys[r]; ok {
		return keyPress{string(r), p.code, p.vk, string(r), 0}, false
	}
	for _, p := range punctKeys {
		if p.shift == r {
			return keyPress{string(r), p.code, p.vk, string(r), 0}, true
		}
	}
	return keyPress{Key: string(r), Text: string(r)}, false
}

// keysOf reads a step's key: one ("w", "Space", "KeyW"), or some held together ("Shift+w", "w+d").
// bad is the part it doesn't know.
func keysOf(s string) (keys []keyPress, bad string) {
	parts := []string{s}
	if len(s) > 1 {
		parts = strings.Split(s, "+")
		if strings.HasSuffix(s, "++") { // Ctrl and the + key
			parts = append(strings.Split(strings.TrimSuffix(s, "++"), "+"), "+")
		}
	}
	for _, p := range parts {
		if p != " " {
			p = strings.TrimSpace(p)
		}
		low := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(p))
		if p == " " {
			low = " "
		}
		k, ok := namedKeys[low]
		if !ok {
			one := []rune(p)
			if len(low) == 4 && strings.HasPrefix(low, "key") {
				one = []rune(low[3:])
			} else if len(low) == 6 && strings.HasPrefix(low, "digit") {
				one = []rune(low[5:])
			}
			if len(one) != 1 {
				return nil, p
			}
			var shift bool
			k, shift = charKey(one[0])
			if shift && len(parts) == 1 { // "W" alone is Shift and w
				keys = append(keys, namedKeys["shift"])
			}
		}
		keys = append(keys, k)
	}
	return keys, ""
}

// placeRe is a place in the window: "640,400", "50%,80%", or how far from here: "+300,0".
var placeRe = regexp.MustCompile(`^\(?\s*([+-]?\d+(?:\.\d+)?)\s*(%|px)?\s*[, ]\s*([+-]?\d+(?:\.\d+)?)\s*(%|px)?\s*\)?$`)

// placeOf reads a place in the window. far: it's how far to go, not where.
func (s pageScreen) placeOf(at string) (x, y float64, far, ok bool) {
	at = strings.ToLower(strings.TrimSpace(at))
	W, H := float64(s.W), float64(s.H)
	switch at {
	case "center", "centre", "middle":
		return W / 2, H / 2, false, true
	case "left":
		return -W / 2, 0, true, true
	case "right":
		return W / 2, 0, true, true
	case "up":
		return 0, -H / 2, true, true
	case "down":
		return 0, H / 2, true, true
	}
	m := placeRe.FindStringSubmatch(at)
	if m == nil {
		return 0, 0, false, false
	}
	x, _ = strconv.ParseFloat(m[1], 64)
	y, _ = strconv.ParseFloat(m[3], 64)
	if m[2] == "%" {
		x *= W / 100
	}
	if m[4] == "%" {
		y *= H / 100
	}
	return x, y, strings.ContainsAny(m[1]+m[3], "+-"), true
}

// pageFound is what pageFindJS found for a step to be done to.
type pageFound struct {
	El      string      `json:"el"`    // what it is: button#start
	Words   string      `json:"words"` // what it says
	Tag     string      `json:"tag"`
	Type    string      `json:"type"`
	Count   int         `json:"count"`   // how many the selector matches
	Button  bool        `json:"button"`  // something made to be clicked: a button, a link
	Off     bool        `json:"off"`     // it's disabled
	Hidden  bool        `json:"hidden"`  // there, but not showing
	Away    bool        `json:"away"`    // it couldn't be scrolled into the window
	Under   string      `json:"under"`   // what's over it at that place
	Missing bool        `json:"missing"` // nothing found
	BadSel  bool        `json:"badSel"`  // not a selector Chrome can read, nor words on anything
	Can     [][2]string `json:"can"`     // what could be clicked instead: what it is, what it says
	X       float64     `json:"x"`
	Y       float64     `json:"y"`
}

// pageFindJS finds what a step is done to ({q}): the first element showing that the selector matches,
// else what has those words on it to click, scrolled into the window when its middle isn't there. It
// gives the place to click and, when something else is on top there, what. An input that isn't
// showing is taken by its label, as custom boxes are made.
const pageFindJS = `((a) => {
  const vw = innerWidth, vh = innerHeight;
  const tidy = (s) => String(s == null ? "" : s).replace(/\s+/g, " ").trim();
  const name = (el) => {
    const t = el.tagName.toLowerCase();
    if (el.id) return t + "#" + el.id;
    const c = typeof el.className === "string" ? el.className.trim() : "";
    return c ? t + "." + c.split(/\s+/).slice(0, 2).join(".") : t;
  };
  const words = (el) => tidy(el.innerText || (/^(button|submit|reset)$/.test(el.type || "") ? el.value : "") || el.getAttribute("aria-label")
    || el.getAttribute("title") || el.getAttribute("placeholder") || el.getAttribute("alt"));
  const shows = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    return el.checkVisibility ? el.checkVisibility({ checkVisibilityCSS: true, visibilityProperty: true }) : getComputedStyle(el).visibility !== "hidden";
  };
  const CAN = "a[href],button,summary,label,input,select,textarea,[role=button],[role=link],[role=tab],[role=menuitem],[role=switch],[role=checkbox],[role=option],[onclick]";
  const BUTTON = "a,button,summary,[role=button],[role=link],[role=tab],[role=menuitem],[role=switch],[onclick]";
  const out = {};
  let el = null, all = [];
  if (a.at) {
    el = document.elementFromPoint(a.at[0], a.at[1]);
    if (!el) { out.missing = true; return JSON.stringify(out); }
    el = el.closest(BUTTON) || el;
    return JSON.stringify({ el: name(el), words: words(el).slice(0, 60), tag: el.tagName.toLowerCase(), type: (el.getAttribute("type") || "").toLowerCase(),
      button: el.matches(BUTTON), off: !!el.disabled, x: a.at[0], y: a.at[1] });
  }
  try { all = [...document.querySelectorAll(a.q)]; } catch (e) { out.badSel = true; }
  el = all.find(shows) || all[0] || null;
  out.count = all.length;
  const tag = /^[a-z][a-z0-9]*$/i.test(a.q) && !(document.createElement(a.q) instanceof HTMLUnknownElement);
  if (!el && !tag && !/^\s*[#.\[*:]|^[a-z][a-z0-9]*\s*[#.\[>~+:][^\s]/i.test(a.q)) {
    const want = tidy(a.q).replace(/^["'“‘]+|["'”’]+$/g, "").toLowerCase();
    const says = (e) => words(e).toLowerCase();
    const can = [...document.querySelectorAll(CAN)].filter(shows);
    if (want) el = can.find((e) => says(e) === want) || can.filter((e) => says(e).includes(want)).sort((x, y) => says(x).length - says(y).length)[0]
      || [...document.querySelectorAll("body *")].filter((e) => shows(e) && says(e) === want).pop() || null;
    if (el) { out.badSel = false; out.count = 1; }
  }
  if (!el) {
    out.missing = true;
    // The likest first: "Get the editions" for a button that says "See the editions" got the menu's links alone.
    const parts = [...new Set(a.q.toLowerCase().match(/[a-z0-9]{3,}/g) || [])].filter((p) => !/^(the|and|for|btn|nth|child|type|last|first)$/.test(p));
    const like = (e) => { const t = (name(e) + " " + words(e)).toLowerCase(); return parts.filter((p) => t.includes(p)).length; };
    out.can = [...document.querySelectorAll(CAN)].filter(shows).map((e, i) => [e, like(e), i]).sort((x, y) => y[1] - x[1] || x[2] - y[2])
      .slice(0, 12).map(([e]) => [name(e), words(e).slice(0, 40)]);
    return JSON.stringify(out);
  }
  const what = el;
  if (!shows(el) && el.labels) el = [...el.labels].find(shows) || el;
  out.el = name(what); out.words = words(el).slice(0, 60);
  out.tag = what.tagName.toLowerCase(); out.type = (what.getAttribute("type") || "").toLowerCase();
  out.button = el.matches(BUTTON) || /^(button|submit|reset|image)$/.test(out.type);
  out.off = !!what.disabled || !!what.closest("fieldset:disabled");
  if (!shows(el)) { out.hidden = true; return JSON.stringify(out); }
  const middle = (r) => [r.left + r.width / 2, r.top + r.height / 2];
  const inside = (p) => p[0] >= 0 && p[1] >= 0 && p[0] < vw && p[1] < vh;
  if (a.stay) return JSON.stringify(out);
  Object.defineProperty(window, "__chimeraFound", { value: what, configurable: true });
  if (!inside(middle(el.getBoundingClientRect()))) el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
  const spots = [];
  for (const r of [el.getBoundingClientRect(), ...el.getClientRects()]) {
    const l = Math.max(r.left, 0), t = Math.max(r.top, 0), R = Math.min(r.right, vw), b = Math.min(r.bottom, vh);
    if (R - l >= 1 && b - t >= 1) spots.push([(l + R) / 2, (t + b) / 2]);
  }
  if (!spots.length) { out.away = true; return JSON.stringify(out); }
  const at = (p) => document.elementFromPoint(p[0], p[1]);
  const mine = (h) => !!h && (h === el || el.contains(h) || !!(el.labels && [...el.labels].some((l) => l.contains(h))));
  const spot = spots.find((p) => mine(at(p))) || spots[0];
  out.x = spot[0]; out.y = spot[1];
  const h = at(spot);
  if (!mine(h)) out.under = h ? name(h) : "nothing";
  return JSON.stringify(out);
})`

// pageStirJS counts what changes on the page, from its first call on, and says where the page is:
// whether a click did anything. drawn is what it can't see into: a canvas, a frame, a video.
const pageStirJS = `(() => {
  let s = window.__chimeraStir;
  if (!s) {
    s = { n: 0 };
    Object.defineProperty(window, "__chimeraStir", { value: s });
    new MutationObserver((l) => { s.n += l.length; }).observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
    for (const t of ["input", "change", "toggle", "scroll", "submit", "hashchange", "popstate", "play", "pause", "fullscreenchange", "pointerlockchange"]) addEventListener(t, () => { s.n++; }, true);
  }
  const has = (q) => document.querySelector(q);
  return JSON.stringify({ n: s.n, drawn: has("canvas") ? "its canvas" : has("iframe,object,embed") ? "a frame" : has("video") ? "a video" : "", y: Math.round(scrollY),
    locked: !!document.pointerLockElement });
})()`

// pageStirSoonJS is pageStirJS once what was just done to the page is over with it: scrolling to what's
// to be clicked is Chimera's doing, and the page hears of it a frame later.
const pageStirSoonJS = `new Promise((said) => {
  let done = false;
  const go = () => { if (!done) { done = true; said(` + pageStirJS + `); } };
  requestAnimationFrame(() => requestAnimationFrame(go));
  setTimeout(go, 150);
})`

// pageFieldJS readies the field with the focus for typing: what it held is selected, so what's typed
// takes its place. A menu, a date, a colour or a slider isn't typed into: it's set, with the events a
// person's choice makes.
const pageFieldJS = `((text) => {
  const el = document.activeElement, out = {};
  if (!el || el === document.body || el === document.documentElement) return JSON.stringify({ none: true });
  const t = el.tagName.toLowerCase(), type = (el.type || "").toLowerCase();
  const said = () => { for (const e of ["input", "change"]) el.dispatchEvent(new Event(e, { bubbles: true })); };
  if (t === "select") {
    const want = text.trim().toLowerCase(), opts = [...el.options];
    const o = opts.find((x) => x.value.toLowerCase() === want || x.text.trim().toLowerCase() === want) || opts.find((x) => want && x.text.toLowerCase().includes(want));
    if (!o) return JSON.stringify({ options: opts.slice(0, 20).map((x) => x.text.trim()) });
    el.selectedIndex = o.index; said();
    return JSON.stringify({ done: true, value: o.text.trim() });
  }
  if (t === "input" && /^(date|time|month|week|datetime-local|color|range)$/.test(type)) {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(el, text); said();
    return JSON.stringify({ done: true, value: el.value, set: true });
  }
  if (t === "input" && /^(checkbox|radio|file|button|submit|reset|image)$/.test(type)) return JSON.stringify({ not: type });
  if (el.readOnly || el.disabled) return JSON.stringify({ not: el.disabled ? "disabled" : "read-only" });
  if (t === "input" || t === "textarea") { el.select(); return JSON.stringify({ field: true, holds: !!el.value }); }
  if (el.isContentEditable) { document.execCommand("selectAll"); return JSON.stringify({ field: true, holds: !!el.textContent }); }
  return JSON.stringify({ not: "field" });
})`

// pageFocusJS gives the focus to what pageFindJS found last, and says whether it took it.
const pageFocusJS = `(() => { const el = window.__chimeraFound; if (el) el.focus(); return JSON.stringify({ ok: !!el && document.activeElement === el }); })()`

const pageHoldsJS = `(() => { const el = document.activeElement; return JSON.stringify({ value: String(el && ("value" in el ? el.value : el.textContent) || "").slice(0, 200) }); })()`

// pageLookJS turns a locked mouse ({x, y, ms}): the lock is playStandIns', so its moves are events of
// the page's own, a frame apart.
const pageLookJS = `((a) => new Promise((done) => {
  const el = document.pointerLockElement || document.body, n = Math.max(4, Math.round(a.ms / 16));
  let k = 0, px = 0, py = 0;
  const go = () => {
    k++;
    const x = Math.round(a.x * k / n), y = Math.round(a.y * k / n);
    const m = { bubbles: true, cancelable: true, composed: true, movementX: x - px, movementY: y - py, clientX: innerWidth / 2, clientY: innerHeight / 2 };
    px = x; py = y;
    el.dispatchEvent(new PointerEvent("pointermove", Object.assign({ pointerType: "mouse", pointerId: 1, isPrimary: true }, m)));
    el.dispatchEvent(new MouseEvent("mousemove", m));
    if (k < n) setTimeout(go, 16); else done(JSON.stringify({ ok: true }));
  };
  go();
}))`

// pageReadJS is what a read's value looks like in words, for one that isn't a plain value.
const pageReadJS = `function () {
  const v = this, short = (s, n) => (s.length > n ? s.slice(0, n) + "…" : s);
  if (typeof v === "function") return "a function";
  if (v instanceof Element) return short(v.outerHTML, 400);
  if (v instanceof Error) return String(v);
  if (v instanceof Map) return "a Map of " + v.size + ": " + JSON.stringify([...v].slice(0, 20));
  if (v instanceof Set) return "a Set of " + v.size + ": " + JSON.stringify([...v].slice(0, 20));
  if (v instanceof NodeList || v instanceof HTMLCollection) return v.length + " elements: " + [...v].slice(0, 12).map((e) => short(e.outerHTML || String(e.nodeValue), 80)).join(" ");
  if (v && v.isObject3D) return JSON.stringify({ type: v.type, name: v.name, position: v.position, rotation: v.rotation && [v.rotation.x, v.rotation.y, v.rotation.z], visible: v.visible, children: v.children.length });
  try { const s = JSON.stringify(v, (k, x) => (typeof x === "bigint" ? x + "n" : x)); if (s !== undefined) return s; } catch (e) {}
  const o = {};
  for (const k of Object.keys(v).slice(0, 40)) { const x = v[k]; o[k] = x === null || /^(number|string|boolean)$/.test(typeof x) ? x : Array.isArray(x) ? "a list of " + x.length : typeof x; }
  return JSON.stringify(o);
}`

// pageViewportJS says whether a page has the tag that makes a phone lay it out at its own width.
const pageViewportJS = `(() => { const m = document.querySelector('meta[name="viewport" i]'); return JSON.stringify({ ok: !!m && /width\s*=\s*device-width/i.test(m.content || "") }); })()`

// pageSticksJS names what makes a page scroll sideways: the elements past the window's right edge whose
// parents aren't, the farthest first, without those inside something that scrolls or cuts them off.
const pageSticksJS = `(() => {
  const vw = innerWidth, off = scrollX, out = [];
  const name = (el) => { const t = el.tagName.toLowerCase(); if (el.id) return t + "#" + el.id; const c = typeof el.className === "string" ? el.className.trim() : ""; return c ? t + "." + c.split(/\s+/).slice(0, 2).join(".") : t; };
  const right = (el) => Math.round(el.getBoundingClientRect().right + off);
  if (!document.body) return "[]";
  for (const el of document.body.querySelectorAll("*")) {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1 || right(el) <= vw + 1) continue;
    const p = el.parentElement;
    if (p && p !== document.body && right(p) > vw + 1) continue;
    let cut = false;
    for (let q = p; q && q !== document.body && q !== document.documentElement; q = q.parentElement) if (getComputedStyle(q).overflowX !== "visible") { cut = true; break; }
    if (!cut) out.push([name(el), right(el)]);
  }
  out.sort((a, b) => b[1] - a[1]);
  return JSON.stringify(out.filter((x, i) => out.findIndex((y) => y[0] === x[0]) === i).slice(0, 4));
})()`

// errPageStuck: Chrome's page doesn't answer: a script on it runs without end.
var errPageStuck = errors.New("the page stopped answering: a script on it runs without end")

// pageHands does check_page's steps on a page.
type pageHands struct {
	ts    *toolSet
	cc    *cdpConn
	log   *pageLog
	scr   pageScreen
	x, y  float64  // where the mouse is
	moved bool     // it has been anywhere
	stir  pageStir // the page as it was just before a click (settle)
}

// call asks Chrome for one thing, for stepCallTime at most (and more: what the call itself takes).
func (h *pageHands) call(ctx context.Context, method string, params any, more time.Duration) (json.RawMessage, error) {
	c, cancel := context.WithTimeout(ctx, stepCallTime+more)
	defer cancel()
	res, err := h.cc.call(c, method, params)
	if err != nil && c.Err() != nil && ctx.Err() == nil {
		return nil, errPageStuck
	}
	return res, err
}

// eval runs JavaScript of Chimera's in the page and reads the JSON it gives into out.
func (h *pageHands) eval(ctx context.Context, js string, out any, more time.Duration) error {
	res, err := h.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true, "awaitPromise": true}, more)
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return err
	}
	if r.Exception != nil {
		return errors.New(r.Exception.Text)
	}
	return json.Unmarshal([]byte(r.Result.Value), out)
}

func jsArg(v any) string { b, _ := json.Marshal(v); return string(b) }

// run does the steps in turn, each once the one before it has settled, and says what came of each:
// told has a line a step, and done counts those that could be done. One that couldn't ends them.
func (h *pageHands) run(ctx context.Context, steps []pageStep, page string) (told []string, done int) {
	h.x, h.y = float64(h.scr.W)/2, float64(h.scr.H)/2
	_ = h.eval(ctx, pageStirJS, &h.stir, 0)
	for i, s := range steps {
		h.ts.say(fmt.Sprintf("Step %d of %d on %s: %s…", i+1, len(steps), page, strings.ReplaceAll(s.words(), "`", "")))
		was := h.log.mark()
		said, ok, err := h.do(ctx, s)
		if ctx.Err() != nil {
			told = append(told, s.words()+": there was no time left for it")
			return told, done
		}
		if errors.Is(err, errPageStuck) { // let go of, so the rest of the check can look at it
			where, stuck := h.log.holdsUp(ctx, h.cc)
			if stuck {
				at := "that script"
				if where != "" {
					at += " in " + where
				}
				told = append(told, s.words()+": "+err.Error()+" (Chimera stopped "+at+")")
				return told, done
			}
			err = errors.New("it took over " + durWords(stepCallTime) + ", and then went on")
		}
		if err != nil {
			told = append(told, s.words()+": Chrome couldn't do it ("+err.Error()+")")
			return told, done
		}
		dead := ""
		if ok {
			dead = h.settle(ctx, s, was)
		}
		line := s.words()
		if said != "" {
			line += ": " + said
		}
		if after := append(h.log.since(was), dead); strings.Join(after, "") != "" {
			var parts []string
			for _, a := range after {
				if a != "" {
					parts = append(parts, a)
				}
			}
			if said != "" {
				line += "; " + strings.Join(parts, "; ")
			} else {
				line += ": " + strings.Join(parts, "; ")
			}
		}
		told = append(told, line)
		if !ok {
			return told, done
		}
		done++
	}
	return told, done
}

type pageStir struct {
	N      int    `json:"n"`
	Drawn  string `json:"drawn"`
	Y      int    `json:"y"`
	Locked bool   `json:"locked"`
}

// settle lets what a step set off happen: a moment, the page it went to loading, and for a click on
// something made to be clicked a little longer when nothing has changed yet. It says so when nothing
// did (dead).
func (h *pageHands) settle(ctx context.Context, s pageStep, was pageMark) (dead string) {
	pause := func(d time.Duration) {
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
	}
	if s.Do == "read" || s.Do == "wait" {
		return ""
	}
	pause(stepSettle)
	if h.log.going() {
		for t0 := time.Now(); h.log.going() && time.Since(t0) < stepLoadWait && ctx.Err() == nil; {
			pause(50 * time.Millisecond)
		}
		pause(2 * stepSettle) // the new page's scripts
		return ""
	}
	if s.Do != "click" || !h.clickedButton() {
		return ""
	}
	for t0 := time.Now(); ; pause(100 * time.Millisecond) {
		var now pageStir
		if h.eval(ctx, pageStirJS, &now, 0) != nil || now.N != h.stir.N || now.Y != h.stir.Y || now.Locked != h.stir.Locked || len(h.log.since(was)) > 0 || h.log.going() {
			return ""
		}
		if time.Since(t0) >= stepStirWait {
			if now.Drawn != "" { // a game's button may do its work there alone
				return "no element or text on the page changed; what " + now.Drawn + " shows isn't seen here, so read a value to know whether it did anything"
			}
			return "nothing on the page changed (no element, text or address)"
		}
	}
}

// clickedButton says whether the last click was on something made to be clicked (h.log keeps it).
func (h *pageHands) clickedButton() bool {
	h.log.mu.Lock()
	defer h.log.mu.Unlock()
	return h.log.pressed
}

func (h *pageHands) do(ctx context.Context, s pageStep) (said string, ok bool, err error) {
	switch s.Do {
	case "click":
		return h.click(ctx, s)
	case "type":
		return h.typeIn(ctx, s)
	case "press":
		return h.press(ctx, s)
	case "drag":
		return h.drag(ctx, s)
	case "move":
		return h.move(ctx, s)
	case "scroll":
		return h.scroll(ctx, s)
	case "wait":
		return h.wait(ctx, s)
	}
	return h.read(ctx, s)
}

// wordsInRe finds the words in the ways other tools name an element by them: text=Start,
// button:has-text("Start"), a:contains('Start').
var wordsInRe = regexp.MustCompile(`^\s*text\s*=\s*(.+)$|:(?:has-text|text|text-is|contains)\(\s*["']?(.*?)["']?\s*\)\s*$`)

func wordsIn(q string) string {
	if m := wordsInRe.FindStringSubmatch(q); m != nil {
		return `"` + strings.Trim(m[1]+m[2], `"'`) + `"`
	}
	return q
}

// spot is where in the window a step is done: a place, or the middle of what q finds ("": the middle
// of the window). why says that it can't be, for a step that then isn't done.
func (h *pageHands) spot(ctx context.Context, q string) (f pageFound, why string, err error) {
	if q == "" {
		q = "center"
	}
	if x, y, far, ok := h.scr.placeOf(q); ok {
		if far {
			x, y = h.x+x, h.y+y
		}
		if x < 0 || y < 0 || x >= float64(h.scr.W) || y >= float64(h.scr.H) {
			return f, fmt.Sprintf("not done: %.0f, %.0f is outside the %d × %d window", x, y, h.scr.W, h.scr.H), nil
		}
		err = h.eval(ctx, pageFindJS+"("+jsArg(map[string]any{"at": []float64{x, y}})+")", &f, 0)
		f.X, f.Y = x, y
		return f, "", err
	}
	if err = h.eval(ctx, pageFindJS+"("+jsArg(map[string]any{"q": wordsIn(q)})+")", &f, 0); err != nil {
		return f, "", err
	}
	switch {
	case f.Missing:
		why = "not done: nothing on the page matches it, and nothing to click says that"
		if f.BadSel {
			why = "not done: it's no selector Chrome can read, and nothing to click says that"
		}
		if len(f.Can) == 0 {
			return f, why + ". There's nothing to click showing", nil
		}
		var can []string
		for _, c := range f.Can {
			x := "`" + c[0] + "`"
			if c[1] != "" {
				x += fmt.Sprintf(" (%q)", c[1])
			}
			can = append(can, x)
		}
		why += ". What could be clicked: " + strings.Join(can, ", ")
	case f.Hidden:
		why = "not done: `" + f.El + "` is there, but it isn't showing (display: none or visibility: hidden, on it or something it's in, or no size)"
	case f.Away:
		why = "not done: `" + f.El + "` couldn't be scrolled into the window"
	}
	return f, why, nil
}

// called is what was found, in words: "`button#start` ("Start")", "the first of 3 …".
func (f pageFound) called() string {
	s := "`" + f.El + "`"
	if f.Words != "" && f.Tag != "body" && f.Tag != "html" && f.Tag != "canvas" {
		s += fmt.Sprintf(" (%q)", capRunes(f.Words, 60))
	}
	if f.Count > 1 {
		s += fmt.Sprintf(", the first of %d", f.Count)
	}
	return s
}

func (h *pageHands) mouse(ctx context.Context, kind string, x, y float64, held bool, clicks int) error {
	p := map[string]any{"type": kind, "x": x, "y": y, "button": "none", "buttons": 0}
	if held {
		p["buttons"], p["button"] = 1, "left"
	}
	if kind != "mouseMoved" {
		p["button"], p["clickCount"] = "left", clicks
	}
	_, err := h.call(ctx, "Input.dispatchMouseEvent", p, 0)
	if err == nil {
		h.x, h.y, h.moved = x, y, true
	}
	return err
}

func (h *pageHands) touch(ctx context.Context, kind string, x, y float64) error {
	points := []any{}
	if kind != "touchEnd" {
		points = append(points, map[string]any{"x": x, "y": y, "id": 1})
	}
	_, err := h.call(ctx, "Input.dispatchTouchEvent", map[string]any{"type": kind, "touchPoints": points}, 0)
	h.x, h.y = x, y
	return err
}

// hold waits for a step's seconds, or least when it gives none.
func hold(ctx context.Context, secs float64, least time.Duration) {
	d := time.Duration(secs * float64(time.Second))
	if d < least {
		d = least
	}
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// clickAt clicks, or taps, at a place in the window.
func (h *pageHands) clickAt(ctx context.Context, x, y, secs float64, twice bool) error {
	times := 1
	if twice {
		times = 2
	}
	for n := 1; n <= times; n++ {
		if h.scr.Touch {
			if err := h.touch(ctx, "touchStart", x, y); err != nil {
				return err
			}
			hold(ctx, secs, 60*time.Millisecond)
			if err := h.touch(ctx, "touchEnd", x, y); err != nil {
				return err
			}
			continue
		}
		if err := h.mouse(ctx, "mouseMoved", x, y, false, 0); err != nil {
			return err
		}
		if err := h.mouse(ctx, "mousePressed", x, y, true, n); err != nil {
			return err
		}
		hold(ctx, secs, 60*time.Millisecond)
		if err := h.mouse(ctx, "mouseReleased", x, y, false, n); err != nil {
			return err
		}
	}
	return nil
}

func (h *pageHands) click(ctx context.Context, s pageStep) (string, bool, error) {
	f, why, err := h.spot(ctx, s.On)
	h.log.mu.Lock()
	h.log.pressed = err == nil && why == "" && f.Button && f.Under == ""
	h.log.mu.Unlock()
	if err != nil || why != "" {
		return why, false, err
	}
	_ = h.eval(ctx, pageStirSoonJS, &h.stir, 0) // what changes from here on is the click's doing
	if err := h.clickAt(ctx, f.X, f.Y, s.Secs, s.Twice); err != nil {
		return "", false, err
	}
	did := "clicked"
	if h.scr.Touch {
		did = "tapped"
	}
	switch {
	case f.Under != "":
		return fmt.Sprintf("%s where %s is, but `%s` is over it there and got the %s", did, f.called(), f.Under, map[bool]string{true: "tap", false: "click"}[h.scr.Touch]), true, nil
	case f.Off:
		return did + " " + f.called() + ", which is disabled", true, nil
	case f.Tag == "select": // and the keys pressed next go nowhere, as engines found out a round later
		return did + " " + f.called() + "; its list doesn't open in a hidden Chrome: a type step picks one by its words", true, nil
	}
	return did + " " + f.called(), true, nil
}

// key sends one key event.
func (h *pageHands) key(ctx context.Context, kind string, k keyPress, mods int, again bool) error {
	p := map[string]any{"type": kind, "key": k.Key, "code": k.Code, "windowsVirtualKeyCode": k.VK, "modifiers": mods, "autoRepeat": again}
	if kind == "keyDown" {
		text := k.Text
		if mods&8 != 0 && len(text) == 1 && text[0] >= 'a' && text[0] <= 'z' {
			text = strings.ToUpper(text)
			p["key"] = text
		}
		if text == "" || mods&(1|2|4) != 0 { // a key that writes nothing, or a shortcut
			p["type"] = "rawKeyDown"
		} else {
			p["text"], p["unmodifiedText"] = text, k.Text
		}
	}
	_, err := h.call(ctx, "Input.dispatchKeyEvent", p, 0)
	return err
}

// press holds a key down, or some together, for its seconds, and lets them go. A key that's held
// repeats, as a keyboard's does.
func (h *pageHands) press(ctx context.Context, s pageStep) (string, bool, error) {
	said := ""
	if s.On != "" {
		f, why, err := h.spot(ctx, s.On)
		if err != nil || why != "" {
			return why, false, err
		}
		if on, err := h.focus(ctx); err != nil {
			return "", false, err
		} else if !on { // a canvas, say: it's clicked, as a person would before using keys on it
			if err := h.clickAt(ctx, f.X, f.Y, 0, false); err != nil {
				return "", false, err
			}
		}
		said = "in " + f.called()
	}
	keys, _ := keysOf(s.Key)
	mods := 0
	for _, k := range keys {
		mods |= k.Mod
		if err := h.key(ctx, "keyDown", k, mods, false); err != nil {
			return "", false, err
		}
	}
	t0, long := time.Now(), time.Duration(s.Secs*float64(time.Second))
	if last := keys[len(keys)-1]; long > 500*time.Millisecond && last.Mod == 0 {
		hold(ctx, 0.4, 0)
		for time.Since(t0) < long && ctx.Err() == nil {
			if err := h.key(ctx, "keyDown", last, mods, true); err != nil {
				return "", false, err
			}
			hold(ctx, 0, 50*time.Millisecond)
		}
	} else {
		hold(ctx, s.Secs, 60*time.Millisecond)
	}
	for i := len(keys) - 1; i >= 0; i-- {
		mods &^= keys[i].Mod
		if err := h.key(ctx, "keyUp", keys[i], mods, false); err != nil {
			return "", false, err
		}
	}
	if said == "" {
		said = "done"
	}
	return said, true, nil
}

// write types words into what has the focus, a key at a time, as a person would.
func (h *pageHands) write(ctx context.Context, text string) error {
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		k, shift := charKey(r)
		mods := 0
		if shift {
			mods = 8
		}
		if k.Code == "" { // no key writes it: as an input method would
			if _, err := h.call(ctx, "Input.insertText", map[string]any{"text": k.Text}, 0); err != nil {
				return err
			}
			continue
		}
		if err := h.key(ctx, "keyDown", k, mods, false); err != nil {
			return err
		}
		if err := h.key(ctx, "keyUp", k, mods, false); err != nil {
			return err
		}
	}
	return nil
}

func (h *pageHands) focus(ctx context.Context) (bool, error) {
	var on struct {
		OK bool `json:"ok"`
	}
	err := h.eval(ctx, pageFocusJS, &on, 0)
	return on.OK, err
}

func (h *pageHands) typeIn(ctx context.Context, s pageStep) (string, bool, error) {
	what := "what has the focus"
	if s.On != "" {
		f, why, err := h.spot(ctx, s.On)
		if err != nil || why != "" {
			return why, false, err
		}
		what = "`" + f.El + "`"
		if f.Under != "" {
			return fmt.Sprintf("not done: `%s` is over %s there, so it can't be clicked to type in it", f.Under, what), false, nil
		}
		// A menu opens on a click, and what it shows is Chrome's, not the page's: it's only given the focus.
		if f.Tag == "select" || f.Type == "color" || f.Type == "file" || f.Type == "date" || f.Type == "time" {
			if _, err := h.focus(ctx); err != nil {
				return "", false, err
			}
		} else if err := h.clickAt(ctx, f.X, f.Y, 0, false); err != nil {
			return "", false, err
		}
	}
	var field struct {
		None    bool     `json:"none"`
		Done    bool     `json:"done"`
		Set     bool     `json:"set"`
		Field   bool     `json:"field"`
		Holds   bool     `json:"holds"`
		Not     string   `json:"not"`
		Value   string   `json:"value"`
		Options []string `json:"options"`
	}
	if err := h.eval(ctx, pageFieldJS+"("+jsArg(s.Text)+")", &field, 0); err != nil {
		return "", false, err
	}
	switch {
	case field.None:
		return "not done: nothing to type in has the focus (say which with on)", false, nil
	case field.Options != nil:
		return fmt.Sprintf("not done: %s has no such choice. Its choices: %s", what, strings.Join(field.Options, ", ")), false, nil
	case field.Not == "file":
		return "not done: " + what + " takes a file, which can't be given to it here", false, nil
	case field.Not == "checkbox" || field.Not == "radio":
		return "not done: " + what + " is a box to tick: click it", false, nil
	case field.Not == "disabled" || field.Not == "read-only":
		return "not done: " + what + " is " + field.Not, false, nil
	case field.Not != "":
		return "not done: " + what + " isn't something to type in", false, nil
	case field.Done:
		return fmt.Sprintf("%s is now %q", what, field.Value), true, nil
	}
	if s.Text == "" && field.Holds {
		k := namedKeys["backspace"]
		if err := h.key(ctx, "keyDown", k, 0, false); err != nil {
			return "", false, err
		}
		if err := h.key(ctx, "keyUp", k, 0, false); err != nil {
			return "", false, err
		}
	}
	if err := h.write(ctx, s.Text); err != nil {
		return "", false, err
	}
	var holds struct {
		Value string `json:"value"`
	}
	if err := h.eval(ctx, pageHoldsJS, &holds, 0); err != nil {
		return "", false, err
	}
	if holds.Value != s.Text {
		return fmt.Sprintf("%s now holds %q", what, capRunes(holds.Value, 100)), true, nil
	}
	return "typed in " + what, true, nil
}

// glide moves the mouse, or the finger, from where it is to a place, a frame at a time.
func (h *pageHands) glide(ctx context.Context, x, y, secs float64, held bool) error {
	if secs <= 0 {
		secs = 0.4
	}
	x0, y0, n := h.x, h.y, max(8, int(secs*60))
	t0 := time.Now()
	for k := 1; k <= n; k++ {
		at := float64(k) / float64(n)
		px, py := x0+(x-x0)*at, y0+(y-y0)*at
		var err error
		if h.scr.Touch {
			err = h.touch(ctx, "touchMove", px, py)
		} else {
			err = h.mouse(ctx, "mouseMoved", px, py, held, 0)
		}
		if err != nil {
			return err
		}
		if left := time.Duration(at*secs*float64(time.Second)) - time.Since(t0); left > 0 {
			hold(ctx, left.Seconds(), 0)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

func (h *pageHands) drag(ctx context.Context, s pageStep) (string, bool, error) {
	from, why, err := h.spot(ctx, s.On)
	if err != nil || why != "" {
		return why, false, err
	}
	h.x, h.y = from.X, from.Y
	to, why, err := h.spot(ctx, s.To)
	if err != nil || why != "" {
		return strings.Replace(why, "not done: ", "not done: to `"+shortLine(s.To, 60)+"`: ", 1), false, err
	}
	if s.On != "" { // finding to may have scrolled it
		if from, why, err = h.spot(ctx, s.On); err != nil || why != "" {
			return why, false, err
		}
	}
	h.x, h.y = from.X, from.Y
	down, up := func() error { return h.touch(ctx, "touchStart", from.X, from.Y) }, func() error { return h.touch(ctx, "touchEnd", to.X, to.Y) }
	if !h.scr.Touch {
		if err := h.mouse(ctx, "mouseMoved", from.X, from.Y, false, 0); err != nil {
			return "", false, err
		}
		down, up = func() error { return h.mouse(ctx, "mousePressed", from.X, from.Y, true, 1) }, func() error { return h.mouse(ctx, "mouseReleased", to.X, to.Y, false, 1) }
	}
	if err := down(); err != nil {
		return "", false, err
	}
	hold(ctx, 0, 60*time.Millisecond)
	if err := h.glide(ctx, to.X, to.Y, s.Secs, true); err != nil {
		return "", false, err
	}
	hold(ctx, 0, 60*time.Millisecond)
	if err := up(); err != nil {
		return "", false, err
	}
	said := fmt.Sprintf("from %.0f, %.0f to %.0f, %.0f", from.X, from.Y, to.X, to.Y)
	if from.El != "" {
		said = "from " + from.called() + fmt.Sprintf(" to %.0f, %.0f", to.X, to.Y)
	}
	if from.Under != "" {
		said += fmt.Sprintf(", though `%s` is over it there and got the drag", from.Under)
	}
	return said, true, nil
}

func (h *pageHands) move(ctx context.Context, s pageStep) (string, bool, error) {
	if h.scr.Touch {
		return "not done: a touch screen has no mouse to move: drag instead", false, nil
	}
	var stir pageStir
	if err := h.eval(ctx, pageStirJS, &stir, 0); err != nil {
		return "", false, err
	}
	if x, y, far, ok := h.scr.placeOf(s.To); ok && stir.Locked { // a locked mouse goes any distance
		if !far {
			x, y = x-h.x, y-h.y
		}
		secs := s.Secs
		if secs <= 0 {
			secs = 0.4
		}
		var done map[string]any
		err := h.eval(ctx, pageLookJS+"("+jsArg(map[string]any{"x": x, "y": y, "ms": secs * 1000})+")", &done, time.Duration(secs*float64(time.Second)))
		return fmt.Sprintf("the page has the mouse locked, so it was moved by %+.0f, %+.0f", x, y), err == nil, err
	}
	f, why, err := h.spot(ctx, s.To)
	if err != nil || why != "" {
		return why, false, err
	}
	if !h.moved { // it starts from the middle
		if err := h.mouse(ctx, "mouseMoved", h.x, h.y, false, 0); err != nil {
			return "", false, err
		}
	}
	if err := h.glide(ctx, f.X, f.Y, s.Secs, false); err != nil {
		return "", false, err
	}
	if f.El == "" || f.Tag == "body" || f.Tag == "html" {
		return "done", true, nil
	}
	return "over " + f.called(), true, nil
}

func (h *pageHands) scroll(ctx context.Context, s pageStep) (string, bool, error) {
	var stir pageStir
	js, to := "", strings.ToLower(s.To)
	n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimPrefix(to, "+"), "px"), 64)
	if err != nil {
		switch to {
		case "down":
			n, err = float64(h.scr.H)*0.8, nil
		case "up":
			n, err = -float64(h.scr.H)*0.8, nil
		case "top":
			js = `window.scrollTo({ top: 0, behavior: "instant" })`
		case "bottom", "end":
			js = `window.scrollTo({ top: 1e7, behavior: "instant" })`
		}
	}
	switch {
	case js != "":
	case err == nil && h.scr.Touch:
		js = fmt.Sprintf(`window.scrollBy({ top: %g, behavior: "instant" })`, n)
	case err == nil: // the wheel, turned where the mouse is, or over on
		if s.On != "" {
			f, why, err := h.spot(ctx, s.On)
			if err != nil || why != "" {
				return why, false, err
			}
			h.x, h.y = f.X, f.Y
		}
		if _, err := h.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": h.x, "y": h.y, "deltaX": 0, "deltaY": n}, 0); err != nil {
			return "", false, err
		}
		hold(ctx, 0.4, 0)
	default: // to an element
		f, why, err := h.spot(ctx, s.To)
		if err != nil || why != "" {
			return why, false, err
		}
		if err := h.eval(ctx, pageStirJS, &stir, 0); err != nil {
			return "", false, err
		}
		return fmt.Sprintf("to %s; the page is %s down", f.called(), pixelWords(stir.Y)), true, nil
	}
	if js != "" {
		var ok map[string]any
		if err := h.eval(ctx, "(() => { "+js+`; return "{}"; })()`, &ok, 0); err != nil {
			return "", false, err
		}
	}
	if err := h.eval(ctx, pageStirJS, &stir, 0); err != nil {
		return "", false, err
	}
	return fmt.Sprintf("the page is %s down", pixelWords(stir.Y)), true, nil
}

func (h *pageHands) wait(ctx context.Context, s pageStep) (string, bool, error) {
	if s.On == "" {
		hold(ctx, s.Secs, 0)
		return "", true, nil
	}
	secs := s.Secs
	if secs <= 0 {
		secs = 5
	}
	for t0 := time.Now(); ; hold(ctx, 0.1, 0) {
		var f pageFound
		if err := h.eval(ctx, pageFindJS+"("+jsArg(map[string]any{"q": wordsIn(s.On), "stay": true})+")", &f, 0); err != nil {
			return "", false, err
		}
		if !f.Missing && !f.Hidden {
			return fmt.Sprintf("it showed after %.1f s", time.Since(t0).Seconds()), true, nil
		}
		if time.Since(t0).Seconds() >= secs || ctx.Err() != nil {
			what := "nothing on the page matched it"
			if f.Hidden {
				what = "it's there, but didn't show"
			}
			return fmt.Sprintf("not done: %s in %g s", what, secs), false, nil
		}
	}
}

// read evaluates JavaScript in the page, as its console would, and gives its value in words. One that
// throws is an answer too: the steps go on.
func (h *pageHands) read(ctx context.Context, s pageStep) (string, bool, error) {
	res, err := h.call(ctx, "Runtime.evaluate", map[string]any{"expression": s.JS, "awaitPromise": true, "replMode": true, "userGesture": true, "timeout": 5000}, 0)
	if err != nil {
		return "", false, err
	}
	var r struct {
		Result struct {
			Type        string          `json:"type"`
			Subtype     string          `json:"subtype"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
			ObjectID    string          `json:"objectId"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return "", false, err
	}
	if x := r.Exception; x != nil {
		what := x.Text
		if x.Exception != nil && x.Exception.Description != "" {
			what, _, _ = strings.Cut(x.Exception.Description, "\n")
		}
		if strings.Contains(what, "is not defined") {
			what += " (a module script's own names can't be read from outside it: put what you want to read on window)"
		}
		return "it threw " + what, true, nil
	}
	v := ""
	switch {
	case r.Result.ObjectID != "":
		res, err := h.call(ctx, "Runtime.callFunctionOn", map[string]any{"objectId": r.Result.ObjectID, "functionDeclaration": pageReadJS, "returnByValue": true}, 0)
		if err != nil {
			return "", false, err
		}
		var o struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		_ = json.Unmarshal(res, &o)
		if v = o.Result.Value; v == "" {
			v = r.Result.Description
		}
	case r.Result.Type == "undefined":
		v = "undefined"
	case len(r.Result.Value) > 0: // Chrome writes letters outside ASCII as escapes: put back as they are
		var x any
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if json.Unmarshal(r.Result.Value, &x) != nil || enc.Encode(x) != nil {
			b.Reset()
			b.Write(r.Result.Value)
		}
		v = strings.TrimSpace(b.String())
	default: // NaN, Infinity, -0, a bigint
		v = r.Result.Description
	}
	if h.ts != nil && h.ts.whole != nil {
		h.ts.whole.reads = append(h.ts.whole.reads, v)
	}
	return inlineCode(capRunes(v, stepReadMax)), true, nil
}

// pageMark is how far a page's log had got, for what came after (since).
type pageMark struct{ exceptions, errors, failed, went, stayed, unheard, madeUp int }

func (l *pageLog) mark() pageMark {
	l.mu.Lock()
	defer l.mu.Unlock()
	return pageMark{len(l.exceptions), len(l.errors), len(l.failed), len(l.went), l.stayed, l.unheard, l.madeUp}
}

// since is what the page did after a mark, in words: where it went or would have, its dialogs, and
// what broke.
func (l *pageLog) since(m pageMark) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]string(nil), l.went[m.went:]...)
	for _, x := range []struct {
		what string
		list []string
	}{{"a script error came with it", l.exceptions[m.exceptions:]}, {"a console error came with it", l.errors[m.errors:]}, {"it asked for something that didn't load", l.failed[m.failed:]}} {
		if len(x.list) == 0 {
			continue
		}
		s := x.what + ": " + capRunes(x.list[0], 200)
		if n := len(x.list) - 1; n > 0 {
			s += fmt.Sprintf(" (and %d more)", n)
		}
		out = append(out, s)
	}
	return out
}

func (l *pageLog) going() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.leavingFor
}

// stepEvent notes what a page did that its steps are told of: a page it went to, a tab it opened, a
// file it would have saved (l.mu is held).
func (l *pageLog) stepEvent(m cdpMsg) {
	switch m.Method {
	case "Page.loadEventFired":
		l.leavingFor = false
	case "Page.frameNavigated":
		var p struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Frame.ParentID != "" || l.frame == "" { // not the page's own, or the first
			return
		}
		at := l.short(withoutQuery(p.Frame.URL))
		if at == l.at {
			l.went = append(l.went, "the page loaded again")
		} else {
			l.went = append(l.went, "it went to "+at)
		}
		l.at = at
	case "Page.windowOpen":
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(m.Params, &p)
		l.went = append(l.went, "it opened "+l.short(capRunes(p.URL, 200))+" in a new tab")
	case "Browser.downloadWillBegin":
		var p struct {
			Name string `json:"suggestedFilename"`
		}
		_ = json.Unmarshal(m.Params, &p)
		l.went = append(l.went, "it gave a file to download, `"+capRunes(p.Name, 100)+"` (not saved here)")
	case "Page.fileChooserOpened":
		l.went = append(l.went, "it asked for a file (none was given)")
	case "Page.frameRequestedNavigation":
		var p struct {
			URL string `json:"url"`
		}
		if _ = json.Unmarshal(m.Params, &p); strings.HasPrefix(p.URL, "x-mailto:") {
			l.went = append(l.went, "it would open the person's mail program with "+capRunes(p.URL, 200)+" (not here)")
		}
	}
}

func withoutQuery(u string) string {
	u, _, _ = strings.Cut(u, "#")
	u, _, _ = strings.Cut(u, "?")
	return u
}

// mayGo says whether a page's steps may take it to an address: to another page of the chat's folder,
// yes. Elsewhere is called off, and said.
func (l *pageLog) mayGo(frame, netID, u, method string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if frame != l.frame {
		return true // a frame inside it
	}
	if method != "POST" && strings.HasPrefix(u, l.base) {
		l.leavingFor = true
		return true
	}
	if netID != "" {
		if l.calledOff == nil {
			l.calledOff = map[string]bool{}
		}
		l.calledOff[netID] = true
	}
	to := l.short(withoutQuery(u))
	b, _ := url.Parse(l.base)
	x, _ := url.Parse(u)
	switch {
	case method == "POST":
		l.went = append(l.went, "it would send its form to "+to+" (nothing answers that here, so it stayed)")
	case b != nil && x != nil && x.Host == b.Host:
		l.went = append(l.went, fmt.Sprintf("it would go to `%s`, but an address that starts with / isn't in the chat's folder, so it leads nowhere here: write it without the /", x.Path))
	default:
		l.went = append(l.went, "it would go to "+capRunes(to, 200)+", away from the chat's folder, so it stayed")
	}
	return false
}

// dialogAnswer is how a page's dialog is answered, as a person pressing OK would, and what it said.
func dialogAnswer(m cdpMsg) (answer map[string]any, kind, said string) {
	var p struct {
		Message       string `json:"message"`
		Type          string `json:"type"`
		DefaultPrompt string `json:"defaultPrompt"`
	}
	_ = json.Unmarshal(m.Params, &p)
	answer = map[string]any{"accept": true}
	if p.Type == "prompt" {
		answer["promptText"] = p.DefaultPrompt
	}
	return answer, p.Type, capRunes(strings.Join(strings.Fields(p.Message), " "), 120)
}

// heed answers what would hold a page being checked, or take it away while its steps are done: its
// dialogs, and the pages it asks to go to. It says whether an event was one of those.
func (l *pageLog) heed(cc *cdpConn, m cdpMsg) bool {
	if l.debugEvent(cc, m) {
		return true
	}
	answer := func(method string, params any) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = cc.call(ctx, method, params)
	}
	switch m.Method {
	case "Page.javascriptDialogOpening":
		a, kind, said := dialogAnswer(m)
		if kind != "beforeunload" {
			l.mu.Lock()
			if len(l.dialogs) < pageListMax {
				l.dialogs = append(l.dialogs, said)
			}
			l.went = append(l.went, fmt.Sprintf("it opened a dialog, answered OK: %q", said))
			l.mu.Unlock()
		}
		go answer("Page.handleJavaScriptDialog", a)
		return true
	case "Fetch.requestPaused":
		var p struct {
			RequestID string `json:"requestId"`
			FrameID   string `json:"frameId"`
			NetworkID string `json:"networkId"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.RequestID == "" {
			return true
		}
		if l.mayGo(p.FrameID, p.NetworkID, p.Request.URL, p.Request.Method) {
			go answer("Fetch.continueRequest", map[string]any{"requestId": p.RequestID})
		} else {
			go answer("Fetch.failRequest", map[string]any{"requestId": p.RequestID, "errorReason": "Aborted"})
		}
		return true
	}
	return false
}

// readyForSteps makes a page as a person's own before it's opened: it has the focus, what a hidden
// Chrome can't give is stood in for, and nothing it offers to download or asks for is taken.
func readyForSteps(ctx context.Context, cc *cdpConn) {
	_, _ = cc.call(ctx, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	_, _ = cc.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": playStandIns})
	_, _ = cc.call(ctx, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true})
}

// doSteps does a check's steps on the page it has open (frame: its own). It gives what to tell the
// model, a line a step, and how many could be done.
func (ts *toolSet) doSteps(ctx context.Context, cc *cdpConn, log *pageLog, scr pageScreen, steps []pageStep, page, rel, frame string) (told []string, done int) {
	log.mu.Lock()
	log.frame, log.at = frame, "`"+rel+"`"
	log.mu.Unlock()
	pattern := map[string]any{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"}
	if _, err := cc.call(ctx, "Fetch.enable", map[string]any{"patterns": []any{pattern}}); err == nil {
		defer func() { _, _ = cc.call(ctx, "Fetch.disable", nil) }()
	}
	h := &pageHands{ts: ts, cc: cc, log: log, scr: scr}
	return h.run(ctx, steps, page)
}

// stepsTold is the steps as the result gives them.
func stepsTold(told []string, done, all int) string {
	var b strings.Builder
	b.WriteString("Then, as a person would:\n")
	for i, t := range told {
		fmt.Fprintf(&b, "%d. %s\n", i+1, t)
	}
	if left := all - len(told); done < all && left > 0 {
		fmt.Fprintf(&b, "The %s after that %s done.\n", countOf(left, "step", "steps"), map[bool]string{true: "wasn't", false: "weren't"}[left == 1])
	}
	return b.String()
}

// stepsShort is what was done to a page, for the vision model: "after someone clicked `#start` and
// held w".
func stepsShort(steps []pageStep, done int) string {
	var did []string
	for _, s := range steps[:min(done, len(steps))] {
		if s.Do != "read" && s.Do != "wait" {
			did = append(did, strings.ReplaceAll(s.words(), "`", ""))
		}
	}
	if len(did) == 0 {
		return ""
	}
	if len(did) > 6 {
		did = append([]string{"…"}, did[len(did)-6:]...)
	}
	return " Before it was taken, this was done on the page, in order: " + strings.Join(did, "; ") + "."
}

// stepsAt is a check's steps in its line on the page: ", after 3 steps".
func stepsAt(steps []pageStep) string {
	if len(steps) == 0 {
		return ""
	}
	return ", after " + countOf(len(steps), "step", "steps")
}

// phoneTrouble says what a real phone would do with a page that this window doesn't show: with no
// viewport tag it lays the page out as a computer's and shrinks it.
func phoneTrouble(ctx context.Context, cc *cdpConn, scr pageScreen) string {
	var tag struct {
		OK bool `json:"ok"`
	}
	h := &pageHands{cc: cc}
	if h.eval(ctx, pageViewportJS, &tag, 0) != nil || tag.OK {
		return ""
	}
	return fmt.Sprintf("It has no viewport tag, so a real phone would lay it out about 980 pixels wide and shrink it until everything is tiny (here it was laid out at %d): "+
		"put <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"> in its head.\n", scr.W)
}
