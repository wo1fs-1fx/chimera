package main

// Real documents from a model's words (Dec 22 2026, night): a .docx, .xlsx, .pptx or .pdf that Word, Excel,
// PowerPoint, Pages, Numbers, Keynote and LibreOffice open as their own. A model writes Markdown, or CSV for a
// sheet, and write_file makes the document (office_write_*.go): the same on every system, with Go's own zip and
// nothing installed, but for a PDF, which a hidden Chrome prints.
//
// The same words make the same bytes: no times and no names go into a document, so writing one again changes
// nothing, and nobody reads who made a letter out of it.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	docPicPx    = 2000     // a picture in a document, across its longer side at most
	docPicBytes = 3 << 20  // one that's bigger is made again, smaller
	docPicsMax  = 200      // pictures in one document
	docMadeMax  = 60 << 20 // a document made here
)

// madeKinds are the documents write_file makes, by their ending.
var madeKinds = map[string]string{".docx": "a Word document", ".xlsx": "an Excel file", ".pptx": "a PowerPoint", ".pdf": "a PDF"}

// madeDoc is a document made from words.
type madeDoc struct {
	data  []byte
	is    string   // "a Word document with 3 headings and a table"
	notes []string // what the model should know: a picture that isn't in it, what a formula gives
	off   string   // a total in it that doesn't add up (office_totals.go)
}

// docMaker makes one document: it finds its pictures, and remembers what couldn't go in.
type docMaker struct {
	ctx      context.Context
	ts       *toolSet
	near     string // the folder of the document it's made from, for its pictures ("" for the chat's folder)
	pics     map[string]*docPic
	copies   map[string]string // where the pictures are that files being converted name (picKey), "" for one that isn't there
	file     int               // which of those files it's made from, or the first of them
	marked   bool              // what it's made from is Markdown, whatever it begins with
	untagged bool              // a PDF without the tags a screen reader goes by: a long table's take ten times its room
	n        int
	held     int // bytes of the pictures found so far
	notes    []string
}

// docPic is a picture as it goes into a document.
type docPic struct {
	data []byte
	ext  string // png, jpg or gif
	w, h int    // in pixels, as it's shown
	why  string // why it can't go in
}

func (m *docMaker) note(s string) {
	for _, n := range m.notes {
		if n == s {
			return
		}
	}
	m.notes = append(m.notes, s)
}

// picKey is what a picture is known by: of the files a document is made of, each may name another photo.png.
func picKey(file int, to string) string {
	if to = strings.TrimSpace(to); file > 0 {
		to += "\x00" + strconv.Itoa(file)
	}
	return to
}

// picture finds a picture a document names and readies it. nil: it can't go in, and a note says why.
func (m *docMaker) picture(r mdRun) *docPic {
	to, key := strings.TrimSpace(r.pic), picKey(m.file+r.file, r.pic)
	if p, ok := m.pics[key]; ok {
		if p.why != "" {
			return nil
		}
		return p
	}
	if m.held > pagePicsMax { // more than any document made here holds, so it's refused: the rest would only fill the memory
		return nil
	}
	if m.pics == nil {
		m.pics = map[string]*docPic{}
	}
	p := &docPic{}
	if m.n++; m.n > docPicsMax {
		p.why = fmt.Sprintf("a document made here has %d pictures at most", docPicsMax)
	} else {
		p = m.readPicture(to, key)
	}
	m.pics[key], m.held = p, m.held+len(p.data)
	if p.why != "" {
		name := to
		if len(name) > 120 {
			name = name[:100] + "…"
		}
		m.note(fmt.Sprintf("The picture `%s` isn't in it: %s", name, p.why))
		return nil
	}
	return p
}

func (m *docMaker) readPicture(to, key string) *docPic {
	if full, ok := m.copies[key]; ok {
		return docPicture(m.ctx, full)
	}
	low := strings.ToLower(to)
	if strings.HasPrefix(low, "data:image/") {
		_, b64, ok := strings.Cut(to, ";base64,")
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(b64), ""))
		if !ok || err != nil {
			return &docPic{why: "its data can't be read"}
		}
		dir, err := os.MkdirTemp("", "chimera-pic-*")
		if err != nil {
			return &docPic{why: osWords(err)}
		}
		defer os.RemoveAll(dir)
		f := filepath.Join(dir, "picture")
		if err := os.WriteFile(f, b, 0o600); err != nil {
			return &docPic{why: osWords(err)}
		}
		return docPicture(m.ctx, f)
	}
	if strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:") {
		how := ""
		if m.ts != nil && m.ts.has("download_file") {
			how = ": download it first, with download_file, and name the file"
		}
		return &docPic{why: "it's on the web, and pictures come from files here" + how}
	}
	if p, ok := filePath(to); ok {
		to = p
	} else if u, err := url.PathUnescape(to); err == nil && strings.Contains(to, "%") {
		to = u
	}
	if m.near != "" && !filepath.IsAbs(filepath.FromSlash(to)) && !strings.HasPrefix(to, "~") {
		if f, err := insideFolder(m.near, path.Clean(filepath.ToSlash(to))); err == nil && fileExists(f) {
			return docPicture(m.ctx, f)
		}
	}
	if m.ts == nil {
		return &docPic{why: "there's no such file"}
	}
	pl, err := m.ts.reach(m.ctx, to, wants{kind: "read", does: "put " + thisFile + " in a document"})
	if err != nil {
		return &docPic{why: strings.TrimSuffix(lowerFirst(err.Error()), ".") + "."}
	}
	return docPicture(m.ctx, pl.full)
}

// docPicture readies a picture file for a document: as it is when every program shows it and it isn't too big, else
// a copy, turned the way it's seen, as PNG or JPEG.
func docPicture(ctx context.Context, full string) *docPic {
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() {
		return &docPic{why: "there's no such file"}
	}
	x := readFacts(full, filepath.Base(full), st.Size(), func(string) bool { return false })
	if x.Kind != "picture" {
		return &docPic{why: "it isn't a picture"}
	}
	if x.Width == 0 && x.Format != "SVG" && runtime.GOOS == "darwin" {
		x.Width, x.Height = sipsSize(ctx, full)
	}
	if pixels(x.Width, x.Height) > pictureMost {
		return &docPic{why: "it's too big a picture to work on here"}
	}
	turned := 0
	if x.Format == "JPEG" {
		turned = exifOrientation(readHead(full, 64<<10))
	}
	ext := map[string]string{"PNG": "png", "JPEG": "jpg", "GIF": "gif"}[x.Format]
	if ext != "" && turned < 2 && st.Size() <= docPicBytes && max(x.Width, x.Height) <= docPicPx && x.Width > 0 && x.Height > 0 {
		if b, err := readFile(full); err == nil {
			if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil && c.Width == x.Width && c.Height == x.Height {
				return &docPic{data: b, ext: ext, w: c.Width, h: c.Height}
			}
		}
	}
	var img image.Image
	if ext != "" && x.Width*x.Height <= describePixMax {
		img, err = decodeFile(full)
	} else {
		img, err = drawnBySips(ctx, full, x)
	}
	if err != nil {
		if runtime.GOOS != "darwin" {
			return &docPic{why: "Chimera reads only PNG, JPEG and GIF pictures here"}
		}
		return &docPic{why: "it can't be read as a picture"}
	}
	small := orient(shrink(img, docPicPx), turned)
	p := &docPic{w: small.Bounds().Dx(), h: small.Bounds().Dy(), ext: "png"}
	var b bytes.Buffer
	photo := solid(small) && x.Format != "PNG" && x.Format != "SVG"
	if !photo {
		err = png.Encode(&b, small)
		photo = err == nil && b.Len() > docPicBytes && solid(small)
	}
	if photo {
		b.Reset()
		p.ext = "jpg"
		err = jpeg.Encode(&b, small, &jpeg.Options{Quality: 88})
	}
	if err != nil {
		return &docPic{why: "it couldn't be made ready"}
	}
	p.data = b.Bytes()
	return p
}

// solid says whether nothing in a picture is see-through.
func solid(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xFF {
			return false
		}
	}
	return true
}

// drawnBySips reads a picture Go can't with macOS's sips, at most docPicPx across.
func drawnBySips(ctx context.Context, full string, x fileFacts) (image.Image, error) {
	if runtime.GOOS != "darwin" || !fileExists(sipsPath) {
		return nil, errors.New("it can't be read here")
	}
	dir, err := os.MkdirTemp("", "chimera-pic-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "copy.png")
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if full, err = forProgram(cctx, full, dir); err != nil {
		return nil, errors.New("it can't be read here")
	}
	args := []string{"-s", "format", "png"}
	if w, h := sipsSize(cctx, full); max(w, h) > docPicPx || w == 0 {
		args = append(args, "-Z", fmt.Sprint(docPicPx))
	}
	if err := exec.CommandContext(cctx, sipsPath, append(args, full, "--out", out)...).Run(); err != nil {
		return nil, errors.New("it can't be read here")
	}
	if st, err := os.Lstat(out); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("it can't be read here")
	}
	return decodeFile(out)
}

// ---------- the zip a document is ----------

// docPack puts a document's parts in their zip.
type docPack struct {
	b     bytes.Buffer
	z     *zip.Writer
	types []string // what each part is, for [Content_Types].xml
	exts  map[string]string
	parts []docPart
}

type docPart struct {
	name string
	data []byte
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// put adds a part, and what kind it is ("" for one whose ending says it).
func (p *docPack) put(name, kind, body string) {
	if kind != "" {
		p.types = append(p.types, `<Override PartName="/`+name+`" ContentType="`+kind+`"/>`)
	}
	p.parts = append(p.parts, docPart{name, []byte(xmlHead + body)})
}

// picture adds a picture's bytes under a name.
func (p *docPack) picture(name string, pic *docPic) {
	if p.exts == nil {
		p.exts = map[string]string{}
	}
	p.exts[pic.ext] = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif"}[pic.ext]
	p.parts = append(p.parts, docPart{name, pic.data})
}

// done is the finished document.
func (p *docPack) done() ([]byte, error) {
	var t strings.Builder
	t.WriteString(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`)
	for _, e := range []string{"gif", "jpg", "png"} {
		if k := p.exts[e]; k != "" {
			t.WriteString(`<Default Extension="` + e + `" ContentType="` + k + `"/>`)
		}
	}
	t.WriteString(strings.Join(p.types, "") + `</Types>`)
	p.z = zip.NewWriter(&p.b)
	for _, x := range append([]docPart{{"[Content_Types].xml", []byte(t.String())}}, p.parts...) {
		how := zip.Deflate
		if e := path.Ext(x.name); e == ".png" || e == ".jpg" || e == ".gif" {
			how = zip.Store
		}
		w, err := p.z.CreateHeader(&zip.FileHeader{Name: x.name, Method: how, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(x.data); err != nil {
			return nil, err
		}
	}
	if err := p.z.Close(); err != nil {
		return nil, err
	}
	if p.b.Len() > docMadeMax {
		return nil, fmt.Errorf("it would be %s, over the %s a document made here can be: use fewer or smaller pictures", humanBytes(int64(p.b.Len())), humanBytes(docMadeMax))
	}
	return p.b.Bytes(), nil
}

// relsPart is a part's list of what it points at.
type relsPart struct{ list []string }

// add gives the id of a new one. out: an address outside the document.
func (r *relsPart) add(kind, to string, out bool) string {
	id := fmt.Sprintf("rId%d", len(r.list)+1)
	mode := ""
	if out {
		mode = ` TargetMode="External"`
	}
	if !strings.Contains(kind, "/") {
		kind = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/" + kind
	}
	r.list = append(r.list, `<Relationship Id="`+id+`" Type="`+kind+`" Target="`+xmlText(to)+`"`+mode+`/>`)
	return id
}

func (r *relsPart) xml() string {
	return `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + strings.Join(r.list, "") + `</Relationships>`
}

// props are the parts that say what a document is about: its title and nothing more.
func (p *docPack) props(root *relsPart, title string) {
	p.put("docProps/core.xml", "application/vnd.openxmlformats-package.core-properties+xml",
		`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+xmlText(title)+`</dc:title></cp:coreProperties>`)
	root.add("http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties", "docProps/core.xml", false)
}

// xmlText is words as XML holds them, with nothing in them XML can't.
func xmlText(s string) string {
	s = strings.ToValidUTF8(s, "")
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' || r == 0xFFFE || r == 0xFFFF {
			return -1
		}
		return r
	}, s))
}

// docLink is a link a document may hold ("" for one it may not): the web, mail and phone numbers.
func docLink(to string) string {
	low := strings.ToLower(strings.TrimSpace(to))
	for _, p := range []string{"https://", "http://", "mailto:", "tel:"} {
		if strings.HasPrefix(low, p) && len(low) > len(p) && len(low) < 2000 {
			if _, err := url.Parse(strings.TrimSpace(to)); err == nil {
				return strings.ReplaceAll(strings.TrimSpace(to), " ", "%20")
			}
		}
	}
	return ""
}

// ---------- paper ----------

// paperRegion is the country this computer is set to, "US" ("" when it doesn't say).
var paperRegion = sync.OnceValue(findRegion)

var regionOfWindows = windowsRegion // tests have a Windows of their own

func findRegion() string {
	if deskOS == "windows" { // no variable says it there
		return regionOfWindows()
	}
	for _, k := range []string{"LC_ALL", "LC_PAPER", "LANG"} {
		if r := regionOf(os.Getenv(k)); r != "" {
			return r
		}
	}
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
		return regionOf(strings.TrimSpace(string(out)))
	}
	return ""
}

// regionOf is the country in a locale's name: "en_US.UTF-8" is US, "en_DE@rg=uszzzz" too.
func regionOf(locale string) string {
	if _, rg, ok := strings.Cut(locale, "rg="); ok && len(rg) >= 2 {
		return strings.ToUpper(rg[:2])
	}
	locale, _, _ = strings.Cut(strings.SplitN(locale, ".", 2)[0], "@")
	parts := strings.FieldsFunc(locale, func(r rune) bool { return r == '_' || r == '-' })
	if len(parts) > 1 && len(parts[len(parts)-1]) == 2 {
		return strings.ToUpper(parts[len(parts)-1])
	}
	return ""
}

// letterPaper says whether pages are US Letter here rather than A4.
func letterPaper() bool {
	switch paperRegion() {
	case "US", "CA", "MX", "PH", "CL", "CO", "VE", "GT", "CR", "PA", "DO", "PR", "SV", "NI", "HN", "":
		return true
	}
	return false
}

// monthFirst says whether 3/4/2026 is March 4 here.
func monthFirst() bool {
	switch paperRegion() {
	case "US", "PH", "PR", "":
		return true
	}
	return false
}

// ---------- the documents ----------

// makeDocument makes a document of a kind (its ending) from what the model wrote. The error is what the model is
// told after "wasn't written:".
func (m *docMaker) makeDocument(ext, content string) (d *madeDoc, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, errors.New("Chimera stumbled over what's in it")
		}
	}()
	if !m.marked { // as a model writes it: in a fence, perhaps, or as a web page
		content = unwrapped(content)
		if whole := wholePageRe.MatchString(content); whole && ext != ".pdf" || !whole && pagePart(content) {
			content = htmlMarkdown(content) // what it says, in the document that's wanted
		}
	}
	switch ext {
	case ".docx":
		d, err = m.wordDocument(content)
	case ".xlsx":
		d, err = m.sheetDocument(content)
	case ".pptx":
		d, err = m.slideDocument(content)
	case ".pdf":
		d, err = m.pdfDocument(content)
	default:
		return nil, errors.New("Chimera makes no " + ext + " files")
	}
	if err != nil {
		return nil, err
	}
	d.notes = append(d.notes, m.notes...)
	if ext != ".xlsx" && !m.marked && !wholePageRe.MatchString(content) {
		d.off = tablesOff(content)
	}
	return d, nil
}
