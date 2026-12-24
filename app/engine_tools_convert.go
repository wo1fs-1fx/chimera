package main

// convert_file (tool set 13): a new file from a picture, sound, video or document: another format, a smaller size, a
// part of it, or several joined. The file it starts from stays as it is, and a name that's taken gets " 2".
//
// What does the work is what the computer has (convert_tools.go): on a Mac its own sips, afconvert, avconvert,
// textutil, Quick Look and PDF kit; ffmpeg and LibreOffice where they're installed; the hidden Chrome for PDFs,
// WebP and SVG; and Go for the rest (convert_pictures.go, convert_media.go, convert_documents.go). What can't be made
// here is said with what can. What was made is looked at before it's put in its place.
//
// A pattern makes one file of each: path "~/Downloads/*.heic" with save_as "*.jpg", asked about once.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// convertFileReady: new chats start with it (deskCan).
var convertFileReady = true

const (
	convertMany  = 200         // files one pattern may make
	joinMax      = 200         // files joined into one
	convertShown = 4           // of what one call makes, on the reply: the rest is in its folder
	pictureMost  = 300_000_000 // pixels
	gifMost      = 350_000_000 // and of all of a GIF's pictures together, a byte for each
)

// What a file is, as conversions go.
const (
	filePicture = "picture"
	fileSound   = "sound"
	fileVideo   = "video"
	filePDF     = "PDF"
	fileSheet   = "spreadsheet"
	fileSlides  = "presentation"
	filePage    = "web page"
	fileWords   = "document"
)

// convertKinds is what a file is by its ending.
var convertKinds = func() map[string]string {
	out := map[string]string{}
	for kind, exts := range map[string]string{
		filePicture: ".jpg .jpeg .png .gif .webp .heic .heif .avif .tif .tiff .bmp .svg .ico .icns .jp2 .psd .tga .exr .dng .cr2 .cr3 .nef .arw .raf .orf .rw2",
		fileSound:   ".mp3 .m4a .m4b .m4r .aac .wav .aif .aiff .aifc .flac .caf .ogg .oga .opus .amr .wma .ac3",
		fileVideo:   ".mp4 .mov .m4v .webm .mkv .avi .mpg .mpeg .wmv .flv .3gp .ogv .mts .m2ts",
		filePDF:     ".pdf",
		fileSheet:   ".xlsx .xlsm .xls .ods .csv .tsv",
		fileSlides:  ".pptx .pptm .ppsx .ppt .odp",
		filePage:    ".html .htm",
		fileWords:   ".docx .docm .doc .odt .rtf .epub .md .markdown .txt .text .log",
	} {
		for _, e := range strings.Fields(exts) {
			out[e] = kind
		}
	}
	return out
}()

// convertInto are the endings a new file may have, the ones people use most first.
var convertInto = strings.Fields(".jpg .png .heic .webp .gif .tiff .bmp .avif .ico .icns .m4a .mp3 .wav .flac .aiff .aac .ogg .opus .caf .m4r .mp4 .mov .m4v .webm .mkv .pdf .docx .xlsx .pptx .csv .txt .md .html .rtf .odt .doc")

// sameEnding are other ways to write some.
var sameEnding = map[string]string{".jpeg": ".jpg", ".tif": ".tiff", ".aif": ".aiff", ".htm": ".html", ".markdown": ".md", ".heif": ".heic", ".oga": ".ogg", ".text": ".txt"}

// converting is one new file being made.
type converting struct {
	ts         *toolSet
	ctx        context.Context
	dir        string // a folder of its own, where everything is made
	src        []srcFile
	ext        string // the new file's ending, as in convertInto
	name       string // its name, for the status line
	width      int
	from, till float64 // the part to keep, in seconds, or pages of a PDF (0: not said)
	is         string  // what it came to: "a JPEG picture, 800 × 600"
	notes      []string
	n          int               // files made on the way
	pics       int               // pictures taken out of the documents it's made from
	copies     map[string]string // and where the ones are that pages and Markdown files name (picKey)
	more       []string          // and files made besides the one: a picture for each of a PDF's pages
	page       int               // the first one's page
}

// srcFile is a file it's made from.
type srcFile struct {
	full string // its real path
	name string // as it's told
	ext  string // its ending, lower case
	kind string // what it is
	x    fileFacts
	size int64
	copy string // the copy the programs get (converting.in)
}

func (c *converting) note(format string, a ...any) {
	if s := fmt.Sprintf(format, a...); !slices.Contains(c.notes, s) {
		c.notes = append(c.notes, s)
	}
}

func (c *converting) say(format string, a ...any) {
	c.ts.say("Making " + shortLine(c.name, 60) + ": " + fmt.Sprintf(format, a...))
}

// onlyWords is what read_file adds under a part of a long web page the model didn't write: most of it is code.
func (ts *toolSet) onlyWords(pl place, size int64) string {
	key := pl.rel
	if pl.outside {
		key = pl.full
	}
	if ext := extOf(pl.full); ext != ".html" && ext != ".htm" || size < 40<<10 || !ts.has("convert_file") || ts.wrote[strings.ToLower(key)] != "" {
		return ""
	}
	return " For only its words, convert_file it to a .txt."
}

// convertJob is one new file asked for.
type convertJob struct {
	from []place
	as   string // the new file as it was asked for
	to   place  // its place, when that's past the chat's folder
	out  bool
	show int   // how many of the files it makes show on the reply
	no   error // why it can't be made, though others a pattern named can
}

// badFile is why nothing can be made of one file, which says nothing of the others a pattern names.
type badFile struct{ error }

func (e badFile) Unwrap() error { return e.error }

func (ts *toolSet) convertFile(ctx context.Context, a toolArgs) (string, string, bool) {
	given, as := strings.TrimSpace(a.Path), tidyPath(a.SaveAs)
	joins := slices.DeleteFunc(slices.Clone([]string(a.Join)), func(s string) bool { return strings.TrimSpace(s) == "" })
	if given == "" && len(joins) > 1 {
		given, joins = joins[0], joins[1:]
	}
	if given == "" || as == "" {
		return `Say the file to start from and the new one's name, like {"path": "photo.heic", "save_as": "photo.jpg"}.`, "Asked to convert a file without saying which", true
	}
	shown := "Couldn't make `" + shortLine(as, 80) + "`"
	if k := convertKinds[extOf(given)]; a.Page > 0 && a.KeepFrom == 0 && a.KeepTo == 0 && k != fileSound && k != fileVideo { // "page": 2, as look_at has it
		a.KeepFrom, a.KeepTo = flexFloat(a.Page), flexFloat(a.Page)
	}
	if a.KeepTo > 0 && a.KeepTo < a.KeepFrom || a.KeepFrom < 0 || a.KeepTo < 0 {
		return fmt.Sprintf("keep_to (%v) has to come after keep_from (%v): both are counted from its start.", a.KeepTo, a.KeepFrom), shown, true
	}
	if why := ts.firstMeant(a); why != "" {
		return why, shown + " yet: it had the wrong end of what to keep", true
	}
	if why := ts.pagesMeant(a); why != "" {
		return why, shown + " yet: it had other pages than you asked for", true
	}
	o := &oneAsk{ts: ts}
	jobs, err := ts.convertJobs(ctx, o, given, as, joins)
	if err != nil {
		return err.Error(), shown + whyShown(err), true
	}
	how := ""
	if len(o.needs) > 0 {
		if how, err = o.put(ctx, ts.convertQuestion(jobs), false); err != nil {
			return err.Error(), shown + whyShown(err), true
		}
	}
	if len(jobs) == 1 {
		return ts.convertOne(ctx, jobs[0], a, how)
	}
	return ts.convertEach(ctx, jobs, a, how)
}

// convertJobs finds the files and the new ones' places, and gathers what they need a yes for.
func (ts *toolSet) convertJobs(ctx context.Context, o *oneAsk, given, as string, joins []string) ([]convertJob, error) {
	find := func(p string) (place, error) {
		w := wants{kind: "read", does: "make " + askName(path.Base(as)) + " from it", ask: o.gather}
		pl, err := ts.reach(ctx, p, w)
		if err != nil { // asked for by itself then: that it isn't there is told only once the person lets it look
			w.ask = nil
			pl, err = ts.reach(ctx, p, w)
		}
		if err == nil && pl.rel == "" && !pl.outside {
			err = errors.New("path has to be a file, not the chat's folder.")
		} else if st, e := os.Stat(pl.full); err == nil && e == nil && st.IsDir() {
			err = fmt.Errorf("`%s` is a folder: path has to be one file, or a pattern like `%s/*.heic`.", pl.name, pl.name)
		}
		return pl, err
	}
	var from []place
	tidy := tidyPath(given)
	if strings.ContainsAny(path.Base(tidy), "*?") {
		many, err := ts.convertMatching(ctx, o, tidy, as)
		if err != nil {
			return nil, err
		}
		from = many
	}
	if from == nil {
		pl, err := find(given)
		if err != nil {
			return nil, err
		}
		from = []place{pl}
	}
	for _, j := range joins {
		pl, err := find(j)
		if err != nil {
			return nil, err
		}
		from = append(from, pl)
	}
	if len(joins) > 0 || !strings.Contains(path.Base(as), "*") {
		if len(from) > joinMax {
			return nil, fmt.Errorf("That's %s files, and %d is the most that go into one.", fmtNum(len(from)), joinMax)
		}
		as = ts.namedAfter(as, filepath.Base(from[0].full))
		j, err := ts.convertPlace(ctx, o, from, as)
		if err != nil {
			return nil, err
		}
		j.show = convertShown
		return []convertJob{j}, nil
	}
	if len(from) > convertMany {
		return nil, fmt.Errorf("%s files match, and %d is the most one call makes: take them in parts.", fmtNum(len(from)), convertMany)
	}
	var out []convertJob
	good := 0
	for _, pl := range from {
		j, err := ts.convertPlace(ctx, o, []place{pl}, ts.namedAfter(as, filepath.Base(pl.full)))
		switch {
		case errors.As(err, new(badFile)): // told with the others, once those are made
			j.no = err
		case err != nil:
			return nil, err
		default:
			if good++; good <= convertShown {
				j.show = 1
			}
		}
		out = append(out, j)
	}
	if good == 0 {
		return nil, out[0].no
	}
	return out, nil
}

// namedAfter is a new file's name with the star in it filled in by the one it's made from, without what a name can't
// have where the new one goes: the person never chose it.
func (ts *toolSet) namedAfter(as, first string) string {
	base := path.Base(as)
	stars := strings.Count(base, "*")
	if stars == 0 {
		return as
	}
	_, away := ts.leads(as)
	stem := strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && !(r == 0x200d && away != ""): // nobody sees it
			return -1
		case r == ':' || r == '/' || r == '\\':
			return '-'
		}
		return r
	}, strings.TrimSuffix(first, filepath.Ext(first))))
	if away == "" {
		stem = safeAttachName(strings.TrimLeft(stem, "~"))
		stem = firstLetters(stem, (100-utf8.RuneCountInString(base)+stars)/stars)
	}
	for len(stem) > 0 && len(base)+stars*(len(stem)-1) > 250 { // as long as a disk takes
		_, n := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-n]
	}
	return path.Join(path.Dir(as), strings.ReplaceAll(base, "*", firstNonEmpty(strings.TrimSpace(stem), "file")))
}

func firstLetters(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:max(n, 0)])
	}
	return s
}

// convertMatching are the files a pattern names, in the order people count ("page 2" before "page 10").
func (ts *toolSet) convertMatching(ctx context.Context, o *oneAsk, given, as string) ([]place, error) {
	dir, pattern := path.Split(given)
	w := wants{kind: "read", dir: true, ask: o.gather}
	in, err := ts.reach(ctx, firstNonEmpty(strings.TrimSuffix(dir, "/"), "."), w)
	if err != nil {
		w.ask, w.does = nil, "make new files from what's in it"
		if in, err = ts.reach(ctx, firstNonEmpty(strings.TrimSuffix(dir, "/"), "."), w); err != nil {
			return nil, err
		}
	}
	if in.outside {
		if err := ts.opens(ctx, in.full); err != nil {
			return nil, err
		}
	}
	if _, err := os.Lstat(filepath.Join(in.full, pattern)); err == nil && !strings.Contains(pattern, "*") {
		return nil, nil // one file, with a question mark in its name
	}
	es, _ := readDir(in.full)
	var out []place
	for _, e := range es {
		if e.IsDir() || !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || nobodysFile(e.Name()) || !slices.ContainsFunc(braced(pattern), func(p string) bool {
			ok, err := path.Match(strings.ToLower(p), strings.ToLower(e.Name()))
			return ok && err == nil
		}) {
			continue
		}
		pl := in
		pl.full, pl.rel, pl.name = filepath.Join(in.full, e.Name()), path.Join(in.rel, e.Name()), path.Join(in.name, e.Name())
		if info, err := e.Info(); err == nil && ts.shutsTo(pl.full) == "" && (inCloudOnly(info) || !smallKey(pl.full, e)) {
			out = append(out, pl)
		}
	}
	slices.SortStableFunc(out, func(a, b place) int { return compareCounted(filepath.Base(a.full), filepath.Base(b.full)) })
	if len(out) > 0 {
		return out, nil
	}
	if in.outside && !o.allowed(Grant{Kind: "names", What: in.full}) {
		if _, err := ts.past(ctx, in.full, wants{kind: "read", dir: true, does: "make new files from what's in it"}); err != nil {
			return nil, err
		}
	}
	if _, err := os.Lstat(filepath.Join(in.full, pattern)); err == nil {
		return nil, nil // a file with a star in its name
	}
	return nil, &noReach{fmt.Sprintf("Nothing matches `%s`.", given) + ts.namesIn(in.full, in.name), "nothing matches"}
}

// nobodysFile says whether a file is one a program keeps for itself among the person's: Word's note of who has a
// document open, a folder's icon and pictures.
func nobodysFile(name string) bool {
	switch strings.ToLower(name) {
	case "icon\r", "thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(name, "~$")
}

// compareCounted puts names in the order people count: "page 2" before "page 10".
func compareCounted(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			x, y := digitsOf(a), digitsOf(b)
			p, q := strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if len(p) != len(q) {
				return len(p) - len(q)
			}
			if p != q {
				return strings.Compare(p, q)
			}
			a, b = a[len(x):], b[len(y):]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	return len(a) - len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digitsOf(s string) string {
	n := 0
	for n < len(s) && isDigit(s[n]) {
		n++
	}
	return s[:n]
}

// convertPlace is where the new file goes, and whether one like it can be made here at all, going by the names.
func (ts *toolSet) convertPlace(ctx context.Context, o *oneAsk, from []place, as string) (convertJob, error) {
	j := convertJob{from: from, as: as}
	first := filepath.Base(from[0].full)
	stem := strings.TrimSuffix(first, filepath.Ext(first))
	base := path.Base(as)
	if e := "." + strings.ToLower(strings.TrimPrefix(base, ".")); !strings.Contains(as, "/") && (convertKinds[e] != "" || slices.Contains(convertInto, e)) { // only a format: "jpg", ".jpg"
		j.as = ts.namedAfter("*"+e, first)
	} else if strings.HasSuffix(as, "/") || path.Ext(base) == "" {
		return j, fmt.Errorf("save_as needs the new file's whole name with its ending, which says the format: `%s`, say.", path.Join(as, stem+".pdf"))
	}
	ext := convertEnding(j.as)
	kind := convertKinds[strings.ToLower(filepath.Ext(first))]
	if app := map[string][2]string{".pages": {"Pages", "Word or PDF"}, ".numbers": {"Numbers", "Excel or CSV"}, ".key": {"Keynote", "PowerPoint or PDF"}}[strings.ToLower(filepath.Ext(first))]; app[0] != "" {
		return j, badFile{&noReach{fmt.Sprintf("`%s` is a %s file, which only %s reads. The person can save it from there for others: File, Export To, %s.", from[0].name, app[0], app[0], app[1]), "only " + app[0] + " reads it"}}
	}
	if kind == "" {
		if !ts.canTell(from[0]) { // it's opened once the person has said yes (look)
		} else if kind = kindByLook(from[0].full); kind == "" {
			return j, badFile{fmt.Errorf("`%s` isn't a picture, a sound, a video or a document Chimera can make something of.", from[0].name)}
		}
	}
	if kind != "" && convertWay(kind, ext) == nil {
		return j, badFile{cantBecome(kind, ext)}
	}
	if why := ts.notesFileRefused(path.Base(j.as)); why != "" {
		return j, badFile{fmt.Errorf("`%s` wasn't made: %s", j.as, why)}
	}
	rel, away := ts.leads(j.as)
	if away == "" {
		if _, err := cleanSavePath(rel); err != nil {
			return j, badFile{fmt.Errorf("`%s` can't be made: %s.", j.as, err)}
		}
		j.as = rel
		return j, nil
	}
	if why := newName(filepath.Base(away)); why != "" {
		return j, badFile{fmt.Errorf("`%s` can't be made: %s.", j.as, why)}
	}
	if in := packageOn(away); in != "" {
		return j, badFile{fmt.Errorf("`%s` is inside `%s`, which its app looks after: nothing is put in there.", j.as, in)}
	}
	to, err := ts.past(ctx, away, wants{kind: "change", make: true, ask: o.gather})
	if err != nil {
		to, err = ts.past(ctx, away, wants{kind: "change", make: true, does: "make " + askName(filepath.Base(away))})
	}
	j.to, j.out = to, true
	return j, err
}

// canTell says whether the model may know what's in a file.
func (ts *toolSet) canTell(pl place) bool {
	o := oneAsk{ts: ts}
	return !pl.outside || o.allowed(Grant{Kind: "read", What: pl.full})
}

// convertEnding is a new file's ending, as convertInto has it.
func convertEnding(name string) string {
	e := strings.ToLower(path.Ext(name))
	return firstNonEmpty(sameEnding[e], e)
}

// kindByLook is what a file with an ending that says nothing holds.
func kindByLook(full string) string {
	st, err := os.Stat(full)
	if err != nil {
		return ""
	}
	x := readFacts(full, filepath.Base(full), st.Size(), func(string) bool { return false })
	switch {
	case x.Kind == "picture":
		return filePicture
	case x.Kind == "audio":
		return fileSound
	case x.Kind == "video":
		return fileVideo
	case x.Format == "PDF":
		return filePDF
	case x.Kind == "text":
		return fileWords
	}
	return ""
}

// convertWay is how a kind of file becomes one with this ending on this computer, nil when it can't.
func convertWay(kind, ext string) func(*converting) (string, error) {
	mac, ffmpeg, office, chrome := canUse("sips"), canUse("ffmpeg"), canUse("soffice"), chromePath() != ""
	to := convertKinds[ext]
	switch {
	case !slices.Contains(convertInto, ext):
		return nil
	case kind == filePicture && ext == ".pdf":
		return (*converting).picturesPDF
	case kind == filePDF && to == filePicture:
		if drawsPDF() && (ext != ".webp" || chrome || ffmpeg) {
			return (*converting).pdfPictures
		}
	case kind == filePicture && to == filePicture:
		if slices.Contains([]string{".jpg", ".png", ".gif", ".ico", ".icns"}, ext) || mac && ext != ".webp" || (chrome || ffmpeg) && ext == ".webp" || ffmpeg && slices.Contains([]string{".tiff", ".bmp", ".avif"}, ext) {
			return (*converting).picture
		}
	case (kind == fileSound || kind == fileVideo) && to == fileSound:
		if ffmpeg || canUse("afconvert") && soundArgs[ext] != nil {
			return (*converting).sound
		}
	case kind == fileVideo && to == fileVideo:
		if ffmpeg || canUse("avconvert") && slices.Contains([]string{".mp4", ".mov", ".m4v"}, ext) {
			return (*converting).video
		}
	case kind == fileVideo && to == filePicture:
		if (ffmpeg || chrome) && slices.Contains([]string{".gif", ".jpg", ".png"}, ext) {
			return (*converting).frames
		}
	case kind == filePDF && ext == ".pdf":
		if canUse("osascript") || canUse("qpdf") || canUse("pdfunite") {
			return (*converting).pdfPages
		}
	case ext == ".png" || ext == ".jpg":
		if chrome && (kind == filePage || drawsPDF()) && kind != fileSound {
			return (*converting).pagePicture
		}
	case kind == filePDF && !readsPDFs(): // the rest is made from its words
	case kind == filePDF || kind == fileSheet || kind == fileSlides || kind == filePage || kind == fileWords:
		switch ext {
		case ".txt", ".md", ".html", ".docx":
			return (*converting).document
		case ".pdf":
			if chrome || office {
				return (*converting).document
			}
		case ".csv", ".xlsx":
			if kind != filePDF && kind != fileSlides {
				return (*converting).document
			}
		case ".pptx":
			if kind == fileWords {
				return (*converting).document
			}
		case ".rtf", ".odt", ".doc":
			if kind != fileSheet && (canUse("textutil") || office) {
				return (*converting).document
			}
		}
	}
	return nil
}

// drawsPDF says whether something here draws a PDF's pages.
func drawsPDF() bool { return canUse("osascript") || canUse("pdftoppm") }

// cantBecome says what can't be made here, and what can.
func cantBecome(kind, ext string) error {
	var can []string
	for _, e := range convertInto {
		if convertWay(kind, e) != nil && len(can) < 9 {
			can = append(can, e)
		}
	}
	why := ""
	switch to := convertKinds[ext]; {
	case (to == fileSound || to == fileVideo) && (kind == fileSound || kind == fileVideo) && !(kind == fileSound && to == fileVideo):
		why = " (that needs " + needsFFmpeg("") + ")"
	case kind == filePDF && !readsPDFs():
		why = " (Chimera reads PDFs on a Mac only)"
	case ext == ".pdf" && kind != filePicture:
		why = " (" + noChromePDF + ")"
	}
	if len(can) == 0 {
		return &noReach{fmt.Sprintf("A %s can't be made into another file on this computer%s.", kind, why), "that can't be made here"}
	}
	if ext == "" {
		ext = "that"
	}
	return &noReach{fmt.Sprintf("No %s from a %s on this computer%s. What works here: %s.", ext, kind, why, strings.Join(can, ", ")), "no " + ext + " can be made here"}
}

// convertQuestion is what the person is asked.
func (ts *toolSet) convertQuestion(jobs []convertJob) Ask {
	jobs = slices.DeleteFunc(slices.Clone(jobs), func(j convertJob) bool { return j.no != nil })
	j := jobs[0]
	name := func(j convertJob) string {
		if j.out {
			return askPath(j.to.name)
		}
		return askPath(j.as) + " in this chat's folder"
	}
	if len(jobs) > 1 {
		a := Ask{Title: fmt.Sprintf("Make %d new files from the ones in %s?", len(jobs), askName(filepath.Base(filepath.Dir(j.from[0].full)))), Yes: "Make them"}
		for _, j := range jobs {
			a.List = append(a.List, "From "+askPath(j.from[0].name)+": "+name(j))
		}
		a.Lines = []string{fmt.Sprintf("The first: %s, from %s.", name(j), askPath(j.from[0].name)), "The files they're made from stay as they are, and nothing is written over."}
		return a
	}
	from := askPath(j.from[0].name)
	base := askName(filepath.Base(j.from[0].full))
	into := "The new file: " + name(j) + "."
	if k := strings.ToLower(filepath.Ext(j.from[0].full)); convertKinds[convertEnding(j.as)] == filePicture && convertKinds[k] != filePicture && convertKinds[k] != fileVideo && convertKinds[k] != filePage {
		into = "The new file: " + name(j) + ", with a number when it has several pages."
	}
	if more := len(j.from) - 1; more > 0 {
		from, base = fmt.Sprintf("%s and %s", from, countOf(more, "more file", "more files")), countOf(more+1, "file", "files")
	}
	a := Ask{Title: fmt.Sprintf("Make %s from %s?", askName(path.Base(j.as)), base), Yes: "Make it", Lines: []string{"It reads " + from + ".", into, "What it's made from stays as it is, and nothing is written over."}}
	if len(j.from) > 1 {
		for _, f := range j.from {
			a.List = append(a.List, askPath(f.name))
		}
	}
	return a
}

// madeOne is a new file in its place, or one for each of a PDF's pages.
type madeOne struct {
	names   []string
	is, was string
	size    int64
	notes   []string
	taken   bool // a name it was to have was taken
	again   bool // it took the place of one the model had made
}

// takeAway takes a file away that the model itself left in the chat's folder and nobody changed since, so that what it
// makes now has its name. Its old version is kept, as write_file does. (A book made four times from its page was "book
// 2.pdf" each time, and got its name back in two more calls, on Dec 24 2026.)
func (ts *toolSet) takeAway(full, rel string) bool {
	old, err := readReal(full)
	if err != nil || ts.wrote[strings.ToLower(rel)] != bytesSum(old) {
		return false
	}
	root, err := filepath.EvalSymlinks(ts.folder)
	if err == nil {
		_, err = ts.keepVersion(root, rel, old)
	}
	return err == nil && os.Remove(full) == nil
}

func (ts *toolSet) convertOne(ctx context.Context, j convertJob, a toolArgs, how string) (string, string, bool) {
	m, err := ts.convertMake(ctx, j, a, how)
	if err != nil {
		if ctx.Err() != nil {
			return "Stopped: nothing was made.", "Stopped before `" + shortLine(j.as, 80) + "` was made", true
		}
		return fmt.Sprintf("`%s` wasn't made: %s", j.as, sentence(strings.TrimSpace(err.Error()))), "Couldn't make `" + shortLine(j.as, 80) + "`: " + shortLine(strings.TrimSuffix(err.Error(), "."), 100), true
	}
	where := " in this chat's folder"
	if j.out {
		where = ""
	}
	out := fmt.Sprintf("Made `%s`%s: %s, %s.", m.names[0], where, m.is, humanBytes(m.size))
	shown := fmt.Sprintf("Made `%s` (%s, %s)", m.names[0], strings.TrimPrefix(strings.TrimPrefix(m.is, "a "), "an "), humanBytes(m.size))
	if n := len(m.names); n > 1 {
		out = fmt.Sprintf("Made %d pictures%s, one for each page: `%s` to `%s`, %s in all. The first is %s.", n, where, m.names[0], path.Base(m.names[n-1]), humanBytes(m.size), m.is)
		shown = fmt.Sprintf("Made %d pictures, `%s` to `%s`", n, m.names[0], path.Base(m.names[n-1]))
	}
	if m.was != "" {
		out += " It was made from " + m.was + "."
	}
	if m.taken {
		out += " That name was taken, so it has a number."
	}
	if m.again {
		out += " It took the place of the one you had made there."
	}
	for _, n := range m.notes {
		out += " " + asSentence(n)
	}
	from, to := strings.ToLower(filepath.Ext(j.from[0].full)), convertEnding(j.as)
	if ts.converts == nil {
		ts.converts = map[string]int{}
	}
	if ts.converts[from+to]++; ts.converts[from+to] == 2 && len(j.from) == 1 { // one by one: there's a shorter way
		out += fmt.Sprintf(" For all of a folder at once: path `%s`, save_as `*%s`.", path.Join(path.Dir(j.from[0].name), "*"+from), to)
	}
	return out, shown, false
}

// convertEach makes a file of each a pattern named, and goes on past one that can't be made.
func (ts *toolSet) convertEach(ctx context.Context, jobs []convertJob, a toolArgs, how string) (string, string, bool) {
	var done, not []string
	var bytes int64
	notes := map[string]bool{}
	first := ""
	for i, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		var m madeOne
		err := j.no
		if err == nil {
			ts.say(fmt.Sprintf("Making %d of %d: %s…", i+1, len(jobs), shortLine(path.Base(j.as), 60)))
			m, err = ts.convertMake(ctx, j, a, how)
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			why := strings.TrimSuffix(err.Error(), ".")
			if !strings.Contains(why, "`"+j.from[0].name+"`") { // unless it says which file it is
				why = "`" + filepath.Base(j.from[0].full) + "`: " + why
			}
			not = append(not, why)
			continue
		}
		if first == "" {
			first = fmt.Sprintf("`%s` (%s)", m.names[0], m.is)
		}
		done, bytes = append(done, m.names...), bytes+m.size
		for _, n := range m.notes {
			notes[n] = true
		}
	}
	var out strings.Builder
	switch {
	case len(done) == 0 && ctx.Err() != nil:
		return "Stopped: nothing was made.", "Stopped before anything was made", true
	case len(done) == 0:
		return "None was made. " + asSentence(strings.Join(not[:min(len(not), 5)], "; ")), "Couldn't make any of " + countOf(len(jobs), "file", "files"), true
	case ctx.Err() != nil:
		fmt.Fprintf(&out, "The person stopped it after %d of %d. ", len(done), len(jobs))
	}
	fmt.Fprintf(&out, "Made %s, %s in all, the first %s.", countOf(len(done), "new file", "new files"), humanBytes(bytes), first)
	if len(not) > 0 {
		fmt.Fprintf(&out, " Not made, %d: %s", len(not), asSentence(strings.Join(not[:min(len(not), 8)], "; ")))
	}
	for _, n := range slices.Sorted(maps.Keys(notes)) {
		out.WriteString(" " + asSentence(n))
	}
	shown := fmt.Sprintf("Made %s from `%s`", countOf(len(done), "new file", "new files"), shortLine(a.Path, 80))
	if len(not) > 0 {
		shown += fmt.Sprintf(" (%d couldn't be made)", len(not))
	}
	return out.String(), shown, ctx.Err() != nil
}

func asSentence(s string) string { return sentence(upperFirst(strings.TrimSpace(s))) }

// convertMake makes one file and puts it in its place.
func (ts *toolSet) convertMake(ctx context.Context, j convertJob, a toolArgs, how string) (m madeOne, err error) {
	defer func() {
		for _, f := range j.from {
			if f.outside {
				ts.did("read "+f.name+" to make "+j.as, how, err != nil)
			}
		}
		if j.out {
			ts.did(j.to.name, how, err != nil)
		}
	}()
	dir, err := os.MkdirTemp("", "chimera-make-*")
	if err != nil {
		return m, errors.New(osWords(err))
	}
	defer os.RemoveAll(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return m, errors.New(osWords(err))
	}
	c := &converting{ts: ts, ctx: ctx, dir: dir, ext: convertEnding(j.as), name: path.Base(j.as), width: int(a.Width), from: float64(a.KeepFrom), till: float64(a.KeepTo)}
	for _, f := range j.from {
		s, err := c.look(f)
		if err != nil {
			return m, err
		}
		c.src = append(c.src, s)
	}
	if c.width < 0 || c.width > 16_384 {
		return m, errors.New("a width is from 1 to 16,384 pixels")
	}
	for i := range c.src {
		if err := c.sized(i); err != nil {
			return m, err
		}
	}
	way := convertWay(c.src[0].kind, c.ext)
	if way == nil {
		return m, cantBecome(c.src[0].kind, c.ext)
	}
	if len(c.src) > 1 {
		if way, err = c.joining(way); err != nil {
			return m, err
		}
	}
	made, err := way(c)
	if err != nil {
		return m, c.plain(err)
	}
	if c.width > 0 && convertKinds[c.ext] != filePicture && convertKinds[c.ext] != fileVideo && c.src[0].kind != filePicture {
		c.note("width is for pictures and videos, so it did nothing")
	}
	all := append([]string{made}, c.more...)
	for _, p := range all {
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			return m, errors.New("nothing came out of it")
		}
		if err := c.check(p, st.Size()); err != nil {
			return m, err
		}
		m.size += st.Size()
	}
	dst, name, err := ts.convertDst(ctx, j)
	if err != nil {
		return m, err
	}
	if len(all) == 1 && !j.out && !slices.ContainsFunc(c.src, func(s srcFile) bool { return s.full == dst }) {
		m.again = ts.takeAway(dst, name)
	}
	for i, p := range all {
		to, called := dst, name
		if len(all) > 1 { // "scan-1.png", by its page
			n := fmt.Sprintf("-%d%s", c.page+i, path.Ext(name))
			to, called = strings.TrimSuffix(dst, path.Ext(name))+n, strings.TrimSuffix(name, path.Ext(name))+n
		}
		free, err := unusedName(to, func(p string) bool { _, e := os.Lstat(p); return e == nil })
		if err != nil {
			return m, err
		}
		if free != to {
			m.taken = true
			called = path.Join(path.Dir(called), filepath.Base(free))
		}
		_ = os.Chmod(p, 0o644)
		if err := moveThing(ctx, p, free); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return m, errors.New("something else took its name meanwhile")
			}
			return m, plainly(err)
		}
		key := called
		if j.out {
			key = free
		}
		ts.leftFile(key, free)
		if j.show > i {
			ts.forThem(free)
		}
		m.names = append(m.names, called)
	}
	m.is, m.notes = c.is, c.notes
	if len(c.src) == 1 {
		m.was = c.src[0].was()
	}
	return m, nil
}

// convertDst is the new file's place: in the chat's folder by Save files' rules, or where the person said it may go.
func (ts *toolSet) convertDst(ctx context.Context, j convertJob) (dst, name string, err error) {
	if j.out {
		if err := makeFolder(filepath.Dir(j.to.full)); err != nil {
			return "", "", errors.New(osWords(err))
		}
		return j.to.full, j.to.name, nil
	}
	if ts.folder == "" {
		if ts.makeFolder == nil {
			return "", "", errors.New("this chat has no folder to put it in")
		}
		if ts.folder, err = ts.makeFolder(); err != nil {
			return "", "", errors.New("Chimera couldn't make this chat a folder to put it in")
		}
	}
	to, tell, _, bad := ts.writeTarget(ctx, j.as, "", "")
	if bad {
		return "", "", errors.New(tell)
	}
	dst, err = saveTarget(to.root, to.rel, true)
	return dst, to.name, err
}

// leftFile is left for a file too big to hold in memory.
func (ts *toolSet) leftFile(file, full string) {
	sum := fileSum(full)
	ts.lastFile, ts.lastSum = file, sum
	if ts.wrote == nil {
		ts.wrote = map[string]string{}
	}
	ts.wrote[strings.ToLower(file)] = sum
}

// look sees what a file is, by what's in it rather than its name.
func (c *converting) look(f place) (srcFile, error) {
	st, err := os.Stat(f.full)
	if err != nil {
		return srcFile{}, fmt.Errorf("`%s`: %s", f.name, osWords(err))
	}
	if real, _ := realPath(f.full); foldPath(real) != foldPath(f.full) {
		return srcFile{}, fmt.Errorf("`%s` leads somewhere else now", f.name)
	}
	if st.Size() == 0 {
		return srcFile{}, fmt.Errorf("`%s` is empty", f.name)
	}
	if f.outside && holdsKey(f.full) {
		return srcFile{}, c.ts.staysClosed(f.name, holdsPrivateKey, false)
	}
	if inCloudOnly(st) {
		c.say("fetching %s from the cloud…", shortLine(filepath.Base(f.full), 40))
	}
	s := srcFile{full: f.full, name: f.name, ext: strings.ToLower(filepath.Ext(f.full)), size: st.Size()}
	s.x = readFacts(f.full, filepath.Base(f.full), st.Size(), func(string) bool { return false })
	named, found := convertKinds[s.ext], ""
	switch {
	case s.x.Kind == "picture":
		found = filePicture
	case s.x.Kind == "audio", s.x.Kind == "video" && s.x.Width == 0 && named == fileSound:
		found = fileSound
	case s.x.Kind == "video":
		found = fileVideo
	case s.x.Format == "PDF":
		found = filePDF
	}
	switch {
	case found != "":
		s.kind = found
	case named == filePDF, (named == filePicture || named == fileSound || named == fileVideo) && looksText(readHead(f.full, 4096)):
		return s, fmt.Errorf("`%s` isn't a %s, whatever its name says", f.name, named)
	case named != "":
		s.kind = named
	case s.x.Kind == "text":
		s.kind = fileWords
	default:
		return s, fmt.Errorf("`%s` isn't a picture, a sound, a video or a document Chimera can make something of", f.name)
	}
	if e := endingOf[s.x.Format]; e != "" { // the programs go by the ending
		s.ext = e
	} else if found == "" {
		return s, s.asText()
	}
	return s, nil
}

var (
	startsPage = regexp.MustCompile(`(?is)^\s*(?:<\?xml[^>]*>\s*|<!--.*?-->\s*)*<(?:!doctype html|html|head|meta|title|style|body|table|div)\b`)
	mailEnding = regexp.MustCompile(`^\.(?:eml|emlx|mht|mhtml)$`)
)

// asText has a file that's text go by what it is. What banks, shops and office programs on the web give out as an .xls or
// a .doc is often a web page with a table, or text in columns, which Excel opens as well; and a script is text.
func (s *srcFile) asText() error {
	head := readHead(s.full, 4096)
	utf16 := bytes.HasPrefix(head, []byte("\xFE\xFF")) || bytes.HasPrefix(head, []byte("\xFF\xFE"))
	if isDocument(head) || !utf16 && bytes.ContainsFunc(head, func(r rune) bool { return r < ' ' && !strings.ContainsRune("\t\n\r\f", r) }) {
		return nil // or it's damaged, as its reader will say
	}
	start := bytes.TrimPrefix(head, []byte("\xEF\xBB\xBF"))
	if utf16 {
		start = utf16Text(head[2:len(head)&^1], head[0] == 0xFE)
	}
	page := startsPage.Match(start)
	switch {
	case s.kind == filePage, textEnding[s.ext] && !page:
	case mailEnding.MatchString(s.ext):
		return fmt.Errorf("`%s` is a mail or a page as it was sent, with all that came along in one file, which Chimera makes nothing of: read_file shows what's in it", s.name)
	case page:
		s.ext, s.kind = ".html", filePage
	case bytes.Contains(start, []byte(`progid="Excel.Sheet"`)), bytes.Contains(start, []byte("<Workbook")):
		return fmt.Errorf("`%s` is written as Excel 2003's XML, which Chimera makes nothing of: read_file shows what's in it, and the person can save it as .xlsx", s.name)
	case bytes.Contains(start, []byte(`progid="Word.Document"`)): // which the Mac's own converter reads
	case s.kind == fileSheet:
		s.ext = ".csv"
	default:
		s.ext, s.kind = ".txt", fileWords
	}
	return nil
}

// textEnding are the endings of text that's read by them.
var textEnding = map[string]bool{".md": true, ".markdown": true, ".txt": true, ".text": true, ".log": true, "": true, ".csv": true, ".tsv": true}

// sized finds out how big a picture is where the beginning of its file doesn't say (a TIFF, a camera's own file), and
// refuses one too big to work on: a small file can hold a picture that takes all of the memory.
func (c *converting) sized(i int) error {
	s := &c.src[i]
	if s.kind != filePicture {
		return nil
	}
	if s.x.Width == 0 && s.x.Format != "SVG" && canUse("sips") {
		in, err := c.in(i)
		if err != nil {
			return err
		}
		said, _ := c.program(time.Minute, nil, "sips", "-g", "pixelWidth", "-g", "pixelHeight", in)
		if s.x.Width, s.x.Height = sipsSaid(said); c.ctx.Err() != nil {
			return c.ctx.Err()
		}
	}
	if pixels(s.x.Width, s.x.Height) > pictureMost {
		return fmt.Errorf("`%s` is %s × %s pixels, too big a picture to work on here", s.name, fmtNum(s.x.Width), fmtNum(s.x.Height))
	}
	return nil
}

// pixels is how many a picture has. Its sides may be anything a file says, past what whole numbers can multiply.
func pixels(w, h int) float64 { return float64(w) * float64(h) }

// highAt is how high a picture of w × h pixels gets when it's made wide pixels wide. A tall narrow one comes to
// billions of pixels that way: past most it's refused.
func highAt(w, h, wide int, most float64, ext string) (int, error) {
	high := max(math.Round(float64(h)*float64(wide)/float64(w)), 1)
	if float64(wide)*high > most {
		return 0, fmt.Errorf("%s pixels wide it would be %s high, too big a picture to make here", fmtNum(wide), fmtNum(int(min(high, 1e15))))
	}
	return int(high), tooLong(wide, int(high), ext)
}

// endingOf is the ending of a file by what's in it.
var endingOf = map[string]string{"PNG": ".png", "JPEG": ".jpg", "GIF": ".gif", "WebP": ".webp", "HEIC": ".heic", "AVIF": ".avif", "PDF": ".pdf", "WAV": ".wav", "FLAC": ".flac", "MP3": ".mp3"}

// was says what a file it was made from is: "a HEIC picture, 4032 × 3024, 3.1 MB".
func (s srcFile) was() string {
	is := aOr(strings.ToUpper(strings.TrimPrefix(s.ext, ".")) + " file")
	if k := namedKinds[s.ext]; k != "" {
		is = k
	}
	switch s.kind {
	case filePicture:
		is = sizedPicture(s.x.Format, s.x.Width, s.x.Height)
	case fileSound, fileVideo:
		is = playedFor(s.kind, s.x)
	}
	return is + ", " + humanBytes(s.size)
}

var namedKinds = map[string]string{".docx": "a Word file", ".xlsx": "an Excel file", ".pptx": "a PowerPoint", ".pdf": "a PDF", ".md": "a Markdown file", ".markdown": "a Markdown file", ".txt": "a text file", ".html": "a web page", ".htm": "a web page", ".doc": "an older Word file", ".xls": "an older Excel file", ".ppt": "an older PowerPoint"}

// aOr puts "a" or "an" before a word or a file's kind, as it's said: an MP3, a HEIC.
func aOr(s string) string {
	kind, _, _ := strings.Cut(s, " ")
	spelled := len(kind) > 1 && strings.ToUpper(kind) == kind && !slices.Contains([]string{"HEIC", "FLAC", "MOV", "ODT", "WAV", "RTF"}, kind)
	if s != "" && (strings.ContainsRune("AEIOaeio", rune(s[0])) || spelled && strings.ContainsRune("FHLMNRSX", rune(s[0])) || kind == "RTF") {
		return "an " + s
	}
	return "a " + s
}

func sizedPicture(format string, w, h int) string {
	s := aOr(firstNonEmpty(format, "picture"))
	if format != "" {
		s += " picture"
	}
	if w > 0 && h > 0 {
		s += fmt.Sprintf(", %d × %d", w, h)
	}
	return s
}

func playedFor(kind string, x fileFacts) string {
	s := aOr(firstNonEmpty(x.Format, kind))
	if x.Format != "" {
		s += " " + kind
	}
	if x.Width > 0 && x.Height > 0 {
		s += fmt.Sprintf(", %d × %d", x.Width, x.Height)
	}
	if x.Secs > 0 {
		s += ", " + clockWords(x.Secs)
	}
	return s
}

// clockWords is a length as a player shows it: "1:22", "0:04.5", "1:02:03".
func clockWords(secs float64) string {
	n := int(secs)
	s := fmt.Sprintf("%d:%02d", n/60%60, n%60)
	if n >= 3600 {
		s = fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	if t := int(secs*10+0.5) % 10; t > 0 && n < 60 && secs < float64(n)+0.95 {
		s += fmt.Sprintf(".%d", t)
	}
	return s
}

// check looks at what was made: a real file of its kind.
func (c *converting) check(made string, size int64) error {
	x := readFacts(made, "made"+c.ext, size, func(string) bool { return false })
	bad := fmt.Errorf("what came out isn't a sound %s file, so it wasn't kept", c.ext)
	switch convertKinds[c.ext] {
	case filePicture:
		if x.Kind != "picture" && c.ext != ".ico" && c.ext != ".icns" {
			return bad
		}
		if c.is == "" {
			c.is = sizedPicture(x.Format, x.Width, x.Height)
		}
	case fileSound:
		if x.Kind != "audio" && x.Kind != "video" && c.ext != ".caf" {
			return bad
		}
		if x.Secs == 0 && c.ext != ".aac" { // nothing in one says it
			x.Secs = c.playsFor(made)
		}
		x.Format = strings.ToUpper(c.ext[1:])
		if c.is == "" {
			c.is = playedFor("sound", x)
		}
	case fileVideo:
		if x.Kind != "video" {
			return bad
		}
		if x.Secs == 0 {
			x.Secs = c.playsFor(made)
		}
		x.Format = strings.ToUpper(c.ext[1:])
		if c.is == "" {
			c.is = playedFor("video", x)
		}
	case filePDF:
		if x.Format != "PDF" {
			return bad
		}
	}
	if c.is == "" {
		c.is = aOr(strings.ToUpper(c.ext[1:]) + " file")
	}
	return nil
}

// plain is what a program's failure is to the model, the rest for the log.
func (c *converting) plain(err error) error {
	var pe *programErr
	if errors.As(err, &pe) {
		log.Printf("convert_file: %s from %s: %v", c.ext, c.src[0].ext, pe)
		if pe.notStarted() {
			return fmt.Errorf("%s couldn't be started on this computer, so nothing was made. The file itself may be fine", map[bool]string{true: "LibreOffice", false: pe.name}[pe.name == "soffice"])
		}
		if len(c.src) > 1 {
			return errors.New("one of the files couldn't be read: it may be damaged, or of a kind this computer doesn't know")
		}
		return fmt.Errorf("`%s` couldn't be read: it may be damaged, locked, or of a kind this computer doesn't know", c.src[0].name)
	}
	return plainly(err)
}

// joining is how several files become one.
func (c *converting) joining(way func(*converting) (string, error)) (func(*converting) (string, error), error) {
	same := true
	for _, s := range c.src[1:] {
		same = same && s.kind == c.src[0].kind
	}
	kind := c.src[0].kind
	switch {
	case same && kind == filePicture && c.ext == ".pdf":
		return way, nil
	case same && kind == filePicture && c.ext == ".gif":
		return (*converting).picturesGIF, nil
	case same && kind == filePicture:
		return nil, fmt.Errorf("several pictures go into one .pdf, a page each, or one .gif, which shows them in turn; `*%s` as save_as makes one of each", c.ext)
	case (kind == fileSound || kind == fileVideo) && convertKinds[c.ext] == fileSound:
		for _, s := range c.src {
			if s.kind != fileSound && s.kind != fileVideo {
				return nil, fmt.Errorf("`%s` has no sound to put with it", s.name)
			}
		}
		return way, nil
	case same && kind == fileVideo && convertKinds[c.ext] == fileVideo:
		if !canUse("ffmpeg") {
			return nil, errors.New("joining videos needs " + needsFFmpeg(" on this computer"))
		}
		return way, nil
	case same && kind == filePDF && c.ext == ".pdf":
		return way, nil
	case c.ext == ".pdf":
		for _, s := range c.src {
			if convertWay(s.kind, ".pdf") == nil && s.kind != filePDF {
				return nil, fmt.Errorf("`%s` can't be a part of a PDF here", s.name)
			}
		}
		return (*converting).joinedPDF, nil
	case c.ext == ".txt" || c.ext == ".md" || c.ext == ".docx" || c.ext == ".html":
		for _, s := range c.src {
			if s.kind == filePicture || s.kind == fileSound || s.kind == fileVideo {
				return nil, fmt.Errorf("`%s` has no words to put with them: a .pdf takes pictures too", s.name)
			}
		}
		return way, nil
	case same && kind == fileSheet && c.ext == ".xlsx":
		return way, nil
	}
	return nil, fmt.Errorf("these can't be joined into one %s file", c.ext)
}
