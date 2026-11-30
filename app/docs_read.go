package main

// Reading a Docs collection's files into passages (docs.go). Text, Markdown, reStructuredText,
// code and data files as they are; web pages without their tags; Word files (docxWords); RTF,
// older Word and OpenDocument files through macOS's textutil; PDFs through macOS's PDFKit, by
// a small Swift helper (docs_pdftext.swift) compiled once into the data folder, page by page.
// A passage is about 1,000 characters, never across a heading or a page, and keeps its file,
// page, headings and lines, so a reply can cite it and the person can find it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed docs_pdftext.swift
var pdfTextSwift string

const (
	docFileMax     = 60 << 20 // a file read at most
	docPassageGoal = 1000     // characters a passage aims for
	docPassageMax  = 1600     // and never passes
)

// docPassage is a stretch of a file a reply can cite.
type docPassage struct {
	Path    string `json:"path"`              // the file, in full
	Name    string `json:"name"`              // as shown: its path under the folder it came from
	Page    int    `json:"page,omitempty"`    // a PDF's page, from 1
	Heading string `json:"heading,omitempty"` // the headings above it, "Modifiers › Array"
	Line    int    `json:"line,omitempty"`    // its first line in the file's text, from 1
	Lines   int    `json:"lines,omitempty"`
	Text    string `json:"text"`
}

// docPage is a file's text, or one page of a PDF's.
type docPage struct {
	Page int
	Text string
}

var (
	docTextExt = map[string]bool{".txt": true, ".text": true, ".md": true, ".markdown": true, ".mdx": true, ".rst": true, ".org": true,
		".adoc": true, ".tex": true, ".csv": true, ".tsv": true, ".json": true, ".jsonl": true, ".yaml": true, ".yml": true, ".toml": true,
		".ini": true, ".cfg": true, ".conf": true, ".xml": true, ".log": true, ".srt": true, ".vtt": true,
		".go": true, ".py": true, ".js": true, ".mjs": true, ".ts": true, ".tsx": true, ".jsx": true, ".css": true, ".scss": true, ".sql": true,
		".sh": true, ".zsh": true, ".bash": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true, ".cs": true, ".java": true,
		".kt": true, ".swift": true, ".rs": true, ".rb": true, ".php": true, ".lua": true, ".gd": true, ".glsl": true, ".hlsl": true,
		".osl": true, ".r": true, ".m": true, ".pl": true, ".bat": true, ".ps1": true}
	docWebExt  = map[string]bool{".html": true, ".htm": true, ".xhtml": true}
	docTextUtl = map[string]bool{".rtf": true, ".rtfd": true, ".doc": true, ".odt": true, ".wordml": true, ".webarchive": true}
)

// docKind is how a file is read, or "" with why it isn't.
func docKind(path string) (kind, why string) {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case docTextExt[ext]:
		return "text", ""
	case docWebExt[ext]:
		return "web", ""
	case ext == ".docx":
		return "word", ""
	case ext == ".pdf":
		if runtime.GOOS != "darwin" {
			return "", "PDFs are read on a Mac only"
		}
		return "pdf", ""
	case docTextUtl[ext]:
		if runtime.GOOS != "darwin" {
			return "", "read on a Mac only"
		}
		return "textutil", ""
	}
	if ext == "" {
		return "text", "" // README, Makefile, LICENSE: read if it's text
	}
	return "", "not a kind of file Docs reads"
}

// readDocFile reads a file's text, a PDF page by page.
func readDocFile(ctx context.Context, path, dataDir string) ([]docPage, error) {
	kind, why := docKind(path)
	if kind == "" {
		return nil, errors.New(why)
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > docFileMax {
		return nil, errors.New("over 60 MB")
	}
	switch kind {
	case "pdf":
		return readPDF(ctx, path, dataDir)
	case "word":
		t := docxWords(path)
		if strings.TrimSpace(t) == "" {
			return nil, errors.New("no words in it")
		}
		return []docPage{{Text: t}}, nil
	case "textutil":
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		out, err := exec.CommandContext(cctx, "/usr/bin/textutil", "-convert", "txt", "-stdout", path).Output()
		if err != nil {
			return nil, errors.New("textutil couldn't read it")
		}
		return []docPage{{Text: string(out)}}, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, errors.New("not text")
	}
	t := string(b)
	if kind == "web" {
		t = webText(t)
	}
	if strings.EqualFold(filepath.Ext(path), ".rst") {
		t = rstText(t)
	}
	return []docPage{{Text: t}}, nil
}

var (
	rstDirectiveRe = regexp.MustCompile(`^\s*\.\. (?:[\w-]+::.*|_[^:]*:\s*|\|[^|]+\|.*)$`) // a directive's line, a label or a substitution
	rstImageOptRe  = regexp.MustCompile(`^\s*:(?:align|width|height|scale|alt|class|figwidth|target|name|caption|loading):(?:\s.*)?$`)
	rstRoleRe      = regexp.MustCompile(`:[\w-]+:` + "`" + `([^` + "`" + `]*)` + "`")
	rstLinkTextRe  = regexp.MustCompile(`^(.*?)\s*<[^>]*>$`)
	rstLiteralRe   = regexp.MustCompile("``([^`]+)``")
	rstStrongRe    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	rstEmRe        = regexp.MustCompile(`(^|[\s(])\*([^*\s][^*\n]*?)\*`)
)

// rstText is reStructuredText as words: the lines of its directives, labels and pictures'
// options left out (what a directive holds, a tip's or a note's words, stays), and its
// roles, literals and emphasis as their plain text, so the word search and the meaning
// search see what the page says (the Blender manual's pages are written this way).
func rstText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := lines[:0]
	for _, l := range lines {
		if rstDirectiveRe.MatchString(l) || rstImageOptRe.MatchString(l) {
			continue
		}
		l = rstRoleRe.ReplaceAllStringFunc(l, func(m string) string {
			t := rstRoleRe.FindStringSubmatch(m)[1]
			if g := rstLinkTextRe.FindStringSubmatch(t); g != nil && g[1] != "" {
				return g[1]
			}
			t = strings.ReplaceAll(t, "-->", "›")
			if strings.HasPrefix(t, "/") || strings.HasPrefix(t, "bpy.") { // a bare page or a name: its last part
				t = t[strings.LastIndexAny(t, "/.")+1:]
				t = strings.ReplaceAll(t, "_", " ")
			}
			return t
		})
		l = rstLiteralRe.ReplaceAllString(l, "$1")
		l = rstStrongRe.ReplaceAllString(l, "$1")
		l = rstEmRe.ReplaceAllString(l, "$1$2")
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

var (
	webDropRe    = regexp.MustCompile(`(?is)<(script|style|noscript|svg|template)\b.*?</(script|style|noscript|svg|template)\s*>`)
	webHeadRe    = regexp.MustCompile(`(?is)<h([1-6])\b[^>]*>(.*?)</h[1-6]\s*>`)
	webBreakRe   = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/tr|/section|/article|/blockquote|/pre|/table|/ul|/ol|/dd|/dt)\b[^>]*>`)
	webTagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	webSpaceRe   = regexp.MustCompile(`[ \t\r\f\v]+`)
	webBlankRe   = regexp.MustCompile(`\n\s*\n\s*\n+`)
	webCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// webText is a web page's words: headings as Markdown headings, blocks on lines of their own.
func webText(s string) string {
	s = webCommentRe.ReplaceAllString(s, " ")
	s = webDropRe.ReplaceAllString(s, " ")
	s = webHeadRe.ReplaceAllStringFunc(s, func(m string) string {
		g := webHeadRe.FindStringSubmatch(m)
		return "\n\n" + strings.Repeat("#", int(g[1][0]-'0')) + " " + strings.TrimSpace(webTagRe.ReplaceAllString(g[2], " ")) + "\n\n"
	})
	s = webBreakRe.ReplaceAllString(s, "\n")
	s = html.UnescapeString(webTagRe.ReplaceAllString(s, " "))
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(webSpaceRe.ReplaceAllString(l, " "))
	}
	return strings.TrimSpace(webBlankRe.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

var pdfToolMu sync.Mutex

// pdfTool is the Swift helper, compiled the first time a PDF is read (about 3 s) and kept
// in the data folder under its source's hash.
func pdfTool(ctx context.Context, dataDir string) (string, error) {
	pdfToolMu.Lock()
	defer pdfToolMu.Unlock()
	sum := sha256.Sum256([]byte(pdfTextSwift))
	dir := filepath.Join(dataDir, "docs", "bin")
	bin := filepath.Join(dir, "pdftext-"+hex.EncodeToString(sum[:6]))
	if fileExists(bin) {
		return bin, nil
	}
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		return "", errors.New("reading PDFs needs Apple's command line tools (xcode-select --install)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src := filepath.Join(dir, "pdftext.swift")
	if err := os.WriteFile(src, []byte(pdfTextSwift), 0o644); err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(cctx, swiftc, "-O", "-o", bin+".tmp", src).CombinedOutput(); err != nil {
		return "", errors.New("couldn't build the PDF reader: " + firstLine(string(out)))
	}
	return bin, os.Rename(bin+".tmp", bin)
}

func readPDF(ctx context.Context, path, dataDir string) ([]docPage, error) {
	tool, err := pdfTool(ctx, dataDir)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(cctx, tool, path)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		why := strings.TrimSpace(lastLine(errb.String()))
		if why == "" {
			why = "PDFKit couldn't read it"
		}
		return nil, errors.New(why)
	}
	var pages []docPage
	words := 0
	for i, t := range strings.Split(out.String(), "\f") {
		if strings.TrimSpace(t) == "" {
			continue
		}
		pages = append(pages, docPage{Page: i + 1, Text: t})
		words += len(strings.Fields(t))
	}
	if words == 0 {
		return nil, errors.New("no text in it: a scan, pictures of pages (not read yet)")
	}
	return pages, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

var (
	mdHeadRe  = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	sentEndRe = regexp.MustCompile(`[.!?]["')\]]?\s+`)
)

// ruleLine says whether a line is one mark repeated, three times or more: a
// reStructuredText title's underline (or overline).
func ruleLine(l string) bool {
	l = strings.TrimSpace(l)
	if len(l) < 3 || !strings.ContainsRune("=-~^*#\"+'`:.", rune(l[0])) {
		return false
	}
	return strings.Count(l, l[:1]) == len(l)
}

// docPassages cuts a page of text into passages: a heading (Markdown's #, or a
// reStructuredText title underlined with = - ~ and the like) starts a new one, paragraphs
// gather up to about docPassageGoal characters, and a longer paragraph is cut at its
// sentences.
func docPassages(path, name string, pg docPage) []docPassage {
	lines := strings.Split(strings.ReplaceAll(pg.Text, "\r\n", "\n"), "\n")
	var out []docPassage
	var heads []string // the heading at each level, as far as it goes
	var rstLevels []byte
	var buf []string
	start, n := 0, 0
	flush := func() {
		text := strings.TrimSpace(strings.Join(buf, "\n"))
		buf = buf[:0]
		if len([]rune(text)) < 24 && !strings.ContainsAny(text, "0123456789") { // a stray word or two
			return
		}
		out = append(out, docPassage{Path: path, Name: name, Page: pg.Page, Heading: strings.Join(nonEmpty(heads), " › "), Line: start + 1, Lines: n, Text: text})
	}
	setHead := func(level int, title string) {
		flush()
		for len(heads) < level {
			heads = append(heads, "")
		}
		heads = append(heads[:level-1], strings.TrimSpace(title))
	}
	size := 0
	for i := 0; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], " \t")
		if m := mdHeadRe.FindStringSubmatch(l); m != nil && pg.Page == 0 {
			setHead(len(m[1]), m[2])
			size = 0
			continue
		}
		// reStructuredText: a title with a line of one repeated mark under it (and maybe over it).
		if i+1 < len(lines) && strings.TrimSpace(l) != "" && !ruleLine(l) && ruleLine(lines[i+1]) && len([]rune(strings.TrimSpace(l))) <= 100 && pg.Page == 0 {
			mark := strings.TrimSpace(lines[i+1])[0]
			lvl := bytes.IndexByte(rstLevels, mark)
			if lvl < 0 {
				rstLevels = append(rstLevels, mark)
				lvl = len(rstLevels) - 1
			}
			if len(buf) > 0 && ruleLine(buf[len(buf)-1]) { // an overline belongs to this title
				buf = buf[:len(buf)-1]
			}
			setHead(lvl+1, l)
			size = 0
			i++
			continue
		}
		if strings.TrimSpace(l) == "" { // a paragraph ends: start a new passage if this one is full
			if size >= docPassageGoal {
				flush()
				size = 0
			} else if len(buf) > 0 {
				buf = append(buf, "")
				n++
			}
			continue
		}
		if len(buf) == 0 {
			start, n = i, 0
		}
		// A line too long for one passage is cut at its sentences.
		for _, part := range cutLong(l, docPassageMax-200) {
			if size+len(part) > docPassageMax && len(buf) > 0 {
				flush()
				size = 0
				start, n = i, 0
			}
			buf = append(buf, part)
			size += len(part) + 1
		}
		n++
	}
	flush()
	return out
}

// cutLong cuts a line longer than max at sentence ends, else at spaces.
func cutLong(l string, max int) []string {
	if len(l) <= max {
		return []string{l}
	}
	var out []string
	for len(l) > max {
		cut := -1
		for _, m := range sentEndRe.FindAllStringIndex(l[:max], -1) {
			cut = m[1]
		}
		if cut < max/3 {
			cut = strings.LastIndexFunc(l[:max], unicode.IsSpace)
		}
		if cut <= 0 {
			cut = max
			for cut > 0 && !utf8.RuneStart(l[cut]) {
				cut--
			}
		}
		out = append(out, strings.TrimSpace(l[:cut]))
		l = strings.TrimSpace(l[cut:])
	}
	if l != "" {
		out = append(out, l)
	}
	return out
}

func nonEmpty(xs []string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
