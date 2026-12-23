package main

// A PowerPoint from Markdown: a line "# Title" starts each slide, and what follows is on it: points, words, a table,
// pictures beside them, and "Notes:" for the speaker. Plain and white, its titles and points in PowerPoint's own
// places for them, so a theme or a template goes over all of it at once. Words that don't fit are set smaller, and
// past that go on on a slide of their own.

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	emuIn        = 914_400
	slideWide    = 12_192_000 // 13.33 by 7.5 inches
	slideHigh    = 6_858_000
	slideSide    = 640_080 // the margin at its sides
	slideTop     = 1_524_000
	slideBottom  = 420_000
	slideSmall   = 12 // points: words go no smaller
	slidesMax    = 500
	slideTableAt = 40 // rows of a table on one slide, at most
)

// madeSlide is a slide to make.
type madeSlide struct {
	title  []mdRun
	body   []mdPiece
	tables []mdPiece
	pics   []mdRun
	notes  []string
}

var (
	slideReadRe  = regexp.MustCompile(`(?m)^--- slide \d+ of \d+(?: \(hidden\))? ---$`)
	slideNotesRe = regexp.MustCompile(`(?i)^(?:speaker )?notes?:\s*(.*)$`)
)

// slidesIn cuts what was written into slides.
func slidesIn(content string) []madeSlide {
	blocks := parseMarkdown(slideReadRe.ReplaceAllString(strings.ReplaceAll(content, "\r\n", "\n"), "<!-- pagebreak -->"))
	ones, twos, after := 0, 0, 0
	for _, b := range blocks {
		if b.kind == mdHeading && b.level == 1 {
			ones++
			after = twos // the ## lines before it
		} else if b.kind == mdHeading && b.level == 2 {
			twos++
		}
	}
	starts := 1                                         // headings of this size, and bigger, start a slide
	if twos > 0 && ones < 2 || twos > 2 && after == 0 { // one # line, or a few at its top, and a ## line for every slide
		starts = 2
	}
	var out []madeSlide
	fresh := true // the next words start a slide
	at := func() *madeSlide {
		if fresh || len(out) == 0 {
			out, fresh = append(out, madeSlide{}), false
		}
		return &out[len(out)-1]
	}
	notes := false
	for _, b := range blocks {
		if b.kind == mdHeading && b.level <= starts {
			if s := len(out) - 1; fresh || s < 0 || len(out[s].title) > 0 || !out[s].bare() {
				fresh = true
			}
			at().title = b.runs
			notes = false
			continue
		}
		if b.kind == mdRule || b.kind == mdPageBreak {
			fresh, notes = true, false
			continue
		}
		words := plainRuns(b.runs)
		if m := slideNotesRe.FindStringSubmatch(words); m != nil && (b.kind == mdPara || b.kind == mdHeading) && len(out) > 0 && !fresh {
			notes = true
			if m[1] != "" {
				at().notes = append(at().notes, m[1])
			}
			continue
		}
		s := at()
		if notes {
			if words != "" {
				s.notes = append(s.notes, words)
			}
			continue
		}
		var rest []mdRun
		for _, r := range b.runs {
			if r.pic != "" {
				s.pics = append(s.pics, r)
			} else {
				rest = append(rest, r)
			}
		}
		if len(rest) != len(b.runs) {
			b.runs = joinRuns(rest)
			for len(b.runs) > 0 && b.runs[0].brk {
				b.runs = b.runs[1:]
			}
			if plainRuns(b.runs) == "" {
				continue
			}
		}
		if b.kind == mdTable {
			s.tables = append(s.tables, b)
		} else {
			s.body = append(s.body, b)
		}
	}
	return realTitles(out)
}

var (
	slideNumRe   = regexp.MustCompile(`(?i)^slide (\d{1,3}) *(?:[:.)–—-] *|$)`)
	slideTitleRe = regexp.MustCompile(`(?i)^(?:the )?title(?: slide)?:?$`)
)

// realTitles gives a deck its real titles: told that "# Title" starts a slide, small models write just that, with the
// deck's own name under it, and others count them: "Slide 2: Prices".
func realTitles(slides []madeSlide) []madeSlide {
	for i := range slides {
		s := &slides[i]
		t := plainRuns(s.title)
		if m := slideNumRe.FindStringSubmatch(t); m != nil && (m[1] == strconv.Itoa(i+1) || m[1] == strconv.Itoa(i)) { // or not counting the first
			if t = strings.TrimSpace(t[len(m[0]):]); t != "" {
				s.title = []mdRun{{text: t}}
			} else if len(s.body) > 0 && s.body[0].kind == mdHeading {
				s.title, s.body = s.body[0].runs, s.body[1:]
			}
		}
		if !slideTitleRe.MatchString(t) || i > 0 {
			continue
		}
		if len(s.body) > 0 && (s.body[0].kind == mdHeading || s.body[0].kind == mdPara && s.body[0].quote == 0) {
			first := s.body[0]
			s.title, s.body = first.runs, s.body[1:]
			if at := slices.IndexFunc(first.runs, func(r mdRun) bool { return r.brk }); at > 0 { // its first line, and the rest under it
				rest := slices.Clone(first.runs[at:])
				rest[0].brk = false
				s.title = first.runs[:at]
				first.runs = rest
				s.body = append([]mdPiece{first}, s.body...)
			}
		} else if len(slides) > 1 && len(s.body)+len(s.tables)+len(s.pics)+len(s.notes) == 0 {
			return realTitles(slides[1:])
		}
	}
	return slides
}

func (s *madeSlide) bare() bool {
	return len(s.title) == 0 && len(s.body) == 0 && len(s.tables) == 0 && len(s.pics) == 0
}

type slideMaker struct {
	*docMaker
	pack  docPack
	pics  map[*docPic]string // each picture's part
	media int
	noted int // slides with notes
}

func (m *docMaker) slideDocument(content string) (*madeDoc, error) {
	slides := slidesIn(content)
	if len(slides) == 0 {
		return nil, errors.New("there are no slides in it: a line \"# Title\" starts each one")
	}
	if len(slides) > slidesMax {
		return nil, fmt.Errorf("that's %d slides, over the %d one file made here can have", len(slides), slidesMax)
	}
	s := &slideMaker{docMaker: m, pics: map[*docPic]string{}}
	var root, rels relsPart
	root.add("officeDocument", "ppt/presentation.xml", false)
	s.pack.props(&root, plainRuns(slides[0].title))
	s.pack.parts = append([]docPart{{"_rels/.rels", []byte(xmlHead + root.xml())}}, s.pack.parts...)
	const kind = "application/vnd.openxmlformats-officedocument.presentationml."
	master := rels.add("slideMaster", "slideMasters/slideMaster1.xml", false)
	rels.add("theme", "theme/theme1.xml", false)
	var ids strings.Builder
	n, tables, pics := 0, 0, 0
	add := func(x madeSlide, first bool) error {
		if err := tooBigTables(x.tables, "PowerPoint", 75, slidesMax*slideTableAt/2); err != nil {
			return err
		}
		for _, part := range s.parts(x, first) {
			if n++; n > slidesMax {
				return fmt.Errorf("it would take more than the %d slides one file made here can have", slidesMax)
			}
			name := fmt.Sprintf("slides/slide%d.xml", n)
			body, prels := s.slide(part, n)
			if part.notes != nil {
				s.noted++
				prels.add("notesSlide", fmt.Sprintf("../notesSlides/notesSlide%d.xml", s.noted), false)
				s.pack.put(fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", s.noted), kind+"notesSlide+xml", slideNotes(part.notes))
				var nrels relsPart
				nrels.add("notesMaster", "../notesMasters/notesMaster1.xml", false)
				nrels.add("slide", "../"+name, false)
				s.pack.put(fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", s.noted), "", nrels.xml())
			}
			s.pack.put("ppt/"+name, kind+"slide+xml", body)
			s.pack.put(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), "", prels.xml())
			fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="%s"/>`, 255+n, rels.add("slide", name, false))
		}
		return nil
	}
	for i, x := range slides {
		tables += len(x.tables)
		pics += len(x.pics)
		if err := add(x, i == 0 && len(slides) > 1); err != nil {
			return nil, err
		}
	}
	notesList := ""
	if s.noted > 0 {
		id := rels.add("notesMaster", "notesMasters/notesMaster1.xml", false)
		notesList = `<p:notesMasterIdLst><p:notesMasterId r:id="` + id + `"/></p:notesMasterIdLst>`
		s.pack.put("ppt/notesMasters/notesMaster1.xml", kind+"notesMaster+xml", slideNotesMaster)
		var nrels relsPart
		nrels.add("theme", "../theme/theme2.xml", false)
		s.pack.put("ppt/notesMasters/_rels/notesMaster1.xml.rels", "", nrels.xml())
		s.pack.put("ppt/theme/theme2.xml", "application/vnd.openxmlformats-officedocument.theme+xml", slideTheme)
	}
	s.pack.put("ppt/presentation.xml", kind+"presentation.main+xml", `<p:presentation `+slideXMLNames+`><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="`+master+`"/></p:sldMasterIdLst>`+notesList+
		`<p:sldIdLst>`+ids.String()+`</p:sldIdLst><p:sldSz cx="12192000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`)
	s.pack.put("ppt/_rels/presentation.xml.rels", "", rels.xml())
	s.pack.put("ppt/theme/theme1.xml", "application/vnd.openxmlformats-officedocument.theme+xml", slideTheme)
	s.pack.put("ppt/slideMasters/slideMaster1.xml", kind+"slideMaster+xml", slideMaster)
	var mrels relsPart
	for i := range slideLayouts {
		mrels.add("slideLayout", fmt.Sprintf("../slideLayouts/slideLayout%d.xml", i+1), false)
		s.pack.put(fmt.Sprintf("ppt/slideLayouts/slideLayout%d.xml", i+1), kind+"slideLayout+xml", slideLayouts[i])
		var lrels relsPart
		lrels.add("slideMaster", "../slideMasters/slideMaster1.xml", false)
		s.pack.put(fmt.Sprintf("ppt/slideLayouts/_rels/slideLayout%d.xml.rels", i+1), "", lrels.xml())
	}
	mrels.add("theme", "../theme/theme1.xml", false)
	s.pack.put("ppt/slideMasters/_rels/slideMaster1.xml.rels", "", mrels.xml())
	data, err := s.pack.done()
	if err != nil {
		return nil, err
	}
	d := &madeDoc{data: data, is: "a PowerPoint of " + countOf(n, "slide", "slides")}
	if n > len(slides) {
		m.note(fmt.Sprintf("%s more words than a slide holds, so %s on on the next: fewer words a slide read better", countOf(n-len(slides), "slide had", "slides had"), map[bool]string{true: "it goes", false: "they go"}[n-len(slides) == 1]))
	}
	return d, nil
}

// slidePage is a slide as it's laid out.
type slidePage struct {
	madeSlide
	first bool // the deck's title slide
	size  int  // the size of its words, in points
	pic   []*docPic
	names []string // what each picture shows
}

// parts lays a slide out, on more than one when its words don't fit on it.
func (s *slideMaker) parts(x madeSlide, first bool) []slidePage {
	p := slidePage{madeSlide: x}
	for _, r := range x.pics {
		if pic := s.picture(r); pic != nil {
			p.pic, p.names = append(p.pic, pic), append(p.names, r.text)
		} else if r.text != "" { // what it would have shown
			p.body = append(p.body, mdPiece{kind: mdPara, runs: []mdRun{{text: "[" + r.text + "]", italic: true}}})
		}
	}
	short := 0
	for _, b := range p.body {
		short += utf8.RuneCountInString(plainRuns(b.runs))
	}
	if first && len(p.title) > 0 && len(p.tables) == 0 && len(p.pic) == 0 && len(p.body) <= 4 && short <= 240 {
		p.first = true
		return []slidePage{p}
	}
	// The tables that don't go with the words, and rows past what a slide shows, have slides of their own.
	var out []slidePage
	tables := p.tables
	p.tables = nil
	if len(p.body) > 0 || len(p.pic) > 0 || len(tables) == 0 {
		out = append(out, s.wordsFit(p)...)
	}
	for i, t := range tables {
		for from := 1; from == 1 || from < len(t.rows); from += slideTableAt / 2 {
			part := t
			part.rows = append([][][]mdRun{t.rows[0]}, t.rows[min(from, len(t.rows)):min(from+slideTableAt/2, len(t.rows))]...)
			if i == 0 && from == 1 && len(out) == 1 && len(p.pic) == 0 && len(part.rows) <= 9 && s.lines(p.body, 18, slideWide-2*slideSide)*27 < 150 {
				out[0].tables, out[0].size = []mdPiece{part}, min(out[0].size, 18)
				continue
			}
			page := slidePage{madeSlide: madeSlide{title: p.title, tables: []mdPiece{part}}, size: 16}
			out = append(out, page)
		}
	}
	for i := range out {
		out[i].notes = nil
	}
	out[0].notes = p.notes // a slide that's only a table has some too
	return out
}

// lines is about how many lines some words take at a size, in a box so wide.
func (s *slideMaker) lines(body []mdPiece, size, wide int) int {
	n := 0
	for _, b := range body {
		room := float64(wide)/emuIn*72 - float64(27*(b.level+1))
		letters := max(room/(float64(size)*0.5), 8)
		if b.kind == mdCode {
			n += len(b.code)
			continue
		}
		at := 0
		for _, r := range b.runs {
			if r.brk {
				n += int(math.Ceil(float64(at) / letters))
				at = 0
				continue
			}
			at += utf8.RuneCountInString(r.text)
		}
		n += max(int(math.Ceil(float64(at)/letters)), 1)
	}
	return n
}

// wordsFit finds the size at which a slide's words fit, and parts them where none does.
func (s *slideMaker) wordsFit(p slidePage) []slidePage {
	wide := slideWide - 2*slideSide
	if len(p.pic) > 0 {
		wide /= 2
	}
	high := float64(slideHigh-slideTop-slideBottom) / emuIn * 72
	fits := func(body []mdPiece, size int) bool {
		return float64(s.lines(body, size, wide))*float64(size)*1.2+float64(len(body))*float64(size)*0.4 <= high
	}
	for _, size := range []int{24, 20, 18, 16, 14} {
		if fits(p.body, size) {
			p.size = size
			return []slidePage{p}
		}
	}
	var out []slidePage
	left := p.body
	for len(left) > 0 {
		n := 1
		for n < len(left) && fits(left[:n+1], 16) {
			n++
		}
		page := slidePage{madeSlide: madeSlide{title: p.title, body: left[:n]}, size: 16}
		for !fits(page.body, page.size) && page.size > slideSmall {
			page.size--
		}
		if len(out) == 0 {
			page.pic, page.names, page.notes = p.pic, p.names, p.notes
		} else {
			wide = slideWide - 2*slideSide
		}
		out, left = append(out, page), left[n:]
	}
	return out
}

const slideXMLNames = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`

const slideTree = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`

// slide writes one slide's part, and what it points at.
func (s *slideMaker) slide(p slidePage, n int) (string, *relsPart) {
	rels := &relsPart{}
	layout := 2
	switch {
	case p.first:
		layout = 1
	case len(p.body) == 0:
		layout = 3
	}
	rels.add("slideLayout", fmt.Sprintf("../slideLayouts/slideLayout%d.xml", layout), false)
	var b strings.Builder
	id := 1
	box := func(name, place, where, paras string) {
		id++
		fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s %d"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr>%s</p:spPr><p:txBody><a:bodyPr><a:normAutofit/></a:bodyPr><a:lstStyle/>%s</p:txBody></p:sp>`, id, name, id-1, place, where, paras)
	}
	place := func(x, y, cx, cy int) string {
		return fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, x, y, cx, cy)
	}
	title := `<a:p>` + s.runs(p.title, 0, mdRun{}, rels) + `</a:p>`
	if p.first {
		box("Title", `<p:ph type="ctrTitle"/>`, "", title)
		if len(p.body) > 0 {
			box("Subtitle", `<p:ph type="subTitle" idx="1"/>`, "", s.paras(p.body, 0, true, rels))
		}
	} else {
		if len(p.title) > 0 {
			box("Title", `<p:ph type="title"/>`, "", title)
		}
		wide := slideWide - 2*slideSide
		high := slideHigh - slideTop - slideBottom
		if len(p.body) > 0 {
			where := ""
			switch {
			case len(p.pic) > 0:
				where = place(slideSide, slideTop, wide/2-150_000, high)
			case len(p.tables) > 0:
				where = place(slideSide, slideTop, wide, 1_300_000)
			}
			box("Content", `<p:ph idx="1"/>`, where, s.paras(p.body, p.size, false, rels))
		}
		if len(p.pic) > 0 {
			x, y, cx := slideSide, slideTop, wide
			if len(p.body) > 0 {
				x, cx = slideSide+wide/2+150_000, wide/2-150_000
			}
			for i, r := range grid(len(p.pic), cx, high) {
				id++
				b.WriteString(s.picShape(p.pic[i], p.names[i], id, x+r[0], y+r[1], r[2], r[3], len(p.body) > 0 && len(p.pic) == 1, rels))
			}
		}
		if len(p.tables) > 0 {
			id++
			y := slideTop
			if len(p.body) > 0 {
				y += 1_400_000
			}
			b.WriteString(s.table(p.tables[0], id, slideSide, y, wide, slideHigh-slideBottom-y, rels))
		}
	}
	return `<p:sld ` + slideXMLNames + `><p:cSld><p:spTree>` + slideTree + b.String() + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`, rels
}

// grid shares a space among pictures: rows of as many as look best, with room between.
func grid(n, wide, high int) [][4]int {
	cols := 1
	for cols*cols < n {
		cols++
	}
	if n == 2 && wide < high {
		cols = 1
	}
	rows := (n + cols - 1) / cols
	const gap = 150_000
	cx, cy := (wide-gap*(cols-1))/cols, (high-gap*(rows-1))/rows
	out := make([][4]int, n)
	for i := range out {
		out[i] = [4]int{i % cols * (cx + gap), i / cols * (cy + gap), cx, cy}
	}
	return out
}

// picShape is a picture in its space, in the middle of it, or at its top beside words.
func (s *slideMaker) picShape(p *docPic, what string, id, x, y, wide, high int, top bool, rels *relsPart) string {
	name := s.pics[p]
	if name == "" {
		s.media++
		name = fmt.Sprintf("media/image%d.%s", s.media, p.ext)
		s.pack.picture("ppt/"+name, p)
		s.pics[p] = name
	}
	cx, cy := wide, int(int64(p.h)*int64(wide)/int64(max(p.w, 1)))
	if cy > high {
		cx, cy = int(int64(p.w)*int64(high)/int64(max(p.h, 1))), high
	}
	if most := p.w * emuPx * 2; cx > most { // a small picture isn't blown up to a blur
		cx, cy = most, int(int64(cy)*int64(most)/int64(cx))
	}
	x += (wide - cx) / 2
	if !top {
		y += (high - cy) / 2
	}
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d" descr="%s"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		id, id-1, xmlText(docWord(what)), rels.add("image", "../"+name, false), x, y, max(cx, 1), max(cy, 1))
}

// paras writes a slide's words. size 0: its place's own. plain: no marks before them (a subtitle).
func (s *slideMaker) paras(body []mdPiece, size int, plain bool, rels *relsPart) string {
	var b strings.Builder
	starts, next := map[int]int{}, map[int]int{} // what each depth's list that counts starts from, and its next number
	broken := map[int]bool{}                     // where something without a number stands between: PowerPoint starts again there
	for _, p := range body {
		level := min(p.level, 4)
		if p.kind == mdItem && p.order > 0 {
			if p.fresh || starts[level] == 0 {
				starts[level], next[level] = p.order, p.order
			} else if broken[level] {
				starts[level] = next[level]
			}
			next[level]++
			broken[level] = false
		} else {
			from := 0 // words, a box to tick and code are of the first depth for it, wherever they stand
			if p.kind == mdItem && p.task == 0 {
				from = level
			}
			for l := from; l <= 4; l++ {
				broken[l] = true
			}
		}
		look, as := "", mdRun{}
		switch {
		case p.kind == mdItem && !plain && p.order > 0:
			look = fmt.Sprintf(`<a:pPr marL="%d" indent="-400050" lvl="%d"><a:buFont typeface="+mj-lt"/><a:buAutoNum type="arabicPeriod" startAt="%d"/></a:pPr>`, 400_050+level*342_900, level, starts[level])
		case p.kind == mdItem && !plain && p.task == 0:
			if level > 0 {
				look = fmt.Sprintf(`<a:pPr lvl="%d"/>`, level)
			}
		case plain:
		default:
			look = fmt.Sprintf(`<a:pPr marL="%d" indent="0"><a:buNone/></a:pPr>`, level*342_900)
		}
		as.bold = p.kind == mdHeading
		as.italic = p.quote > 0
		runs := p.runs
		if p.task != 0 {
			runs = append([]mdRun{{text: map[byte]string{' ': "☐ ", 'x': "☑ "}[p.task]}}, runs...)
		}
		if p.kind == mdCode {
			runs = nil
			for i, l := range p.code {
				if i > 0 {
					runs = append(runs, mdRun{brk: true})
				}
				runs = append(runs, mdRun{text: l, code: true})
			}
		}
		b.WriteString(`<a:p>` + look + s.runs(runs, size, as, rels) + `</a:p>`)
	}
	if b.Len() == 0 {
		return `<a:p/>`
	}
	return b.String()
}

func (s *slideMaker) runs(runs []mdRun, size int, as mdRun, rels *relsPart) string {
	var b strings.Builder
	for _, r := range runs {
		if r.pic != "" {
			continue
		}
		look := ` lang="en-US"`
		if size > 0 {
			look += fmt.Sprintf(` sz="%d"`, size*100)
		}
		if r.bold || as.bold {
			look += ` b="1"`
		}
		if r.italic || as.italic {
			look += ` i="1"`
		}
		if r.struck {
			look += ` strike="sngStrike"`
		}
		if r.brk {
			b.WriteString(`<a:br><a:rPr` + look + `/></a:br>`)
			continue
		}
		in := ""
		if r.code {
			in = `<a:latin typeface="Courier New"/><a:cs typeface="Courier New"/>`
		}
		if link := docLink(r.link); link != "" {
			in += `<a:hlinkClick r:id="` + rels.add("hyperlink", link, true) + `"/>`
		}
		b.WriteString(`<a:r><a:rPr` + look + ` dirty="0">` + in + `</a:rPr><a:t>` + xmlText(strings.ReplaceAll(docWord(r.text), "\n", " ")) + `</a:t></a:r>`)
	}
	return b.String()
}

func (s *slideMaker) table(t mdPiece, id, x, y, wide, high int, rels *relsPart) string {
	cols := len(t.rows[0])
	size := 16
	for size > 9 && len(t.rows)*(size*emuIn/72*2) > high {
		size--
	}
	row := min(size*emuIn/72*2, high/len(t.rows))
	var b strings.Builder
	fmt.Fprintf(&b, `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="%d" name="Table %d"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></p:xfrm><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl><a:tblPr firstRow="1"/><a:tblGrid>`,
		id, id-1, x, y, wide, row*len(t.rows))
	for _, w := range columnWidths(t.rows, cols, wide/635) {
		fmt.Fprintf(&b, `<a:gridCol w="%d"/>`, w*635)
	}
	b.WriteString(`</a:tblGrid>`)
	line := `<a:lnL w="0"><a:noFill/></a:lnL><a:lnR w="0"><a:noFill/></a:lnR><a:lnT w="0"><a:noFill/></a:lnT><a:lnB w="9525"><a:solidFill><a:srgbClr val="C8CCD0"/></a:solidFill></a:lnB>`
	for i, r := range t.rows {
		fmt.Fprintf(&b, `<a:tr h="%d">`, row)
		for c := range cols {
			align := ""
			if c < len(t.align) && t.align[c] != 0 {
				align = `<a:pPr algn="` + map[byte]string{'l': "l", 'c': "ctr", 'r': "r"}[t.align[c]] + `"/>`
			}
			words := ""
			if c < len(r) {
				words = s.runs(r[c], size, mdRun{bold: i == 0}, rels)
			}
			if words == "" {
				words = fmt.Sprintf(`<a:endParaRPr lang="en-US" sz="%d"/>`, size*100)
			}
			fill := `<a:noFill/>`
			if i == 0 {
				fill = `<a:solidFill><a:srgbClr val="EEF1F4"/></a:solidFill>`
			}
			b.WriteString(`<a:tc><a:txBody><a:bodyPr/><a:lstStyle/><a:p>` + align + words + `</a:p></a:txBody><a:tcPr anchor="ctr">` + line + fill + `</a:tcPr></a:tc>`)
		}
		b.WriteString(`</a:tr>`)
	}
	b.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	return b.String()
}

func slideNotes(notes []string) string {
	var b strings.Builder
	for _, n := range notes {
		b.WriteString(`<a:p><a:r><a:rPr lang="en-US"/><a:t>` + xmlText(docWord(n)) + `</a:t></a:r></a:p>`)
	}
	return `<p:notes ` + slideXMLNames + `><p:cSld><p:spTree>` + slideTree +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>` + b.String() + `</p:txBody></p:sp>` +
		`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`
}

const slideClrMap = `<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>`

func slidePlace(id int, name, ph string, x, y, cx, cy int, anchor, words string) string {
	return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr vert="horz" lIns="0" tIns="0" rIns="0" bIns="0" anchor="%s"><a:normAutofit/></a:bodyPr>%s</p:txBody></p:sp>`,
		id, name, ph, x, y, cx, cy, anchor, words)
}

const slideSay = `<a:lstStyle/><a:p><a:r><a:rPr lang="en-US"/><a:t>%s</a:t></a:r></a:p>`

var slideMaster = func() string {
	wide := slideWide - 2*slideSide
	body := fmt.Sprintf(slideSay, "Text")
	var levels strings.Builder
	for i, size := range []int{2000, 1800, 1600, 1400, 1400, 1400, 1400, 1400, 1400} {
		fmt.Fprintf(&levels, `<a:lvl%dpPr marL="%d" indent="-285750" algn="l" defTabSz="914400" rtl="0" eaLnBrk="1" latinLnBrk="0" hangingPunct="1"><a:lnSpc><a:spcPct val="100000"/></a:lnSpc><a:spcBef><a:spcPts val="%d"/></a:spcBef><a:buFont typeface="Arial"/><a:buChar char="•"/><a:defRPr sz="%d" kern="1200"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill><a:latin typeface="+mn-lt"/><a:ea typeface="+mn-ea"/><a:cs typeface="+mn-cs"/></a:defRPr></a:lvl%dpPr>`,
			i+1, 285_750+i*342_900, []int{800, 500, 400, 400, 400, 400, 400, 400, 400}[i], size, i+1)
	}
	return `<p:sldMaster ` + slideXMLNames + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` + slideTree +
		slidePlace(2, "Title Placeholder 1", `<p:ph type="title"/>`, slideSide, 420_000, wide, 960_000, "b", fmt.Sprintf(slideSay, "Title")) +
		slidePlace(3, "Text Placeholder 2", `<p:ph type="body" idx="1"/>`, slideSide, slideTop, wide, slideHigh-slideTop-slideBottom, "t", body) +
		`</p:spTree></p:cSld>` + slideClrMap + `<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/><p:sldLayoutId id="2147483650" r:id="rId2"/><p:sldLayoutId id="2147483651" r:id="rId3"/></p:sldLayoutIdLst>` +
		`<p:txStyles><p:titleStyle><a:lvl1pPr algn="l" defTabSz="914400" rtl="0" eaLnBrk="1" latinLnBrk="0" hangingPunct="1"><a:lnSpc><a:spcPct val="90000"/></a:lnSpc><a:spcBef><a:spcPct val="0"/></a:spcBef><a:buNone/><a:defRPr sz="3200" b="1" kern="1200"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill><a:latin typeface="+mj-lt"/><a:ea typeface="+mj-ea"/><a:cs typeface="+mj-cs"/></a:defRPr></a:lvl1pPr></p:titleStyle>` +
		`<p:bodyStyle>` + levels.String() + `</p:bodyStyle><p:otherStyle><a:defPPr><a:defRPr lang="en-US"/></a:defPPr></p:otherStyle></p:txStyles></p:sldMaster>`
}()

// slideLayouts are the three kinds of slide: the deck's title, a title with words, a title alone.
var slideLayouts = func() []string {
	wide := slideWide - 2*slideSide
	one := func(kind, name, shapes string) string {
		if kind != "" {
			kind = ` type="` + kind + `"`
		}
		return `<p:sldLayout ` + slideXMLNames + kind + ` preserve="1"><p:cSld name="` + name + `"><p:spTree>` + slideTree + shapes + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`
	}
	bare := func(id int, name, ph, words string) string {
		return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr>%s</p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/>`+slideSay+`</p:txBody></p:sp>`, id, name, ph, words)
	}
	big := `<a:lstStyle><a:lvl1pPr algn="l"><a:defRPr sz="4800" b="1"/></a:lvl1pPr></a:lstStyle><a:p><a:r><a:rPr lang="en-US"/><a:t>Title</a:t></a:r></a:p>`
	sub := `<a:lstStyle><a:lvl1pPr marL="0" indent="0" algn="l"><a:buNone/><a:defRPr sz="2200"><a:solidFill><a:schemeClr val="tx2"/></a:solidFill></a:defRPr></a:lvl1pPr></a:lstStyle><a:p><a:r><a:rPr lang="en-US"/><a:t>Subtitle</a:t></a:r></a:p>`
	return []string{
		one("title", "Title Slide", slidePlace(2, "Title 1", `<p:ph type="ctrTitle"/>`, slideSide, 1_700_000, wide, 1_900_000, "b", big)+slidePlace(3, "Subtitle 2", `<p:ph type="subTitle" idx="1"/>`, slideSide, 3_800_000, wide, 1_600_000, "t", sub)),
		one("obj", "Title and Content", bare(2, "Title 1", `<p:ph type="title"/>`, "Title")+bare(3, "Content Placeholder 2", `<p:ph idx="1"/>`, "Text")),
		one("titleOnly", "Title Only", bare(2, "Title 1", `<p:ph type="title"/>`, "Title")),
	}
}()

var slideNotesMaster = `<p:notesMaster ` + slideXMLNames + `><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>` + slideTree +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg" idx="2"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="1143000"/><a:ext cx="5486400" cy="3086100"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln w="12700"><a:solidFill><a:prstClr val="black"/></a:solidFill></a:ln></p:spPr></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" sz="quarter" idx="3"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="4400550"/><a:ext cx="5486400" cy="3600450"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="en-US"/><a:t>Notes</a:t></a:r></a:p></p:txBody></p:sp>` +
	`</p:spTree></p:cSld>` + slideClrMap + `<p:notesStyle><a:lvl1pPr marL="0" algn="l"><a:defRPr sz="1200"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill><a:latin typeface="+mn-lt"/></a:defRPr></a:lvl1pPr></p:notesStyle></p:notesMaster>`

var slideTheme = func() string {
	color := func(name, rgb string) string {
		return `<a:` + name + `><a:srgbClr val="` + rgb + `"/></a:` + name + `>`
	}
	fill := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	line := func(w string) string {
		return `<a:ln w="` + w + `" cap="flat" cmpd="sng" algn="ctr">` + fill + `<a:prstDash val="solid"/><a:miter lim="800000"/></a:ln>`
	}
	font := `<a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/>`
	return `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Plain"><a:themeElements><a:clrScheme name="Plain">` +
		color("dk1", "1B1E21") + color("lt1", "FFFFFF") + color("dk2", "565D66") + color("lt2", "EEF1F4") + color("accent1", "2F6FDB") + color("accent2", "E07A1F") + color("accent3", "2E9E6B") + color("accent4", "8A5CC2") + color("accent5", "C8453B") + color("accent6", "D9A514") + color("hlink", "0B57D0") + color("folHlink", "6B4BA3") +
		`</a:clrScheme><a:fontScheme name="Plain"><a:majorFont>` + font + `</a:majorFont><a:minorFont>` + font + `</a:minorFont></a:fontScheme><a:fmtScheme name="Plain"><a:fillStyleLst>` + strings.Repeat(fill, 3) + `</a:fillStyleLst><a:lnStyleLst>` + line("6350") + line("12700") + line("19050") +
		`</a:lnStyleLst><a:effectStyleLst>` + strings.Repeat(`<a:effectStyle><a:effectLst/></a:effectStyle>`, 3) + `</a:effectStyleLst><a:bgFillStyleLst>` + strings.Repeat(fill, 3) + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}()
