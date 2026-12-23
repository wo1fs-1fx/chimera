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
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	docPartMax   = 64 << 20  // one part, unpacked (partMost: a sheet's may be more)
	docUnpackMax = 192 << 20 // all of a document's parts together
	docWordsMax  = 24 << 20  // the words it gives
	docLinesMax  = 4_000_000 // and their lines, each of which takes more memory than a short one's words
	zipNamesMax  = 48 << 20  // a zip's own list of its files
	xmlNamesMax  = 64 << 10  // a tag's names, without what they're given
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
	left  int64           // how much more of it may be unpacked
	ctx   context.Context // reading its parts ends with it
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
	z := &docZip{r: r, parts: make(map[string]*zip.File, len(r.File)), left: docUnpackMax, ctx: context.Background()}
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

// partMost is how much a part may unpack to. A long table is an ordinary file of a few megabytes, and its one sheet far
// more than any other part.
func partMost(name string) int64 {
	if k := partKey(name); strings.HasPrefix(k, "xl/worksheets/") || k == "content.xml" {
		return docUnpackMax
	}
	return docPartMax
}

// part unpacks one part. nil, nil: there's none of that name.
func (z *docZip) part(name string) ([]byte, error) {
	f := z.parts[partKey(name)]
	if f == nil {
		return nil, nil
	}
	if err := z.ctx.Err(); err != nil {
		return nil, err
	}
	b, err := unzipPart(f, min(partMost(name), z.left))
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
	var buf bytes.Buffer
	buf.Grow(int(min(f.UncompressedSize64, f.CompressedSize64*1100, uint64(most))) + bytes.MinRead) // (nothing packs smaller)
	_, err = buf.ReadFrom(io.LimitReader(rc, most+1))
	b := buf.Bytes()
	switch {
	case int64(len(b)) > most:
		return nil, errDocBig
	case err != nil && len(b) == 0:
		return nil, errDocBroken
	}
	return b, nil // one whose last bytes don't add up still gives what it has
}

// fitForPrograms looks at a document before another program gets it. Those unpack all that's in one, however much it is,
// and hold some forty times its words in memory; a few kilobytes made for it would fill the computer's.
func fitForPrograms(ctx context.Context, full string) error {
	head := readHead(full, 8)
	var err error
	if bytes.HasPrefix(head, []byte(oleMagic)) {
		err = oldFileFits(full)
	} else {
		err = zipFits(ctx, full, bytes.HasPrefix(head, []byte("PK")))
	}
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("it's %w", err)
}

// zipFits goes through all that's in a zip, without keeping it. sure: the file is one, by its first bytes.
func zipFits(ctx context.Context, full string, sure bool) error {
	z, err := openZipFile(full)
	if err != nil {
		if sure {
			return err
		}
		return nil // no zip: it's as big as it is
	}
	defer z.Close()
	st, err := z.f.Stat()
	if err != nil {
		return err
	}
	words, all := int64(docPartMax), docUnpackMax+st.Size() // what of each may still come
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.Flags&1 != 0 {
			return errDocLocked
		}
		rc, err := f.Open()
		if err != nil {
			return errDocBroken
		}
		left := all
		name := strings.ToLower(f.Name)
		isWords := strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") || strings.HasSuffix(name, ".vml")
		if isWords {
			left = min(left, words)
		}
		n, _ := io.Copy(io.Discard, io.LimitReader(ctxReader{ctx, rc}, left+1))
		rc.Close()
		if n > left {
			return errDocBig
		}
		if all -= n; isWords {
			words -= n
		}
	}
	return wordsShown(ctx, full)
}

// wordsShown looks at what a document says once and a converter writes each time it shows: the address of its links, what
// its lists put before a point, spaces it gives as a number.
func wordsShown(ctx context.Context, full string) error {
	z, err := openDocZip(full)
	if err != nil {
		return err
	}
	defer z.close()
	z.ctx = ctx
	n, points, mark := 0, 0, 0 // letters, paragraphs, and the longest there is before one
	for name := range z.parts {
		if !strings.HasSuffix(name, ".xml") {
			continue
		}
		rels := z.rels(name)
		d, err := z.xml(name)
		if errors.Is(err, errDocBig) {
			return err
		}
		for d != nil && n+points*mark < docWordsMax {
			t, err := d.RawToken()
			if err != nil {
				break
			}
			e, ok := t.(xml.StartElement)
			if !ok {
				continue
			}
			switch e.Name.Local {
			case "s":
				c, _ := strconv.Atoi(attr(e, "c"))
				n += min(max(c, 1), docWordsMax)
			case "p":
				points++
			case "lvlText":
				mark = max(mark, len(attr(e, "val")))
			}
			for _, a := range e.Attr {
				if l := rels[a.Value]; l.Out && a.Name.Space != "" {
					n += len(l.To)
				}
			}
		}
		if n+points*mark >= docWordsMax {
			return errDocBig
		}
	}
	return ctx.Err()
}

// xml is a part to go through, piece by piece. nil: there's none of that name.
func (z *docZip) xml(name string) (*docXML, error) {
	b, err := z.part(name)
	if b == nil || err != nil {
		return nil, err
	}
	if b = docUTF8(b); int64(len(b)) > partMost(name) { // letters of a byte may take three
		return nil, errDocBig
	}
	return xmlDecoder(z.ctx, b), nil
}

// docXML goes through a part's XML the way documents write it, with whatever it names itself, and forgiving, since a
// document that's a little off still has its words.
type docXML struct {
	*xml.Decoder
	in   *xmlBytes
	deep int // elements open
}

func xmlDecoder(ctx context.Context, b []byte) *docXML {
	in := &xmlBytes{b: b, ctx: ctx}
	d := xml.NewDecoder(in)
	d.Strict = false
	d.Entity = xml.HTMLEntity
	// What its first line says of its letters has been done. Said again further in, it's only words: a small file could
	// have the rest of it turned, and doubled, once for each.
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	return &docXML{Decoder: d, in: in}
}

// RawToken is the next piece: a tag, or what stands between two.
func (d *docXML) RawToken() (xml.Token, error) {
	d.in.piece()
	t, err := d.Decoder.RawToken()
	switch t.(type) {
	case xml.StartElement:
		d.deep++
	case xml.EndElement:
		d.deep--
	}
	if err == io.EOF && d.deep > 0 { // cut off between two of its pieces
		err = io.ErrUnexpectedEOF
	}
	return t, err
}

// xmlBytes hands a part's bytes over one by one, as they're asked for. It ends when the reading is stopped, and at a
// tag with far more names in it than a document writes, each of which takes much more memory than its letters.
type xmlBytes struct {
	b     []byte
	at    int
	ctx   context.Context
	in    byte // where the piece is: see below, or the quote what a name is given ends with
	names int  // the letters of the tag's names so far
}

const (
	xmlWords byte = iota // in words, or what isn't a tag
	xmlBegin             // before the piece's first letter
	xmlTag               // in a tag
)

// piece says that a new one begins: words end where the next tag's first letter has been looked at.
func (x *xmlBytes) piece() {
	x.in, x.names = xmlBegin, 0
	if x.at > 0 && x.b[x.at-1] == '<' {
		x.in = xmlTag
	}
}

func (x *xmlBytes) ReadByte() (byte, error) {
	if x.at >= len(x.b) {
		return 0, io.EOF
	}
	if x.at&0xFFFF == 0 && x.ctx.Err() != nil {
		return 0, x.ctx.Err()
	}
	c := x.b[x.at]
	x.at++
	switch x.in {
	case xmlWords:
	case xmlBegin:
		if x.in = xmlWords; c == '<' {
			x.in = xmlTag
		}
	case xmlTag:
		switch {
		case x.names == 0 && (c == '!' || c == '?'): // a comment, or what the file is
			x.in = xmlWords
		case c == '"' || c == '\'':
			x.in = c
		default:
			if x.names++; x.names > xmlNamesMax {
				return 0, errDocBroken
			}
		}
	default:
		if c == x.in {
			x.in = xmlTag
		}
	}
	return c, nil
}

func (x *xmlBytes) Read(p []byte) (n int, err error) {
	for ; n < len(p); n++ {
		if p[n], err = x.ReadByte(); err != nil {
			break
		}
	}
	return n, err
}

var xmlNamedRe = regexp.MustCompile(`^\s*<\?xml\b[^<>]*?\bencoding\s*=\s*["']([\w.:-]+)["']`)

// docUTF8 is a part's bytes as UTF-8, whatever its letters are written in: its first bytes say so.
func docUTF8(b []byte) []byte {
	if len(b) > 1 && (b[0] == 0xFE && b[1] == 0xFF || b[0] == 0xFF && b[1] == 0xFE) {
		return utf16Text(b[2:], b[0] == 0xFE)
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if m := xmlNamedRe.FindSubmatch(b[:min(len(b), 400)]); m != nil {
		name := strings.ToLower(string(m[1]))
		n, err := strconv.Atoi(strings.TrimPrefix(name, "windows-"))
		switch {
		case name == "windows-1252", name == "iso-8859-1", name == "latin1", name == "us-ascii":
			return byteText(b, 1252)
		case err == nil && oldLetters[n] != nil:
			return byteText(b, n)
		}
	}
	return b
}

func utf16Text(b []byte, big bool) []byte {
	at := func(i int) rune {
		if big {
			return rune(binary.BigEndian.Uint16(b[i:]))
		}
		return rune(binary.LittleEndian.Uint16(b[i:]))
	}
	out := make([]byte, 0, len(b)/2+len(b)/8)
	for i := 0; i+1 < len(b); i += 2 {
		r := at(i)
		if utf16.IsSurrogate(r) && i+3 < len(b) {
			if both := utf16.DecodeRune(r, at(i+2)); both != utf8.RuneError {
				r, i = both, i+2
			}
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}

// byteText is a text of a byte a letter as UTF-8. page: the number of its encoding.
func byteText(b []byte, page int) []byte {
	var letters [256]rune
	for c := range letters {
		letters[c] = oldRune(byte(c), page)
	}
	n := 0
	for _, c := range b {
		n += utf8.RuneLen(letters[c])
	}
	out := make([]byte, 0, n)
	for _, c := range b {
		out = utf8.AppendRune(out, letters[c])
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
func skipElement(d *docXML) error {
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

// docLines gathers a document's words, a line at a time, up to docWordsMax and docLinesMax.
type docLines struct {
	lines []string
	size  int
	read  int    // letters read, which may not be in a line yet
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
	// what isn't in it: pictures past the most there are, broken ones and too big ones, drawings of kinds not read here,
	// and whatever comes after a break
	morePics, badPics, drawings int
	broke                       bool
	unread                      string // letters in an old encoding there's no table for here
}

// leftOut is what of a document isn't in what's made of it.
func (as *readAs) leftOut() (notes []string) {
	are := func(n int, one, many string) string {
		return countOf(n, one+" in it isn't", many+" in it aren't")
	}
	if as.morePics > 0 {
		notes = append(notes, fmt.Sprintf("Its first %d pictures are in it, and %s: that's the most a document made here holds", docPicsMax, countOf(as.morePics, "more isn't", "more aren't")))
	}
	if as.badPics > 0 {
		notes = append(notes, are(as.badPics, "picture", "pictures")+" in what's made: too big, or damaged")
	}
	if as.drawings > 0 {
		notes = append(notes, are(as.drawings, "drawing", "drawings")+" in what's made, at most the words in them: charts, SmartArt and drawings in Windows' own format (.emf, .wmf) aren't drawn here")
	}
	if as.broke {
		notes = append(notes, "The file is damaged: what comes after the break isn't in it")
	}
	if as.unread != "" {
		notes = append(notes, as.unread)
	}
	return notes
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
	if l.size += len(s) + 1; l.size > docWordsMax || len(l.lines) >= docLinesMax {
		l.full = true
		return
	}
	l.lines = append(l.lines, s)
}

// takes counts letters as they're read, up to as many as the lines may have. A paragraph or a table's row is a line only
// once it ends, and a file may have an address, a number or a space once and very many places that write it.
func (l *docLines) takes(n int) bool {
	if l.read += n; l.read > docWordsMax {
		l.full = true
	}
	return !l.full
}

// broken says that a part broke off where the lines are now: in its place for a model, else of what's made of it.
func (l *docLines) broken(ctx context.Context) {
	if as := readAsFrom(ctx); as != nil {
		as.broke = true
		return
	}
	l.add("[the file is damaged here: what comes after this can't be read]")
}

// section starts a page, slide or sheet: name for a search's match ("slide 3"), head for the line it begins with.
func (l *docLines) section(name, head string) {
	l.marks = append(l.marks, docMark{len(l.lines), name})
	l.add("--- " + head + " ---")
}

// rowCellsMax is how many cells a table's row has at most: what stands past them is in the last one.
const rowCellsMax = 1000

// moreWords puts more words into a table's cell.
func moreWords(cell []byte, s string) []byte {
	if len(cell) > 0 && s != "" {
		cell = append(cell, ' ')
	}
	return append(cell, s...)
}

func rowWords(cells [][]byte) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = string(c)
	}
	return out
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
