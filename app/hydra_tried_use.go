package main

// What a page that's tried out is used with (hydra_tried_round.go): which control is next, what's done with it, and what a
// person would type in a field like that. Much of a page is only there once something else was pressed, so it's kept how one
// gets to what was seen, and each walk goes to where the most is still to be used.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// triedControl is something on the page that can be used.
type triedControl struct {
	Kind, Sort, Sig, Css, Words, Called, Type string
	Empty                                     bool
	Value, Hint, Min, Max, Step               string
	Number, Lines, Form, Leaves               bool
	Under                                     bool     // a window that's open on the page lies over it
	Near                                      []string // the fields a button belongs to
	Options                                   []string
	At                                        int
}

// triedUsing is what was used so far at one size, and what was only seen.
type triedUsing struct {
	sig, sort map[string]int
	missed    map[string]int      // couldn't be reached, that many times
	now       map[string]bool     // and not on the page as it is now: something else is open, say
	seen      map[string]triedWay // by its sig
	drawings  map[string]bool
	keys      bool
}

// triedWay is how one gets to something that was seen: what was done to a page that had just been opened until it was there.
type triedWay struct {
	what triedControl
	by   []triedStep
}

func newTriedUsing() *triedUsing {
	return &triedUsing{sig: map[string]int{}, sort: map[string]int{}, missed: map[string]int{}, now: map[string]bool{}, seen: map[string]triedWay{}, drawings: map[string]bool{}}
}

// left says whether a control is still to be used.
func (u *triedUsing) left(c triedControl) bool {
	most := triedSortMost
	if c.Kind == "thing" || c.Kind == "link" {
		most = triedThingMost
	}
	return u.sig[c.Sig] == 0 && u.sort[c.Sort] < most && u.missed[c.Sig] < 2
}

// next is what's used next: the sort that was used least so far, from top to bottom, then what leads away from here, and last
// what lies under something that's open.
func (u *triedUsing) next(list []triedControl) (triedControl, bool) {
	best, at := triedControl{}, -1
	rank := func(c triedControl) int {
		return u.sort[c.Sort] + map[bool]int{true: 1000}[c.Leaves] + map[bool]int{true: 2000}[c.Under]
	}
	for i, c := range list {
		if u.left(c) && !u.now[c.Sig] && (at < 0 || rank(c) < rank(best)) {
			best, at = c, i
		}
	}
	return best, at >= 0
}

// sees takes in what there is after something was done (sig, with those steps): it's reached by them, and by what brought up
// the thing they were done with, unless there's a shorter way.
func (u *triedUsing) sees(list []triedControl, sig string, steps []triedStep) {
	by := slices.Concat(u.seen[sig].by, steps)
	for _, c := range list {
		if was, had := u.seen[c.Sig]; !had || len(by) < len(was.by) {
			u.seen[c.Sig] = triedWay{c, by}
		}
	}
}

// way is where to go next on a page that has just been opened: to where the most is left to use, by the fewest steps.
func (u *triedUsing) way() (by []triedStep, ok bool) {
	type place struct {
		by []triedStep
		n  int
	}
	places := map[string]*place{}
	for _, sig := range slices.Sorted(maps.Keys(u.seen)) {
		w := u.seen[sig]
		if !u.left(w.what) {
			continue
		}
		key := ""
		for _, s := range w.by {
			key += s.Do + s.Css + s.Put + "\n"
		}
		if places[key] == nil {
			places[key] = &place{by: w.by}
		}
		places[key].n++
	}
	var best *place
	for _, key := range slices.Sorted(maps.Keys(places)) {
		if p := places[key]; best == nil || p.n > best.n || p.n == best.n && len(p.by) < len(best.by) {
			best = p
		}
	}
	if best == nil {
		return nil, false
	}
	return best.by, true
}

// unreachable is said of all that a way was to lead to, when it didn't.
func (u *triedUsing) unreachable(by []triedStep) {
	for sig, w := range u.seen {
		if slices.Equal(w.by, by) {
			u.missed[sig]++
		}
	}
}

// steps are what's done with a control: a button is pressed with the fields as they are, empty ones too, and then once more
// with something in them.
func (c triedControl) steps(list []triedControl, keys bool) []triedStep {
	s := triedStep{Css: c.Css, Words: c.Words, Sort: c.Sort}
	fill := func(c triedControl) triedStep {
		return triedStep{Do: "fill", Css: c.Css, Words: c.Words, Sort: c.Sort, Put: sensible(c), Set: slices.Contains([]string{"date", "time", "month", "week", "datetime-local", "color"}, c.Type)}
	}
	switch c.Kind {
	case "list":
		s.Do, s.Put = "pick", ""
		for i := range c.Options {
			if o := c.Options[(max(c.At, 0)+1+i)%len(c.Options)]; o != "" && (max(c.At, 0)+1+i)%len(c.Options) != c.At {
				s.Put = o
				break
			}
		}
		if s.Put == "" {
			return nil
		}
		return []triedStep{s}
	case "slider":
		s.Do, s.Put = "slide", sliderTo(c)
		return []triedStep{s}
	case "box":
		s.Do = "tick"
		return []triedStep{s}
	case "field":
		f := fill(c)
		out := []triedStep{f}
		empty, enter := f, f
		empty.Put, enter.Do, enter.Put = "", "enter", ""
		switch {
		case f.Set:
		case isSearch(c), c.Number: // people empty it again, to type something else
			out = append(out, empty)
			if c.Number {
				out = append(out, f)
			}
		case !c.Lines && (c.Form || keys):
			out = append(out, enter)
		}
		return out
	}
	s.Do = "press"
	out := []triedStep{s}
	if c.Kind == "button" {
		for _, f := range list {
			if f.Kind == "field" && f.Empty && slices.Contains(c.Near, f.Css) && !isSearch(f) && len(out) < 6 {
				out = append(out, fill(f))
			}
		}
		if len(out) > 1 {
			out = append(out, s)
		}
		if keys && triedStartRe.MatchString(c.Words) { // a game
			k := triedKeys
			k.Long = true
			out = append(out, k)
		}
	}
	return out
}

// whole is a button pressed with all its fields filled in, whatever they hold now.
func (c triedControl) whole(list []triedControl) []triedStep {
	for i := range list {
		list[i].Empty = true
	}
	out := c.steps(list, false)
	return out[min(1, len(out)-1):]
}

var (
	triedStartRe = regexp.MustCompile(`(?i)^\W*(start|play|begin|launch|new game|go|ready)\b`)
	triedKeys    = triedStep{Do: "keys", Sort: triedDrawing + "keys", Put: "ArrowRight ArrowLeft ArrowUp ArrowDown Space Enter w a s d Escape"}
)

func isSearch(c triedControl) bool { return c.Type == "search" || triedSearchRe.MatchString(c.Called) }

var (
	triedSearchRe  = regexp.MustCompile(`(?i)\b(search|find|filter|look up)\b`)
	triedExampleRe = regexp.MustCompile(`(?i)^(?:e\.?\s?g\.?|for example|for instance|like|such as|example)[\s:,]+["'“]?([^"'”…]{1,40})`)
)

// ---------- what a person would type ----------

// sensible is something a person might put in a field, by its kind and by what it's called.
func sensible(c triedControl) string {
	is := func(words string) bool { return regexp.MustCompile(`(?i)\b(` + words + `)\b`).MatchString(c.Called) }
	example := ""
	if m := triedExampleRe.FindStringSubmatch(strings.TrimSpace(c.Hint)); m != nil {
		example, _, _ = strings.Cut(m[1], ",")
		example = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(example), ".…"))
	}
	switch c.Type {
	case "email":
		return "alex@example.com"
	case "url":
		return "https://example.com"
	case "tel":
		return "555 0100"
	case "password":
		return "Sunny-day-12"
	case "color":
		return "#3366cc"
	case "time":
		return firstOf(c.Min, "10:30")
	case "date":
		return withinDates(c, "2006-01-02")
	case "month":
		return withinDates(c, "2006-01")
	case "week":
		y, w := time.Now().ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w)
	case "datetime-local":
		return withinDates(c, "2006-01-02T15:04")
	}
	if isSearch(c) {
		return "a"
	}
	if c.Number || triedNumberRe.MatchString(strings.TrimSpace(c.Hint)) {
		want := 3.0
		switch {
		case is("bill|amount|price|total|cost|costs|budget|salary|income|loan|spent|sum|cash|money|dollars|euros"):
			want = 50
		case is("tip|percent|rate|interest|discount|tax|vat") || strings.Contains(c.Called, "%"):
			want = 15
		case is("year"):
			want = float64(time.Now().Year())
		case is("age"):
			want = 34
		case is("weight|kg|lbs?|pounds"):
			want = 70
		case is("height|cm"):
			want = 175
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(example), 64); err == nil {
			want = v
		}
		lo, err := strconv.ParseFloat(c.Min, 64)
		if err == nil && want < lo {
			want = lo
		}
		if hi, err := strconv.ParseFloat(c.Max, 64); err == nil && want > hi {
			want = hi
		}
		return strconv.FormatFloat(want, 'f', -1, 64)
	}
	switch {
	case example != "":
		return example
	case c.Lines:
		return "Water the plants on Monday, and call the bakery about the cake."
	case is("city|cities|place|where|town|location|destination|from|to"):
		return "Lisbon"
	case is("task|todo|to-do|to do|habit|item|title|note|goal|add|what|activity|chore|new"):
		return "Read ten pages"
	}
	return "Alex"
}

var triedNumberRe = regexp.MustCompile(`^[$€£]?\s?[\d.,]+\s?%?$`)

// withinDates is today, or the day a date field takes that's nearest to it.
func withinDates(c triedControl, form string) string {
	d := time.Now().Format(form)
	if c.Min != "" && d < c.Min {
		return c.Min
	}
	if c.Max != "" && d > c.Max {
		return c.Max
	}
	return d
}

// sliderTo is where a slider is moved: two fifths of its way, or three when it's there about.
func sliderTo(c triedControl) string {
	num := func(s string, or float64) float64 {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			return v
		}
		return or
	}
	lo, hi, step := num(c.Min, 0), num(c.Max, 100), num(c.Step, 1)
	if step <= 0 || c.Step == "any" {
		step = (hi - lo) / 100
	}
	at := func(part float64) float64 {
		n := float64(int((hi-lo)*part/step + .5))
		return lo + n*step
	}
	to := at(.4)
	if is := num(c.Value, lo); to == is {
		to = at(.6)
	}
	s := strconv.FormatFloat(to, 'f', 6, 64)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}
