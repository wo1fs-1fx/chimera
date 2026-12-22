package main

// Reading a page's code through (Dec 22 2026, from the overnight orchestration tests). A game that loads,
// answers its buttons and looks right for a minute can still break its own rules, and a model that plays its
// own game seldom sees it. On Dec 21 the better of two statue games had statues that turned to face the player
// while they were watched, the one thing they must never do, and in the other most of them stood inside the
// rocks and never moved. Both blind judges found it by reading the code; the model that wrote it had played
// each game several times and seen neither.
//
// So check_page has it done, as check_site has a site's words read (proofread.go): an ordinary job of the
// chat's, for a model on another computer that can think. FX1's Qwen4, given the first of those games and a
// little thinking, came back in 11 minutes with nine finds: all nine were right, five of them the judges' own.
// It's done by itself for a page that is mostly script, once it runs without an error, and again when it's
// asked for or much of it is new. Each find comes with the line its code is on; one that quotes code the page
// doesn't have is left out.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"
)

const (
	codeReadName  = "code-read"
	codeReadLeast = 9_000   // characters of script: with fewer, there's little to miss
	codeReadMost  = 100_000 // characters of code that go with it
	codeReadRoom  = 24_000  // tokens a reader needs beside the code, to think and answer in
	codeReadWrote = 26_000  // tokens one wrote for a game of 40,000 characters, its thinking included
	codeReadFresh = 0.4     // the share of lines that have to be new for the code to be read again by itself
	codeReadFiles = 12
	codeAskedMost = 5_000 // characters of what the person asked for
)

const codeReadTask = `The files below are all of a page's own code: a game, a tool or an app that runs in a web browser. You can't run it, so read it, every line, as its tester. The person asked for it in these words:

"""
%s
"""

Find what someone using it would surely run into:

1. A rule the code doesn't keep in every case. Take each rule that was asked for, or that the page itself states, find all the code that has to do with it, and see whether something else breaks it (a thing that must stand still is also turned, scaled or placed somewhere; a count that can be passed or missed).
2. Where the player or the user can get to that breaks it: walking through what looks solid, off the ground or the level, stuck, or with the camera inside something. Follow the numbers: where things are placed, how big they are, how far each may go.
3. Moments that break it: before the first click, after losing or winning, a second round without loading the page again, the mouse let go or the window left, a phone.
4. Code that throws, gives NaN, never ends, or never does anything.

Only what the code itself shows; not taste, not what could be added, nor what only goes wrong when a file doesn't load (its files all do). The surest and worst first, ten at most, and leave out what you aren't sure of. Give each as: the line of code that does it, copied word for word (up to 25 words), what the person sees, and the smallest change that puts it right. Answer with a JSON list and nothing else: [{"code": "", "happens": "", "fix": ""}]`

// How what a reader finds gets to the lead (engineJobs.back).
const (
	readerBrings = "what it finds comes at the end of one of your tools' results, whichever you call next; with nothing left to do, job_results with wait_seconds waits for it."
	readerComes  = "What it finds comes at the end of one of your tools' results, or with job_results."
)

// codeFile is one file of a page's own code, by its path in the chat's folder.
type codeFile struct{ Name, Text string }

var (
	dataURIRe    = regexp.MustCompile(`data:[\w/+.-]+;base64,[A-Za-z0-9+/=]{80,}`)
	jsImportRe   = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(?\s*)["'](\.{1,2}/[^"']+|[^"':@]+\.m?js)["']`)
	entriesRe    = regexp.MustCompile(`\}\s*,?\s*\n\s*\{`)
	scriptTypeRe = regexp.MustCompile(`(?i)\btype\s*=\s*["']?([\w/+.-]+)`)
)

// pageCode is a page with the scripts and style sheets of its own that it loads (a library's, from the internet
// or minified, aren't), and how many characters of script it holds and of everything else.
func pageCode(folder, rel string) (files []codeFile, script, rest int) {
	have := map[string]bool{}
	take := func(from, ref string) (string, bool) { // false: not a file of the folder's to be read
		if from != "" {
			u, err := url.Parse(ref)
			if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" {
				return "", false
			}
			ref = path.Join(path.Dir(from), u.Path)
		}
		if have[ref] || len(files) >= codeReadFiles {
			return "", false
		}
		have[ref] = true
		full, err := insideFolder(folder, ref)
		if err != nil {
			return "", false
		}
		b, err := os.ReadFile(full)
		if err != nil || len(b) > 20*codeReadMost {
			return "", false
		}
		text := dataURIRe.ReplaceAllString(string(b), "data:…")
		if from != "" && len(text) > 4000 && len(text)/(1+strings.Count(text, "\n")) > 400 {
			return "", false // a library kept beside the page
		}
		files = append(files, codeFile{ref, text})
		return text, true
	}
	html, ok := take("", rel)
	if !ok {
		return nil, 0, 0
	}
	type ref struct{ from, to string }
	var next []ref
	imports := func(from, js string) {
		for _, m := range jsImportRe.FindAllStringSubmatch(js, -1) {
			next = append(next, ref{from, m[1]})
		}
	}
	rest = len(html)
	for _, m := range scriptTagRe.FindAllStringSubmatch(html, -1) {
		if s := srcAttrRe.FindStringSubmatch(m[1]); s != nil {
			next = append(next, ref{rel, s[1]})
			continue
		}
		if t := scriptTypeRe.FindStringSubmatch(m[1]); t != nil && !strings.Contains(strings.ToLower(t[1]), "javascript") && !strings.EqualFold(t[1], "module") {
			continue // an import map, a shader, data
		}
		script += len(m[2])
		rest -= len(m[2])
		imports(rel, m[2])
	}
	for len(next) > 0 {
		r := next[0]
		next = next[1:]
		if js, ok := take(r.from, r.to); ok {
			script += len(js)
			imports(files[len(files)-1].Name, js)
		}
	}
	for _, t := range linkTagRe.FindAllString(html, -1) {
		if m := hrefAttrRe.FindStringSubmatch(t); m != nil && strings.Contains(strings.ToLower(t), "stylesheet") {
			if css, ok := take(rel, m[1]); ok {
				rest += len(css)
			}
		}
	}
	return files, script, rest
}

// readCode hands a page's own code to a model on another computer, and says so to the lead. broke is how many
// things went wrong as the page was checked; want is what the lead said of it: without a word it's done once for
// a page that's mostly script, when nothing went wrong, and again when much of it is new.
func (ts *toolSet) readCode(rel string, broke int, want *flexBool) string {
	asked := want != nil && bool(*want)
	if want != nil && !asked || ts.set < toolSetSite || !asked && broke > 0 {
		return ""
	}
	no := func(why string) string {
		if !asked {
			return ""
		}
		return "\nIts code wasn't given to a reader: " + why + "."
	}
	if !ts.hasReaders() {
		return no("no other computer can take jobs in this chat, so read it through yourself")
	}
	files, script, rest := pageCode(ts.folder, rel)
	size := 0
	for _, f := range files {
		size += len(f.Text)
	}
	switch {
	case script == 0 && asked:
		return no("it has no script of its own")
	case !asked && (script < codeReadLeast || script < rest):
		return ""
	case size > codeReadMost:
		return no(fmt.Sprintf("it comes to %s characters, over the %s a reader takes", fmtNum(size), fmtNum(codeReadMost)))
	}
	lines := map[string]bool{}
	for _, f := range files {
		for _, l := range strings.Split(f.Text, "\n") {
			if l = strings.TrimSpace(l); len(l) > 3 {
				lines[l] = true
			}
		}
	}
	j := &remoteJob{Name: codeReadName, reads: "code of " + rel}
	going, last, full := ts.jobs.readingNow(j.reads)
	fresh := 0
	for l := range lines {
		if !last[l] {
			fresh++
		}
	}
	switch {
	case going != "":
		return "\nA reader has its code already:\n- " + going + "\n" + readerComes
	case last != nil && fresh == 0:
		return no("it hasn't changed since it was read")
	case last != nil && !asked && float64(fresh) < codeReadFresh*float64(len(lines)):
		return ""
	case full:
		return no(fmt.Sprintf("this reply has handed over the %d jobs it may", jobsMax))
	}
	said := strings.TrimSpace(ts.asked)
	if len(said) > codeAskedMost { // how it began says what it is, how it ends what's wanted now
		said = strings.ToValidUTF8(said[:codeAskedMost*3/4], "") + "\n…\n" + strings.ToValidUTF8(said[len(said)-codeAskedMost/4:], "")
	}
	j.Task = fmt.Sprintf(codeReadTask, said)
	for _, f := range files {
		fence := tickFence(f.Text)
		j.Files += fmt.Sprintf("\n\nThe file `%s`:\n%s\n%s\n%s", f.Name, fence, strings.TrimRight(f.Text, "\n"), fence)
	}
	folder := ts.folder
	j.found = func(answer string) string {
		return codeFound(answer, files, func(name string) string {
			full, err := insideFolder(folder, name)
			if err != nil {
				return ""
			}
			b, _ := os.ReadFile(full)
			return dataURIRe.ReplaceAllString(string(b), "data:…")
		})
	}
	line := ts.handReader(j, codeReadRoom, codeReadWrote, lines)
	if line == "" {
		return no("no computer lending now has a model that thinks and is quick and roomy enough for it, so read it through yourself")
	}
	return "\nAnother computer's model reads its code through meanwhile, as a tester would: for rules it doesn't always keep, places and moments that break it, and code that never does anything:" +
		"\n- " + line + "\nGo on with the rest. In ten minutes or so " + readerBrings + " Put right what it's right about before you finish."
}

type codeFind struct {
	Code    string `json:"code"`
	Happens string `json:"happens"`
	Fix     string `json:"fix"`
}

// codeFound is a reader's answer as the lead gets it: its finds in a list, each with the line its code is on in
// the file as it is now (now), but for those that quote code the page never had (read). An answer that isn't a
// list goes as it came.
func codeFound(answer string, read []codeFile, now func(name string) string) string {
	var finds []codeFind
	if !jsonList(answer, &finds) {
		return answer
	}
	var was, is []*codeText
	for _, f := range read {
		was, is = append(was, linesOf(f.Name, f.Text)), append(is, linesOf(f.Name, now(f.Name)))
	}
	at := func(in []*codeText, quote string) (string, int) {
		for _, c := range in {
			if n := c.find(quote); n > 0 {
				return c.name, n
			}
		}
		return "", 0
	}
	var b strings.Builder
	n, out := 0, 0
	for _, f := range finds {
		if strings.TrimSpace(f.Happens) == "" {
			continue
		}
		name, line := at(was, f.Code)
		if line == 0 {
			out++
			continue
		}
		n++
		where := fmt.Sprintf("line %d of `%s` as it was read, changed since", line, name)
		if name, line := at(is, f.Code); line > 0 {
			where = fmt.Sprintf("line %d of `%s`", line, name)
		}
		fmt.Fprintf(&b, "\n%d. %s, `%s`: %s", n, where, strings.Join(strings.Fields(strings.ReplaceAll(f.Code, "`", "'")), " "), strings.TrimSpace(f.Happens))
		if fix := strings.TrimSpace(f.Fix); fix != "" {
			b.WriteString(" What it would change: " + fix)
		}
	}
	left := ""
	if out > 0 {
		left = fmt.Sprintf("\n(%s left out: the code quoted isn't in the page.)", countOf(out, "more was", "more were"))
	}
	if n == 0 {
		return "It found nothing that breaks it." + left
	}
	return "What breaks it, the worst first. The reader had the code and couldn't run it, so look at each place before you change it, and see with check_page that the change does what it should." + b.String() + left
}

// jsonList reads the JSON list in an answer, with or without words and a fence around it, or its entries one
// after the other without the list's brackets.
func jsonList(answer string, into any) bool {
	for from := strings.Index(answer, "["); from >= 0; {
		if to := strings.LastIndex(answer, "]"); to > from && json.Unmarshal([]byte(answer[from:to+1]), into) == nil {
			return true
		}
		i := strings.Index(answer[from+1:], "[")
		if i < 0 {
			break
		}
		from += 1 + i
	}
	from, to := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	return from >= 0 && to > from && json.Unmarshal([]byte("["+entriesRe.ReplaceAllString(answer[from:to+1], "},{")+"]"), into) == nil
}

// codeText is a file's code without its spaces, with the line each character is on, to find a quote in that
// was copied with others.
type codeText struct {
	name string
	text string
	line []int32
}

func linesOf(name, text string) *codeText {
	c := &codeText{name: name}
	var b strings.Builder
	line := int32(1)
	for _, r := range text {
		if r == '\n' {
			line++
		}
		if unicode.IsSpace(r) {
			continue
		}
		n, _ := b.WriteRune(r)
		for range n {
			c.line = append(c.line, line)
		}
	}
	c.text = b.String()
	return c
}

// find is the line a quote is on (its longest stretch between "…", its first 60 characters), 0 when it's not
// there. One of under 8 characters says too little.
func (c *codeText) find(quote string) int {
	bare := func(s string) string {
		return strings.Join(strings.Fields(s), "")
	}
	best := ""
	for _, part := range strings.Split(strings.ReplaceAll(quote, "...", "…"), "…") { // a spread's dots end a part too: the longest stays
		if part = bare(part); len(part) > len(best) {
			best = part
		}
	}
	best = strings.Trim(best, "`")
	if len(best) < 8 {
		return 0
	}
	if len(best) > 60 {
		best = strings.ToValidUTF8(best[:60], "")
	}
	if i := strings.Index(c.text, best); i >= 0 {
		return int(c.line[i])
	}
	return 0
}
