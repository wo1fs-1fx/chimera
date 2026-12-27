package main

// How a program finds out whether what was made is right (Dec 26 2026): the checks of a plan's pieces, of its build and
// of the test requests, run on the files themselves (orchCheckKinds says what each kind finds out). A page is opened and
// used in a hidden Chrome, a script is run in its sandbox, and everything else is read. Only "look" asks a model.
//
// There are three answers, not two. "unknown" is for what couldn't be found out here, with no Chrome or no model that
// sees, say. It counts neither for what was made nor against it, and a run kept as an example can't have one.

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	checkRight   = "right"
	checkWrong   = "wrong"
	checkUnknown = "unknown"

	orchReadMax   = 20 << 20 // bytes of a file whose words are read
	orchPDFPages  = 200      // pages of a PDF that are read for its words
	orchCheckWait = 5 * time.Minute
)

// orchVerdict is what one check found.
type orchVerdict struct {
	Check orchCheck `json:"check"`
	State string    `json:"state"`
	Why   string    `json:"why,omitempty"`
}

// words is a verdict for whoever has to put it right.
func (v orchVerdict) words() string {
	s := v.Check.Kind
	if v.Check.File != "" {
		s = fmt.Sprintf("`%s` (%s)", v.Check.File, s)
	}
	switch {
	case v.State == checkRight:
		return s + ": right"
	case v.State == checkUnknown:
		return s + " couldn't be checked: " + v.Why
	}
	return s + ": " + v.Why
}

// orchWrongOf are the verdicts that say something is wrong.
func orchWrongOf(vs []orchVerdict) (wrong []orchVerdict) {
	for _, v := range vs {
		if v.State == checkWrong {
			wrong = append(wrong, v)
		}
	}
	return wrong
}

// orchVerdictList is verdicts as a list of lines.
func orchVerdictList(vs []orchVerdict) string {
	var b strings.Builder
	for _, v := range vs {
		b.WriteString("\n- " + strings.ReplaceAll(v.words(), "\n", "\n  "))
	}
	return b.String()
}

// orchLook has a model that sees answer a question about a file: its answer, or why nothing looked.
type orchLook func(ctx context.Context, file, ask string) (answer, why string)

// orchTester checks what was made in one folder.
type orchTester struct {
	ts     *toolSet // its own, blind and with nobody it says anything to: checks are nobody's calls
	answer string   // the answer in words, for the checks that name no file
	look   orchLook // nil: nothing here can look
	data   string   // the app's data folder, where a PDF's reader is
}

// tester is one for a tool set's folder. sees is who looks.
func (ts *toolSet) tester(sees orchLook) *orchTester {
	t := &orchTester{look: sees, ts: &toolSet{app: ts.app, engine: ts.engine, folder: ts.folder, set: toolSetVersion, blind: "Chimera only checks it here",
		runs: map[int]bool{}, webBefore: ts.holdsPages(), noWeb: ts.noWeb, status: ts.status}}
	if ts.app != nil {
		t.data = ts.app.dataDir
	}
	return t
}

// check runs the checks one after the other, in the order they stand.
func (t *orchTester) check(ctx context.Context, checks []orchCheck) (out []orchVerdict) {
	for _, k := range checks {
		cctx, cancel := context.WithTimeout(ctx, orchCheckWait)
		state, why := t.one(cctx, k)
		switch {
		case ctx.Err() != nil:
			state, why = checkUnknown, "it was stopped"
		case cctx.Err() != nil && state == checkWrong && k.Kind == "look":
			state = checkUnknown
		}
		cancel()
		out = append(out, orchVerdict{Check: k, State: state, Why: why})
	}
	return out
}

// there says which of the files that were to be made aren't there, or are empty.
func (t *orchTester) there(files []string) (missing []orchVerdict) {
	for _, f := range files {
		_, _, size, err := t.file(f)
		if err == nil && size == 0 {
			err = errors.New("it's empty")
		}
		if err != nil {
			missing = append(missing, orchVerdict{Check: orchCheck{Kind: "there", File: f}, State: checkWrong, Why: err.Error()})
		}
	}
	return missing
}

// file is a file of the folder by its path there.
func (t *orchTester) file(p string) (full, rel string, size int64, err error) {
	if t.ts.folder == "" {
		return "", p, 0, errors.New("there's no such file")
	}
	full, rel, err = t.ts.where(p)
	if err != nil {
		return "", p, 0, errors.New("there's no such file")
	}
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return "", rel, 0, errors.New("there's no such file")
	}
	return full, rel, st.Size(), nil
}

// has says whether a file that another one names is in the folder.
func (t *orchTester) has(p string) bool {
	st, err := os.Stat(filepath.Join(t.ts.folder, filepath.FromSlash(p)))
	return err == nil && st.Mode().IsRegular()
}

func (t *orchTester) one(ctx context.Context, k orchCheck) (state, why string) {
	full, rel, size := "", "", int64(0)
	if k.File != "" {
		var err error
		if full, rel, size, err = t.file(k.File); err != nil {
			return checkWrong, err.Error()
		}
	}
	if (k.Kind == "json" || k.Kind == "rows") && size > orchReadMax {
		return checkUnknown, fmt.Sprintf("it's %s, too big to read", humanBytes(size))
	}
	switch k.Kind {
	case "page":
		return t.page(ctx, rel, k)
	case "runs":
		return t.runs(ctx, rel, k)
	case "has", "lacks", "length", "links":
		text, err := t.text(ctx, full, rel, size)
		if err != nil {
			return checkUnknown, err.Error()
		}
		return checkWords(k, text, isPageFile(rel))
	case "json":
		return checkJSON(full, k.Words)
	case "rows":
		return checkRows(full, k)
	case "picture":
		x := readFacts(full, rel, size, t.has)
		switch {
		case x.Kind != "picture":
			return checkWrong, "it isn't a picture: it's " + aOr(factsWords(x, size, 1))
		case x.Format != "WebP" && x.Format != "SVG":
			if _, err := decodeFile(full); err != nil {
				return checkWrong, "it can't be opened as a picture: " + err.Error()
			}
		}
		if k.Min > 0 && x.Width > 0 && float64(x.Width) < float64(k.Min) {
			return checkWrong, fmt.Sprintf("it's %d pixels wide, and was to be %.10g or more", x.Width, float64(k.Min))
		}
		return checkRight, ""
	case "model":
		x := readFacts(full, rel, size, t.has)
		if x.Kind != "3d" {
			return checkWrong, "it isn't a 3D model: it's " + aOr(factsWords(x, size, 1))
		} else if x.Warn != "" && x.Detail == "" {
			return checkWrong, strings.TrimSuffix(x.Warn, ".")
		}
		return checkRight, ""
	case "sound":
		return checkSound(ctx, full, readFacts(full, rel, size, t.has), size, k)
	case "look":
		return t.looks(ctx, rel, k)
	}
	return checkUnknown, "Chimera knows no check called " + k.Kind
}

// ---------- pages and scripts, by the tools that open and run them ----------

// page opens a page and does its steps. What has to be in it are words its read steps give or, with no such step, words
// that stand on the page at the end.
func (t *orchTester) page(ctx context.Context, rel string, k orchCheck) (state, why string) {
	steps := slices.Clone(k.Steps)
	b, _ := json.Marshal(steps)
	read, _ := stepsArg(b)
	if len(k.Words) > 0 && !slices.ContainsFunc(read, func(s pageStep) bool { return s.Do == "read" }) {
		steps = append(steps, "read document.body.innerText")
	}
	args, _ := json.Marshal(map[string]any{"path": rel, "steps": steps, "read_code": false})
	said, shown, bad, whole := t.run(ctx, "check_page", args)
	if bad {
		return checkUnknown, shortLine(said, 300)
	}
	// Something it loads never came: a library from the internet, say. What it would do with it isn't known.
	late := orchLateRe.FindString(said)
	_, short, _ := strings.Cut(shown, "`: ")
	if at := strings.LastIndex(shown, ": "); short == "" && at >= 0 { // the name of the page has steps after it
		short = shown[at+2:]
	}
	did := orchDid(said)
	threw := slices.IndexFunc(did, func(s string) bool { return strings.Contains(s, "it threw ") })
	switch {
	case short != "no errors":
		return checkWrong, short + orchPageErrors(said)
	case threw >= 0:
		return checkWrong, fmt.Sprintf("step %d, %s", threw+1, shortLine(did[threw], 300))
	case len(k.Words) > 0:
		// Only what its read steps gave counts: a step's own words have what was typed into the page in them.
		miss := lacking(orchPlain(whole.reads), k.Words)
		if len(miss) == 0 {
			return checkRight, ""
		}
		gave := "nothing"
		if len(did) > 0 {
			gave = shortLine(did[len(did)-1], 300)
		}
		if late == "" {
			return checkWrong, fmt.Sprintf("after its steps it doesn't show %s; the last of them: %s", quoteList(miss), gave)
		}
	}
	if late != "" {
		return checkUnknown, late
	}
	return checkRight, ""
}

// gaveWhole is what a call of a check gave, before it was cut to what a model is shown.
type gaveWhole struct {
	reads   []string // of check_page: what each read step gave, as JSON
	printed string   // of run_script
	more    bool     // it printed more than is kept
	traced  bool     // it printed a Python error, and ended well all the same
}

const wholePrintMax = 1 << 20

// run is a call of a check: what a model would hear of it, and all of what it gave.
func (t *orchTester) run(ctx context.Context, tool string, args []byte) (said, shown string, bad bool, whole gaveWhole) {
	t.ts.whole = &gaveWhole{}
	defer func() { t.ts.whole = nil }()
	said, shown, bad = t.ts.run(ctx, tool, args)
	return said, shown, bad, *t.ts.whole
}

// orchPlain is the words in what read steps gave, without JSON's quotes and escapes.
func orchPlain(reads []string) string {
	var out []string
	for _, r := range reads {
		var v any
		if json.Unmarshal([]byte(r), &v) != nil {
			out = append(out, r)
			continue
		}
		out = append(append(out, r), stringsIn(v)...)
	}
	return strings.Join(out, "\n")
}

var (
	orchLateRe = regexp.MustCompile(`it (?:still hadn't finished loading after [^\n]*?\([^\n]*?\)|didn't finish loading in time)`)
	orchStepRe = regexp.MustCompile(`^\d+\. `)
)

// orchDid is what came of each step of a check_page, from its result.
func orchDid(said string) (did []string) {
	_, after, ok := strings.Cut(said, "Then, as a person would:\n")
	if !ok {
		return nil
	}
	for _, l := range strings.Split(after, "\n") {
		if m := orchStepRe.FindString(l); m != "" && strings.HasPrefix(m, fmt.Sprintf("%d. ", len(did)+1)) {
			did = append(did, l[len(m):])
		} else if len(did) > 0 && strings.HasPrefix(l, "  ") {
			did[len(did)-1] += "\n" + l
		} else {
			break
		}
	}
	return did
}

// orchPageErrors is the first few of a page's errors, from check_page's result.
func orchPageErrors(said string) string {
	var out []string
	in := false
	for _, l := range strings.Split(said, "\n") {
		switch {
		case strings.HasPrefix(l, "Script errors ("), strings.HasPrefix(l, "Console errors ("), strings.HasPrefix(l, "Didn't load ("):
			in = true
		case in && strings.HasPrefix(l, "- "):
			if len(out) < 4 {
				out = append(out, l)
			}
		default:
			in = false
			if strings.HasPrefix(l, "The page stopped answering") || strings.HasPrefix(l, "The screenshot looks ") {
				out = append(out, "- "+shortLine(l, 300))
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return ":\n" + strings.Join(out, "\n")
}

// runs runs a script to its end.
func (t *orchTester) runs(ctx context.Context, rel string, k orchCheck) (state, why string) {
	args, _ := json.Marshal(map[string]any{"path": rel, "args": k.Args})
	said, shown, bad, whole := t.run(ctx, "run_script", args)
	printed := whole.printed
	switch {
	case bad && (strings.HasPrefix(shown, "Couldn't run") || strings.HasPrefix(shown, "Didn't run") || strings.HasPrefix(said, "Nothing was run")):
		return checkUnknown, shortLine(said, 300)
	case bad:
		return checkWrong, shortLine(said, 200) + "\nThe end of what it printed:\n" + capTail(printed, 700)
	}
	switch miss := lacking(printed, k.Words); {
	case len(miss) > 0 && whole.more:
		return checkUnknown, fmt.Sprintf("it printed more than %s, and the end of that doesn't have %s", humanBytes(wholePrintMax), quoteList(miss))
	case len(miss) > 0:
		return checkWrong, fmt.Sprintf("it ran, and didn't print %s. The end of what it printed:\n%s", quoteList(miss), capTail(printed, 500))
	case len(k.Words) == 0 && whole.traced:
		return checkWrong, "it ran to its end, and printed an error on the way:\n" + capTail(printed, 700)
	}
	return checkRight, ""
}

// ---------- words ----------

// text is a file's words, or the answer's where there's no file.
func (t *orchTester) text(ctx context.Context, full, rel string, size int64) (string, error) {
	switch {
	case full == "":
		return t.answer, nil
	case size > orchReadMax:
		return "", fmt.Errorf("it's %s, too big to read", humanBytes(size))
	case fileExt(rel) == ".docx":
		if words := docxWords(full); strings.TrimSpace(words) != "" {
			return words, nil
		}
		return "", errors.New("it has no words that can be read here")
	case fileExt(rel) == ".pdf":
		var b strings.Builder
		err := readPDFPages(ctx, t.data, full, 1, orchPDFPages, func(p pdfPage) bool {
			b.WriteString(p.Text + "\n")
			return true
		})
		if err != nil {
			return "", fmt.Errorf("its words can't be read here (%v)", err)
		}
		return b.String(), nil
	}
	b, err := readFile(full)
	if err != nil {
		return "", errors.New("it can't be read")
	}
	return strings.ToValidUTF8(string(b), "�"), nil
}

var (
	orchTagRe   = regexp.MustCompile(`(?s)<!--.*?-->|<(script|style)\b.*?</(script|style)\s*>|<[^>]*>`)
	orchSpaceRe = regexp.MustCompile(`[\s\p{Zs}]+`)
)

// asCompared is words as they're compared: small letters, one kind of quote and dash, one space between two.
func asCompared(s string) string {
	s = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "–", "-", "—", "-", "‑", "-", "\u00ad", "", "\u200b", "").Replace(s)
	return strings.TrimSpace(orchSpaceRe.ReplaceAllString(strings.ToLower(s), " "))
}

// lacking are those of the words that aren't in the text. A page's own marks for a letter (&amp;) count as that letter.
func lacking(text string, words []string) (miss []string) {
	raw := asCompared(text)
	read := asCompared(html.UnescapeString(text))
	for _, w := range words {
		if p := asCompared(w); p != "" && !strings.Contains(raw, p) && !strings.Contains(read, p) {
			miss = append(miss, w)
		}
	}
	return miss
}

// checkWords is the checks a text's words decide.
func checkWords(k orchCheck, text string, page bool) (state, why string) {
	switch k.Kind {
	case "has":
		if miss := lacking(text, k.Words); len(miss) > 0 {
			return checkWrong, "it doesn't have " + quoteList(miss)
		}
	case "lacks":
		var had []string
		for _, w := range k.Words {
			if len(lacking(text, []string{w})) == 0 {
				had = append(had, w)
			}
		}
		if len(had) > 0 {
			return checkWrong, "it has " + quoteList(had) + ", which it wasn't to have"
		}
	case "length":
		if page {
			text = html.UnescapeString(orchTagRe.ReplaceAllString(text, " "))
		}
		return asMany(len(strings.Fields(text)), k, "word", "words")
	case "links":
		seen := map[string]bool{}
		for _, l := range webLinkRe.FindAllString(html.UnescapeString(text), -1) {
			seen[webKeyOf(strings.TrimRight(l, ".,;:!?"))] = true
		}
		return asMany(len(seen), k, "different link", "different links")
	}
	return checkRight, ""
}

// asMany says whether there are as many as the check wants.
func asMany(n int, k orchCheck, one, many string) (state, why string) {
	least, most := float64(k.Min), float64(k.Max)
	if float64(n) >= least && (most <= 0 || float64(n) <= most) {
		return checkRight, ""
	}
	want := fmt.Sprintf("%.10g or more", least)
	if most > 0 {
		want = fmt.Sprintf("%.10g to %.10g", least, most)
		if least <= 0 {
			want = fmt.Sprintf("%.10g at most", most)
		}
	}
	return checkWrong, fmt.Sprintf("it has %s, and was to have %s", countOf(n, one, many), want)
}

// ---------- data ----------

func checkJSON(full string, keys []string) (state, why string) {
	b, err := readFile(full)
	if err != nil {
		return checkUnknown, "it can't be read"
	}
	var v any
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\ufeff")), &v); err != nil {
		return checkWrong, "it isn't whole JSON: " + err.Error()
	}
	has := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				has[asCompared(k)] = true
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(v)
	var miss []string
	for _, k := range keys {
		if !has[asCompared(k)] {
			miss = append(miss, k)
		}
	}
	if len(miss) > 0 {
		return checkWrong, "it has no key " + quoteList(miss)
	}
	return checkRight, ""
}

func checkRows(full string, k orchCheck) (state, why string) {
	b, err := readFile(full)
	if err != nil {
		return checkUnknown, "it can't be read"
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	head, _, _ := bytes.Cut(b, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma = ','
	for _, c := range []rune{';', '\t'} { // whichever parts its first line into more
		if bytes.Count(head, []byte(string(c))) > bytes.Count(head, []byte(string(r.Comma))) {
			r.Comma = c
		}
	}
	r.TrimLeadingSpace = true
	var names []string
	rows := -1
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return checkWrong, "it isn't a whole table: " + err.Error()
		}
		if rows++; rows == 0 {
			for _, n := range row {
				names = append(names, asCompared(n))
			}
		}
	}
	if rows < 0 {
		return checkWrong, "it's empty"
	}
	var miss []string
	for _, w := range k.Words {
		if !slices.Contains(names, asCompared(w)) {
			miss = append(miss, w)
		}
	}
	if len(miss) > 0 {
		return checkWrong, fmt.Sprintf("it has no column %s: its first line is %s", quoteList(miss), shortLine(string(head), 200))
	}
	if k.Min <= 0 && k.Max <= 0 {
		return checkRight, ""
	}
	return asMany(rows, k, "row", "rows")
}

// ---------- sound ----------

func checkSound(ctx context.Context, full string, x fileFacts, size int64, k orchCheck) (state, why string) {
	if x.Kind != "audio" {
		return checkWrong, "it isn't a sound: it's " + aOr(factsWords(x, size, 1))
	}
	secs := x.Secs
	if secs <= 0 {
		secs = soundSecs(ctx, full)
	}
	if secs <= 0 {
		if k.Min > 0 || k.Max > 0 || !canUse("afinfo") && !canUse("ffmpeg") {
			return checkUnknown, "nothing here can tell how long it is"
		}
		return checkWrong, "nothing can play it"
	}
	// A song asked for at 30 seconds may well be 29.9 long.
	if n := math.Round(secs); k.Min > 0 && n < float64(k.Min) || k.Max > 0 && n > float64(k.Max) {
		_, why := asMany(int(n), k, "second", "seconds")
		return checkWrong, why
	}
	return checkRight, ""
}

// soundSecs is how long a sound is by the programs that play it here (0: none can tell). They read a copy, in a folder
// they're fenced into, as a conversion's do.
func soundSecs(ctx context.Context, full string) float64 {
	dir, err := os.MkdirTemp("", "chimera-sound-*")
	if err != nil {
		return 0
	}
	defer os.RemoveAll(dir)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	b, err := readFile(full)
	if err != nil {
		return 0
	}
	p := filepath.Join(dir, "sound"+fileExt(full))
	if os.WriteFile(p, b, 0o600) != nil {
		return 0
	}
	return (&converting{ctx: ctx, dir: dir}).playsFor(p)
}

// ---------- looks ----------

const orchLookHow = " Begin your answer with yes or no, and then say in one sentence what you see."

// looks asks a model that sees.
func (t *orchTester) looks(ctx context.Context, rel string, k orchCheck) (state, why string) {
	if t.look == nil {
		return checkUnknown, "no model that sees could look at it"
	}
	said, cant := t.look(ctx, rel, strings.TrimSpace(k.Ask)+orchLookHow)
	if said == "" {
		return checkUnknown, firstOf(cant, "nothing looked at it")
	}
	switch yes, sure := yesOrNo(said); {
	case !sure:
		return checkUnknown, fmt.Sprintf("asked %q, the model that looked said neither yes nor no: %s", k.Ask, shortLine(said, 300))
	case !yes:
		return checkWrong, fmt.Sprintf("asked %q, the model that looked at it said: %s", k.Ask, shortLine(said, 300))
	}
	return checkRight, ""
}

var yesNoRe = regexp.MustCompile(`(?i)^[\s"'*_#>]*(yes|no)\b`)

func yesOrNo(said string) (yes, sure bool) {
	m := yesNoRe.FindStringSubmatch(said)
	return m != nil && strings.EqualFold(m[1], "yes"), m != nil
}

// lookHere asks a model on this computer that sees, through look_at and check_page: eyes, one in Ollama, or the one that looks
// for Chimera (""). It goes by the tool set as it is now.
func (ts *toolSet) lookHere(eyes string) orchLook {
	folder, held := ts.folder, ts.holdsPages()
	return func(ctx context.Context, file, ask string) (string, string) {
		here := &toolSet{app: ts.app, engine: ts.engine, eyes: eyes, folder: folder, set: toolSetVersion, webBefore: held, noWeb: ts.noWeb, status: ts.status}
		defer here.finish()
		name, args := "look_at", map[string]any{"path": file, "question": ask}
		if isPageFile(file) {
			name, args["read_code"] = "check_page", false
		}
		b, _ := json.Marshal(args)
		said, _, bad := here.run(ctx, name, b)
		if _, answer, ok := strings.Cut(said, "and answered:\n"); ok && !bad {
			if at := strings.Index(answer, "\nThe screenshot is kept outside"); at >= 0 {
				answer = answer[:at]
			}
			return strings.TrimSpace(answer), ""
		}
		if _, why, ok := strings.Cut(said, "Nothing looked at the screenshot: "); ok {
			said, _, _ = strings.Cut(why, "\n")
		}
		return "", shortLine(said, 300)
	}
}
