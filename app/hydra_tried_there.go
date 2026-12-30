package main

// What a page held at the very moment it broke (hydra_tried_sure.go). The line alone sends a model astray: told that
// `price(s)` had failed for a share that's undefined, called with `price(sym)`, it changed how the fields were read, and
// `sym` stayed null (Dec 29 2026). So the error is brought about once more with the page stopped where it throws, and the
// names on that line, and on the lines that called it, are read there. A loop that never ends is looked into the same way
// (page_stuck_rounds.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	thereFrames = 3 // the line it broke on, and two that led there
	thereNames  = 5 // names told of each
)

// heldThere says what the names held where a script error was thrown, "" when that can't be told.
func (r *triedRound) heldThere(ctx context.Context, x *triedRig, f *triedFault) string {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cc := x.rig.cc
	w := &triedWalk{Narrow: f.Narrow}
	look := &triedRound{page: r.page, Used: map[string]bool{}, src: maps.Clone(r.src), odd: true}
	var a triedAfter
	if n := len(f.Steps); n > 0 {
		var err error
		if a, err = x.open(ctx); err != nil {
			return ""
		}
		for _, s := range f.Steps[:n-1] {
			if cant, broke, err := look.step(ctx, x, w, s, &a); cant != "" || broke || err != nil {
				return ""
			}
		}
	}
	if _, err := cc.call(ctx, "Debugger.setPauseOnExceptions", map[string]any{"state": "uncaught"}); err != nil {
		return ""
	}
	at, over := make(chan json.RawMessage, 1), make(chan struct{})
	defer func() {
		off, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, _ = cc.call(off, "Debugger.setPauseOnExceptions", map[string]any{"state": "none"})
		_, _ = cc.call(off, "Debugger.resume", nil)
		<-over
	}()
	x.stops = at
	if len(f.Steps) > 0 {
		x.log.mu.Lock()
		x.log.pause = at
		x.log.mu.Unlock()
	}
	go func() {
		defer close(over)
		defer hydraNet("a page's tryout", nil)
		if n := len(f.Steps); n > 0 {
			_, _ = x.do(ctx, f.Steps[n-1])
			hold(ctx, 0, 400*time.Millisecond) // it may come a moment later
		} else {
			_, _ = x.open(ctx)
		}
		x.stops = nil
	}()
	var stopped json.RawMessage
	select {
	case stopped = <-at:
	case <-over:
		return ""
	case <-ctx.Done():
		return ""
	}
	var why struct {
		Data struct {
			Description string `json:"description"`
		} `json:"data"`
	}
	_ = json.Unmarshal(stopped, &why)
	if first, _, _ := strings.Cut(why.Data.Description, "\n"); first == "" || !strings.Contains(f.Key, plainNumbers(first)) {
		return "" // another one
	}
	var out []string
	for _, fr := range framesOf(stopped) {
		if len(out) == thereFrames {
			break
		}
		x.log.mu.Lock()
		u := x.log.scripts[fr.At.Script]
		x.log.mu.Unlock()
		if !strings.HasPrefix(u, x.log.base) {
			continue
		}
		file := x.log.short(withoutQuery(u))
		names := thereNamesOf(lineOf(r.src[r.page.fileOf(file)], fr.At.Line+1), fr.At.Column)
		if len(names) == 0 {
			continue
		}
		res, err := cc.call(ctx, "Debugger.evaluateOnCallFrame", map[string]any{"callFrameId": fr.ID, "expression": thereValuesJS(names), "returnByValue": true, "silent": true, "timeout": 400})
		var v struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		held := map[string]string{}
		if err != nil || json.Unmarshal(res, &v) != nil || json.Unmarshal([]byte(v.Result.Value), &held) != nil {
			continue
		}
		missing := func(n string) bool { return held[n] == "null" || held[n] == "undefined" || held[n] == "NaN" }
		slices.SortStableFunc(names, func(a, b string) int { // what isn't there comes first
			return map[bool]int{true: 0, false: 1}[missing(a)] - map[bool]int{true: 0, false: 1}[missing(b)]
		})
		var said []string
		for _, n := range names {
			if h, ok := held[n]; ok && len(said) < thereNames {
				said = append(said, "`"+n+"` is "+h)
			}
		}
		if len(said) > 0 {
			in := ""
			if file != "the page" {
				in = " of " + file
			}
			out = append(out, fmt.Sprintf("on line %d%s %s", fr.At.Line+1, in, andList(said)))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return ". Just then, " + strings.Join(out, "; ")
}

// thereNamesOf are the names a line goes by. Of a very long one, as in a file without line breaks, those around the place.
func thereNamesOf(line string, col int) []string {
	if len(line) > 400 {
		at := min(max(byteAt(line, col+1), 0), len(line))
		line = line[max(0, at-160):min(len(line), at+160)]
	}
	var out []string
	for _, n := range loopNames(line) {
		if regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(n) + `\s*=(?:[^=>]|$)`).MatchString(line) {
			continue // it's only being set there
		}
		out = append(out, n)
		for { // of trade.share.name also trade.share, and trade: one of them is what's missing
			i := strings.LastIndexByte(n, '.')
			if i < 0 || strings.HasPrefix(n, "this.") && strings.Count(n, ".") == 1 {
				break
			}
			if n = n[:i]; !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out[:min(len(out), 24)]
}

// thereValuesJS reads the names where the script is stopped, each in a few words. What can't be read there, and functions, are
// left out.
func thereValuesJS(names []string) string {
	var b strings.Builder
	b.WriteString("(()=>{const o={},say=(v)=>{const t=typeof v;if(v===undefined||v===null||t==='number'||t==='boolean'||t==='bigint')return String(v);if(t==='string')return JSON.stringify(v.slice(0,60));if(t!=='object')return;" +
		"if(Array.isArray(v)||ArrayBuffer.isView(v))return v.length?'a list of '+v.length:'an empty list';if(v instanceof Map||v instanceof Set)return 'a '+v.constructor.name+' of '+v.size;" +
		"if(v instanceof Element)return '<'+v.tagName.toLowerCase()+(v.id?' id=\"'+v.id+'\"':'')+'>';if(v===window||v===document)return;const k=Object.keys(v);return k.length?'an object with '+k.slice(0,8).join(', ')+(k.length>8?' and '+(k.length-8)+' more':''):'an empty object'};" +
		"const r=(k,f)=>{try{const s=say(f());if(s!==undefined)o[k]=s}catch(e){}};")
	for _, n := range names {
		fmt.Fprintf(&b, "r(%s,()=>%s);", jsArg(n), n)
	}
	b.WriteString("return JSON.stringify(o)})()")
	return b.String()
}
