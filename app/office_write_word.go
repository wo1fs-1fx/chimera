package main

// A Word file from Markdown. It's plain and tidy: Word's own names for its styles, so the person can restyle it all
// at once, lists that count by themselves, tables with their headings repeated on each page, links that work. The
// order of every element is the one the format sets: Word asks to repair a file that has them otherwise.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	twipsIn      = 1440 // Word measures in twentieths of a point
	emuPx        = 9525 // and pictures in these, so many to a pixel
	wordTextWide = 6.5  // inches between the margins, on Letter
)

type wordMaker struct {
	*docMaker
	b     strings.Builder
	rels  relsPart
	pack  docPack
	links map[string]string
	pics  map[*docPic]string // the id each picture has in the document
	lists []wordCount        // the lists that count
	nums  [mdDeep + 1]int    // the one that's open at each depth
	shape int                // pictures so far, for their numbers
	wide  int                // the text's width, in twentieths of a point
	n     map[string]int     // how many of what, for the words about it
	ends  bool               // the point being written is its list's last
}

func (m *docMaker) wordDocument(content string) (*madeDoc, error) {
	blocks := parseMarkdown(content)
	if len(blocks) == 0 {
		return nil, fmt.Errorf("there's nothing in it")
	}
	if err := tooBigTables(blocks, "Word", 63, 32_767); err != nil {
		return nil, err
	}
	w := &wordMaker{docMaker: m, links: map[string]string{}, pics: map[*docPic]string{}, n: map[string]int{}}
	w.rels.add("styles", "styles.xml", false)
	w.rels.add("numbering", "numbering.xml", false)
	w.rels.add("settings", "settings.xml", false)
	size := `<w:pgSz w:w="12240" w:h="15840"/>`
	w.wide = int(wordTextWide * twipsIn)
	if !letterPaper() {
		size, w.wide = `<w:pgSz w:w="11906" w:h="16838"/>`, 11906-2*twipsIn
	}
	// A document that starts with its one biggest heading has that as its title, and the next size as its first.
	title, tops := "", 0
	for _, b := range blocks {
		if b.kind == mdHeading && b.level == 1 {
			tops++
		}
	}
	titled := blocks[0].kind == mdHeading && blocks[0].level == 1 && tops == 1
	if blocks[0].kind == mdHeading {
		title = plainRuns(blocks[0].runs)
	}
	for i, b := range blocks {
		w.ends = i+1 == len(blocks) || blocks[i+1].kind != mdItem && !blocks[i+1].more
		w.block(b, i == 0 && titled, titled)
	}
	w.b.WriteString(`<w:sectPr>` + size + `<w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>`)

	var root relsPart
	root.add("officeDocument", "word/document.xml", false)
	w.pack.props(&root, title)
	w.pack.parts = append([]docPart{{"_rels/.rels", []byte(xmlHead + root.xml())}}, w.pack.parts...)
	const kind = "application/vnd.openxmlformats-officedocument.wordprocessingml."
	w.pack.put("word/document.xml", kind+"document.main+xml", `<w:document `+wordXMLNames+`><w:body>`+w.b.String()+`</w:body></w:document>`)
	w.pack.put("word/_rels/document.xml.rels", "", w.rels.xml())
	w.pack.put("word/styles.xml", kind+"styles+xml", wordStyles)
	w.pack.put("word/numbering.xml", kind+"numbering+xml", w.numbering())
	w.pack.put("word/settings.xml", kind+"settings+xml", `<w:settings `+wordXMLNames+`><w:zoom w:percent="100"/><w:defaultTabStop w:val="720"/><w:characterSpacingControl w:val="doNotCompress"/><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`)
	data, err := w.pack.done()
	if err != nil {
		return nil, err
	}
	return &madeDoc{data: data, is: "a Word document" + holdsWords(w.n)}, nil
}

// wordCount is a list that counts: how deep it starts, and from what number.
type wordCount struct{ level, start int }

// The lists every document has: bullets, and the boxes of a list to tick.
const (
	wordBullets = 1
	wordOpen    = 2
	wordDone    = 3
	wordCounts  = 4 // the first of its own
)

const wordXMLNames = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"`

// block writes one block. isTitle: it's the document's title; titled: there is one, so the headings under it count
// from 1 again.
func (w *wordMaker) block(b mdPiece, isTitle, titled bool) {
	const step = 360 // a list's points stand this much further in, level by level
	in := 0
	if b.more {
		in = step * (b.level + 2)
	}
	look := ""
	if b.quote > 0 {
		in += step * b.quote
		look = `<w:pBdr><w:left w:val="single" w:sz="18" w:space="12" w:color="C8CCD0"/></w:pBdr>`
	}
	set := func(style, after string) string { // a paragraph's look, its parts in the format's order
		s := ""
		if style != "" {
			s += `<w:pStyle w:val="` + style + `"/>`
		}
		s += after + look
		if in > 0 && !strings.Contains(after, "<w:ind") {
			s += fmt.Sprintf(`<w:ind w:left="%d"/>`, in)
		}
		if s == "" {
			return ""
		}
		return `<w:pPr>` + s + `</w:pPr>`
	}
	quoted := b.quote > 0
	switch b.kind {
	case mdHeading:
		w.n["heading"]++
		style := "Title"
		if !isTitle {
			level := b.level
			if titled {
				level--
			}
			style = "Heading" + strconv.Itoa(min(max(level, 1), 6))
		}
		w.b.WriteString(`<w:p>` + set(style, "") + w.runs(b.runs, mdRun{}) + `</w:p>`)
	case mdPara:
		w.b.WriteString(`<w:p>` + set("", "") + w.runs(b.runs, mdRun{italic: quoted}) + `</w:p>`)
	case mdItem:
		list, level := wordBullets, min(b.level, mdDeep)
		switch {
		case b.task == 'x':
			list = wordDone
		case b.task != 0:
			list = wordOpen
		case b.order > 0:
			if b.fresh || w.nums[level] == 0 {
				w.nums[level] = wordCounts + len(w.lists)
				w.lists = append(w.lists, wordCount{level, b.order})
			}
			list = w.nums[level]
		}
		props := fmt.Sprintf(`<w:pStyle w:val="ListParagraph"/><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, level, list) + look
		if w.ends {
			props += `<w:spacing w:after="140"/>`
		}
		if in > 0 {
			props += fmt.Sprintf(`<w:ind w:left="%d" w:hanging="%d"/>`, in+step*(b.level+2), step)
		}
		w.b.WriteString(`<w:p><w:pPr>` + props + `</w:pPr>` + w.runs(b.runs, mdRun{}) + `</w:p>`)
	case mdCode:
		var t strings.Builder
		for i, l := range b.code {
			if i > 0 {
				t.WriteString(`<w:br/>`)
			}
			t.WriteString(`<w:t xml:space="preserve">` + xmlText(docWord(l)) + `</w:t>`)
		}
		w.b.WriteString(`<w:p>` + set("Code", "") + `<w:r>` + t.String() + `</w:r></w:p>`)
	case mdRule:
		w.b.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="C8CCD0"/></w:pBdr></w:pPr></w:p>`)
	case mdPageBreak:
		w.b.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	case mdTable:
		w.n["table"]++
		w.table(b, in)
	}
}

// tooBigTables is what's wrong with a table that's more than an app takes: Word calls a file with one damaged.
func tooBigTables(blocks []mdPiece, app string, cols, rows int) error {
	for _, b := range blocks {
		if b.kind != mdTable {
			continue
		}
		if n := len(b.rows[0]); n > cols {
			return fmt.Errorf("a table in it has %s columns, and %s's go up to %d. An .xlsx takes it", fmtNum(n), app, cols)
		}
		if n := len(b.rows); n > rows {
			return fmt.Errorf("a table in it has %s rows, and %s's go up to %s. An .xlsx takes it", fmtNum(n), app, fmtNum(rows))
		}
	}
	return nil
}

// table writes a table: as wide as the text, its columns as their words need.
func (w *wordMaker) table(b mdPiece, in int) {
	cols := len(b.rows[0])
	wide := w.wide - in
	widths := columnWidths(b.rows, cols, wide)
	w.b.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="` + strconv.Itoa(wide) + `" w:type="dxa"/>`)
	if in > 0 {
		w.b.WriteString(`<w:tblInd w:w="` + strconv.Itoa(in) + `" w:type="dxa"/>`)
	}
	w.b.WriteString(`<w:tblLayout w:type="fixed"/><w:tblLook w:val="0420" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/></w:tblPr><w:tblGrid>`)
	for _, x := range widths {
		w.b.WriteString(`<w:gridCol w:w="` + strconv.Itoa(x) + `"/>`)
	}
	w.b.WriteString(`</w:tblGrid>`)
	bare := true // a table whose headings are all empty has none
	for _, c := range b.rows[0] {
		bare = bare && len(c) == 0
	}
	for i, row := range b.rows {
		if i == 0 && bare {
			continue
		}
		w.b.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		if i == 0 {
			w.b.WriteString(`<w:tblHeader/>`)
		}
		w.b.WriteString(`</w:trPr>`)
		for c := range cols {
			w.b.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + strconv.Itoa(widths[c]) + `" w:type="dxa"/>`)
			if i == 0 {
				w.b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="EEF1F4"/>`)
			}
			w.b.WriteString(`</w:tcPr><w:p><w:pPr><w:pStyle w:val="TableText"/>`)
			if c < len(b.align) && b.align[c] != 0 {
				w.b.WriteString(`<w:jc w:val="` + map[byte]string{'l': "left", 'c': "center", 'r': "right"}[b.align[c]] + `"/>`)
			}
			w.b.WriteString(`</w:pPr>`)
			if c < len(row) {
				w.b.WriteString(w.runs(row[c], mdRun{bold: i == 0}))
			}
			w.b.WriteString(`</w:p></w:tc>`)
		}
		w.b.WriteString(`</w:tr>`)
	}
	w.b.WriteString(`</w:tbl><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p>`) // Word wants a paragraph after one
}

// columnWidths shares a width among a table's columns by their words: the longest word whole where it can be, the
// rest by how much there is to say.
func columnWidths(rows [][][]mdRun, cols, wide int) []int {
	most, word := make([]int, cols), make([]int, cols)
	for _, r := range rows {
		for c := range min(cols, len(r)) {
			t := plainRuns(r[c])
			most[c] = max(most[c], min(utf8.RuneCountInString(t), 60))
			for _, f := range strings.Fields(t) {
				word[c] = max(word[c], min(utf8.RuneCountInString(f), 24))
			}
		}
	}
	sum := 0
	for c := range most {
		most[c] = max(most[c], word[c], 4) + 2
		sum += most[c]
	}
	out := make([]int, cols)
	left := wide
	for c := range out {
		out[c] = max(wide*most[c]/sum, min(word[c]*115+220, wide/cols), 300)
		left -= out[c]
	}
	for left < 0 { // what the least ones got more is taken from the widest
		big := 0
		for c := range out {
			if out[c] > out[big] {
				big = c
			}
		}
		take := min(-left, max(out[big]/10, 1))
		if out[big]-take < 200 {
			break
		}
		out[big] -= take
		left += take
	}
	if left > 0 {
		out[cols-1] += left
	}
	return out
}

// runs writes a paragraph's words. as: a look they all have.
func (w *wordMaker) runs(runs []mdRun, as mdRun) string {
	var b strings.Builder
	for _, r := range runs {
		if r.pic != "" {
			b.WriteString(w.drawing(r))
			continue
		}
		if r.brk {
			b.WriteString(`<w:r><w:br/></w:r>`)
			continue
		}
		look := ""
		link := docLink(r.link)
		if link != "" {
			look += `<w:rStyle w:val="Hyperlink"/>`
		} else if r.code {
			look += `<w:rStyle w:val="CodeWords"/>`
		}
		if r.bold || as.bold {
			look += `<w:b/><w:bCs/>`
		}
		if r.italic || as.italic {
			look += `<w:i/><w:iCs/>`
		}
		if r.struck {
			look += `<w:strike/>`
		}
		if look != "" {
			look = `<w:rPr>` + look + `</w:rPr>`
		}
		var t strings.Builder
		for i, part := range strings.Split(docWord(r.text), "\t") {
			if i > 0 {
				t.WriteString(`<w:tab/>`)
			}
			if part != "" {
				t.WriteString(`<w:t xml:space="preserve">` + xmlText(strings.ReplaceAll(part, "\n", " ")) + `</w:t>`)
			}
		}
		run := `<w:r>` + look + t.String() + `</w:r>`
		if link != "" {
			id := w.links[link]
			if id == "" {
				id = w.rels.add("hyperlink", link, true)
				w.links[link] = id
			}
			run = `<w:hyperlink r:id="` + id + `" w:history="1">` + run + `</w:hyperlink>`
		}
		b.WriteString(run)
	}
	return b.String()
}

// drawing is a picture in the words, no wider than the text and no higher than a page.
func (w *wordMaker) drawing(r mdRun) string {
	p := w.picture(r.pic)
	if p == nil {
		if r.text == "" {
			return ""
		}
		return `<w:r><w:rPr><w:i/><w:iCs/></w:rPr><w:t xml:space="preserve">[` + xmlText(r.text) + `]</w:t></w:r>` // what it would have shown
	}
	w.n["picture"]++
	w.shape++
	id := w.pics[p]
	if id == "" {
		name := fmt.Sprintf("media/image%d.%s", len(w.pics)+1, p.ext)
		w.pack.picture("word/"+name, p)
		id = w.rels.add("image", name, false)
		w.pics[p] = id
	}
	cx, cy := fitPicture(p, w.wide*635, 8*914_400)
	what := xmlText(docWord(r.text))
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Picture %d" descr="%s"/>`+
		`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
		`<pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="Picture %d"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`,
		cx, cy, w.shape, w.shape, what, w.shape, w.shape, id, cx, cy)
}

// fitPicture is a picture's size in a document's own measure: its own, else as big as there's room for.
func fitPicture(p *docPic, wide, high int) (cx, cy int) {
	cx, cy = p.w*emuPx, p.h*emuPx
	if cx > wide {
		cx, cy = wide, int(int64(cy)*int64(wide)/int64(cx))
	}
	if cy > high {
		cx, cy = int(int64(cx)*int64(high)/int64(cy)), high
	}
	return max(cx, 1), max(cy, 1)
}

// numbering is the lists: bullets, boxes to tick, and each list that counts, from its own number.
func (w *wordMaker) numbering() string {
	var b, nums strings.Builder
	b.WriteString(`<w:numbering ` + wordXMLNames + `>`)
	one := func(id int, format string, text func(level int) string, start wordCount, look string) {
		fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, id)
		for l := range mdDeep + 1 {
			from := 1
			if l == start.level && start.start > 0 {
				from = start.start
			}
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="%d"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>%s</w:lvl>`, l, from, format, text(l), 360*(l+2), look)
		}
		b.WriteString(`</w:abstractNum>`)
		fmt.Fprintf(&nums, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, id, id)
	}
	box := `<w:rPr><w:rFonts w:ascii="Segoe UI Symbol" w:hAnsi="Segoe UI Symbol" w:eastAsia="MS Gothic" w:cs="Segoe UI Symbol"/></w:rPr>`
	one(wordBullets, "bullet", func(l int) string { return []string{"•", "◦", "▪"}[l%3] }, wordCount{}, "")
	one(wordOpen, "bullet", func(int) string { return "☐" }, wordCount{}, box)
	one(wordDone, "bullet", func(int) string { return "☒" }, wordCount{}, box)
	for i, l := range w.lists {
		one(wordCounts+i, "decimal", func(l int) string { return fmt.Sprintf("%%%d.", l+1) }, l, "")
	}
	b.WriteString(nums.String() + `</w:numbering>`)
	return b.String()
}

// wordStyles are the document's styles, by Word's own names. Arial and Courier New are on every Mac and every PC,
// and LibreOffice has letters of the same width.
var wordStyles = func() string {
	font := `<w:rFonts w:ascii="Arial" w:hAnsi="Arial" w:cs="Arial"/>`
	mono := `<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/>`
	var b strings.Builder
	b.WriteString(`<w:styles ` + wordXMLNames + `><w:docDefaults><w:rPrDefault><w:rPr>` + font + `<w:sz w:val="22"/><w:szCs w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="140" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>`)
	b.WriteString(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/><w:rPr>` + font + `</w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont"><w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/><w:unhideWhenUsed/></w:style>`)
	b.WriteString(`<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/><w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`)
	b.WriteString(`<w:style w:type="numbering" w:default="1" w:styleId="NoList"><w:name w:val="No List"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="10"/><w:qFormat/><w:pPr><w:keepNext/><w:spacing w:after="240" w:line="240" w:lineRule="auto"/></w:pPr><w:rPr><w:b/><w:bCs/><w:sz w:val="44"/><w:szCs w:val="44"/></w:rPr></w:style>`)
	for i, size := range []int{32, 26, 24, 22, 22, 22} {
		n := i + 1
		fmt.Fprintf(&b, `<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="9"/><w:qFormat/><w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="%d" w:after="100" w:line="240" w:lineRule="auto"/><w:outlineLvl w:val="%d"/></w:pPr><w:rPr><w:b/><w:bCs/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr></w:style>`,
			n, n, []int{360, 280, 240, 200, 200, 200}[i], i, size, size)
	}
	b.WriteString(`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:uiPriority w:val="34"/><w:qFormat/><w:pPr><w:spacing w:after="60"/></w:pPr></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:customStyle="1" w:styleId="TableText"><w:name w:val="Table Text"/><w:basedOn w:val="Normal"/><w:qFormat/><w:pPr><w:spacing w:before="50" w:after="50" w:line="240" w:lineRule="auto"/></w:pPr></w:style>`)
	b.WriteString(`<w:style w:type="paragraph" w:customStyle="1" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:qFormat/><w:pPr><w:shd w:val="clear" w:color="auto" w:fill="F4F5F7"/><w:spacing w:line="240" w:lineRule="auto"/></w:pPr><w:rPr>` + mono + `<w:noProof/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="character" w:customStyle="1" w:styleId="CodeWords"><w:name w:val="Code Words"/><w:basedOn w:val="DefaultParagraphFont"/><w:qFormat/><w:rPr>` + mono + `<w:noProof/><w:sz w:val="20"/><w:szCs w:val="20"/><w:shd w:val="clear" w:color="auto" w:fill="F4F5F7"/></w:rPr></w:style>`)
	b.WriteString(`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:basedOn w:val="DefaultParagraphFont"/><w:uiPriority w:val="99"/><w:unhideWhenUsed/><w:rPr><w:color w:val="0B57D0"/><w:u w:val="single"/></w:rPr></w:style>`)
	line := func(side string) string {
		return `<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="B8BEC5"/>`
	}
	b.WriteString(`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:uiPriority w:val="39"/><w:tblPr><w:tblBorders>` + line("top") + line("left") + line("bottom") + line("right") + line("insideH") + line("insideV") + `</w:tblBorders></w:tblPr></w:style>`)
	b.WriteString(`</w:styles>`)
	return b.String()
}()
