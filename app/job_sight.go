package main

// What a job on another computer is shown (Dec 24 2026, the user's "critics that can't see"). Only words went with a
// job until then, so a model that was to say how a page or a document looks judged its code, or guessed: on Dec 21
// the critics of two websites found nothing of what two judges saw at once.
//
// From tool set 15 on a job's show names pictures, PDFs and pages of the chat's folder. A picture goes as an engine
// that sees would get it (engineCopy), a PDF's pages side by side on as few sheets as still show them (pdfSheets),
// and a page as it looks on a computer's screen and on a phone's, with what Chimera found when it opened it there.
// Such a job goes only to a model that sees, on a computer that passes pictures on (NeedCaps, DeviceView.Can).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	jobShowMost  = 12    // things one job is shown
	jobPicsMost  = 16    // and the pictures that makes
	jobSheetFour = 24    // pages of a PDF that still go four to a sheet; more go nine to one
	sheetTokens  = 1_024 // what a sheet takes of a model's window at most: InferSSD shrinks what takes more
)

// jobSight is one thing a job is shown.
type jobSight struct {
	rel      string // its path in the chat's folder
	kind     string // "picture", "pdf" or "page"
	from, to int    // which of a PDF's pages (0: from its first, to its last)
}

// jobPicture is a picture as it goes with a job.
type jobPicture struct {
	says string // what it shows, for the words beside it
	data []byte // a JPEG
	w, h int
}

func (p jobPicture) tokens() int { return pictureTokens(p.w, p.h, 0) }

// pdfPagesRe is some pages of a PDF, as models name them: "report.pdf#3-6", "report.pdf page 3", "report.pdf, pages 3 to 6".
var pdfPagesRe = regexp.MustCompile(`(?i)^(.*\.pdf)\s*(?:#\s*(?:pages?\s*=?\s*)?|[\s,:]+(?:pages?|pp?\.?)?\s*)(\d+)(?:\s*(?:-|–|to)\s*(\d+))?\s*$`)

// jobSightOf is a path as start_jobs' show gives it, and the pages of a PDF it names.
func jobSightOf(s string) (p string, from, to int) {
	s = strings.TrimSpace(s)
	m := pdfPagesRe.FindStringSubmatch(s)
	if m == nil {
		return s, 0, 0
	}
	from, _ = strconv.Atoi(m[2])
	if to, _ = strconv.Atoi(m[3]); to == 0 {
		to = from
	}
	return strings.TrimSpace(m[1]), min(from, to), max(from, to)
}

// jobSights reads what a job is to be shown, and says what of it can't be.
func (ts *toolSet) jobSights(list []string) ([]jobSight, error) {
	var out []jobSight
	for _, given := range list {
		p, from, to := jobSightOf(given)
		if p == "" {
			continue
		}
		s := jobSight{from: from, to: to}
		page, _ := ts.pageQuery(p)
		page, _, _ = strings.Cut(page, "#")
		full, rel, err := ts.where(page)
		if err != nil {
			return nil, errors.New(strings.TrimSuffix(err.Error(), "."))
		}
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("`%s` isn't a file that can be shown", firstOf(rel, page))
		}
		s.rel = rel
		x := readFacts(full, rel, st.Size(), func(string) bool { return false })
		switch {
		case x.Format == "PDF" && !readsPDFs():
			return nil, fmt.Errorf("`%s` is a PDF, and Chimera draws a PDF's pages on a Mac only", rel)
		case x.Format == "PDF":
			s.kind = "pdf"
		case isPageFile(rel) && chromePath() == "":
			return nil, fmt.Errorf("`%s` can't be opened here to show how it looks: there's no Chrome on this computer", rel)
		case isPageFile(rel):
			s.kind = "page"
		case x.Kind == "picture" && x.Format != "SVG":
			s.kind = "picture"
		default:
			return nil, fmt.Errorf("`%s` can't be shown (show takes pictures, PDFs and .html pages): the words of a file go along in files", rel)
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) > jobShowMost {
		return nil, fmt.Errorf("it's shown %d things, and one job takes %d: split it", len(out), jobShowMost)
	}
	return out, nil
}

// jobShows makes the pictures of what a job is shown, and the words that say which is which. ts is the job's own
// (forJob): a page is opened with it, as check_page does.
func (ts *toolSet) jobShows(ctx context.Context, sights []jobSight) (pics []jobPicture, words string, err error) {
	var list, more strings.Builder
	add := func(p jobPicture) {
		pics = append(pics, p)
		fmt.Fprintf(&list, "\n%d. %s", len(pics), p.says)
	}
	for _, s := range sights {
		full, _, err := ts.where(s.rel)
		if err != nil {
			return nil, "", errors.New(strings.TrimSuffix(err.Error(), "."))
		}
		switch s.kind {
		case "picture":
			st, err := os.Stat(full)
			if err != nil {
				return nil, "", fmt.Errorf("`%s` can't be opened: %s", s.rel, osWords(err))
			}
			x := readFacts(full, s.rel, st.Size(), func(string) bool { return false })
			data, w, h, filled, err := engineCopy(ctx, full, x)
			if err != nil {
				return nil, "", fmt.Errorf("`%s` can't be shown: %s", s.rel, strings.TrimSuffix(err.Error(), "."))
			}
			says := fmt.Sprintf("`%s`, %s", s.rel, aOr(factsWords(x, st.Size(), 1)))
			if filled != "" {
				says += fmt.Sprintf(" (its see-through parts are filled with plain %s grey here)", filled)
			}
			add(jobPicture{says, data, w, h})
		case "pdf":
			sheets, pages, err := pdfSheets(ctx, ts.app.dataDir, full, s.from, s.to, 0)
			if err != nil {
				return nil, "", fmt.Errorf("`%s` can't be shown: %s", s.rel, strings.TrimSuffix(err.Error(), "."))
			}
			last, shown := 0, 0
			for _, sh := range sheets {
				if len(pics) == jobPicsMost {
					break
				}
				shown++
				says := fmt.Sprintf("pages %d to %d of `%s`, side by side, each under its number", sh.from, sh.to, s.rel)
				if sh.from == sh.to {
					says = fmt.Sprintf("page %d of `%s`", sh.from, s.rel)
				}
				add(jobPicture{says, sh.data, sh.w, sh.h})
				last = sh.to
			}
			fmt.Fprintf(&more, "\n`%s` has %s.", s.rel, countOf(pages, "page", "pages"))
			if to := firstPos(s.to, pages); last < min(to, pages) {
				fmt.Fprintf(&more, " Pages %d on aren't among the pictures.", last+1)
			}
			more.WriteString(pagesSaid(ctx, ts.app.dataDir, full, sheets[:shown]))
		case "page":
			for _, scr := range []struct{ arg, says string }{{`"desktop"`, "on a computer's screen"}, {`"phone"`, "on a phone's"}} {
				if len(pics) == jobPicsMost {
					break
				}
				ts.lastPic = nil
				said, _, bad := ts.checkPage(ctx, toolArgs{Path: s.rel, FullPage: json.RawMessage("true"), Screen: json.RawMessage(scr.arg)})
				if ctx.Err() != nil {
					return nil, "", ctx.Err()
				}
				if ts.lastPic == nil {
					if bad {
						return nil, "", fmt.Errorf("`%s` couldn't be opened: %s", s.rel, shortLine(said, 300))
					}
					continue
				}
				data, err := ts.pictures.sessions.Copy(ts.pictures.chat, ts.lastPic.Sum)
				if err != nil {
					return nil, "", fmt.Errorf("`%s` couldn't be shown: %v", s.rel, err)
				}
				add(jobPicture{fmt.Sprintf("`%s` as it looks %s", s.rel, scr.says), data, ts.lastPic.W, ts.lastPic.H})
				fence := tickFence(said)
				fmt.Fprintf(&more, "\n\nWhat Chimera found as it opened `%s` %s (picture %d):\n%s\n%s\n%s", s.rel, scr.says, len(pics), fence, capRunes(said, 5000), fence)
			}
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
	}
	ts.lastPic = nil
	if len(pics) == 0 {
		return nil, "", errors.New("nothing of what it was to be shown could be")
	}
	head := "You're shown " + countOf(len(pics), "picture", "pictures, in this order") + ":"
	return pics, "\n\n" + head + list.String() + more.String(), nil
}

func firstPos(ns ...int) int {
	for _, n := range ns {
		if n > 0 {
			return n
		}
	}
	return 0
}

// pageSheet is some pages of a PDF on one picture, a JPEG.
type pageSheet struct {
	from, to int
	data     []byte
	w, h     int
	pages    []int     // the pages on it
	down     []float64 // and how far down each goes, of 1
}

// pdfDrawn draws one page of a PDF (a variable, for tests).
var pdfDrawn = func(ctx context.Context, dataDir, file string, page, px int) (img image.Image, pages int, err error) {
	dir, err := os.MkdirTemp("", "chimera-pdf-page-*")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(dir)
	png := filepath.Join(dir, "page.png")
	pages, _, _, err = renderPDFPage(ctx, dataDir, file, page, px, png)
	if err != nil {
		var np pdfNoPage
		if errors.As(err, &np) {
			pages = np.pages
		}
		return nil, pages, err
	}
	img, err = decodeFile(png)
	return img, pages, err
}

// sheetEach is how many pages of a PDF share a sheet when n of them are shown.
func sheetEach(n int) int {
	switch {
	case n <= 3:
		return 1
	case n <= jobSheetFour:
		return 4
	}
	return 9
}

// sheetsOf is how many pictures the pages of a PDF that a job is shown will make.
func (ts *toolSet) sheetsOf(ctx context.Context, s jobSight) int {
	full, _, err := ts.where(s.rel)
	if err != nil || ts.app == nil {
		return 1
	}
	_, pages, _ := pdfDrawn(ctx, ts.app.dataDir, full, max(s.from, 1), 128)
	n := max(min(firstPos(s.to, pages), pages)-max(s.from, 1)+1, 1)
	return min((n+sheetEach(n)-1)/sheetEach(n), jobPicsMost)
}

// pdfSheets draws pages from to to of a PDF (0: all of them), or only the ones named, on sheets of each pages (0: one page
// to a picture for up to three pages, then four, then nine), each page under its number, and says how many pages the PDF has.
func pdfSheets(ctx context.Context, dataDir, full string, from, to, each int, only ...int) (sheets []pageSheet, pages int, err error) {
	from = max(from, 1)
	if len(only) > 0 {
		from = only[0]
	}
	first, pages, err := pdfDrawn(ctx, dataDir, full, from, pdfLookPx)
	if err != nil {
		var np pdfNoPage
		switch {
		case errors.As(err, &np):
			return nil, np.pages, fmt.Errorf("it has %s, so there's no page %d", countOf(np.pages, "page", "pages"), from)
		case errors.Is(err, errPDFLocked):
			return nil, 0, errors.New("it's locked with a password")
		}
		return nil, 0, err
	}
	if to = min(firstPos(to, pages), pages); to < from {
		to = from
	}
	n := to - from + 1
	number := func(i int) int { return from + i }
	if len(only) > 0 {
		only = slices.DeleteFunc(slices.Clone(only), func(p int) bool { return p > pages })
		n, number = len(only), func(i int) int { return only[i] }
	}
	if each <= 0 {
		each = sheetEach(n)
	}
	if most := each * jobPicsMost; n > most {
		n, to = most, from+most-1
	}
	drawn := make([]image.Image, n)
	drawn[0] = first
	errs := make([]error, n)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := 1; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() == nil {
				drawn[i], _, errs[i] = pdfDrawn(ctx, dataDir, full, number(i), map[bool]int{true: pdfLookPx, false: describePx}[each == 1])
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, pages, ctx.Err()
	}
	for i := 0; i < n; i += each {
		sh := pageSheet{from: number(i), to: number(min(i+each, n) - 1)}
		var pics []image.Image
		var names []string
		for k := i; k < min(i+each, n); k++ {
			if errs[k] != nil {
				return nil, pages, fmt.Errorf("page %d couldn't be drawn (%v)", number(k), errs[k])
			}
			pics, names = append(pics, drawn[k]), append(names, fmt.Sprintf("page %d", number(k)))
			sh.pages, sh.down = append(sh.pages, number(k)), append(sh.down, contentEnds(drawn[k]))
		}
		if sh.data, sh.w, sh.h, err = sheetOf(pics, names); err != nil {
			return nil, pages, err
		}
		sheets = append(sheets, sh)
	}
	return sheets, pages, nil
}

// sheetOf is pictures side by side on one, each whole, under its name, as large as a model gets a picture (sheetTokens).
// One picture alone is that picture.
func sheetOf(pics []image.Image, names []string) (data []byte, w, h int, err error) {
	if len(pics) == 0 {
		return nil, 0, 0, errors.New("there's nothing to put on it")
	}
	var out *image.RGBA
	if len(pics) == 1 {
		small := shrink(pics[0], describePx)
		w, h = side32(small.Rect.Dx()), side32(small.Rect.Dy())
		out = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Rect, resample(small, w, h), image.Point{}, draw.Src)
	} else {
		tall := 0.0 // the tallest of them, for its width
		for _, p := range pics {
			b := p.Bounds()
			tall = max(tall, float64(b.Dy())/float64(max(b.Dx(), 1)))
		}
		cols, cw := sheetGrid(len(pics), tall)
		const gap, band = 8, 22
		ch := int(float64(cw)*tall + 0.5)
		rows := (len(pics) + cols - 1) / cols
		w, h = side32up(gap+cols*(cw+gap)), side32up(gap+rows*(band+ch+gap))
		out = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Rect, image.NewUniform(color.Gray{70}), image.Point{}, draw.Src)
		for i, p := range pics {
			x, y := gap+i%cols*(cw+gap), gap+i/cols*(band+ch+gap)
			vmcLabel(out, x, y, names[i], 2, color.White, color.Black, nil)
			b := p.Bounds()
			f := min(float64(cw)/float64(max(b.Dx(), 1)), float64(ch)/float64(max(b.Dy(), 1)))
			small := resample(p, max(1, int(float64(b.Dx())*f)), max(1, int(float64(b.Dy())*f)))
			at := image.Rect(x, y+band, x+small.Rect.Dx(), y+band+small.Rect.Dy())
			draw.Draw(out, at, image.White, image.Point{}, draw.Src)
			draw.Draw(out, at, small, image.Point{}, draw.Over)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}

func side32up(n int) int { return (n + 31) / 32 * 32 }

// sheetGrid is how many of n pictures, tall times as high as wide, stand side by side on a sheet, and how wide each is:
// as wide as they can be with the sheet within sheetTokens and describePx across.
func sheetGrid(n int, tall float64) (cols, cw int) {
	const gap, band = 8, 22
	for c := 1; c <= n; c++ {
		rows := (n + c - 1) / c
		for w := describePx; w > 128; w -= 32 {
			each := (w - gap*(c+1)) / c
			h := side32up(gap + rows*(band+int(float64(each)*tall+0.5)+gap))
			if w/32*(h/32) > sheetTokens || h > describePx*3/2 {
				continue
			}
			if each > cw {
				cols, cw = c, each
			}
			break
		}
	}
	if cw == 0 {
		cols = int(math.Ceil(math.Sqrt(float64(n))))
		cw = max(48, (describePx-gap*(cols+1))/cols)
	}
	return cols, cw
}

// asImages is pictures as a message to a model in Ollama carries them (ChatMessage.Images).
func asImages(pics []jobPicture) *pictureData {
	if len(pics) == 0 {
		return nil
	}
	var data pictureData
	for _, p := range pics {
		data = append(data, base64.StdEncoding.EncodeToString(p.data))
	}
	return &data
}

// seesFor says whether a computer's model can be shown a job's pictures.
func seesFor(d DeviceView, m ModelInfo) bool {
	return m.HasCap("vision") && slices.Contains(d.Can, "images")
}

// blindOn says whether the model a job names is there, and only doesn't see.
func (j *remoteJob) blindOn(ds []DeviceView) bool {
	if !j.sees || j.Model == "" || slices.ContainsFunc(ds, j.fitsOn) {
		return false
	}
	if _, small := j.tooSmall(ds); small {
		return false
	}
	return slices.ContainsFunc(ds, (&remoteJob{Model: j.Model, Computer: j.Computer}).fitsOn)
}

// tooSmall is the model a job names when that's there and could do it but for its window. On Dec 25 2026 a lead that had
// named a model of 26 billion parameters to look at three pages heard that it doesn't see pictures, and told its person so:
// it does, and had 8,192 tokens on that computer.
func (j *remoteJob) tooSmall(ds []DeviceView) (m ModelInfo, small bool) {
	for _, d := range ds {
		if j.Model == "" || j.need == 0 || j.Computer != "" && d.ID != j.Computer || j.not[d.ID] {
			continue
		}
		o, ok := deviceModel(d, j.Model)
		if !ok || j.sees && !seesFor(d, o) {
			continue
		}
		if o.CtxMax <= 0 || o.CtxMax >= j.need {
			return ModelInfo{}, false
		}
		if o.CtxMax > m.CtxMax {
			m, small = o, true
		}
	}
	return m, small
}

// roomier gives a job whose lead chose a model with too small a window to another that can do it, on the computer it names
// first, and says so.
func (j *remoteJob) roomier(ds []DeviceView) string {
	m, small := j.tooSmall(ds)
	if !small || slices.ContainsFunc(ds, j.fitsOn) {
		return ""
	}
	model, id, as := j.Model, j.Computer, j.ComputerWas
	said := fmt.Sprintf("%s: %s holds %s at a time, and this job takes about %s with its answer, so ", j.Name, model, countOf(m.CtxMax, "token", "tokens"), fmtNum(j.need))
	if j.Model = ""; id != "" && slices.ContainsFunc(ds, j.fitsOn) {
		return said + "the best model on " + as + " that has the room takes it."
	}
	if j.Computer, j.ComputerWas = "", ""; slices.ContainsFunc(ds, j.fitsOn) {
		return said + "another that has the room takes it."
	}
	j.Model, j.Computer, j.ComputerWas = model, id, as
	return ""
}

// wordsInstead gives a job whose lead chose a model that doesn't see the words of the PDFs and pages it was to be shown,
// and says so. For checking a book's facts a lead named the best models of two computers on Dec 24 2026, and since it
// showed them the PDF, models of 2 and 9 billion parameters got the work in place of two of 35. A picture has no words
// (jobExtras has it shown again), so a job with one still goes to a model that sees.
func (ts *toolSet) wordsInstead(ctx context.Context, j *remoteJob, k jobAsk, files []string, ds []DeviceView) string {
	if !j.blindOn(ds) {
		return ""
	}
	was := *j
	var names []string
	for _, s := range j.sights {
		n := "`" + s.rel + "`"
		if slices.Contains(names, n) {
			continue
		}
		names = append(names, n)
		if !slices.ContainsFunc(files, func(p string) bool { _, rel, err := ts.where(p); return err == nil && strings.EqualFold(rel, s.rel) }) {
			files = append(files, s.rel)
		}
	}
	k.Show = nil
	if _, err := ts.jobExtras(ctx, j, k, files); err != nil || !slices.ContainsFunc(ds, j.fitsOn) {
		*j = was
		return ""
	}
	return fmt.Sprintf("%s: %s doesn't see pictures, so it got the words of %s in place of how %s. To have the looks checked too, show it to a job that names no model.", j.Name, j.Model, andList(names),
		map[bool]string{true: "it looks", false: "they look"}[len(names) == 1])
}

// jobWords is the words of a file that isn't text, for a job: a PDF's page by page, or a document's.
func (ts *toolSet) jobWords(ctx context.Context, full, rel string, st os.FileInfo, head []byte) (string, error) {
	x := readFacts(full, rel, st.Size(), func(string) bool { return false })
	if x.Format == "PDF" {
		if !readsPDFs() {
			return "", fmt.Errorf("`%s` is a PDF, and Chimera reads PDFs on a Mac only", rel)
		}
		said, _, bad := (&toolSet{app: ts.app, set: toolSetPDF}).readPDF(ctx, full, rel, 1, readLinesMax)
		if bad {
			return "", errors.New(strings.TrimSuffix(said, "."))
		}
		return said, nil
	}
	if !isDocument(head) || x.Kind == "3d" {
		return "", errNotWords
	}
	doc, err := documentWords(ctx, full, st, head, false)
	if err != nil {
		tell, _ := documentCant(rel, err)
		return "", errors.New(strings.TrimSuffix(tell, "."))
	}
	return strings.Join(doc.lines, "\n"), nil
}

// errNotWords is a file with no words Chimera reads.
var errNotWords = errors.New("not words")

// numberedSheet is pictures (JPEGs) on one sheet, each under its name.
func numberedSheet(pics [][]byte, names []string) (data []byte, w, h int, err error) {
	imgs := make([]image.Image, len(pics))
	for i, p := range pics {
		if imgs[i], _, err = image.Decode(bytes.NewReader(p)); err != nil {
			return nil, 0, 0, err
		}
	}
	return sheetOf(imgs, names)
}

const lookPagesMost = 16 // pages of a PDF one look shows

// pagesArg reads look_at's pages: "1-12", "3 to 6", 5, [1, 12], or "all". ok is false when it says nothing.
func pagesArg(raw json.RawMessage) (from, to int, ok bool) {
	var ns []int
	for _, m := range regexp.MustCompile(`\d+`).FindAllString(string(raw), 3) {
		n, _ := strconv.Atoi(m)
		ns = append(ns, n)
	}
	switch s := strings.ToLower(string(raw)); {
	case len(ns) == 1:
		return max(ns[0], 1), max(ns[0], 1), true
	case len(ns) >= 2:
		last := ns[len(ns)-1]
		return max(min(ns[0], last), 1), max(ns[0], last, 1), true
	case strings.Contains(s, "all") || strings.Contains(s, "every"):
		return 1, 1 << 20, true
	}
	return 0, 0, false
}

var pageRunRe = regexp.MustCompile(`(\d+)(?:\s*(?:-|–|to)\s*(\d+))?`)

// pickedPages are the pages that look_at's pages names one by one: "5, 10, 17", "1-4 and 9", [5, 10, 17]. nil for one
// page or one stretch of them (pagesArg): "5,10,17" had shown a lead all thirteen from 5 to 17.
func pickedPages(raw json.RawMessage) []int {
	s := strings.TrimSpace(string(raw))
	runs := pageRunRe.FindAllStringSubmatch(s, 40)
	if len(runs) < 2 || len(runs) == 2 && strings.HasPrefix(s, "[") {
		return nil
	}
	seen := map[int]bool{}
	for _, r := range runs {
		from, _ := strconv.Atoi(r[1])
		to := from
		if r[2] != "" {
			to, _ = strconv.Atoi(r[2])
		}
		for p := max(min(from, to), 1); p <= max(from, to) && len(seen) < 1000; p++ {
			seen[p] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// lookPages is look_at for several pages of a PDF, from to to or only those named: drawn side by side on one sheet.
func (ts *toolSet) lookPages(ctx context.Context, full, rel string, from, to int, only []int, a toolArgs) (string, string, bool) {
	couldnt := "Couldn't look at `" + rel + "`"
	short := ""
	if len(only) > lookPagesMost {
		short = fmt.Sprintf(" One look shows at most %d pages: ask for page %d and those after it next.", lookPagesMost, only[lookPagesMost])
		only = only[:lookPagesMost]
	} else if len(only) == 0 && to-from+1 > lookPagesMost {
		to = from + lookPagesMost - 1
		short = fmt.Sprintf(" One look shows at most %d pages: pages \"%d-%d\" gives the next ones.", lookPagesMost, to+1, to+lookPagesMost)
	}
	which := fmt.Sprintf("pages %d to %d", from, to)
	if len(only) > 0 {
		which = pagesWords(only)
	}
	ts.say(fmt.Sprintf("Drawing %s of %s…", which, rel))
	sheets, pages, err := pdfSheets(ctx, ts.app.dataDir, full, from, to, max(to-from+1, len(only)), only...)
	if ctx.Err() != nil {
		return "Stopped.", "Stopped looking at `" + rel + "`", true
	}
	if err != nil {
		return fmt.Sprintf("`%s` can't be looked at: %s.", rel, strings.TrimSuffix(err.Error(), ".")), couldnt, true
	}
	s := sheets[0]
	if s.to >= pages {
		short = ""
	}
	name := fmt.Sprintf("pages %d to %d of `%s`", s.from, s.to, rel)
	if len(only) > 0 {
		name = fmt.Sprintf("%s of `%s`", pagesWords(slices.DeleteFunc(only, func(p int) bool { return p > pages })), rel)
	}
	if ts.showsPictures() {
		if !ts.sees {
			return fmt.Sprintf("%s can't be shown to you in this reply: %s.", upperFirst(name), strings.TrimSuffix(ts.blind, ".")), couldnt, true
		}
		p, err := ts.pictures.keep(s.data, s.w, s.h, "", ts.limit)
		if err != nil {
			return fmt.Sprintf("%s can't be shown to you: Chimera couldn't keep the copy with the chat (%v).", upperFirst(name), err), couldnt, true
		}
		ts.lastPic = &p
		return fmt.Sprintf("Above are %s (it has %s), side by side, each under its number. That shows how they came out, not their small writing: look_at with page shows one of them large.%s%s",
			name, countOf(pages, "page", "pages"), short, pagesSaid(ctx, ts.app.dataDir, full, sheets)), "Looked at " + name, false
	}
	file, err := os.CreateTemp("", "chimera-pages-*.jpg")
	if err != nil {
		return "The pages couldn't be drawn: " + osWords(err) + ".", couldnt, true
	}
	defer os.Remove(file.Name())
	_, werr := file.Write(s.data)
	if cerr := file.Close(); werr != nil || cerr != nil {
		return "The pages couldn't be drawn.", couldnt, true
	}
	x := readFacts(file.Name(), "pages.jpg", int64(len(s.data)), func(string) bool { return false })
	said, shown, bad := ts.lookAt(ctx, lookTarget{full: file.Name(), name: name, what: "pages of a PDF of " + countOf(pages, "page", "pages") + ", side by side, each under its number", x: x, size: int64(len(s.data))}, a)
	if !bad {
		short += pagesSaid(ctx, ts.app.dataDir, full, sheets)
	}
	return said + short, shown, bad
}
