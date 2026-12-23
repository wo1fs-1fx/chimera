package main

// Files of the Office from before 2007 (.doc, .xls, .ppt), and new ones locked with a password: both are a small
// file system in a file, whose streams are chains of sectors. An old Word file's words are found through its table
// of pieces, an old Excel file's cells in its records; a PowerPoint's aren't read. All of it on every system, with
// nothing but this.

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"unicode/utf16"
)

const oleMagic = "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"

// oleFile is such a file, open.
type oleFile struct {
	f       *os.File
	size    int64
	sector  int64
	mini    int64 // the size of the small sectors, which streams under cutoff are in
	cutoff  int64
	fat     []uint32
	miniFat []uint32
	small   []byte // the stream that holds the small sectors
	streams map[string]oleStream
	links   [][3]uint32 // for each name in its folder list, the ones beside it and the one in it
}

type oleStream struct {
	start uint32
	size  int64
}

func openOLE(full string) (*oleFile, error) {
	f, err := openFile(full)
	if err != nil {
		return nil, err
	}
	o := &oleFile{f: f, streams: map[string]oleStream{}}
	if err := o.read(); err != nil {
		f.Close()
		return nil, err
	}
	return o, nil
}

func (o *oleFile) read() error {
	st, err := o.f.Stat()
	if err != nil {
		return err
	}
	o.size = st.Size()
	h := make([]byte, 512)
	if _, err := o.f.ReadAt(h, 0); err != nil || string(h[:8]) != oleMagic {
		return errDocBroken
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(h[at:]) }
	shift, small := binary.LittleEndian.Uint16(h[30:]), binary.LittleEndian.Uint16(h[32:])
	if shift != 9 && shift != 12 || small != 6 {
		return errDocBroken
	}
	o.sector, o.mini, o.cutoff = 1<<shift, 1<<small, int64(u32(56))
	most := int(o.size/o.sector) + 1 // sectors there can be
	// Where the table of sectors is: the first 109 places in the header, the rest in sectors of their own.
	var fats []uint32
	for i := range 109 {
		if s := u32(76 + i*4); s < 0xFFFFFFFA {
			fats = append(fats, s)
		}
	}
	for next, n := u32(68), 0; next < 0xFFFFFFFA && n < most; n++ {
		b, err := o.at(next)
		if err != nil {
			return errDocBroken
		}
		for i := 0; i+8 <= len(b); i += 4 {
			if s := binary.LittleEndian.Uint32(b[i:]); s < 0xFFFFFFFA {
				fats = append(fats, s)
			}
		}
		next = binary.LittleEndian.Uint32(b[len(b)-4:])
	}
	if len(fats) > most {
		return errDocBroken
	}
	for _, s := range fats {
		b, err := o.at(s)
		if err != nil {
			return errDocBroken
		}
		o.fat = append(o.fat, words32(b)...)
	}
	dir, err := o.chain(u32(48), 16<<20)
	if err != nil {
		return err
	}
	var root oleStream
	for i := 0; i+128 <= len(dir); i += 128 {
		e := dir[i : i+128]
		o.links = append(o.links, [3]uint32(words32(e[68:80])))
		n := int(binary.LittleEndian.Uint16(e[64:]))
		if n < 2 || n > 64 {
			continue
		}
		s := oleStream{binary.LittleEndian.Uint32(e[116:]), int64(binary.LittleEndian.Uint32(e[120:]))}
		switch e[66] {
		case 5:
			root = s
		case 1, 2: // a folder counts by its name alone
			name := strings.ToLower(string(utf16Text(e[:n-2], false)))
			if _, there := o.streams[name]; !there {
				o.streams[name] = s
			}
		}
	}
	if b, err := o.chain(u32(60), 16<<20); err == nil {
		o.miniFat = words32(b)
	}
	if root.size > 0 {
		o.small, _ = o.chain(root.start, min(root.size, docPartMax))
	}
	return nil
}

func words32(b []byte) []uint32 {
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[i*4:])
	}
	return out
}

// at is one sector.
func (o *oleFile) at(s uint32) ([]byte, error) {
	b := make([]byte, o.sector)
	if n, err := o.f.ReadAt(b, (int64(s)+1)*o.sector); err != nil && !(err == io.EOF && n > 0) {
		return nil, errDocBroken
	}
	return b, nil
}

// chain is the sectors that follow each other from start, most bytes of them.
func (o *oleFile) chain(start uint32, most int64) ([]byte, error) {
	var out []byte
	for s, n := start, 0; s < 0xFFFFFFFA; n++ {
		if int(s) >= len(o.fat) || n > len(o.fat) {
			return nil, errDocBroken
		}
		b, err := o.at(s)
		if err != nil {
			return nil, err
		}
		if out = append(out, b...); int64(len(out)) >= most {
			return out[:most], nil
		}
		s = o.fat[s]
	}
	return out, nil
}

// stream is what one holds (nil: there's none of that name).
func (o *oleFile) stream(name string) ([]byte, error) {
	s, ok := o.streams[strings.ToLower(name)]
	if !ok {
		return nil, nil
	}
	if s.size > docPartMax || s.size > o.size {
		return nil, errDocBig
	}
	if s.size >= o.cutoff {
		return o.chain(s.start, s.size)
	}
	var out []byte
	for at, n := s.start, 0; at < 0xFFFFFFFA && int64(len(out)) < s.size; n++ {
		from := int64(at) * o.mini
		if int(at) >= len(o.miniFat) || n > len(o.miniFat) || from+o.mini > int64(len(o.small)) {
			return nil, errDocBroken
		}
		out = append(out, o.small[from:from+o.mini]...)
		at = o.miniFat[at]
	}
	return out[:min(int64(len(out)), s.size)], nil
}

// oldFileFits looks at an old Office file before another program gets it (fitForPrograms).
func oldFileFits(full string) error {
	o, err := openOLE(full)
	if err != nil {
		return err
	}
	defer o.f.Close()
	// A list of names that leads back to itself is followed without end.
	seen := make([]bool, len(o.links))
	for todo := []uint32{0}; len(todo) > 0; {
		k := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if int64(k) >= int64(len(seen)) { // there's none
			continue
		}
		if seen[k] {
			return errDocBroken
		}
		if seen[k] = true; k > 0 {
			todo = append(todo, o.links[k][:2]...)
		}
		todo = append(todo, o.links[k][2])
	}
	if _, ok := o.streams["worddocument"]; !ok {
		return nil
	}
	doc, plc, n, err := o.pieces()
	if err != nil {
		return err
	}
	if letters := int64(binary.LittleEndian.Uint32(plc[n*4:])) - int64(binary.LittleEndian.Uint32(plc)); letters > 2*int64(len(doc)) {
		return errDocBig
	}
	return nil
}

// oldWords reads what an old Office file, or a locked new one, says.
func oldWords(ctx context.Context, full string) (*docText, error) {
	o, err := openOLE(full)
	if err != nil {
		return nil, err
	}
	defer o.f.Close()
	has := func(name string) bool { _, ok := o.streams[name]; return ok }
	switch {
	case has("encryptedpackage"), has("encryptioninfo"):
		return nil, errDocLocked
	case has("worddocument"):
		return o.oldWord(ctx)
	case has("workbook"), has("book"):
		return o.oldExcel(ctx)
	case has("powerpoint document"):
		return nil, docCant{is: "an old PowerPoint file (.ppt), which Chimera doesn't read", do: "The person can save it as .pptx"}
	case has("__properties_version1.0"):
		return nil, docCant{is: "an Outlook message, which Chimera doesn't read", do: "The person can save it as text or .eml"}
	}
	return nil, docCant{is: "a file of an older program, which Chimera doesn't read"}
}

// pieces are where an old Word file's text lies: its stream, and the table of the n pieces it's in, their places in the
// text first (one more than there are), then eight bytes for each.
func (o *oleFile) pieces() (doc, plc []byte, n int, err error) {
	if doc, err = o.stream("WordDocument"); err != nil {
		return nil, nil, 0, err
	}
	if len(doc) < 0x1AA {
		return nil, nil, 0, errDocBroken
	}
	flags := binary.LittleEndian.Uint16(doc[10:])
	if flags&0x100 != 0 {
		return nil, nil, 0, errDocLocked
	}
	table, err := o.stream(map[bool]string{false: "0Table", true: "1Table"}[flags&0x200 != 0])
	if err != nil {
		return nil, nil, 0, err
	}
	at, size := int(binary.LittleEndian.Uint32(doc[0x1A2:])), int(binary.LittleEndian.Uint32(doc[0x1A6:]))
	if at < 0 || size <= 0 || at > len(table)-size {
		return nil, nil, 0, errDocBroken
	}
	clx := table[at : at+size]
	for len(clx) > 3 && clx[0] == 1 { // how the pieces look, not what they say
		skip := 3 + int(binary.LittleEndian.Uint16(clx[1:]))
		if skip > len(clx) {
			return nil, nil, 0, errDocBroken
		}
		clx = clx[skip:]
	}
	if len(clx) < 9 || clx[0] != 2 {
		return nil, nil, 0, errDocBroken
	}
	plc = clx[5:min(5+int(binary.LittleEndian.Uint32(clx[1:])), len(clx))]
	if len(plc) < 4 {
		return nil, nil, 0, errDocBroken
	}
	return doc, plc, (len(plc) - 4) / 12, nil
}

// oldWord is an old Word file's words: its text lies in pieces, some a byte a letter, some two.
func (o *oleFile) oldWord(ctx context.Context) (*docText, error) {
	doc, plc, pieces, err := o.pieces()
	if err != nil {
		return nil, err
	}
	most := int(binary.LittleEndian.Uint32(doc[0x4C:])) // letters in the document itself, before its footnotes and the like
	most = min(most, len(doc))                          // a table that names the same stretch again and again has no more to say
	more := most > docWordsMax
	most = min(most, docWordsMax)
	text := make([]rune, 0, most)
	for i := 0; i < pieces && len(text) < most; i++ {
		from, to := int(binary.LittleEndian.Uint32(plc[i*4:])), int(binary.LittleEndian.Uint32(plc[i*4+4:]))
		fc := binary.LittleEndian.Uint32(plc[(pieces+1)*4+i*8+2:])
		count := to - from
		if count <= 0 || count > len(doc) {
			continue
		}
		start := int(fc &^ 0x40000000)
		if fc&0x40000000 != 0 { // a byte a letter
			start /= 2
			if start < 0 || start > len(doc)-count {
				return nil, errDocBroken
			}
			for _, b := range doc[start : start+min(count, most-len(text))] {
				text = append(text, latinRune(b))
			}
			continue
		}
		if start < 0 || start > len(doc)-count*2 {
			return nil, errDocBroken
		}
		u := make([]uint16, min(count, most-len(text)))
		for k := range u {
			u[k] = binary.LittleEndian.Uint16(doc[start+k*2:])
		}
		text = append(text, utf16.Decode(u)...)
	}
	out := &docLines{}
	var line strings.Builder
	var cells [][]byte
	wide := 0          // cells in the table's rows: an empty one looks like a row's end
	fields := []bool{} // for each field open, whether it's still in its instructions
	end := func() {
		for l := range strings.SplitSeq(listed(strings.TrimSpace(docWord(line.String())), 0), "\n") {
			if l = strings.TrimRight(l, " \t"); l != "" {
				out.add(l)
			}
		}
		line.Reset()
	}
	silent := 0 // of those, how many are
	for i, r := range text {
		if i%65536 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch r {
		case 0x13:
			fields = append(fields, true)
			silent++
			continue
		case 0x14, 0x15:
			if k := len(fields) - 1; k >= 0 {
				if fields[k] {
					silent--
				}
				if fields[k] = false; r == 0x15 {
					fields = fields[:k]
				}
			}
			continue
		}
		if silent > 0 {
			continue
		}
		switch r {
		case 0x07: // a cell's end, and once more at the end of its row
			c := strings.TrimSpace(docWord(line.String()))
			line.Reset()
			switch {
			case c == "" && len(cells) > 0 && len(cells) >= wide:
				wide = len(cells)
				out.add(tableRow(rowWords(cells)))
				cells = nil
			case len(cells) < rowCellsMax:
				cells = append(cells, []byte(c))
			default:
				cells[len(cells)-1] = moreWords(cells[len(cells)-1], c)
			}
		case '\r', 0x0C:
			if len(cells) > 0 {
				line.WriteByte(' ')
				continue
			}
			wide = 0
			end()
		case 0x0B:
			line.WriteByte('\n')
		case 0x1E:
			line.WriteByte('-')
		default:
			line.WriteRune(r)
		}
	}
	if len(cells) > 0 {
		out.add(tableRow(rowWords(cells)))
	}
	end()
	out.full = out.full || more
	return out.text("an old Word file's words"), nil
}

// ---------- old Excel files ----------

// oldRecord is one record of an Excel file: its kind and what's in it, in the stretches it was cut into.
type oldRecord struct {
	kind  uint16
	parts [][]byte
}

// oldRecords gives a workbook's records from a place on, until one ends the sheet there or each says to stop.
func oldRecords(b []byte, at int, each func(oldRecord) bool) {
	for at >= 0 && at+4 <= len(b) {
		kind, n := binary.LittleEndian.Uint16(b[at:]), int(binary.LittleEndian.Uint16(b[at+2:]))
		if at+4+n > len(b) {
			return
		}
		r := oldRecord{kind, [][]byte{b[at+4 : at+4+n]}}
		at += 4 + n
		for at+4 <= len(b) && binary.LittleEndian.Uint16(b[at:]) == 0x3C { // it goes on in the next
			n := int(binary.LittleEndian.Uint16(b[at+2:]))
			if at+4+n > len(b) {
				return
			}
			r.parts = append(r.parts, b[at+4:at+4+n])
			at += 4 + n
		}
		if !each(r) || kind == 0x0A {
			return
		}
	}
}

// oldText reads strings from a record: a letter a byte or two, which may change where the record was cut.
type oldText struct {
	parts [][]byte
	i, at int
	bad   bool
	fonts []int // whether each font's letters stand above the line (1) or below it (-1)
}

func (t *oldText) bytes(n int) []byte {
	var out []byte
	for n > 0 && t.i < len(t.parts) {
		p := t.parts[t.i][t.at:]
		if len(p) == 0 {
			t.i, t.at = t.i+1, 0
			continue
		}
		k := min(n, len(p))
		out = append(out, p[:k]...)
		t.at += k
		n -= k
	}
	if n > 0 {
		t.bad = true
		return make([]byte, len(out)+n)
	}
	return out
}

// pass goes on n bytes.
func (t *oldText) pass(n int) {
	for n > 0 && t.i < len(t.parts) {
		left := len(t.parts[t.i]) - t.at
		if left <= 0 {
			t.i, t.at = t.i+1, 0
			continue
		}
		k := min(n, left)
		t.at, n = t.at+k, n-k
	}
	t.bad = t.bad || n > 0
}

func (t *oldText) u16() int { return int(binary.LittleEndian.Uint16(t.bytes(2))) }

// letters reads n letters, after the byte that says how they're written.
func (t *oldText) letters(n int, wide bool) string {
	var u []uint16
	for n > 0 && t.i < len(t.parts) && !t.bad {
		left := len(t.parts[t.i]) - t.at
		if left <= 0 {
			t.i, t.at = t.i+1, 0
			if t.i < len(t.parts) { // the next stretch says again how its letters are written
				wide = t.bytes(1)[0]&1 != 0
			}
			continue
		}
		if !wide {
			k := min(n, left)
			for _, b := range t.parts[t.i][t.at : t.at+k] {
				u = append(u, uint16(b))
			}
			t.at += k
			n -= k
			continue
		}
		k := min(n, left/2)
		if k == 0 {
			t.bad = true
			break
		}
		for j := range k {
			u = append(u, binary.LittleEndian.Uint16(t.parts[t.i][t.at+j*2:]))
		}
		t.at += k * 2
		n -= k
	}
	return string(utf16.Decode(u))
}

// text reads a string: how many letters it has (in a byte or two), how they're written, then the letters, and which
// fonts they're in.
func (t *oldText) text(countBytes int) string {
	n := 0
	if countBytes == 1 {
		n = int(t.bytes(1)[0])
	} else {
		n = t.u16()
	}
	how := t.bytes(1)[0]
	runs, extra := 0, 0
	if how&8 != 0 {
		runs = t.u16()
	}
	if how&4 != 0 {
		extra = int(int32(binary.LittleEndian.Uint32(t.bytes(4))))
	}
	s := t.letters(n, how&1 != 0)
	if slices.ContainsFunc(t.fonts, func(up int) bool { return up != 0 }) {
		s, runs = t.raised(s, runs), 0
	}
	if skip := runs*4 + extra; skip > 0 && skip < docPartMax {
		t.pass(skip)
	}
	return s
}

// raised is a string whose fonts are read with it: from which letter on each is.
func (t *oldText) raised(s string, runs int) string {
	u := utf16.Encode([]rune(s))
	var b strings.Builder
	at, up, was := 0, 0, 0
	for ; runs >= 0 && !t.bad; runs-- {
		to, next := len(u), 0
		if runs > 0 {
			to = min(max(t.u16(), at), len(u))
			if f := t.u16(); f < len(t.fonts) {
				next = t.fonts[f]
			}
		}
		if to > at {
			b.WriteString(shifted(string(utf16.Decode(u[at:to])), up, was, lastByte(b.String())))
			was = up
		}
		at, up = to, next
	}
	if at < len(u) {
		b.WriteString(string(utf16.Decode(u[at:])))
	}
	return b.String()
}

func (o *oleFile) oldExcel(ctx context.Context) (*docText, error) {
	b, err := o.stream("Workbook")
	if b == nil && err == nil {
		b, err = o.stream("Book")
	}
	if err != nil {
		return nil, err
	}
	if len(b) < 8 || binary.LittleEndian.Uint16(b) != 0x809 {
		return nil, errDocBroken
	}
	if binary.LittleEndian.Uint16(b[4:]) != 0x600 {
		return nil, docCant{is: "an Excel file from before 1997, which Chimera doesn't read", do: "The person can save it as .xlsx"}
	}
	type sheet struct {
		name   string
		at     int
		hidden bool
	}
	var (
		sheets   []sheet
		shared   []string
		all      = true // of the words its cells share, the ones there are
		own      = map[int]cellLook{}
		formats  []cellLook
		fonts    []int
		from1904 bool
		locked   bool
		size     int
	)
	oldRecords(b, 0, func(r oldRecord) bool {
		if ctx.Err() != nil {
			return false
		}
		t := &oldText{parts: r.parts, fonts: fonts}
		p := r.parts[0]
		switch {
		case r.kind == 0x31 && len(p) >= 10 && len(fonts) < 65_536:
			if len(fonts) == 4 { // the fourth has no number
				fonts = append(fonts, 0)
			}
			fonts = append(fonts, map[byte]int{1: 1, 2: -1}[p[8]])
		case r.kind == 0x2F:
			locked = true
			return false
		case r.kind == 0x22 && len(p) >= 2:
			from1904 = p[0] == 1
		case r.kind == 0x85 && len(p) >= 8:
			s := sheet{at: int(binary.LittleEndian.Uint32(p)), hidden: p[4]&3 != 0}
			kind := p[5]
			t.bytes(6)
			s.name = t.text(1)
			if kind == 0 && len(sheets) < 10_000 { // a sheet, not a chart or a macro
				sheets = append(sheets, s)
			}
		case r.kind == 0x41E && len(p) >= 5:
			own[t.u16()] = formatOf(t.text(2))
		case r.kind == 0xE0 && len(p) >= 4:
			id := int(binary.LittleEndian.Uint16(p[2:]))
			f, ok := own[id]
			if !ok {
				f = builtinFormat(id)
			}
			if len(formats) < 100_000 {
				formats = append(formats, f)
			}
		case r.kind == 0xFC && len(p) >= 8:
			t.bytes(4)
			n := int(binary.LittleEndian.Uint32(t.bytes(4)))
			for i := 0; i < n && !t.bad && t.i < len(t.parts); i++ {
				if size > sheetWordsMax {
					all = false
					break
				}
				s := t.text(2)
				size += len(s) + 16
				shared = append(shared, s)
			}
		}
		return true
	})
	if locked {
		return nil, errDocLocked
	}
	if len(sheets) == 0 {
		return nil, errDocBroken
	}
	out := &docLines{as: readAsFrom(ctx)}
	left := len(b) // what's still to go through: no more than there is, also where sheets begin in each other
	for i, s := range sheets {
		if out.full || ctx.Err() != nil {
			break
		}
		o := newSheet(out, i+1, len(sheets), s.name, s.hidden)
		rows := map[int][]sheetCell{}
		waits := [2]int{-1, -1} // a formula whose result, words, comes in the next record
		cells := 0
		put := func(row, col int, text string) {
			rows[row] = append(rows[row], sheetCell{col, text})
			cells++
		}
		number := func(xf int, n float64) string {
			f := cellLook{}
			if xf >= 0 && xf < len(formats) {
				f = formats[xf]
			}
			return f.says(plainNumber(n), from1904, out.as != nil)
		}
		oldRecords(b, s.at, func(r oldRecord) bool {
			p := r.parts[0]
			for _, p := range r.parts {
				left -= 4 + len(p)
			}
			if left < 0 || cells > sheetCellsMax || ctx.Err() != nil {
				return false
			}
			u16 := func(at int) int { return int(binary.LittleEndian.Uint16(p[at:])) }
			if r.kind == 0x207 && waits[0] >= 0 {
				put(waits[0], waits[1], (&oldText{parts: r.parts}).text(2))
				waits[0] = -1
				return true
			}
			if len(p) < 6 {
				return true
			}
			row, col, xf := u16(0), u16(2), u16(4)
			switch {
			case r.kind == 0xFD && len(p) >= 10:
				if k := int(binary.LittleEndian.Uint32(p[6:])); k < len(shared) {
					put(row, col, shared[k])
				} else if !all {
					put(row, col, wordsPastMax)
				}
			case r.kind == 0x203 && len(p) >= 14:
				put(row, col, number(xf, math.Float64frombits(binary.LittleEndian.Uint64(p[6:]))))
			case r.kind == 0x27E && len(p) >= 10:
				put(row, col, number(xf, oldNumber(binary.LittleEndian.Uint32(p[6:]))))
			case r.kind == 0xBD: // several numbers beside each other
				for at := 4; at+6 <= len(p)-2; at += 6 {
					put(row, col, number(u16(at), oldNumber(binary.LittleEndian.Uint32(p[at+2:]))))
					col++
				}
			case r.kind == 0x204 && len(p) >= 9:
				t := &oldText{parts: r.parts}
				t.bytes(6)
				put(row, col, t.text(2))
			case r.kind == 0x205 && len(p) >= 8 && p[7] == 0:
				put(row, col, map[bool]string{true: "TRUE", false: "FALSE"}[p[6] != 0])
			case r.kind == 0x06 && len(p) >= 14:
				o.formula(row+1, col, "", false)
				if u16(12) != 0xFFFF {
					put(row, col, number(xf, math.Float64frombits(binary.LittleEndian.Uint64(p[6:]))))
				} else if p[6] == 0 {
					waits = [2]int{row, col}
				} else if p[6] == 1 {
					put(row, col, map[bool]string{true: "TRUE", false: "FALSE"}[p[8] != 0])
				} else if p[6] == 2 {
					put(row, col, "#ERROR")
				}
			}
			return true
		})
		order := make([]int, 0, len(rows))
		for n := range rows {
			order = append(order, n)
		}
		slices.Sort(order)
		for _, n := range order {
			o.row(n+1, rows[n])
		}
		o.end()
		out.full = out.full || cells > sheetCellsMax
	}
	t := out.text(fmt.Sprintf("an old Excel file %s, each row a line of CSV", ofParts(len(sheets), "sheet", "sheets")))
	t.cut = t.cut || !all
	return t, nil
}

// oldNumber is a number packed in four bytes: a whole one or the front of one with a point, and maybe a hundred
// times what it stands for.
func oldNumber(v uint32) float64 {
	n := math.Float64frombits(uint64(v&^3) << 32)
	if v&2 != 0 {
		n = float64(int32(v) >> 2)
	}
	if v&1 != 0 {
		n /= 100
	}
	return n
}
