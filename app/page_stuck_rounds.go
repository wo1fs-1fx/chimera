package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Why a loop never ends. Its line alone doesn't always tell: Qwen 4 was told twice that `do{x=R(i,1)*2-1; …}while(…)`
// runs without end, and changed the condition both times. R gives the same number for the same i, so x was the same
// each time round; that's what it had to hear. A stopped loop is walked through a few rounds, step by step, and the
// numbers it goes by are read at the same place in each.

const (
	roundsTime  = 4 * time.Second        // for all of it
	roundsSteps = 160                    // a walk's steps: a few rounds of most loops
	roundsWalk  = 800 * time.Millisecond // and its time: some steps take 20 ms
	stepOutTime = 250 * time.Millisecond // a function that isn't left in that is the one that never ends
	roundsLooks = 8                      // later looks at it, a stretch at full speed between them
	roundsNames = 6                      // so many are told
)

// stuckFrame is a function on the stack of a stopped script.
type stuckFrame struct {
	ID   string `json:"callFrameId"`
	Name string `json:"functionName"`
	At   struct {
		Script string `json:"scriptId"`
		Line   int    `json:"lineNumber"`
		Column int    `json:"columnNumber"`
	} `json:"location"`
}

// stuckRound is what a loop's names held as it came by a place.
type stuckRound struct {
	line, column int
	vals         map[string]string
}

// askStop has Chrome do something that ends with the script stopped again, and gives its stack; none when it doesn't stop in time.
func (l *pageLog) askStop(ctx context.Context, cc *cdpConn, method string, wait time.Duration) []stuckFrame {
	at := make(chan json.RawMessage, 1)
	l.mu.Lock()
	l.pause = at
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.pause == at {
			l.pause = nil
		}
		l.mu.Unlock()
	}()
	if _, err := cc.call(ctx, method, nil); err != nil {
		return nil
	}
	select {
	case p := <-at:
		return framesOf(p)
	case <-time.After(wait):
	case <-ctx.Done():
	}
	return nil
}

func framesOf(params json.RawMessage) []stuckFrame {
	var p struct {
		Frames []stuckFrame `json:"callFrames"`
	}
	_ = json.Unmarshal(params, &p)
	return p.Frames
}

// roundAndRound says why a stopped script's loop doesn't end, by what's the same in it each time round ("" when that
// can't be told). The script is stopped before and after.
func (l *pageLog) roundAndRound(parent context.Context, cc *cdpConn, now []stuckFrame) string {
	ctx, cancel := context.WithTimeout(parent, roundsTime)
	defer cancel()
	held := true // the script is stopped now
	ask := func(method string, wait time.Duration) []stuckFrame {
		fs := l.askStop(ctx, cc, method, wait)
		held = fs != nil
		return fs
	}
	defer func() {
		if !held {
			l.askStop(parent, cc, "Debugger.pause", time.Second)
		}
	}()
	// the function that's never left: what it called ends, so a step out of that comes back
	depth := len(now)
	for {
		out := ask("Debugger.stepOut", stepOutTime)
		if out == nil {
			break
		}
		if len(out) >= depth || len(out) == 0 { // it ended, and something else runs
			return ""
		}
		depth = len(out)
	}
	// in is the loop's own function wherever it's stopped, and top whether it's stopped right there
	in := func(fs []stuckFrame) (f stuckFrame, top bool) {
		if len(fs) < depth || depth == 0 {
			return f, false
		}
		return fs[len(fs)-depth], len(fs) == depth
	}
	lo, hi, script := -1, -1, ""
	saw := func(f stuckFrame) {
		if lo < 0 || f.At.Line < lo {
			lo = f.At.Line
		}
		hi = max(hi, f.At.Line)
		script = f.At.Script
	}
	// stop has it stopped in the loop's own function, wherever it is by now
	stop := func() bool {
		fs := ask("Debugger.pause", time.Second)
		for i := 0; i < 20 && fs != nil; i++ {
			f, top := in(fs)
			if f.ID == "" {
				return false
			}
			saw(f)
			if top {
				return true
			}
			fs = ask("Debugger.stepOut", stepOutTime)
		}
		return false
	}
	run := func(d time.Duration) {
		_, _ = cc.call(ctx, "Debugger.resume", nil)
		held = false
		time.Sleep(d)
	}
	// walk goes through it step by step; read has what each step shows, and says when that's enough
	walk := func(read func(stuckFrame) bool) {
		for i, end := 0, time.Now().Add(roundsWalk); i < roundsSteps && time.Now().Before(end) && ctx.Err() == nil; i++ {
			if f, _ := in(ask("Debugger.stepOver", stepOutTime)); f.ID == "" || read(f) {
				return
			}
		}
	}
	if !stop() {
		return ""
	}
	l.mu.Lock()
	url, start := l.scripts[script], l.starts[script]
	l.mu.Unlock()
	if !strings.HasPrefix(url, l.base) { // a library's own
		return ""
	}
	walk(func(f stuckFrame) bool { saw(f); return false })
	for range 3 { // what it does at other times, a long inner loop done
		if run(30 * time.Millisecond); !stop() {
			return ""
		}
	}
	res, err := cc.call(ctx, "Debugger.getScriptSource", map[string]any{"scriptId": script})
	var src struct {
		Text string `json:"scriptSource"`
	}
	if err != nil || json.Unmarshal(res, &src) != nil {
		return ""
	}
	lines := strings.Split(src.Text, "\n")
	lo, hi = lo-start, hi-start
	if lo < 0 || hi >= len(lines) || hi-lo > 60 {
		return ""
	}
	// An inner loop of many rounds is where it's nearly always met, and the one around it is what never ends.
	names := loopNames(strings.Join(lines[lo:hi+1], "\n"))
	for _, n := range loopNames(loopsAround(lines, lo)) {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	look := loopValuesJS(names)
	var rounds []stuckRound
	read := func(f stuckFrame) bool {
		res, err := cc.call(ctx, "Debugger.evaluateOnCallFrame", map[string]any{"callFrameId": f.ID, "expression": look, "returnByValue": true, "throwOnSideEffect": true, "timeout": 200})
		var r struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		r2 := stuckRound{line: f.At.Line, column: f.At.Column}
		if err == nil && json.Unmarshal(res, &r) == nil && json.Unmarshal([]byte(r.Result.Value), &r2.vals) == nil {
			rounds = append(rounds, r2)
		}
		return false
	}
	walk(read)
	// Step by step a number that runs away and an inner loop's counter look alike: the counter starts over sooner or later.
	if seen := bestPlace(rounds); seen != nil {
		for range roundsLooks {
			if run(15 * time.Millisecond); !stop() {
				break
			}
			walk(func(f stuckFrame) bool { return f.At.Line == seen[0].line && f.At.Column == seen[0].column && !read(f) })
		}
	}
	return roundWords(names, rounds)
}

var (
	jsQuotedRe = regexp.MustCompile("(?s)'(?:[^'\\\\\n]|\\\\.)*'|\"(?:[^\"\\\\\n]|\\\\.)*\"|`(?:[^`\\\\]|\\\\.)*`|//[^\n]*|/\\*.*?\\*/")
	jsPathRe   = regexp.MustCompile(`[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*`)
	jsHeadRe   = regexp.MustCompile(`\b(?:while|for)\s*\(`)
	// words of the language, and what's the same on every page
	jsWords = strings.Fields("let const var for while do if else return new typeof function in of true false null undefined break continue switch case default throw try catch finally delete void instanceof await async yield class extends super import export " +
		"Math THREE console document window performance Number Infinity NaN Array Object JSON Date String Map Set Float32Array Uint8Array Uint16Array Uint32Array Int32Array Uint8ClampedArray globalThis")
)

// loopsAround are the heads of the loops that a line stands in, up to the function it's in: "while (placed < want);".
func loopsAround(lines []string, at int) string {
	code := blankScript(strings.Join(lines[max(0, at-80):at], "\n"))
	var heads string
	open := 0
	for i := len(code) - 1; i >= 0; i-- {
		switch code[i] {
		case '}':
			open++
		case '{':
			if open--; open >= 0 {
				continue
			}
			open = 0 // it stands in this block
			before := strings.TrimRight(code[:i], " \t\n")
			if strings.HasSuffix(before, "=>") {
				return heads
			}
			if !strings.HasSuffix(before, ")") {
				continue // do, else, or a block of its own
			}
			j, deep := len(before)-1, 0
			for ; j >= 0; j-- {
				if before[j] == ')' {
					deep++
				} else if before[j] == '(' {
					if deep--; deep == 0 {
						break
					}
				}
			}
			if j < 0 {
				return heads
			}
			switch word := jsWordBefore(before[:j]); word {
			case "while", "for":
				heads = word + before[j:] + ";\n" + heads
			case "if", "switch", "catch", "with":
			default: // a function's or a method's
				return heads
			}
			i = j
		}
	}
	return heads
}

// jsWordBefore is the word a piece of code ends with.
func jsWordBefore(code string) string {
	code = strings.TrimRight(code, " \t\n")
	i := len(code)
	for i > 0 && (code[i-1] == '_' || code[i-1] == '$' || code[i-1] >= '0' && code[i-1] <= '9' || code[i-1]|0x20 >= 'a' && code[i-1]|0x20 <= 'z') {
		i--
	}
	return code[i:]
}

// blankScript has spaces where a script's code holds words and comments.
func blankScript(code string) string {
	return jsQuotedRe.ReplaceAllStringFunc(code, func(s string) string { return strings.Repeat(" ", len(s)) })
}

// loopNames are the names a loop's text goes by, those in its heads first: `x`, `p.x`, `this.n`; of what's only called
// (`stars.push(…)`) what it's called on.
func loopNames(code string) []string {
	code = blankScript(code)
	head := make([]bool, len(code))
	for _, m := range jsHeadRe.FindAllStringIndex(code, -1) {
		for i, open := m[1], 1; i < len(code) && open > 0; i++ {
			switch code[i] {
			case '(':
				open++
			case ')':
				open--
			}
			head[i] = true
		}
	}
	var first, then []string
	for _, m := range jsPathRe.FindAllStringIndex(code, -1) {
		if m[0] > 0 && (code[m[0]-1] == '.' && !strings.HasSuffix(code[:m[0]], "...") || code[m[0]-1] >= '0' && code[m[0]-1] <= '9') {
			continue
		}
		path := code[m[0]:m[1]]
		if rest := strings.TrimLeft(code[m[1]:], " \t\n"); strings.HasPrefix(rest, "(") {
			i := strings.LastIndexByte(path, '.')
			if i < 0 {
				continue
			}
			path = path[:i]
		}
		if root, _, more := strings.Cut(path, "."); slices.Contains(jsWords, root) || root == "this" && !more || slices.Contains(first, path) {
			continue
		}
		if head[m[0]] {
			first = append(first, path)
			then = slices.DeleteFunc(then, func(s string) bool { return s == path })
		} else if !slices.Contains(then, path) {
			then = append(then, path)
		}
	}
	out := append(first, then...)
	return out[:min(len(out), 40)]
}

// loopValuesJS reads the names where the script is stopped: a number, a word or a yes or no as it is, of a list how
// much it holds. What can't be read there, or isn't one of those, is left out.
func loopValuesJS(names []string) string {
	var b strings.Builder
	b.WriteString("(()=>{const o={};const r=(k,f)=>{try{const v=f(),t=typeof v;if(t==='number'||t==='boolean'||t==='bigint'||v===null)o[k]=String(v);else if(t==='string')o[k]=JSON.stringify(v.slice(0,40));" +
		"else if(Array.isArray(v)||ArrayBuffer.isView(v))o[k+'.length']=String(v.length);else if(v instanceof Map||v instanceof Set)o[k+'.size']=String(v.size)}catch(e){}};")
	for _, n := range names {
		fmt.Fprintf(&b, "r(%s,()=>%s);", jsArg(n), n)
	}
	b.WriteString("return JSON.stringify(o)})()")
	return b.String()
}

// bestPlace is what the rounds showed at one place in the loop: one that was come by at least twice, and shows the most.
func bestPlace(rounds []stuckRound) (best []stuckRound) {
	type place struct{ line, column int }
	by := map[place][]stuckRound{}
	for _, r := range rounds {
		p := place{r.line, r.column}
		by[p] = append(by[p], r)
	}
	for _, rs := range by {
		if len(rs) < 2 {
			continue
		}
		if best == nil {
			best = rs
			continue
		}
		a, b := rs[0], best[0]
		if n, m := len(a.vals), len(b.vals); n > m || n == m && (a.line > b.line || a.line == b.line && a.column > b.column) {
			best = rs
		}
	}
	return best
}

// roundWords puts into words what the rounds showed.
func roundWords(names []string, rounds []stuckRound) string {
	best := bestPlace(rounds)
	if best == nil {
		return ""
	}
	var same, on, change []string
	told := map[string]bool{}
	for _, n := range names {
		for _, k := range []string{n, n + ".length", n + ".size"} {
			if told[k] { // `list.length` by name, and as what `list` holds
				continue
			}
			told[k] = true
			var vs []string
			for _, r := range best {
				if v, ok := r.vals[k]; ok {
					vs = append(vs, v)
				}
			}
			if len(vs) < 2 {
				continue
			}
			first, last := vs[0], vs[len(vs)-1]
			switch {
			case !slices.ContainsFunc(vs, func(v string) bool { return v != first }):
				same = append(same, "`"+k+"` is "+shortNumber(first))
			case goesOn(vs):
				on = append(on, "`"+k+"` goes on and on (it was "+shortNumber(first)+", then "+shortNumber(last)+")")
			default:
				change = append(change, "`"+k+"`")
			}
		}
	}
	all := len(on)+len(change) == 0
	same, on, change = same[:min(len(same), roundsNames)], on[:min(len(on), 2)], change[:min(len(change), 4)]
	switch {
	case len(same) == 0 && len(on) == 0:
		return ""
	case all:
		// The reason alone didn't help models more than the line did (2 of 5 right either way); with what would end it 4 of 4 were (Dec 25 2026).
		return "each time round " + andList(same) + ", so nothing changes and it never ends: something in it has to be different each time round, such as a counter that goes up and goes into them"
	case len(same) == 0:
		return "in it " + andList(on)
	}
	s := "each time round " + andList(same)
	if len(on) > 0 {
		s += ", while " + andList(on)
	} else {
		s += ", and only " + andList(change) + map[bool]string{true: " changes", false: " change"}[len(change) == 1]
	}
	return s
}

// goesOn: numbers that only ever grow, or only ever shrink, looked at often enough for that to be no chance.
func goesOn(vs []string) bool {
	if len(vs) < 5 {
		return false
	}
	up, down, was := true, true, math.NaN()
	for _, v := range vs {
		x, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(x) {
			return false
		}
		if !math.IsNaN(was) {
			up, down = up && x >= was, down && x <= was
		}
		was = x
	}
	return up != down
}

// shortNumber is a number with four places that count.
func shortNumber(s string) string {
	x, err := strconv.ParseFloat(s, 64)
	if err != nil || x == math.Trunc(x) {
		return s
	}
	return strconv.FormatFloat(x, 'g', 4, 64)
}
