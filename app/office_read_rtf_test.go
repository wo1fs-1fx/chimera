package main

import (
	"strings"
	"testing"
	"unicode/utf16"
)

// linesAre checks a document's lines alone.
func linesAre(t *testing.T, what, name string, data []byte, want ...string) {
	t.Helper()
	d, err := docOf(t, name, data)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if got := strings.Join(d.lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nwanted\n%s", what, got, strings.Join(want, "\n"))
	}
}

// The words of an RTF file are in its fonts' letters, whatever the file says it's written in.
func TestRTFLettersAreTheirFonts(t *testing.T) {
	fonts := `{\fonttbl{\f0\froman\fcharset0\fprq2{\*\panose 02020603050405020304}Times New Roman;}{\f1\fcharset204 Arial Cyr;}{\f2\fcharset238 Arial CE;}{\f3\fcharset161 Arial;}{\f4\fcharset162 Arial;}` +
		`{\f5\fcharset177 Arial;}{\f6\fcharset186 Arial;}{\f7\fcharset222 Arial;}{\f8\fcharset163 Arial;}{\f9\fcharset178 Arial;}{\f10\fcharset77 Arial;}{\f11\fcharset128 MS Mincho;}{\f12\fnil\fcharset2\fprq2{\*\panose 05050102010706020507}Symbol;}{\f13\fnil\fcharset2 Wingdings;}{\f14\fcharset1 Arial;}{\f15\fnil\cpg1251 Arial;}}`
	rtf := func(head, body string) []byte { return []byte(`{\rtf1\ansi` + head + fonts + body + `}`) }
	for _, c := range []struct{ what, head, body, want string }{
		{"each font's own", `\ansicpg1252\deff0`, `\f0 caf\'e9 \f1 \'cf\'f0\'e8\'e2\'e5\'f2 \f2 \'b3\'f3\'9f \f3 \'c1\'e8\'de\'ed\'e1 \f4 \'fe\'fd\'f0 \f5 \'e0\'e1 \f6 \'e0\'e8 \f7 \'a1\'a2 \f8 \'fd\'d0 \f9 \'c7\'e1 \f10 \'8e \f15 \'cf\par`, "café Привет łóź Αθήνα şığ אב ąč กข ưĐ ال é П"},
		{"in a group, and after it", `\ansicpg1252\deff0`, `\'e9 {\f1 \'cf\'f0} \'e9 \f1\'cf \plain\'e9\par`, "é Пр é П é"},
		{"the font words are in that name none", `\ansicpg1252\deff1`, `\'cf\'f0\'e8 \f0\'e9\par`, "При é"},
		{"a Russian document, a font that says nothing of itself, and a Western one", `\ansicpg1251\deff14`, `\'cf\'f0\'e8 \f15\'cf \f0\'e9\par`, "При П é"},
		{"signs", `\deff0`, `Agreed {\f13\'fe} yes {\f13\'a8} no, 5 {\f12\'b3} 4, {\f12 a}\par{\listtext\f12\'b7\tab}Point\par{\listtext\f13\'a7\tab}Third\par`, "Agreed ☑ yes ☐ no, 5 ≥ 4, α\n- Point\n- Third"},
		{"Japanese as numbers, with its old way beside it", `\deff0`, `\f11\uc2 \u26085\'93\'fa\u26412\'96\'7b!\par`, "日本!"},
		{"Japanese in the old way alone", `\deff0`, `\f11 A \'93\'fa\'83p\'83\'5c \'b1\'b2 B\par`, "A ??? ｱｲ B\n[its Japanese letters are written in an old way that isn't read here: a ? stands for each]"},
		{"raised and lowered", `\deff0`, `10{\super 6} per m{\super 2}, 1010{\sub 2} and \super 1\nosupersub 2\par`, "10⁶ per m², 1010_2 and ¹2"},
		{"raised as a whole", `\deff0`, `the 2{\super nd} of 10{\super 1.5}, x{\super -\'31}\par`, "the 2nd of 10^1.5, x⁻¹"},
		{"raised in a table", `\deff0`, `\trowd\intbl m{\super 2}\cell 7\super th\cell\row`, "| m² | 7th |"},
		{"words taken out while changes were tracked", `\deff0`, `The rent is {\deleted 900}{\revised 800}. \deleted gone\deleted0 here\par`, "The rent is 800. here"},
		{"a table in a cell", `\deff0`, `\trowd\pard\intbl\itap2 in\nestcell it\nestcell{\*\nesttableprops\nestrow}\pard\intbl a\cell b\cell\row\pard after\par`, "| in it a | b |\nafter"},
	} {
		d, err := docOf(t, "a.rtf", rtf(c.head, c.body))
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if got := strings.Join(d.lines, "\n"); got != c.want {
			t.Errorf("%s: %q, not %q", c.what, got, c.want)
		}
	}
	linesAre(t, "DOS's own", "a.rtf", []byte(`{\rtf1\pc caf\'82\par}`), "café")
	linesAre(t, "and its Western one", "a.rtf", []byte(`{\rtf1\pca \'9b\par}`), "ø")
}

// Letters a document's part is written in go by what its first line says, once.
func TestAPartSaysOnceHowItsLettersAreWritten(t *testing.T) {
	word := func(xml string) []byte {
		return zipOf(t, map[string]string{"_rels/.rels": `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="word/document.xml"/></Relationships>`, "word/document.xml": xml})
	}
	body := func(words string) string {
		return `<w:document ` + wNS + `><w:body><w:p><w:r><w:t>` + words + `</w:t></w:r></w:p></w:body></w:document>`
	}
	says := func(name string) string { return `<?xml version="1.0" encoding="` + name + `"?>` }
	// Each time it says so again, what's left of it would be turned once more, and grow: twenty times over that fills
	// the memory.
	linesAre(t, "again and again", "a.docx", word(strings.Repeat(says("latin1"), 6)+body(strings.Repeat("\xe9", 40))), strings.Repeat("é", 40))
	linesAre(t, "UTF-8, and then another", "a.docx", word(says("UTF-8")+says("latin1")+body("café")), "café")
	linesAre(t, "Russian", "a.docx", word(says("windows-1251")+body("\xcf\xf0\xe8")), "При")
	linesAre(t, "Western", "a.docx", word(says("Windows-1252")+body("\x93\xe9\x94")), "“é”")
	wide := func(s string, big bool) string {
		out := map[bool]string{true: "\xfe\xff", false: "\xff\xfe"}[big]
		for _, u := range utf16.Encode([]rune(s)) {
			out += map[bool]string{true: string([]byte{byte(u >> 8), byte(u)}), false: string([]byte{byte(u), byte(u >> 8)})}[big]
		}
		return out
	}
	linesAre(t, "UTF-16", "a.docx", word(wide(says("UTF-16")+body("日本 😀"), false)), "日本 😀")
	linesAre(t, "and the other way round", "a.docx", word(wide(says("UTF-16")+body("日本 😀"), true)), "日本 😀")
	linesAre(t, "half a letter", "a.docx", word("\xfe\xff"+wide(body("a"), true)[2:]+"\xd8\x3d"), "a")
	page := func(words string) string { return `<html><body><p>` + words + `</p></body></html>` }
	linesAre(t, "a book's pages", "a.epub", zipOf(t, map[string]string{"mimetype": "application/epub+zip", "META-INF/container.xml": `<container><rootfiles><rootfile full-path="c.opf"/></rootfiles></container>`,
		"c.opf":   `<package><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/><item id="b" href="b.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`,
		"a.xhtml": says("windows-1251") + page("\xcf\xf0\xe8"), "b.xhtml": wide(says("UTF-16")+page("日本"), false)}),
		"--- part 1 of 2 ---", "При", "--- part 2 of 2 ---", "日本")
}
