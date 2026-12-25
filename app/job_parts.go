package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a job's model has read and written, once there's more of it than its window holds. FX0's Qwen4 wrote about seven
// games on Dec 24 2026 after it had read an article on each. Five of those had been taken out of its window by then, and
// it made those five up: sales of 6.5 billion dollars in four days, heroes of other games, a pass it was never on. So
// what's taken out keeps its beginning, the model is told what's gone, and a long answer is written part by part, each
// right after what it needs was read.

const (
	jobKeptWords = 1_600 // characters kept of what an old call gave once the window fills: an article's facts in short
	jobKeptFew   = 300   // and when that's still too much
	jobTakenOut  = "[Chimera: the rest of this was taken out to make room.]"
)

// handsGaveRe finds where, in the message with what came of a job's calls, each one's begins (jobHands.do).
var handsGaveRe = regexp.MustCompile(`(?m)^(?:web_search|look_up|read_url|look_at|check_page|run_script|read_file|search_files) .* gave:$`)

// shortResults is such a message with at most most characters of what each call gave: where it stands and how it begins.
func shortResults(content string, most int) string {
	at := handsGaveRe.FindAllStringIndex(content, -1)
	if len(at) == 0 {
		return cutLines(content, most)
	}
	b := strings.Builder{}
	b.WriteString(content[:at[0][0]])
	for i, a := range at {
		end := len(content)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(content[a[0]:a[1]] + "\n" + cutLines(strings.TrimSpace(content[a[1]:end]), most))
	}
	return b.String()
}

// cutLines is s up to a line's end after at most most characters, with a line that says so, and the fence it was cut in
// closed.
func cutLines(s string, most int) string {
	if len(s) <= most+len(jobTakenOut) {
		return s
	}
	cut := strings.ToValidUTF8(s[:most], "")
	if i := strings.LastIndexByte(cut, '\n'); i > most/2 {
		cut = cut[:i]
	}
	open := ""
	for _, l := range strings.Split(cut, "\n") {
		if m := tickLineRe.FindString(l); m != "" {
			switch {
			case open == "":
				open = m
			case m == open:
				open = ""
			}
		}
	}
	if open != "" {
		cut = strings.TrimRight(cut, "\n") + "\n" + open
	}
	return cut + "\n" + jobTakenOut
}

var tickLineRe = regexp.MustCompile("^`{3,}")

// talkFits makes what a job's calls gave shorter, the oldest first, once all of it takes over most tokens: its own words,
// with what it noted down, stay. The newest message is never cut. It makes room for a few more results at once, down to
// five eighths: with every cut the model has to read all that comes after it again. When that isn't enough, the parts of
// its answer that it has written, which Chimera keeps, are shown by their headings.
func talkFits(msgs []ChatMessage, most int) []ChatMessage {
	if talkTokens(msgs) <= most {
		return msgs
	}
	out := false
	for _, keep := range []int{jobKeptWords, jobKeptFew} {
		for i := 2; i < len(msgs)-1 && talkTokens(msgs) > most*5/8; i++ {
			m := msgs[i]
			if m.Role != "user" || !strings.HasPrefix(m.Content, handsGave) {
				continue
			}
			short := shortResults(m.Content, keep)
			if len(short) >= len(m.Content) && m.Images == nil {
				continue
			}
			if !out {
				msgs, out = slices.Clone(msgs), true
			}
			m.Content, m.Images = short, nil
			msgs[i] = m
		}
	}
	if talkTokens(msgs) <= most {
		return msgs
	}
	for i := 2; i < len(msgs)-1 && talkTokens(msgs) > most*5/8; i++ {
		if m := msgs[i]; m.Role == "assistant" {
			if short := partsShown(m.Content); len(short) < len(m.Content) {
				if !out {
					msgs, out = slices.Clone(msgs), true
				}
				m.Content = short
				msgs[i] = m
			}
		}
	}
	return msgs
}

// jobPartShown stands for the words of a part that's shown by its headings.
const jobPartShown = "[kept whole by Chimera]"

// partsShown is one of its messages with each part of its answer shown by its headings.
func partsShown(text string) string {
	at := jobPartRe.FindAllStringIndex(text, -1)
	for i := len(at) - 1; i >= 0; i-- {
		body, end := text[at[i][1]:], len(text)
		if i+1 < len(at) {
			end = at[i+1][0]
			body = text[at[i][1]:end]
		}
		if e := jobPartEndRe.FindStringIndex(body); e != nil {
			body, end = body[:e[0]], at[i][1]+e[0]
		}
		var b strings.Builder
		for _, s := range sectionsOf(partBody(body)) {
			if head := firstLine(s); mdHeadingRe.MatchString(head) {
				b.WriteString("\n" + head)
			}
			b.WriteString("\n" + jobPartShown)
		}
		text = text[:at[i][1]] + b.String() + "\n" + text[end:]
	}
	return text
}

func talkTokens(msgs []ChatMessage) (n int) {
	for _, m := range msgs {
		n += messageTokens(m)
	}
	return n
}

// messageTokens is about what a message takes of a window, its pictures too.
func messageTokens(m ChatMessage) int {
	n := estimateTokens(m.Content)
	if m.Images != nil {
		n += len(*m.Images) * jobPictureTokens
	}
	return n
}

// takenOut is what a job's model is told once results have been cut: it's the moment it would fill them in by itself.
func takenOut(msgs []ChatMessage) string {
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			n += strings.Count(m.Content, jobTakenOut)
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("\n[Chimera: %s above only how they begin now, to make room. Where you need the rest of one, make its call again. Don't fill it in from memory: what stands neither here nor in your own words, leave out.]",
		map[bool]string{true: "one older result shows", false: fmt.Sprintf("%d older results show", n)}[n == 1])
}

// jobPartsAnswer is what a job that reads for its answer is told of that, in place of jobOneAnswer.
const jobPartsAnswer = "Your last message, the one with no call in it, goes back as your answer, after the parts you wrote on the way. " +
	"A short answer goes whole into the last message. A long one in several parts, a chapter on eight games say, you write part by part, each as soon as you've read what it needs and before you read for the next:\n" +
	"<part>\n## The first game\nAll of its text.\n</part>\n<call>{\"name\": \"read_url\", \"arguments\": {\"url\": \"the link for the second\"}}</call>\n" +
	"The parts are put together in their order, as you wrote them, so don't write them again: the last message has only what's still missing."

// partsIn takes the parts out of what a job's model wrote, and gives the words outside them. One it didn't end goes on
// to the next one, or to the end.
func partsIn(text string) (parts []string, rest string) {
	var out strings.Builder
	for {
		at := jobPartRe.FindStringIndex(text)
		if at == nil {
			break
		}
		out.WriteString(text[:at[0]])
		text = text[at[1]:]
		end, next := jobPartEndRe.FindStringIndex(text), jobPartRe.FindStringIndex(text)
		body := text
		switch {
		case end != nil && (next == nil || end[0] < next[0]):
			body, text = text[:end[0]], text[end[1]:]
		case next != nil:
			body, text = text[:next[0]], text[next[0]:]
		default:
			text = ""
		}
		if body = partBody(body); body != "" {
			parts = append(parts, body)
		}
	}
	out.WriteString(text)
	return parts, strings.TrimSpace(jobPartEndRe.ReplaceAllString(out.String(), ""))
}

var (
	jobPartRe    = regexp.MustCompile(`(?i)<part\b[^>\n]*>`)
	jobPartEndRe = regexp.MustCompile(`(?i)</part\s*>`)
)

// partBody is a part without the code block that may stand around all of it.
func partBody(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, jobPartShown, ""))
	if b := codeBlocks(s); len(b) == 1 && b[0].Closed && b[0].Start == 1 && b[0].End == strings.Count(s, "\n") {
		return strings.TrimSpace(b[0].Body)
	}
	return s
}

// A job whose answer comes in parts would end with any message that has no call. FX4's Qwen4 had fourteen games to write
// about on Dec 24 2026, wrote the first as a part under "I'll write the first entries now", made no call, and that one
// was the file. So a message that brings a part and no call is met with what there is, and the question what's missing.
const (
	jobAllThere = "[Chimera: there's no call in that message, so your job would end here, with this as your answer:\n%s\n" +
		"Go through what the job asks for. If anything of it is still missing, go on now: %s. What's there is kept, so don't write it again. If it's all there, say only: done.]"
	jobGoOn     = "make your next call, or write the next part between <part> and </part>"
	jobGoWrite  = "write the next part between <part> and </part>, there are no calls left"
	jobKeptMost = 80 // of its headings are named
)

var jobAnnounces = regexp.MustCompile(`(?i)^\W*(?:(?:now|next|first|then|so|ok|okay|good|great)\W+)*(?:I(?:'|’)ll|I will|I(?:'|’)m going to|let me|here(?:'|’)?s|here is|here are|writing|continuing)\b[^\n]{0,240}$`)

var jobDoneRe = regexp.MustCompile(`(?i)^\W*(?:(?:yes|it(?:'|’)?s|that(?:'|’)?s|everything(?:'|’)?s|it is|that is|everything is)\W+)*(?:all )?(?:done|there|complete|finished)\W*$|^\W*nothing(?:(?:'|’)s| is) missing\W*$`)

// allThere is what a message without a call is met with when it brings a part of the answer ("": the answer is over).
// handed is an answer that came as the content of a call that saves a file, which its lead may have asked for after each part.
func (h *jobHands) allThere(ctx context.Context, j *remoteJob, text string, handed bool) (say, rest string) {
	if h.checked && jobDoneRe.MatchString(text) {
		return "", ""
	}
	if at, ok := ctx.Deadline(); h.minded || ok && time.Until(at) < jobLastWord || j.SaveAs != "" && !jobFileIsText(j.SaveAs) || handed && j.SaveAs == "" && len(text) < memoryLeast {
		return "", text
	}
	had := len(h.parts)
	if handed {
		body, words := blockOf(text)
		for _, s := range sectionsOf(body) {
			h.keepPart(s)
		}
		rest = words
	} else if parts, _ := partsIn(text); len(parts) > 0 {
		rest = h.keepParts(text)
	}
	if len(h.parts) == had { // nothing new
		if !handed {
			return "", text
		}
		if strings.Contains(h.beside, rest) {
			rest = ""
		}
		return "", rest
	}
	h.checked = true
	if !jobAnnounces.MatchString(rest) { // that it's about to write them says nothing to its lead
		h.beside = strings.TrimSpace(h.beside + "\n\n" + rest)
	}
	return fmt.Sprintf(jobAllThere, h.headings(), map[bool]string{false: jobGoOn, true: jobGoWrite}[h.left() == 0]), ""
}

// A message that fills its model's window ends in the middle of a word, and its job ended there too. FX0's Qwen4, whose
// window is 32,000 tokens, had 17 games to check: after 40 minutes the last of them were missing, and since nothing of an
// answer that was cut off was saved, so was the file (Dec 24 2026). Now what's whole of it is kept, and it goes on.
const (
	jobGoesOnMost = 10
	jobCutOff     = "[Chimera: that message was cut off there, as it had filled the room it had. What's whole of your answer is kept:\n%s\n" +
		"Go on %s, between <part> and </part>, and then write what's still missing. Don't write what's there again. If nothing is missing, say only: done.]"
	jobCutNone = "[Chimera: that message was cut off there, as it had filled the room it had, and it held nothing of your answer. Write that now, part by part, each between <part> and </part>, and nothing beside it.]"
	jobGoFrom  = "with `%s`, which was cut off: write that one whole"
	jobGoAfter = "right after these words, without repeating them: “…%s”"
	jobGoNext  = "with the next part"
)

// jobMuses begins words a model thinks aloud in.
var jobMuses = regexp.MustCompile(`(?i)^\W*(?:let me|let(?:'|’)s|I(?:'|’)(?:ll|ve|m)|I (?:will|have|need|should|can|think)|now|ok|okay|so|first|next|wait|hmm|looking|checking)\b`)

// goOn is what a message that was cut off is met with ("": its job ends with it, or it was a call), and what of that
// message stays in its talk.
func (h *jobHands) goOn(ctx context.Context, text string) (stays, say string) {
	if h == nil || h.code || h.goes >= jobGoesOnMost {
		return "", ""
	}
	if at, ok := ctx.Deadline(); ok && time.Until(at) < jobLastWord {
		return "", ""
	}
	last, open := "", false // the part it was cut off in: all of a message without marks
	stays = text
	if at := jobPartRe.FindAllStringIndex(text, -1); len(at) == 0 {
		if h.brokenCall(text) >= 0 {
			return "", ""
		}
		last, open, stays = text, true, ""
	} else if l := at[len(at)-1]; !jobPartEndRe.MatchString(text[l[0]:]) {
		last, open, stays = text[l[1]:], true, text[:l[0]]
	}
	marked, from := stays != "", jobGoNext
	parts, words := partsIn(stays)
	if last = withoutFence(last); last != "" {
		s := sectionsOf(last)
		end := s[len(s)-1]
		head := firstLine(end)
		switch {
		case mdHeadingRe.MatchString(head) && (len(s) > 1 || slices.ContainsFunc(h.parts, func(p string) bool { return firstLine(p) == head })):
			last, from = strings.Join(s[:len(s)-1], "\n\n"), fmt.Sprintf(jobGoFrom, head)
		case !marked && !mdHeadingRe.MatchString(head) && jobMuses.MatchString(last):
			last = ""
		default:
			last = wholeLines(last)
			from = fmt.Sprintf(jobGoAfter, lastWords(last, 100))
		}
	}
	if open && last != "" {
		stays = strings.TrimSpace(stays + "\n<part>\n" + last + "\n</part>")
	}
	for _, p := range parts {
		h.keepPart(p)
	}
	if h.minded && !marked { // sections it changed, each in its old one's place
		h.takeSections(last)
	} else if last != "" {
		h.keepPart(last)
	}
	h.goes++
	h.checked = true
	if words != "" && !jobAnnounces.MatchString(words) {
		h.beside = strings.TrimSpace(h.beside + "\n\n" + words)
	}
	if len(h.parts) == 0 {
		return firstOf(stays, shortLine(text, 300)), jobCutNone
	}
	return firstOf(stays, shortLine(text, 300)), fmt.Sprintf(jobCutOff, h.headings(), from)
}

// withoutFence is a text that was cut off without the fence of the code block that it stands in.
func withoutFence(s string) string {
	s = strings.TrimSpace(s)
	if b := codeBlocks(s); len(b) > 0 && b[0].Start == 1 && !b[0].Closed {
		_, s, _ = strings.Cut(s, "\n")
	}
	return strings.TrimSpace(s)
}

// wholeLines is a text that was cut off up to its last whole line, or, when that would take much of it, its last whole
// sentence.
func wholeLines(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i > len(s)*3/4 {
		return strings.TrimSpace(s[:i])
	}
	if at := sentenceEndRe.FindAllStringIndex(s, -1); len(at) > 0 && at[len(at)-1][1] > len(s)/2 {
		return strings.TrimSpace(s[:at[len(at)-1][1]])
	}
	return s
}

var sentenceEndRe = regexp.MustCompile(`[.!?…]["”’)\]]*\s`)

// lastWords is how a text ends, in most characters at most, from the beginning of a word.
func lastWords(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= most {
		return s
	}
	s = strings.ToValidUTF8(s[len(s)-most:], "")
	if _, rest, ok := strings.Cut(s, " "); ok {
		s = rest
	}
	return s
}

// headings lists what there is of an answer, for its model: its headings, down to the level that still fits, and how a
// part without any begins.
func (h *jobHands) headings() string {
	type head struct {
		line  string
		level int
	}
	var all []head
	var count [7]int
	for _, p := range h.parts {
		at, fence := len(all), ""
		for _, l := range strings.Split(p, "\n") {
			if m := tickLineRe.FindString(l); m != "" {
				switch {
				case fence == "":
					fence = m
				case strings.HasPrefix(m, fence):
					fence = ""
				}
			} else if n := len(mdHeadingRe.FindString(l)) - 1; fence == "" && n > 0 {
				all = append(all, head{l, n})
				count[n]++
			}
		}
		if len(all) == at {
			all = append(all, head{firstLine(p), 0})
			count[0]++
		}
	}
	deep, n := 0, count[0]
	for l := 1; l < len(count) && (n == 0 || n+count[l] <= jobKeptMost); l++ {
		deep, n = l, n+count[l]
	}
	var have []string
	for _, h := range all {
		if h.level <= deep {
			have = append(have, "- "+shortLine(h.line, 120))
		}
	}
	if n := len(have) - jobKeptMost; n > 0 {
		have = append(have[:jobKeptMost], fmt.Sprintf("- and %d more", n))
	}
	return strings.Join(have, "\n")
}

// blockOf is the text in the one code block of an answer that's a file, and what's said around it; an answer without
// such a block is all text.
func blockOf(text string) (body, words string) {
	b := codeBlocks(text)
	if len(b) != 1 || len(b[0].Body) < len(text)/2 {
		return text, ""
	}
	lines := strings.Split(text, "\n")
	return b[0].Body, strings.TrimSpace(strings.Join(append(slices.Clone(lines[:b[0].Start-1]), lines[min(b[0].End+1, len(lines)):]...), "\n"))
}

// keepPart keeps one part. What an earlier one has too is that, written better.
func (h *jobHands) keepPart(p string) {
	if n := len(h.parts); n > 0 && h.goes > 0 && !mdHeadingRe.MatchString(p) { // one that goes on may begin with the words it goes on from
		if first, rest, _ := strings.Cut(p, "\n"); len(first) > 20 && strings.HasSuffix(h.parts[n-1], first) {
			if p = strings.TrimSpace(rest); p == "" {
				return
			}
		}
	}
	i := slices.IndexFunc(h.parts, func(q string) bool { return firstLine(q) == firstLine(p) })
	if i >= 0 && (h.minded || h.code || !mdHeadingRe.MatchString(p)) {
		h.putPart(i, p)
	} else if p = h.anew(p); p != "" {
		h.parts = append(h.parts, p)
	}
}

// anew puts the sections of a part that an earlier one has too in the old ones' places, and gives the rest of it. A
// model that had written ten of 31 verdicts began its list again, and each of the ten stood in the file twice (Dec 24
// 2026). Two sections are one when they have the same heading under the same ones, and are about the same thing: each
// game of a book has its "Story". Two parts that begin alike begin with the same thing. One that's only mentioned again,
// in a few words, stays as it was.
func (h *jobHands) anew(p string) string {
	if h.code || len(h.parts) == 0 {
		return p
	}
	title := firstLine(h.parts[0]) // of all of it, which later parts leave out
	old, at := make([][]string, len(h.parts)), map[string][2]int{}
	for i, q := range h.parts {
		old[i] = sectionsOf(q)
		for k, key := range sectionKeys(old[i], title) {
			if key != "" {
				at[key] = [2]int{i, k}
			}
		}
	}
	now := sectionsOf(p)
	var rest []string
	again := false
	for i, key := range sectionKeys(now, title) {
		w, was := at[key]
		if key == "" || !was {
			rest = append(rest, now[i])
			continue
		}
		before := &old[w[0]][w[1]]
		same := aboutTheSame(*before, now[i])
		if same == 0 && (i > 0 || w[1] > 0) {
			rest = append(rest, now[i])
			continue
		}
		if again = true; same != 2 {
			*before = now[i]
		}
	}
	if !again {
		return p
	}
	for i := range h.parts {
		h.parts[i] = strings.Join(old[i], "\n\n")
	}
	return strings.Join(rest, "\n\n")
}

// sectionKeys is what each section of a part is known by: its heading, and the ones it stands under in that part.
func sectionKeys(sections []string, title string) []string {
	keys := make([]string, len(sections))
	var under [7]string
	for i, s := range sections {
		head := firstLine(s)
		n := len(mdHeadingRe.FindString(head)) - 1
		if n <= 0 {
			continue // words before the first heading
		}
		for k := n; k < len(under); k++ {
			under[k] = ""
		}
		if head != title {
			under[n] = head
		}
		keys[i] = strings.Join(under[:n], "\n") + "\n" + head
	}
	return keys
}

// aboutTheSame says of two sections with one heading whether they're about the same thing: 0, they aren't; 1, the later
// one is it written anew; 2, the later one only mentions it.
func aboutTheSame(before, now string) int {
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		_, s, _ = strings.Cut(strings.TrimSpace(s), "\n")
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if len(w) > 3 {
				out[w] = true
			}
		}
		return out
	}
	a, b := words(before), words(now)
	if len(b)*3 < len(a) {
		return 2
	}
	both := 0
	for w := range b {
		if a[w] {
			both++
		}
	}
	if both*5 < min(len(a), len(b))*2 {
		return 0
	}
	return 1
}

// putPart puts a part in an old one's place. Once its model was asked to put its answer right (fromMemory), a heading
// alone takes the old one out.
func (h *jobHands) putPart(i int, p string) {
	if h.minded && mdHeadingRe.MatchString(p) && !strings.Contains(p, "\n") && strings.Contains(h.parts[i], "\n") {
		h.parts = slices.Delete(slices.Clone(h.parts), i, i+1)
		return
	}
	h.parts[i] = p
}

// keepParts keeps the parts of a message.
func (h *jobHands) keepParts(text string) (rest string) {
	parts, rest := partsIn(text)
	for _, p := range parts {
		h.keepPart(p)
	}
	return rest
}

// putTogether is a job's answer with the parts it wrote on the way, and what it said beside them. Its last message may be the
// last part without its marks, all of the answer once more, or only a word that it's done. rel is the file it's to be.
func (h *jobHands) putTogether(text, rel string) (answer, beside string) {
	if h == nil {
		return text, ""
	}
	rest := h.keepParts(text)
	defer func() { beside = strings.TrimSpace(h.beside + "\n\n" + beside) }()
	if h.minded && rest != "" { // what it changed; a section it doesn't name stays
		body, words := blockOf(rest)
		rest = strings.TrimSpace(h.takeSections(body) + "\n\n" + words)
	}
	switch {
	case len(h.parts) == 0:
		return text, ""
	case rest == "":
	case h.onceMore(rest):
		return partBody(rest), ""
	case partKind(rest) == partKind(h.parts[0]) || utf8.RuneCountInString(rest) > 1200:
		if p := h.anew(partBody(rest)); p != "" {
			h.parts = append(h.parts, p)
		}
	default:
		beside = rest
	}
	answer = joinParts(h.parts)
	if !jobFileIsText(rel) { // where the file in an answer is looked for (jobFileOf)
		f := tickFence(answer)
		answer = f + "\n" + answer + "\n" + f
	}
	return answer, beside
}

// joinParts puts parts together, with a blank line between two, but none in a table or a list that goes on in the next.
func joinParts(parts []string) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteString("\n")
			before := lastLine(parts[i-1])
			if !slices.ContainsFunc([]string{"|", "- ", "* "}, func(s string) bool { return strings.HasPrefix(before, s) && strings.HasPrefix(p, s) }) {
				b.WriteString("\n")
			}
		}
		b.WriteString(p)
	}
	return b.String()
}

// onceMore says whether a last message holds all of it again: how most of its sections begin stands in it.
func (h *jobHands) onceMore(text string) bool {
	n, all := 0, 0
	for _, p := range h.parts {
		sections := []string{p}
		if !h.code {
			sections = sectionsOf(p)
		}
		for _, s := range sections {
			if all++; strings.Contains(text, firstLine(s)) {
				n++
			}
		}
	}
	return n > all/2
}

// partKind is how a text begins: a heading, a tag, or words.
func partKind(s string) string {
	switch s = strings.TrimSpace(partBody(s)); {
	case strings.HasPrefix(s, "#"):
		return "#"
	case strings.HasPrefix(s, "<"):
		return "<"
	}
	return "words " + firstLine(s) // no two are alike
}
