package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The last look at a pile's answers (hydra_alike.go): whether each stands with its own thing. When a list was cut otherwise than
// its person meant it, or a model left one out, every answer behind it stands with somebody else's mail, and each looks right by
// itself. No program sees that. So a model gets to see some of them, spread over all of the pile with the first and the last
// among them, each beside its thing. Where it says that one doesn't belong, that's looked at once more with more of both, and
// what's still doubted then is named for whoever reads the answers. Nothing is changed for it.

const (
	pileLooksTitle = "Whether each answer is with its own"
	pileLooksPairs = 14
	pileLooksThing = 300 // characters of a thing, and of its answer, at the first look
	pileLooksMore  = 1500
	pileLooksTime  = 60 * time.Second
	pileLooksLeast = 8 // words of an answer: from "orders" alone nobody can tell whose it is
)

const pileLooksWords = `Somebody had the same job done for %d %s. A program has put each answer with its %s, and it may have counted wrongly somewhere: then an answer stands with another one's. Here are some of them, each %s and below it the answer it has got:

%s

Does each answer belong to the %s it stands with? It needn't be good or right. The only question is whether it was written about this one and no other: look at names, numbers, dates, the language and what it's about.
Write a line for each and nothing else: "1: YES", "1: NO" when it's plainly about another one, or "1: ?" when nobody could tell.`

var pileLooksRe = regexp.MustCompile(`(?im)^[\s*•>-]*(\d{1,2})[\s*]*[:.)][\s*]*(YES|NO)\b`)

// strays is the things whose answers seem to be about another one, by their places.
func (h *alikeRun) strays() (bad []int) {
	p, l := h.r.p, h.l
	if p.made || l.stopped() {
		return nil
	}
	h.r.mu.Lock()
	got := map[int]pileAnswer{}
	var there []int
	for i := range p.things {
		if a, ok := h.r.got[i]; ok && a.whole() && len(strings.Fields(p.answerWords(a))) >= pileLooksLeast {
			got[i], there = a, append(there, i)
		}
	}
	h.r.mu.Unlock()
	if len(there) < 2 {
		return nil
	}
	some := there
	if n := len(there); n > pileLooksPairs {
		some = nil
		for k := range pileLooksPairs {
			some = append(some, there[k*(n-1)/(pileLooksPairs-1)])
		}
	}
	look := func(which []int, most int) (no []int) {
		var pairs strings.Builder
		for k, i := range which {
			fmt.Fprintf(&pairs, "%d.\n%s: %s\nANSWER: %s\n\n", k+1, strings.ToUpper(p.one), cutAtWord(strings.TrimSpace(p.things[i].text), most), cutAtWord(p.answerWords(got[i]), most))
		}
		said, chat := h.r.looks(l.ctx, fmt.Sprintf(pileLooksWords, len(p.things), p.many, p.one, p.one, strings.TrimSpace(pairs.String()), p.one), 40+8*len(which))
		for _, m := range pileLooksRe.FindAllStringSubmatch(said, -1) {
			if k, _ := strconv.Atoi(m[1]); k > 0 && k <= len(which) && strings.EqualFold(m[2], "no") && !slices.Contains(no, which[k-1]) {
				no = append(no, which[k-1])
			}
		}
		if said != "" {
			l.says(chat, map[bool]string{true: "yes", false: "doubted: " + p.which(no)}[len(no) == 0])
		}
		return no
	}
	if bad = look(some, pileLooksThing); len(bad) > 0 && !l.stopped() {
		bad = look(bad, pileLooksMore)
	}
	slices.Sort(bad)
	return bad
}

// looks asks that question as the parts were asked theirs: in the same window, or Ollama would load its model anew for it.
func (r *pileRun) looks(ctx context.Context, words string, tokens int) (said, chat string) {
	r.mu.Lock()
	need := r.need
	r.mu.Unlock()
	req := r.t.bySize(submitReq{Private: r.req.Private, Messages: []ChatMessage{{Role: "user", Content: words}}, Prefer: "part", PreferModel: r.like, TaskWork: true, Think: "off", NeedCtx: need,
		Options: map[string]any{"num_predict": tokens}, Purpose: "Hydra: whether each answer is with its own"})
	g := &pileGo{asked: time.Now(), look: true}
	g.ctx, g.stop = context.WithTimeout(ctx, pileLooksTime)
	defer g.stop()
	var text strings.Builder
	r.shown().asks(g, req.Messages)
	ev := r.t.prompt(g.ctx, req, func(ev genEvent) {
		switch ev.Type {
		case "delta":
			text.WriteString(ev.Content)
		case "replay", "requeued":
			text.Reset()
			text.WriteString(ev.Content)
		}
		r.shown().hears(g, ev)
	})
	r.shown().hears(g, ev)
	if h, is := r.seen.(*alikeRun); is && ev.Type == "done" {
		if st := h.of(g); st != nil {
			st.mu.Lock()
			chat = st.chat
			st.mu.Unlock()
		}
		return strings.TrimSpace(text.String()), chat
	}
	return "", ""
}

// answerWords is an answer as somebody reads it who is to say what it's about.
func (p *pile) answerWords(a pileAnswer) string {
	if a.text != "" || a.fields == nil {
		return a.text
	}
	var out []string
	for _, f := range p.fields {
		if s := valueWords(a.fields[f.name]); s != "" {
			out = append(out, f.name+": "+s)
		}
	}
	return strings.Join(out, "\n")
}

// straysWords says it for the person.
func (p *pile) straysWords(bad []int) string {
	switch len(bad) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("The answer to %s seems to be about another %s: look at it first, and at those around it.", p.call(bad[0]), p.one)
	}
	return fmt.Sprintf("Answers may stand with the wrong %s: %s seem to be about others. Look at these first, and at those around them.", p.many, p.which(bad))
}
