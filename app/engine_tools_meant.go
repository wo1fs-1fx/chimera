package main

// Calls that don't fit what the person asked for, told before anything is done (Dec 23 2026). Asked for a PDF of
// lease.docx, a 4B wrote one of its own, with a rent it made up; asked to undo a move, it put the folder the files
// were in now in the Trash; asked for the first 5 seconds of a recording, it left those out. Each is told once in a
// reply, with the call that does what was meant: the same call again goes through.

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// tellOnce says whether a reply hasn't been told something yet, and keeps that it has.
func (ts *toolSet) tellOnce(what string) bool {
	if ts.toldOnce[what] {
		return false
	}
	if ts.toldOnce == nil {
		ts.toldOnce = map[string]bool{}
	}
	ts.toldOnce[what] = true
	return true
}

// chatNow is the chat this reply is in, nil where there is none.
func (ts *toolSet) chatNow() *Session {
	if ts.chat == nil && ts.permits != nil && ts.permits.app != nil && ts.permits.app.sessions != nil && ts.permits.chat != "" {
		ts.chat, _ = ts.permits.app.sessions.Get(ts.permits.chat)
	}
	return ts.chat
}

// newestAsk is what the person's newest message says.
func (ts *toolSet) newestAsk() string {
	if ts.newest != "" {
		return ts.newest
	}
	if s := ts.chatNow(); s != nil {
		for i := len(s.Messages) - 1; i >= 0; i-- {
			if m := s.Messages[i]; m.Role == "user" {
				if m.By != "" { // Chimera's own
					return ""
				}
				return m.Content
			}
		}
	}
	return ""
}

// ---------- a document made up instead of read ----------

var (
	askedFileRe = regexp.MustCompile(`(?i)[~/\pL\pN][^\s"'“”‘’<>|,;]*\.(?:docx?|docm|xlsx?|xlsm|pptx?|pdf|md|markdown|txt|csv|tsv|rtf|odt|ods|odp|html?|epub)\b`)
	askWordRe   = regexp.MustCompile(`[\pL\pN_-]+`)
	// The words before a name that's to be made from: "a PDF of lease.docx", "turn my old lease.docx".
	madeFromRe = regexp.MustCompile("(?i)\\b(?:of|from|read|open|use|using|convert|turn|translate|summari[sz]e|edit|update|change|fix|correct|finish)\\s+(?:(?:my|the|this|that|our|old|file|document|called|named)\\s+){0,3}[\"'“‘`]?$")
)

// sawSome keeps that the model has read in a file.
func (ts *toolSet) sawSome(pl place) {
	if ts.sawIn == nil {
		ts.sawIn = map[string]bool{}
	}
	ts.sawIn[strings.ToLower(filepath.Base(pl.full))] = true
}

// knows says whether the model has had a file of this name in this chat: it read in it or wrote it, or it came with
// a message.
func (ts *toolSet) knows(name string) bool {
	base := strings.ToLower(path.Base(filepath.ToSlash(name)))
	if ts.sawIn[base] {
		return true
	}
	for f := range ts.wrote {
		if strings.ToLower(path.Base(filepath.ToSlash(f))) == base {
			return true
		}
	}
	s := ts.chatNow()
	if s == nil {
		return false
	}
	for _, m := range s.Messages {
		for _, f := range m.Attached {
			if strings.ToLower(path.Base(f.Path)) == base {
				return true
			}
		}
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				if c.Name == "read_file" && !c.Error && strings.Contains(strings.ToLower(string(c.Args)), base) {
					return true
				}
			}
		}
	}
	return false
}

// notRead is why a document isn't written yet: it looks made from a file the person has, and the model hasn't read
// that. "" when there's none.
func (ts *toolSet) notRead(to writeTo) string {
	ext := extOf(to.name)
	if ts.set < toolSetDesk || madeKinds[ext] == "" {
		return ""
	}
	own := strings.ToLower(filepath.Base(to.dst))
	stem := strings.TrimSuffix(own, ext)
	made := func(name string) bool { // whether this kind of file is made from one like it
		kind := convertKinds[extOf(name)]
		return kind != "" && kind != filePicture && kind != fileSound && kind != fileVideo && convertWay(kind, ext) != nil
	}
	from, why := "", "there's `%s` beside it, which you haven't read"
	look := func(name, called string) {
		if from == "" && strings.ToLower(filepath.Base(name)) != own && made(name) && !ts.knows(name) {
			from = called
		}
	}
	es, _ := readDir(filepath.Dir(to.dst))
	es = es[:min(len(es), 2000)]
	for _, e := range es { // the same name with another ending beside it
		if n := e.Name(); e.Type().IsRegular() && strings.ToLower(strings.TrimSuffix(n, filepath.Ext(n))) == stem {
			look(n, path.Join(path.Dir(to.name), n))
		}
	}
	if from == "" {
		why = "the person means `%s`, which you haven't read"
		if asked := ts.newestAsk(); asked != "" {
			for _, at := range askedFileRe.FindAllStringIndex(asked, 20) { // one they want made isn't there yet
				if n := asked[at[0]:at[1]]; ts.isThere(n) || madeFromRe.MatchString(asked[max(at[0]-60, 0):at[0]]) {
					look(n, n)
				}
			}
			words := askWordRe.FindAllString(strings.ToLower(asked), 2000)
			for _, e := range es { // "turn my notes into a PDF"
				n := e.Name()
				if s := strings.ToLower(strings.TrimSuffix(n, filepath.Ext(n))); e.Type().IsRegular() && len(s) > 3 && slices.Contains(words, s) {
					look(n, path.Join(path.Dir(to.name), n))
				}
			}
		}
	}
	if from == "" || !ts.tellOnce("unread "+strings.ToLower(from)) {
		return ""
	}
	how := ""
	if ts.has("convert_file") {
		how = fmt.Sprintf(" To make it a %s as it is, call convert_file with path %q and save_as %q.", ext, from, to.name)
	}
	return fmt.Sprintf("`%s` wasn't written yet: "+why+".%s To write something of your own from it, call read_file first.", to.name, from, how)
}

// isThere says whether there's a file by a name the person wrote, in the chat's folder or by its whole path.
func (ts *toolSet) isThere(name string) bool {
	rel, out := ts.leads(name)
	if out == "" && ts.folder != "" {
		out = filepath.Join(ts.folder, filepath.FromSlash(rel))
	}
	_, err := os.Stat(out)
	return err == nil
}

// ---------- undo ----------

// undoAsk: the person asks for something to be undone. undoAll: for all of it, and nothing else.
const (
	undoStart = `(?i)(?:^|[.!?\n])\W*(?:(?:no|oh|oops|hmm|wait|please|sorry|actually|ok|okay|can you|could you|would you)\W+)*(?:undo\b|revert\b|(?:put|take|move|change|bring) (?:it|them|that|those|these|this|everything|all(?: of (?:it|them))?) back\b)`
	undoWords = `it|them|that|those|these|this|all|of|everything|the|last|change|changes|move|moves|thing|things|files|again|please|now|you|did|just|made|what|for|me|to|where|how|as|was|were|they`
)

var (
	undoAsk = regexp.MustCompile(undoStart)
	undoAll = regexp.MustCompile(undoStart + `(?:\W+(?:` + undoWords + `)\b)*\W*$`)
)

// undoMore: they ask for more than the last change to be undone, by a number ("the last two changes", "twice"), as
// both or as all of them.
var undoMore = regexp.MustCompile(`^(?:undo|revert)(?: (?:it|that|this|the|my|your|those|these|last|latest|previous|most|recent))* (?:(\d{1,2}|two|three|four|five|six|seven|eight|nine|ten)(?: (?:last|latest|previous|most|recent))*(?: (?:` + undoThings + `|times)\b|\W*$)|(twice)\b|(both)(?: (?:of|the|my|your|those|these|last))*( ` + undoThings + `\b)?|everything\b|all(?: (?:of|the|my|your|those|these|last))* ` + undoThings + `\b)`)

const undoThings = `(?:changes|moves|renames|steps|edits|actions|things)`

// undosWanted is how many of the last changes a message plainly asks to have undone. both: that's all it says, and it
// may be the two files of one change.
func undosWanted(text string) (n int, both bool) {
	todo, _ := plainAsks(askText(text))
	for _, r := range todo {
		m := undoMore.FindStringSubmatch(r)
		switch {
		case m == nil:
		case m[1] != "":
			return max(countOfWord(m[1]), 1), false
		case m[2] != "" || m[4] != "":
			return 2, false
		case m[3] != "":
			return 2, true
		default:
			return undoKept, false
		}
	}
	return 1, false
}

// undoesMore says whether another change is to be undone in this reply, after those that were.
func (ts *toolSet) undoesMore() bool {
	n, both := undosWanted(ts.newestAsk())
	return ts.undos < n && !(both && ts.putBack > 1)
}

// countOfWord is a number written in digits or as a word, 0 for anything else.
func countOfWord(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return int(smallNumber[strings.ToLower(s)])
}

// undoMeant is for a model that changes files when the person has asked for its last change to be undone. When that's
// all they asked and its call is about the same files, that change is undone instead of making it: told to, a 4B said
// it had undone it and hadn't. Otherwise it's told once how it's done. ok: the call is answered.
func (ts *toolSet) undoMeant(ctx context.Context, asks []fileAsk) (res, shown string, bad, ok bool) {
	asked := ts.newestAsk()
	if ts.app == nil || ts.permits == nil || !undoAsk.MatchString(asked) {
		return
	}
	u, _ := ts.lastChange(ctx)
	if u.ID == "" || ts.changedSince(u.ID) != "" || !ts.tellOnce("undo") { // they may mean what was changed after it
		return
	}
	p := &filePlan{oneAsk: oneAsk{ts: ts}, seen: map[string]bool{}, names: map[string][]string{}}
	for _, a := range asks {
		full, _, _, err := p.at(ctx, a.path, false)
		if err != nil || !undoAll.MatchString(asked) {
			continue
		}
		for _, d := range u.Steps {
			for _, at := range []string{d.From, d.To} {
				if at != "" && (inDirFold(at, full) || inDirFold(full, at) && !holdsHome(full) && !inDirFold(full, p.inChat(""))) {
					res, shown, bad = ts.undoLast(ctx)
					if !bad {
						ts.undoneFor = res
						res = "The person asked to undo the last change, so Chimera did that instead of what you called for. " + res
					}
					return res, shown, bad, true
				}
			}
		}
	}
	return fmt.Sprintf(`Nothing was changed yet. They asked you to undo what was changed last (%s): call organize_files now with changes [{"do": "undo"}]. If they mean only a part of it, make your own call again.`, lowerFirst(u.Words)),
		"Didn't change anything yet: you asked for an undo", true, true
}

// ---------- the first so many seconds ----------

var (
	firstOnesRe = regexp.MustCompile(`(?i)\bfirst (\d+|two|three|four|five|six|seven|eight|nine|ten|fifteen|twenty|thirty) ?(seconds?|secs?|s|minutes?|mins?|pages?)\b`)
	smallNumber = map[string]float64{"two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "fifteen": 15, "twenty": 20, "thirty": 30}
)

// firstMeant is what a model is told that starts where the first so many seconds or pages end, when those were
// asked for.
func (ts *toolSet) firstMeant(a toolArgs) string {
	from := float64(a.KeepFrom)
	if from <= 0 || a.KeepTo > 0 {
		return ""
	}
	m := firstOnesRe.FindStringSubmatch(ts.newestAsk())
	if m == nil {
		return ""
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		n = smallNumber[strings.ToLower(m[1])]
	}
	if strings.HasPrefix(strings.ToLower(m[2]), "m") {
		n *= 60
	}
	if n != from || !ts.tellOnce("first") {
		return ""
	}
	starts := fmt.Sprintf("starts after the first %s %s and leaves them out", m[1], m[2])
	if strings.HasPrefix(strings.ToLower(m[2]), "p") {
		starts = fmt.Sprintf("starts at page %v", from)
	}
	return fmt.Sprintf("Nothing was made yet: keep_from %v %s. To keep only the first %s %s, call this with keep_to %v and no keep_from. If the person wants the rest, call it again as it is.", from, starts, m[1], m[2], from)
}

// ---------- a PDF's pages ----------

var (
	onePageRe  = regexp.MustCompile(`(?i)\bpage (\d{1,4})\b(\.[a-z]\w*)?`) // not of "page 2.pdf", a file
	somePageRe = regexp.MustCompile(`(?i)\bpages (\d{1,4}) ?(to|through|until|till|and|-|–|—) ?(\d{1,4})\b`)
	notPageRe  = regexp.MustCompile(`(?i)\b(?:to|until|till|through|from|after|before|since|without|except|but|not|or|remove|delete|drop|cut|skip|take|leave) (?:the |just |only |out )*pages? \d`)
)

// pagesAsked are the pages the person's newest message names, the first and the last. Zeros when it names none, or
// more than one stretch, or what to leave out.
func (ts *toolSet) pagesAsked() (from, to int) {
	asked := ts.newestAsk()
	if notPageRe.MatchString(asked) {
		return 0, 0
	}
	some, one := somePageRe.FindAllStringSubmatch(asked, -1), onePageRe.FindAllStringSubmatch(asked, -1)
	switch {
	case len(some) == 1 && len(one) == 0:
		from, _ = strconv.Atoi(some[0][1])
		to, _ = strconv.Atoi(some[0][3])
		if from < 1 || to < from || strings.EqualFold(some[0][2], "and") && to != from+1 {
			return 0, 0
		}
	case len(one) == 1 && len(some) == 0 && one[0][2] == "":
		from, _ = strconv.Atoi(one[0][1])
		to = from
	}
	return from, to
}

// pagesMeant is what a model is told that takes other pages of a PDF than the ones asked for.
func (ts *toolSet) pagesMeant(a toolArgs) string {
	if convertKinds[extOf(a.Path)] != filePDF || strings.Contains(a.Path, "*") {
		return ""
	}
	from, to := ts.pagesAsked()
	if from == 0 || max(int(a.KeepFrom), 1) == from && int(a.KeepTo) == to || !ts.tellOnce("pages") {
		return ""
	}
	want, gave := fmt.Sprintf("page %d", from), "all of its pages"
	if to > from {
		want = fmt.Sprintf("pages %d to %d", from, to)
	}
	switch first, last := max(int(a.KeepFrom), 1), int(a.KeepTo); {
	case last == first:
		gave = fmt.Sprintf("page %d", first)
	case last > 0:
		gave = fmt.Sprintf("pages %d to %d", first, last)
	case first > 1:
		gave = fmt.Sprintf("page %d and all after it", first)
	}
	return fmt.Sprintf("Nothing was made yet: that takes %s, and the person asked for %s: keep_from %d with keep_to %d. If it's what they mean, make the same call again.", gave, want, from, to)
}

// ---------- a script that wants a module for documents ----------

// documentModules are what scripts make documents with, and the ending write_file makes instead.
var documentModules = map[string]string{"openpyxl": ".xlsx", "xlsxwriter": ".xlsx", "docx": ".docx", "docx2pdf": ".pdf", "pptx": ".pptx", "reportlab": ".pdf", "fpdf": ".pdf", "weasyprint": ".pdf", "pdfkit": ".pdf", "borb": ".pdf"}

// pdfModules are what scripts read PDFs with, and cut them up.
var pdfModules = []string{"pypdf", "pypdf2", "fitz", "pymupdf", "pdfplumber", "pikepdf", "pdfminer", "pdf2image"}

// documentHint says what makes the document a script couldn't, or reads the PDF.
func (ts *toolSet) documentHint(module string) string {
	first, _, _ := strings.Cut(module, ".")
	first = strings.ToLower(first)
	if slices.Contains(pdfModules, first) && ts.set >= toolSetDesk && ts.has("read_file") {
		s := " read_file gives a PDF's words"
		if ts.has("look_at") {
			s += ", look_at shows its pages"
		}
		if ts.set >= toolSetHands && ts.has("start_jobs") { // a lead wanted it in halves for two reviewers (Dec 24 2026)
			s += `, and a job's show takes some of them, like "report.pdf#1-18"`
		}
		return s + "."
	}
	ext := documentModules[first]
	if ext == "" || !ts.has("write_file") || ts.set < toolSetDesk {
		return ""
	}
	from := "from Markdown"
	if ext == ".xlsx" {
		from = "from rows as CSV, with formulas like =SUM(B2:B5)"
	}
	return fmt.Sprintf(" write_file makes a real %s without it, %s.", ext, from)
}
