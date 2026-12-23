package main

// Docs in a chat (docs.go). With a chat's Docs switch on (Session.Docs: the collections it
// answers from), each message of yours is searched for in them before the model answers,
// and the best passages go with it, numbered, after your words: the docs line, kept on the
// message (DocsLine, DocHits) so later turns and Write again send the same ones (Edit
// searches again). The model is asked to answer from them and cite them as [1], [2]; a
// number it cites that it wasn't given is pointed out under the reply. For chats on Ollama
// models, here or on another computer; engines get tools for it later (the plan).

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	docsHitsMax   = 8    // passages a message goes with at most
	docsTokensMax = 3000 // and the tokens they take
)

// validIDs keeps the ids of collections that are there, once each.
func (d *DocStore) validIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if _, ok := d.Get(id); ok && !contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// docsQueries is what a message is searched by: its words (a long one by its start and
// end), and for a short follow-up ("and its engine?") also with the message of yours before
// it, which counts half, so "its" finds the machine without the old question winning.
func docsQueries(earlier []SessionMessage, text string) []docQuery {
	q := strings.TrimSpace(text)
	if r := []rune(q); len(r) > 2000 {
		q = string(r[:1000]) + "\n" + string(r[len(r)-1000:])
	}
	out := []docQuery{{q, 1}}
	if len(strings.Fields(q)) >= 8 {
		return out
	}
	for i := len(earlier) - 1; i >= 0; i-- {
		if m := earlier[i]; m.Role == "user" && strings.TrimSpace(m.Content) != "" {
			prev := []rune(strings.TrimSpace(m.Content))
			if len(prev) > 400 {
				prev = prev[:400]
			}
			return append(out, docQuery{string(prev) + "\n" + q, 0.5})
		}
	}
	return out
}

// docsBudget is how many characters of passages a message can go with: a quarter of the
// model's window when it's known, at most docsTokensMax tokens (3 characters a token, as
// estimateTokens counts), 2,400 tokens when it isn't.
func docsBudget(window int) int {
	tokens := 2400
	if window > 0 {
		tokens = min(docsTokensMax, window/4)
	}
	return tokens * 3
}

// fitHits keeps the best hits that fit in budget characters (the first always, cut if it
// has to be) and numbers them.
func fitHits(hits []DocHit, budget int) []DocHit {
	var out []DocHit
	used := 0
	for _, h := range hits {
		if len(out) >= docsHitsMax {
			break
		}
		if used+len(h.Text) > budget {
			if len(out) > 0 {
				break
			}
			r := []rune(h.Text)
			if len(r) > budget {
				h.Text = string(r[:budget]) + "…"
			}
		}
		used += len(h.Text)
		h.N = len(out) + 1
		out = append(out, h)
	}
	return out
}

// docsWhere is how a passage is named: its file, page and headings.
func docsWhere(h DocHit) string {
	where := h.Name
	if h.Page > 0 {
		where += fmt.Sprintf(", page %d", h.Page)
	}
	if h.Heading != "" {
		where += " · " + h.Heading
	}
	return where
}

// docsLine is what the model is given with a message: how to use the passages, then each,
// numbered, its words in a fence they can't close.
func docsLine(hits []DocHit, names []string) string {
	var b strings.Builder
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = strconv.Quote(n)
	}
	fmt.Fprintf(&b, "[Chimera: passages from the person's own documents (%s), found for this message by searching them. Answer from them where they cover it, and cite each passage you use by its number in brackets, like [1]. Say so when they don't cover something, and never cite a number that isn't below.]", strings.Join(q, ", "))
	for _, h := range hits {
		fence := tickFence(h.Text)
		fmt.Fprintf(&b, "\n\n[%d] %s\n%s\n%s\n%s", h.N, docsWhere(h), fence, h.Text, fence)
	}
	return b.String()
}

// applyDocs searches a message's chat's collections for it and puts the passages on the
// history's newest message, kept on the message for later turns. It gives the history and
// how many passages the message went with (those it was given before, for Write again).
func (g *GenManager) applyDocs(ctx context.Context, gen *generation, history []ChatMessage, req chatReq) ([]ChatMessage, int) {
	if g.app.docs == nil || len(history) == 0 {
		return history, 0
	}
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		return history, 0
	}
	ui := -1
	for i, m := range sess.Messages {
		if m.GenID == gen.id && i > 0 && sess.Messages[i-1].Role == "user" {
			ui = i - 1
		}
	}
	if ui < 0 {
		return history, 0
	}
	if user := sess.Messages[ui]; user.By != "" {
		return history, 0 // Chimera's own message (characters.go): nothing to look up
	} else if user.DocsLine != "" {
		return history, len(user.DocHits) // what it went with before, already in the history
	}
	ids := g.app.docs.validIDs(sess.Docs)
	if len(ids) == 0 {
		return history, 0
	}
	gen.emit(genEvent{Type: "status", Reason: "Looking in your docs…"})
	hits, _, err := g.app.docs.SearchQueries(ctx, ids, docsQueries(sess.Messages[:ui], sess.Messages[ui].Content), docsHitsMax)
	if ctx.Err() != nil {
		return history, 0
	}
	var names []string
	for _, id := range ids {
		if c, ok := g.app.docs.Get(id); ok {
			names = append(names, c.Name)
		}
	}
	if err != nil || len(hits) == 0 {
		why := "nothing in them matched it"
		if err != nil {
			why = err.Error()
		}
		gen.addNote(fmt.Sprintf("Your docs (%s) weren't used for this message: %s.", strings.Join(names, ", "), why))
		return history, 0
	}
	w, _ := g.app.chatWindow(req)
	hits = fitHits(hits, docsBudget(w))
	line := docsLine(hits, names)
	_, err = g.app.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if s.Messages[i].GenID == gen.id && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].DocsLine, s.Messages[i-1].DocHits = line, hits
			}
		}
	})
	if err != nil {
		return history, 0
	}
	history[len(history)-1].Content = beforeEditLine(history[len(history)-1].Content, line, sess.Messages[ui].EditLine)
	gen.emit(genEvent{Type: "attached"})
	return history, len(hits)
}

var docCiteRe = regexp.MustCompile(`\[(\d{1,3}(?:\s*[,–-]\s*\d{1,3})*)\]`)

// docCites is the passage numbers a reply cites ([2], [1, 3], [2-4]; not a link's [1](…)),
// and those among them it wasn't given (n passages). Only its words count (replyProse): its
// code blocks, a page written out without a fence and inline code are left out, so a script's
// a[1] or a dither matrix's [0, 8, 2, 10] cites nothing (app.js citesIn reads them the same).
// Of a number it wasn't given, one that stands right after a word (a[12]) or is 0 is an index.
func docCites(content string, n int) (cited, unknown []int) {
	seen := map[int]bool{}
	index := false
	add := func(k int) {
		if (index || k == 0) && (k < 1 || k > n) {
			return
		}
		if seen[k] {
			return
		}
		seen[k] = true
		if k >= 1 && k <= n {
			cited = append(cited, k)
		} else {
			unknown = append(unknown, k)
		}
	}
	for _, prose := range replyProse(content) {
		for _, m := range docCiteRe.FindAllStringSubmatchIndex(prose, -1) {
			if m[1] < len(prose) && prose[m[1]] == '(' { // a Markdown link
				continue
			}
			before, _ := utf8.DecodeLastRuneInString(prose[:m[0]])
			index = before == '_' || unicode.IsLetter(before) || unicode.IsDigit(before)
			for _, part := range strings.Split(prose[m[2]:m[3]], ",") {
				part = strings.TrimSpace(part)
				if a, b, ok := strings.Cut(strings.ReplaceAll(part, "–", "-"), "-"); ok {
					x, _ := strconv.Atoi(strings.TrimSpace(a))
					y, _ := strconv.Atoi(strings.TrimSpace(b))
					for k := x; k <= y && k-x < 20; k++ {
						add(k)
					}
					continue
				}
				k, _ := strconv.Atoi(part)
				add(k)
			}
		}
	}
	return cited, unknown
}

// docsCiteNote is the note on a reply that cited a passage it wasn't given.
func docsCiteNote(unknown []int, n int) string {
	if len(unknown) == 0 {
		return ""
	}
	var nums []string
	for _, k := range unknown {
		nums = append(nums, fmt.Sprintf("[%d]", k))
	}
	list := strings.Join(nums, " and ")
	if len(nums) > 2 {
		list = strings.Join(nums[:len(nums)-1], ", ") + " and " + nums[len(nums)-1]
	}
	if len(unknown) == 1 {
		return fmt.Sprintf("It cited %s, which isn't one of the %d passages it was given.", list, n)
	}
	return fmt.Sprintf("It cited %s, which aren't among the %d passages it was given.", list, n)
}
