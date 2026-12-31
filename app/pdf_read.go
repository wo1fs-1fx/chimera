package main

// PDFs for the engines' tools and for Docs (Dec 16, the user's "Yes, build it"). In a test chat
// that day Qwen3.8 Flash Next was asked to summarise an attached PDF: read_file turned it down
// ("isn't text"), and it spent all 60 of the reply's tool calls on Python that couldn't read it
// (the sandbox has no PDF libraries, and Apple's PDF code aborted there), so it never got the
// words. That PDF, like many printed from a browser or scanned, holds most of its words as
// pictures: its own text was 152 words over 7 pages, while the drawn pages hold about 1,650.
//
// pdf_read.swift, which the Mac app brings compiled (packaging/pdfread.sh; a Chimera without it
// compiles it once into the data folder, given Apple's command line tools), reads a PDF page by
// page with macOS's PDFKit: a page's own text when it has its words, else the words of the page
// as drawn, read by macOS's text recognition (Vision; on macOS 26 its document reader, whose
// tables come back as rows of cells). Which: a page whose own text has 250 words or more is
// taken as it is; any other is drawn and read quickly, and only when that finds clearly more
// words than its text has (or its text is made-up codes) is it read carefully, about half a
// second a page here. PDFKit runs the cells of some tables together ("310", "890" as "310890") or
// gives all their names and then all their numbers, so the helper puts a page's own text right by
// where its letters are drawn (ownWords, Dec 23); a version of it that reads better has the words
// kept from an earlier one read again, and docReading does the same for Docs.
// All on this computer, with no model and nothing to download. It runs in
// the scripts' sandbox (runner.go: no network, the home folder hidden, writes only to its own
// folder), on a link to the PDF (or a copy) in that folder, since a PDF can come from anywhere.
//
// read_file gives the words page by page (readPDF): each page starts with a line of Chimera's
// saying which page it is and whether its words were read from its picture, and pages are read
// only as far as the lines asked for go, kept by the file's SHA-256, so the next call goes on
// from there. look_at draws a page (lookPDF) and looks at it as at a picture: a chart's labels
// and numbers, which the words can't hold together. Tool set 8 says so in read_file's and
// look_at's definitions (engine_tools.go); the older sets' read_file reads PDFs too, and their
// look_at takes a page when it's given one, though their definitions don't say so.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed pdf_read.swift
var pdfReadSwift string

// pdfReadTime is what one read_file or read_url call spends reading pages, at most (a variable, for tests).
var pdfReadTime = 3 * time.Minute

const (
	pdfDocsTime = 15 * time.Minute
	pdfKeepMax  = 400  // PDFs whose words are kept (pdfWords)
	pdfLookPx   = 2048 // a page drawn for look_at, across its longer side
)

var (
	errPDFLocked  = errors.New("it's locked with a password")
	errPDFMacOnly = errors.New("PDFs are read on a Mac only")
	// A Chimera built without the reader, on a Mac that can't compile it: the app as it's given out has it.
	errPDFNoReader = errors.New("this copy of Chimera was built without its PDF reader. The Chimera app from its download page has it; until then, open the PDF in Preview and copy its words from there")
)

// readsPDFs says whether Chimera can read PDFs here: macOS's own reader does it. (Tests have other computers.)
var readsPDFs = func() bool { return runtime.GOOS == "darwin" }

// noPDFHere says of a file that it's a PDF where none can be read: nobody is asked then whether it may be.
func noPDFHere(p string) bool {
	return !readsPDFs() && strings.EqualFold(filepath.Ext(strings.TrimSpace(p)), ".pdf")
}

// pdfNoPage is the error for a page a PDF doesn't have.
type pdfNoPage struct{ pages int }

func (e pdfNoPage) Error() string { return "it has " + countOf(e.pages, "page", "pages") }

var pdfReaderMu sync.Mutex

// pdfReadVersion is the helper's source's hash: words read by another version are read again.
var pdfReadVersion = func() string {
	sum := sha256.Sum256([]byte(pdfReadSwift))
	return hex.EncodeToString(sum[:6])
}()

// pdfReaderPacked is the folder of the Mac app that has the reader compiled. Tests name one of their own.
var pdfReaderPacked = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return pdfHelpersOf(exe)
}

// pdfHelpersOf is that folder for a program in an app: packaging/pdfread.sh, which puts the reader there,
// says why it isn't beside the program.
func pdfHelpersOf(exe string) string {
	return filepath.Join(filepath.Dir(realDir(exe)), "..", "Helpers")
}

// pdfCompiler is the Swift compiler the reader can be made with here, or "": without a developer
// folder, running swiftc would put up macOS's offer to install the tools. (Tests can have none.)
var pdfCompiler = func() string {
	swiftc, err := exec.LookPath("swiftc")
	if err != nil || exec.Command("/usr/bin/xcode-select", "-p").Run() != nil {
		return ""
	}
	return swiftc
}

// pdfReaderFor is the helper: the one the Mac app brings; else, for a Chimera built without it,
// compiled the first time a PDF is read (a few seconds) and kept in the data folder under its
// source's hash: with macOS 26's document reader where the SDK has it, else without it (an older
// Mac's SDK doesn't know it).
func pdfReaderFor(ctx context.Context, dataDir string) (string, error) {
	if !readsPDFs() {
		return "", errPDFMacOnly
	}
	name := "pdfread-" + pdfReadVersion
	if packed := pdfReaderPacked(); packed != "" {
		if bin := filepath.Join(packed, name); fileExists(bin) {
			return bin, nil
		}
	}
	pdfReaderMu.Lock()
	defer pdfReaderMu.Unlock()
	dir := filepath.Join(dataDir, "pdf", "bin")
	bin := filepath.Join(dir, name)
	if fileExists(bin) {
		return bin, nil
	}
	swiftc := pdfCompiler()
	if swiftc == "" {
		return "", errPDFNoReader
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src := filepath.Join(dir, "pdfread.swift")
	if err := os.WriteFile(src, []byte(pdfReadSwift), 0o644); err != nil {
		return "", err
	}
	// It goes on when whoever asked has stopped waiting: a folder's list waits for 4 seconds, less than this takes, and
	// would begin it anew each time.
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer cancel()
	var last []byte
	for _, flags := range [][]string{{"-D", "CHIMERA_DOCUMENTS"}, nil} {
		args := append(append([]string{"-O"}, flags...), "-o", bin+".tmp", src)
		out, err := exec.CommandContext(cctx, swiftc, args...).CombinedOutput()
		if err == nil {
			return bin, os.Rename(bin+".tmp", bin)
		}
		last = out
		if cctx.Err() != nil {
			break
		}
	}
	_ = os.Remove(bin + ".tmp")
	return "", errors.New("couldn't build the PDF reader: " + firstLine(string(last)))
}

// pdfPage is one page as the helper read it.
type pdfPage struct {
	Page   int    `json:"page"`
	Pages  int    `json:"pages"`
	Text   string `json:"text"`
	From   string `json:"from"`   // "text": the PDF's own text; "picture": read from the drawn page; "": no words
	Layer  int    `json:"layer"`  // words in the page's own text
	Quick  int    `json:"quick"`  // words the quick look at the drawn page found (-1: not drawn)
	Seen   int    `json:"seen"`   // words the careful reading found (-1: not read)
	Tables int    `json:"tables"` // tables the document reader found, as rows in Text
}

// pdfErr is what the helper's exit means.
func pdfErr(err error, stderr string) error {
	why := strings.TrimSpace(lastLine(stderr))
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 2:
			return errPDFLocked
		case 3:
			n, _ := strconv.Atoi(strings.Fields(strings.TrimPrefix(why, "it has ") + " 0")[0])
			return pdfNoPage{n}
		}
	}
	if why == "" {
		why = "PDFKit couldn't read it"
	}
	return errors.New(why)
}

// pdfCommand is the helper's command for a PDF: in the scripts' sandbox, on a copy of the PDF in a folder of its
// own, where it may write (dir). done removes it.
func pdfCommand(ctx context.Context, tool, mode, file string, args ...string) (cmd *exec.Cmd, dir string, done func(), err error) {
	dir, err = os.MkdirTemp("", "chimera-pdf-*")
	if err != nil {
		return nil, "", nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	in := filepath.Join(dir, "in.pdf")
	if err := ownCopy(ctx, file, in); err != nil {
		done()
		return nil, "", nil, err
	}
	all := append([]string{mode, in}, args...)
	argv, _, ok := sandboxedWith(tool, all, dir)
	if !ok { // no sandbox-exec here: as Docs always ran it
		argv = append([]string{tool}, all...)
	}
	return exec.CommandContext(ctx, argv[0], argv[1:]...), dir, done, nil
}

// readPDFPages reads a PDF's pages from from to to (0: to its end), handing each to each as it's
// read; each returns false to stop the reading there. Their words are cleaned (cleanPDFText).
func readPDFPages(ctx context.Context, dataDir, file string, from, to int, each func(pdfPage) bool) error {
	return pdfPages(ctx, dataDir, file, each, "read", strconv.Itoa(from), strconv.Itoa(to))
}

// pdfPages runs the helper for a PDF's pages: "read" with from and to, "text" for each page's own text alone, or "rows" for
// that as it stands on the page.
func pdfPages(ctx context.Context, dataDir, file string, each func(pdfPage) bool, mode string, args ...string) error {
	tool, err := pdfReaderFor(ctx, dataDir)
	if err != nil {
		return err
	}
	cmd, _, done, err := pdfCommand(ctx, tool, mode, file, args...)
	if err != nil {
		return err
	}
	defer done()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<20)
	stopped := false
	for sc.Scan() {
		var p pdfPage
		if json.Unmarshal(sc.Bytes(), &p) != nil {
			continue
		}
		p.Text = cleanPDFText(p.Text, p.From == "picture")
		if !each(p) {
			stopped = true
			break
		}
	}
	if stopped {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	switch {
	case stopped:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return pdfErr(err, errb.String())
	}
	return nil
}

// pdfRows hands the own words of pages from to to (0: to the last) to each as they stand on the page, from its top down, a line
// for each row (a variable, for tests).
var pdfRows = func(ctx context.Context, dataDir, file string, from, to int, each func(pdfPage) bool) error {
	if to <= 0 {
		to = 1 << 30
	}
	return pdfPages(ctx, dataDir, file, each, "rows", strconv.Itoa(max(from, 1)), strconv.Itoa(to))
}

// pdfPageCount is how many pages a PDF has, 0 when that isn't known in time. Without it a lead that wanted to hand a PDF of
// three pages to another computer wrote a script to count them, which needed a Python that wasn't there, and its person was
// asked for that (Dec 25 2026).
func (a *App) pdfPageCount(full string, st os.FileInfo, within time.Duration) int {
	key := fmt.Sprintf("%s|%d|%d", full, st.Size(), st.ModTime().UnixNano())
	if n, ok := a.pdfCounts.Load(key); ok {
		return n.(int)
	}
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	n := 0
	err := pdfPages(ctx, a.dataDir, full, func(p pdfPage) bool { n = p.Pages; return false }, "text", "1", "1")
	if err == nil || ctx.Err() == nil { // (a locked one has none to tell, and is asked no more)
		a.pdfCounts.Store(key, n)
	}
	return n
}

// renderPDFPage draws one page as a PNG at most px across into out. It gives how many pages
// the PDF has and the picture's size.
func renderPDFPage(ctx context.Context, dataDir, file string, page, px int, out string) (pages, w, h int, err error) {
	tool, err := pdfReaderFor(ctx, dataDir)
	if err != nil {
		return 0, 0, 0, err
	}
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var stdout, errb bytes.Buffer
	cmd, dir, done, err := pdfCommand(cctx, tool, "render", file, strconv.Itoa(page), strconv.Itoa(px), "page.png")
	if err != nil {
		return 0, 0, 0, err
	}
	defer done()
	cmd.Dir = dir // it writes page.png there, the one place the sandbox lets it write
	cmd.Stdout, cmd.Stderr = &stdout, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 0, 0, 0, ctx.Err()
		}
		e := pdfErr(err, errb.String())
		if np, ok := e.(pdfNoPage); ok {
			return np.pages, 0, 0, e
		}
		return 0, 0, 0, e
	}
	var r struct{ Pages, W, H int }
	if json.Unmarshal(lastLineBytes(stdout.Bytes()), &r) != nil || r.W <= 0 || r.H <= 0 {
		return 0, 0, 0, errors.New("it couldn't be drawn")
	}
	if err := os.Rename(filepath.Join(dir, "page.png"), out); err != nil {
		if err := copyFile(filepath.Join(dir, "page.png"), out); err != nil {
			return 0, 0, 0, err
		}
	}
	return r.Pages, r.W, r.H, nil
}

// lastLineBytes is the last line of what a program printed.
func lastLineBytes(b []byte) []byte {
	b = bytes.TrimSpace(b)
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}

// cleanPDFText is a page's words as read_file and Docs give them: plain line ends, no control
// characters or soft hyphens, no spaces at line ends, a blank line at most between lines. Words
// read from a picture also lose the Cyrillic look-alikes the reader sometimes puts in a Latin
// word ("35B-A3В").
func cleanPDFText(s string, picture bool) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t' || r == '\f' || r == '\v':
			return ' '
		case r == '­' || unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	if picture {
		s = latinLookalikes(s)
	}
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := true // no blank line first
	for _, l := range lines {
		l = strings.TrimRightFunc(l, unicode.IsSpace)
		if l == "" {
			if !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		out = append(out, l)
		blank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// cyrillicLatin is the Cyrillic letters that look like Latin ones, as text recognition mixes them
// into a Latin word.
var cyrillicLatin = map[rune]rune{'А': 'A', 'В': 'B', 'Е': 'E', 'К': 'K', 'М': 'M', 'Н': 'H', 'О': 'O', 'Р': 'P', 'С': 'C', 'Т': 'T',
	'У': 'Y', 'Х': 'X', 'І': 'I', 'Ј': 'J', 'Ѕ': 'S', 'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y', 'х': 'x', 'і': 'i',
	'ј': 'j', 'ѕ': 's'}

// latinLookalikes puts the Latin letter for each Cyrillic look-alike in a word with at least as
// many Latin letters as Cyrillic ones. A Cyrillic word is left as it is, even with a Latin letter
// read into it.
func latinLookalikes(s string) string {
	rs := []rune(s)
	for i := 0; i < len(rs); {
		j := i
		latin, cyr := 0, 0
		for j < len(rs) && !unicode.IsSpace(rs[j]) {
			switch r := rs[j]; {
			case r < 0x80 && unicode.IsLetter(r):
				latin++
			case unicode.Is(unicode.Cyrillic, r):
				cyr++
			}
			j++
		}
		if cyr > 0 && latin >= cyr {
			for k := i; k < j; k++ {
				if l, ok := cyrillicLatin[rs[k]]; ok {
					rs[k] = l
				}
			}
		}
		i = j + 1
	}
	return string(rs)
}

// ---------- the words read_file gives, kept ----------

// pdfWords is what read_file has read of a PDF, kept in the data folder by the file's SHA-256:
// its first pages, in order, so the next call goes on from there.
type pdfWords struct {
	V     string    `json:"v"` // pdfReadVersion
	Sum   string    `json:"sum"`
	Pages int       `json:"pages"` // -1 until a page is read
	Read  []pdfPage `json:"read"`  // pages 1 to len(Read)
}

func pdfWordsDir(dataDir string) string { return filepath.Join(dataDir, "pdf", "words") }

func pdfWordsPath(dataDir, sum string) string {
	return filepath.Join(pdfWordsDir(dataDir), sum[:min(32, len(sum))]+".json")
}

func loadPDFWords(dataDir, sum string) *pdfWords {
	w := &pdfWords{V: pdfReadVersion, Sum: sum, Pages: -1}
	b, err := os.ReadFile(pdfWordsPath(dataDir, sum))
	if err != nil {
		return w
	}
	var kept pdfWords
	if json.Unmarshal(b, &kept) != nil || kept.V != pdfReadVersion || kept.Sum != sum || kept.Pages < 0 || len(kept.Read) > kept.Pages {
		return w
	}
	for i, p := range kept.Read {
		if p.Page != i+1 {
			return w
		}
	}
	return &kept
}

func (w *pdfWords) complete() bool { return w.Pages >= 0 && len(w.Read) >= w.Pages }

// save keeps it, and lets go of the oldest when more than pdfKeepMax PDFs are kept.
func (w *pdfWords) save(dataDir string) {
	dir := pdfWordsDir(dataDir)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	b, err := json.Marshal(w)
	if err != nil {
		return
	}
	p := pdfWordsPath(dataDir, w.Sum)
	if os.WriteFile(p+".tmp", b, 0o644) != nil || os.Rename(p+".tmp", p) != nil {
		_ = os.Remove(p + ".tmp")
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) <= pdfKeepMax {
		return
	}
	type kept struct {
		name string
		at   time.Time
	}
	var all []kept
	for _, e := range ents {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".json") {
			all = append(all, kept{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.After(all[j].at) })
	for _, k := range all[min(pdfKeepMax, len(all)):] {
		_ = os.Remove(filepath.Join(dir, k.name))
	}
}

// pdfLine is a line of the words read_file gives, and the page it's from.
type pdfLine struct {
	text string
	page int
}

// pageLines is a page's lines: Chimera's line saying which page it is (and that its words were
// read from its picture, or that it has none), then its words.
func pageLines(p pdfPage) []pdfLine {
	chart := ""
	if chartLike(p.Text) { // pdf_chart.go
		chart = chartHead
	}
	head := fmt.Sprintf("--- page %d of %d%s ---", p.Page, p.Pages, chart)
	switch {
	case strings.TrimSpace(p.Text) == "":
		return []pdfLine{{fmt.Sprintf("--- page %d of %d: no words on it ---", p.Page, p.Pages), p.Page}}
	case p.From == "picture":
		head = fmt.Sprintf("--- page %d of %d, its words read from its picture%s ---", p.Page, p.Pages, chart)
	}
	out := []pdfLine{{head, p.Page}}
	for _, l := range strings.Split(p.Text, "\n") {
		out = append(out, pdfLine{l, p.Page})
	}
	return out
}

// pagesWords says which pages: "page 3", "pages 1 to 7", "pages 2, 4 and 6 to 9".
func pagesWords(pages []int) string {
	if len(pages) == 0 {
		return ""
	}
	sort.Ints(pages)
	var runs []string
	for i := 0; i < len(pages); {
		j := i
		for j+1 < len(pages) && pages[j+1] == pages[j]+1 {
			j++
		}
		switch {
		case j == i:
			runs = append(runs, strconv.Itoa(pages[i]))
		case j == i+1:
			runs = append(runs, strconv.Itoa(pages[i]), strconv.Itoa(pages[j]))
		default:
			runs = append(runs, fmt.Sprintf("%d to %d", pages[i], pages[j]))
		}
		i = j + 1
	}
	if len(pages) == 1 {
		return "page " + runs[0]
	}
	if len(runs) == 1 {
		return "pages " + runs[0]
	}
	return "pages " + strings.Join(runs[:len(runs)-1], ", ") + " and " + runs[len(runs)-1]
}

// pdfCant is read_file's answer when a PDF's words can't be read here at all.
func pdfCant(rel string, err error) string {
	if errors.Is(err, errPDFMacOnly) {
		return fmt.Sprintf("`%s` is a PDF, and Chimera reads PDFs on a Mac only, so its words can't be read here.", rel)
	}
	return fmt.Sprintf("`%s` is a PDF whose words can't be read here: %s.", rel, strings.TrimSuffix(err.Error(), "."))
}

// readPDF is read_file for a PDF: its words page by page, start and want counted in lines of
// what it gives (Chimera's page lines included), read only as far as those go.
func (ts *toolSet) readPDF(ctx context.Context, full, rel string, start, want int) (string, string, bool) {
	couldnt := "Couldn't read `" + rel + "`"
	if !readsPDFs() {
		return pdfCant(rel, errPDFMacOnly), couldnt + ": PDFs are read on a Mac only", true
	}
	dataDir := ""
	if ts.app != nil {
		dataDir = ts.app.dataDir
	}
	if dataDir == "" {
		return pdfCant(rel, errors.New("Chimera has no data folder to read it with")), couldnt, true
	}
	sum := fileSum(full)
	if sum == "" {
		return fmt.Sprintf("`%s` can't be opened.", rel), couldnt, true
	}
	w := loadPDFWords(dataDir, sum)
	var lines []pdfLine
	for _, p := range w.Read {
		lines = append(lines, pageLines(p)...)
	}
	need := start + want // lines up to start+want-1, and one more to know there's more
	timedOut := false
	if len(lines) < need && !w.complete() {
		added := 0
		rctx, cancel := context.WithTimeout(ctx, pdfReadTime)
		err := readPDFPages(rctx, dataDir, full, len(w.Read)+1, 0, func(p pdfPage) bool {
			if p.Page != len(w.Read)+1 {
				w.Pages = max(w.Pages, p.Pages)
				return false
			}
			w.Pages = p.Pages
			w.Read = append(w.Read, p)
			added++
			lines = append(lines, pageLines(p)...)
			if p.Page < p.Pages {
				ts.say(fmt.Sprintf("Reading %s: page %d of %d…", rel, p.Page+1, p.Pages))
			}
			return len(lines) < need
		})
		timedOut = rctx.Err() != nil && ctx.Err() == nil
		cancel()
		if added > 0 {
			w.save(dataDir)
		}
		switch {
		case ctx.Err() != nil:
			return "Stopped.", "Stopped reading `" + rel + "`", true
		case errors.Is(err, errPDFLocked):
			return fmt.Sprintf("`%s` is a PDF locked with a password, so its words can't be read here. The person can send a copy without the password.", rel),
				couldnt + ": it's locked with a password", true
		case err != nil && !timedOut && len(w.Read) == 0:
			return pdfCant(rel, err), couldnt, true
		case err != nil && !timedOut: // a page it couldn't read: what's read so far, and say so
			if w.Pages < 0 {
				w.Pages = len(w.Read)
			}
		case timedOut && len(w.Read) == 0:
			return fmt.Sprintf("Reading `%s`'s first page took longer than one call has (%d minutes), so none of it was read.", rel, int(pdfReadTime/time.Minute)),
				couldnt + ": its first page took too long", true
		}
	}
	if w.Pages == 0 {
		return fmt.Sprintf("`%s` is a PDF with no pages.", rel), "Read `" + rel + "`: it has no pages", false
	}
	total := len(lines)
	what := "a PDF of " + countOf(w.Pages, "page", "pages")
	readTo := len(w.Read)
	if start > total {
		if w.complete() {
			return fmt.Sprintf("`%s` (%s) gives %s of words, so there's nothing from line %s on.", rel, what, countOf(total, "line", "lines"), fmtNum(start)),
				fmt.Sprintf("Read `%s`: nothing from line %s on", rel, fmtNum(start)), true
		}
		if !timedOut {
			return fmt.Sprintf("`%s` (%s) gives %s of words as far as page %d, and page %d couldn't be read, so there's nothing from line %s on.",
					rel, what, countOf(total, "line", "lines"), readTo, readTo+1, fmtNum(start)),
				fmt.Sprintf("Read `%s`: nothing from line %s on", rel, fmtNum(start)), true
		}
		return fmt.Sprintf("Chimera read pages 1 to %d of `%s` (%s) in the time one call has, %s of words so far, which doesn't reach line %s. Call read_file again with the same start_line to go on reading it.",
				readTo, rel, what, countOf(total, "line", "lines"), fmtNum(start)),
			fmt.Sprintf("Read `%s` as far as page %d of %d", rel, readTo, w.Pages), false
	}
	var body strings.Builder
	last, stoppedAt := 0, 0
	var picPages, charts []int
	firstPage, lastPage := 0, 0
	for i := start - 1; i < total && i < start-1+want; i++ {
		l := lines[i]
		s := l.text
		if len(s) > readLineMax {
			cut := strings.ToValidUTF8(s[:readLineMax], "")
			s = cut + fmt.Sprintf(" … [%s more characters on this line]", fmtNum(len(l.text)-len(cut)))
		}
		if body.Len()+len(s) > ts.resultMax()-600 && last > 0 {
			stoppedAt = i + 1
			break
		}
		body.WriteString(s)
		body.WriteByte('\n')
		last = i + 1
		if firstPage == 0 {
			firstPage = l.page
		}
		if l.page != lastPage {
			lastPage = l.page
			p := w.Read[l.page-1]
			if p.From == "picture" {
				picPages = append(picPages, l.page)
			}
			if chartLike(p.Text) {
				charts = append(charts, l.page)
			}
		}
	}
	var head string
	switch {
	case w.complete() && start == 1 && last == total:
		head = fmt.Sprintf("`%s` (%s; its words, %s, all of them):", rel, what, countOf(total, "line", "lines"))
	case w.complete():
		head = fmt.Sprintf("`%s` (%s; its words, %s), lines %s to %s:", rel, what, countOf(total, "line", "lines"), fmtNum(start), fmtNum(last))
	default:
		head = fmt.Sprintf("`%s` (%s; its words as far as page %d, as read so far), lines %s to %s:", rel, what, readTo, fmtNum(start), fmtNum(last))
	}
	out := head + "\n" + body.String()
	switch {
	case last < total:
		why := ""
		if stoppedAt > 0 {
			why = " (stopped there to keep it short)"
		}
		more := countOf(total-last, "line", "lines") + " more after these"
		if !w.complete() {
			more = "more after these (pages " + strconv.Itoa(lastPage) + " on)"
		}
		out += fmt.Sprintf("[Chimera: %s%s; read on with start_line %d.]", more, why, last+1)
	case !w.complete() && timedOut:
		out += fmt.Sprintf("[Chimera: reading its pages took the time one call has, so this ends at page %d of %d; read on with start_line %d.]", readTo, w.Pages, last+1)
	case !w.complete():
		out += fmt.Sprintf("[Chimera: page %d of %d couldn't be read, so this is as far as its words go.]", readTo+1, w.Pages)
	}
	if len(picPages) > 0 {
		had := "had their words in pictures"
		if len(picPages) == 1 {
			had = "had its words in a picture"
		}
		drawn := "the drawn pages"
		if len(picPages) == 1 {
			drawn = "the drawn page"
		}
		note := fmt.Sprintf("\n[Chimera: %s %s, not as text, so macOS's text recognition read them from %s: a word may be misread, a table comes as rows of cells (| a | b |), and a chart's labels and numbers can come apart.",
			upperFirst(pagesWords(picPages)), had, drawn)
		if ts.set >= toolSetPDF && ts.has("look_at") && ts.cantLook() == "" {
			note += " To see a page as it looks, call look_at with this path and its page."
		}
		out += note + "]"
	}
	out += ts.chartWords(charts)
	shown := fmt.Sprintf("Read `%s` (%s, %s)", rel, countOf(w.Pages, "page", "pages"), countOf(total, "line", "lines"))
	if !(start == 1 && last == total && w.complete()) {
		shown = fmt.Sprintf("Read `%s`, lines %s to %s (%s)", rel, fmtNum(start), fmtNum(last), pagesWords(pageRange(firstPage, lastPage)))
	}
	if n := len(picPages); n > 0 {
		shown += fmt.Sprintf("; %s read from %s", countOf(n, "page", "pages"), map[bool]string{true: "its picture", false: "their pictures"}[n == 1])
	}
	return capResult(strings.TrimSuffix(out, "\n")), shown, false
}

func pageRange(a, b int) []int {
	var out []int
	for p := a; p <= b && p > 0; p++ {
		out = append(out, p)
	}
	return out
}

// pdfToolFacts is a PDF's facts where read_file can read it: its words come from read_file, which
// the note and the listing say instead of that its words aren't read.
func pdfToolFacts(x fileFacts) fileFacts {
	if x.Format == "PDF" && readsPDFs() {
		x.Detail, x.Warn = "A page can link to it or show it in an <iframe>; read_file gives its words, page by page", ""
	}
	return x
}

// ---------- look_at on a page ----------

// lookPDF is look_at for a PDF: the page asked for (its first when none is), drawn, and looked at
// as a picture is.
func (ts *toolSet) lookPDF(ctx context.Context, full, rel string, a toolArgs) (string, string, bool) {
	page := int(a.Page)
	given := page > 0
	if from, to, ok := pagesArg(a.Pages); ok && ts.set >= toolSetHands && readsPDFs() && ts.app != nil && ts.app.dataDir != "" {
		if only := pickedPages(a.Pages); len(only) > 1 {
			return ts.lookPages(ctx, full, rel, only[0], only[0], only, a)
		} else if to > from {
			return ts.lookPages(ctx, full, rel, from, to, nil, a)
		}
		page, given = from, true
	}
	if !given {
		page = 1
	}
	couldnt := fmt.Sprintf("Couldn't look at page %d of `%s`", page, rel)
	if !readsPDFs() {
		return fmt.Sprintf("`%s` is a PDF, and Chimera draws a PDF's pages on a Mac only, so look_at can't look at one here.", rel), couldnt, true
	}
	if ts.app == nil || ts.app.dataDir == "" {
		return fmt.Sprintf("`%s` is a PDF, and its pages can't be drawn here.", rel), couldnt, true
	}
	dir, err := os.MkdirTemp("", "chimera-pdf-page-*")
	if err != nil {
		return fmt.Sprintf("Page %d of `%s` couldn't be drawn: %v.", page, rel, err), couldnt, true
	}
	defer os.RemoveAll(dir)
	png := filepath.Join(dir, "page.png")
	px := pdfLookPx
	if part, closer, _ := lookPartOf(a.Part); closer { // drawn as large as the part needs (lookAtPart says what's wrong with one it can't read)
		px = min(pdfPartPx, max(px, int(float64(px)/max(part.r-part.l, part.b-part.t))))
	}
	pages, w, h, err := renderPDFPage(ctx, ts.app.dataDir, full, page, px, png)
	var np pdfNoPage
	switch {
	case ctx.Err() != nil:
		return "Stopped.", "Stopped looking at `" + rel + "`", true
	case errors.As(err, &np):
		return fmt.Sprintf("`%s` has %s, so there's no page %d.", rel, countOf(np.pages, "page", "pages"), page), couldnt, true
	case errors.Is(err, errPDFLocked):
		return fmt.Sprintf("`%s` is a PDF locked with a password, so its pages can't be drawn here.", rel), couldnt + ": it's locked with a password", true
	case err != nil:
		return fmt.Sprintf("Page %d of `%s` couldn't be drawn: %s.", page, rel, strings.TrimSuffix(err.Error(), ".")), couldnt, true
	}
	st, err := os.Stat(png)
	if err != nil {
		return fmt.Sprintf("Page %d of `%s` couldn't be drawn.", page, rel), couldnt, true
	}
	x := readFacts(png, "page.png", st.Size(), func(string) bool { return false })
	t := lookTarget{full: png, name: fmt.Sprintf("page %d of `%s`", page, rel), x: x, size: st.Size(), page: page,
		what: fmt.Sprintf("a page of a PDF of %s, drawn at %s × %s", countOf(pages, "page", "pages"), fmtNum(w), fmtNum(h))}
	if !given && pages > 1 {
		t.first = true
	}
	return ts.lookAtPart(ctx, t, a)
}

// pdfsNotSearched is what search_files says of the PDFs it passed over: read_file gives their
// words. With before "", a sentence for its "no line has it" answer; else a line of Chimera's.
func pdfsNotSearched(n int, before string) string {
	if n == 0 || !readsPDFs() {
		return ""
	}
	were := fmt.Sprintf("%d PDFs weren't searched", n)
	if n == 1 {
		were = "1 PDF wasn't searched"
	}
	if before == "" {
		return " " + were + ": read_file gives a PDF's words."
	}
	return before + "[Chimera: " + were + ": read_file gives a PDF's words.]"
}
