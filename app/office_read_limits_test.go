package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// taken is how many megabytes something asked for on its way, what it gave back again too.
func taken(do func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	do()
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) >> 20
}

// oldWordFile is an old Word file of some letters, a byte each, which its table of pieces names so many times.
func oldWordFile(letters string, times int) []byte {
	doc := make([]byte, 0x400)
	binary.LittleEndian.PutUint16(doc[10:], 0x200)
	doc = append(doc, letters...)
	binary.LittleEndian.PutUint32(doc[0x4C:], uint32(len(letters)*times))
	var pieces []byte
	for i := range times + 1 {
		pieces = binary.LittleEndian.AppendUint32(pieces, uint32(i*len(letters)))
	}
	for range times {
		pieces = binary.LittleEndian.AppendUint32(append(pieces, 0, 0), 0x400*2|0x40000000)
		pieces = append(pieces, 0, 0)
	}
	table := append(append(make([]byte, 40), 2), binary.LittleEndian.AppendUint32(nil, uint32(len(pieces)))...)
	table = append(table, pieces...)
	binary.LittleEndian.PutUint32(doc[0x1A2:], 40)
	binary.LittleEndian.PutUint32(doc[0x1A6:], uint32(len(table)-40))
	return oleOf(map[string][]byte{"WordDocument": doc, "1Table": table})
}

// A file of a few kilobytes that says it's far more is read in little memory, whatever it says so with.
func TestSmallFilesAreReadInLittleMemory(t *testing.T) {
	few := strings.Repeat
	office := func(part, xml string) []byte {
		return zipOf(t, map[string]string{"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="` + part + `"/></Relationships>`, part: xml})
	}
	word := func(body string) []byte {
		return office("word/document.xml", `<w:document `+wNS+`><w:body>`+body+`</w:body></w:document>`)
	}
	var skips []byte // words that say how long their looks are, and those say 60 MB
	for range 30 {
		skips = append(skips, oldRecordOf(0xFC, uint32(1), uint32(1), 1, byte(4), uint32(60<<20), "a")...)
	}
	var rows []byte
	for i := range 3000 {
		rows = append(rows, oldRecordOf(0x203, i, 0, 0, float64(i))...)
	}
	address := "https://example.com/" + few("a", 1900)
	linked := func(body string, more ...string) []byte { // body, whose links all have that address
		files := map[string]string{"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="word/document.xml"/></Relationships>`,
			"word/_rels/document.xml.rels": `<Relationships><Relationship Id="rId2" Type="http://x/hyperlink" TargetMode="External" Target="` + address + `"/></Relationships>`,
			"word/document.xml":            `<w:document ` + wNS + `><w:body>` + body + `</w:body></w:document>`}
		for i := 0; i < len(more); i += 2 {
			files[more[i]] = more[i+1]
		}
		return zipOf(t, files)
	}
	text := func(body string) []byte { return openFileOf(t, "text", "", `<office:text>`+body+`</office:text>`) }
	spaced := func(n int, tag string) string { // n paragraphs, or what else, of 20 MB of spaces each
		return few(`<text:p>a`+few(`<text:s text:c="200"/>`, 100_000)+tag, n)
	}
	const cell, cellEnds = `<w:tbl><w:tr><w:tc>`, `</w:tc></w:tr></w:tbl>`
	const openCell, openCellEnds = `<table:table><table:table-row><table:table-cell>`, `</table:table-cell></table:table-row></table:table>`
	for _, c := range []struct {
		what, name string
		data       []byte
		most       uint64 // MB
		lines      int    // it has then, -1 when it can't be read
	}{
		// Words that are written far more often than they're there.
		{"links in a cell", "a.docx", linked(cell + `<w:p>` + few(`<w:hyperlink r:id="rId2"><w:r><w:t>x</w:t></w:r></w:hyperlink>`, 45_000) + `</w:p>` + cellEnds), 230, 0},
		{"links of a sign", "a.docx", linked(`<w:p>` + few(`<w:hyperlink r:id="rId2"><w:noBreakHyphen/></w:hyperlink>`, 45_000) + `</w:p>`), 230, 0},
		{"a link round many looks", "convert.docx", linked(`<w:p><w:hyperlink r:id="rId2">` + few(`<w:r><w:rPr><w:b/></w:rPr><w:t>a</w:t></w:r><w:r><w:t>b</w:t></w:r>`, 22_500) + `</w:hyperlink></w:p>`), 40, 0},
		{"a drawing's description", "convert.docx", linked(`<w:p><w:r><w:docPr descr="` + few("d", 200) + `"/>` + few(`<c:chart r:id="rId2"/>`, 400_000) + `</w:r></w:p>`), 160, 2},
		{"a list's number", "a.docx", linked(cell+few(`<w:p><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr></w:p>`, 150_000)+cellEnds, "word/numbering.xml",
			`<w:numbering `+wNS+`><w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1000000000000000000"/><w:lvlText w:val="`+few("%1", 30)+`"/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`), 360, 0},
		{"signs in tables in tables", "a.docx", word(few(cell, 40) + `<w:p><w:r><w:t>` + few("|", 1<<20) + `</w:t></w:r></w:p>` + few(cellEnds, 40)), 150, 0},
		{"the same in an OpenDocument text", "a.odt", text(few(openCell, 40) + `<text:p>` + few("|", 1<<20) + `</text:p>` + few(openCellEnds, 40)), 170, 0},
		{"a wide cell many times", "a.odt", text(`<table:table><table:table-row><table:table-cell table:number-columns-repeated="60"><text:p>` + few("a", 2<<20) + `</text:p></table:table-cell></table:table-row></table:table>`), 70, 0},
		{"spaces in a cell", "a.odt", text(openCell + spaced(4, `b</text:p>`) + openCellEnds), 300, 0},
		{"spaces in notes in notes", "a.odt", text(spaced(4, `<text:note><text:note-body>`)), 260, 0},
		{"spaces after a paragraph", "a.odt", text(spaced(4, `</text:p>`)), 260, 1},
		{"spaces in a row's cells", "a.ods", openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table><table:table-row>`+strings.ReplaceAll(spaced(4, `</text:p></table:table-cell>`), `<text:p>`, `<table:table-cell><text:p>`)+`</table:table-row></table:table></office:spreadsheet>`), 350, 1},
		{"spaces in titles", "a.odp", openFileOf(t, "presentation", "", `<office:presentation><draw:page><draw:frame presentation:class="title"><draw:text-box>`+spaced(4, `b</text:p>`)+`</draw:text-box></draw:frame></draw:page></office:presentation>`), 350, 1},
		{"letters that take three bytes", "a.docx", office("word/document.xml", `<?xml version="1.0" encoding="windows-1252"?><w:document><w:body><w:p><w:r><w:t>`+few("\x80", 22<<20)+`</w:t></w:r></w:p></w:body></w:document>`), 260, -1},
		{"a tag of a million attributes", "a.docx", word(`<w:p` + few(` a=""`, 1_000_000) + `><w:r><w:t>a</w:t></w:r></w:p>`), 60, -1},
		{"a row of very many cells", "a.docx", word(`<w:tbl><w:tr>` + few(`<w:tc><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc>`, 20_000) + `</w:tr></w:tbl>`), 60, 1},
		{"cells that say they're wide", "a.docx", word(`<w:tbl><w:tr>` + few(`<w:tc><w:tcPr><w:gridSpan w:val="2000000000"/></w:tcPr></w:tc>`, 50_000) + `</w:tr></w:tbl>`), 120, 0},
		{"a cell of very many paragraphs", "a.docx", word(`<w:tbl><w:tr><w:tc>` + few(`<w:p><w:r><w:t>word word</w:t></w:r></w:p>`, 20_000) + `</w:tc></w:tr></w:tbl>`), 80, 1},
		{"the same in an OpenDocument text", "a.odt", openFileOf(t, "text", "", `<office:text><table:table><table:table-row><table:table-cell>`+few(`<text:p>word word</text:p>`, 20_000)+`</table:table-cell></table:table-row></table:table></office:text>`), 60, 1},
		{"and on a slide", "a.odp", openFileOf(t, "presentation", "", `<office:presentation><draw:page><draw:frame><draw:text-box>`+few(`<text:p>word word</text:p>`, 20_000)+`</draw:text-box></draw:frame></draw:page></office:presentation>`), 60, 20_001},
		{"spaces given as a number", "a.odt", openFileOf(t, "text", "", `<office:text><text:p>a`+few(`<text:s text:c="200"/>`, 400_000)+`b</text:p></office:text>`), 260, 0},
		{"notes in notes", "a.odt", openFileOf(t, "text", "", `<office:text>`+few(`<text:p>a<text:note><text:note-body>`, 5000)+few(`</text:note-body></text:note></text:p>`, 5000)+`</office:text>`), 40, 1},
		{"cells alike beside each other", "a.ods", openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table><table:table-row>`+few(`<table:table-cell table:number-columns-repeated="256" office:value-type="string"><text:p>a</text:p></table:table-cell>`, 20_000)+`</table:table-row></table:table></office:spreadsheet>`), 90, 2},
		{"an old Word file's pieces", "a.doc", oldWordFile(few("word word\r", 3000), 500), 20, 3103},
		{"an old Excel file's sheets at one place", "a.xls", oldWorkbook(200, nil, rows), 60, 200 + 3144},
		{"what an old Excel file's words say of their looks", "a.xls", oldWorkbook(1, skips, nil), 60, 1},
		{"cells of an RTF file", "a.rtf", []byte(`{\rtf1 ` + few(`a\cell `, 300_000) + `\row}`), 60, 1},
	} {
		var d *docText
		var err error
		ctx, full := context.Background(), filepath.Join(t.TempDir(), c.name)
		if strings.HasPrefix(c.name, "convert.") {
			ctx = context.WithValue(ctx, readAsKey{}, &readAs{dir: t.TempDir()})
		}
		if err := os.WriteFile(full, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if mb := taken(func() { d, err = readDocument(ctx, full, c.data[:min(len(c.data), 4096)], true) }); mb > c.most {
			t.Errorf("%s: a file of %d KB took %d MB", c.what, len(c.data)>>10, mb)
		}
		if err != nil {
			if c.lines >= 0 {
				t.Errorf("%s: %v", c.what, err)
			}
			continue
		}
		if len(d.lines) != c.lines {
			t.Errorf("%s: %d lines, not %d", c.what, len(d.lines), c.lines)
		}
	}
	// A sheet that's converted has more words than a text may have, and what's kept of a cell is what it says: not the
	// 20 MB of spaces after it.
	row := func(words string) string {
		return `<table:table-row><table:table-cell><text:p>` + words + `</text:p></table:table-cell></table:table-row>`
	}
	sheet := openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table>`+few(row(`a`+few(`<text:s text:c="200"/>`, 100_000)), 4)+few(row(few("a", 1<<20)), 26)+`</table:table></office:spreadsheet>`)
	as, full := &readAs{}, filepath.Join(t.TempDir(), "a.ods")
	if err := os.WriteFile(full, sheet, 0o600); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := readDocument(context.WithValue(context.Background(), readAsKey{}, as), full, sheet[:100], true); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if kept := (int64(after.HeapAlloc) - int64(before.HeapAlloc)) >> 20; kept > 60 {
		t.Errorf("a sheet with 26 MB of words keeps %d MB", kept)
	}
	if len(as.sheets) != 1 || len(as.sheets[0].rows) != 30 {
		t.Errorf("a sheet's rows: %d", len(as.sheets[0].rows))
	}
	l := &docLines{lines: make([]string, docLinesMax-1)}
	l.add("the last")
	if l.add("one more"); !l.full || len(l.lines) != docLinesMax {
		t.Errorf("%d lines, full %v", len(l.lines), l.full)
	}
}

// stopsAfter is a context that's stopped once it has been looked at so many times.
type stopsAfter struct {
	context.Context
	looks int
}

func (c *stopsAfter) Err() error {
	if c.looks--; c.looks < 0 {
		return context.Canceled
	}
	return nil
}

// Stopping ends the reading where it is, and files made to be slow take no longer than others of their size.
func TestReadingEndsWhenItsStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := xmlDecoder(ctx, []byte(strings.Repeat("<a>b</a>", 1<<20)))
	for n := 0; ; n++ {
		if n == 1000 {
			cancel()
		}
		if _, err := d.RawToken(); err != nil {
			if !errors.Is(err, context.Canceled) || n > 1000+3*(64<<10)/8 {
				t.Errorf("stopped after %d pieces of 3 million: %v", n, err)
			}
			break
		}
	}
	at := func(name string, data []byte) string {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if d, err := rtfWords(ctx, at("a.rtf", []byte(`{\rtf1 `+strings.Repeat(`\b a`, 1000)+`}`))); d != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("an RTF file: %v", err)
	}
	if d, err := oldWords(ctx, at("a.doc", oldWordFile("a\r", 2))); d != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("an old Word file: %v", err)
	}
	if d, err := oldWords(ctx, at("a.xls", oldWorkbook(1, nil, oldRecordOf(0x203, 0, 0, 0, float64(1))))); d != nil || err == nil {
		t.Errorf("an old Excel file: %v", err)
	}
	// A book's big pages are read one at a time, and one that waits for another can be stopped.
	bigPages <- struct{}{}
	if _, _, err := bookPage(ctx, make([]byte, 5<<20)); !errors.Is(err, context.Canceled) {
		t.Errorf("a big page: %v", err)
	}
	if words, all, err := bookPage(ctx, []byte("<p>small</p>")); err != nil || !all || !slices.Equal(words, []string{"small"}) {
		t.Errorf("a small one: %q, %v, %v", words, all, err)
	}
	<-bigPages
	if err := fitForPrograms(ctx, at("offer.docx", wordFile(t))); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped look: %v", err)
	}
	// Whatever kind it is, and wherever it's stopped, half of one is never taken for the whole.
	few := func(s string) string { return strings.Repeat(s, 9000) }
	office := func(part, xml string, more map[string]string) []byte {
		files := map[string]string{"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="` + part + `"/></Relationships>`, part: xml}
		for k, v := range more {
			files[k] = v
		}
		return zipOf(t, files)
	}
	for _, c := range []struct {
		name string
		data []byte
	}{
		{"a.docx", office("word/document.xml", `<w:document `+wNS+`><w:body>`+few(`<w:p><w:r><w:t>One</w:t></w:r></w:p>`)+`</w:body></w:document>`, nil)},
		{"a.xlsx", oneSheet(t, few(`<row><c t="s"><v>0</v></c><c><v>7</v></c></row>`), few(`<si><t>One</t></si>`)+`</sst>`, "")},
		{"a.pptx", office("ppt/presentation.xml", `<p:presentation `+aNS+`><p:sldIdLst><p:sldId id="256" r:id="rId5"/></p:sldIdLst></p:presentation>`, map[string]string{
			"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="rId5" Type="http://x/slide" Target="slides/slide1.xml"/></Relationships>`,
			"ppt/slides/slide1.xml":           `<p:sld ` + aNS + `><p:cSld><p:spTree><p:sp><p:txBody>` + few(`<a:p><a:r><a:t>One</a:t></a:r></a:p>`) + `</p:txBody></p:sp></p:spTree></p:cSld></p:sld>`})},
		{"a.odt", openFileOf(t, "text", "", `<office:text>`+few(`<text:p>One of them</text:p>`)+`</office:text>`)},
		{"a.odp", openFileOf(t, "presentation", "", `<office:presentation><draw:page><draw:frame><draw:text-box>`+few(`<text:p>One of them</text:p>`)+`</draw:text-box></draw:frame></draw:page></office:presentation>`)},
		{"a.ods", openFileOf(t, "spreadsheet", "", `<office:spreadsheet><table:table>`+few(`<table:table-row><table:table-cell><text:p>One</text:p></table:table-cell></table:table-row>`)+`</table:table></office:spreadsheet>`)},
		{"a.rtf", []byte(`{\rtf1 ` + few(few(`One`)[:60]+`\par `) + `}`)},
		{"a.doc", oldWordFile(few("One of them\r"), 1)},
		{"a.xls", oldWorkbook(1, nil, bytes.Repeat(oldRecordOf(0x203, 0, 0, 0, float64(1)), 9000))},
	} {
		full := at(c.name, c.data)
		whole, err := readDocument(context.Background(), full, c.data[:8], true)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		looks := 0 // before it's through
		for ; looks < 1_000_000; looks += 1 + looks/2 {
			d, err := readDocument(&stopsAfter{context.Background(), looks}, full, c.data[:8], true)
			if d == nil && errors.Is(err, context.Canceled) {
				continue
			}
			if err != nil || !slices.Equal(d.lines, whole.lines) {
				t.Errorf("%s, stopped at its look %d: %v, %v", c.name, looks, d != nil, err)
			}
			break
		}
		if looks < 3 {
			t.Errorf("%s: whether it's stopped was looked at %d times", c.name, looks)
		}
	}
	var deep bytes.Buffer // names thousands of folders deep
	z := zip.NewWriter(&deep)
	for i := range 4 {
		if _, err := z.Create(strings.Repeat(fmt.Sprintf("%d/", i), 32_000) + "a"); err != nil {
			t.Fatal(err)
		}
	}
	z.Close()
	for _, c := range []struct {
		what, name string
		data       []byte
	}{
		{"an old Word file of fields never ended", "a.doc", oldWordFile(strings.Repeat("\x13\x14a", 200_000), 1)},
		{"a zip of folders in folders", "a.zip", deep.Bytes()},
	} {
		t0 := time.Now()
		if _, err := docOf(t, c.name, c.data); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
		if took := time.Since(t0); took > 3*time.Second {
			t.Errorf("%s took %v", c.what, took)
		}
	}
}

// A document that breaks off says so where it does, and so does what's made of it.
func TestABrokenOffDocumentSaysSo(t *testing.T) {
	onlyGo(t)
	const damaged, said = "[the file is damaged here: what comes after this can't be read]", "The file is damaged: what comes after the break isn't in it"
	office := func(rel, part, xml string, more map[string]string) []byte {
		files := map[string]string{"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="` + rel + `"/></Relationships>`, part: xml}
		for k, v := range more {
			files[k] = v
		}
		return zipOf(t, files)
	}
	open := func(kind, body string) []byte {
		return zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument." + kind, "content.xml": `<office:document-content ` + odNS + `><office:body>` + body})
	}
	for _, c := range []struct {
		name  string
		data  []byte
		made  string // of a conversion, "" for one that isn't made
		lines []string
	}{
		{"a.docx", office("word/document.xml", "word/document.xml", `<w:document `+wNS+`><w:body><w:p><w:r><w:t>One</w:t></w:r></w:p><w:p><w:r><w:t>Two</w:t></w:r></w:p><w:p><w:r><w:t>Thr`, nil), "One\n\nTwo\n\nThr\n", []string{"One", "Two", "Thr", damaged}},
		{"b.docx", office("word/document.xml", "word/document.xml", `<w:document `+wNS+`><w:body><w:p><w:r><w:t>One</w:t></w:r></w:p><w:p <<<`, nil), "One\n", []string{"One", damaged}},
		{"a.odt", open("text", `<office:text><text:p>One</text:p><text:p>Two`), "One\nTwo\n", []string{"One", "Two", damaged}},
		{"a.odp", open("presentation", `<office:presentation><draw:page><draw:frame><draw:text-box><text:p>One</text:p><text:p>Tw`), "", []string{"--- slide 1 of 1 ---", "One", damaged}},
		{"a.ods", open("spreadsheet", `<office:spreadsheet><table:table table:name="A"><table:table-row><table:table-cell office:value-type="string"><text:p>One</text:p></table:table-cell></table:table-row><table:table-row><table:ta`), "", []string{"--- sheet 1 of 1: A, 1 row ---", "One", damaged}},
		{"a.xlsx", office("xl/workbook.xml", "xl/workbook.xml", `<workbook xmlns:r="r"><sheets><sheet name="A" sheetId="1" r:id="rId3"/></sheets></workbook>`, map[string]string{
			"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId3" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
			"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row><c><v>1</v></c></row><row><c><v>2</v></c></row><ro`}), "", []string{"--- sheet 1 of 1: A, 2 rows ---", "1", "2", damaged}},
		{"a.pptx", office("ppt/presentation.xml", "ppt/presentation.xml", `<p:presentation `+aNS+`><p:sldIdLst><p:sldId id="256" r:id="rId5"/><p:sldId id="257" r:id="rId6"/></p:sldIdLst></p:presentation>`, map[string]string{
			"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="rId5" Type="http://x/slide" Target="slides/slide1.xml"/><Relationship Id="rId6" Type="http://x/slide" Target="slides/slide2.xml"/></Relationships>`,
			"ppt/slides/slide1.xml":           `<p:sld ` + aNS + `><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>One</a:t></a:r></a:p></p:txBody></p:sp><p:sp><p:txBody><a:p><a:r><a:t>Tw`,
			"ppt/slides/slide2.xml":           `<p:sld ` + aNS + `><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Next</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`}), "", []string{"--- slide 1 of 2 ---", "One", damaged, "--- slide 2 of 2 ---", "Next"}},
	} {
		linesAre(t, "read, "+c.name, c.name, c.data, c.lines...)
		if c.made == "" {
			continue
		}
		b := newDeskBench(t)
		b.put(chatHome+"/"+c.name, string(c.data))
		res, _, bad, _ := b.call("convert_file", `{"path": "`+c.name+`", "save_as": "made.txt"}`)
		if bad || !strings.Contains(res, said) || b.read(chatHome+"/made.txt") != c.made {
			t.Errorf("%s made into text: %s\n%s", c.name, res, b.read(chatHome+"/made.txt"))
		}
	}
	// One that's whole says nothing of the kind.
	b := newDeskBench(t)
	b.put(chatHome+"/offer.docx", string(wordFile(t)))
	if res, _, _, _ := b.call("convert_file", `{"path": "offer.docx", "save_as": "offer.txt"}`); strings.Contains(res, "damaged") {
		t.Errorf("a whole one: %s", res)
	}
}

// Before another program gets a document it's looked at: those unpack whatever is in it.
func TestDocumentsAreLookedAtBeforeOtherProgramsGetThem(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	zeros := func(name string, mb int) []byte { // very little packed
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, err := z.Create(name)
		for range mb {
			_, err = w.Write(make([]byte, 1<<20))
		}
		if z.Close() != nil || err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	spaces := func(n string) []byte {
		return openFileOf(t, "text", "", `<office:text><text:p>a<text:s text:c="`+n+`"/>b</text:p></office:text>`)
	}
	few, long := strings.Repeat, "https://example.com/"+strings.Repeat("a", 1900)
	linked := func(folder, xml, to string) []byte {
		return zipOf(t, map[string]string{folder + "/a.xml": `<a xmlns:w="w" xmlns:r="r" xmlns:a="a">` + xml + `</a>`,
			folder + "/_rels/a.xml.rels": `<Relationships><Relationship Id="rId7" Type="http://x/hyperlink" TargetMode="External" Target="` + to + `"/></Relationships>`})
	}
	locked := zeros("word/document.xml", 1)
	for i := range len(locked) - 4 { // as if each file in it were locked
		if string(locked[i:i+4]) == "PK\x03\x04" {
			locked[i+6] |= 1
		} else if string(locked[i:i+4]) == "PK\x01\x02" {
			locked[i+8] |= 1
		}
	}
	ring := oldWordFile("Terms\r", 1) // its folder list, one sector, leads from the first name back to itself
	at := bytes.Index(ring, []byte("R\x00o\x00o\x00t\x00"))
	for i := range 4 {
		none := []byte{0xff, 0xff, 0xff, 0xff}
		copy(ring[at+i*128+68:], append(append(slices.Clone(none), none...), none...))
	}
	sound := slices.Clone(ring)
	binary.LittleEndian.PutUint32(sound[at+76:], 1)
	binary.LittleEndian.PutUint32(sound[at+128+72:], 2)
	binary.LittleEndian.PutUint32(ring[at+76:], 0)
	many := oldWordFile(strings.Repeat("word ", 1000), 100)
	at = bytes.Index(many, []byte("R\x00o\x00o\x00t\x00"))
	binary.LittleEndian.PutUint32(many[at+76:], 0xffffffff)
	const big = "it's too big to read here: what's packed in it unpacks to far more than a document holds"
	bomb := put("slides.pptx", zeros("ppt/slides/slide1.xml", 65))
	for _, c := range []struct{ what, file, says string }{
		{"a Word file", put("offer.docx", wordFile(t)), ""},
		{"text that isn't packed", put("a.html", []byte("<p>PK</p>")), ""},
		{"nothing at all", put("empty.docx", nil), ""},
		{"a hundred megabytes of drawing", put("drawing.docx", zeros("word/media/plan.emf", 100)), ""},
		{"two hundred", put("drawings.docx", zeros("word/media/plan.emf", 200)), big},
		{"words of sixty-five megabytes", bomb, big},
		{"spaces", put("spaces.odt", spaces("5000")), ""},
		{"more spaces than words", put("more.odt", spaces("4000000000")), big},
		{"spaces past counting", put("past.odt", spaces("99999999999999999999")), big},
		{"thousands of links to a long address", put("links.docx", linked("word", few(`<w:hyperlink r:id="rId7"><w:r><w:t>x</w:t></w:r></w:hyperlink>`, 14_000), long)), big},
		{"as many to a short one", put("short.docx", linked("word", few(`<w:hyperlink r:id="rId7"><w:r><w:t>x</w:t></w:r></w:hyperlink>`, 14_000), "https://example.com/")), ""},
		{"on slides", put("links.pptx", linked("ppt", few(`<a:r><a:rPr><a:hlinkClick r:id="rId7"/></a:rPr><a:t>x</a:t></a:r>`, 14_000), long)), big},
		{"thousands of points with long marks", put("points.docx", linked("word", few(`<w:p/>`, 14_000)+`<w:lvlText w:val="`+few("N", 2000)+`"/>`, "")), big},
		{"a locked one", put("locked.docx", locked), "it's locked with a password"},
		{"half of one", put("half.docx", wordFile(t)[:2000]), "it's damaged, or not whole"},
		{"an old Word file", put("old.doc", sound), ""},
		{"one that leads back to itself", put("ring.doc", ring), "it's damaged, or not whole"},
		{"one that says the same again and again", put("many.doc", many), big},
	} {
		if err := fitForPrograms(context.Background(), c.file); err == nil && c.says != "" || err != nil && err.Error() != c.says {
			t.Errorf("%s: %v, not %q", c.what, err, c.says)
		}
	}
	// None of the three starts on one that's too big.
	c := &converting{ctx: context.Background(), dir: dir, ext: ".pdf", src: []srcFile{{full: bomb, copy: bomb, name: "slides.pptx", ext: ".pptx", kind: fileSlides}}}
	if err := c.textutil(bomb, filepath.Join(dir, "out.html")); !errors.Is(err, errDocBig) {
		t.Errorf("textutil: %v", err)
	}
	if _, err := c.officeOf(bomb, ".pdf"); !errors.Is(err, errDocBig) {
		t.Errorf("LibreOffice: %v", err)
	}
	if _, err := c.quickLook(0); !errors.Is(err, errDocBig) {
		t.Errorf("Quick Look: %v", err)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	// What a Mac's own programs write is fine.
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("The rent is 900.\n", 500)), 0o600)
	for _, kind := range []string{"doc", "odt", "docx", "rtf"} {
		cmd := exec.Command("/usr/bin/textutil", "-convert", kind, "-output", "own."+kind, "a.txt")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("textutil: %v %s", err, out)
		}
		if err := fitForPrograms(context.Background(), filepath.Join(dir, "own."+kind)); err != nil {
			t.Errorf("a .%s of textutil's: %v", kind, err)
		}
	}
}

// Docs has the Mac's converter read some kinds of files: those are looked at first too, and what one names on the web
// isn't asked for.
func TestDocsLooksAtAFileBeforeTheMacsConverterGetsIt(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	asked := make(chan string, 9)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		http.NotFound(w, r)
	}))
	defer srv.Close()
	dir := t.TempDir()
	page := filepath.Join(dir, "terms.doc") // a web page by another name, as programs export them
	if err := os.WriteFile(page, []byte(`<html><head><link rel="stylesheet" href="`+srv.URL+`/look.css"></head><body><p>The rent is 900.</p><img src="`+srv.URL+`/seen.png"></body></html>`), 0o600); err != nil {
		t.Fatal(err)
	}
	pages, err := readDocFile(context.Background(), page, dir)
	if err != nil || len(pages) != 1 || !strings.Contains(pages[0].Text, "The rent is 900.") {
		t.Errorf("%v, %v", pages, err)
	}
	if len(asked) > 0 {
		t.Errorf("it asked the web for %s", <-asked)
	}
	locked := openFileOf(t, "text", "", `<office:text><text:p>Terms</text:p></office:text>`)
	for i := range len(locked) - 4 {
		if string(locked[i:i+4]) == "PK\x01\x02" {
			locked[i+8] |= 1
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "terms.odt"), locked, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDocFile(context.Background(), filepath.Join(dir, "terms.odt"), dir); err == nil || err.Error() != "it's locked with a password" {
		t.Errorf("a locked one: %v", err)
	}
}
