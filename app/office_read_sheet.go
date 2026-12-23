package main

// An Excel file's sheets as rows: each row a line of CSV, in its place, so the fourth line under a sheet's name is
// its fourth row. A formula gives the result Excel kept, and is named under the sheet; a date, a time and a
// percentage read as they do on the sheet, a number without the zeros and marks it's dressed up with.

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sheetGap      = 40        // more empty cells in a row than this, and the rest are named by their place
	sheetFormulas = 20        // formulas named under a sheet
	sheetColsMax  = 16_384    // XFD, the last column there is
	sheetRowsMax  = 1_048_576 // and the last row
	sheetCellsMax = 3_000_000 // cells of a file that's converted
	sheetWordsMax = 64 << 20  // and their words: a file keeps the same ones once for all its cells
	sheetLineMax  = 1 << 20   // a row's line for a model
)

// wordsPastMax stands in a cell whose words are past the most a file's cells may share.
const wordsPastMax = "[more words than are read here]"

// sheetCell is a cell with something in it: its column from 0, and what it says.
type sheetCell struct {
	col  int
	text string
}

// sheetOut writes a sheet's rows, one after the other.
type sheetOut struct {
	out      *docLines
	head     int // the line its name is on
	name     string
	last     int // the last row written, from 1
	cols     int // the last column used
	formulas []string
	more     int // formulas past those
	bare     int // formulas with no result kept: they stand as they are
}

func newSheet(out *docLines, n, of int, name string, hidden bool) *sheetOut {
	name = shortLine(docWord(name), 100)
	if out.as != nil {
		out.as.sheets = append(out.as.sheets, cellSheet{name: name, hidden: hidden})
	}
	s := &sheetOut{out: out, head: len(out.lines), name: fmt.Sprintf("sheet %d of %d: %s", n, of, name)}
	if hidden {
		s.name += " (hidden)"
	}
	out.section("sheet "+name, s.name)
	return s
}

// row writes one row; the ones left out before it were empty.
func (s *sheetOut) row(n int, cells []sheetCell) {
	cells = slices.DeleteFunc(cells, func(c sheetCell) bool { return c.text == "" })
	if len(cells) == 0 || n > sheetRowsMax {
		return
	}
	slices.SortStableFunc(cells, func(a, b sheetCell) int { return a.col - b.col })
	if as := s.out.as; as != nil {
		k := len(as.sheets) - 1
		as.sheets[k].rows = append(as.sheets[k].rows, cellRow{n, slices.Clone(cells)})
		for _, c := range cells {
			as.words += len(c.text)
		}
		if as.cells += len(cells); as.cells > sheetCellsMax || as.words > sheetWordsMax {
			s.out.full = true
		}
		return
	}
	switch gap := n - s.last - 1; {
	case gap == 1:
		s.out.add(fmt.Sprintf("[row %d is empty]", n-1))
	case gap > 1:
		s.out.add(fmt.Sprintf("[rows %d to %d are empty]", s.last+1, n-1))
	}
	var b strings.Builder
	at, placed := 0, false
	for i, c := range cells {
		if c.col >= sheetColsMax {
			break
		}
		if placed = placed || c.col-at > sheetGap; placed {
			fmt.Fprintf(&b, " %s=%s", cellName(n, c.col), csvField(c.text))
		} else {
			for ; at < c.col; at++ {
				b.WriteByte(',')
			}
			b.WriteString(csvField(c.text))
		}
		if i == len(cells)-1 {
			s.cols = max(s.cols, c.col+1)
		} else if b.Len() > sheetLineMax {
			b.WriteString(" [the rest of this row is left out]")
			break
		}
	}
	s.out.add(b.String())
	s.last = max(s.last, n)
}

// alike says that the next n rows are as the last one was.
func (s *sheetOut) alike(n int) {
	s.out.add(fmt.Sprintf("[rows %d to %d are the same as row %d]", s.last+1, s.last+n, s.last))
	s.last += n
}

// cellSheet is a sheet as it is: its rows that have something in them.
type cellSheet struct {
	name   string
	hidden bool
	rows   []cellRow
}

type cellRow struct {
	n     int // from 1
	cells []sheetCell
}

func (s *sheetOut) formula(n, col int, f string, bare bool) {
	if s.out.as != nil {
		s.out.as.exact = true
	}
	if bare {
		s.bare++
	}
	if f == "" || len(s.formulas) >= sheetFormulas {
		s.more++
		return
	}
	s.formulas = append(s.formulas, cellName(n, col)+" ="+shortLine(docWord(f), 160))
}

// end says how much there was, on the line of the sheet's name, and which cells are formulas.
func (s *sheetOut) end() {
	if s.head >= len(s.out.lines) {
		return
	}
	size := "empty"
	if s.last > 0 {
		size = countOf(s.last, "row", "rows")
		if s.cols > 1 {
			size += ", columns A to " + colName(s.cols-1)
		}
	}
	s.out.lines[s.head] = "--- " + s.name + ", " + size + " ---"
	if n := len(s.formulas) + s.more; n > 0 {
		l := "[" + countOf(n, "formula", "formulas") + ": " + strings.Join(s.formulas, ", ")
		if s.more > 0 && len(s.formulas) > 0 {
			l += fmt.Sprintf(" and %s more", fmtNum(s.more))
		}
		if s.bare > 0 {
			l += fmt.Sprintf(". %s no result in the file, so it stands above as it is", map[bool]string{true: "It has", false: fmtNum(s.bare) + " of them have"}[n == 1])
			if n > 1 {
				l = strings.TrimSuffix(l, "it stands above as it is") + "they stand above as they are"
			}
		}
		s.out.add(l + "]")
	}
}

// csvField is a cell as a line of CSV has it, on one line.
func csvField(s string) string {
	s = strings.TrimSpace(docWord(s))
	if strings.ContainsAny(s, "\n\r\t") {
		s = strings.Join(strings.Fields(s), " ")
	}
	if strings.ContainsAny(s, ",\"") {
		s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// colName is a column's letters: 0 is A, 26 is AA.
func colName(c int) string {
	var b []byte
	for c++; c > 0; c = (c - 1) / 26 {
		b = append([]byte{byte('A' + (c-1)%26)}, b...)
	}
	return string(b)
}

func cellName(row, col int) string { return colName(col) + strconv.Itoa(row) }

// cellPlace is a cell's row and column (from 1 and from 0) from its name, "B7": 0, -1 for what isn't one.
func cellPlace(ref string) (row, col int) {
	i := 0
	for ; i < len(ref) && i < 4; i++ {
		c := ref[i] &^ 0x20
		if c < 'A' || c > 'Z' {
			break
		}
		col = col*26 + int(c-'A') + 1
	}
	n, err := strconv.Atoi(ref[i:])
	if i == 0 || err != nil || n < 1 {
		return 0, -1
	}
	return n, col - 1
}

// ---------- how a number shows ----------

type cellKind byte

const (
	cellPlain cellKind = iota
	cellDate
	cellTime
	cellBoth
	cellElapsed // hours that go past a day: [h]:mm
	cellPercent
)

type cellFormat struct{ kind cellKind }

// cellLook is a cell's own format. zeros: one that only fills a number up with zeros, as a ZIP code's 00000 does, each
// place for a digit a 0 byte and the rest as it shows.
type cellLook struct {
	cellFormat
	zeros string
}

// builtinFormat is what Excel's own number formats, known by number alone, make of a number.
func builtinFormat(id int) cellLook {
	kind := cellPlain
	switch {
	case id == 9, id == 10:
		kind = cellPercent
	case id >= 14 && id <= 17, id >= 27 && id <= 31, id == 34, id == 35, id == 36, id >= 50 && id <= 54, id >= 57 && id <= 58:
		kind = cellDate
	case id >= 18 && id <= 21, id == 32, id == 33, id == 45, id == 47, id == 55, id == 56:
		kind = cellTime
	case id == 22:
		kind = cellBoth
	case id == 46:
		kind = cellElapsed
	}
	return cellLook{cellFormat: cellFormat{kind}}
}

// formatOf is what a number format written out makes of a number: "yyyy-mm-dd" a date, "0.0%" a percentage.
func formatOf(code string) cellLook {
	look := func(k cellKind) cellLook { return cellLook{cellFormat: cellFormat{k}} }
	var b, zeros strings.Builder
	elapsed := false
	for i := 0; i < len(code); i++ {
		switch c := code[i]; c {
		case '"': // words of its own
			for i++; i < len(code) && code[i] != '"'; i++ {
				zeros.WriteByte(code[i])
			}
		case '\\':
			if i++; i < len(code) {
				zeros.WriteByte(code[i])
			}
		case '_', '*':
			i++
		case '[': // a colour, a language, a condition, or hours that go on past a day
			j := strings.IndexByte(code[i:], ']')
			if j < 0 {
				i = len(code)
				break
			}
			if in := strings.ToLower(code[i+1 : i+j]); in != "" && strings.Trim(in, "hms") == "" {
				elapsed = true
			}
			i += j
		case ';': // what follows is for negative numbers
			i = len(code)
		default:
			if b.WriteByte(c); c == '0' {
				c = 0
			}
			zeros.WriteByte(c)
		}
	}
	s := strings.ToLower(b.String())
	if strings.Trim(s, "0- /()") == "" && strings.Count(s, "0") > 1 && len(code) < 100 {
		return cellLook{zeros: zeros.String()}
	}
	if strings.Contains(s, "general") {
		return cellLook{}
	}
	if strings.Contains(s, "%") {
		return look(cellPercent)
	}
	if elapsed {
		return look(cellElapsed)
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "am/pm", "h"), "a/p", "h")
	day := strings.ContainsAny(s, "yd")
	clock := strings.ContainsAny(s, "hs")
	switch {
	case day && clock:
		return look(cellBoth)
	case day, !clock && strings.Contains(s, "m"):
		return look(cellDate)
	case clock:
		return look(cellTime)
	}
	return cellLook{}
}

// filledMark begins a cell that's a number the sheet shows filled up with zeros, for one that goes into a sheet again:
// there it's a number too, in that format, or a column's sum would leave it out (filledCell).
const filledMark = "\x01"

// says is a cell's number as the sheet shows it. all: a percentage with every digit it has, and a number that's filled up
// marked as one, for one that goes into a sheet again.
func (l cellLook) says(v string, from1904, all bool) string {
	if percent := all && l.kind == cellPercent; percent || l.zeros != "" {
		switch n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); {
		case err != nil || math.IsNaN(n) || math.IsInf(n, 0):
		case percent:
			return plainNumber(n*100) + "%"
		case n == math.Trunc(n) && math.Abs(n) < 1e15:
			if all && n >= 0 {
				return filledMark + filledUp(n, l.zeros)
			}
			return filledUp(n, l.zeros)
		}
	}
	return numberText(v, l.cellFormat, from1904)
}

// filledUp puts a whole number into a format of zeros: 2139 in 00000 is 02139, 78051120 in 000-00-0000 is 078-05-1120.
func filledUp(n float64, zeros string) string {
	digits := strconv.FormatInt(int64(math.Abs(n)), 10)
	places := strings.Count(zeros, "\x00")
	digits = strings.Repeat("0", max(places-len(digits), 0)) + digits
	var b strings.Builder
	if n < 0 {
		b.WriteByte('-')
	}
	for i := 0; i < len(zeros); i++ {
		if zeros[i] != 0 {
			b.WriteByte(zeros[i])
			continue
		}
		k := len(digits) - places + 1 // the first place takes all that are more
		b.WriteString(digits[:k])
		digits, places = digits[k:], places-1
	}
	return b.String()
}

// numberText is a cell's number as the sheet shows it. from1904: the workbook counts its days from 1904, as
// Excel on old Macs did.
func numberText(v string, f cellFormat, from1904 bool) string {
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return v
	}
	switch f.kind {
	case cellPercent:
		return plainNumber(math.Round(n*1e6)/1e4) + "%"
	case cellElapsed:
		if n >= 0 && n < 1e6 {
			secs := int64(math.Round(n * 86400))
			s := fmt.Sprintf("%d:%02d", secs/3600, secs/60%60)
			if secs%60 != 0 {
				s += fmt.Sprintf(":%02d", secs%60)
			}
			return s
		}
	case cellDate, cellTime, cellBoth:
		if n < 0 || n >= 2_958_466 { // past the year 9999
			break
		}
		days := math.Floor(n)
		secs := int64(math.Round((n - days) * 86400))
		start := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if from1904 {
			start = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		} else if n < 60 { // Excel has a February 29, 1900, that never was
			start = start.AddDate(0, 0, 1)
		}
		t := start.AddDate(0, 0, int(days)).Add(time.Duration(secs) * time.Second)
		clock := t.Format("15:04")
		if t.Second() != 0 {
			clock = t.Format("15:04:05")
		}
		switch {
		case f.kind == cellTime && n < 1:
			return clock
		case f.kind == cellDate, f.kind == cellBoth && secs == 0:
			return t.Format("2006-01-02")
		}
		return t.Format("2006-01-02 ") + clock
	}
	return plainNumber(n)
}

// plainNumber is a number with the fifteen digits a sheet counts with, and no more: 0.3, not 0.30000000000000004.
func plainNumber(n float64) string {
	if r, err := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64); err == nil {
		n = r
	}
	if a := math.Abs(n); a != 0 && (a < 1e-9 || a >= 1e16) {
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// ---------- the workbook ----------

type excelReader struct {
	ctx      context.Context
	z        *docZip
	out      *docLines
	words    []string // the words its cells share
	short    bool     // and there are more
	lost     string   // what stands in a cell whose words weren't read
	formats  []cellLook
	from1904 bool
}

func (z *docZip) excelWords(ctx context.Context, main string) (*docText, error) {
	r := &excelReader{ctx: ctx, z: z, out: &docLines{as: readAsFrom(ctx)}}
	rels := z.rels(main)
	d, err := z.xml(main)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errDocBroken
	}
	type sheet struct {
		name, part string
		hidden     bool
	}
	var sheets []sheet
	for len(sheets) < 10_000 {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "workbookPr":
			v := strings.ToLower(attr(e, "date1904"))
			r.from1904 = v == "1" || v == "true"
		case "sheet":
			s := sheet{name: attr(e, "name"), hidden: strings.Contains(strings.ToLower(attr(e, "state")), "hidden")}
			if l := rels[relAttr(e, "id")]; !l.Out {
				s.part = l.To
				if l.Kind == "chartsheet" {
					s.name += " (a chart)"
				}
			}
			sheets = append(sheets, s)
		}
	}
	if len(sheets) == 0 {
		return nil, errDocBroken
	}
	var broke error
	got := false // some rows
	if d, err := z.xml(firstNonEmpty(relOf(rels, "sharedStrings"), "xl/sharedStrings.xml")); err != nil {
		return nil, err
	} else if d != nil {
		if broke = r.readShared(d); broke != nil {
			r.lost = "[its words can't be read: the file is damaged]"
		} else if r.short {
			r.lost = wordsPastMax
		}
	}
	if d, _ := z.xml(firstNonEmpty(relOf(rels, "styles"), "xl/styles.xml")); d != nil {
		r.readFormats(d)
	}
	read := map[string]bool{}
	for i, s := range sheets {
		o := newSheet(r.out, i+1, len(sheets), s.name, s.hidden)
		if s.part == "" || read[partKey(s.part)] { // each has a part of its own
			o.end()
			continue
		}
		read[partKey(s.part)] = true
		d, err := z.xml(s.part)
		if err != nil {
			return nil, err
		}
		if d != nil {
			if err := r.sheet(d, o); err != nil {
				broke = err
				r.out.broken(ctx)
			}
			got = got || o.last > 0
		}
		o.end()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.out.full {
			break
		}
	}
	if broke != nil && !got {
		return nil, broke
	}
	t := r.out.text("an Excel file " + ofParts(len(sheets), "sheet", "sheets") + ", each row a line of CSV")
	t.cut = t.cut || r.short
	return t, nil
}

// readShared reads the words the cells share: a cell only has their number.
func (r *excelReader) readShared(d *docXML) error {
	var b strings.Builder
	size, in, up, was := 0, false, 0, 0
	for n := 0; size < sheetWordsMax; n++ {
		if n%4096 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		t, err := d.RawToken()
		if err != nil {
			return xmlEnd(err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "si":
				b.Reset()
				up, was = 0, 0
			case "r": // a stretch that looks alike
				up, was = 0, up
			case "vertAlign":
				up = vertAligns[attr(e, "val")]
			case "t":
				in = true
			case "rPh": // how it's read aloud
				if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			}
		case xml.CharData:
			if in {
				b.WriteString(shifted(string(e), up, was, lastByte(b.String())))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				in = false
			case "si":
				s := excelText(b.String())
				size += len(s) + 16
				r.words = append(r.words, s)
			}
		}
	}
	r.short = true
	return nil
}

// excelText is a cell's words with the marks it writes characters with that XML can't hold (_x000D_).
func excelText(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], "_x") && i+7 <= len(s) && s[i+6] == '_' {
			if n, err := strconv.ParseUint(s[i+2:i+6], 16, 32); err == nil {
				b.WriteRune(rune(n))
				i += 6
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// readFormats reads how each kind of cell shows its number.
func (r *excelReader) readFormats(d *docXML) {
	own := map[int]cellLook{}
	in := false
	for {
		t, err := d.RawToken()
		if err != nil {
			return
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "numFmt":
				if id, err := strconv.Atoi(attr(e, "numFmtId")); err == nil && len(own) < 10_000 {
					own[id] = formatOf(attr(e, "formatCode"))
				}
			case "cellXfs":
				in = true
			case "xf":
				if in && len(r.formats) < 100_000 {
					id, _ := strconv.Atoi(attr(e, "numFmtId"))
					f, ok := own[id]
					if !ok {
						f = builtinFormat(id)
					}
					r.formats = append(r.formats, f)
				}
			}
		case xml.EndElement:
			if e.Name.Local == "cellXfs" {
				return
			}
		}
	}
}

func (r *excelReader) sheet(d *docXML, o *sheetOut) error {
	var (
		cells     []sheetCell
		row, col  int
		kind      string // the cell's
		format    cellLook
		up, was   int // where a stretch of its own words stands
		v, f      strings.Builder
		into      *strings.Builder
		isFormula bool
	)
	for n := 0; ; n++ {
		if n%4096 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		t, err := d.RawToken()
		if err != nil {
			o.row(row, cells)
			return xmlEnd(err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "row":
				row++
				if n, err := strconv.Atoi(attr(e, "r")); err == nil && n > 0 {
					row = n
				}
				cells, col = cells[:0], -1
			case "c":
				col++
				if _, c := cellPlace(attr(e, "r")); c >= 0 {
					col = c
				}
				kind, format, isFormula, up, was = attr(e, "t"), cellLook{}, false, 0, 0
				if s, err := strconv.Atoi(attr(e, "s")); err == nil && s >= 0 && s < len(r.formats) {
					format = r.formats[s]
				}
				v.Reset()
				f.Reset()
			case "v", "t":
				into = &v
			case "r":
				up, was = 0, up
			case "vertAlign":
				up = vertAligns[attr(e, "val")]
			case "f":
				into, isFormula = &f, true
			case "rPh":
				if err := skipElement(d); err != nil {
					return xmlEnd(err)
				}
			}
		case xml.CharData:
			switch {
			case into == nil || into.Len() >= 1<<20:
			case up == 0:
				into.Write(e)
			default:
				into.WriteString(shifted(string(e), up, was, lastByte(into.String())))
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "v", "t", "f":
				into = nil
			case "c":
				text := v.String()
				switch kind {
				case "s":
					i, err := strconv.Atoi(strings.TrimSpace(text))
					if text = ""; err == nil && i >= 0 {
						if text = r.lost; i < len(r.words) {
							text = r.words[i]
						}
					}
				case "b":
					if text != "" {
						text = map[bool]string{true: "TRUE", false: "FALSE"}[strings.TrimSpace(text) == "1"]
					}
				case "str", "inlineStr":
					text = excelText(text)
				case "e", "d":
				default:
					if text != "" {
						text = format.says(text, r.from1904, r.out.as != nil)
					}
				}
				if isFormula {
					bare := text == "" && kind != "str"
					o.formula(row, col, f.String(), bare && f.Len() > 0)
					if bare && f.Len() > 0 {
						text = "=" + f.String()
					}
				}
				if text != "" && col < sheetColsMax && len(cells) < sheetColsMax {
					cells = append(cells, sheetCell{col, text})
				}
			case "row":
				o.row(row, cells)
				cells = cells[:0]
				if r.out.full {
					return nil
				}
			case "sheetData":
				return nil
			}
		}
	}
}
