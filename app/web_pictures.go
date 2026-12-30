package main

// Pictures in replies (Dec 2, the user's "Yes, start part 1", after asking whether a chat could
// answer the way Gemini does, with films' posters beside what it says about them). A chat model
// asks for a picture where one helps by writing ![what it shows](picture) in its reply
// (chatPicturesNote, chat_notes.go); Chimera finds one on the web, keeps a copy with the chat
// (KeepCopy, engine_pictures.go) and the page draws it there (app.js, mdPicture).
//
// Chimera never reads a picture link a model wrote, only its words: a page the model read could
// have talked it into writing a link that carries the chat to someone's server, the commonest
// way chat apps leak. It searches Wikipedia and DuckDuckGo for the words, and reads pictures only
// from what they give, through the web reader (websearch.go: public addresses only, no proxy).
// What the chat shows is a JPEG Chimera made itself, served like the chat's other pictures.
//
// Where a picture comes from, in turn: Wikipedia's article on the thing (its lead picture, from
// its REST API, which needs no key); the main picture (og:image) of a page the message's web
// search read; a picture on Wikimedia Commons (the free pictures behind Wikipedia: its own search,
// by their files' names), which has what an article's lead doesn't ("at night"); the main pictures
// of the first pages a DuckDuckGo search finds (pictureWebMax searches a reply, so DuckDuckGo
// isn't hurried; many shops' pages turn programs away, which Chimera leaves at that). One from a
// web page or Commons is shown only once a model that sees has said it shows what was asked for
// or, with none to ask, when its page's title or its file's name names it.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image/jpeg"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	replyPicturesMax  = 12       // pictures one reply may ask for; more stay words
	pictureFindAtOnce = 3        // pictures looked for at once
	pictureWebMax     = 3        // DuckDuckGo searches one reply's pictures may make
	pictureWebPages   = 5        // of a search's results, the pages looked at (at once)
	pictureBytesMax   = 16 << 20 // a picture read at most
	pictureCopyPx     = 1024     // the copy's longest side
	pictureCheckPx    = 512      // what a model that sees is shown to check one
	pictureSmallest   = 120      // a picture smaller than this both ways is an icon
)

// pictureWaitAfter is how long a written reply waits for its pictures (a variable, for tests).
var pictureWaitAfter = 60 * time.Second

// pictureStopped is why a picture looked for when the reply was stopped has none.
const pictureStopped = "stopped before one was found"

// wikiBaseFor is the Wikipedia pictures are looked for on: English Wikipedia, or
// CHIMERA_WIKI_URL (a stand-in, for a test copy). Tests set it.
var wikiBaseFor = func() string {
	if b := strings.TrimSpace(os.Getenv("CHIMERA_WIKI_URL")); b != "" {
		return strings.TrimSuffix(b, "/")
	}
	return "https://en.wikipedia.org"
}

// commonsBaseFor is Wikimedia Commons, or CHIMERA_COMMONS_URL (a stand-in). Tests set it.
var commonsBaseFor = func() string {
	if b := strings.TrimSpace(os.Getenv("CHIMERA_COMMONS_URL")); b != "" {
		return strings.TrimSuffix(b, "/")
	}
	return "https://commons.wikimedia.org"
}

// ReplyPicture is a picture a reply asked for, and what Chimera found for it. A reply keeps
// them (SessionMessage.Pictures) and the page draws each where its words asked for it.
type ReplyPicture struct {
	Desc    string `json:"desc"`              // what the reply asked for, as it wrote it
	State   string `json:"state"`             // "finding", "shown" or "none"
	Sum     string `json:"sum,omitempty"`     // its copy, kept with the chat (GET /api/files/<chat>/<sum>)
	W       int    `json:"w,omitempty"`       // the copy's size in pixels
	H       int    `json:"h,omitempty"`       //
	Page    string `json:"page,omitempty"`    // the page it's on
	Title   string `json:"title,omitempty"`   // that page's title
	Src     string `json:"src,omitempty"`     // where the picture itself was read
	From    string `json:"from,omitempty"`    // "wikipedia", "commons" or "web"
	Checked bool   `json:"checked,omitempty"` // a model that sees said it shows what was asked for
	Why     string `json:"why,omitempty"`     // none: why
}

// ---------- what a reply asks for ----------

var (
	picAskRe        = regexp.MustCompile(`!\[([^\]\n]{1,200})\]\(([^)\n]{0,1000})\)`)
	picInlineCodeRe = regexp.MustCompile("`[^`\n]+`")
	picFenceLineRe  = regexp.MustCompile("(?m)^\\s{0,3}(```|~~~)")
	picFenceOpenRe  = regexp.MustCompile("^(\\s{0,3})(`{3,}|~{3,})")
	picBarePageRe   = regexp.MustCompile(`(?is)<!doctype html.*?</html>`)
	picBareOpenRe   = regexp.MustCompile(`(?is)<!doctype html.*$`)
)

// replyProse is a reply's words outside its code, as the page reads them (app.js messageParts
// and mdInline): fenced blocks (one left open runs to the end), a page written out without a
// fence, and inline code are left out. The pictures a reply asks for and the passages it cites
// (docCites) are read from these.
func replyProse(content string) []string {
	text := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	if !picFenceLineRe.MatchString(text) {
		if loc := picBarePageRe.FindStringIndex(text); loc != nil {
			text = text[:loc[0]] + "\n" + text[loc[1]:]
		} else if loc := picBareOpenRe.FindStringIndex(text); loc != nil {
			text = text[:loc[0]]
		}
	}
	var out, buf []string
	flush := func() {
		if len(buf) > 0 {
			out = append(out, picInlineCodeRe.ReplaceAllString(strings.Join(buf, "\n"), " "))
			buf = nil
		}
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); {
		f := picFenceOpenRe.FindStringSubmatch(lines[i])
		if f == nil {
			buf = append(buf, lines[i])
			i++
			continue
		}
		flush()
		closeRe := regexp.MustCompile(`^\s{0,3}` + regexp.QuoteMeta(f[2][:1]) + `{` + strconv.Itoa(len(f[2])) + `,}\s*$`)
		for i++; i < len(lines); i++ {
			if closeRe.MatchString(lines[i]) {
				i++
				break
			}
		}
	}
	flush()
	return out
}

// pictureAsks are the pictures a reply asks for, in order, each once (by pictureKey), at most
// replyPicturesMax: the words of each ![…](…) in its words, whatever link it wrote (never read).
func pictureAsks(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, prose := range replyProse(content) {
		for _, m := range picAskRe.FindAllStringSubmatch(prose, -1) {
			d := cleanPictureDesc(m[1])
			if d == "" || seen[pictureKey(d)] {
				continue
			}
			seen[pictureKey(d)] = true
			out = append(out, d)
			if len(out) == replyPicturesMax {
				return out
			}
		}
	}
	return out
}

// cleanPictureDesc is what a picture was asked for as, on one line, without quotes or emphasis
// around it: "" when it names nothing but what a picture is ("a photo").
func cleanPictureDesc(alt string) string {
	d := strings.Trim(strings.Join(strings.Fields(alt), " "), `"'*_ `)
	if w, n := pictureWords(d); len(w)+len(n) == 0 {
		return ""
	}
	return d
}

// pictureKey is how a reply's words and its pictures are matched (app.js picKey, the same).
func pictureKey(desc string) string {
	return strings.ToLower(strings.Trim(strings.Join(strings.Fields(desc), " "), `"'*_ `))
}

var pictureStopWords = map[string]bool{"a": true, "an": true, "the": true, "of": true, "in": true, "on": true, "at": true,
	"for": true, "and": true, "or": true, "with": true, "to": true, "from": true, "by": true, "its": true, "his": true,
	"her": true, "their": true, "this": true, "that": true, "as": true, "is": true}

// What a picture is, rather than what it shows.
var pictureKindWords = map[string]bool{"picture": true, "photo": true, "photograph": true, "image": true, "poster": true,
	"screenshot": true, "artwork": true, "closeup": true}

// pictureWords are the words of a picture's description or a page's title that name things
// (lower case, a plural as one, a movie as a film), and apart the ones holding a digit (a year,
// a model number), which must match as they are.
func pictureWords(s string) (words, nums []string) {
	s = strings.ToLower(s)
	for _, w := range warNames {
		s = w.re.ReplaceAllString(s, w.as)
	}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if n := romanNumbers[t]; n != "" {
			t = n
		}
		if strings.IndexFunc(t, unicode.IsDigit) >= 0 {
			nums = append(nums, t)
			continue
		}
		switch t {
		case "movie", "movies", "films":
			t = "film"
		}
		t = pictureSingular(t)
		if len([]rune(t)) < 2 || pictureStopWords[t] || pictureKindWords[t] {
			continue
		}
		words = append(words, t)
	}
	return words, nums
}

// warNames are the world wars' names, however they're written, as one word each: Wikipedia's article on "Call of Duty:
// World War II" is "Call of Duty: WWII", and with the war's number as a sequel's its cover wasn't found.
var warNames = []struct {
	re *regexp.Regexp
	as string
}{
	{regexp.MustCompile(`\b(?:world war (?:ii|2|two)|(?:second|2nd) world war|ww ?(?:ii|2))\b`), "wwii"},
	{regexp.MustCompile(`\b(?:world war (?:i|1|one)|(?:first|1st) world war|ww ?(?:i|1))\b`), "wwi"},
}

// romanNumbers are the numbers sequels carry: "Black Ops III" isn't "Black Ops 6", and is "Black Ops 3".
var romanNumbers = map[string]string{"ii": "2", "iii": "3", "iv": "4", "vi": "6", "vii": "7", "viii": "8", "ix": "9", "xi": "11", "xii": "12", "xiii": "13", "xiv": "14", "xv": "15", "xvi": "16"}

// anotherOfThem says whether a title carries a sequel's number that wasn't asked for (nums): "Black Ops 6" for "Black Ops".
func anotherOfThem(nums, title []string) bool {
	return slices.ContainsFunc(title, func(n string) bool {
		v, err := strconv.Atoi(n)
		return err == nil && v > 1 && v < 100 && !slices.Contains(nums, n)
	})
}

// pictureSingular is a word's plural as one (foxes and fox, cities and city, lamps and lamp);
// both sides of a match go through it, so a word it gets wrong still matches itself.
func pictureSingular(t string) string {
	switch n := len(t); {
	case n > 4 && strings.HasSuffix(t, "ies"):
		return t[:n-3] + "y"
	case n > 4 && (strings.HasSuffix(t, "xes") || strings.HasSuffix(t, "ches") || strings.HasSuffix(t, "shes") || strings.HasSuffix(t, "sses") || strings.HasSuffix(t, "zes")):
		return t[:n-2]
	case n > 3 && strings.HasSuffix(t, "s") && !strings.HasSuffix(t, "ss") && !strings.HasSuffix(t, "us") && !strings.HasSuffix(t, "is"):
		return t[:n-1]
	}
	return t
}

// pictureMatch says how well a page's title names what a picture was asked for: every number
// asked for must be in its title or its description (about), and strong is at least four in
// five of the words in its title (one only in about counting half), fair at least half. Strong
// also needs four in five of the title's own words (without its words in brackets at the end)
// among those asked for, so a title that only holds the words (Dec 3: "Godzilla Minus One
// (soundtrack)" for a made-up "The Minus One", "Where Did Our Love Go (album)" for "A Love
// Supreme (1964 album)", by the Supremes) isn't taken for it unchecked. Nor is a sequel's.
func pictureMatch(desc, title, about string) (strong, fair bool) {
	dw, dn := pictureWords(desc)
	if len(dw)+len(dn) == 0 {
		return false, false
	}
	tw, tn := pictureWords(title)
	aw, an := pictureWords(about)
	for _, n := range dn {
		if !slices.Contains(tn, n) && !slices.Contains(an, n) {
			return false, false
		}
	}
	if len(dw) == 0 {
		return !anotherOfThem(dn, tn), true
	}
	got := 0.0
	for _, w := range dw {
		switch {
		case slices.Contains(tw, w):
			got++
		case slices.Contains(aw, w):
			got += 0.5
		}
	}
	f := got / float64(len(dw))
	return f >= 0.8 && titleAsked(dw, title) && !anotherOfThem(dn, tn), f >= 0.5
}

// titleAsked says whether at least four in five of a title's own words (without its words in
// brackets at the end) are among the words asked for (dw).
func titleAsked(dw []string, title string) bool {
	cw, _ := pictureWords(wikiParenStrip(title))
	if len(cw) == 0 {
		return true
	}
	in := 0
	for _, w := range cw {
		if slices.Contains(dw, w) {
			in++
		}
	}
	return float64(in) >= 0.8*float64(len(cw))
}

var picKindPhraseRe = regexp.MustCompile(`(?i)\b(?:an? |the )?(?:pictures?|photos?|photographs?|images?|posters?|screenshots?)(?: of| for| from)?\b`)

// pictureQuery is what's searched for: the description without what kind of picture it is
// ("poster of The Odyssey (2026 film)" is searched as "The Odyssey (2026 film)").
func pictureQuery(desc string) string {
	q := strings.Trim(strings.Join(strings.Fields(picKindPhraseRe.ReplaceAllString(desc, " ")), " "), " ,:;-–—")
	if q == "" {
		return desc
	}
	return q
}

// ---------- what a reply says around a picture it asks for ----------

// pictureKind is a kind of work whose names are often everyday words (the films Drive, Up and
// Moonlight, the album Thriller), so its name alone finds something else on Wikipedia (Dec 2:
// "Parasite" gave parasitism, "Drive" a band, "Coda" a page of music): what Wikipedia's titles
// call one, the words that ask for one in a message or a reply's line (said), and the words of an
// article's title or description that make it one (is).
type pictureKind struct {
	name     string
	said, is *regexp.Regexp
}

var pictureKinds = []*pictureKind{
	{"film", regexp.MustCompile(`(?i)\b(?:films?|movies?|cinema|documentar(?:y|ies))\b`), regexp.MustCompile(`(?i)\b(?:film|movie|documentary)\b`)},
	{"TV series", regexp.MustCompile(`(?i)\b(?:tv|television|sitcoms?|miniseries|anime|k-?dramas?|(?:shows|series) to (?:watch|binge))\b`),
		regexp.MustCompile(`(?i)\b(?:television|tv series|tv show|sitcom|miniseries|anime|web series)\b`)},
	{"album", regexp.MustCompile(`(?i)\balbums?\b`), regexp.MustCompile(`(?i)\b(?:album|ep|mixtape)\b`)},
	{"novel", regexp.MustCompile(`(?i)\b(?:books?|novels?|novellas?|memoirs?)\b`),
		regexp.MustCompile(`(?i)\b(?:novels?|books?|novellas?|memoirs?|non-?fiction|manga|comics?|story collection)\b`)},
	{"video game", regexp.MustCompile(`(?i)\b(?:video ?games?|games to play|(?:pc|console|indie|switch|xbox|playstation|steam) games?)\b`),
		regexp.MustCompile(`(?i)\bgame\b`)},
}

// of says whether an article is one of the kind.
func (k *pictureKind) of(p wikiArticle) bool {
	return k.is.MatchString(p.Title + " " + p.Description)
}

// pictureKindIn is the first kind a text asks for, nil for none.
func pictureKindIn(text string) *pictureKind {
	text = withoutOwnBook(text)
	for _, k := range pictureKinds {
		if k.said.MatchString(text) {
			return k
		}
	}
	return nil
}

// ownBookRe finds a book that's being made, rather than one to read.
var ownBookRe = regexp.MustCompile(`(?i)\b(?:(?:the|this|that|my|our|your|its)\s+(?:[\w-]+\s+)?book|(?:make|making|create|creating|write|writing|build|building|design|produce|lay out|put together)\s+(?:(?:me|us)\s+)?(?:an?|the|one)\s+(?:[\w-]+\s+){0,3}book)\b`)

// withoutOwnBook is a text without the book it's about making ("two games are missing from the book"): its things were
// looked for as novels (Dec 24 2026), so no article of theirs counted. One whose title comes right after ("the book
// Dune") stays.
func withoutOwnBook(text string) string {
	var b strings.Builder
	from := 0
	for _, at := range ownBookRe.FindAllStringIndex(text, -1) {
		if next, _ := utf8.DecodeRuneInString(strings.TrimLeft(text[at[1]:], " ")); unicode.IsUpper(next) || strings.ContainsRune("\"“‘'*_", next) {
			continue
		}
		b.WriteString(text[from:at[0]])
		from = at[1]
	}
	return b.String() + text[from:]
}

// pictureHint is what a reply says around a picture it asks for: the kind of work it is (from the
// words of its name, of its line, of the person's message, or of the reply before its first
// picture, the first that names one); the year its line gives it ("**Parasite** (2019) – …"),
// when it's a work whose name has none; and the line's words, which the model that checks a
// picture reads.
type pictureHint struct {
	kind *pictureKind
	year string
	line string
}

var (
	picYearRe       = regexp.MustCompile(`\b(18[7-9]\d|19\d\d|20[0-3]\d)\b`)
	picParenRe      = regexp.MustCompile(`\(([^()]{0,40})\)`)
	picAfterParenRe = regexp.MustCompile(`^\s*\([^()]{0,40}\)`)
	picLinkRe       = regexp.MustCompile(`\[([^\]\n]*)\]\([^)\n]*\)`)
	picListLeadRe   = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,3}[.)])\s+`)
	picDashRe       = regexp.MustCompile(`\s[–—-]{1,2}\s|\s\|\s`)
)

// pictureHints are the hints of the pictures a reply asks for (by pictureKey), from the words
// around each in the reply (its line after it, or for a picture on a line of its own the next
// line) and the person's message it answers.
func pictureHints(content, message string) map[string]pictureHint {
	out := map[string]pictureHint{}
	var intro strings.Builder // the reply's words before its first picture
	pictured := false
	for _, prose := range replyProse(content) {
		lines := strings.Split(prose, "\n")
		for i, line := range lines {
			ms := picAskRe.FindAllStringSubmatchIndex(line, -1)
			if len(ms) == 0 {
				if !pictured && intro.Len() < 1500 {
					intro.WriteString(line + "\n")
				}
				continue
			}
			pictured = true
			for j, m := range ms {
				d := cleanPictureDesc(line[m[2]:m[3]])
				if _, ok := out[pictureKey(d)]; d == "" || ok {
					continue
				}
				end := len(line)
				if j+1 < len(ms) {
					end = ms[j+1][0]
				}
				raw := strings.TrimSpace(line[m[1]:end])
				if picStrip(raw) == "" { // a picture on a line of its own: the words under it
					for _, next := range lines[i+1 : min(i+3, len(lines))] {
						if strings.TrimSpace(next) != "" && !picAskRe.MatchString(next) {
							raw = strings.TrimSpace(picListLeadRe.ReplaceAllString(next, ""))
							break
						}
					}
				}
				out[pictureKey(d)] = pictureHintFor(d, raw, message, intro.String())
			}
		}
	}
	return out
}

// pictureHintFor is one picture's hint: raw is its line's words, as the reply wrote them.
func pictureHintFor(desc, raw, message, intro string) pictureHint {
	h := pictureHint{line: picCut(picStrip(raw), 300)}
	for _, text := range []string{pictureQuery(desc), h.line, picCut(message, 2000), intro} {
		if h.kind = pictureKindIn(text); h.kind != nil {
			break
		}
	}
	if h.kind != nil && !picYearRe.MatchString(pictureQuery(desc)) {
		h.year = lineYear(raw, desc)
	}
	return h
}

// lineYear is the year a reply's line gives the work it's about, in brackets by its name as the
// line starts with it ("**Parasite** (2019) – …", "**Parasite (2019)**", "Parasite (2019, Bong
// Joon-ho): …"); "" for none, or when the line starts with another name.
func lineYear(raw, desc string) string {
	name, in := "", ""
	for _, e := range []string{"**", "__", "*", "_"} {
		if strings.HasPrefix(raw, e) {
			if end := strings.Index(raw[len(e):], e); end > 0 {
				name = raw[len(e) : len(e)+end]
				in = name + " " + picAfterParenRe.FindString(raw[len(e)+end+len(e):])
			}
			break
		}
	}
	if name == "" { // no name in bold: the line up to its first dash
		head := raw
		if loc := picDashRe.FindStringIndex(head); loc != nil {
			head = head[:loc[0]]
		}
		name = picCut(head, 120)
		in = name
	}
	core := strings.TrimSpace(wikiParenStrip(pictureQuery(desc)))
	if _, fair := pictureMatch(core, picStrip(name), ""); !fair {
		return ""
	}
	for _, m := range picParenRe.FindAllStringSubmatch(in, -1) {
		if y := picYearRe.FindString(m[1]); y != "" {
			return y
		}
	}
	return ""
}

// wikiParenStrip is a name without the words in brackets at its end ("Kinkaku-ji").
func wikiParenStrip(q string) string {
	if m := wikiParenRe.FindStringSubmatch(q); m != nil {
		return m[1]
	}
	return q
}

// picStrip is a reply's words as read: without other pictures' asks, Markdown's emphasis and code
// marks, links as their words, on one line.
func picStrip(s string) string {
	s = picAskRe.ReplaceAllString(s, " ")
	s = picLinkRe.ReplaceAllString(s, "$1")
	s = strings.NewReplacer("**", "", "__", "", "*", "", "`", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// picCut is s cut to n characters at most, with "…" where it was cut.
func picCut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

// query is what's looked up for desc (pictureQuery, with the year its line gives it in place of
// its own words in brackets: "Severance (2022)" for "Severance (Apple TV+ series)", whose titles
// Wikipedia doesn't have), and want, what an article must name to be it (desc, with that year: a
// number must be there).
func (h pictureHint) query(desc string) (q, want string) {
	q, want = pictureQuery(desc), desc
	if h.year != "" {
		q = wikiParenStrip(q) + " (" + h.year + ")"
		want += " (" + h.year + ")"
	}
	return q, want
}

// webTitleMatch says how well a web page's title names what a picture was asked for: by its name
// without its words in brackets at the end, since a page's title seldom gives a work's year or
// kind ("Watch Severance - Show - Apple TV"; Dec 3: held to the year its line gave it, every page
// found for Severance and The Bear was turned away before a model saw it), unless the title gives
// a year that isn't one asked for. A picture from a page is always checked when a model can check
// it, and that model reads the reply's line, with its year.
func webTitleMatch(desc string, h pictureHint, title string) (strong, fair bool) {
	_, want := h.query(desc)
	if years := picYearRe.FindAllString(want, -1); len(years) > 0 {
		ty := picYearRe.FindAllString(title, -1)
		if len(ty) > 0 && !slices.ContainsFunc(ty, func(y string) bool { return slices.Contains(years, y) }) {
			return false, false
		}
	}
	return pictureMatch(wikiParenStrip(pictureQuery(desc)), title, "")
}

// search is what a search is asked for a work of a kind: q and the kind ("Drive film"), unless q
// says it already.
func (h pictureHint) search(q string) string {
	if h.kind == nil || h.kind.said.MatchString(q) {
		return q
	}
	return q + " " + h.kind.name
}

// ---------- Wikipedia ----------

type wikiImage struct {
	Source string `json:"source"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// wikiArticle is what Wikipedia's Action API says of an article (prop=pageimages|description|
// pageprops): its title, its short description, whether it's a disambiguation page, and its lead
// picture, the file itself and one 960 px across.
type wikiArticle struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Missing     bool       `json:"missing"`
	Invalid     bool       `json:"invalid"`
	Index       int        `json:"index"` // its place in a search
	Original    *wikiImage `json:"original"`
	Thumbnail   *wikiImage `json:"thumbnail"`
	Props       struct {
		Disambiguation *string `json:"disambiguation"`
	} `json:"pageprops"`

	// How wikiArticles came to it: through Wikipedia's redirect from the name asked for, to the
	// whole article (another name for the same thing: "The Matrix (1999 film)") or to a section
	// of it (a part of something bigger).
	Redirected, ToSection bool `json:"-"`
}

// wikiAnswer is the Action API's answer to a query for articles: how it spelled the titles asked
// for, the redirects it followed, and the articles.
type wikiAnswer struct {
	Query struct {
		Normalized []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"normalized"`
		Redirects []struct {
			From     string `json:"from"`
			To       string `json:"to"`
			Fragment string `json:"tofragment"`
		} `json:"redirects"`
		Pages []wikiArticle `json:"pages"`
	} `json:"query"`
}

// wikiArticleAsk asks the Action API for what wikiArticle holds, with v's other parameters: the
// lead picture whatever its licence (a film's poster isn't free), 960 px across.
func wikiArticleAsk(v url.Values) string {
	v.Set("action", "query")
	v.Set("format", "json")
	v.Set("formatversion", "2")
	v.Set("prop", "pageimages|description|pageprops")
	v.Set("piprop", "original|thumbnail")
	v.Set("pithumbsize", "960")
	v.Set("pilicense", "any")
	v.Set("ppprop", "disambiguation")
	return "/w/api.php?" + v.Encode()
}

var (
	wikiAtOnce     = make(chan struct{}, 2) // Wikimedia is asked two things at once at most
	errWikiMissing = errors.New("Wikipedia has no such article")
	picArtRe       = regexp.MustCompile(`(?i)\b(logos?|flags?|maps?|diagrams?|emblems?|seals?|coats? of arms|symbols?|icons?|charts?)\b`)
	thumbPxRe      = regexp.MustCompile(`/(\d+)px-`)
)

// Wikimedia's APIs answer a program that doesn't say who runs it ten times a minute, Wikipedia
// and Commons together, and past that with 429 and how long to wait (its rate limits, new in 2026:
// https://www.mediawiki.org/wiki/Wikimedia_APIs/Rate_limits). On Dec 2 a reply's films, asked for
// one by one, were refused after about 25 requests, and in the real app a pace of 8 at once and
// then one each 6 s was refused at its eleventh request in a minute, the pause it asked for
// ending on the minute. Chimera's requests name no one (webUA), so it sends at most
// wikiPerMinute in any minute (wikiWait), asks for a reply's names in one request (wikiArticles,
// wikiNames), and stops asking for as long as a 429 or 503 says (wikiPause).
var (
	wikiPerMinute = 9               // requests to Wikimedia in any minute (it takes ten)
	wikiWindow    = time.Minute     // (a variable, for tests)
	wikiPauseMin  = 5 * time.Second // the shortest pause after a 429 (Wikimedia asks for five seconds at least)
	wikiPace      struct {
		sync.Mutex
		sent  []time.Time // when the requests of the last wikiWindow went
		until time.Time   // Wikimedia asked for a pause until then
	}
)

// wikiWait waits until a request may go to Wikimedia at its pace, and counts it.
func wikiWait(ctx context.Context) error {
	for {
		wikiPace.Lock()
		now := time.Now()
		for len(wikiPace.sent) > 0 && now.Sub(wikiPace.sent[0]) >= wikiWindow {
			wikiPace.sent = wikiPace.sent[1:]
		}
		var wait time.Duration
		switch {
		case now.Before(wikiPace.until):
			wait = wikiPace.until.Sub(now)
		case len(wikiPace.sent) < wikiPerMinute:
			wikiPace.sent = append(wikiPace.sent, now)
			wikiPace.Unlock()
			return nil
		default:
			wait = wikiWindow - now.Sub(wikiPace.sent[0])
		}
		wikiPace.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
}

// wikiPause stops requests to Wikimedia for as long as a Retry-After says (seconds or a date;
// wikiPauseMin to 10 minutes, 10 seconds when it says nothing).
func wikiPause(retryAfter string) time.Duration {
	d := 10 * time.Second
	if n, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil {
		d = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(retryAfter); err == nil {
		d = time.Until(t)
	}
	d = min(max(d, wikiPauseMin), 10*time.Minute)
	wikiPace.Lock()
	if until := time.Now().Add(d); until.After(wikiPace.until) {
		wikiPace.until = until
	}
	wikiPace.Unlock()
	return d
}

// wikiGet asks Wikipedia's API for path's JSON, kept with the web's pages (webCacheGet).
func wikiGet(ctx context.Context, path string, out any) error {
	return wikiGetAt(ctx, wikiBaseFor(), path, out)
}

// wikiGetAt asks a Wikimedia site's API (Wikipedia's, Commons') for path's JSON, at Wikimedia's
// pace, once more after a pause it asked for.
func wikiGetAt(ctx context.Context, base, path string, out any) error {
	ck := "wiki " + base + path
	if c, ok := webCacheGet(ck); ok {
		if c.raw == nil {
			return errWikiMissing
		}
		return json.Unmarshal(c.raw, out)
	}
	site := "Wikipedia"
	if base == commonsBaseFor() && base != wikiBaseFor() {
		site = "Wikimedia Commons"
	}
	u, err := webURL(base + path)
	if err != nil {
		return err
	}
	for try := 1; ; try++ {
		body, status, retry, err := wikiAsk(ctx, u, site)
		switch {
		case err != nil:
			return err
		case status == 404:
			webCachePut(ck, webCached{})
			return errWikiMissing
		case status == 429 || status == 503:
			d := wikiPause(retry)
			log.Printf("pictures: %s answered %d: no requests to Wikimedia for %v", site, status, d.Round(time.Second))
			if try < 2 {
				continue
			}
			return fmt.Errorf("%s asked Chimera to wait (it answers apps that don't sign in ten times a minute)", site)
		case status != 200:
			return fmt.Errorf("%s answered %d", site, status)
		}
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("%s's answer couldn't be read: %v", site, err)
		}
		webCachePut(ck, webCached{raw: body})
		return nil
	}
}

// wikiAsk makes one request of Wikimedia's API, at its pace (wikiWait), two at once at most.
func wikiAsk(ctx context.Context, u, site string) (body []byte, status int, retryAfter string, err error) {
	if err := wikiWait(ctx); err != nil {
		return nil, 0, "", err
	}
	select {
	case wikiAtOnce <- struct{}{}:
	case <-ctx.Done():
		return nil, 0, "", ctx.Err()
	}
	defer func() { <-wikiAtOnce }()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("User-Agent", webUA)
	req.Header.Set("Accept", "application/json")
	resp, err := webHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, "", ctx.Err()
		}
		return nil, 0, "", fmt.Errorf("couldn't reach %s: %v", site, errors.Unwrap(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, resp.Header.Get("Retry-After"), nil
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return body, 200, "", err
}

// wikiTitlePath is an article's title as the REST API's paths take it.
func wikiTitlePath(title string) string {
	return url.PathEscape(strings.ReplaceAll(strings.TrimSpace(title), " ", "_"))
}

// wikiPageURL is an article's page, its link written as Wikipedia writes it (parentheses, commas
// and apostrophes as they are).
func wikiPageURL(title string) string {
	return wikiBaseFor() + "/wiki/" + strings.NewReplacer("%28", "(", "%29", ")", "%2C", ",", "%27", "'", "%21", "!").Replace(wikiTitlePath(title))
}

var (
	wikiYearRe  = regexp.MustCompile(`^(.+?)\s*\((\d{4})\)$`)
	wikiParenRe = regexp.MustCompile(`^(.+?)\s*\([^()]+\)$`)
	// wikiWhichRe is a name with what it's for in brackets and a word for its kind after that: "(Nintendo DS game)".
	wikiWhichRe = regexp.MustCompile(`(?i)^(.+\()([^()]*?[^()\s])\s+(?:(?:video ?)?games?|version|edition|port|app|release|films?|movie|(?:tv |web )?series|novel|book|album)\)$`)
)

// wikiNames are the titles Wikipedia's article on q may have, in the order they're tried: q itself;
// for a name with a year in brackets, how Wikipedia titles a work of that kind and year (a film's
// when the kind isn't known: models wrote "The Lighthouse (2019)" for "The Lighthouse (2019
// film)"), one of that kind, and the name alone; for a work of a known kind with other words in
// brackets or none, how Wikipedia titles one of that kind ("Drive (film)"); and the name without
// its other words in brackets ("Kinkaku-ji (The Golden Pavilion)"). One of several of a name goes by what it's for alone:
// a book's "World at War (Nintendo DS game)" got the big game's cover, though "World at War (Nintendo DS)" has an article.
func wikiNames(q, kind string) []string {
	if m := wikiYearRe.FindStringSubmatch(q); m != nil {
		k := kind
		if k == "" {
			k = "film"
		}
		return []string{q, m[1] + " (" + m[2] + " " + k + ")", m[1] + " (" + k + ")", m[1]}
	}
	base := wikiParenStrip(q)
	out := []string{q}
	if m := wikiWhichRe.FindStringSubmatch(q); m != nil && !wikiYearRe.MatchString(m[1]+m[2]+")") {
		out = append(out, m[1]+m[2]+")")
	}
	if kind != "" {
		out = append(out, base+" ("+kind+")")
	}
	if base != q {
		out = append(out, base)
	}
	return slices.Compact(out)
}

// wikiTitlesAtOnce is how many titles one request to Wikipedia's Action API may name.
const wikiTitlesAtOnce = 50

// wikiTitle is a name as the Action API's titles take it ("" if it can't be one): one line,
// without the bar that parts titles, at most 250 bytes.
func wikiTitle(name string) string {
	t := strings.Join(strings.Fields(strings.ReplaceAll(name, "|", " ")), " ")
	if len(t) > 250 {
		return ""
	}
	return t
}

// wikiArticles looks names up as Wikipedia articles' titles, together (50 a request): each name
// gives its article, after Wikipedia's own spelling of it and the redirects it follows, or nil
// for none (no such article, or a name that can't be a title).
func wikiArticles(ctx context.Context, names []string) (map[string]*wikiArticle, error) {
	out := map[string]*wikiArticle{}
	var ask []string
	for _, n := range names {
		if _, ok := out[n]; ok {
			continue
		}
		out[n] = nil
		if wikiTitle(n) != "" {
			ask = append(ask, n)
		}
	}
	for len(ask) > 0 {
		batch := ask[:min(len(ask), wikiTitlesAtOnce)]
		ask = ask[len(batch):]
		titles := make([]string, len(batch))
		for i, n := range batch {
			titles[i] = wikiTitle(n)
		}
		var ans wikiAnswer
		if err := wikiGet(ctx, wikiArticleAsk(url.Values{"titles": {strings.Join(titles, "|")}, "redirects": {"1"}}), &ans); err != nil {
			if errors.Is(err, errWikiMissing) {
				continue
			}
			return nil, err
		}
		spelled, led, part := map[string]string{}, map[string]string{}, map[string]bool{}
		for _, n := range ans.Query.Normalized {
			spelled[n.From] = n.To
		}
		for _, r := range ans.Query.Redirects {
			led[r.From] = r.To
			part[r.From] = r.Fragment != ""
		}
		pages := map[string]*wikiArticle{}
		for i := range ans.Query.Pages {
			if p := &ans.Query.Pages[i]; !p.Missing && !p.Invalid {
				pages[p.Title] = p
			}
		}
		for i, n := range batch {
			t := titles[i]
			if s, ok := spelled[t]; ok {
				t = s
			}
			redirected, toSection := false, false
			for hop := 0; hop < 3; hop++ {
				to, ok := led[t]
				if !ok {
					break
				}
				redirected, toSection = true, toSection || part[t]
				t = to
			}
			if a := pages[t]; a != nil {
				c := *a
				c.Redirected, c.ToSection = redirected, toSection
				out[n] = &c
			}
		}
	}
	return out, nil
}

// wikiFind is a Wikipedia search's first five articles, in its order, with what wikiArticle
// holds: one request.
func wikiFind(ctx context.Context, q string) ([]wikiArticle, error) {
	var ans wikiAnswer
	if err := wikiGet(ctx, wikiArticleAsk(url.Values{"generator": {"search"}, "gsrsearch": {q}, "gsrlimit": {"5"}, "gsrnamespace": {"0"}}), &ans); err != nil {
		if errors.Is(err, errWikiMissing) {
			return nil, nil
		}
		return nil, err
	}
	hits := ans.Query.Pages
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].Index < hits[b].Index })
	return hits, nil
}

// commonsPictures are pictures on Wikimedia Commons whose files' names name desc, from its own
// search's first five: a name that names it all is trusted when no model can check it.
func commonsPictures(ctx context.Context, desc string) ([]pictureCand, error) {
	var out struct {
		Query struct {
			Pages map[string]struct {
				Index int    `json:"index"`
				Title string `json:"title"`
				Info  []struct {
					URL   string `json:"url"`
					Thumb string `json:"thumburl"`
					Page  string `json:"descriptionurl"`
					Mime  string `json:"mime"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	v := url.Values{"action": {"query"}, "format": {"json"}, "generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"5"},
		"gsrsearch": {pictureQuery(desc)}, "prop": {"imageinfo"}, "iiprop": {"url|mime"}, "iiurlwidth": {"960"}}
	if err := wikiGetAt(ctx, commonsBaseFor(), "/w/api.php?"+v.Encode(), &out); err != nil {
		if errors.Is(err, errWikiMissing) {
			return nil, nil
		}
		return nil, err
	}
	type hit struct {
		i    int
		cand pictureCand
	}
	var hits []hit
	for _, p := range out.Query.Pages {
		if len(p.Info) == 0 || p.Info[0].Mime != "image/jpeg" && p.Info[0].Mime != "image/png" && p.Info[0].Mime != "image/webp" {
			continue // an SVG drawing, a video, a PDF
		}
		info := p.Info[0]
		name := strings.TrimPrefix(p.Title, "File:")
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			name = name[:dot]
		}
		strong, fair := pictureMatch(desc, name, "")
		if !fair {
			continue
		}
		src := info.Thumb // at most 960 px across
		if src == "" {
			src = info.URL
		}
		hits = append(hits, hit{p.Index, pictureCand{src: src, alt: wikiThumbOf(src, 0), page: info.Page, title: name, from: "commons", check: true, unchecked: strong}})
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].i < hits[b].i })
	var cands []pictureCand
	for _, h := range hits {
		cands = append(cands, h.cand)
	}
	return cands, nil
}

// pictureCand is a picture that could be shown for what was asked for: where it is, the page
// it's on, and whether it's shown only once a model that sees has checked it (check), or also
// when there's no model to check it with (unchecked).
type pictureCand struct {
	src, page, title, from string
	alt                    string // where the same picture can be had when Wikimedia turns src away (wikiThumbOf)
	check, unchecked       bool
}

// wikiPicture is the lead picture of Wikipedia's article on what was asked for (wikiTitled: under
// one of its names, the reply's names looked up together in titles; else wikiBest of a search's
// first five). An article whose title names it all is trusted; one that names only part of it
// (the Eiffel Tower for "the Eiffel Tower at night") is checked when a model can check it, else
// trusted too. A work of a known kind (the person asked for films) is first looked for as one of
// that kind, by its kind's titles and then a search for one ("Drive film"); an article of another
// kind (for Drive the band At the Drive-In, for Parasite parasitism) is shown only once a model
// that sees says its picture is what the reply's line is about. A picture from further down an
// article than its lead (wikiLeadPicture's body) is checked too, and for a work shown only on a
// model's yes: it's seldom the work itself.
func wikiPicture(ctx context.Context, desc string, h pictureHint, titles map[string]*wikiArticle) (*pictureCand, error) {
	q, want := h.query(desc)
	var page *wikiArticle
	strong, other := false, false
	if h.kind != nil {
		p, st, err := wikiTitled(ctx, want, q, wikiNames(q, h.kind.name), titles, h.kind)
		if err != nil {
			return nil, err
		}
		if p == nil {
			hits, err := wikiFind(ctx, h.search(q))
			if err != nil {
				return nil, err
			}
			p, st = wikiBest(want, hits, h.kind)
		}
		page, strong = p, st
	}
	if page == nil {
		p, st, err := wikiTitled(ctx, want, q, wikiNames(q, ""), titles, nil)
		if err != nil {
			return nil, err
		}
		if p == nil {
			hits, err := wikiFind(ctx, q)
			if err != nil {
				return nil, err
			}
			p, st = wikiBest(want, hits, nil)
		}
		if p == nil {
			return nil, nil
		}
		page, strong, other = p, st, h.kind != nil
	}
	src, body := wikiLeadPicture(ctx, *page, picArtRe.MatchString(desc))
	if src == "" {
		return nil, nil
	}
	width := 0
	if page.Original != nil && src == page.Original.Source {
		width = page.Original.Width
	}
	return &pictureCand{src: src, alt: wikiThumbOf(src, width), page: wikiPageURL(page.Title), title: page.Title,
		from: "wikipedia", check: !strong || other || body, unchecked: !other && !(body && h.kind != nil)}, nil
}

// wikiTitled is the article under the first of names whose title names want all, else the first
// that names some of it (pictureMatch; a redirect from q, Wikipedia's own other name for it, names
// some of it; for a kind, one whose title and description give no year names some of it when the
// rest of want does), passing over disambiguation pages and, for a kind, articles not of it: names
// not among titles (the reply's names, looked up together) are looked up now, together.
func wikiTitled(ctx context.Context, want, q string, names []string, titles map[string]*wikiArticle, kind *pictureKind) (*wikiArticle, bool, error) {
	var missing []string
	for _, n := range names {
		if _, ok := titles[n]; !ok {
			missing = append(missing, n)
		}
	}
	var more map[string]*wikiArticle
	if len(missing) > 0 {
		var err error
		if more, err = wikiArticles(ctx, missing); err != nil {
			return nil, false, err
		}
	}
	var page *wikiArticle
	for _, n := range names {
		p, ok := more[n]
		if !ok {
			p = titles[n]
		}
		if p == nil || p.Props.Disambiguation != nil || kind != nil && !kind.of(*p) {
			continue
		}
		st, fair := pictureMatch(want, p.Title, p.Description)
		// Wikipedia's own other name for it, also without the words in brackets behind it ("… (video game)"), when no year
		// asked for speaks against it.
		fair = fair || p.Redirected && !p.ToSection && (n == q || n == wikiParenStrip(q) && !slices.ContainsFunc(picYearRe.FindAllString(want, -1),
			func(y string) bool { return !strings.Contains(p.Title+" "+p.Description, y) }))
		if !fair && kind != nil && !picYearRe.MatchString(p.Title+" "+p.Description) {
			// The work's article gives no year (Dec 3: "The Bear (TV series)", "American
			// television series", for "The Bear (2022 TV series)"), so the year asked for can't
			// be checked here: the rest of the name decides, and a model that sees checks it.
			_, fair = pictureMatch(picYearRe.ReplaceAllString(want, " "), p.Title, p.Description)
		}
		if st {
			return p, true, nil
		}
		if fair && page == nil {
			page = p
		}
	}
	return page, false, nil
}

// wikiBest is the first of a search's articles whose title names want all, else the first that
// names some of it, passing over disambiguation pages and, for a kind, articles not of it.
func wikiBest(want string, hits []wikiArticle, kind *pictureKind) (*wikiArticle, bool) {
	var page *wikiArticle
	for i := range hits {
		if hits[i].Props.Disambiguation != nil || kind != nil && !kind.of(hits[i]) {
			continue
		}
		st, fair := pictureMatch(want, hits[i].Title, hits[i].Description)
		if st {
			return &hits[i], true
		}
		if fair && page == nil {
			page = &hits[i]
		}
	}
	return page, false
}

// wikiLeadPicture is where an article's picture is: its lead picture, the file itself when it's
// no bigger than 1280 × 1600, else at 960 px across; and when that's an SVG (a logo or a map: the
// Eiffel Tower's lead picture is its logo) or there's none, the media list's lead photo, else one
// of its first three, unless a logo, flag, map and the like is what was asked for (art), which
// Wikipedia draws as a PNG. An article with only drawings (a hash table's diagrams) gives its lead
// drawing. body says the picture is from further down the article, not its lead: an article on a
// TV series with no picture of its own starts its media list with its maker's or an actor's photo
// (Dec 3: Severance's, Ben Stiller at a festival).
func wikiLeadPicture(ctx context.Context, p wikiArticle, art bool) (src string, body bool) {
	if o := p.Original; o != nil && !wikiSVG(o.Source) {
		if o.Width > 0 && o.Width <= 1280 && o.Height <= 1600 || p.Thumbnail == nil {
			return o.Source, false
		}
		return biggerThumb(p.Thumbnail.Source, 960), false
	}
	drawn := "" // the lead drawing, as a PNG
	if p.Original != nil && p.Thumbnail != nil {
		drawn = p.Thumbnail.Source
	}
	if art && drawn != "" {
		return drawn, false
	}
	var ml struct {
		Items []struct {
			Title  string `json:"title"`
			Type   string `json:"type"`
			Lead   bool   `json:"leadImage"`
			Srcset []struct {
				Src string `json:"src"`
			} `json:"srcset"`
		} `json:"items"`
	}
	if err := wikiGet(ctx, "/api/rest_v1/page/media-list/"+wikiTitlePath(p.Title), &ml); err != nil {
		return "", false
	}
	pick := -1
	for i, it := range ml.Items {
		if it.Type != "image" || len(it.Srcset) == 0 || wikiSVG(it.Title) {
			continue
		}
		if it.Lead {
			pick = i
			break
		}
		if pick < 0 && i < 3 {
			pick = i
		}
	}
	if pick < 0 {
		return drawn, false
	}
	set := ml.Items[pick].Srcset
	src = set[len(set)-1].Src // the biggest
	if strings.HasPrefix(src, "//") {
		src = "https:" + src
	}
	return src, !ml.Items[pick].Lead
}

// wikiSVG says whether a Wikimedia picture is an SVG, or a PNG Wikimedia drew from one
// (".../Eiffel_Tower_logo.svg/330px-Eiffel_Tower_logo.svg.png", what the tower's summary gave as
// its picture on Dec 2): a logo, a map, a flag or a diagram.
func wikiSVG(u string) bool {
	if p, err := url.Parse(u); err == nil && p.Path != "" {
		u = p.Path
	}
	u = strings.ToLower(u)
	return strings.HasSuffix(u, ".svg") || strings.Contains(u, ".svg/")
}

// biggerThumb is a Wikimedia thumbnail's link at px pixels across (one of the sizes it keeps),
// when it's smaller.
func biggerThumb(u string, px int) string {
	m := thumbPxRe.FindStringSubmatchIndex(u)
	if m == nil {
		return u
	}
	if n, _ := strconv.Atoi(u[m[2]:m[3]]); n >= px {
		return u
	}
	return u[:m[2]] + strconv.Itoa(px) + u[m[3]:]
}

// ---------- web pages ----------

var (
	picTagRe  = regexp.MustCompile(`(?is)<(meta|link)\b[^>]*>`)
	picAttrRe = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// pagePicture is a page's main picture: what its og:image names, else its twitter:image, else
// its link rel="image_src", made whole against the page and one Chimera would read ("" for none).
func pagePicture(page, at string) string {
	if len(page) > 1<<20 {
		page = page[:1<<20]
	}
	best, rank := "", 9
	for _, m := range picTagRe.FindAllStringSubmatch(page, -1) {
		attrs := map[string]string{}
		for _, a := range picAttrRe.FindAllStringSubmatch(m[0], -1) {
			attrs[strings.ToLower(a[1])] = html.UnescapeString(a[2] + a[3] + a[4])
		}
		var link string
		r := 9
		if strings.EqualFold(m[1], "meta") {
			switch strings.ToLower(attrs["property"] + attrs["name"]) {
			case "og:image", "og:image:url", "og:image:secure_url":
				link, r = attrs["content"], 1
			case "twitter:image", "twitter:image:src":
				link, r = attrs["content"], 2
			}
		} else if strings.EqualFold(strings.TrimSpace(attrs["rel"]), "image_src") {
			link, r = attrs["href"], 3
		}
		if link == "" || r >= rank {
			continue
		}
		if u, err := webURL(resolveLink(at, link)); err == nil {
			best, rank = u, r
		}
	}
	return best
}

// pictureCopy is a picture read from the web as the chat shows it: a JPEG at most
// pictureCopyPx across, and a smaller one for a model to check.
type pictureCopy struct {
	jpg, check []byte
	w, h       int
}

var (
	wikiFiles     = make(chan struct{}, 1)                                           // Wikimedia's files are fetched one at a time
	wikiFilesFrom time.Time                                                          // not before this, once it has turned one away (whoever holds wikiFiles reads and sets it)
	wikiFilesHost = func(host string) bool { return host == "upload.wikimedia.org" } // (variables, for tests)
	wikiFileWait  = func(retryAfter string) time.Duration {
		n, _ := strconv.Atoi(strings.TrimSpace(retryAfter))
		return min(max(time.Duration(n)*time.Second, 2*time.Second), 20*time.Second)
	}
)

const wikiFileTries = 5

// wikiThumbOf is where the picture in a file of Wikimedia's can be had too: from the server its thumbnails are on, at a
// size it keeps, no smaller than the file (width across, 0: not known) up to 960 px ("": it can't).
func wikiThumbOf(src string, width int) string {
	u, err := url.Parse(src)
	if err != nil || u.Hostname() != "upload.wikimedia.org" {
		return ""
	}
	const server = "https://thumb.wikimedia.org"
	if strings.Contains(u.Path, "/thumb/") {
		return server + u.EscapedPath()
	}
	dir, name := path.Split(u.EscapedPath())
	at := strings.SplitN(dir, "/", 4) // "", "wikipedia", "en", "0/06/"
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		return ""
	}
	if len(at) != 4 || at[3] == "" {
		return ""
	}
	px := 960
	if width == 0 {
		px = 500
	}
	for _, w := range []int{500, 330, 250} {
		if width > 0 && width <= w {
			px = w
		}
	}
	return fmt.Sprintf("%s/%s/%s/thumb/%s%s/%dpx-%s", server, at[1], at[2], at[3], name, px, name)
}

// pictureGet fetches a picture's file. Wikimedia's file server hands a program like this one about one file in ten seconds
// that isn't in its nearest cache, and turns it away for the next ("Retry-After: 10"; measured Dec 24 2026, when 43 covers
// took a model 219 seconds with three computers waiting for it): its files come one after another, and during such a pause
// they come from alt, the same picture on the server for thumbnails (wikiThumbOf), else once the pause is over.
func pictureGet(req *http.Request, alt string) (*http.Response, error) {
	if !wikiFilesHost(req.URL.Hostname()) {
		return webHTTP.Do(req)
	}
	ctx := req.Context()
	select {
	case wikiFiles <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-wikiFiles }()
	for try := 1; ; try++ {
		if d := time.Until(wikiFilesFrom); d > 0 {
			if u, err := webURL(alt); alt != "" && err == nil {
				other := req.Clone(ctx)
				if other.URL, err = url.Parse(u); err == nil {
					other.Host = ""
					if resp, err := webHTTP.Do(other); err == nil {
						if resp.StatusCode == 200 {
							return resp, nil
						}
						resp.Body.Close()
					}
				}
				alt = ""
			}
			select {
			case <-time.After(time.Until(wikiFilesFrom)):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		resp, err := webHTTP.Do(req)
		if err != nil || resp.StatusCode != 429 && resp.StatusCode != 503 {
			return resp, err
		}
		wikiFilesFrom = time.Now().Add(wikiFileWait(resp.Header.Get("Retry-After")))
		if try == wikiFileTries {
			return resp, nil
		}
		resp.Body.Close()
	}
}

// readPicture reads a picture from the web (webHTTP: public addresses only) and makes the chat's
// copy of it. Refused: what isn't a picture, an SVG, one over pictureBytesMax, an icon.
func readPicture(ctx context.Context, link, alt string) (pictureCopy, error) {
	var none pictureCopy
	u, err := webURL(link)
	if err != nil {
		return none, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return none, err
	}
	req.Header.Set("User-Agent", webUA)
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/gif;q=0.9,image/*;q=0.5")
	resp, err := pictureGet(req, alt)
	if err != nil {
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		return none, fmt.Errorf("couldn't read %s: %v", webHost(u), errors.Unwrap(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return none, fmt.Errorf("%s answered %d", webHost(u), resp.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	unnamed := kind == "" || strings.HasSuffix(kind, "/octet-stream") // its bytes say what it is (callofduty.com's covers)
	if !unnamed && !strings.HasPrefix(kind, "image/") || strings.Contains(kind, "svg") {
		return none, fmt.Errorf("%s gave %s, not a picture", webHost(u), kind)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, pictureBytesMax+1))
	if err != nil {
		return none, err
	}
	if is := http.DetectContentType(body); unnamed && !strings.HasPrefix(is, "image/") {
		return none, fmt.Errorf("%s gave %s, not a picture", webHost(u), firstOf(kind, is))
	}
	if len(body) > pictureBytesMax {
		return none, fmt.Errorf("its picture is over %d MB", pictureBytesMax>>20)
	}
	tmp, err := os.CreateTemp("", "chimera-picture-*")
	if err != nil {
		return none, err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(body)
	if cerr := tmp.Close(); werr != nil || cerr != nil {
		return none, errors.New("it couldn't be kept for a moment to read")
	}
	x := readFacts(tmp.Name(), "picture", int64(len(body)), func(string) bool { return false })
	if x.Kind != "picture" || x.Format == "SVG" {
		return none, errors.New("it isn't a picture Chimera reads")
	}
	if x.Width > 0 && x.Height > 0 && x.Width < pictureSmallest && x.Height < pictureSmallest {
		return none, errors.New("it's an icon")
	}
	small, _, _, err := visionPicture(ctx, tmp.Name(), x)
	if err != nil {
		return none, err
	}
	if b := small.Bounds(); max(b.Dx(), b.Dy()) > pictureCopyPx {
		small = shrink(small, pictureCopyPx)
	}
	b := small.Bounds()
	var full, check bytes.Buffer
	if err := jpeg.Encode(&full, small, &jpeg.Options{Quality: 86}); err != nil {
		return none, err
	}
	if err := jpeg.Encode(&check, shrink(small, pictureCheckPx), &jpeg.Options{Quality: 82}); err != nil {
		return none, err
	}
	return pictureCopy{jpg: full.Bytes(), check: check.Bytes(), w: b.Dx(), h: b.Dy()}, nil
}

// ---------- checking one with a model that sees ----------

const pictureCheckSystem = "You check pictures found on the web for a chat app, before they're shown. Answer with JSON only."

var pictureCheckFormat = json.RawMessage(`{"type":"object","properties":{"shows":{"type":"boolean"}},"required":["shows"]}`)

// pictureShows asks a model that sees whether a picture shows what a reply asked for, as the
// reply's line about it means it (a film's poster, for "Parasite" on a line about a thriller); ok
// is false when it couldn't say.
func (a *App) pictureShows(ctx context.Context, model string, jpg []byte, desc, line string) (yes, ok bool) {
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	reply, err := a.ollama.Client().ChatImageN(cctx, model, pictureCheckSystem, pictureCheckAsk(desc, line), jpg, pictureCheckFormat, 40)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("pictures: %s couldn't check a picture of %q: %v", model, desc, err)
		}
		return false, false
	}
	return readShows(reply)
}

// pictureCheckAsk is what a model that sees is asked about a picture: does it show desc, which the reply's line is about?
func pictureCheckAsk(desc, line string) string {
	q := "A reply asked for a picture of: " + desc
	if line != "" {
		q += "\n\nThe reply's words about it: " + line
	}
	q += "\n\nDoes this picture show that: the thing itself, or for a film, show, book, album or game its poster or cover? A logo, a map, a chart, a page's banner, a screenshot of a website, words alone or a picture of something else doesn't count, unless that's what was asked for. Answer {\"shows\": true} or {\"shows\": false}."
	return q
}

// readShows reads the answer.
func readShows(reply string) (yes, ok bool) {
	var ans struct {
		Shows *bool `json:"shows"`
	}
	if !extractJSON(reply, &ans) || ans.Shows == nil {
		return false, false
	}
	return *ans.Shows, true
}

// ---------- a reply's pictures, found as it's written ----------

// picFinder finds the pictures one reply asks for: each is shown as being looked for as soon as
// its words are written, and looked for once the reply is written (its names together on
// Wikipedia, then each on its own, a few at once), so nothing slows the reply.
type picFinder struct {
	a       *App
	gen     *generation
	ctx     context.Context
	cancel  context.CancelFunc
	on      bool     // pictures are looked for (this chat may use the web)
	off     string   // else why not
	pages   []string // pages the message's web search read (web_chat.go)
	message string   // the person's message the reply answers (what kinds of work it asks for)
	sem     chan struct{}
	written chan struct{} // closed once the reply is written: checks may start
	wg      sync.WaitGroup

	mu       sync.Mutex
	pics     []ReplyPicture
	keys     map[string]int
	searches int
	webMost  int               // DuckDuckGo searches it may make (0: pictureWebMax)
	unread   map[string]string // of a picture there was, why its file couldn't be had
	scanned  time.Time
	done     bool // finish has given its answer: anything found later is dropped

	lookOnce sync.Once
	looker   string          // the model that checks pictures from web pages ("": none can)
	loaded   bool            // loaded for these checks: let go after
	blind    map[string]bool // computers that couldn't look at one (looks), by their id
	private  bool            // only the person's own computers may be asked

	titleOnce sync.Once
	titles    map[string]*wikiArticle // Wikipedia's articles under the reply's names (nil: couldn't be asked)

	hintOnce sync.Once
	hints    map[string]pictureHint // what the reply says around each picture it asks for
}

// newPicFinder is the finder for a reply in chat req: it looks for pictures when the chat may use
// the web (web search on in Settings, the chat not kept off it, not Offline); otherwise what's
// asked for is left as words, with why.
func (g *GenManager) newPicFinder(ctx context.Context, gen *generation, req chatReq) *picFinder {
	fctx, cancel := context.WithCancel(ctx)
	f := &picFinder{a: g.app, gen: gen, ctx: fctx, cancel: cancel, private: req.Private, sem: make(chan struct{}, pictureFindAtOnce),
		written: make(chan struct{}), keys: map[string]int{}}
	sess, err := g.app.sessions.Get(gen.sessionID)
	switch {
	case err != nil:
		f.off = "the chat couldn't be read"
	case req.plain:
		f.off = "a run puts only the words together" // nobody waits for a picture that nobody sees (linkCites)
	case req.Offline:
		f.off = "Offline keeps this chat on this computer"
	case !g.app.webOn():
		f.off = "web search is switched off in Settings → Web search"
	case sess.NoWeb:
		f.off = "this chat is kept off the web (Session → Web)"
	default:
		f.on = true
	}
	if err == nil {
		f.pages = webPagesRead(sess.Messages, gen.id)
		f.message = personsMessage(sess.Messages, gen.id)
	}
	return f
}

// personsMessage is the message a reply answers: the one before it.
func personsMessage(msgs []SessionMessage, genID string) string {
	for i, m := range msgs {
		if m.GenID == genID && i > 0 {
			return msgs[i-1].Content
		}
	}
	return ""
}

// webPagesRead are the pages the message a reply answers had read for it (web_chat.go).
func webPagesRead(msgs []SessionMessage, genID string) []string {
	for i, m := range msgs {
		if m.GenID != genID || i == 0 {
			continue
		}
		var out []string
		for _, h := range msgs[i-1].DocHits {
			if h.Collection == "web" && h.Read && h.Path != "" {
				out = append(out, h.Path)
			}
		}
		return out
	}
	return nil
}

// watch passes a reply's events on, and notes each picture it asks for as soon as its words are
// written.
func (f *picFinder) watch(emit func(genEvent)) func(genEvent) {
	return func(ev genEvent) {
		emit(ev)
		if ev.Type != "delta" && ev.Type != "replay" {
			return
		}
		f.mu.Lock()
		due := !f.done && (time.Since(f.scanned) > 300*time.Millisecond || strings.Contains(ev.Content, ")"))
		if due {
			f.scanned = time.Now()
		}
		f.mu.Unlock()
		if due {
			content, _, _ := f.gen.Snapshot()
			f.see(content)
		}
	}
}

// see notes what the reply asks for that isn't noted yet, and starts its look (find waits until
// the reply is written).
func (f *picFinder) see(content string) {
	asks := pictureAsks(content)
	f.mu.Lock()
	if f.done {
		f.mu.Unlock()
		return
	}
	var start []int
	added := false
	for _, d := range asks {
		k := pictureKey(d)
		if _, ok := f.keys[k]; ok {
			continue
		}
		f.keys[k] = len(f.pics)
		p := ReplyPicture{Desc: d, State: "finding"}
		if !f.on {
			p.State, p.Why = "none", f.off
		} else {
			start = append(start, len(f.pics))
		}
		f.pics = append(f.pics, p)
		added = true
	}
	snap := append([]ReplyPicture(nil), f.pics...)
	f.wg.Add(len(start))
	f.mu.Unlock()
	for _, i := range start {
		go f.findOne(i, snap[i].Desc)
	}
	if added {
		f.gen.emit(genEvent{Type: "pictures", Pictures: snap})
	}
}

func (f *picFinder) set(i int, p ReplyPicture) {
	f.mu.Lock()
	if f.done || i >= len(f.pics) {
		f.mu.Unlock()
		return
	}
	f.pics[i] = p
	snap := append([]ReplyPicture(nil), f.pics...)
	f.mu.Unlock()
	f.gen.emit(genEvent{Type: "pictures", Pictures: snap})
}

func (f *picFinder) findOne(i int, desc string) {
	defer f.wg.Done()
	select {
	case f.sem <- struct{}{}:
	case <-f.ctx.Done():
		return
	}
	defer func() { <-f.sem }()
	f.set(i, f.find(desc))
}

// takeSearch says whether this reply's pictures may make one more DuckDuckGo search.
func (f *picFinder) takeSearch() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.searches >= firstPos(f.webMost, pictureWebMax) {
		return false
	}
	f.searches++
	return true
}

// hint is what the reply says around a picture it asks for (pictureHints), read once the reply
// is written.
func (f *picFinder) hint(desc string) pictureHint {
	f.hintOnce.Do(func() {
		content, _, _ := f.gen.Snapshot()
		f.hints = pictureHints(content, f.message)
	})
	return f.hints[pictureKey(desc)]
}

// lookUp is what Wikipedia has under each name the reply asks for, and the titles its article may
// have (wikiNames, for a work of a known kind those of its kind too), asked together in one
// request once the reply is written (wikiArticles), since Wikimedia takes few requests a minute.
func (f *picFinder) lookUp() map[string]*wikiArticle {
	f.titleOnce.Do(func() {
		f.mu.Lock()
		var descs []string
		for _, p := range f.pics {
			if p.State == "finding" {
				descs = append(descs, p.Desc)
			}
		}
		f.mu.Unlock()
		var names []string
		for _, d := range descs {
			h := f.hint(d)
			q, _ := h.query(d)
			if h.kind != nil {
				names = append(names, wikiNames(q, h.kind.name)...)
			}
			names = append(names, wikiNames(q, "")...)
		}
		titles, err := wikiArticles(f.ctx, names)
		if err != nil {
			if f.ctx.Err() == nil {
				log.Printf("pictures: looking the reply's names up on Wikipedia: %v", err)
			}
			return
		}
		f.titles = titles
	})
	return f.titles
}

// find looks for a picture of desc, once the reply is written: on Wikipedia, then on the pages the
// message read, then on Wikimedia Commons (not for a work of a known kind: its posters and covers
// are seldom free), then on the first pages of a DuckDuckGo search for it.
func (f *picFinder) find(desc string) ReplyPicture {
	select {
	case <-f.written: // its names are looked up together (lookUp)
	case <-f.ctx.Done():
		return ReplyPicture{Desc: desc, State: "none", Why: pictureStopped}
	}
	h := f.hint(desc)
	tried := map[string]bool{}
	try := func(cs []pictureCand) (ReplyPicture, bool) {
		for _, c := range cs {
			if tried[c.src] || f.ctx.Err() != nil {
				continue
			}
			tried[c.src] = true
			if p, ok := f.try(desc, h, c); ok {
				return p, true
			}
		}
		return ReplyPicture{}, false
	}
	var why string
	c, err := wikiPicture(f.ctx, desc, h, f.lookUp())
	if err != nil && f.ctx.Err() == nil {
		why = err.Error()
	}
	if c != nil {
		if p, ok := try([]pictureCand{*c}); ok {
			return p
		}
	}
	if p, ok := try(f.pageCands(desc, h)); ok {
		return p
	}
	where := "Wikipedia, Wikimedia Commons or the web"
	if h.kind != nil {
		where = "Wikipedia or the web"
	} else if f.ctx.Err() == nil {
		cs, err := commonsPictures(f.ctx, desc)
		if err != nil && f.ctx.Err() == nil && why == "" {
			why = err.Error()
		}
		if p, ok := try(cs); ok {
			return p
		}
	}
	if f.ctx.Err() == nil {
		if f.takeSearch() {
			cs, err := f.searchCands(desc, h)
			if err != nil && f.ctx.Err() == nil {
				why = err.Error()
			}
			if p, ok := try(cs); ok {
				return p
			}
		} else if why == "" {
			why = fmt.Sprintf("%s had none, and Chimera searches the web for at most %d of %s pictures", strings.Replace(where, " or the web", "", 1), firstPos(f.webMost, pictureWebMax), map[bool]string{true: "one call's", false: "a reply's"}[f.webMost > 0])
		}
	}
	f.mu.Lock()
	unread := f.unread[desc]
	f.mu.Unlock()
	switch {
	case f.ctx.Err() != nil:
		why = pictureStopped
	case unread != "": // rather than what became of the searches after it
		why = unread
	case why == "":
		why = "no picture of it was found on " + where
	}
	return ReplyPicture{Desc: desc, State: "none", Why: why}
}

// pageCands are the main pictures of the pages the message read whose titles name desc
// (webTitleMatch).
func (f *picFinder) pageCands(desc string, h pictureHint) []pictureCand {
	var out []pictureCand
	for _, link := range f.pages {
		p, err := f.a.webFetch(f.ctx, link) // kept from when the message read it
		if err != nil || p.Picture == "" {
			continue
		}
		if strong, fair := webTitleMatch(desc, h, p.Title); fair {
			out = append(out, pictureCand{src: p.Picture, page: p.URL, title: p.Title, from: "web", check: true, unchecked: strong})
		}
	}
	return out
}

// searchCands are the main pictures of a DuckDuckGo search's first pages whose titles name desc
// (webTitleMatch; for a work of a known kind, searched for as one: "Drive film").
func (f *picFinder) searchCands(desc string, h pictureHint) ([]pictureCand, error) {
	q, _ := h.query(desc)
	res, err := f.a.webSearch(f.ctx, h.search(q), 5)
	if err != nil {
		return nil, err
	}
	rs := firstResults(res, pictureWebPages)
	pages := make([]webPage, len(rs))
	var wg sync.WaitGroup
	for i, r := range rs {
		if u, err := url.Parse(r.URL); err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
			continue // a PDF has no main picture
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if p, err := f.a.webFetch(f.ctx, r.URL); err == nil {
				pages[i] = p
			}
		}()
	}
	wg.Wait()
	var out []pictureCand
	for i, p := range pages {
		if p.Picture == "" {
			continue // not read (many shops turn programs away), or no main picture
		}
		title := p.Title
		if title == "" {
			title = rs[i].Title
		}
		if strong, fair := webTitleMatch(desc, h, title); fair {
			out = append(out, pictureCand{src: p.Picture, page: p.URL, title: title, from: "web", check: true, unchecked: strong})
		}
	}
	return out, nil
}

// try reads a candidate, has it checked when it must be (with the reply's line about it), and
// keeps its copy with the chat.
func (f *picFinder) try(desc string, h pictureHint, c pictureCand) (ReplyPicture, bool) {
	cp, err := readPicture(f.ctx, c.src, c.alt)
	if err != nil {
		if f.ctx.Err() == nil {
			log.Printf("pictures: %q: %v", desc, err)
			f.mu.Lock()
			if f.unread[desc] == "" { // of the likeliest one
				if f.unread == nil {
					f.unread = map[string]string{}
				}
				f.unread[desc] = fmt.Sprintf("there's one at %s, but its file couldn't be had (%v)", firstOf(webHost(c.page), webHost(c.src)), err)
			}
			f.mu.Unlock()
		}
		return ReplyPicture{}, false
	}
	checked := false
	if c.check {
		select {
		case <-f.written:
		case <-f.ctx.Done():
			return ReplyPicture{}, false
		}
		yes, ok := f.looks(cp.check, desc, h.line)
		if ok && !yes || !ok && !c.unchecked {
			return ReplyPicture{}, false
		}
		checked = ok
	}
	sum, err := f.a.sessions.KeepCopy(f.gen.sessionID, cp.jpg)
	if err != nil {
		return ReplyPicture{}, false
	}
	return ReplyPicture{Desc: desc, State: "shown", Sum: sum, W: cp.w, H: cp.h, Page: c.page, Title: c.title,
		Src: c.src, From: c.from, Checked: checked}, true
}

// pictureLookWait is how long another computer has for one look: loading a model that sees takes most of it.
const pictureLookWait = 75 * time.Second

// looks has a picture looked at: does it show desc? By a model here (lookerModel), else by one another computer lends:
// beside a big model that writes here there's seldom room for another, and on Dec 24 2026 none of what was found for five
// covers could be used, though two computers stood idle whose models see. ok is false when nobody could look.
func (f *picFinder) looks(jpg []byte, desc, line string) (yes, ok bool) {
	if m := f.lookerModel(); m != "" {
		return f.a.pictureShows(f.ctx, m, jpg, desc, line)
	}
	cfg := f.a.config()
	if f.a.node == nil || !cfg.Joined() {
		return false, false
	}
	q := pictureQuestion{system: pictureCheckSystem, ask: pictureCheckAsk(desc, line), purpose: "Checking a picture from the web", schema: pictureCheckFormat, keep: "1m"}
	for _, ch := range pictureCheckersIn(f.a.node.devices(), cfg.DeviceID, cfg.Owner, f.private) {
		f.mu.Lock()
		skip := f.blind[ch.Device]
		f.mu.Unlock()
		if skip || f.ctx.Err() != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(f.ctx, pictureLookWait)
		reply, _, answered := f.a.askOfPictureOn(ctx, ch, jpg, q)
		cancel()
		if answered {
			if yes, ok = readShows(reply); ok {
				return yes, true
			}
		}
		f.mu.Lock() // not asked again for this reply
		if f.blind == nil {
			f.blind = map[string]bool{}
		}
		f.blind[ch.Device] = true
		f.mu.Unlock()
	}
	return false, false
}

// pictureCheckersIn is the computers among devs (not me) that could say now whether a picture shows a thing, best first:
// each has room for a step and a model of its own that sees. The ones with nothing else to do come first, and of a
// computer's models one of lookers, else the smallest of 7 billion parameters or more, which answers in a few seconds. A
// big one outside Ollama would have to start for it.
func pictureCheckersIn(devs []DeviceView, me, owner string, private bool) []characterChecker {
	rank := func(m ModelInfo) float64 {
		switch {
		case checkModelName(m.Name):
			return 0
		case m.ParamsB >= 7:
			return m.ParamsB
		}
		return 1e6 - m.ParamsB
	}
	type pick struct {
		characterChecker
		elsewhere int
	}
	var picks []pick
	for _, d := range devs {
		if d.ID == me || !d.Online || !d.Lending || d.Draining || !d.OllamaOK || d.Busy >= max(d.Slots, 1) || private && !sameOwner(d.Owner, owner) {
			continue
		}
		best := -1
		for i, m := range d.Models {
			if seesFor(d, m) && !m.Engine && autoPick(m) && m.ForChat() && m.ParamsB > 0 && (best < 0 || rank(m) < rank(d.Models[best])) {
				best = i
			}
		}
		if best >= 0 {
			picks = append(picks, pick{characterChecker{Device: d.ID, Name: d.Name, Model: d.Models[best].Name}, d.Elsewhere})
		}
	}
	slices.SortStableFunc(picks, func(x, y pick) int { return cmp.Compare(x.elsewhere, y.elsewhere) })
	out := make([]characterChecker, len(picks))
	for i, p := range picks {
		out[i] = p.characterChecker
	}
	return out
}

// busy says whether an Ollama model is writing for someone else here now (not this reply).
func (f *picFinder) busy(model string) bool {
	return f.a.node != nil && f.a.node.runningModel(model) || f.a.gens.usingLocal(model, f.gen.id)
}

// lookerModel is the model that checks this reply's pictures from web pages, decided the first
// time one needs it (once the reply is written): the chat's own model when it ran here and sees,
// since it has just answered (and can be told not to think, as ChatImageN does: a model that
// can't think may refuse that); else the vision model (qwen3.8) when it's in memory or there's
// room to load it beside what runs here (roomToLoad: beside a running engine, only memory that
// isn't the engine's), let go after; never one that's writing for someone else. "": none.
func (f *picFinder) lookerModel() string {
	f.lookOnce.Do(func() {
		a := f.a
		if a.ollama == nil || !a.ollama.Running() {
			return
		}
		if _, _, meta := f.gen.Snapshot(); meta.Local && meta.Model != "" {
			for _, m := range a.annotate(a.ollama.State().Models) {
				if normModel(m.Name) == normModel(meta.Model) && autoPick(m) && m.HasCap("vision") && m.HasCap("thinking") && !f.busy(m.Name) {
					f.looker = m.Name
					return
				}
			}
		}
		m, ok := a.describeModel()
		if !ok || f.busy(m.Name) {
			return
		}
		if loaded, known := ollamaHas(f.ctx, a.ollama.Client(), m.Name); known && loaded {
			f.looker = m.Name
			return
		}
		if room, why := a.roomToLoad(m.SizeBytes); room {
			f.looker, f.loaded = m.Name, true
		} else {
			log.Printf("pictures: nothing checks pictures from web pages for this reply: %s", why)
		}
	})
	return f.looker
}

// finish waits, once the reply is written, for the pictures it asked for (pictureWaitAfter at
// most; Stop ends it), and leaves on the reply those its words still ask for. A reply stopped
// or failed keeps what was found by then.
func (f *picFinder) finish(final genEvent) {
	content, _, _ := f.gen.Snapshot()
	if final.Type == "done" {
		f.see(content) // its last words
	} else {
		f.cancel()
	}
	close(f.written)
	f.mu.Lock()
	n := len(f.pics)
	f.mu.Unlock()
	if n == 0 {
		f.cancel()
		return
	}
	all := make(chan struct{})
	go func() {
		f.wg.Wait()
		close(all)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	limit := time.NewTimer(pictureWaitAfter)
	defer limit.Stop()
	late := false
wait:
	for {
		select {
		case <-all:
			break wait
		case <-limit.C:
			late = true
			f.cancel()
		case <-f.ctx.Done():
			<-all
			break wait
		case <-tick.C:
			f.mu.Lock()
			left := 0
			for _, p := range f.pics {
				if p.State == "finding" {
					left++
				}
			}
			total := len(f.pics)
			f.mu.Unlock()
			if left > 0 {
				f.gen.emit(genEvent{Type: "status", Reason: fmt.Sprintf("Finding the pictures it asked for: %d of %d found so far…", total-left, total)})
			}
		}
	}
	f.cancel()
	if f.loaded && !f.busy(f.looker) {
		uctx, uc := context.WithTimeout(context.Background(), 10*time.Second)
		_ = f.a.ollama.Client().Unload(uctx, f.looker)
		uc()
	}
	keep := map[string]bool{}
	for _, d := range pictureAsks(content) {
		keep[pictureKey(d)] = true
	}
	f.mu.Lock()
	var out []ReplyPicture
	for _, p := range f.pics {
		if !keep[pictureKey(p.Desc)] {
			continue // asked for in words a requeued reply no longer has
		}
		if p.State == "finding" || p.State == "none" && p.Why == pictureStopped {
			p.State, p.Why = "none", pictureStopped // its look was called off: Stop, or the wait was over
			if late {
				p.Why = fmt.Sprintf("none was found within %d seconds of the reply", int(pictureWaitAfter.Seconds()))
			}
		}
		out = append(out, p)
	}
	f.done = true
	f.mu.Unlock()
	f.gen.emit(genEvent{Type: "pictures", Pictures: out})
}
