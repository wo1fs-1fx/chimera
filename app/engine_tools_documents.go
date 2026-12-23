package main

// Real documents from write_file (Dec 22 2026, night). Asked for a Word letter, a model gave write_file its words
// with a name ending in .docx, and it made a file of plain text by that name and said it was done: Word can't
// open one. Now a name ending in .docx, .xlsx, .pptx or .pdf makes the real thing from what the model writes
// (office_write.go), and the endings Chimera makes nothing for are turned down with the one to use instead.

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// documentKinds are documents Chimera reads but doesn't make: what each is, and the ending that serves instead.
var documentKinds = map[string][2]string{
	".doc": {"an older Word document", ".docx"}, ".odt": {"an OpenDocument text", ".docx, which LibreOffice opens"},
	".pages": {"a Pages document", ".docx, which Pages opens"}, ".rtf": {"an RTF document", ".docx"},
	".xls": {"an older Excel file", ".xlsx"}, ".ods": {"an OpenDocument sheet", ".xlsx, which LibreOffice opens"},
	".numbers": {"a Numbers sheet", ".xlsx, which Numbers opens"}, ".ppt": {"an older PowerPoint", ".pptx"},
	".odp": {"an OpenDocument presentation", ".pptx, which LibreOffice opens"}, ".key": {"a Keynote presentation", ".pptx, which Keynote opens"},
	".docm": {"a Word document with macros", ".docx"}, ".xlsm": {"an Excel file with macros", ".xlsx"}, ".pptm": {"a PowerPoint with macros", ".pptx"},
}

// headingRe is a heading in Markdown, which slides have and a key hasn't.
var headingRe = regexp.MustCompile(`(?m)^#{1,3} +\S`)

func extOf(p string) string { return strings.ToLower(path.Ext(strings.TrimSpace(filepath.ToSlash(p)))) }

// falseDocument is why plain text isn't written under a document's name ("" for any other, and for the documents
// write_file makes).
func falseDocument(p, content string) string {
	k, ok := documentKinds[extOf(p)]
	if !ok || extOf(p) == ".rtf" && strings.HasPrefix(strings.TrimSpace(content), `{\rtf`) ||
		extOf(p) == ".key" && !headingRe.MatchString(content) { // a key, as programs have them, not slides
		return ""
	}
	return fmt.Sprintf("`%s` wasn't written: %s isn't plain text, and Chimera makes none. Write it with a name ending in %s, and tell the person which it is.", p, k[0], k[1])
}

// documentFrom makes the document a write asks for by its name's ending. d is nil when it's a file of text like any
// other. bad: it can't be made, and tell and shown say why.
func (ts *toolSet) documentFrom(ctx context.Context, to writeTo, content string, adds bool) (d *madeDoc, tell, shown string, bad bool) {
	ext := extOf(to.name)
	kind := madeKinds[ext]
	if kind == "" || ext == ".pdf" && strings.HasPrefix(content, "%PDF-") { // or it wrote a PDF's own source
		return nil, "", "", false
	}
	name := "`" + to.name + "`"
	if adds {
		return nil, fmt.Sprintf("%s wasn't changed: nothing can be added to the end of %s. Write it whole again, with all of its words, and mode replace.", name, kind), "Couldn't add to " + name + ": it's " + kind, true
	}
	near := ""
	if !to.past { // beside a document past the chat's folder nothing is read without asking
		near = filepath.Dir(to.dst)
	}
	m := &docMaker{ctx: ctx, ts: ts, near: near}
	d, err := m.makeDocument(ext, content)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "Stopped before " + name + " was written.", "Stopped writing " + name, true
		}
		return nil, fmt.Sprintf("%s wasn't written: %s.", name, strings.TrimSuffix(err.Error(), ".")), "Couldn't write " + name + ": " + shortLine(plainWhy(err), 100), true
	}
	if d.off != "" {
		if ts.tellOnce("total " + strings.ToLower(to.name)) {
			return nil, fmt.Sprintf("%s wasn't written yet: %s. If it's right as it is, make the same call again.", name, d.off), "Didn't write " + name + " yet: its total didn't add up", true
		}
		d.notes = append(d.notes, upperFirst(d.off))
	}
	return d, "", "", false
}

// plainWhy is a reason as the page shows it: without the way to do it, which is for the model.
func plainWhy(err error) string {
	why, _, _ := strings.Cut(err.Error(), ": ")
	why, _, _ = strings.Cut(why, ". ")
	return why
}

// documentWrote is what a model is told of a document it has written, and what the page shows. was: there was one
// by that name; own: the model's.
func documentWrote(d *madeDoc, rel, in string, was, own bool) (out, shown string) {
	size := humanBytes(int64(len(d.data)))
	switch {
	case !was:
		out = fmt.Sprintf("Wrote `%s`%s: %s (%s).", rel, in, d.is, size)
		shown = fmt.Sprintf("Wrote `%s` (%s)", rel, size)
	case own:
		out = fmt.Sprintf("Wrote `%s` again: %s (%s).", rel, d.is, size)
		shown = fmt.Sprintf("Replaced `%s` (%s)", rel, size)
	default:
		out = fmt.Sprintf("Replaced `%s`: it's %s now, made from your words (%s). The look, the pictures and the comments the old one had aren't in it: tell the person.", rel, d.is, size)
		shown = fmt.Sprintf("Replaced `%s` (%s)", rel, size)
	}
	for _, n := range d.notes {
		out += " " + strings.TrimSuffix(n, ".") + "."
	}
	return out, shown
}

// documentThere is why a document isn't written over without mode replace.
func documentThere(rel string, size int64) string {
	ext := path.Ext(rel)
	return fmt.Sprintf("`%s` is already there (%s), and it isn't yours: written over, its look, its pictures and its comments would be gone. Write yours under another name, such as `%s 2%s`, or with mode replace if the person wants this one replaced (Chimera keeps the old version).",
		rel, humanBytes(size), strings.TrimSuffix(rel, ext), ext)
}

// documentEdit is what edit_file says of a document ("" for a file that isn't one, as one that holds plain text
// isn't, whatever its name).
func documentEdit(rel string, text bool) string {
	ext := extOf(rel)
	if madeKinds[ext] == "" && (text || documentKinds[ext][0] == "") { // a key, a table of text named .xls: text is text
		return ""
	}
	kind := madeKinds[ext]
	to := ""
	if kind == "" {
		kind = documentKinds[ext][0]
		to = ", with a name ending in " + documentKinds[ext][1]
	}
	return fmt.Sprintf("`%s` is %s, which edit_file can't change. Read it with read_file, and write it again whole with write_file%s. If it's the person's own, give yours another name: the look, the pictures and the comments of theirs wouldn't be in it.", rel, kind, to)
}

// ---------- words into a document ----------

// unwrapped readies what a model gave for a document: out of the fence it was wrapped in, and with real line
// ends where it wrote \n as two letters.
func unwrapped(content string) string {
	s := strings.ReplaceAll(strings.TrimPrefix(content, "\ufeff"), "\r\n", "\n")
	if !strings.Contains(strings.TrimSpace(s), "\n") && strings.Count(s, `\n`) > 1 {
		s = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(s)
	}
	t := strings.TrimSpace(s)
	first, rest, ok := strings.Cut(t, "\n")
	fence := strings.TrimSpace(first)
	if ok && (strings.HasPrefix(fence, "```") || strings.HasPrefix(fence, "~~~")) {
		mark := fence[:3]
		lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(fence, mark[:1])))
		if body, end := strings.CutSuffix(rest, "\n"+mark); end && !strings.Contains(body, mark) {
			switch lang {
			case "", "markdown", "md", "csv", "tsv", "text", "txt", "html", "json":
				return body
			}
		}
	}
	return s
}
