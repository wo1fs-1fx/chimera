package main

// Reading a site's words through (Dec 22 2026, from the overnight orchestration tests). The walk
// (page_walk.go) finds what's wrong with a site's pages, and nothing of what's wrong with what they say. On
// Dec 21 two blind judges marked down both websites for that too: an aqueduct of nine hundred piers on every
// page but one, where a stat gave it CD of them; a gate left open since the treaty and locked from both
// sides; "out now" over a shop that takes pre-orders; "Three Realms" above one. The model that wrote them had
// each page's words in its own context and saw none of it.
//
// It's work a helper that sees nothing but words does well, and has the time for while the lead goes on. FX1's
// and FX4's Qwen4, given the words of those two sites on Dec 22 and a little thinking, came back with ten
// finds, five each: all ten were right, and among them were all seven the judges had named. Without thinking
// about half of theirs were wrong, so a model that can't think isn't asked. It took one 4 minutes and the
// other 11.
//
// So check_site has it done, once by itself and again when it's asked to: an ordinary job of the chat's
// (engine_tools_jobs.go), whose finds come with job_results. A find whose words aren't on the pages is left
// out here; the rest is for the lead to look at, since only it knows what its world is meant to be.

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const (
	proofName  = "proofread"
	proofLeast = 600    // words: with fewer, the lead has them all in sight
	proofRoom  = 12_000 // tokens a reader needs beside the words, to think and answer in
	proofWrote = 14_500 // tokens one wrote for a site of 2,600 words, its thinking included
	proofFresh = 0.3    // the share of lines that have to be new for the words to be read again by themselves
)

const proofTask = `The file the-words.txt holds the words of every page of one website, page by page, in the order a visitor reads them. You are its proofreader. Find what a careful editor would surely call a mistake:

1. Facts that don't agree: a number, count, name, date, price, place or format given one way in one place and another way somewhere else, or a claim another passage rules out (left open, and locked; out now, and for pre-order).
2. A promise its page doesn't keep: a heading or sentence that says how many things follow, or what they are, when the page then shows fewer, more or others.
3. Words not meant for visitors: notes to the maker, placeholders, bits of code.

Where it tells of a made-up world, strange things in it are not mistakes; nor is the same thing told in other words, in more or less detail, or by a character who may be wrong. Numbers are what they say: read Roman numerals and words for numbers too.

Give each find as: the two passages, copied word for word (up to 20 words each) with their pages, and in one sentence what doesn't agree. The surest first, ten at most. If you are not sure of one, leave it out. Answer with a JSON list and nothing else: [{"page": "", "quote": "", "other_page": "", "other_quote": "", "wrong": ""}]`

// pageSaid is what a page says, as a visitor reads it from top to bottom.
type pageSaid struct {
	Page, Title, Desc string
	Lines             []string
}

// reading is the words of the pages walked through, page by page. What all of them have, their header and
// footer, is said once, on the first. It ends before the page that would make it too long for a job.
func (s siteWalk) reading() (text string, words int) {
	on := map[string]int{}
	for _, p := range s.Said {
		seen := map[string]bool{}
		for _, l := range p.Lines {
			if !seen[l] {
				seen[l] = true
				on[l]++
			}
		}
	}
	shared := max(2, len(s.Said)-1)
	var b strings.Builder
	for i, p := range s.Said {
		var page strings.Builder
		fmt.Fprintf(&page, "=== PAGE %s\nTitle: %s\n", p.Page, p.Title)
		if p.Desc != "" {
			page.WriteString("Description for search engines: " + p.Desc + "\n")
		}
		for _, l := range p.Lines {
			if i == 0 || on[l] < shared {
				page.WriteString(l + "\n")
			}
		}
		if b.Len()+page.Len() > jobFilesMax-1000 {
			break
		}
		b.WriteString(page.String() + "\n")
		words += len(strings.Fields(page.String()))
	}
	return strings.TrimSpace(b.String()), words
}

// proofread hands the words of the pages walked through to a model on another computer, and says so to the
// lead. want is what the lead said of it; without a word it's done once, and again when much of it is new.
func (ts *toolSet) proofread(s siteWalk, want *flexBool) string {
	asked := want != nil && bool(*want)
	if want != nil && !asked || ts.set < toolSetSite {
		return ""
	}
	no := func(why string) string {
		if !asked {
			return ""
		}
		return "\nTheir words weren't given to a reader: " + why + "."
	}
	if !ts.hasReaders() {
		return no("no other computer can take jobs in this chat, so read them through yourself")
	}
	text, words := s.reading()
	if words == 0 || !asked && (words < proofLeast || len(s.Said) < 2) {
		return no("there are none on the pages")
	}
	lines := map[string]bool{}
	for _, l := range strings.Split(text, "\n") {
		lines[l] = true
	}
	j := &remoteJob{Name: proofName, reads: "words", Task: proofTask, found: func(answer string) string { return proofWords(answer, text) }}
	going, last, full := ts.jobs.readingNow(j.reads)
	fresh := 0
	for l := range lines {
		if !last[l] {
			fresh++
		}
	}
	switch {
	case going != "":
		return "\nA reader has their words already:\n- " + going + "\n" + readerComes
	case last != nil && fresh == 0:
		return no("they haven't changed since they were read")
	case last != nil && !asked && float64(fresh) < proofFresh*float64(len(lines)):
		return ""
	case full:
		return no(fmt.Sprintf("this reply has handed over the %d jobs it may", jobsMax))
	}
	fence := tickFence(text)
	j.Files = fmt.Sprintf("\n\nThe file `the-words.txt`:\n%s\n%s\n%s", fence, text, fence)
	line := ts.handReader(j, proofRoom, proofWrote, lines)
	if line == "" {
		return no("no computer lending now has a model that thinks and is quick and roomy enough for it, so read them through yourself")
	}
	return "\n" + `Another computer's model reads the pages' words through meanwhile, for what doesn't agree from one place to another (names, numbers, dates, claims) and for promises a page doesn't keep:` +
		"\n- " + line + "\nGo on with the rest. Some minutes from now " + readerBrings + " Put right what it's right about before you finish."
}

// hasReaders says whether another computer's model can be asked to read something through for this chat.
func (ts *toolSet) hasReaders() bool {
	return ts.jobs != nil && !ts.offline && ts.app != nil && ts.app.config().Joined()
}

// readingNow is where the reading of something stands (reads: what remoteJob's says): the line of a job that
// reads it now, the lines it had the last time it was read (nil: never), and whether this reply has handed over
// all the jobs it may.
func (ej *engineJobs) readingNow(reads string) (going string, last map[string]bool, full bool) {
	ej.mu.Lock()
	defer ej.mu.Unlock()
	jobs := 0
	for _, j := range ej.jobs {
		if j.reply == ej.reply || !j.over() {
			jobs++
		}
		if j.reads == reads && !j.over() {
			going = j.line()
		}
	}
	return going, ej.readBefore[reads], jobs >= jobsMax
}

// handReader gives a reader's job to another computer and says how it stands ("" when none lending now can do
// it): one whose model can think, is no small one, writes at a fair speed, and has room tokens beside what it
// reads; and, when there is one, one quick enough to write about as many tokens as such a job takes (wrote)
// before it's told to stop thinking: FX4's Qwen4, at 25 a second, was cut off in the middle of a game's code and
// gave one find of the many it had. lines are those of what it reads.
func (ts *toolSet) handReader(j *remoteJob, room int, wrote float64, lines map[string]bool) string {
	ej, name := ts.jobs, j.Name
	ds, pace := jobLenders(ts.app), ts.app.jobPaceOf()
	j.Think, j.state, j.not = "low", "waiting", map[string]bool{}
	big := j.bigEnough(ds, pace)
	need := estimateTokens(j.Task+j.Files) + room
	var can, late []string
	for _, d := range ds {
		m, ok := j.modelOn(d, pace)
		_, slow := pace.slowNow(d, m)
		if !ok || slow || !m.HasCap("thinking") && len(m.ThinkLevels) == 0 || m.CtxMax > 0 && m.CtxMax < need || !slices.ContainsFunc(big, func(x DeviceView) bool { return x.ID == d.ID }) {
			j.not[d.ID] = true
			continue
		}
		can = append(can, d.ID)
		if s := pace.speed(d, m); s > 0 && wrote/s > jobThinkTime.Seconds() {
			late = append(late, d.ID)
		}
	}
	if len(can) == 0 {
		return ""
	}
	if len(late) < len(can) {
		for _, id := range late {
			j.not[id] = true
		}
	}
	ej.mu.Lock()
	j.reply = ej.reply
	taken := map[string]bool{}
	for _, o := range ej.jobs {
		taken[strings.ToLower(o.Name)] = true
	}
	for n := 2; taken[strings.ToLower(j.Name)]; n++ {
		j.Name = fmt.Sprintf("%s %d", name, n)
	}
	if ej.readBefore == nil {
		ej.readBefore = map[string]map[string]bool{}
	}
	ej.readBefore[j.reads] = lines
	ej.mu.Unlock()
	ej.start([]*remoteJob{j}, ts.assets)
	ej.mu.Lock()
	defer ej.mu.Unlock()
	return j.line()
}

type proofFind struct {
	Page       string `json:"page"`
	Quote      string `json:"quote"`
	OtherPage  string `json:"other_page"`
	OtherQuote string `json:"other_quote"`
	Wrong      string `json:"wrong"`
}

// proofWords is a reader's answer as the lead gets it: its finds in a list, but for those that quote words
// the pages (read) don't have. An answer that isn't a list goes as it came.
func proofWords(answer, read string) string {
	var finds []proofFind
	if !jsonList(answer, &finds) {
		return answer
	}
	pages := " " + plainWords(read) + " "
	var b strings.Builder
	n, out := 0, 0
	for _, f := range finds {
		if strings.TrimSpace(f.Wrong) == "" && strings.TrimSpace(f.Quote) == "" {
			continue
		}
		if !quotedFrom(f.Quote, pages) || !quotedFrom(f.OtherQuote, pages) {
			out++
			continue
		}
		n++
		fmt.Fprintf(&b, "\n%d. %s", n, f.place(f.Page, f.Quote))
		if strings.TrimSpace(f.OtherQuote) != "" {
			b.WriteString(", but " + f.place(f.OtherPage, f.OtherQuote))
		}
		b.WriteString(": " + strings.TrimSpace(f.Wrong))
	}
	left := ""
	if out > 0 {
		left = fmt.Sprintf("\n(%s left out: the words quoted aren't on the pages.)", countOf(out, "more was", "more were"))
	}
	if n == 0 {
		return "It found nothing that doesn't agree." + left
	}
	return "What doesn't agree, the surest first. Look at both places of each and put right the ones that are mistakes: the reader had only the words." + b.String() + left
}

func (f proofFind) place(page, quote string) string {
	quote = strings.TrimSpace(quote)
	if page = strings.TrimSpace(page); page == "" {
		return "“" + quote + "”"
	}
	return "`" + page + "` says “" + quote + "”"
}

// plainWords is text as its words alone: lower case, letters and digits, a space between.
func plainWords(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// quotedFrom says whether a quote is from pages (their plainWords, a space around): five of its words in a
// row are there, or all of it when it's shorter. A reader may leave a word out, or end with "…".
func quotedFrom(quote, pages string) bool {
	ws := strings.Fields(plainWords(quote))
	if len(ws) == 0 {
		return true
	}
	n := min(len(ws), 5)
	for i := 0; i+n <= len(ws); i++ {
		if strings.Contains(pages, " "+strings.Join(ws[i:i+n], " ")+" ") {
			return true
		}
	}
	return false
}
