package main

import (
	"strings"
	"testing"
)

// A README has a few of a web page's tags in it, at its beginning as often as not: it's Markdown all the same, and
// its headings and tables are what they are however they're written.
func TestAReadmesTagsAreReadWithIt(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.put(chatHome+"/logo.png", string(pngOf(t, block(60, 40, orange, blue))))
	readme := "<p align=\"center\"><img src=\"logo.png\" alt=\"Acme\"></p>\n<h1 align=\"center\">Acme Tool</h1>\n\nIt **lifts** things.\n\n## Install\n\n- Download it\n- Open it\n\n" +
		"<table>\n  <tr><th>Part</th><th>Price</th></tr>\n\n  <tr><td>Track</td><td>$5</td></tr>\n</table>\n\n| Size | Load |\n|---|---|\n| S | 5 t |\n\n```html\n<h1>Shown</h1>\n```\n"
	b.put(chatHome+"/README.md", readme)
	for _, ext := range []string{".docx", ".html"} {
		if res, _, bad, _ := b.convert(`{"path": "README.md", "save_as": "Readme` + ext + `"}`); bad || !strings.Contains(res, " with 2 headings, 2 tables and a picture") {
			t.Errorf("%s", res)
		}
	}
	if page := b.read(chatHome + "/Readme.html"); !strings.Contains(page, "<h1>Acme Tool</h1>") || !strings.Contains(page, "<b>lifts</b>") || !strings.Contains(page, "&lt;h1&gt;Shown&lt;/h1&gt;") {
		t.Errorf("%s", page)
	}
	// As a model writes it, too; and a piece of a web page is still that, whatever its code says.
	for words, holds := range map[string]string{
		readme: "2 headings, 2 tables and a picture",
		"<h1>Hi</h1>\n<ul>\n<li>a **b**</li>\n<li>c</li>\n</ul>\n":                                      "a heading",
		"<h2>Setup</h2>\n<pre>\n# the first step\nmake\n</pre>\n<p>Then <b>open</b> it.</p>\n":          "a heading",
		"<p>One</p>\n<table><tr><th>A</th><th>B</th></tr><tr><td>1</td><td>2</td></tr></table>\n<p>End": "a table",
	} {
		d := madeOf(t, ".docx", words, b.folder)
		if want := "a Word document with " + holds; d.is != want {
			t.Errorf("%q: %s, not %s", shortLine(words, 40), d.is, want)
		}
		if x := zipPart(t, d.data, "word/document.xml"); strings.Contains(x, "&lt;ul") || strings.Contains(x, "&lt;pre") {
			t.Errorf("%q: its tags are in its words", shortLine(words, 40))
		}
	}
	// What's all in a fence is code when it's a person's file, and only wrapped when a model wrote it.
	b.put(chatHome+"/code.md", "```\n# not a heading\n```\n")
	if res, _, bad, _ := b.convert(`{"path": "code.md", "save_as": "code.docx"}`); bad || strings.Contains(res, "heading") {
		t.Errorf("%s", res)
	}
	if d := madeOf(t, ".docx", "```\n# A heading\n```\n", b.folder); d.is != "a Word document with a heading" {
		t.Errorf("%s", d.is)
	}
}

// A table's rows aren't all as wide as each other: a title over all of its columns is one cell in a Word file. None of
// the wider ones loses what stands past the first row.
func TestATableIsAsWideAsItsWidestRow(t *testing.T) {
	const table = "| Budget 2026 |\n| Rent | 900 |\n| Food | 120 | a \\| b |"
	md := tablesMarked(strings.Split("Before\n"+table+"\nAfter\n| One | Two |\n| 1 | 2 |", "\n"))
	if want := "Before\n\n| Budget 2026 |  |  |\n| --- | --- | --- |\n| Rent | 900 |\n| Food | 120 | a \\| b |\n\nAfter\n\n| One | Two |\n| --- | --- |\n| 1 | 2 |"; md != want {
		t.Errorf("%s", md)
	}
	if got := sayBlocks(parseMarkdown(md)); got != "Before\ntable \"\\x00\\x00\\x00\" Budget 2026 ;  ;  / Rent ; 900 ;  / Food ; 120 ; a | b\nAfter\ntable \"\\x00\\x00\" One ; Two / 1 ; 2" {
		t.Errorf("%s", got)
	}
}
