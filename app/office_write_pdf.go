package main

// A PDF: Markdown laid out as a page, or a web page as it is, printed by a hidden Chrome. The page is kept off the
// internet as it prints (heldChrome): a document needs nothing from there, and one made to trick somebody gets
// nothing out. The same page, whole in one file, is what convert_file makes of a document as .html.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	pdfPrintTime  = 2 * time.Minute
	pageAwakeWait = 15 * time.Second // for a page's scripts to let anybody else have a turn
	noChromePDF   = "there's no Chrome (or Chromium, or Edge) on this computer, which Chimera prints PDFs with"
)

var pagePicsMax = 100 << 20 // bytes of the pictures a page is printed with; tests set less

var (
	pagePartRe  = regexp.MustCompile(`(?is)^\s*<(?:h[1-6]|p|div|table|ul|ol|section|article|main|body)\b[^<>]*>.*</`)
	wholePageRe = regexp.MustCompile(`(?is)^\s*(?:<\?xml[^>]*>\s*)?(?:<!--.*?-->\s*)*<(?:!doctype\s+html|html)\b`)
	pdfPageRe   = regexp.MustCompile(`/Type\s*/Page\b`)
)

var (
	pageOnlyRe = regexp.MustCompile(`(?i)<(?:ul|ol|li|section|article|main|body)\b`)
	pageRawRe  = regexp.MustCompile(`(?is)<(?:pre|code|script|style)\b.*?</(?:pre|code|script|style)\s*>`)
)

// pagePart says whether words are a piece of a web page, and not Markdown with a few tags in front as a README has.
func pagePart(s string) bool {
	return pagePartRe.MatchString(s) && (pageOnlyRe.MatchString(s) || !plainMarksRe.MatchString(pageRawRe.ReplaceAllString(s, "")))
}

func (m *docMaker) pdfDocument(content string) (*madeDoc, error) {
	if wholePageRe.MatchString(content) { // a web page, with what's in the chat's folder behind it
		folder := m.near
		if folder == "" && m.ts != nil {
			folder = m.ts.folder
		}
		return m.printPage(content, "", folder)
	}
	page, n, err := m.markdownPage(content)
	if err != nil {
		return nil, err
	}
	d, err := m.printPage(page+tableFit(), "", "")
	if err == nil {
		d.is += holdsWords(n)
	}
	return d, err
}

// tableFit gives the tables of a document's page that are wider than its lines smaller letters, until they fit: on
// paper what stands past the edge is cut off.
func tableFit() string {
	wide := 8.5
	if !letterPaper() {
		wide = 8.27
	}
	return fmt.Sprintf(`<script>(() => {
  const look = document.body.style;
  look.cssText = "max-width: none; margin: 0; padding: 0; width: %.2fin"; // as on paper
  for (const t of document.querySelectorAll("table")) {
    const line = document.createElement("div"), wide = (x) => x.getBoundingClientRect().width;
    t.before(line);
    let size = parseFloat(getComputedStyle(t).fontSize);
    for (let k = 0; k < 9 && wide(t) > wide(line) + 0.5; k++) t.style.fontSize = (size *= wide(line) / wide(t) * 0.99) + "px";
    line.remove();
  }
  look.cssText = "";
})()</script>`, wide-2*0.9)
}

// printPage prints a page, or a page file in a folder (its path there).
func (m *docMaker) printPage(html, file, folder string) (*madeDoc, error) {
	ctx, cancel := context.WithTimeout(m.ctx, pdfPrintTime)
	defer cancel()
	stopped := func(err error) error {
		if m.ctx.Err() != nil {
			return m.ctx.Err()
		}
		if ctx.Err() != nil {
			err = errors.New("printing it took over " + durWords(pdfPrintTime) + ", so it was stopped")
		}
		return heavyOr(ctx, err)
	}
	if chromePath() == "" {
		return nil, errors.New(noChromePDF + getChrome() + ". Write it as .docx or .html instead")
	}
	r, why := startPageRig(ctx, true)
	if why != "" {
		return nil, stopped(errors.New(why + ". Write it as .docx or .html instead"))
	}
	defer r.stop()
	ctx, done := r.light(ctx)
	defer done()
	log, err := r.show(ctx, html, file, folder)
	defer r.cur.Store(nil)
	if err != nil {
		return nil, stopped(err)
	}
	// Pictures that wait to be scrolled to are asked for now, and everything there is given a moment to show.
	_, _ = r.cc.call(ctx, "Runtime.evaluate", map[string]any{"awaitPromise": true, "timeout": 10_000, "expression": `(async()=>{
for (const i of document.querySelectorAll("img[loading=lazy]")) i.loading = "eager";
const all = Promise.all([document.fonts.ready, ...[...document.images].filter((i) => !i.complete).map((i) => new Promise((ok) => { i.onload = i.onerror = ok; }))]);
await Promise.race([all, new Promise((ok) => setTimeout(ok, 8000))]); })()`})
	wide, high := 8.5, 11.0
	if !letterPaper() {
		wide, high = 8.27, 11.69
	}
	res, err := r.cc.call(ctx, "Page.printToPDF", map[string]any{"printBackground": true, "preferCSSPageSize": true, "paperWidth": wide, "paperHeight": high,
		"marginTop": 0.5, "marginBottom": 0.5, "marginLeft": 0.5, "marginRight": 0.5, "generateTaggedPDF": !m.untagged, "generateDocumentOutline": true, "transferMode": "ReturnAsStream"})
	var out struct {
		Stream string `json:"stream"`
	}
	if err != nil || json.Unmarshal(res, &out) != nil || out.Stream == "" {
		return nil, stopped(errors.New("Chrome couldn't print it"))
	}
	var data []byte
	for {
		res, err := r.cc.call(ctx, "IO.read", map[string]any{"handle": out.Stream, "size": 4 << 20})
		var part struct {
			Data   string `json:"data"`
			Base64 bool   `json:"base64Encoded"`
			EOF    bool   `json:"eof"`
		}
		if err != nil || json.Unmarshal(res, &part) != nil {
			return nil, stopped(errors.New("Chrome couldn't print it"))
		}
		b := []byte(part.Data)
		if part.Base64 {
			if b, err = base64.StdEncoding.DecodeString(part.Data); err != nil {
				return nil, errors.New("Chrome couldn't print it")
			}
		}
		if data = append(data, b...); len(data) > docMadeMax {
			return nil, fmt.Errorf("it's over the %s a document made here can be: use fewer or smaller pictures", humanBytes(docMadeMax))
		}
		if part.EOF || len(b) == 0 {
			break
		}
	}
	if !strings.HasPrefix(string(data[:min(len(data), 5)]), "%PDF-") {
		return nil, errors.New("Chrome couldn't print it")
	}
	log.mu.Lock()
	var lost []string
	for _, f := range log.failed {
		if name, ok := strings.CutSuffix(f, " (not in the chat's folder)"); ok {
			f = "`" + name + "`"
		}
		if len(lost) < 5 {
			lost = append(lost, f)
		}
	}
	kept := log.keptHosts()
	log.mu.Unlock()
	if len(lost) > 0 {
		m.note("It names what couldn't be loaded, so that isn't in it: " + strings.Join(lost, ", "))
	}
	if len(kept) > 0 {
		m.note("It loads things from " + andList(kept) + ", which a page being printed is kept from: put pictures it needs in its folder")
	}
	is := "a PDF"
	if n := len(pdfPageRe.FindAll(data, -1)); n > 0 {
		is = "a PDF of " + countOf(n, "page", "pages")
	}
	return &madeDoc{data: data, is: is}, nil
}

// printMemory is the most the hidden Chrome may hold for a page that's printed or drawn, all of its programs together:
// a page from anywhere asks for as much as it likes, and a long table for more than there is. Tests set less.
var printMemory int64 = 4 << 30

type tooHeavy struct{ most int64 }

func (e tooHeavy) Error() string {
	return "the hidden Chrome took over " + humanBytes(e.most) + " of memory for it, so it was stopped: make it in smaller parts"
}

// heavyOr is why work on a page came to nothing: that it was too heavy, when it was.
func heavyOr(ctx context.Context, err error) error {
	var heavy tooHeavy
	if errors.As(context.Cause(ctx), &heavy) {
		return heavy
	}
	return err
}

// light watches what Chrome holds while a page is worked on, and ends it when that's too much (tooHeavy, as the
// context's cause). Windows has no quick way to tell.
func (r *pageRig) light(ctx context.Context) (context.Context, func()) {
	ctx, end := context.WithCancelCause(ctx)
	if runtime.GOOS == "windows" {
		return ctx, func() { end(nil) }
	}
	group, most := strconv.Itoa(r.h.cmd.Process.Pid), printMemory
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(400 * time.Millisecond):
			}
			held := int64(0)
			for _, l := range strings.Split(runOut(3*time.Second, "ps", "-axo", "pgid=,rss="), "\n") {
				if f := strings.Fields(l); len(f) == 2 && f[0] == group {
					kb, _ := strconv.ParseInt(f[1], 10, 64)
					held += kb << 10
				}
			}
			if held > most {
				end(tooHeavy{most})
				killGroup(r.h.cmd)
				return
			}
		}
	}()
	return ctx, func() { end(nil) }
}

// show opens a page in the hidden Chrome, or a page file in a folder (its path there), and waits until it has loaded.
func (r *pageRig) show(ctx context.Context, html, file, folder string) (*pageLog, error) {
	tok, at := "", ""
	if file != "" {
		tok, at = r.pa.previews.addFile(file, folder), (&url.URL{Path: file}).EscapedPath()
	} else {
		tok = r.pa.previews.add(html, folder)
	}
	// It stays where it is, an alert is answered, and it opens nothing (keep).
	r.play.Store(true)
	pattern := map[string]any{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"}
	_, _ = r.cc.call(ctx, "Fetch.enable", map[string]any{"patterns": []any{pattern}})
	_, _ = r.cc.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": "window.print = () => {}; window.open = () => null;"})
	base := fmt.Sprintf("http://127.0.0.1:%d/preview/%s/", r.port, tok)
	log := &pageLog{base: base, folder: folder, loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, held: r.held}
	r.cur.Store(log)
	if _, err := r.cc.call(ctx, "Page.navigate", map[string]any{"url": base + at}); err != nil {
		return log, errors.New("Chrome couldn't open the page")
	}
	select {
	case <-log.loaded:
	case <-time.After(pageLoadWait):
	case <-ctx.Done():
		return log, errors.New("the page never finished loading")
	}
	soon, cancel := context.WithTimeout(ctx, pageAwakeWait)
	defer cancel()
	if _, err := r.cc.call(soon, "Runtime.evaluate", map[string]any{"expression": "1", "returnByValue": true}); err != nil {
		return log, errors.New("its scripts never come to an end, so there's nothing to see yet")
	}
	return log, nil
}

// holdsWords says what's in a document made here: " with 3 headings, a table and 2 pictures".
func holdsWords(n map[string]int) string {
	var out []string
	for _, x := range [][2]string{{"heading", "headings"}, {"table", "tables"}, {"picture", "pictures"}} {
		if n := n[x[0]]; n == 1 {
			out = append(out, "a "+x[0])
		} else if n > 1 {
			out = append(out, fmt.Sprintf("%d %s", n, x[1]))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return " with " + andList(out)
}

// ---------- Markdown as a page ----------

type pageMaker struct {
	*docMaker
	b     strings.Builder
	lists []string // the open lists, "ul" or "ol", outermost first
	quote int
	n     map[string]int
	size  int // bytes of the pictures in it
}

// markdownPage is a document as a web page, whole in one file. n: how many of what is in it.
func (m *docMaker) markdownPage(content string) (page string, n map[string]int, err error) {
	blocks := parseMarkdown(content)
	if len(blocks) == 0 {
		return "", nil, errors.New("there's nothing in it")
	}
	p := &pageMaker{docMaker: m, n: map[string]int{}}
	title := ""
	for _, b := range blocks {
		if title == "" && b.kind == mdHeading {
			title = plainRuns(b.runs)
		}
		p.block(b)
	}
	p.within(0, 0)
	size := "Letter"
	if !letterPaper() {
		size = "A4"
	}
	return "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>" + xmlText(firstNonEmpty(title, "Document")) + "</title>\n<style>\n" +
		"@page { size: " + size + "; margin: 0.9in; }\n" + pageLook + "</style>\n</head>\n<body>\n" + p.b.String() + "</body>\n</html>\n", p.n, nil
}

const pageLook = `body { font: 11pt/1.5 Arial, Helvetica, "Liberation Sans", sans-serif; color: #1b1e21; background: #fff; margin: 0; overflow-wrap: break-word; }
h1, h2, h3, h4, h5, h6 { line-height: 1.2; margin: 1.3em 0 .45em; break-after: avoid; }
h1 { font-size: 21pt; } h2 { font-size: 15pt; } h3 { font-size: 12.5pt; } h4, h5, h6 { font-size: 11pt; }
body > :first-child { margin-top: 0; }
p, ul, ol, table, pre, blockquote { margin: 0 0 .75em; }
ul, ol { padding-left: 1.7em; } li { margin: .15em 0; } li > ul, li > ol { margin: .15em 0; }
li.task { list-style: none; margin-left: -1.35em; }
table { border-collapse: collapse; width: 100%; } tr { break-inside: avoid; }
th, td { border: 1px solid #b8bec5; padding: .35em .55em; text-align: left; vertical-align: top; } th { background: #eef1f4; }
pre { font: 9.5pt/1.4 "Courier New", Courier, monospace; background: #f4f5f7; padding: .7em .9em; white-space: pre-wrap; overflow-wrap: anywhere; }
code { font-family: "Courier New", Courier, monospace; font-size: .95em; background: #f4f5f7; padding: 0 .2em; } pre code { background: none; padding: 0; font-size: 1em; }
blockquote { border-left: 3px solid #c8ccd0; padding-left: 1em; margin-left: 0; font-style: italic; }
img { max-width: 100%; max-height: 8.5in; height: auto; } a { color: #0b57d0; }
hr { border: 0; border-top: 1px solid #c8ccd0; margin: 1.2em 0; } .break { break-after: page; }
@media screen { body { max-width: 46rem; margin: 2.5rem auto; padding: 0 1.25rem; } }
`

// within closes what's open past a depth of lists and quotes, and opens the quotes that aren't.
func (p *pageMaker) within(lists, quote int) {
	if quote != p.quote {
		lists = 0
	}
	for len(p.lists) > lists {
		k := len(p.lists) - 1
		p.b.WriteString("</li></" + p.lists[k] + ">\n")
		p.lists = p.lists[:k]
	}
	for ; p.quote > quote; p.quote-- {
		p.b.WriteString("</blockquote>\n")
	}
	for ; p.quote < quote; p.quote++ {
		p.b.WriteString("<blockquote>\n")
	}
}

func (p *pageMaker) block(b mdPiece) {
	if b.kind == mdItem {
		p.item(b)
		return
	}
	if b.more {
		p.within(b.level+1, b.quote)
	} else {
		p.within(0, b.quote)
	}
	switch b.kind {
	case mdHeading:
		p.n["heading"]++
		tag := fmt.Sprintf("h%d", min(max(b.level, 1), 6))
		p.b.WriteString("<" + tag + ">" + p.runs(b.runs) + "</" + tag + ">\n")
	case mdPara:
		p.b.WriteString("<p>" + p.runs(b.runs) + "</p>\n")
	case mdCode:
		p.b.WriteString("<pre><code>" + xmlText(strings.Join(b.code, "\n")) + "</code></pre>\n")
	case mdRule:
		p.b.WriteString("<hr>\n")
	case mdPageBreak:
		p.b.WriteString("<div class=\"break\"></div>\n")
	case mdTable:
		p.n["table"]++
		p.table(b)
	}
}

// item writes a list's point, opening and closing the lists it's in.
func (p *pageMaker) item(b mdPiece) {
	tag, open := "ul", "<ul>"
	if b.order > 0 {
		if tag, open = "ol", "<ol>"; b.order != 1 {
			open = fmt.Sprintf("<ol start=\"%d\">", b.order)
		}
	}
	p.within(b.level+1, b.quote)
	if k := len(p.lists) - 1; k == b.level {
		if p.lists[k] == tag && !b.fresh {
			p.b.WriteString("</li>\n")
		} else {
			p.within(b.level, b.quote)
		}
	}
	for len(p.lists) < b.level {
		p.b.WriteString("<ul><li>")
		p.lists = append(p.lists, "ul")
	}
	if len(p.lists) == b.level {
		p.b.WriteString(open + "\n")
		p.lists = append(p.lists, tag)
	}
	if b.task != 0 {
		p.b.WriteString(`<li class="task">` + map[byte]string{' ': "☐ ", 'x': "☑ "}[b.task])
	} else {
		p.b.WriteString("<li>")
	}
	p.b.WriteString(p.runs(b.runs))
}

func (p *pageMaker) table(b mdPiece) {
	align := func(c int) string {
		if c < len(b.align) && (b.align[c] == 'c' || b.align[c] == 'r') {
			return ` style="text-align: ` + map[byte]string{'c': "center", 'r': "right"}[b.align[c]] + `"`
		}
		return ""
	}
	bare := true
	for _, c := range b.rows[0] {
		bare = bare && len(c) == 0
	}
	p.b.WriteString("<table>\n")
	for i, r := range b.rows {
		if i == 0 && bare {
			continue
		}
		tag := "td"
		if i == 0 {
			tag = "th"
			p.b.WriteString("<thead>")
		}
		p.b.WriteString("<tr>")
		full := len(b.rows[0])
		if full > mdPad { // a very wide table's short rows stay short
			full = len(r)
		}
		for c := range full {
			p.b.WriteString("<" + tag + align(c) + ">")
			if c < len(r) {
				p.b.WriteString(p.runs(r[c]))
			}
			p.b.WriteString("</" + tag + ">")
		}
		p.b.WriteString("</tr>")
		if i == 0 {
			p.b.WriteString("</thead>")
		}
		p.b.WriteString("\n")
	}
	p.b.WriteString("</table>\n")
}

func (p *pageMaker) runs(runs []mdRun) string {
	var b strings.Builder
	for _, r := range runs {
		if r.brk {
			b.WriteString("<br>\n")
			continue
		}
		if r.pic != "" {
			pic := p.picture(r)
			if pic != nil {
				if p.size += len(pic.data); p.size > pagePicsMax {
					p.note("Its pictures are more than one PDF made here can hold, so the last ones aren't in it")
					pic = nil
				}
			}
			if pic != nil {
				p.n["picture"]++
				kind := map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif"}[pic.ext]
				fmt.Fprintf(&b, `<img src="data:%s;base64,%s" alt="%s" width="%d" height="%d">`, kind, base64.StdEncoding.EncodeToString(pic.data), xmlText(r.text), pic.w, pic.h)
			} else if r.text != "" { // what it would have shown
				b.WriteString("<i>[" + xmlText(r.text) + "]</i>")
			}
			continue
		}
		s := xmlText(r.text)
		if r.code {
			s = "<code>" + s + "</code>"
		}
		if r.struck {
			s = "<s>" + s + "</s>"
		}
		if r.italic {
			s = "<i>" + s + "</i>"
		}
		if r.bold {
			s = "<b>" + s + "</b>"
		}
		if link := docLink(r.link); link != "" {
			s = `<a href="` + xmlText(link) + `">` + s + `</a>`
		}
		b.WriteString(s)
	}
	return b.String()
}
