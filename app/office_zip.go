package main

// Documents that are zips inside: Word, Excel, PowerPoint, OpenDocument and EPUB files. Their parts are found by
// name whatever the capitals, and each is unpacked only up to a limit, all of a document's together too: a file
// can come from anywhere, and a few kilobytes can unpack to terabytes.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	docPartMax   = 64 << 20  // one part, unpacked
	docUnpackMax = 192 << 20 // all of a document's parts together
	docWordsMax  = 24 << 20  // the words it gives
	zipNamesMax  = 48 << 20  // a zip's own list of its files
)

// What stops a document from being read, as the model is told after "it's".
var (
	errDocLocked = errors.New("locked with a password")
	errDocBroken = errors.New("damaged, or not whole")
	errDocBig    = errors.New("too big to read here: what's packed in it unpacks to far more than a document holds")
)

// docZip is an open document.
type docZip struct {
	r     *openZip
	parts map[string]*zip.File
	left  int64 // how much more of it may be unpacked
}

// openZip is a zip that's open.
type openZip struct {
	*zip.Reader
	f *os.File
}

func (z *openZip) Close() { z.f.Close() }

func openZipFile(full string) (*openZip, error) {
	f, err := openFile(full)
	if err != nil {
		return nil, err
	}
	r, err := zipIn(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &openZip{r, f}, nil
}

// zipIn reads a zip's own list of its files, unless that's far bigger than any real one's: it's read into memory
// whole.
func zipIn(f *os.File) (*zip.Reader, error) {
	if zipListSize(f) > zipNamesMax {
		return nil, errDocBig
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	r, err := zip.NewReader(f, st.Size())
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		var pe *os.PathError
		if errors.As(err, &pe) {
			return nil, err
		}
		return nil, errDocBroken
	}
	return r, nil
}

// zipListSize is the size of a zip's list of files, as its end says (0 where it doesn't).
func zipListSize(f *os.File) int64 {
	st, err := f.Stat()
	if err != nil {
		return 0
	}
	n := min(st.Size(), 66<<10)
	b := make([]byte, n)
	if _, err := f.ReadAt(b, st.Size()-n); err != nil && err != io.EOF {
		return 0
	}
	i := bytes.LastIndex(b, []byte("PK\x05\x06"))
	if i < 0 || i+22 > len(b) {
		return 0
	}
	size := int64(binary.LittleEndian.Uint32(b[i+12:]))
	if size != 0xFFFFFFFF || i < 20 || string(b[i-20:i-16]) != "PK\x06\x07" {
		return size
	}
	big := make([]byte, 56) // a zip over 4 GB says it in a place of its own
	at := int64(binary.LittleEndian.Uint64(b[i-20+8:]))
	if _, err := f.ReadAt(big, at); err != nil || string(big[:4]) != "PK\x06\x06" {
		return size
	}
	return int64(min(binary.LittleEndian.Uint64(big[40:]), 1<<62))
}

func openDocZip(full string) (*docZip, error) {
	r, err := openZipFile(full)
	if err != nil {
		return nil, err
	}
	z := &docZip{r: r, parts: make(map[string]*zip.File, len(r.File)), left: docUnpackMax}
	for _, f := range r.File {
		k := partKey(f.Name)
		if _, there := z.parts[k]; !there {
			z.parts[k] = f
		}
	}
	return z, nil
}

func (z *docZip) close() { z.r.Close() }

// partKey is a part's name as parts are looked up.
func partKey(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/"))
}

func (z *docZip) has(name string) bool { return z.parts[partKey(name)] != nil }

// part unpacks one part. nil, nil: there's none of that name.
func (z *docZip) part(name string) ([]byte, error) {
	f := z.parts[partKey(name)]
	if f == nil {
		return nil, nil
	}
	b, err := unzipPart(f, min(docPartMax, z.left))
	z.left -= int64(len(b))
	return b, err
}

// unzipPart unpacks a file of a zip, most bytes of it at most: more is errDocBig.
func unzipPart(f *zip.File, most int64) ([]byte, error) {
	if f.Flags&1 != 0 {
		return nil, errDocLocked
	}
	if most <= 0 || f.UncompressedSize64 > uint64(most) {
		return nil, errDocBig
	}
	rc, err := f.Open()
	if err != nil {
		return nil, errDocBroken
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, most+1))
	switch {
	case int64(len(b)) > most:
		return nil, errDocBig
	case err != nil && len(b) == 0:
		return nil, errDocBroken
	}
	return b, nil // one whose last bytes don't add up still gives what it has
}

// xml is a part to go through, piece by piece. nil: there's none of that name.
func (z *docZip) xml(name string) (*xml.Decoder, error) {
	b, err := z.part(name)
	if b == nil || err != nil {
		return nil, err
	}
	return xmlDecoder(b), nil
}

// xmlDecoder reads XML the way documents write it: UTF-8 or UTF-16, with whatever it names itself, and
// forgiving, since a document that's a little off still has its words.
func xmlDecoder(b []byte) *xml.Decoder {
	if len(b) > 1 && (b[0] == 0xFE && b[1] == 0xFF || b[0] == 0xFF && b[1] == 0xFE) {
		b = utf16Text(b[2:], b[0] == 0xFE)
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	named := false
	d.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		if named { // a second <?xml encoding?> further in: what it turned is turned already
			return in, nil
		}
		named = true
		switch strings.ToLower(charset) {
		case "windows-1252", "iso-8859-1", "latin1", "us-ascii":
			raw, err := io.ReadAll(in)
			return strings.NewReader(latinText(raw)), err
		}
		return in, nil
	}
	return d
}

func utf16Text(b []byte, big bool) []byte {
	u := make([]uint16, len(b)/2)
	for i := range u {
		if big {
			u[i] = binary.BigEndian.Uint16(b[i*2:])
		} else {
			u[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
	}
	out := make([]byte, 0, len(b))
	for _, r := range utf16.Decode(u) {
		out = utf8.AppendRune(out, r)
	}
	return out
}

// win1252 is what the bytes 0x80 to 0x9F stand for in Windows' Western text; the rest are as in Unicode.
var win1252 = [32]rune{'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 'Ž', 0x8F, 0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 'ž', 'Ÿ'}

func latinRune(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		return win1252[b-0x80]
	}
	return rune(b)
}

func latinText(b []byte) string {
	var s strings.Builder
	s.Grow(len(b))
	for _, c := range b {
		s.WriteRune(latinRune(c))
	}
	return s.String()
}

// attr is an element's attribute by its own name, whatever prefix it has.
func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// relAttr is the attribute that points at another part (r:id, r:embed), which an element may have beside an id
// of its own.
func relAttr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name && a.Name.Space != "" {
			return a.Value
		}
	}
	return ""
}

// xmlOn says whether a yes-or-no element means yes: it's there, and doesn't say no.
func xmlOn(e xml.StartElement) bool {
	switch strings.ToLower(attr(e, "val")) {
	case "0", "false", "off", "none":
		return false
	}
	return true
}

// skipElement passes over all that's in the element just started.
func skipElement(d *xml.Decoder) error {
	for depth := 1; depth > 0; {
		t, err := d.RawToken()
		if err != nil {
			return err
		}
		switch t.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return nil
}

// xmlEnd says whether going through a part came to its end, or broke off: what was read before that counts.
func xmlEnd(err error) error {
	if err == nil || err == io.EOF {
		return nil
	}
	return errDocBroken
}

// docRel is where one part points: at another part, or (Out) at an address outside the document.
type docRel struct {
	ID, Kind, To string // Kind: the last word of its type, "slide", "image", "hyperlink"
	Out          bool
}

// rels are what a part points at, by id ("" for the package's own).
func (z *docZip) rels(name string) map[string]docRel {
	dir, base := path.Split(name)
	d, err := z.xml(dir + "_rels/" + base + ".rels")
	out := map[string]docRel{}
	if d == nil || err != nil {
		return out
	}
	for len(out) < 100_000 {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		e, ok := t.(xml.StartElement)
		if !ok || e.Name.Local != "Relationship" {
			continue
		}
		r := docRel{ID: attr(e, "Id"), Kind: path.Base(attr(e, "Type")), To: attr(e, "Target"), Out: strings.EqualFold(attr(e, "TargetMode"), "External")}
		if !r.Out {
			if !strings.HasPrefix(r.To, "/") {
				r.To = "/" + dir + r.To
			}
			r.To = strings.TrimPrefix(path.Clean(r.To), "/")
		}
		out[r.ID] = r
	}
	return out
}

// relOf is the first part of a kind a part points at ("" for none).
func relOf(rels map[string]docRel, kind string) string {
	best := ""
	for _, r := range rels {
		if !r.Out && strings.EqualFold(r.Kind, kind) && (best == "" || r.To < best) {
			best = r.To
		}
	}
	return best
}

// docLines gathers a document's words, a line at a time, up to docWordsMax.
type docLines struct {
	lines []string
	size  int
	full  bool   // there's more than it holds
	at    string // the page, slide or sheet the lines are on now
	marks []docMark
	as    *readAs // for convert_file, nil when the words are for a model
}

// readAs asks the readers for more than read_file gives: a Word file's words as whole Markdown, with their looks
// and pictures, and a sheet's cells as they are.
type readAs struct {
	dir    string // where a document's pictures are put
	pics   int
	sheets []cellSheet
	cells  int
	words  int  // bytes of what's in them
	exact  bool // sheets had formulas, and came as their results
}

type readAsKey struct{}

func readAsFrom(ctx context.Context) *readAs {
	as, _ := ctx.Value(readAsKey{}).(*readAs)
	return as
}

// docMark says where a document's page, slide or sheet starts: at which line (from 0), and what it's called.
type docMark struct {
	line int
	name string
}

func (l *docLines) add(s string) {
	if l.full {
		return
	}
	if l.size += len(s) + 1; l.size > docWordsMax {
		l.full = true
		return
	}
	l.lines = append(l.lines, s)
}

// section starts a page, slide or sheet: name for a search's match ("slide 3"), head for the line it begins with.
func (l *docLines) section(name, head string) {
	l.marks = append(l.marks, docMark{len(l.lines), name})
	l.add("--- " + head + " ---")
}

// tableRow is a row of cells as a line: "| a | b |".
func tableRow(cells []string) string {
	for i, c := range cells {
		cells[i] = strings.ReplaceAll(strings.Join(strings.Fields(c), " "), "|", `\|`)
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

// listed is a paragraph that carries its list's mark as words ("•", a tab, "Delivery"), as a list's point.
func listed(s string, level int) string {
	mark, rest, ok := strings.Cut(s, "\t")
	if !ok || mark == "" || len(mark) > 6 {
		return s
	}
	switch rest = strings.TrimSpace(rest); {
	case strings.Contains("•◦▪‣·●○■□–-*", mark):
		return strings.Repeat("  ", level) + "- " + rest
	case strings.Trim(mark, "0123456789") == "" || strings.Trim(mark[:len(mark)-1], "0123456789") == "" && strings.HasSuffix(mark, ".") && len(mark) > 1:
		return strings.Repeat("  ", level) + strings.TrimSuffix(mark, ".") + ". " + rest
	}
	return s
}

// docWord is a document's words with no characters that don't belong in text.
func docWord(s string) string {
	if !strings.ContainsFunc(s, oddRune) {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == 0x2028 || r == 0x2029: // a line's end, as some programs write it
			return '\n'
		case oddRune(r):
			return -1
		}
		return r
	}, s)
}

func oddRune(r rune) bool {
	return r < 0x20 && r != '\t' && r != '\n' || r >= 0x7F && r < 0xA0 || r == 0xAD || r == 0xFEFF || r == 0x2028 || r == 0x2029 || r == utf8.RuneError
}
