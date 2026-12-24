package main

// Documents for convert_file. Two ways: as they look, where something here can draw them (LibreOffice when it's
// installed; on a Mac Quick Look, which reads Word and PowerPoint files, and textutil for the older kinds), printed
// by the hidden Chrome; or their words, headings, lists, tables and pictures, made into the new file the way
// write_file makes one (office_write.go). When the look doesn't come along the result says so. A PDF's pages are
// put together, taken apart and drawn by the Mac's own PDF kit, or by qpdf and poppler's tools elsewhere.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	quickTime       = time.Minute // one document read by Quick Look or textutil
	pdfPicsMax      = 50          // a PDF's pages made into pictures in one go
	sheetPrints     = 20_000      // rows of a sheet a PDF holds
	sheetPrintWide  = 1_000       // and columns
	sheetPrintCells = 60_000      // and cells: the hidden Chrome takes some 17 KB for each
	sheetPrintWords = 50          // and as much for this many letters in them
	sheetPrintTags  = 5_000       // cells up to which it has the tags a screen reader goes by
)

// document makes a document of another kind.
func (c *converting) document() (string, error) {
	s := &c.src[0]
	named := strings.ToLower(filepath.Ext(s.full)) // (text that's called an .xls goes by .csv here: asText)
	if len(c.src) == 1 && c.ext == firstNonEmpty(sameEnding[named], named) {
		return "", errors.New("nothing about it would change: give another ending")
	}
	if (c.from > 0 || c.till > 0) && s.kind != filePDF {
		c.note("keep_from and keep_to are for sound, video and a PDF's pages, so they did nothing")
	}
	out := c.made(c.ext)
	switch c.ext {
	case ".pdf":
		return c.asPDF(0)
	case ".xlsx", ".csv":
		return out, c.toSheets(out)
	case ".rtf", ".odt", ".doc":
		return c.toOlder(out)
	}
	if c.ext == ".docx" && len(c.src) == 1 && s.older() && canUse("soffice") {
		if p, err := c.byOffice(0, ".docx"); err == nil || c.ctx.Err() != nil {
			c.is = madeKinds[".docx"]
			return p, err
		}
	}
	if c.ext == ".txt" && len(c.src) == 1 && (s.kind == filePDF || s.kind == fileWords && s.ext != ".md" && s.ext != ".markdown") {
		if t, err := c.plainWords(0); err != nil || t != "" {
			return out, c.writeWords(out, t, err)
		}
	}
	var all []string
	for i := range c.src {
		md, err := c.markdown(i)
		if err != nil {
			return "", err
		}
		all = append(all, strings.TrimSpace(strings.ReplaceAll(md, "\x00", "")))
	}
	if strings.Join(all, "") == "" {
		return "", fmt.Errorf("`%s` has no words in it", s.name)
	}
	md := strings.Join(all, mdJoint)
	switch c.ext {
	case ".md":
		md = strings.Join(all, "\n\n")
		if madePicRe.MatchString(md) { // a document's own pictures have no place beside it
			md = madePicRe.ReplaceAllStringFunc(md, func(m string) string {
				if t := madePicRe.FindStringSubmatch(m)[1]; t != "" {
					return "[picture: " + t + "]"
				}
				return "[picture]"
			})
			c.note("The pictures in it didn't come along: .html, .docx and .pdf keep them")
		}
		return out, c.writeWords(out, md+"\n", nil)
	case ".txt":
		return out, c.writeWords(out, plainOf(parseMarkdown(md)), nil)
	}
	m := c.maker(0)
	if c.ext == ".html" {
		page, n, err := m.markdownPage(md)
		if err != nil {
			return "", err
		}
		c.take(m.notes)
		c.is = "a web page" + holdsWords(n)
		return out, os.WriteFile(out, []byte(page), 0o600)
	}
	d, err := m.makeDocument(c.ext, md)
	if err != nil {
		return "", err
	}
	c.is = d.is
	c.take(d.notes)
	return out, os.WriteFile(out, d.data, 0o600)
}

// maker makes documents of the words of the i-th file, or of it and those after it, with the pictures they name.
func (c *converting) maker(i int) *docMaker {
	if c.copies == nil { // filled as their words are read
		c.copies = map[string]string{}
	}
	return &docMaker{ctx: c.ctx, near: c.dir, copies: c.copies, file: i, marked: true}
}

// take keeps a maker's notes, but for how to write it better, which is for a model's own words.
func (c *converting) take(notes []string) {
	for _, n := range notes {
		c.note("%s", n)
	}
}

func (c *converting) writeWords(out, words string, err error) error {
	if err != nil {
		return err
	}
	c.is = map[string]string{".md": "Markdown", ".txt": "text"}[c.ext] + ", " + countOf(strings.Count(strings.TrimRight(words, "\n"), "\n")+1, "line", "lines")
	return os.WriteFile(out, []byte(words), 0o600)
}

// ---------- their words ----------

// olderText is a text file's words when its letters are written as before UTF-8: in UTF-16, as Windows' Notepad did, or
// a byte for each, as many programs still save tables. as says which ("": it's no such file). head is its first bytes.
func olderText(full string, size int64, head []byte) (words, as string) {
	ext := strings.ToLower(filepath.Ext(full))
	if size > docWordsMax || textFormat(ext) == "plain text" && ext != ".txt" {
		return "", ""
	}
	switch {
	case bytes.HasPrefix(head, []byte("\xFE\xFF")), bytes.HasPrefix(head, []byte("\xFF\xFE")):
		as = "UTF-16"
	case !utf8.Valid(trimCutRune(head)) && !bytes.ContainsFunc(head, func(r rune) bool { return r < ' ' && !strings.ContainsRune("\t\n\r\f", r) }):
		if as = "Windows-1252"; mostlyUTF8(head) {
			as = brokenUTF8
		}
	default:
		return "", ""
	}
	words, err := fileText(full)
	if err != nil || strings.ContainsRune(words, 0) {
		return "", ""
	}
	return words, as
}

const brokenUTF8 = "UTF-8 with broken letters in it"

// mostlyUTF8 says whether text that isn't UTF-8 throughout is that with a few bytes broken, and nothing older: more of
// its letters past plain ones read right than don't.
func mostlyUTF8(b []byte) bool {
	n := 0
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if size > 1 {
			n++
		} else if r == utf8.RuneError {
			n--
		}
		b = b[size:]
	}
	return n > 0
}

// fileText is a text file's words, whatever its letters are written in.
func fileText(full string) (string, error) {
	st, err := os.Stat(full)
	if err != nil {
		return "", errors.New(osWords(err))
	}
	if st.Size() > docWordsMax {
		return "", fmt.Errorf("it's %s of text, which is too much to work on here", humanBytes(st.Size()))
	}
	b, err := readFile(full)
	if err != nil {
		return "", errors.New(osWords(err))
	}
	switch {
	case bytes.HasPrefix(b, []byte("\xEF\xBB\xBF")):
		b = b[3:]
	case bytes.HasPrefix(b, []byte("\xFE\xFF")):
		b = utf16Text(b[2:], true)
	case bytes.HasPrefix(b, []byte("\xFF\xFE")):
		b = utf16Text(b[2:], false)
	}
	if !utf8.Valid(b) && mostlyUTF8(b) {
		b = bytes.ToValidUTF8(b, []byte("\uFFFD"))
	} else if !utf8.Valid(b) { // as older Windows programs write it
		b = []byte(latinText(b))
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n"), nil
}

// readWhole reads a document for a conversion: its words as whole Markdown where its reader can, its sheets' cells.
func (c *converting) readWhole(i int) (*docText, *readAs, error) {
	s := &c.src[i]
	ctx, cancel := context.WithTimeout(c.ctx, quickTime)
	defer cancel()
	as := &readAs{dir: c.dir, pics: c.pics} // the pictures of all of its files stand in one folder
	defer func() { c.pics = as.pics }()
	t, err := readDocument(context.WithValue(ctx, readAsKey{}, as), s.full, readHead(s.full, 4096), false)
	var cant docCant
	switch {
	case c.ctx.Err() != nil:
		return nil, nil, c.ctx.Err()
	case errors.As(err, &cant):
		return nil, nil, fmt.Errorf("`%s` is %s. %s", s.name, cant.is, cant.do)
	case errors.Is(err, errDocLocked):
		return nil, nil, fmt.Errorf("`%s` is locked with a password: the person can save a copy without it", s.name)
	case err != nil && ctx.Err() != nil:
		return nil, nil, errTooLong{quickTime}
	case err != nil:
		return nil, nil, fmt.Errorf("`%s` can't be read: it's %s", s.name, err)
	case t.cut:
		return nil, nil, fmt.Errorf("`%s` holds more than can be worked on here", s.name)
	}
	c.take(as.leftOut())
	return t, as, nil
}

var plainMarksRe = regexp.MustCompile(`(?m)^#{1,6} \S|^\s*\|?\s*:?-{3,}:?\s*\|.*-|\*\*\S[^*\n]*\*\*|\]\(https?://|^` + "```")

// markdown is the i-th file's words as Markdown.
func (c *converting) markdown(i int) (string, error) {
	s := &c.src[i]
	switch s.kind {
	case filePDF:
		pages, err := c.pdfWordsOf(i)
		if err != nil {
			return "", err
		}
		c.note("It holds the PDF's words, not how its pages look")
		for k, p := range pages {
			lines := onePerParagraph(strings.Split(p, "\n"))
			for n, l := range lines {
				if m := pdfPointRe.FindStringSubmatch(l); m != nil {
					lines[n] = "- " + escapedWords(m[1])
				} else if t := strings.TrimSpace(l); !strings.HasPrefix(t, "| ") {
					lines[n] = escapedWords(t)
					if !mdNumRe.MatchString(t) { // a numbered line is a list's
						lines[n] = startEscaped(lines[n])
					}
				}
			}
			pages[k] = tablesMarked(lines)
		}
		return strings.Join(pages, "\n\n"), nil
	case fileSheet:
		sheets, err := c.sheets(i)
		if err != nil {
			return "", err
		}
		return sheetsMarkdown(sheets, len(sheets) > 1 || len(c.src) > 1), nil
	case filePage:
		page, err := fileText(s.full)
		if err != nil {
			return "", err
		}
		md, all := pageMarkdown(page)
		if !all {
			return "", fmt.Errorf("`%s` holds more than can be worked on here", s.name)
		}
		if strings.TrimSpace(md) == "" {
			return "", fmt.Errorf("`%s` has no words in it: a page that writes itself with a script shows them only in a browser, and .pdf prints it as it looks", s.name)
		}
		c.picturesBeside(i, md)
		return md, nil
	}
	switch s.ext {
	case ".md", ".markdown", ".txt", ".text", ".log", "":
		t, err := fileText(s.full)
		if err != nil {
			return "", err
		}
		if s.ext == ".md" || s.ext == ".markdown" {
			c.picturesBeside(i, t)
			return t, nil
		}
		if own := strings.ToLower(filepath.Ext(s.full)); !textEnding[own] && textFormat(own) != "plain text" { // a script, a table's JSON: as it stands
			fence := tickFence(t)
			return fence + "\n" + strings.TrimRight(t, "\n") + "\n" + fence + "\n", nil
		}
		if plainMarksRe.MatchString(t) { // written as Markdown, whatever its name says
			return t, nil
		}
		var b strings.Builder // as it stands, line by line
		for _, l := range strings.Split(strings.TrimRight(t, "\n"), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				l = startEscaped(escapedWords(l)) + `\`
			}
			b.WriteString(l + "\n")
		}
		return strings.ReplaceAll(b.String()+"\n", "\\\n\n", "\n\n"), nil
	}
	if s.older() && canUse("textutil") {
		if md, err := c.olderMarkdown(i); err == nil && strings.TrimSpace(md) != "" {
			c.note("It keeps the words, lists, tables and what's bold, not the fonts, or pictures if there were any")
			return md, nil
		} else if c.ctx.Err() != nil {
			return "", c.ctx.Err()
		}
	}
	t, _, err := c.readWhole(i)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(t.what, "a Word file") {
		return wordMarkdown(t), nil
	}
	if slices.ContainsFunc(t.lines, func(l string) bool { return strings.Contains(l, "[picture") }) {
		c.note("The pictures in it didn't come along")
	}
	return linesMarkdown(t), nil
}

var pdfPointRe = regexp.MustCompile(`^\s*[•●▪◦‣∙·■□]\s+(.+)$`)

// onePerParagraph joins a PDF's lines, which end where the paper does, into paragraphs: a line that goes nearly to
// the edge, and doesn't end a sentence, goes on in the next.
func onePerParagraph(lines []string) []string {
	var long []int
	for _, l := range lines {
		if n := utf8.RuneCountInString(strings.TrimSpace(l)); n > 0 && !strings.HasPrefix(l, "| ") {
			long = append(long, n)
		}
	}
	slices.Sort(long)
	if len(long) < 3 {
		return lines
	}
	edge := long[len(long)*9/10]
	if edge < 45 { // narrow: a slide, a list
		return lines
	}
	var out []string
	going := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		first, _ := utf8.DecodeRuneInString(t)
		begins := t == "" || strings.HasPrefix(t, "| ") || pdfPointRe.MatchString(l) || mdNumRe.MatchString(t)
		if k := len(out) - 1; going && !begins && k >= 0 {
			if h := strings.TrimSuffix(out[k], "-"); h != out[k] && unicode.IsLower(first) { // a word cut at the edge
				out[k] = h + t
			} else {
				out[k] += " " + t
			}
		} else {
			out = append(out, l)
		}
		n := utf8.RuneCountInString(t)
		going = n*10 >= edge*7 && !strings.HasPrefix(t, "| ") && !strings.ContainsAny(t[max(len(t)-1, 0):], ".!?:")
		if going && i+1 < len(lines) { // a table's row, a title: what follows begins anew
			next, _ := utf8.DecodeRuneInString(strings.TrimSpace(lines[i+1]))
			last := t[len(t)-1]
			going = unicode.IsLower(next) || n*10 >= edge*8 && (last < '0' || last > '9')
		}
	}
	return out
}

var madePicRe = regexp.MustCompile(`!\[([^\]]*)\]\(picture\d+(?:\.\w+)?\)`)

// wordMarkdown is a Word file's words, and under them what stood beside them.
func wordMarkdown(t *docText) string {
	lines := t.lines
	for _, m := range t.marks {
		if m.line < len(lines) {
			lines[m.line] = "\n## " + upperFirst(m.name) + "\n"
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// linesMarkdown makes a reader's lines Markdown: a blank line between paragraphs, and a line under a table's first
// row.
func linesMarkdown(t *docText) string {
	heads := map[int]string{}
	for _, m := range t.marks {
		heads[m.line] = m.name
	}
	var out []string
	book := strings.HasPrefix(t.what, "a book") // whose parts are its files: a chapter may go on in the next
	for i, l := range t.lines {
		if name, ok := heads[i]; ok { // a slide, or notes at the end
			next := ""
			if i+1 < len(t.lines) {
				next = t.lines[i+1]
			}
			if book || strings.HasPrefix(next, "# ") { // or it has a title of its own
				out = append(out, "")
				continue
			}
			l = "# " + upperFirst(name)
		}
		out = append(out, l)
	}
	return tablesMarked(out)
}

// tablesMarked is lines as Markdown: paragraphs apart, a list's points together, a table's rows under its first.
func tablesMarked(lines []string) string {
	var b strings.Builder
	was := byte(0)
	for i, l := range lines {
		t, kind := strings.TrimSpace(l), byte('p')
		switch {
		case t == "":
			was = 0
			b.WriteString("\n")
			continue
		case strings.HasPrefix(t, "| ") && strings.HasSuffix(t, "|"):
			kind = 't'
		case mdItemRe.MatchString(l):
			kind = 'i'
		}
		if was != 0 && (kind == 'p' || kind != was) {
			b.WriteString("\n")
		}
		if kind == 't' && was != 't' { // its first row is as wide as its widest: Markdown leaves out what stands past it
			n := len(tableCells(t))
			wide := n
			for _, r := range lines[i:] {
				if r = strings.TrimSpace(r); !strings.HasPrefix(r, "| ") || !strings.HasSuffix(r, "|") {
					break
				}
				wide = max(wide, len(tableCells(r)))
			}
			b.WriteString(l + strings.Repeat("  |", wide-n) + "\n|" + strings.Repeat(" --- |", wide) + "\n")
			was = kind
			continue
		}
		b.WriteString(l + "\n")
		was = kind
	}
	return strings.TrimSpace(b.String())
}

// plainWords is a document's words as plain text, a line each ("": as Markdown's would be).
func (c *converting) plainWords(i int) (string, error) {
	s := &c.src[i]
	if s.kind == filePDF {
		pages, err := c.pdfWordsOf(i)
		return strings.Join(pages, "\n\n") + "\n", err
	}
	if s.ext == ".txt" || s.ext == ".text" || s.ext == ".log" || s.ext == "" {
		return fileText(s.full)
	}
	if s.ext == ".docx" || s.ext == ".docm" { // with what its looks say, through Markdown
		return "", nil
	}
	t, _, err := c.readWhole(i)
	if err != nil {
		return "", err
	}
	return plainLines(t.lines), nil
}

var linkedRe = regexp.MustCompile(`\[([^\[\]]*)\]\(((?:https?|mailto):[^\s()]+)\)`)

func plainLines(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "| ") && strings.HasSuffix(t, "|") {
			l = strings.Join(tableCells(t), "\t")
		} else if m := mdHeadRe2.FindStringSubmatch(l); m != nil {
			l = m[2]
		}
		b.WriteString(linkedRe.ReplaceAllString(l, "$1 ($2)") + "\n")
	}
	return b.String()
}

// plainOf is a document's pieces as plain text.
func plainOf(pieces []mdPiece) string {
	var b strings.Builder
	words := func(runs []mdRun) string {
		var w strings.Builder
		for i, r := range runs {
			switch {
			case r.brk:
				w.WriteByte('\n')
			case r.pic != "":
				if r.text != "" {
					w.WriteString("[picture: " + r.text + "]")
				}
			default:
				w.WriteString(r.text)
				if link := docLink(r.link); link != "" && (i+1 == len(runs) || runs[i+1].link != r.link) && !strings.Contains(r.text, "://") && strings.TrimPrefix(link, "mailto:") != r.text {
					w.WriteString(" (" + strings.TrimPrefix(link, "mailto:") + ")")
				}
			}
		}
		return w.String()
	}
	was := mdKind(255)
	for _, p := range pieces {
		if b.Len() > 0 && !(p.kind == mdItem && was == mdItem) {
			b.WriteByte('\n')
		}
		pad := strings.Repeat("  ", p.quote)
		switch p.kind {
		case mdItem:
			mark := "- "
			if p.order > 0 {
				mark = strconv.Itoa(p.order) + ". "
			}
			if p.task != 0 {
				mark += "[" + string(p.task) + "] "
			}
			pad += strings.Repeat("  ", p.level)
			b.WriteString(pad + mark + strings.ReplaceAll(words(p.runs), "\n", "\n"+pad+"  ") + "\n")
		case mdCode:
			b.WriteString(strings.Join(p.code, "\n") + "\n")
		case mdTable:
			for _, r := range p.rows {
				var cells []string
				for _, cell := range r {
					cells = append(cells, strings.ReplaceAll(words(cell), "\n", " "))
				}
				b.WriteString(strings.Join(cells, "\t") + "\n")
			}
		case mdRule, mdPageBreak:
			b.WriteString(strings.Repeat("-", 40) + "\n")
		default:
			b.WriteString(pad + strings.ReplaceAll(words(p.runs), "\n", "\n"+pad) + "\n")
		}
		was = p.kind
	}
	return b.String()
}

// picturesBeside copies the pictures a page or Markdown file names beside the new one: those in its own folder,
// when that may be read.
func (c *converting) picturesBeside(i int, md string) {
	folder := c.besides(i)
	lost := false
	if c.copies == nil {
		c.copies = map[string]string{}
	}
	for _, r := range picturesOf(parseMarkdown(md)) {
		key, to := picKey(i, r.pic), strings.TrimPrefix(strings.TrimSpace(r.pic), "file://")
		low := strings.ToLower(to)
		if strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:") || strings.HasPrefix(low, "//") {
			continue
		}
		if _, seen := c.copies[key]; seen || len(c.copies) > 2*docPicsMax { // more than a document takes
			continue
		}
		if u, err := url.PathUnescape(to); err == nil {
			to = u
		}
		c.copies[key] = "" // it isn't taken for a picture of that name another file has
		rel, err := cleanToolPath(folder, to)
		if folder == "" || err != nil || rel == "" {
			lost = true
			continue
		}
		full, err := insideFolder(folder, rel)
		if err != nil || convertKinds[strings.ToLower(filepath.Ext(rel))] != filePicture {
			lost = true
			continue
		}
		dst := c.made(strings.ToLower(filepath.Ext(rel)))
		if ownCopy(c.ctx, full, dst) != nil {
			lost = true
			continue
		}
		c.copies[key] = dst
	}
	if lost && folder == "" {
		c.note("Pictures it names in its folder aren't in it: Chimera may only read the file itself")
	}
}

// besides is the folder a file's pictures may be read from: the chat's own, or one the person lets it look in.
func (c *converting) besides(i int) string {
	s := &c.src[i]
	dir := filepath.Dir(s.full)
	if c.ts == nil {
		return ""
	}
	if in, _ := realPath(c.ts.folder); c.ts.folder != "" && inDir(in, dir) {
		return dir
	}
	o := oneAsk{ts: c.ts}
	if o.allowed(Grant{Kind: "read", What: dir}) {
		return dir
	}
	return ""
}

// pageAt is a page's path and the folder it's opened from ("" when its pictures may not be read): for one in the chat's
// folder that's the whole of it, since a page in book/ may well name ../pictures/.
func (c *converting) pageAt(i int) (file, folder string) {
	full := c.src[i].full
	if folder = c.besides(i); folder == "" {
		return "", ""
	}
	if root, err := realPath(c.ts.folder); c.ts.folder != "" && err == nil && inDir(root, full) {
		if rel, err := filepath.Rel(root, full); err == nil {
			return filepath.ToSlash(rel), root
		}
	}
	return filepath.Base(full), folder
}

// ---------- sheets ----------

// sheets are the i-th file's sheets.
func (c *converting) sheets(i int) ([]madeSheet, error) {
	s := &c.src[i]
	name := strings.TrimSuffix(filepath.Base(s.full), filepath.Ext(s.full))
	if s.ext == ".csv" || s.ext == ".tsv" {
		t, err := fileText(s.full)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(t) == "" {
			return nil, fmt.Errorf("`%s` has no rows in it", s.name)
		}
		if strings.Count(t, string(csvComma(t)))+strings.Count(t, "\n") > 2*sheetCellsMax {
			return nil, fmt.Errorf("`%s` holds more than can be worked on here", s.name)
		}
		rows := csvCells(strings.TrimRight(t, "\n"), fileCell)
		if c.plainCells(rows) && c.ext == ".xlsx" {
			c.note("Cells that start with = stayed words, as they were in the file")
		}
		one := []madeSheet{{name: name, rows: rows, head: headed(rows)}}
		commaNumbers(one)
		return one, nil
	}
	if s.kind != fileSheet {
		md, err := c.markdown(i)
		if err != nil {
			return nil, err
		}
		sheets, _ := sheetsIn(md)
		sheets = slices.DeleteFunc(sheets, func(s madeSheet) bool { return !wide(s.rows) })
		if len(sheets) == 0 {
			return nil, fmt.Errorf("`%s` has no table in it", s.name)
		}
		for _, s := range sheets {
			c.plainCells(s.rows)
		}
		return sheets, nil
	}
	_, as, err := c.readWhole(i)
	if err != nil {
		return nil, err
	}
	var out []madeSheet
	n := 0
	for _, sh := range as.sheets {
		if len(sh.rows) == 0 {
			continue
		}
		m := madeSheet{name: sh.name}
		for _, r := range sh.rows {
			if gap := min(r.n, sheetRowsMax) - 1 - len(m.rows); gap > 0 {
				if n += gap; n > 2*sheetCellsMax {
					return nil, fmt.Errorf("`%s` holds more than can be worked on here", s.name)
				}
				m.rows = append(m.rows, make([][]madeCell, gap)...)
			}
			var row []madeCell
			for _, cell := range r.cells {
				if n += cell.col - len(row) + 1; n > 2*sheetCellsMax {
					return nil, fmt.Errorf("`%s` holds more than can be worked on here", s.name)
				}
				for len(row) < cell.col {
					row = append(row, madeCell{})
				}
				if shown, ok := strings.CutPrefix(cell.text, filledMark); ok {
					row = append(row, filledCell(shown))
				} else {
					row = append(row, fileCell(cell.text, false))
				}
			}
			m.rows = append(m.rows, row)
		}
		c.plainCells(m.rows)
		m.head = headed(m.rows)
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("`%s` has nothing in its cells", s.name)
	}
	if as.exact && c.ext == ".xlsx" {
		c.note("Its formulas came as what they give, not as formulas")
	}
	return out, nil
}

// plainCells makes what reads as a formula words again: a file's own cells aren't a model's, and a formula in one
// from anywhere may reach out to the web when the new file is opened.
func (c *converting) plainCells(rows [][]madeCell) (some bool) {
	for _, r := range rows {
		for i := range r {
			if r[i].kind == 'f' {
				r[i] = madeCell{text: "=" + strings.TrimPrefix(r[i].text, "="), kind: 't'}
				some = true
			}
		}
	}
	return some
}

func (c *converting) toSheets(out string) error {
	var all []madeSheet
	for i := range c.src {
		sheets, err := c.sheets(i)
		if err != nil {
			return err
		}
		if len(c.src) > 1 && len(sheets) == 1 {
			sheets[0].name = strings.TrimSuffix(filepath.Base(c.src[i].full), filepath.Ext(c.src[i].full))
		}
		all = append(all, sheets...)
	}
	if c.ext == ".xlsx" {
		m := &docMaker{ctx: c.ctx}
		d, err := m.workbook(all)
		if err != nil {
			return err
		}
		c.is = d.is
		c.take(m.notes)
		return os.WriteFile(out, d.data, 0o600)
	}
	s := all[0]
	if len(all) > 1 {
		var others []string
		for _, o := range all[1:] {
			others = append(others, o.name)
		}
		c.note("A .csv holds one sheet, and this is “%s”. The file has %d more: %s", s.name, len(others), shortLine(strings.Join(others, ", "), 200))
	}
	var b strings.Builder
	for _, r := range s.rows {
		for k, cell := range r {
			if k > 0 {
				b.WriteByte(',')
			}
			if t := cell.text; strings.ContainsAny(t, ",\"\n\r") || t != strings.TrimSpace(t) {
				b.WriteString(`"` + strings.ReplaceAll(t, `"`, `""`) + `"`)
			} else {
				b.WriteString(t)
			}
		}
		b.WriteByte('\n')
	}
	c.is = "a CSV file, " + countOf(len(s.rows), "row", "rows")
	return os.WriteFile(out, []byte(b.String()), 0o600)
}

func sheetsMarkdown(sheets []madeSheet, named bool) string {
	var b strings.Builder
	for i, s := range sheets {
		if named {
			fmt.Fprintf(&b, "# %s\n\n", escapedWords(firstNonEmpty(s.name, fmt.Sprintf("Sheet %d", i+1))))
		}
		wide := 0
		for _, r := range s.rows {
			wide = max(wide, len(r))
		}
		first := true
		for _, r := range s.rows {
			if len(r) == 0 {
				continue
			}
			b.WriteString("|")
			full := wide
			if wide > mdPad && !first { // one cell far to the right doesn't fill up every row
				full = len(r)
			}
			for k := range full {
				t := ""
				if k < len(r) {
					t = strings.ReplaceAll(escapedWords(strings.Join(strings.Fields(r[k].text), " ")), "|", `\|`)
				}
				b.WriteString(" " + t + " |")
			}
			b.WriteString("\n")
			if first {
				b.WriteString("|")
				for k := range wide {
					b.WriteString(map[bool]string{true: " ---: |", false: " --- |"}[numbers(s.rows, k)])
				}
				b.WriteString("\n")
				first = false
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// numbers says whether a sheet's column holds numbers under its heading.
func numbers(rows [][]madeCell, col int) bool {
	n := 0
	for i, r := range rows {
		if i == 0 || col >= len(r) || r[col].kind == 0 {
			continue
		}
		if r[col].kind != 'n' {
			return false
		}
		n++
	}
	return n > 0
}

// ---------- the older kinds ----------

// older says whether a file is of the older kinds, which the Mac's textutil reads.
func (s *srcFile) older() bool { return s.ext == ".doc" || s.ext == ".rtf" || s.ext == ".odt" }

var (
	olderSizeRe = regexp.MustCompile(`(?m)^\s*p\.(p\d+) \{[^}]*font: ([\d.]+)px`)
	olderParaRe = regexp.MustCompile(`(?s)<p class="(p\d+)">(.*?)</p>`)
	olderListRe = regexp.MustCompile(`(?m)^(?:\\?([•●◦▪▫■□‣])|(\d{1,4})\\?([.)]))\s+`)
)

// olderMarkdown is such a file's words with their lists, tables and what's bold, by way of the page textutil makes
// of it. A paragraph in bigger letters than most is a heading.
func (c *converting) olderMarkdown(i int) (string, error) {
	if c.src[i].ext == ".odt" { // the Mac's converter leaves out notes, which Chimera's own reader has
		if t, _, err := c.readWhole(i); err == nil && slices.ContainsFunc(t.lines, func(l string) bool { return strings.Contains(l, "[note: ") }) {
			return "", nil
		}
	}
	in, err := c.in(i)
	if err != nil {
		return "", err
	}
	out := c.made(".html")
	if err := c.textutil(in, out); err != nil {
		return "", err
	}
	page, err := fileText(out)
	if err != nil {
		return "", err
	}
	if unevenRows(page) {
		if s := &c.src[i]; s.ext == ".odt" { // Chimera's own reader knows which are merged
			return "", nil
		}
		c.note("Some rows of a table in it have fewer cells than others, merged ones it seems: what stands after those may be in another column")
	}
	size := map[string]float64{}
	for _, m := range olderSizeRe.FindAllStringSubmatch(page, -1) {
		size[m[1]], _ = strconv.ParseFloat(m[2], 64)
	}
	words := map[float64]int{} // how much is written in each size
	for _, m := range olderParaRe.FindAllStringSubmatch(page, -1) {
		words[size[m[1]]] += len(webTagRe.ReplaceAllString(m[2], ""))
	}
	body, most := 0.0, 0
	var bigger []float64
	for s, n := range words {
		if n > most || n == most && s < body {
			body, most = s, n
		}
	}
	for s := range words {
		if s >= body*1.15 {
			bigger = append(bigger, s)
		}
	}
	slices.Sort(bigger)
	slices.Reverse(bigger)
	page = olderParaRe.ReplaceAllStringFunc(page, func(p string) string {
		m := olderParaRe.FindStringSubmatch(p)
		text := strings.TrimSpace(webTagRe.ReplaceAllString(m[2], ""))
		if k := slices.Index(bigger, size[m[1]]); k >= 0 && text != "" && len(text) < 200 {
			tag := fmt.Sprintf("h%d", min(k+1, 6))
			return "<" + tag + ">" + strings.NewReplacer("<b>", "", "</b>", "").Replace(m[2]) + "</" + tag + ">"
		}
		return p
	})
	// Lists come as paragraphs that begin with their mark.
	return olderListRe.ReplaceAllStringFunc(htmlMarkdown(page), func(l string) string {
		m := olderListRe.FindStringSubmatch(l)
		if m[2] != "" {
			return m[2] + m[3] + " "
		}
		return map[string]string{"◦": "    ", "▪": "        ", "▫": "        "}[m[1]] + "- "
	}), nil
}

// unevenRows says whether rows of a table have fewer cells than others: the Mac's converter says nothing of merged ones.
func unevenRows(page string) bool {
	for _, t := range strings.Split(page, "<table")[1:] {
		t, _, _ = strings.Cut(t, "</table>")
		most, least := 0, math.MaxInt
		for _, r := range strings.Split(t, "<tr")[1:] {
			n := strings.Count(r, "<td")
			most, least = max(most, n), min(least, n)
		}
		if least < most {
			return true
		}
	}
	return false
}

// toOlder writes .rtf, .odt and .doc, which Chimera makes none of itself.
func (c *converting) toOlder(out string) (string, error) {
	if len(c.src) > 1 {
		return "", fmt.Errorf("several files go into one .docx, not one %s", c.ext)
	}
	s := &c.src[0]
	office := s.kind == fileWords && s.ext != ".md" && s.ext != ".markdown" && s.ext != ".epub"
	if canUse("soffice") && (office || s.kind == filePage) {
		if p, err := c.byOffice(0, c.ext); err == nil || c.ctx.Err() != nil {
			c.is = olderKinds[c.ext]
			return p, err
		}
	}
	c.is = olderKinds[c.ext]
	if canUse("textutil") {
		from := ""
		switch {
		case s.ext == ".docx" || s.ext == ".docm": // as Quick Look draws it: textutil doesn't know a Word file's styles
			if p, err := c.quickLook(0); err == nil {
				from = p
			} else if c.ctx.Err() != nil {
				return "", err
			}
		case s.older():
			p, err := c.in(0)
			if err != nil {
				return "", err
			}
			from = p
		}
		if from == "" {
			md, err := c.markdown(0)
			if err != nil {
				return "", err
			}
			page, _, err := c.maker(0).markdownPage(md)
			if err != nil {
				return "", err
			}
			from = c.made(".html")
			if err := os.WriteFile(from, []byte(page), 0o600); err != nil {
				return "", err
			}
		}
		if s.ext != ".rtf" && s.ext != ".txt" {
			c.note("Pictures don't come along into this kind of file here: .docx and .pdf keep them")
		}
		return out, c.textutil(from, out)
	}
	md, err := c.markdown(0) // LibreOffice reads the Word file Chimera makes
	if err != nil {
		return "", err
	}
	d, err := c.maker(0).makeDocument(".docx", md)
	if err != nil {
		return "", err
	}
	p := c.made(".docx")
	if err := os.WriteFile(p, d.data, 0o600); err != nil {
		return "", err
	}
	return c.officeOf(p, c.ext)
}

var olderKinds = map[string]string{".rtf": "an RTF document", ".odt": "an OpenDocument text", ".doc": "an older Word document"}

// textutil has the Mac's own converter write a document. It writes on its output: its files it makes elsewhere.
func (c *converting) textutil(from, out string) error {
	if err := fitForPrograms(c.ctx, from); err != nil {
		return err
	}
	b, err := c.program(quickTime, nil, "textutil", "-noload", "-convert", strings.TrimPrefix(filepath.Ext(out), "."), "-stdout", from)
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return &programErr{name: "textutil", err: errors.New("it wrote nothing")}
	}
	return os.WriteFile(out, b, 0o600)
}

// byOffice has LibreOffice make another kind of the i-th file.
func (c *converting) byOffice(i int, ext string) (string, error) {
	in, err := c.in(i)
	if err != nil {
		return "", err
	}
	return c.officeOf(in, ext)
}

func (c *converting) officeOf(in, ext string) (string, error) {
	if err := fitForPrograms(c.ctx, in); err != nil {
		return "", err
	}
	dir := filepath.Join(c.dir, "office")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if _, err := c.program(convertTime, nil, "soffice", "-env:UserInstallation="+fileURL(filepath.Join(c.dir, "office-home")), "--headless", "--norestore", "--nolockcheck", "--convert-to", ext[1:], "--outdir", dir, in); err != nil {
		return "", err
	}
	out := filepath.Join(dir, strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))+ext)
	if !fileExists(out) {
		return "", &programErr{name: "soffice", err: errors.New("it made nothing")}
	}
	return out, nil
}

// ---------- as a PDF ----------

var officeKinds = []string{fileWords, fileSheet, fileSlides}

// asPDF makes a PDF of the i-th file.
func (c *converting) asPDF(i int) (string, error) {
	s := &c.src[i]
	out := c.made(".pdf")
	switch s.kind {
	case filePDF:
		return c.in(i)
	case filePicture:
		c.is = "a PDF of 1 page"
		return out, c.pagesOf(out, i, 1)
	}
	text := s.ext == ".md" || s.ext == ".markdown" || s.ext == ".txt" || s.ext == ".text" || s.ext == ".log" || s.ext == "" || s.ext == ".csv" || s.ext == ".tsv"
	if canUse("soffice") && slices.Contains(officeKinds, s.kind) && !text && s.ext != ".epub" {
		if p, err := c.byOffice(i, ".pdf"); err == nil {
			if n := pdfPagesIn(p); n > 0 {
				c.is = "a PDF of " + countOf(n, "page", "pages")
				return p, nil
			}
		} else if c.ctx.Err() != nil {
			return "", err
		}
	}
	m := c.maker(i)
	keep := func(d *madeDoc, err error) (string, error) {
		if err != nil {
			return "", errors.New(strings.ReplaceAll(strings.ReplaceAll(err.Error(), ". Write it as .docx or .html instead", ""), "Write it", "Make it"))
		}
		c.take(m.notes)
		c.is = d.is
		return out, os.WriteFile(out, d.data, 0o600)
	}
	switch {
	case s.kind == filePage:
		if file, folder := c.pageAt(i); folder != "" {
			return keep(m.printPage("", file, folder))
		}
		page, err := fileText(s.full)
		if err != nil {
			return "", err
		}
		d, err := m.printPage(page, "", "")
		if len(m.notes) > 0 { // what it names beside it can't be told apart from what isn't there
			m.notes = []string{"What it loads from its folder isn't in it: Chimera may only read the file itself"}
		}
		return keep(d, err)
	case s.kind == fileSheet:
		sheets, err := c.sheets(i)
		if err != nil {
			return "", err
		}
		page, err := sheetPage(sheets)
		if err != nil {
			return "", err
		}
		m.untagged = strings.Count(page, "<td") > sheetPrintTags
		d, err := m.printPage(page, "", "")
		if err == nil {
			if w := pageWide(d.data); w > 12 { // no paper anybody has
				m.note(fmt.Sprintf("Its pages are %.0f inches wide, so that every column is in them", w))
			}
		}
		return keep(d, err)
	case s.ext == ".txt" || s.ext == ".text" || s.ext == ".log" || s.ext == "":
		t, err := fileText(s.full)
		if err != nil {
			return "", err
		}
		if s.ext == ".log" || !plainMarksRe.MatchString(t) {
			return keep(m.printPage(textPage(t, s.ext == ".log"), "", ""))
		}
	case canUse("qlmanage", "textutil") && (s.kind == fileSlides && s.ext != ".odp" || s.ext == ".docx" || s.ext == ".docm" || s.older()):
		p, err := c.quickLook(i)
		if err == nil {
			d, perr := m.printPage("", filepath.Base(p), filepath.Dir(p))
			if perr == nil {
				return keep(d, nil)
			}
			err = perr
		}
		if c.ctx.Err() != nil {
			return "", c.ctx.Err()
		}
		if errors.As(err, new(tooHeavy)) { // its words alone would be too
			return "", err
		}
	}
	md, err := c.markdown(i)
	if err != nil {
		return "", err
	}
	if !text {
		if s.ext == ".epub" {
			c.note("It holds the book's words and tables, not how its pages looked")
		} else {
			c.note("It holds the words and tables, not how it looked: LibreOffice would keep that, and isn't on this computer")
		}
	}
	page, _, err := m.markdownPage(md)
	if err != nil {
		return "", err
	}
	return keep(m.printPage(page+tableFit(), "", ""))
}

var pdfBoxRe = regexp.MustCompile(`/MediaBox\s*\[\s*0\s+0\s+([\d.]+)`)

// pageWide is how wide a PDF printed here has its pages, in inches.
func pageWide(pdf []byte) float64 {
	if m := pdfBoxRe.FindSubmatch(pdf); m != nil {
		w, _ := strconv.ParseFloat(string(m[1]), 64)
		return w / 72
	}
	return 0
}

// pdfPagesIn counts a PDF's pages the quick way (0 when they can't be counted so).
func pdfPagesIn(full string) int {
	if st, err := os.Stat(full); err != nil || st.Size() > 256<<20 {
		return 0
	}
	b, err := readFile(full)
	if err != nil {
		return 0
	}
	return len(pdfPageRe.FindAll(b, -1))
}

var (
	wordBreakRe  = regexp.MustCompile(`<w:br\b[^>]*w:type="page"[^>]*/>|<w:lastRenderedPageBreak/>`)
	wordBeforeRe = regexp.MustCompile(`(?s)<w:pPr>(?:[^<]|<[^/]|</w:[^p]|</w:p[^P])*?<w:pageBreakBefore(?: w:val="(?:1|true|on)")?/>.*?</w:pPr>`)
)

const paperEnd = "\ue0f7" // stands where a page ends while Quick Look, which leaves that out, draws the rest

// pagesMarked is a copy of a Word file with its page breaks as marks. extra: there's something at the top or the
// foot of its pages, which Quick Look leaves out too.
func (c *converting) pagesMarked(in string) (out string, extra bool, err error) {
	z, err := openDocZip(in)
	if err != nil {
		return in, false, err
	}
	defer z.close()
	rels := z.rels("")
	main := relOf(rels, "officeDocument")
	for _, r := range z.rels(main) {
		if r.Kind == "header" || r.Kind == "footer" {
			b, _ := z.part(r.To)
			extra = extra || bytes.Contains(b, []byte("<w:t>")) || bytes.Contains(b, []byte("<w:t ")) || bytes.Contains(b, []byte("PAGE"))
		}
	}
	doc, err := z.part(main)
	if err != nil || len(doc) == 0 {
		return in, extra, err
	}
	marked := wordBreakRe.ReplaceAllFunc(doc, func(b []byte) []byte {
		if bytes.HasPrefix(b, []byte("<w:last")) { // only where Word's last page ended by itself
			return nil
		}
		return []byte("<w:t>" + paperEnd + "</w:t>")
	})
	marked = wordBeforeRe.ReplaceAllFunc(marked, func(b []byte) []byte {
		return append(slices.Clone(b), "<w:r><w:t>"+paperEnd+"</w:t></w:r>"...)
	})
	if !bytes.Contains(marked, []byte(paperEnd)) {
		return in, extra, nil
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range z.r.File {
		if partKey(f.Name) != partKey(main) {
			if w.Copy(f) != nil {
				return in, extra, nil
			}
			continue
		}
		if to, err := w.Create(f.Name); err == nil {
			_, _ = to.Write(marked)
		}
	}
	out = c.made(".docx")
	if w.Close() != nil || os.WriteFile(out, b.Bytes(), 0o600) != nil {
		return in, extra, nil
	}
	return out, extra, nil
}

// quickLook has a Mac's Quick Look draw a Word or PowerPoint file as a page, and readies that for paper.
func (c *converting) quickLook(i int) (string, error) {
	s := &c.src[i]
	in, err := c.in(i)
	if err != nil {
		return "", err
	}
	if s.ext == ".rtf" || s.ext == ".odt" { // Quick Look shows those as plain words
		page := c.made(".html")
		if err := c.textutil(in, page); err != nil {
			return "", err
		}
		b, err := os.ReadFile(page)
		if err != nil {
			return "", err
		}
		return page, os.WriteFile(page, append(b, []byte("<style>"+paperLook(map[bool]string{true: "Letter", false: "A4"}[letterPaper()])+"</style>")...), 0o600)
	}
	if s.ext == ".docx" || s.ext == ".docm" {
		marked, extra, err := c.pagesMarked(in)
		if err != nil { // its words can't be read either, and say why
			return "", err
		}
		in = marked
		if extra && c.ext == ".pdf" {
			c.note("What stands at the top and the foot of its pages (a page number, say) isn't in it")
		}
	}
	dir := filepath.Join(c.dir, fmt.Sprintf("look%d", i))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := fitForPrograms(c.ctx, in); err != nil {
		return "", err
	}
	if _, err := c.program(quickTime, nil, "qlmanage", "-p", "-o", dir, in); err != nil {
		return "", err
	}
	page := filepath.Join(dir, filepath.Base(in)+".qlpreview", "Preview.html")
	b, err := os.ReadFile(page)
	if err != nil || strings.TrimSpace(htmlMarkdown(string(b))) == "" {
		return "", &programErr{name: "qlmanage", err: errors.New("it drew nothing")}
	}
	wide := 612
	if m := regexp.MustCompile(`name="viewport" content="width=(\d+)`).FindSubmatch(b[:min(len(b), 4096)]); m != nil {
		wide, _ = strconv.Atoi(string(m[1]))
	}
	look := ""
	if s.kind == fileSlides {
		w, h := 960.0, 540.0
		if m := regexp.MustCompile(`div\.loading-slide \{ width: ([\d.]+); height: ([\d.]+)`).FindSubmatch(b); m != nil {
			w, _ = strconv.ParseFloat(string(m[1]), 64)
			h, _ = strconv.ParseFloat(string(m[2]), 64)
		}
		if w < 50 || h < 50 || w > 10_000 || h > 10_000 {
			w, h = 960, 540
		}
		look = fmt.Sprintf(`@page { size: %gpx %gpx; margin: 0; } html, body { margin: 0; background: #fff; } div.slide { margin: 0 !important; break-after: page; break-inside: avoid; box-shadow: none !important; -webkit-box-shadow: none !important; } div.slide:last-of-type { break-after: auto; } div.loading-slide { display: none; }`, w, h)
	} else {
		size := "Letter"
		if wide > 585 && wide < 605 {
			size = "A4"
		} else if wide > 700 {
			size = "Letter landscape"
			if wide > 830 && wide < 850 {
				size = "A4 landscape"
			}
		}
		look = paperLook(size)
	}
	b = bytes.ReplaceAll(b, []byte(paperEnd), []byte(`<i style="display:block;height:0;break-before:page"></i>`))
	b = append(b, []byte("<style>"+look+"</style>")...)
	return page, os.WriteFile(page, b, 0o600)
}

// paperLook is the style that puts a page drawn in points on paper.
func paperLook(size string) string {
	return "@page { size: " + size + "; margin: 0.9in 1in; } html, body { margin: 0; background: #fff; } html { zoom: 1.3333; } body > div { padding: 0 !important; width: auto !important; min-height: 0 !important; overflow: visible !important; } img { max-width: 100%; } tr { break-inside: avoid; }"
}

// textPage is plain text as a page, its lines as they are.
func textPage(t string, log bool) string {
	face := `11pt/1.45 Arial, Helvetica, "Liberation Sans", sans-serif`
	if log || regexp.MustCompile(`(?m)\S {3,}\S.*\n.*\S {3,}\S`).MatchString(t) { // columns lined up by spaces
		face = `9pt/1.4 "Courier New", Courier, "Liberation Mono", monospace`
	}
	size := map[bool]string{true: "Letter", false: "A4"}[letterPaper()]
	return "<!DOCTYPE html><meta charset=\"utf-8\"><style>@page { size: " + size + "; margin: 0.9in; } body { margin: 0; } pre { margin: 0; font: " + face + "; white-space: pre-wrap; overflow-wrap: anywhere; }</style><pre>" + xmlText(t) + "</pre>"
}

// closeUp leaves out of a sheet what nobody misses on paper: of a long run of empty rows or columns, which one stray
// cell far off makes, only the first few stay.
func closeUp(rows [][]madeCell) [][]madeCell {
	const few = 3
	var used []bool // the columns with something in them
	for _, r := range rows {
		for k, c := range r {
			if c.kind == 0 {
				continue
			}
			if k >= len(used) {
				used = append(used, make([]bool, k+1-len(used))...)
			}
			used[k] = true
		}
	}
	var cols []int
	for k, gap := 0, 0; k < len(used); k++ {
		if gap++; used[k] {
			gap = 0
		}
		if gap <= few {
			cols = append(cols, k)
		}
	}
	var out [][]madeCell
	gap := 0
	for _, r := range rows {
		n := len(r)
		for n > 0 && r[n-1].kind == 0 {
			n--
		}
		if gap++; n > 0 {
			gap = 0
		}
		if gap > few {
			continue
		}
		if len(cols) == len(used) {
			out = append(out, r[:n])
			continue
		}
		var row []madeCell
		for _, k := range cols {
			if k < n {
				row = append(row, r[k])
			}
		}
		out = append(out, row)
	}
	return out
}

// sheetFit lays a sheet's tables out for paper. One a little too wide for it gets smaller letters, and past that the
// paper gets as wide as the table, up to the 200 inches a PDF's page may have, so no column is cut off. And each page
// has a table of its own: for a long one Chrome keeps all of its rows again for every page it goes over, which comes
// to gigabytes.
const sheetFit = `<script>(() => {
  const px = 96, edge = 1, look = document.body.style, tables = [...document.querySelectorAll("table")];
  const wide = () => Math.ceil(Math.max(...tables.map((t) => t.getBoundingClientRect().width)));
  const room = (ACROSS - edge) * px, high = (DOWN - edge) * px - 2;
  let size = FONT;
  const smaller = (to) => { for (let k = 0; k < 9 && wide() > to; k++) look.fontSize = (size *= to / wide() * 0.99) + "pt"; };
  look.width = room + "px";
  if (wide() <= room * 1.5) {
    smaller(room);
  } else {
    look.overflowWrap = "break-word"; // whole words, now that there's room to be had
    smaller((200 - edge) * px);
    const paper = document.createElement("style");
    look.width = wide() + "px";
    paper.textContent = "@page { size: " + (wide() / px + edge) + "in DOWNin; }";
    document.head.append(paper);
  }
  const at = (x) => x.getBoundingClientRect();
  for (const p of tables.map((t) => ({ t, top: at(t).top - at(t.parentNode).top, cols: [...t.rows[0].cells].map((c) => at(c).width), rows: [...t.rows].map((r) => [r, at(r).height]) }))) {
    const head = p.t.tHead ? p.rows.shift()[1] : 0, pages = [[]];
    let used = p.top + head;
    for (const [r, h] of p.rows) {
      if (pages.at(-1).length && used + h > high) {
        pages.push([]);
        used = head;
      }
      pages.at(-1).push(r);
      used += h;
    }
    if (pages.length < 2) continue;
    p.t.replaceWith(...pages.map((rows, i) => {
      const t = document.createElement("table");
      t.style.cssText = "table-layout: fixed; width: " + p.cols.reduce((a, b) => a + b, 0) + "px" + (i ? "; break-before: page" : "");
      t.innerHTML = "<colgroup>" + p.cols.map((w) => "<col style='width: " + w + "px'>").join("") + "</colgroup>";
      if (head) t.append(p.t.tHead.cloneNode(true));
      t.append(...rows);
      return t;
    }));
  }
})()</script>`

// sheetPage is sheets as a page to print, each on paper of its own.
func sheetPage(sheets []madeSheet) (string, error) {
	rows, wide, cells := 0, 0, 0
	print := make([][][]madeCell, len(sheets))
	cols := make([]int, len(sheets))
	for i, s := range sheets {
		print[i] = closeUp(s.rows)
		rows += len(print[i])
		letters := 0
		for _, r := range print[i] {
			cols[i] = max(cols[i], len(r))
			for _, c := range r {
				letters += len(c.text)
			}
		}
		wide = max(wide, cols[i])
		cells += len(print[i])*cols[i] + letters/sheetPrintWords
	}
	switch {
	case rows > sheetPrints:
		return "", fmt.Errorf("it has %s rows, and a PDF made here holds %s: .csv takes them all", fmtNum(rows), fmtNum(sheetPrints))
	case wide > sheetPrintWide:
		return "", fmt.Errorf("it has %s columns, and a PDF made here holds %s: .csv or .xlsx takes them all", fmtNum(wide), fmtNum(sheetPrintWide))
	case cells > sheetPrintCells:
		return "", fmt.Errorf("it has %s rows of %s, which is more than a PDF made here holds: .csv or .xlsx takes them all", fmtNum(rows), countOf(wide, "column", "columns"))
	}
	across, down := 8.5, 11.0
	if !letterPaper() {
		across, down = 8.27, 11.69
	}
	if wide > 6 {
		across, down = down, across
	}
	font := 9.5
	if wide > 10 {
		font = max(9.5*10/float64(wide), 4.5)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html><meta charset=\"utf-8\"><style>@page { size: %gin %gin; margin: 0.5in; } body { font: %.1fpt/1.35 Arial, Helvetica, \"Liberation Sans\", sans-serif; margin: 0; overflow-wrap: anywhere; } h1 { font-size: 13pt; margin: 0 0 .5em; } section + section { break-before: page; } table { border-collapse: collapse; } td, th { border: 1px solid #c3c8ce; padding: .2em .45em; text-align: left; vertical-align: top; } th { background: #eef1f4; } .n { text-align: right; white-space: nowrap; } tr { break-inside: avoid; }</style>", across, down, font)
	for i, s := range sheets {
		b.WriteString("<section>")
		if len(sheets) > 1 {
			b.WriteString("<h1>" + xmlText(s.name) + "</h1>")
		}
		b.WriteString("<table>")
		for n, r := range print[i] {
			tag := "td"
			if n == 0 && s.head {
				tag = "th"
				b.WriteString("<thead>")
			}
			b.WriteString("<tr>")
			for k := range cols[i] {
				cell := madeCell{}
				if k < len(r) {
					cell = r[k]
				}
				class := ""
				if cell.kind == 'n' || tag == "th" && numbers(print[i], k) {
					class = ` class="n"`
				}
				b.WriteString("<" + tag + class + ">" + strings.ReplaceAll(xmlText(cell.text), "\n", "<br>") + "</" + tag + ">")
			}
			b.WriteString("</tr>")
			if tag == "th" {
				b.WriteString("</thead>")
			}
		}
		b.WriteString("</table></section>")
	}
	b.WriteString(strings.NewReplacer("ACROSS", fmt.Sprint(across), "DOWN", fmt.Sprint(down), "FONT", fmt.Sprintf("%.1f", font)).Replace(sheetFit))
	return b.String(), nil
}

// ---------- a PDF's pages ----------

// pdfKit works a Mac's PDF kit: "join out in from to in from to…" puts pages together, "draw out in page wide
// most" draws one, of most pixels at most, "count in" counts them.
const pdfKit = `ObjC.import("Quartz"); ObjC.import("Foundation"); ObjC.import("AppKit");
function run(argv) {
  const open = (p) => $.PDFDocument.alloc.initWithURL($.NSURL.fileURLWithPath(p));
  if (argv[0] === "join") {
    const out = $.PDFDocument.alloc.init; let n = 0;
    for (let i = 2; i < argv.length; i += 3) {
      const d = open(argv[i]);
      if (d.isNil()) return "bad " + (i - 2) / 3;
      if (d.isLocked) return "locked " + (i - 2) / 3;
      const all = Number(d.pageCount), last = Math.min(Number(argv[i + 2]) || all, all);
      if (Number(argv[i + 1]) > all) return "past " + all;
      for (let p = Math.max(Number(argv[i + 1]) || 1, 1); p <= last; p++) out.insertPageAtIndex(d.pageAtIndex(p - 1), n++);
    }
    if (!n) return "empty";
    return out.writeToURL($.NSURL.fileURLWithPath(argv[1])) ? "ok " + n : "unwritten";
  }
  const d = open(argv[argv[0] === "count" ? 1 : 2]);
  if (d.isNil()) return "bad 0";
  if (d.isLocked) return "locked 0";
  if (argv[0] === "count") return "ok " + d.pageCount;
  if (Number(argv[3]) > Number(d.pageCount)) return "past " + d.pageCount;
  const page = d.pageAtIndex(Math.max(Number(argv[3]) || 1, 1) - 1), b = page.boundsForBox(1), aside = Number(page.rotation) % 180 !== 0;
  const w = Number(aside ? b.size.height : b.size.width), h = Number(aside ? b.size.width : b.size.height);
  if (!(w > 0 && h > 0)) return "unwritten";
  const px = Math.max(1, Math.min(Number(argv[4]), Math.floor(Math.sqrt(Number(argv[5]) * w / h)))); // a long narrow page only so wide
  const img = page.thumbnailOfSizeForBox($.NSMakeSize(px, px * h / w), 1);
  return img.TIFFRepresentation.writeToFileAtomically(argv[1], false) ? "ok " + d.pageCount : "unwritten";
}
`

// pdf runs pdfKit, and gives the number it answers with.
func (c *converting) pdf(args ...string) (int, error) {
	script := filepath.Join(c.dir, "pdfkit.js")
	if !fileExists(script) {
		if err := os.WriteFile(script, []byte(pdfKit), 0o600); err != nil {
			return 0, err
		}
	}
	b, err := c.program(convertTime, nil, "osascript", append([]string{"-l", "JavaScript", script}, args...)...)
	if err != nil {
		return 0, err
	}
	said, num, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	n, _ := strconv.Atoi(num)
	name := func() string {
		if n < len(c.src) {
			return c.src[n].name
		}
		return c.src[0].name
	}
	switch said {
	case "ok":
		return n, nil
	case "locked":
		return 0, fmt.Errorf("`%s` is locked with a password: the person can save a copy without it", name())
	case "bad":
		return 0, fmt.Errorf("`%s` can't be read as a PDF: it may be damaged", name())
	case "past":
		return n, pdfNoPage{n}
	}
	return 0, errors.New("the PDF couldn't be written")
}

// pageRange is the pages asked for: the first and the last (0: to the end).
func (c *converting) pageRange() (int, int) { return max(int(c.from), 1), int(c.till) }

func (c *converting) rangeNote(from, to, all int) {
	switch {
	case from <= 1 && (to == 0 || to >= all):
	case to == from:
		c.note("It's page %d of %d", from, all)
	default:
		if to == 0 || to > all {
			to = all
		}
		c.note("It's pages %d to %d of %d", from, to, all)
	}
}

// pdfPages takes a part of a PDF, or puts several together.
func (c *converting) pdfPages() (string, error) {
	from, to := c.pageRange()
	if len(c.src) == 1 && from == 1 && to == 0 {
		one, _ := c.ts.pagesAsked()
		if one == 0 {
			one = 2
		}
		return "", fmt.Errorf("nothing about it would change: for some of its pages give keep_from and keep_to, counted from 1, so page %d alone is keep_from %d with keep_to %d. join puts more files after it", one, one, one)
	}
	var ins []string
	for i := range c.src {
		p, err := c.in(i)
		if err != nil {
			return "", err
		}
		ins = append(ins, p)
	}
	return c.joinPDFs(ins)
}

// joinedPDF makes a PDF of files of several kinds.
func (c *converting) joinedPDF() (string, error) {
	var ins []string
	for i := range c.src {
		c.say("part %d of %d…", i+1, len(c.src))
		p, err := c.asPDF(i)
		if err != nil {
			return "", c.plain(err)
		}
		ins = append(ins, p)
	}
	if c.src[0].kind != filePDF {
		c.from, c.till = 0, 0
	}
	return c.joinPDFs(ins)
}

// joinPDFs puts PDFs after each other, of the first the pages asked for.
func (c *converting) joinPDFs(ins []string) (string, error) {
	from, to := c.pageRange()
	out := c.made(".pdf")
	past := func(n int) error {
		return fmt.Errorf("`%s` has %s, so there's no page %d", c.src[0].name, countOf(n, "page", "pages"), from)
	}
	if canUse("osascript") {
		args := []string{"join", out}
		for i, p := range ins {
			a, b := 1, 0
			if i == 0 {
				a, b = from, to
			}
			args = append(args, p, strconv.Itoa(a), strconv.Itoa(b))
		}
		n, err := c.pdf(args...)
		var no pdfNoPage
		if errors.As(err, &no) {
			return "", past(no.pages)
		}
		if err != nil {
			return "", err
		}
		if len(ins) == 1 {
			if all, err := c.pdf("count", ins[0]); err == nil {
				c.rangeNote(from, to, all)
			}
		}
		c.is = "a PDF of " + countOf(n, "page", "pages")
		return out, nil
	}
	if canUse("qpdf") {
		args := []string{"--empty", "--pages"}
		for i, p := range ins {
			r := "1-z"
			if i == 0 {
				r = fmt.Sprintf("%d-%s", from, map[bool]string{true: "z", false: strconv.Itoa(to)}[to == 0])
			}
			args = append(args, p, r)
		}
		if _, err := c.program(convertTime, nil, "qpdf", append(args, "--", out)...); err != nil {
			return "", err
		}
	} else {
		if from > 1 || to > 0 {
			return "", errors.New("taking some of a PDF's pages needs qpdf, which isn't installed on this computer")
		}
		if _, err := c.program(convertTime, nil, "pdfunite", append(slices.Clone(ins), out)...); err != nil {
			return "", err
		}
	}
	c.is = "a PDF"
	if n := pdfPagesIn(out); n > 0 {
		c.is += " of " + countOf(n, "page", "pages")
	}
	return out, nil
}

// drawnPage is a PDF's page as a picture px pixels wide, or as wide as a long narrow one can be here.
func (c *converting) drawnPage(i, page, px int) (*image.NRGBA, error) {
	in, err := c.in(i)
	if err != nil {
		return nil, err
	}
	var tiff string
	if canUse("osascript") {
		tiff = c.made(".tiff")
		_, err := c.pdf("draw", tiff, in, strconv.Itoa(page), strconv.Itoa(px), strconv.Itoa(describePixMax))
		if err != nil {
			return nil, err
		}
		p := c.made(".png")
		if _, err := c.program(convertTime, nil, "sips", "-s", "format", "png", tiff, "--out", p); err != nil {
			return nil, err
		}
		tiff = p
	} else {
		p := c.made("")
		if canUse("pdfinfo") {
			b, _ := c.program(quickTime, nil, "pdfinfo", "-f", strconv.Itoa(page), "-l", strconv.Itoa(page), in)
			if m := pdfSizeRe.FindSubmatch(b); m != nil {
				w, _ := strconv.ParseFloat(string(m[1]), 64)
				h, _ := strconv.ParseFloat(string(m[2]), 64)
				if r := pdfTurnRe.FindSubmatch(b); r != nil && (string(r[1]) == "90" || string(r[1]) == "270") {
					w, h = h, w
				}
				if w > 0 && h > 0 {
					px = max(1, min(px, int(math.Sqrt(describePixMax*w/h))))
				}
			}
		}
		if _, err := c.program(convertTime, nil, "pdftoppm", "-png", "-singlefile", "-f", strconv.Itoa(page), "-l", strconv.Itoa(page), "-scale-to-x", strconv.Itoa(px), "-scale-to-y", "-1", in, p); err != nil {
			return nil, err
		}
		tiff = p + ".png"
	}
	img, err := decodeFile(tiff)
	if err != nil {
		return nil, errors.New("the page couldn't be drawn")
	}
	return toNRGBA(img), nil
}

// What pdfinfo says of one page: "Page    3 size:  612 x 792 pts (letter)", "Page    3 rot:  90".
var (
	pdfSizeRe = regexp.MustCompile(`(?m)^Page\s+(?:\d+ )?size:\s+([\d.]+) x ([\d.]+)`)
	pdfTurnRe = regexp.MustCompile(`(?m)^Page\s+(?:\d+ )?rot:\s+(\d+)`)
)

// pagesIn is how many pages the i-th file, a PDF, has.
func (c *converting) pagesIn(i int) (int, error) {
	in, err := c.in(i)
	if err != nil {
		return 0, err
	}
	if canUse("osascript") {
		return c.pdf("count", in)
	}
	if canUse("pdfinfo") {
		b, err := c.program(quickTime, nil, "pdfinfo", in)
		if m := regexp.MustCompile(`(?m)^Pages:\s+(\d+)`).FindSubmatch(b); err == nil && m != nil {
			return strconv.Atoi(string(m[1]))
		}
	}
	return pdfPagesIn(in), nil
}

// pdfPictures draws a PDF's pages, a picture each.
func (c *converting) pdfPictures() (string, error) {
	n, err := c.pagesIn(0)
	if err != nil {
		return "", err
	}
	from, to := c.pageRange()
	if n > 0 && from > n {
		return "", fmt.Errorf("`%s` has %s, so there's no page %d", c.src[0].name, countOf(n, "page", "pages"), from)
	}
	if to == 0 || to > n {
		to = max(n, from)
	}
	if to-from+1 > pdfPicsMax {
		to = from + pdfPicsMax - 1
		c.note("These are pages %d to %d of %d, as many as one call makes: keep_from %d goes on", from, to, n, to+1)
	} else {
		c.rangeNote(from, to, n)
	}
	first := ""
	c.page = from
	for p := from; p <= to; p++ {
		if to > from {
			c.say("page %d of %d…", p, n)
		}
		img, err := c.drawnPage(0, p, firstOver(c.width, 1600))
		if err != nil {
			return "", err
		}
		img = withinSides(img, c.ext)
		if w := img.Bounds().Dx(); w*100 < c.width*99 && first == "" {
			c.note("The page is long and narrow, so a picture of it made here is %s pixels wide at most", fmtNum(w))
		}
		out := c.made(c.ext)
		if err := c.writePicture(out, img); err != nil {
			return "", err
		}
		if first == "" {
			first = out
		} else {
			c.more = append(c.more, out)
		}
	}
	return first, nil
}

// pagePicture is a picture of a web page as it looks, all of it, or of a document's pages.
func (c *converting) pagePicture() (string, error) {
	s := &c.src[0]
	if s.kind != filePage {
		p, err := c.asPDF(0)
		if err != nil {
			return "", err
		}
		s.kind, s.copy, c.is = filePDF, p, ""
		return c.pdfPictures()
	}
	page := ""
	file, folder := c.pageAt(0)
	if folder == "" {
		var err error
		if page, err = fileText(s.full); err != nil {
			return "", err
		}
		file = ""
		c.note("What it loads from its folder isn't in it: Chimera may only read the file itself")
	}
	ctx, cancel := context.WithTimeout(c.ctx, pdfPrintTime)
	defer cancel()
	r, why := startPageRig(ctx, true)
	if why != "" {
		return "", errors.New(why)
	}
	defer r.stop()
	ctx, done := r.light(ctx)
	defer done()
	defer r.cur.Store(nil)
	log, err := r.show(ctx, page, file, folder)
	if err != nil {
		return "", heavyOr(ctx, err)
	}
	wide := min(firstOver(c.width, pageW), 3840)
	_, _ = r.cc.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": wide, "height": pageH, "deviceScaleFactor": 1, "mobile": false})
	select {
	case <-time.After(1500 * time.Millisecond): // what moves in as it opens
	case <-ctx.Done():
	}
	res, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0)", "returnByValue": true})
	high, err := evalNumber(res, err)
	if err != nil {
		return "", heavyOr(ctx, err)
	}
	if most := 16_000; high > most {
		high = most
		c.note("The page goes on: this is its first %s pixels", fmtNum(most))
	}
	kind := map[string]string{".png": "png", ".jpg": "jpeg"}[c.ext]
	res, err = r.cc.call(ctx, "Page.captureScreenshot", map[string]any{"format": kind, "quality": jpegGood, "captureBeyondViewport": true, "clip": map[string]any{"x": 0, "y": 0, "width": wide, "height": max(high, 1), "scale": 1}})
	var shot struct {
		Data string `json:"data"`
	}
	if err != nil || json.Unmarshal(res, &shot) != nil {
		return "", heavyOr(ctx, errors.New("the hidden Chrome couldn't draw it"))
	}
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil || len(data) == 0 {
		return "", errors.New("the hidden Chrome couldn't draw it")
	}
	log.mu.Lock()
	kept := log.keptHosts()
	log.mu.Unlock()
	if len(kept) > 0 {
		c.note("It loads things from %s, which it's kept from here", andList(kept))
	}
	out := c.made(c.ext)
	return out, os.WriteFile(out, data, 0o600)
}

// pdfWordsOf is the words of the pages asked for of the i-th file, a PDF.
func (c *converting) pdfWordsOf(i int) ([]string, error) {
	s := &c.src[i]
	from, to := 1, 0
	if i == 0 {
		from, to = c.pageRange()
	}
	ctx, cancel := context.WithTimeout(c.ctx, pdfDocsTime)
	defer cancel()
	dataDir := os.TempDir()
	if c.ts != nil && c.ts.app != nil && c.ts.app.dataDir != "" {
		dataDir = c.ts.app.dataDir
	}
	var out []string
	pics, all, words := 0, 0, false
	err := readPDFPages(ctx, dataDir, s.full, from, to, func(p pdfPage) bool {
		all = p.Pages
		if p.Page < p.Pages {
			c.say("reading page %d of %d…", p.Page+1, p.Pages)
		}
		if t := strings.TrimSpace(p.Text); t != "" {
			out, words = append(out, t), true
			if p.From == "picture" {
				pics++
			}
		}
		return true
	})
	var no pdfNoPage
	switch {
	case c.ctx.Err() != nil:
		return nil, c.ctx.Err()
	case ctx.Err() != nil:
		return nil, errTooLong{pdfDocsTime}
	case errors.Is(err, errPDFLocked):
		return nil, fmt.Errorf("`%s` is locked with a password: the person can save a copy without it", s.name)
	case errors.As(err, &no):
		return nil, fmt.Errorf("`%s` has %s, so there's no page %d", s.name, countOf(no.pages, "page", "pages"), from)
	case err != nil:
		return nil, fmt.Errorf("`%s` can't be read: %s", s.name, strings.TrimSuffix(lowerFirst(err.Error()), "."))
	case !words:
		return nil, fmt.Errorf("`%s` has no words in it, not even in its pages' pictures", s.name)
	}
	c.rangeNote(from, to, all)
	if pics > 0 {
		c.note("The words of %s were read from a picture, so one may be misread", countOf(pics, "page", "pages"))
	}
	return out, nil
}

// secondsOf reads a moment the way people write one: 90, 1:30, 0:01:30.5 (-1 for what isn't one).
func secondsOf(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) > 3 {
		return -1
	}
	at := 0.0
	for i, p := range parts {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil || n < 0 || i > 0 && n >= 60 || i < len(parts)-1 && n != math.Trunc(n) {
			return -1
		}
		at = at*60 + n
	}
	return at
}
