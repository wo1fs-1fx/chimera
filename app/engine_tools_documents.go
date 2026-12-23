package main

// Documents that aren't text (Dec 22 2026, night). Asked for a Word letter, a model gave write_file its words
// with a name ending in .docx, and it made a file of plain text by that name and said it was done: Word can't
// open one. Until write_file makes real documents (tool set 13's next part), it says so and what to do instead.

import (
	"fmt"
	"path"
	"strings"
)

// documentKinds are the endings of files that aren't text: what each is, and the plain file that serves instead.
var documentKinds = map[string][2]string{
	".docx": {"a Word document", ".html, which Word and Pages open, or .md"}, ".doc": {"a Word document", ".html, which Word and Pages open, or .md"},
	".odt": {"an OpenDocument text", ".html, which LibreOffice opens, or .md"}, ".pages": {"a Pages document", ".html, which Pages opens, or .md"},
	".xlsx": {"an Excel sheet", ".csv, which Excel and Numbers open"}, ".xls": {"an Excel sheet", ".csv, which Excel and Numbers open"},
	".ods": {"an OpenDocument sheet", ".csv, which LibreOffice opens"}, ".numbers": {"a Numbers sheet", ".csv, which Numbers opens"},
	".pptx": {"a PowerPoint", ".html, a page the chat can show"}, ".ppt": {"a PowerPoint", ".html, a page the chat can show"},
	".odp": {"an OpenDocument presentation", ".html, a page the chat can show"}, ".key": {"a Keynote presentation", ".html, a page the chat can show"},
	".pdf": {"a PDF", ".html, which a browser prints as a PDF"},
}

// falseDocument is why plain text isn't written under a document's name ("" for any other).
func falseDocument(p string) string {
	k, ok := documentKinds[strings.ToLower(path.Ext(strings.TrimSpace(p)))]
	if !ok {
		return ""
	}
	return fmt.Sprintf("`%s` wasn't written: %s isn't plain text, so nothing could open it. Write it with a name ending in %s instead, and tell the person which it is.", p, k[0], k[1])
}
