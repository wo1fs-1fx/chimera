package main

// What a model can learn from a run that Chimera kept (Dec 26 2026): talks that end in what it should have said, for
// one that's trained to lead (orchestrator/data.py collects them). Only a run that worked has any. Who led it, and
// whether the request's own checks say that it's right too, is for data.py to look at.
//
// The talks are in today's words, whichever version the run had. The answers are the plan as it was carried out, in the
// one form plans are written in (orchPlan.text), and the prompt that the build was made from.
//
// The computers have made-up names, other ones in each run. A model that's to read what there is mustn't learn by heart
// which one has the graphics card, and nothing of the person's network leaves with the examples. For the same reason a
// run can be told in more than one way: with some of what its plan had no use for not there.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// orchLesson is a talk whose last message is what's to be learned.
type orchLesson struct {
	Kind     string        `json:"kind"` // plan, again (one that's put right) or build
	Messages []ChatMessage `json:"messages"`
	Tokens   int           `json:"tokens"` // about
}

// examples are those a run has, or why it has none. Variant 0 is the run as it was. The others have a catalogue with less
// in it (less), and other names again.
func (r *orchRecord) examples(variant int) (out []orchLesson, err error) {
	if ok, why := r.worked(); !ok {
		return nil, errors.New(why)
	}
	if r.Catalogue == nil || len(r.Tries) == 0 {
		return nil, errors.New("it isn't kept whole")
	}
	seed := fnv.New64a()
	fmt.Fprint(seed, r.ID, " ", variant)
	dice := rand.New(rand.NewSource(int64(seed.Sum64())))
	if variant > 0 {
		other := *r
		other.Catalogue, other.Ask = r.less(dice), nil
		r = &other
	}
	if r, err = r.underOtherNames(dice); err != nil {
		return nil, err
	}
	p := r.Plan // as it was carried out: the names in it are the catalogue's own, however the model spelled them
	if wrong := r.Catalogue.check(p, orchPaths(r.Request.Files), orchPaths(r.Request.Made)...); len(wrong) > 0 {
		return nil, fmt.Errorf("its plan wouldn't work today: %s", strings.Join(wrong, "; "))
	}
	talk := r.Ask // with how fast each computer was, which the catalogue doesn't keep
	if r.Words != orchPromptVersion || len(talk) != 2 {
		talk = orchAskPlan(r.Catalogue, r.Request)
	}
	add := func(kind string, talk []ChatMessage, answer string) {
		talk = append(talk[:len(talk):len(talk)], ChatMessage{Role: "assistant", Content: answer})
		out = append(out, orchLesson{Kind: kind, Messages: talk, Tokens: orchTalkTokens(talk)})
	}
	plan := p.text()
	add("plan", talk, plan)
	if n := len(r.Tries); n > 1 {
		before := r.Tries[n-2]
		add("again", orchAskAgain(talk, firstOf(before.Shown, (*orchPlan)(nil).shown(before.Said.Text)), orchWrong(before.Wrong).words()), plan)
	}
	if n := len(r.Briefs); p.Build != nil && n > 0 && len(r.Briefs[n-1].Wrong) == 0 && r.Back != "" {
		prompt := r.Briefs[n-1].Said.Text
		if _, after, ok := strings.Cut(prompt, thinkEnd); ok {
			prompt = after
		}
		add("build", orchAskBuild(talk, plan, r.Back), strings.TrimSpace(prompt))
	}
	return out, nil
}

// less is a run's catalogue without some of what the plan has no use for. It stays one the plan is right for: the
// computers that did something or are named are there, no fewer than there are jobs, and every Head is somewhere.
func (r *orchRecord) less(dice *rand.Rand) *orchCatalogue {
	c := *r.Catalogue
	goes := func() bool { return dice.Intn(5) < 2 }
	tools, jobs := map[string]bool{}, 0
	told := r.Back
	for _, x := range r.Plan.Pieces {
		from, _, _ := strings.Cut(x.Tool, "/")
		tools[from], told = true, told+"\n"+x.Computer+"\n"+x.Prompt
		if x.By == "job" {
			jobs++
		}
	}
	c.NotNow = slices.DeleteFunc(slices.Clone(c.NotNow), func(string) bool { return goes() })
	c.Apps = slices.DeleteFunc(slices.Clone(c.Apps), func(a orchApp) bool { return !tools[a.ID] && goes() })
	programs := map[string]bool{}
	c.Outside = slices.DeleteFunc(slices.Clone(c.Outside), func(o orchOutside) bool {
		if _, seen := programs[o.From]; !seen {
			programs[o.From] = !tools[o.From] && goes()
		}
		return programs[o.From]
	})
	c.Lending = slices.Clone(c.Lending)
	dice.Shuffle(len(c.Lending), func(i, j int) { c.Lending[i], c.Lending[j] = c.Lending[j], c.Lending[i] })
	spare, gone := len(c.Lending)-jobs, map[string]bool{}
	left := func(names []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return gone[n] })
	}
	c.Lending = slices.DeleteFunc(c.Lending, func(d DeviceView) bool {
		onlyOne := slices.ContainsFunc(c.Heads, func(h orchHead) bool { return slices.Equal(left(h.On), []string{d.Name}) })
		if spare > 0 && !onlyOne && !strings.Contains(told, d.Name) && goes() {
			spare, gone[d.Name] = spare-1, true
		}
		return gone[d.Name]
	})
	c.Heads = slices.Clone(c.Heads)
	for i, h := range c.Heads {
		c.Heads[i].On, c.Heads[i].Waits = left(h.On), left(h.Waits)
	}
	return &c
}

// ---------- other names ----------

// orchOtherNames are what people call their computers.
var orchOtherNames = []string{"Attic", "Workshop", "Laptop", "Desk", "Garage", "Loft", "Cabin", "Den", "Basement", "Tower", "Kitchen-PC", "render-box", "old-mac", "Homelab", "mini", "Office", "Bench", "Porch", "couch-laptop",
	"Annex", "Shed", "Studio-B", "north", "south", "Big Mac", "gamer", "Library", "Hallway", "nuc", "Backroom", "Greenhouse", "Upstairs", "spare", "Pebble", "Juniper", "Falcon", "Otter", "Basalt", "Marlin", "Cedar"}

// computers are the names of all a catalogue speaks of, the longest first.
func (c *orchCatalogue) computers() []string {
	names := []string{c.Here}
	for _, d := range c.Lending {
		names = append(names, d.Name)
	}
	for _, h := range c.Heads {
		names = append(append(names, h.On...), h.Waits...)
	}
	for _, o := range c.Outside {
		names = append(names, o.Computer)
	}
	for _, not := range c.NotNow { // "Attic, Den and Loft (off)"
		if at := strings.LastIndex(not, " ("); at >= 0 {
			not = not[:at]
		}
		names = append(names, strings.Split(strings.ReplaceAll(not, " and ", ", "), ", ")...)
	}
	names = slices.DeleteFunc(names, func(n string) bool { return strings.TrimSpace(n) == "" || n == "this computer" })
	slices.SortFunc(names, func(a, b string) int {
		if d := len(b) - len(a); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(names)
}

// underOtherNames is the run with other computers in it, wherever it speaks of one, and with no home folder of anyone's.
func (r *orchRecord) underOtherNames(dice *rand.Rand) (*orchRecord, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	was, low := r.Catalogue.computers(), strings.ToLower(string(b))
	free := slices.DeleteFunc(slices.Clone(orchOtherNames), func(n string) bool { // none that's there, or has one that's there in it
		n = strings.ToLower(n)
		return strings.Contains(low, n) || slices.ContainsFunc(was, func(w string) bool { return strings.Contains(n, strings.ToLower(w)) })
	})
	dice.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	if len(was) > len(free) {
		return nil, fmt.Errorf("it speaks of %d computers, more than there are names for", len(was))
	}
	home, _ := os.UserHomeDir()
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			if len(home) > 1 {
				x = strings.ReplaceAll(x, home, "~")
			}
			for i, n := range was {
				x = replaceWord(x, n, free[i])
			}
			return x
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k])
			}
		}
		return v
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if b, err = json.Marshal(walk(v)); err != nil {
		return nil, err
	}
	other := &orchRecord{}
	return other, json.Unmarshal(b, other)
}

// replaceWord replaces a word or name wherever it stands by itself: not inside another word.
func replaceWord(s, old, with string) string {
	if old == "" || !strings.Contains(s, old) {
		return s
	}
	inWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	var b strings.Builder
	for at := 0; ; {
		i := strings.Index(s[at:], old)
		if i < 0 {
			b.WriteString(s[at:])
			return b.String()
		}
		i += at
		end := i + len(old)
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[end:])
		b.WriteString(s[at:i])
		if i > 0 && inWord(before) || end < len(s) && inWord(after) {
			b.WriteString(old)
		} else {
			b.WriteString(with)
		}
		at = end
	}
}
