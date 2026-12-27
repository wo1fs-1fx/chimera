package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What an answer holds from memory. A model that looks things up fills what it didn't find with what it remembers, and
// beside dates that are right that reads as true. FX0's Qwen4 wrote about twenty games on Dec 24 2026 once most of their
// articles had left its window: Black Ops II got a map editor called "Create a Probe", Ghosts soldiers in powered suits.
// So what its window has no more room for is written down first (makesWay), and every name and figure of a long answer is
// looked for in all that its model was given and has read (fromMemory). What's in none of that goes back to it, once, to
// be looked up or taken out, and the lead is told what's left.

const (
	jobWritesMost = 8 // times one job writes down what it has read before that makes way
	jobWriteDown  = "[Chimera: what came of your calls is ready, but there's no room for it beside all you've read, so older results make way for it now. " +
		"First write down what you need of them, with no call in it: %sTake all of it from what stands above, nothing from memory. Then you get the new results.]"
	jobWriteParts = "each part of your answer whose facts stand above, whole, each between its own <part> and </part>, and in a few lines whatever else you'll need. "
	jobWriteNotes = "in a few lines, what your answer needs. "
)

// makesWay says whether what a job's model has read, and wasn't asked to write down yet, would be cut for what's to come.
func (h *jobHands) makesWay(ctx context.Context, msgs []ChatMessage, got ChatMessage, most int) bool {
	if h.writes >= jobWritesMost {
		return false
	}
	if h.timeShort(ctx, 2) {
		return false
	}
	after := talkFits(append(slices.Clone(msgs), got), most)
	for i := max(h.written, 2); i < len(msgs); i++ {
		if after[i].Content != msgs[i].Content {
			return true
		}
	}
	return false
}

// writeDown is what its model is told then.
func (h *jobHands) writeDown() string {
	h.writes++
	if slices.Contains(h.names, "read_url") {
		return fmt.Sprintf(jobWriteDown, jobWriteParts)
	}
	return fmt.Sprintf(jobWriteDown, jobWriteNotes)
}

// wroteDown takes what it wrote down, and gives what of that stays in its talk. A call in it isn't made: what it leads
// to may well be in the results it's about to get. A part that was cut off isn't one.
func (h *jobHands) wroteDown(text string, cut bool) string {
	if _, before, _, _ := jobCallsIn(text, h.names); strings.TrimSpace(before) != "" {
		text = before
	}
	text = strings.TrimSpace(h.withoutCall(text))
	if cut {
		if at := jobPartRe.FindAllStringIndex(text, -1); len(at) > 0 && !jobPartEndRe.MatchString(text[at[len(at)-1][0]:]) {
			text = strings.TrimSpace(text[:at[len(at)-1][0]])
		}
	}
	h.keepParts(text)
	return firstOf(text, "Nothing to write down yet.")
}

const (
	memoryLeast   = 1_200 // characters of an answer that's looked through
	memoryFew     = 3     // names and figures from memory that its model isn't asked about
	memoryShown   = 40
	memoryInDoc   = 120 // and of a document of its lead's own: told of 40 of 192, one cut its book in three to hear of more
	memoryForLead = 14

	jobFromMemory = "[Chimera: your answer isn't sent yet. These names and figures in it are in nothing that you were given or have read, so they come from memory, and such details are often wrong:\n%s\n" +
		"Look up the ones that matter (%s left) and take the others out, with what's said of them. One that you worked out yourself can stay if you say how. " +
		"Then write each part that changes once more, whole, between <part> and </part>, beginning with the same line as before: it takes the old one's place. Of a part that has to go altogether, write only its first line. Don't write the others again. If nothing has to change, say only that.]"
)

// heard keeps what a call gave, and all of a page it gave a stretch of, to look the answer's names and figures up in.
func (h *jobHands) heard(c engineCall, said string) {
	h.read = append(h.read, withoutItsQuestion(said))
	if c.name == "read_url" {
		a, _ := readArgs(c.name, c.args)
		h.read = append(h.read, pageAsRead(a.URL))
	}
}

// fromMemory is what an answer (text) is met with when it holds names and figures that its model never read ("": it
// stands). given is all it was given with the job. From then on the answer is kept by its sections, so that a changed
// one takes its old one's place, and rest is what of the text isn't among them.
func (h *jobHands) fromMemory(ctx context.Context, j *remoteJob, text, given string) (say, rest string) {
	looks := h.searches + h.facts + h.pages
	if h.minded || j.sees || !slices.Contains(h.names, "web_search") || looks == 0 && !jobLooksUp.MatchString(j.Task) || j.SaveAs != "" && !jobFileIsText(j.SaveAs) {
		return "", text
	}
	as := *h
	as.parts = slices.Clone(h.parts)
	answer, beside := as.putTogether(text, j.SaveAs)
	if len(answer) < memoryLeast {
		return "", text
	}
	h.minded, h.order = true, given
	h.parts, h.beside = piecesOf(answer), beside
	found := h.unread(answer)
	if len(found) < memoryFew || h.left() == 0 || h.timeShort(ctx, 2) {
		return "", ""
	}
	log.Printf("jobs: %s: %s from memory", j.Name, countOf(len(found), "name or figure", "names and figures"))
	return fmt.Sprintf(jobFromMemory, listMissing(found, memoryShown), countOf(h.left(), "call", "calls")), ""
}

// unread are the names and figures of an answer that its model was neither given nor has read.
func (h *jobHands) unread(answer string) []saidClaim {
	body, _ := blockOf(answer)
	found, _ := newStock(append(slices.Clone(h.read), h.order)...).lookFor(body, false)
	return found
}

// piecesOf is a text cut before each of its headings, of any level. (sectionsOf cuts before one level's.)
func piecesOf(text string) (out []string) {
	var b strings.Builder
	flush := func() {
		if s := strings.TrimSpace(b.String()); s != "" {
			out = append(out, s)
		}
		b.Reset()
	}
	fence := ""
	for _, l := range strings.Split(text, "\n") {
		if m := tickLineRe.FindString(l); m != "" {
			switch {
			case fence == "":
				fence = m
			case strings.HasPrefix(m, fence):
				fence = ""
			}
		} else if fence == "" && mdHeadingRe.MatchString(l) {
			flush()
		}
		b.WriteString(l + "\n")
	}
	flush()
	return out
}

// headLevel is the level of the heading that a piece begins with (0: it begins with none).
func headLevel(piece string) int { return max(len(mdHeadingRe.FindString(firstLine(piece)))-1, 0) }

// takeAnew puts what a model wrote again in its old ones' places, once it was asked to put its answer right, and gives
// what's new in it. A section is known by its heading, and all under that goes with it: what of it isn't written again
// stays, and a heading alone takes the section out.
func (h *jobHands) takeAnew(text string) (rest string) {
	var left []string
	now := piecesOf(partBody(text))
	for i := 0; i < len(now); {
		n, end := headLevel(now[i]), i+1
		for n > 0 && end < len(now) && headLevel(now[end]) > n {
			end++
		}
		at := h.oldOne(strings.Join(now[i:end], "\n\n"))
		if at < 0 { // new, but there may be old ones under it
			if slices.ContainsFunc(now[i+1:end], func(p string) bool { return h.oldOne(p) >= 0 }) {
				end = i + 1
			}
			if strings.Contains(now[i], "\n") || end > i+1 || n == 0 {
				left = append(left, now[i:end]...)
			}
			i = end
			continue
		}
		oldEnd := at + 1
		for n > 0 && oldEnd < len(h.parts) && headLevel(h.parts[oldEnd]) > n {
			oldEnd++
		}
		h.parts = slices.Concat(h.parts[:at:at], sectionAnew(h.parts[at:oldEnd], now[i:end]), h.parts[oldEnd:])
		i = end
	}
	return strings.TrimSpace(strings.Join(left, "\n\n"))
}

// oldOne is which of its parts a piece that was written again was before (-1: none): the one that begins the same way, and
// of several, a "Story" under each game, the one that's about the same.
func (h *jobHands) oldOne(piece string) int {
	found := -1
	for i, p := range h.parts {
		if firstLine(p) != firstLine(piece) {
			continue
		}
		if found < 0 || aboutTheSame(h.parts[found], piece) != 1 && aboutTheSame(p, piece) == 1 {
			found = i
		}
	}
	return found
}

// sectionAnew is a section's pieces with those of a later version of it put in: now begins with the same heading as old.
func sectionAnew(old, now []string) []string {
	out, at := slices.Clone(old), 0
	keys := func(pieces []string) []string {
		k, seen := sectionKeys(pieces, ""), map[string]int{}
		for i := range k {
			seen[k[i]]++
			k[i] += fmt.Sprint("\n", seen[k[i]])
		}
		return k
	}
	for k, key := range keys(now) {
		p, i := now[k], 0
		if k > 0 {
			i = slices.Index(keys(out), key)
		}
		under := k+1 < len(now) && headLevel(now[k+1]) > headLevel(p) // something is written under it
		switch {
		case i < 0:
			at++
			out = slices.Insert(out, min(at, len(out)), p)
		case strings.Contains(p, "\n") || headLevel(p) == 0:
			out[i], at = p, i
		case under: // its heading, to say where the rest belongs
			at = i
		default:
			end := i + 1
			for end < len(out) && headLevel(out[end]) > headLevel(p) {
				end++
			}
			if out = slices.Delete(out, i, end); len(out) == 0 {
				return nil
			}
			at = max(i-1, 0)
		}
	}
	return out
}

// stillFromMemory is what a finished answer holds that its model never read, for its lead.
func (h *jobHands) stillFromMemory(answer string) string {
	if h == nil || !h.minded {
		return ""
	}
	found := h.unread(answer)
	if len(found) == 0 {
		return ""
	}
	var say []string
	for _, c := range found[:min(len(found), memoryForLead)] {
		say = append(say, c.quoted())
	}
	more := ""
	if n := len(found) - len(say); n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return "\n  From memory, in nothing it read: " + strings.Join(say, ", ") + more + ". Check these, or leave them out."
}

// memoryKept is how many characters of what a reply read are kept to look a document's names and figures up in.
const memoryKept = 8 << 20

// sawWords keeps what a call gave the lead that neither it nor its helpers wrote.
func (ts *toolSet) sawWords(name string, a toolArgs, result string) {
	switch name {
	case "web_search", "look_up", "read_url":
		ts.keepRead(withoutItsQuestion(result))
		if name == "read_url" {
			ts.keepRead(pageAsRead(a.URL))
		}
	case "read_file":
		if !ts.itsOwn(a.Path) {
			ts.keepRead(result)
		}
	}
}

// itsOwn says whether a file in the chat's folder is the model's own work, its helpers' or its scripts': no source for
// what it writes.
func (ts *toolSet) itsOwn(file string) bool {
	file = strings.ToLower(tidyPath(file))
	return ts.wrote[file] != "" || strings.HasPrefix(file, "runs/")
}

// keepRead keeps some words that were read, the newest of them when it's a lot.
func (ts *toolSet) keepRead(text string) {
	ts.heard = append(ts.heard, text)
	size := 0
	for i := len(ts.heard) - 1; i >= 0; i-- {
		if size += len(ts.heard[i]); size > memoryKept {
			ts.heard = slices.Clone(ts.heard[i+1:])
			break
		}
	}
}

// itsQuestion is where a search's result repeats what it was asked for. Nobody wrote that: a lead that had searched the
// web for "Call of Duty Roadkill 2006 iPhone game", which never was, went on to describe it (Dec 24 2026).
var itsQuestion = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?m)^(Web results for|Nothing came back for) "(?:[^"\\\n]|\\.)*"`), "$1 it"},
	{regexp.MustCompile(`(?m)^## .*\n(?:Not found: |The same article as ).*$`), ""},
	{regexp.MustCompile(`(?m)^## .* \(its article: (.*)\)$`), "## $1"},
}

// withoutItsQuestion is what a search gave without the words of the question.
func withoutItsQuestion(result string) string {
	for _, q := range itsQuestion {
		result = q.re.ReplaceAllString(result, q.with)
	}
	return result
}

// pageAsRead is all the words of a page that was read just now.
func pageAsRead(link string) string {
	if u, err := webURL(strings.TrimSpace(link)); err == nil {
		if p, ok := webCacheGet("page " + u); ok {
			return p.page.Content
		}
	}
	return ""
}

// keepEarlier keeps what a file from an earlier reply said, before this one changes it (fromBefore).
func (ts *toolSet) keepEarlier(rel string, old []byte) {
	if sum := ts.before[strings.ToLower(rel)]; sum != "" && len(old) <= memoryKept && sum == bytesSum(old) {
		ts.earlier = append(ts.earlier, string(old))
	}
}

// fromBefore is what the chat held when this reply began: what its messages say and what their tools gave back, and the
// files earlier replies left, as they stood then. All of that was read, or was looked over when it was made: on
// Dec 24 2026 a book's third reply was told of 303 names from memory that stood in its research from the first.
func (ts *toolSet) fromBefore() []string {
	out := slices.Clone(ts.earlier)
	for _, m := range ts.chatBefore() {
		out = append(out, m.Content)
		for _, r := range m.toolRounds() {
			for _, c := range r.Calls {
				var args any
				_ = json.Unmarshal(c.Args, &args)
				out = append(append(out, c.Result), stringsIn(args)...)
			}
		}
	}
	if len(ts.before) == 0 {
		return out
	}
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return out
	}
	seen := 0
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if seen++; err != nil || seen > 5000 {
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(root, p)
		if rel = filepath.ToSlash(rel); d.IsDir() && rel != "." && (strings.HasPrefix(d.Name(), ".") || rel == "runs") {
			return filepath.SkipDir
		}
		sum, ext := ts.before[strings.ToLower(rel)], strings.ToLower(path.Ext(rel))
		if d.IsDir() || sum == "" || !jobFileIsText(rel) && ext != ".html" && ext != ".htm" && ext != ".csv" && ext != ".json" {
			return nil
		}
		if b, err := readReal(p); err == nil && len(b) <= memoryKept && bytesSum(b) == sum {
			text := string(b)
			if strings.HasPrefix(ext, ".htm") {
				text = webText(text)
			}
			out = append(out, text)
		}
		return nil
	})
	return out
}

// chatBefore is the chat before the message this reply answers, all of it. Its model may get less (engine_compact.go): the
// book's eighth reply was told of 152 names from memory, and half of them stood on pages that its earlier replies had
// read.
func (ts *toolSet) chatBefore() []ChatMessage {
	if ts.wholeTalk != nil {
		return ts.wholeTalk
	}
	ts.wholeTalk = ts.talk
	id := ""
	switch {
	case ts.permits != nil:
		id = ts.permits.chat
	case ts.pictures != nil:
		id = ts.pictures.chat
	}
	if ts.app == nil || ts.app.sessions == nil || id == "" {
		return ts.talk
	}
	s, err := ts.app.sessions.Get(id)
	if err != nil {
		return ts.talk
	}
	n := len(s.Messages)
	for n > 0 && s.Messages[n-1].Role != "user" { // this reply, saved as it goes
		n--
	}
	if n < 2 || n-1 < len(ts.talk) {
		return ts.talk
	}
	ts.wholeTalk = make([]ChatMessage, 0, n-1)
	for _, m := range s.Messages[:n-1] {
		ts.wholeTalk = append(ts.wholeTalk, ChatMessage{Role: m.Role, Content: withNotesLine(m.Content, m.OrchLine), extra: &engineExtra{rounds: m.Rounds}})
	}
	return ts.wholeTalk
}

// stringsIn is the strings in some JSON.
func stringsIn(v any) (out []string) {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		for _, one := range v {
			out = append(out, stringsIn(one)...)
		}
	case map[string]any:
		for _, one := range v {
			out = append(out, stringsIn(one)...)
		}
	}
	return out
}

const jobMadeFromMemory = "\n[Chimera: %s in it %s in nothing that you or your helpers have read, nor in this chat before, so %s from memory, and such details are often wrong:\n%s\n" +
	"Look them up or take them out before you hand it over.%s]"

const jobStillFromMemory = "\n[Chimera: %s that you were told of %s still in it: %s. Remembering that you read them is no proof: open a page that has them and find them there, or take them out. The person is told of those that stay.]"

// madeFromMemory looks a document over that a reply makes after it read the web: the names and figures that nobody read
// for it, neither its model nor the ones it gave jobs to. Its own words before that were often the least checked of all:
// a lead that had four helpers look things up on Dec 24 2026 wrote each part's opening from memory.
func (ts *toolSet) madeFromMemory(name string, a toolArgs) string {
	text, to := ts.madeDocument(name, a)
	if text == "" {
		return ""
	}
	if ts.unread == nil {
		ts.unread = map[string][]saidClaim{}
	}
	delete(ts.unread, to)
	read := append(slices.Clone(ts.heard), ts.jobs.readings()...)
	if len(read) == 0 {
		return ""
	}
	found, all := newStock(append(append(read, ts.asked, ts.newest), ts.fromBefore()...)...).lookFor(text, true)
	if len(found) < memoryFew || len(found)*3 > all { // most of it from elsewhere: an earlier reply's reading, the person's own files
		return ""
	}
	ts.unread[to] = found
	var fresh []saidClaim
	for _, c := range found {
		if !ts.toldMemory[c.what] {
			fresh = append(fresh, c)
		}
	}
	if ts.toldMemory == nil {
		ts.toldMemory = map[string]bool{}
	}
	for _, c := range fresh[:min(len(fresh), memoryInDoc)] {
		ts.toldMemory[c.what] = true
	}
	if len(fresh) == 0 { // a lead told of two for the third time wrote that it had read them in the article
		var say []string
		for _, c := range found[:min(len(found), memoryForLead)] {
			say = append(say, c.quoted())
		}
		if n := len(found) - len(say); n > 0 {
			say = append(say, fmt.Sprintf("%d more", n))
		}
		return fmt.Sprintf(jobStillFromMemory, countOf(len(found), "name or figure from memory", "names and figures from memory"), map[bool]string{true: "is", false: "are"}[len(found) == 1], andList(say))
	}
	still := ""
	if n := len(found) - len(fresh); n > 0 {
		still = fmt.Sprintf(" %s that you were told of before %s still in it too.", fmtNum(n), map[bool]string{true: "is", false: "are"}[n == 1])
	}
	one := len(fresh) == 1
	return fmt.Sprintf(jobMadeFromMemory, countOf(len(fresh), "name or figure", "names and figures"), map[bool]string{true: "is", false: "are"}[one], map[bool]string{true: "it comes", false: "they come"}[one],
		listMissing(fresh, memoryInDoc), still)
}

// sourceWords is what a page or a Markdown file of the chat's folder says, its titles marked as Markdown's are; "" for any
// other file.
func (ts *toolSet) sourceWords(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if !slices.Contains([]string{".html", ".htm", ".md", ".markdown"}, ext) {
		return ""
	}
	full, _, err := ts.where(p)
	if err != nil {
		return ""
	}
	b, err := readReal(full)
	if err != nil || len(b) > memoryKept {
		return ""
	}
	if ext[1] == 'h' {
		return webText(string(b))
	}
	return string(b)
}

// unreadNote is what the person hears when a document of the reply still holds such names and figures at its end. Its
// model had been told of eleven on Dec 24 2026, a studio and a company nobody has heard of among them, and left them in.
func (ts *toolSet) unreadNote() string {
	if ts == nil {
		return ""
	}
	var out []string
	for _, to := range slices.Sorted(maps.Keys(ts.unread)) {
		found := ts.unread[to]
		var say []string
		for _, c := range found[:min(len(found), memoryForLead)] {
			say = append(say, c.quoted())
		}
		if n := len(found) - len(say); n > 0 {
			say = append(say, fmt.Sprintf("%d more", n))
		}
		out = append(out, fmt.Sprintf("These names and figures in %s stand in nothing that was read for it, so they come from the model's memory: %s. Check them before you rely on them.", path.Base(to), andList(say)))
	}
	return strings.Join(out, " ")
}

// readings is what the models of a reply's finished jobs have read. What they were given is the lead's own words, and
// often its own chapters to check; the person's files among that it has kept itself (jobFiles).
func (ej *engineJobs) readings() (out []string) {
	if ej == nil {
		return nil
	}
	ej.mu.Lock()
	defer ej.mu.Unlock()
	for _, j := range ej.jobs {
		out = append(out, j.readings...)
	}
	return out
}

// sectionsOf is a text cut before each of its headings of the level that has the most of them. A text without headings
// is one.
func sectionsOf(text string) []string {
	var count [7]int
	lines, fence := strings.Split(text, "\n"), ""
	level := func(l string) int {
		if m := tickLineRe.FindString(l); m != "" {
			switch {
			case fence == "":
				fence = m
			case strings.HasPrefix(m, fence):
				fence = ""
			}
			return 0
		}
		if fence != "" {
			return 0
		}
		return len(mdHeadingRe.FindString(l)) - 1
	}
	for _, l := range lines {
		if n := level(l); n > 0 {
			count[n]++
		}
	}
	best := 0
	for n := 1; n < len(count); n++ {
		if count[n] > count[max(best, 0)] || best == 0 && count[n] > 0 {
			best = n
		}
	}
	if best == 0 || count[best] < 2 {
		return []string{strings.TrimSpace(text)}
	}
	var out []string
	var b strings.Builder
	flush := func() {
		if s := strings.TrimSpace(b.String()); s != "" {
			out = append(out, s)
		}
		b.Reset()
	}
	fence = ""
	for _, l := range lines {
		if n := level(l); n > 0 && n <= best {
			flush()
		}
		b.WriteString(l + "\n")
	}
	flush()
	return out
}

var mdHeadingRe = regexp.MustCompile(`^#{1,6} `)

// saidClaim is a name or a figure of a text, as it's written there, and the heading it stands under.
type saidClaim struct{ what, under string }

func (c saidClaim) quoted() string {
	q := "“" + c.what + "”"
	if c.what[0] >= '0' && c.what[0] <= '9' {
		q = c.what
	}
	if c.under != "" {
		q += " (" + shortLine(strings.TrimLeft(c.under, "# "), 60) + ")"
	}
	return q
}

// listMissing is a list of them for their model, under the headings they stand under.
func listMissing(found []saidClaim, most int) string {
	var b strings.Builder
	under := "\x00"
	for i, c := range found {
		if i == most {
			fmt.Fprintf(&b, "\n- and %d more", len(found)-most)
			break
		}
		if c.under != under {
			under = c.under
			b.WriteString("\n- ")
			if under != "" {
				b.WriteString("under `" + shortLine(under, 120) + "`: ")
			}
		} else {
			b.WriteString(", ")
		}
		b.WriteString(saidClaim{what: c.what}.quoted())
	}
	return strings.TrimPrefix(b.String(), "\n")
}

// readStock is what was given and read, in the form names and figures are looked up in: its words, and which stand
// beside each other.
type readStock struct{ words, pairs map[string]bool }

func newStock(texts ...string) *readStock {
	s := &readStock{words: map[string]bool{}, pairs: map[string]bool{}}
	for _, t := range texts {
		last := ""
		for _, w := range wordsSaid(t) {
			if nameLinks[w.is] {
				continue
			}
			s.words[w.is] = true
			if last != "" {
				s.pairs[last+" "+w.is] = true
			}
			last = w.is
		}
	}
	return s
}

// saidWord is one word of a text: as it's compared (is), and where it stands.
type saidWord struct {
	is       string
	at, end  int
	big      bool // it has a capital
	first    bool // it begins a sentence, a line or a cell
	apart    bool // more than a space or a hyphen stands before it
	number   bool
	shouting bool // all of it capitals
	owner    bool // it ends as somebody's: Mexico's
}

var ownerRe = regexp.MustCompile(`['’]s?$`)

var saidWordRe = regexp.MustCompile(`\p{N}+(?:[.,]\p{N}+)*\p{L}*|\p{L}(?:\.\p{L})+\b|[\p{L}\p{M}\p{N}]+(?:['’][\p{L}\p{M}]+)*`)

func wordsSaid(s string) (out []saidWord) {
	last := 0
	for _, m := range saidWordRe.FindAllStringIndex(s, -1) {
		raw, between := s[m[0]:m[1]], s[last:m[0]]
		w := saidWord{at: m[0], end: m[1], first: last == 0 || strings.ContainsAny(between, ".!?:;\n|"), apart: strings.Trim(between, " -‑\u00a0") != ""}
		last = m[1]
		first, _ := utf8.DecodeRuneInString(raw)
		w.number = unicode.IsDigit(first)
		letters, caps := 0, 0
		for _, r := range raw {
			if unicode.IsLetter(r) {
				letters++
				if unicode.IsUpper(r) {
					caps++
				}
			}
		}
		w.big, w.shouting, w.owner = caps > 0, caps == letters && letters > 1, ownerRe.MatchString(raw)
		if w.number {
			w.is = strings.ReplaceAll(strings.TrimRightFunc(raw, unicode.IsLetter), ",", "")
			if w.is == "" {
				continue
			}
		} else {
			w.is = plainWord(raw)
		}
		out = append(out, w)
	}
	return out
}

// plainWord is a word as it's compared: small letters without marks, no possessive, no plural's s.
func plainWord(raw string) string {
	w := foldName(strings.ReplaceAll(raw, ".", ""))
	if i := strings.IndexByte(w, '\''); i > 0 && len(w)-i <= 2 {
		w = w[:i]
	}
	if !isPlainASCII(w) {
		w = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return r
		}, w)
	}
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		w = w[:len(w)-1]
	}
	return w
}

func isPlainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[plainWord(w)] = true
	}
	return m
}

var (
	// nameLinks are the small words inside a name: Kino der Toten, Down the Rabbit Hole.
	nameLinks = wordSet("of the a an to der die das des dem den von zu de la le les du del di da el los las")
	// notNames begin a sentence with a capital, or have one wherever they stand and say nothing that could be wrong.
	notNames = wordSet(`i the a an this that these those it its he she they we you his her their our your in on at by for from with without after before during while when where
		as and but or so if then than there here once since until both each every all some many most more few several one two three four five six seven eight nine ten also only even still
		although though because despite however instead later earlier first second third last next new now not no unlike like among across over under between through against into about
		monday tuesday wednesday thursday friday saturday sunday january february march april may june july august september october november december jan feb mar apr jun jul aug sep sept oct nov dec
		english american british european asian african north south east west northern southern eastern western america europe asia africa internet web pdf html ok tba tbd n/a note notes source sources
		wikipedia chimera`)
	bookParts    = wordSet("part chapter act volume section page figure table appendix")
	romanRe      = regexp.MustCompile(`^[ivxlc]+$`)
	urlRe        = regexp.MustCompile(`\]\([^)\n]*\)|https?://\S+|www\.\S+`)
	inlineCodeRe = regexp.MustCompile("`[^`\n]*`")
	lineLabelRe  = regexp.MustCompile(`^[\s>*•+-]*(?:\d+[.)]\s*)?(?:\*\*|__)?[^:*_|\n]{1,40}(?:\*\*|__)?:(?:\*\*|__)?(?:\s|$)`)
	tableRuleRe  = regexp.MustCompile(`^\s*\|?\s*:?-{2,}`)
	germanWords  = wordSet("und ist nicht mit ein eine einen auf für wird wurde sich auch bei")
)

// lookFor finds the names and figures of a text that are in nothing of the stock, in their order, each once, and says how
// many it holds in all. Its headings and its lines' labels are its own; so are links and code. German has a capital on
// every noun, so there only figures are looked for. prose: names only in whole sentences, for a page with menus and
// captions.
func (s *readStock) lookFor(text string, prose bool) (out []saidClaim, all int) {
	had := map[string]bool{}
	german, words := 0, 0
	for _, w := range wordsSaid(text) {
		words++
		if germanWords[w.is] {
			german++
		}
	}
	english := german*25 < words
	under, fence := "", ""
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if m := tickLineRe.FindString(l); m != "" {
			switch {
			case fence == "":
				fence = m
			case strings.HasPrefix(m, fence):
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if mdHeadingRe.MatchString(l) {
			under = strings.TrimSpace(l)
			continue
		}
		if tableRuleRe.MatchString(l) || i+1 < len(lines) && strings.Contains(l, "|") && tableRuleRe.MatchString(lines[i+1]) {
			continue
		}
		l = inlineCodeRe.ReplaceAllString(urlRe.ReplaceAllString(l, "]. "), " , ")
		l = lineLabelRe.ReplaceAllString(l, "")
		ws := wordsSaid(l)
		names := english && (!prose || len(ws) >= 8)
		add := func(from, to int) { // the words from..to of the line
			what := strings.TrimRight(ownerRe.ReplaceAllString(l[ws[from].at:ws[to].end], ""), "'’")
			key := ""
			for _, w := range ws[from : to+1] {
				key += " " + w.is
			}
			if !had[key] {
				had[key] = true
				out = append(out, saidClaim{what: what, under: under})
			}
		}
		for k := 0; k < len(ws); {
			w := ws[k]
			if w.number {
				if len(strings.Trim(w.is, ".")) >= 3 || strings.HasPrefix(l[w.end:], "%") || strings.HasPrefix(l[w.end:], " million") || strings.HasPrefix(l[w.end:], " billion") {
					if all++; !s.words[w.is] {
						add(k, k)
					}
				}
				k++
				continue
			}
			if !w.big || !names {
				k++
				continue
			}
			// The name: this word and those that go on with it.
			end := k
			for end+1 < len(ws) && !ws[end+1].apart {
				if n := ws[end+1]; n.big || n.number {
					end++
					continue
				}
				link := end + 1
				for link < len(ws) && !ws[link].apart && !ws[link].big && nameLinks[ws[link].is] {
					link++
				}
				if link > end+1 && link < len(ws) && !ws[link].apart && ws[link].big && link-end <= 3 {
					end = link
					continue
				}
				break
			}
			from := k
			k, all = end+1, all+1
			for _, n := range s.notHeld(ws, from, end) {
				add(n[0], n[1])
			}
		}
	}
	return out, all
}

// notHeld are the names among the words from..to, which all belong together, that weren't read. A word that begins a
// sentence has its capital for that, and what stands after somebody's may be a name of its own: Mexico's Las Almas.
func (s *readStock) notHeld(ws []saidWord, from, to int) (out [][2]int) {
	begins := ws[from].first && !ws[from].shouting
	for from <= to && (notNames[ws[from].is] || nameLinks[ws[from].is] && !ws[from].big) {
		from, begins = from+1, false
	}
	if from <= to && bookParts[ws[from].is] && !slices.ContainsFunc(ws[from+1:to+1], func(w saidWord) bool { return !w.number && !romanRe.MatchString(w.is) && !nameLinks[w.is] }) {
		return nil // Part III, Chapters 4 to 7
	}
	switch n := to - from; {
	case n < 0, s.holds(ws[from : to+1]):
		return nil
	case n == 0:
		if w := ws[from]; begins || w.end-w.at < 3 || w.shouting && w.end-w.at == 3 {
			return nil
		}
		return [][2]int{{from, from}}
	}
	for i := from; i < to; i++ {
		if ws[i].owner {
			return append(s.notHeld(ws, from, i), s.notHeld(ws, i+1, to)...)
		}
	}
	if begins && len(s.notHeld(ws, from+1, to)) == 0 {
		return nil
	}
	return [][2]int{{from, to}}
}

// holds says whether a name was read: all of its words, and at least two of them side by side. A single name with a year,
// a date or an abbreviation beside it is only a short way to write what stood there in more words: Normandy 1944, NA Nov 16.
func (s *readStock) holds(name []saidWord) bool {
	last, pairs, beside, names := "", 0, 0, 0
	for _, w := range name {
		if nameLinks[w.is] { // newStock passes them over too, with a capital or not: Der Eisendrache
			continue
		}
		if !s.words[w.is] && !notNames[w.is] {
			return false
		}
		if !w.number && !notNames[w.is] && !(w.shouting && w.end-w.at <= 5) {
			names++
		}
		if last != "" {
			pairs++
			if s.pairs[last+" "+w.is] {
				beside++
			}
		}
		last = w.is
	}
	return names < 2 || beside > 0
}
