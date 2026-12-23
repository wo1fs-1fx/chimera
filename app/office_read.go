package main

// What documents that aren't text say (Dec 22 2026, night): Word, Excel, PowerPoint, OpenDocument, EPUB and RTF
// files, the old Office's too, and what's in a zip. read_file gives their words, search_files looks in them. It's
// all Go, the same on every system, with no program run on a file that may come from anywhere: each kind has its
// reader (office_read_*.go), and what it gives is lines, so start_line and a match's number mean the same thing.
//
// What a document is goes by what's in it, not by its name. One that's locked, broken or packed to unpack without
// end says so in plain words.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// docReadTime is what one call spends reading a document, at most.
const docReadTime = 30 * time.Second

// docText is a document's words.
type docText struct {
	what  string // "an Excel file of 2 sheets, each row a line of CSV"
	lines []string
	marks []docMark
	empty string // what to call it when there's nothing in it
	cut   bool   // there's more than fits
	// pictures: a PDF most of whose pages have no words but in pictures, not read here (search_files)
	pictures bool
}

func (l *docLines) text(what string) *docText {
	return &docText{what: what, lines: l.lines, marks: l.marks, cut: l.full}
}

// at names the page, slide or sheet a line (from 0) is on, "" for none.
func (t *docText) at(line int) string {
	i := sort.Search(len(t.marks), func(i int) bool { return t.marks[i].line > line })
	if i == 0 {
		return ""
	}
	return t.marks[i-1].name
}

// ofParts is "of 1 sheet" or "of 3 sheets".
func ofParts(n int, one, many string) string { return "of " + countOf(n, one, many) }

// docCant is a file that isn't damaged but can't be read here: what it is, and what the person can do.
type docCant struct{ is, do string }

func (e docCant) Error() string { return e.is }

// documentExt are the endings of the documents read here, for telling in a listing; what a file is goes by what's
// in it.
var documentExt = map[string]bool{".docx": true, ".docm": true, ".dotx": true, ".doc": true, ".xlsx": true, ".xlsm": true, ".xltx": true, ".xls": true,
	".pptx": true, ".pptm": true, ".ppsx": true, ".potx": true, ".odt": true, ".ott": true, ".ods": true, ".ots": true, ".odp": true, ".otp": true, ".epub": true, ".rtf": true}

// isDocument says whether a file's first bytes are those of a document read here, or of a zip.
func isDocument(head []byte) bool {
	return bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")) || bytes.HasPrefix(head, []byte(oleMagic)) || bytes.HasPrefix(head, []byte(`{\rtf`))
}

// readDocument reads the words of a document whose first bytes are head. names: for a zip, the list of what's in
// it (search_files doesn't want that).
func readDocument(ctx context.Context, full string, head []byte, names bool) (t *docText, err error) {
	defer func() { // a file made to trip a reader is a broken file
		if r := recover(); r != nil {
			t, err = nil, errDocBroken
		}
		if ctx.Err() != nil { // stopped on the way: what there is of it isn't the whole
			t, err = nil, ctx.Err()
		}
	}()
	switch {
	case bytes.HasPrefix(head, []byte(`{\rtf`)):
		return rtfWords(ctx, full)
	case bytes.HasPrefix(head, []byte(oleMagic)):
		return oldWords(ctx, full)
	}
	z, err := openDocZip(full)
	if err != nil {
		return nil, err
	}
	defer z.close()
	z.ctx = ctx
	main := relOf(z.rels(""), "officeDocument")
	if main == "" || !z.has(main) {
		for _, p := range []string{"word/document.xml", "xl/workbook.xml", "ppt/presentation.xml"} {
			if z.has(p) {
				main = p
			}
		}
	}
	mime := ""
	if z.has("mimetype") {
		b, _ := z.part("mimetype")
		mime = strings.TrimSpace(string(b[:min(len(b), 100)]))
	}
	top, _, _ := strings.Cut(strings.ToLower(main), "/")
	ext := strings.ToLower(path.Ext(full))
	switch {
	case strings.HasSuffix(strings.ToLower(main), ".bin"):
		return nil, docCant{is: "an Excel file of the binary kind (.xlsb), which Chimera doesn't read", do: "The person can save it as .xlsx"}
	case top == "word":
		return z.wordWords(ctx, main)
	case top == "xl":
		return z.excelWords(ctx, main)
	case top == "ppt":
		return z.slideWords(ctx, main)
	case strings.HasPrefix(mime, "application/vnd.oasis.opendocument.text"):
		return z.odfWords(ctx, "odt")
	case strings.HasPrefix(mime, "application/vnd.oasis.opendocument.spreadsheet"):
		return z.odfWords(ctx, "ods")
	case strings.HasPrefix(mime, "application/vnd.oasis.opendocument.presentation"):
		return z.odfWords(ctx, "odp")
	case mime == "application/epub+zip", z.has("META-INF/container.xml") && ext == ".epub":
		return z.bookWords(ctx)
	case ext == ".pages", ext == ".numbers", ext == ".key":
		app := map[string]string{".pages": "Pages", ".numbers": "Numbers", ".key": "Keynote"}[ext]
		as := map[string]string{".pages": "Word or PDF", ".numbers": "Excel or CSV", ".key": "PowerPoint or PDF"}[ext]
		return nil, docCant{is: "a " + app + " file, which only " + app + " reads", do: "The person can save it from there for others: File, Export To, " + as}
	}
	if !names {
		return nil, docCant{is: "a zip"}
	}
	return zipNames(z.r.File), nil
}

// zipNames is the list of what's in a zip.
func zipNames(files []*zip.File) *docText {
	out := &docLines{}
	n, folders, locked := 0, map[string]bool{}, 0
	var total uint64
	for _, f := range files {
		name := zipName(f)
		if macFork(name) {
			continue
		}
		if strings.HasSuffix(name, "/") {
			folders[strings.TrimSuffix(name, "/")] = true
			continue
		}
		for d, k := path.Dir(name), 0; d != "." && d != "/" && !folders[d] && k < 64; d, k = path.Dir(d), k+1 {
			folders[d] = true
		}
		n++
		total += f.UncompressedSize64
		l := fmt.Sprintf("- %s: %s", name, humanBytes(int64(min(f.UncompressedSize64, 1<<62))))
		if !f.Modified.IsZero() && f.Modified.Year() > 1980 {
			l += ", " + f.Modified.Format("Jan 2, 2006")
		}
		if f.Flags&1 != 0 {
			locked++
			l += ", locked with a password"
		}
		out.add(l)
	}
	what := "a zip of " + countOf(n, "file", "files")
	if len(folders) > 0 {
		what += " in " + countOf(len(folders), "folder", "folders")
	}
	what += ", " + humanBytes(int64(min(total, 1<<62))) + " unpacked"
	t := out.text(what)
	t.empty = "a zip with nothing in it"
	return t
}

// macFork says whether a name in a zip is one of the files macOS adds for itself.
func macFork(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store"
}

// zipName is a file's name in a zip: as it says, or, from an old program that didn't write Unicode, by DOS's
// letters.
func zipName(f *zip.File) string {
	name := strings.ReplaceAll(f.Name, `\`, "/")
	if !f.NonUTF8 || utf8.ValidString(name) {
		return docWord(strings.ToValidUTF8(name, "?"))
	}
	var b strings.Builder
	for i := range len(name) {
		b.WriteRune(oldRune(name[i], 437))
	}
	return docWord(b.String())
}

// bookWords is an EPUB book's words, chapter by chapter, in the order it's read.
func (z *docZip) bookWords(ctx context.Context) (*docText, error) {
	if z.has("META-INF/encryption.xml") {
		if b, _ := z.part("META-INF/encryption.xml"); bytes.Contains(b, []byte(".xhtml")) || bytes.Contains(b, []byte(".html")) {
			return nil, docCant{is: "a book its shop has locked, which only its own app opens"}
		}
	}
	d, err := z.xml("META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	book := ""
	for d != nil && book == "" {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == "rootfile" {
			book = attr(e, "full-path")
		}
	}
	if book == "" {
		return nil, errDocBroken
	}
	if d, err = z.xml(book); err != nil || d == nil {
		return nil, errDocBroken
	}
	dir := path.Dir(book)
	files := map[string]string{}
	var order []string
	for len(order) < 10_000 {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "item":
			if strings.Contains(attr(e, "media-type"), "html") {
				files[attr(e, "id")] = path.Join(dir, percentName(attr(e, "href")))
			}
		case "itemref":
			if f := files[attr(e, "idref")]; f != "" {
				order = append(order, f)
			}
		}
	}
	out := &docLines{}
	for i, f := range order {
		b, err := z.part(f)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		words, all, err := bookPage(ctx, b)
		if err != nil {
			return nil, err
		}
		if len(words) == 0 && all {
			continue
		}
		out.section(fmt.Sprintf("part %d", i+1), fmt.Sprintf("part %d of %d", i+1, len(order)))
		for _, l := range words {
			out.add(l)
		}
		if out.full = out.full || !all; out.full {
			break
		}
	}
	if len(order) == 0 {
		return nil, errDocBroken
	}
	return out.text("a book (EPUB) " + ofParts(len(order), "part", "parts")), nil
}

// bigPages has one big page at a time read: its words take far more memory on the way than its letters, and a search
// reads several books at once.
var bigPages = make(chan struct{}, 1)

// bookPage is what a page of a book says.
func bookPage(ctx context.Context, b []byte) (words []string, all bool, err error) {
	if len(b) > 4<<20 {
		select {
		case bigPages <- struct{}{}:
			defer func() { <-bigPages }()
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
	words, all = wordsOfPage(strings.ToValidUTF8(string(docUTF8(b)), ""))
	return words, all, nil
}

// percentName undoes the %20s of a name written as a link.
func percentName(s string) string {
	s, _, _ = strings.Cut(s, "#")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			var c byte
			if _, err := fmt.Sscanf(s[i+1:i+3], "%02x", &c); err == nil {
				b.WriteByte(c)
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ---------- kept for a while ----------

// docKeep holds the words of the documents read last, so reading on in one, or searching again, doesn't unpack
// them all once more. They go after a while, and when there are too many.
var docKeep = docShelf{most: 48 << 20, long: 10 * time.Minute}

type docShelf struct {
	mu   sync.Mutex
	most int
	long time.Duration
	size int
	kept map[string]*keptDoc
	tidy *time.Timer
}

type keptDoc struct {
	t    *docText
	err  error
	size int
	used time.Time
}

// docKey names a file as it is now.
func docKey(full string, st os.FileInfo) string {
	return fmt.Sprintf("%s\x00%d\x00%d", full, st.Size(), st.ModTime().UnixNano())
}

func (s *docShelf) get(key string) (*docText, error, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.kept[key]
	if k == nil {
		return nil, nil, false
	}
	k.used = time.Now()
	return k.t, k.err, true
}

func (s *docShelf) put(key string, t *docText, err error) {
	size := 1000
	if t != nil {
		for _, l := range t.lines {
			size += len(l) + 16
		}
	}
	if size > s.most/2 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == nil {
		s.kept = map[string]*keptDoc{}
	}
	if old := s.kept[key]; old != nil {
		s.size -= old.size
	}
	s.kept[key] = &keptDoc{t, err, size, time.Now()}
	s.size += size
	for s.size > s.most { // the one longest unused goes first
		last := ""
		for k, d := range s.kept {
			if k != key && (last == "" || d.used.Before(s.kept[last].used)) {
				last = k
			}
		}
		if last == "" {
			break
		}
		s.size -= s.kept[last].size
		delete(s.kept, last)
	}
	if s.tidy == nil {
		s.tidy = time.AfterFunc(s.long, s.clean)
	}
}

// clean lets go of what nobody has used for a while.
func (s *docShelf) clean() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, d := range s.kept {
		if time.Since(d.used) >= s.long {
			s.size -= d.size
			delete(s.kept, k)
		}
	}
	if s.tidy = nil; len(s.kept) > 0 {
		s.tidy = time.AfterFunc(s.long, s.clean)
	}
}

// documentWords is readDocument, kept for a while.
func documentWords(ctx context.Context, full string, st os.FileInfo, head []byte, names bool) (*docText, error) {
	key := docKey(full, st) + fmt.Sprint(names)
	if t, err, ok := docKeep.get(key); ok {
		return t, err
	}
	t, err := readDocument(ctx, full, head, names)
	if ctx.Err() == nil {
		docKeep.put(key, t, err)
	}
	return t, err
}

// ---------- what the model is told ----------

// documentCant is what the model and the page are told of a document whose words can't be read.
func documentCant(rel string, err error) (tell, shown string) {
	shown = "Couldn't read `" + rel + "`"
	var cant docCant
	switch {
	case errors.As(err, &cant):
		tell = fmt.Sprintf("`%s` is %s, so its words can't be read here.", rel, cant.is)
		if cant.do != "" {
			tell += " " + cant.do + "."
		}
		return tell, shown + ": it's " + strings.SplitN(cant.is, ",", 2)[0]
	case errors.Is(err, errDocLocked):
		return fmt.Sprintf("`%s` is locked with a password, so what's in it can't be read here. The person can save a copy without the password.", rel), shown + ": it's locked with a password"
	case errors.Is(err, errDocBroken), errors.Is(err, errDocBig):
		return fmt.Sprintf("`%s` can't be read: it's %s.", rel, err), shown + ": it's " + strings.SplitN(strings.SplitN(err.Error(), ",", 2)[0], ":", 2)[0]
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("`%s` can't be read here: it took longer than one call has (%d seconds).", rel, int(docReadTime.Seconds())), shown + ": it took too long"
	}
	return fmt.Sprintf("`%s` can't be opened: %s.", rel, osWords(err)), shown + ": " + osWords(err)
}

// documentToolFacts is what a listing, or a note to a model with tools, says of a document read_file reads, in
// place of that its words aren't read.
func documentToolFacts(x fileFacts, rel string) fileFacts {
	ext := strings.ToLower(path.Ext(rel))
	switch {
	case documentExt[ext] && (x.Kind == "document" || x.Kind == "archive" || x.Kind == "other" || x.Format == "RTF"):
		x.Kind, x.Warn = "document", ""
		x.Detail = "read_file gives its words"
		switch ext {
		case ".xlsx", ".xlsm", ".xltx", ".xls", ".ods", ".ots":
			x.Detail = "read_file gives its rows"
		case ".pptx", ".pptm", ".ppsx", ".potx", ".odp", ".otp":
			x.Detail = "read_file gives its words, slide by slide"
		case ".epub":
			x.Format = "EPUB book"
		}
	case x.Format == "ZIP":
		x.Warn = ""
		if x.Detail != "" {
			x.Detail += ": "
		}
		x.Detail += "read_file lists them"
	}
	return x
}
