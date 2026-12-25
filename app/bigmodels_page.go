package main

// "Add from Hugging Face": instead of a file on a drive a person can give a model's page there. Chimera reads what
// builds the page has and the first few megabytes of one of them (a model's file begins with a list of all that's in
// it), and asks InferSSD about that as if the whole file were here (ssdProgram.Facts). So its card says how it would
// do on this computer before anything big is downloaded. Which build: the biggest that's still quick here, or another
// one when the person picks it. Its files are pinned to the page as it was then, and come as the list's do
// (bigmodels_get.go).

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// bigPage is a page on Hugging Face as a person gave it.
type bigPage struct {
	Repo string // owner/model
	Rev  string // a branch or a commit ("": the main one)
	At   string // a file or a folder on it, or a build's name ("": whatever does best here)
}

// bigLooked is what came of looking at a page: a card to press Download on, and the page's other builds.
type bigLooked struct {
	Card   BigCard        `json:"card"`
	Page   string         `json:"page"`  // to look at again, for another build
	Build  string         `json:"build"` // the one on the card
	Builds []bigPageBuild `json:"builds"`
}

// bigPageBuild is one build of the model on a page: its parts, the first one first.
type bigPageBuild struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"` // of its parts, and on the page of all it takes
	stem  string
	files []bigFileSpec
}

const (
	bigLookTime  = 3 * time.Minute // for looking at a page
	bigLookMost  = 5               // builds of it that are read to find the best
	bigLookKeeps = 6 * time.Hour   // how long its card's Download works
	bigHeadStep  = int64(1 << 20)  // a file's beginning is fetched so much at first, and doubled while it isn't all there
	bigHeadMost  = int64(64 << 20) // no model's list is longer: the ones known take up to 20 MB
	bigFileMost  = int64(1 << 42)  // nor any file: 4 TB
)

var (
	repoRe       = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,95}/[A-Za-z0-9][\w.-]{0,95}$`)
	commitRe     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sumRe        = regexp.MustCompile(`^[0-9a-f]{64}$`)
	errBigNoPage = errors.New("There's no such page on Hugging Face, or it wants you to sign in first.")
	errBigNoHF   = errors.New("Hugging Face can't be reached just now. Try again in a while.")
	errBigGated  = errors.New("This page wants you to sign in first. Download the files yourself, then add them from your drive.")
)

// bigPageOf reads an address: https://huggingface.co/owner/model, with or without what comes after it, hf.co/owner/model,
// or owner/model alone, each with :build if they like. It says whether it's one at all, rather than a file's path.
func bigPageOf(s string) (p bigPage, is bool, err error) {
	s = strings.TrimSpace(s)
	host, rest, _ := strings.Cut(s, "/")
	web := false
	for _, scheme := range []string{"https://", "http://"} {
		if len(s) > len(scheme) && strings.EqualFold(s[:len(scheme)], scheme) {
			web = true
			host, rest, _ = strings.Cut(s[len(scheme):], "/")
		}
	}
	switch strings.TrimPrefix(strings.ToLower(host), "www.") {
	case "huggingface.co", "hf.co":
	default:
		if web {
			return p, true, errors.New("Chimera gets models from Hugging Face only. Give a page there, or a file on this computer.")
		}
		repo, _, _ := strings.Cut(s, ":")
		if !repoRe.MatchString(repo) || strings.EqualFold(path.Ext(repo), ".gguf") {
			return p, false, nil
		}
		rest = s
	}
	rest, _, _ = strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	seg := strings.Split(strings.Trim(rest, "/"), "/")
	for i := range seg {
		if u, err := url.PathUnescape(seg[i]); err == nil {
			seg[i] = u
		}
	}
	none := errors.New("Give the model's own page on Hugging Face, as huggingface.co/owner/model.")
	if len(seg) < 2 || slices.Contains([]string{"datasets", "spaces", "models", "collections", "docs", "blog"}, seg[0]) {
		return p, true, none
	}
	model, build, _ := strings.Cut(seg[1], ":")
	if p.Repo = seg[0] + "/" + model; !repoRe.MatchString(p.Repo) {
		return p, true, none
	}
	p.At = build
	if len(seg) > 3 && slices.Contains([]string{"tree", "blob", "resolve"}, seg[2]) {
		p.Rev = seg[3]
		if p.At = strings.Join(seg[4:], "/"); p.Rev == "main" {
			p.Rev = ""
		}
	}
	return p, true, nil
}

// hfAnswer asks Hugging Face something and reads its JSON answer into into. next is the address of what follows it,
// when there's more.
func hfAnswer(ctx context.Context, address string, into any) (next string, err error) {
	for try := 0; ; try++ {
		wait := time.Duration(2+3*try) * time.Second
		res, err := bigAsk(ctx, address, span{}, true)
		if err == nil {
			body, rerr := io.ReadAll(io.LimitReader(res.Body, 16<<20)) // a page of a list is under one
			res.Body.Close()
			switch code := res.StatusCode; {
			case code == http.StatusOK && rerr == nil:
				if json.Unmarshal(body, into) != nil {
					return "", errBigNoHF
				}
				return nextPage(res.Header.Get("Link"), address), nil
			case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusNotFound:
				return "", errBigNoPage
			case code == http.StatusTooManyRequests:
				wait = max(wait, retryAfter(res.Header))
			case code != http.StatusOK && code < 500:
				return "", errBigNoPage
			}
		}
		if try >= 3 || wait > 30*time.Second {
			return "", errBigNoHF
		}
		if rest(ctx, wait*bigLookWait/time.Second) != nil {
			return "", errBigNoHF
		}
	}
}

var bigLookWait = time.Second // a second of those waits, for tests

var linkNextRe = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

// nextPage is the address of the next part of a list, from its Link header: on the same server only.
func nextPage(link, address string) string {
	m := linkNextRe.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	from, err := url.Parse(address)
	if err != nil {
		return ""
	}
	to, err := from.Parse(m[1])
	if err != nil || to.Host != from.Host || to.Scheme != from.Scheme {
		return ""
	}
	return to.String()
}

// readPage lists the files of a model on Hugging Face, each pinned to the page as it is now, and its licence.
func readPage(ctx context.Context, p bigPage) (files []bigFileSpec, licence string, err error) {
	var about struct {
		SHA   string `json:"sha"`
		Gated any    `json:"gated"` // false, or how one gets in: "auto", "manual"
		Card  struct {
			Licence any    `json:"license"`
			Name    string `json:"license_name"`
		} `json:"cardData"`
	}
	ask := hfBase + "/api/models/" + p.Repo
	if p.Rev != "" {
		ask += "/revision/" + url.PathEscape(p.Rev)
	}
	if _, err := hfAnswer(ctx, ask, &about); err != nil {
		return nil, "", err
	}
	if about.Gated != nil && about.Gated != false {
		return nil, "", errBigGated
	}
	if !commitRe.MatchString(about.SHA) {
		return nil, "", errBigNoHF
	}
	next := hfBase + "/api/models/" + p.Repo + "/tree/" + about.SHA + "?recursive=true"
	for n := 0; next != "" && n < 20; n++ { // a thousand files each
		var list []struct {
			Type string `json:"type"`
			Path string `json:"path"`
			LFS  struct {
				SHA  string `json:"oid"`
				Size int64  `json:"size"`
			} `json:"lfs"`
		}
		if next, err = hfAnswer(ctx, next, &list); err != nil {
			return nil, "", err
		}
		for _, f := range list {
			name := path.Base(f.Path)
			if f.Type != "file" || !bigFileName(name) || f.LFS.Size <= 0 || f.LFS.Size > bigFileMost || !sumRe.MatchString(f.LFS.SHA) || !cleanHFPath(f.Path) {
				continue
			}
			files = append(files, bigFileSpec{Repo: p.Repo, Rev: about.SHA, Path: f.Path, Size: f.LFS.Size, SHA256: f.LFS.SHA, Role: "model", SaveAs: name})
		}
	}
	l, _ := about.Card.Licence.(string)
	if l == "other" || l == "" {
		l = cmp.Or(about.Card.Name, l)
	}
	return files, licenceWords(l), nil
}

// cleanHFPath says whether a file's path on a page is one: nothing in it leads elsewhere.
func cleanHFPath(p string) bool {
	return !strings.HasPrefix(p, "/") && !slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return s == "" || s == "." || s == ".." })
}

// licenceWords are a page's word for a licence as people know it: "apache-2.0" is Apache 2.0.
func licenceWords(s string) string {
	switch s = bigLabel(s); strings.ToLower(s) {
	case "", "other", "unknown":
		return ""
	case "mit":
		return "MIT"
	case "apache-2.0":
		return "Apache 2.0"
	}
	return capFirst(strings.ReplaceAll(s, "-", " "))
}

var (
	besideRe  = regexp.MustCompile(`(?i)^(mmproj|mtp|dspark|dflash|imatrix)([-_.]|$)|mmproj`)
	partOfRe  = regexp.MustCompile(`(?i)[-_.](vision|dspark|engram|ngram)([-_.]|$)`)
	tableRe   = regexp.MustCompile(`(?i)[-_.](engram|ngram)([-_.]|$)`)
	matrixRe  = regexp.MustCompile(`(?i)imatrix`)
	bitsRe    = regexp.MustCompile(`(?i)(?:^|[-_.])(?:i?q|tq)(\d+)`)
	fourRe    = regexp.MustCompile(`(?i)fp4|int4|4bit`)
	wholeRe   = regexp.MustCompile(`(?i)(?:^|[-_.])(?:bf16|f16|fp16|f32)`)
	buildName = regexp.MustCompile(`(?i)(?:ud-)?(?:i?q\d+\w*|tq\d+\w*|mxfp4\w*|bf16|f16|f32|fp16|fp8|int[48])$`)
)

// buildsOn are the builds of a model on a page, the smallest first, without what only goes beside one. torn says what's
// missing when a page has a model only in part.
func buildsOn(files []bigFileSpec) (out []bigPageBuild, torn string) {
	type found struct {
		bigPageBuild
		of int
	}
	var all []*found
	at := map[string]*found{}
	for _, f := range files {
		base := path.Base(f.Path)
		if besideRe.MatchString(base) {
			continue
		}
		stem, of, key := strings.TrimSuffix(base, path.Ext(base)), 1, f.Path
		if m := ggufSplitRe.FindStringSubmatch(base); m != nil {
			stem = m[1]
			of, _ = strconv.Atoi(m[3])
			key = path.Dir(f.Path) + "/" + strings.ToLower(m[1]) + "-of-" + m[3]
		}
		b := at[key]
		if b == nil {
			b = &found{of: of}
			b.stem = stem
			at[key] = b
			all = append(all, b)
		}
		b.files = append(b.files, f)
		b.Bytes += f.Size
	}
	biggest := int64(0)
	for _, b := range all {
		biggest = max(biggest, b.Bytes)
	}
	for _, b := range all {
		slices.SortFunc(b.files, func(x, y bigFileSpec) int { return cmp.Compare(path.Base(x.Path), path.Base(y.Path)) })
		if b.of == 1 && (partOfRe.MatchString(b.stem) || matrixRe.MatchString(b.stem) && b.Bytes < biggest/10) {
			continue
		}
		whole := len(b.files) == b.of
		for i, f := range b.files {
			if m := ggufSplitRe.FindStringSubmatch(path.Base(f.Path)); b.of > 1 && (m == nil || m[2] != fmt.Sprintf("%05d", i+1)) {
				whole = false
				if torn == "" {
					torn = fmt.Sprintf("part %d of %d", i+1, b.of)
				}
				break
			}
		}
		if !whole {
			if torn == "" {
				torn = fmt.Sprintf("part %d of %d", len(b.files)+1, b.of)
			}
			continue
		}
		out = append(out, b.bigPageBuild)
	}
	slices.SortFunc(out, func(x, y bigPageBuild) int {
		return cmp.Or(cmp.Compare(x.Bytes, y.Bytes), cmp.Compare(x.files[0].Path, y.files[0].Path))
	})
	nameBuilds(out)
	return out, torn
}

// nameBuilds names each build by what its files' names don't have in common: IQ4_XS, UD-Q4_K_XL.
func nameBuilds(all []bigPageBuild) {
	common := ""
	for i, b := range all {
		if i == 0 {
			common = b.stem
		}
		for !strings.HasPrefix(b.stem, common) {
			common = common[:len(common)-1]
		}
	}
	if i := strings.LastIndexAny(common, "-."); i >= 0 { // at a whole word
		common = common[:i+1]
	} else {
		common = ""
	}
	seen := map[string]bool{}
	for i := range all {
		name := buildName.FindString(all[i].stem)
		if rest := strings.TrimPrefix(all[i].stem, common); len(all) > 1 && rest != "" && (name == "" || len(rest) > len(name)) {
			name = rest
		}
		if name == "" || seen[name] {
			name = all[i].stem
		}
		all[i].Name, seen[name] = name, true
	}
}

// bitsOf is about how many bits a build keeps of each number, from its name (0: it doesn't say).
func bitsOf(name string) int {
	if m := bitsRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	switch {
	case fourRe.MatchString(name):
		return 4
	case wholeRe.MatchString(name):
		return 16
	}
	return 0
}

// named are the builds that a page's address points at: all of them when it's the page itself.
func named(all []bigPageBuild, at string) []bigPageBuild {
	if at == "" {
		return all
	}
	keep := func(ok func(b bigPageBuild) bool) []bigPageBuild {
		return slices.DeleteFunc(slices.Clone(all), func(b bigPageBuild) bool { return !ok(b) })
	}
	if out := keep(func(b bigPageBuild) bool { return strings.EqualFold(b.Name, at) || strings.EqualFold(b.stem, at) }); len(out) > 0 {
		return out
	}
	if out := keep(func(b bigPageBuild) bool {
		return slices.ContainsFunc(b.files, func(f bigFileSpec) bool { return f.Path == at })
	}); len(out) > 0 {
		return out
	}
	if out := keep(func(b bigPageBuild) bool { return strings.HasPrefix(b.files[0].Path, strings.TrimSuffix(at, "/")+"/") }); len(out) > 0 {
		return out
	}
	return keep(func(b bigPageBuild) bool { return strings.HasSuffix(strings.ToLower(b.Name), strings.ToLower(at)) })
}

// worth is how good a choice a build is: what it keeps of the model, and how fast it would write here. Fewer than four
// bits a number tell, and more take room for hardly anything; past 20 tokens a second being faster doesn't matter.
func worth(bits int, tokens float64) float64 {
	if tokens < bigSlow {
		return 0
	}
	keeps := 1.0
	switch {
	case bits == 1:
		keeps = 0.55
	case bits == 2:
		keeps = 0.75
	case bits == 3:
		keeps = 0.9
	case bits > 4:
		keeps = 0.95
	}
	return keeps * math.Sqrt(min(1, tokens/20))
}

// pickOf is the build that's offered, of some that go from small to big: the one that's worth most, the bigger of two
// alike, and the smallest when none would run. speed says how fast the i-th would be.
func pickOf(all []bigPageBuild, speed func(i int) float64) int {
	at, best := 0, 0.0
	for i, b := range all {
		if v := worth(bitsOf(b.Name), speed(i)); v >= best && v > 0 {
			at, best = i, v
		}
	}
	return at
}

// lookAt looks at a page: which build does best here, or the one the person picked, and how it would do.
func (b *BigModels) lookAt(ctx context.Context, p bigPage) (bigLooked, error) {
	if err := b.app.ssd.Ready(ctx, func(string) {}); err != nil { // on Windows it's downloaded first
		return bigLooked{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, bigLookTime)
	defer cancel()
	files, licence, err := readPage(ctx, p)
	if err != nil {
		return bigLooked{}, err
	}
	all, torn := buildsOn(files)
	some := named(all, p.At)
	switch {
	case len(all) == 0 && torn != "" && slices.ContainsFunc(files, func(f bigFileSpec) bool { return tableRe.MatchString(path.Base(f.Path)) }):
		return bigLooked{}, errBigTable // the part that's missing is the table, under a name of its own
	case len(all) == 0 && torn != "":
		return bigLooked{}, fmt.Errorf("The model on that page isn't all there: %s is missing.", torn)
	case len(all) == 0:
		return bigLooked{}, errors.New("There's no model on that page that Chimera can run. It needs files that end in .gguf: look for a page of the same model with GGUF in its name.")
	case len(some) == 0:
		return bigLooked{}, errors.New("There's no such file on that page.")
	}
	sys := b.app.sysInfo()
	budget, drive := bigBudget(sys), b.driveSpeed("", sys)

	// One of four bits is read first, which is likely the one; how the others would do follows from their sizes, and
	// better from the one nearest in size that was read. It's settled when the best is one that was.
	read, n := make([]*bigModel, len(some)), 0
	fit := func(i int) bigFit {
		near := -1
		for j, m := range read {
			if m != nil && (near < 0 || abs64(some[j].Bytes-some[i].Bytes) < abs64(some[near].Bytes-some[i].Bytes)) {
				near = j
			}
		}
		t := read[near].bigTraits
		if was, of := t.ExpertsGB, float64(some[i].Bytes)/float64(some[near].Bytes); of > 1 { // it may all be experts
			t.ExpertsGB += float64(some[i].Bytes-some[near].Bytes) / 1e9
			t.TokenGB *= t.ExpertsGB / was
		} else {
			t.ExpertsGB, t.TokenGB = t.ExpertsGB*of, t.TokenGB*of
		}
		return bigFitOf(t.size(), budget, drive)
	}
	at := slices.IndexFunc(some, func(o bigPageBuild) bool { return bitsOf(o.Name) == 4 })
	if at < 0 {
		at = len(some) / 2
	}
	last := at
	for ; read[at] == nil && n < bigLookMost; n++ {
		if read[at], err = b.readBuild(ctx, some[at], files); err != nil {
			return bigLooked{}, err
		}
		last, at = at, pickOf(some, func(i int) float64 { return fit(i).Tokens })
	}
	if read[at] == nil { // it went on and on: one of those that were read, then
		at = pickOf(some, func(i int) float64 {
			if read[i] == nil {
				return 0
			}
			return fit(i).Tokens
		})
		if read[at] == nil {
			at = last
		}
	}
	return b.looked(p, read[at], some[at], all, licence, fit(at), sys)
}

func abs64(n int64) int64 { return max(n, -n) }

// looked makes the card of a build that was read, and keeps it for its Download.
func (b *BigModels) looked(p bigPage, m *bigModel, pick bigPageBuild, all []bigPageBuild, licence string, fit bigFit, sys SysInfo) (bigLooked, error) {
	c := BigCard{Repo: p.Repo, Bytes: m.bytes(), Eyes: m.role("projector") != "", Licence: licence, Fit: fit.State, About: b.takes(m.bytes(), fit, 0, sys)}
	if fit.State != "too_big" {
		c.TokS = fit.Tokens
	}
	listed := ""
	for _, o := range bigOffers() {
		if o.buildFor(sys.RAMGB).Files[0].SHA256 == m.Files[0].SHA256 {
			listed = o.ID
		}
	}
	for _, o := range b.all() {
		if o.Files[0].SHA256 != "" && o.Files[0].SHA256 == m.Files[0].SHA256 { // its row says how it stands
			c.ID, c.Name, listed = o.ID, o.Name, o.Offer
		}
	}
	for _, l := range b.View().Cards {
		if l.ID == listed { // the list knows more of it than the page, and its Download gets the same
			c = l
		}
	}
	if c.ID == "" {
		m.Name = b.nameFor(m.Name, m.Files[0].SaveAs)
		m.ID, m.Page, m.Build = b.idFor(m.Name, m.Files[0].SHA256), p.Repo, pick.Name
		c.ID, c.Name = m.ID, m.Name
		if as := b.app.engines.runsFrom(m.Files[0].SaveAs); as != "" {
			c.Here, c.HereAs = "engines.json", as
		}
		b.mu.Lock()
		for id, l := range b.looks {
			if time.Since(l.at) > bigLookKeeps {
				delete(b.looks, id)
			}
		}
		b.looks[m.ID] = bigLook{model: m, at: time.Now()}
		b.mu.Unlock()
	}
	page := p.Repo
	if p.Rev != "" {
		page = "https://huggingface.co/" + p.Repo + "/tree/" + url.PathEscape(p.Rev)
	}
	builds := slices.Clone(all)
	for i := range builds { // what goes beside this one goes beside the others too
		if builds[i].Bytes += m.bytes() - pick.Bytes; builds[i].Name == pick.Name {
			builds[i].Bytes = c.Bytes
		}
	}
	return bigLooked{Card: c, Page: page, Build: pick.Name, Builds: builds}, nil
}

// lookedAnother says whether a page somebody has looked at gave that id to another model: a card's Download goes by it.
func (b *BigModels) lookedAnother(id, first string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, ok := b.looks[id]
	return ok && l.model.Files[0].SHA256 != first
}

// readBuild reads the beginnings of a build's files and asks InferSSD what's in it.
func (b *BigModels) readBuild(ctx context.Context, build bigPageBuild, page []bigFileSpec) (*bigModel, error) {
	dir, err := os.MkdirTemp("", "chimera-look-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := hollows(ctx, build.files, dir); err != nil {
		return nil, err
	}
	first := filepath.Join(dir, build.files[0].SaveAs)
	if l, err := readGGUFFile(first); err != nil {
		return nil, errBigCutOff
	} else if l.Kind == "mmproj" || l.Arch == "clip" {
		return nil, errBigHelper
	}
	if tableApart(first) {
		return nil, errBigTable
	}
	facts, err := b.app.ssd.Facts(ctx, first)
	if err != nil {
		return nil, err
	}
	m := &bigModel{Name: facts.Name}
	for _, f := range build.files {
		m.Files = append(m.Files, bigFile{bigFileSpec: f})
	}
	m.bigTraits = traitsOf(facts, facts.Name, build.files[0].SaveAs)
	if m.ExpertsGB <= 0 {
		return nil, noExperts(build.Bytes)
	}
	add := func(role string, f bigFileSpec, ok bool) {
		if ok && !slices.ContainsFunc(m.Files, func(o bigFile) bool { return strings.EqualFold(o.SaveAs, f.SaveAs) }) {
			f.Role = role
			m.Files = append(m.Files, bigFile{bigFileSpec: f})
		}
	}
	if f, ok := goesWith(page, "mmproj", "f16", "bf16", "q8_0"); ok && canSeeWith(ctx, dir, f) {
		add("projector", f, true)
	} else if f, ok := eyesFor(ggufHead(first)); ok { // whoever trained it further left the maker's out
		add("projector", f, true)
	}
	if !facts.Draft {
		f, ok := goesWith(page, "mtp-", "q4_0", "q4_k_m", "q4_k", "mxfp4", "q8_0")
		add("draft", f, ok)
	}
	return m, nil
}

// goesWith is the file on a page that goes beside its model for that job, by the beginning of its name: the first of
// those ends that there is, else the smallest.
func goesWith(page []bigFileSpec, begins string, ends ...string) (best bigFileSpec, ok bool) {
	at := len(ends) + 1
	for _, f := range page {
		low := strings.TrimSuffix(strings.ToLower(f.SaveAs), ".gguf")
		if !strings.HasPrefix(low, begins) || strings.Contains(low, "shared") {
			continue
		}
		n := slices.IndexFunc(ends, func(e string) bool { return low == strings.Trim(begins, "-")+"-"+e || strings.HasSuffix(low, "-"+e) })
		if n < 0 {
			n = len(ends)
		}
		if n < at || n == at && f.Size < best.Size {
			best, at, ok = f, n, true
		}
	}
	return best, ok
}

// blindTo are the kinds of projectors that InferSSD doesn't know (Dec 2026): a model with one of those is used for words.
var blindTo = []string{"deepseek41v", "glm5v", "kimik31", "inkling2v"}

// canSeeWith says whether InferSSD can use a page's projector.
func canSeeWith(ctx context.Context, dir string, f bigFileSpec) bool {
	at := filepath.Join(dir, "projector.gguf")
	if hollow(ctx, f, at, false) != nil {
		return false
	}
	l, err := readGGUFFile(at)
	return err == nil && !slices.Contains(blindTo, l.Projector)
}

// hollows makes the stand-ins of a build's parts, a few at a time.
func hollows(ctx context.Context, parts []bigFileSpec, dir string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	next, ended := make(chan int), make(chan error)
	for range min(bigConnections, len(parts)) {
		go func() {
			var err error
			for i := range next {
				if err == nil {
					if err = hollow(ctx, parts[i], filepath.Join(dir, parts[i].SaveAs), i == 0); err != nil {
						cancel()
					}
				}
			}
			ended <- err
		}()
	}
	for i := range parts {
		next <- i
	}
	close(next)
	var why error
	for range min(bigConnections, len(parts)) {
		if err := <-ended; err != nil && (why == nil || errors.Is(why, errBigNoHF)) { // the first cause, not what it cut short
			why = err
		}
	}
	return why
}

// hollow makes a file at to that stands in for one on a page: its beginning is the real one, the rest is a hole.
func hollow(ctx context.Context, f bigFileSpec, to string, long bool) error {
	step, most := bigHeadStep/4, bigHeadMost/4
	if long { // the first part has the model's words in it, some megabytes of them
		step, most = bigHeadStep, bigHeadMost
	}
	var head []byte
	for {
		upTo := min(f.Size, int64(len(head))+step)
		more, err := bigStretch(ctx, f, span{int64(len(head)), upTo})
		if err != nil {
			return err
		}
		head = append(head, more...)
		n, err := ggufHeadLen(head)
		if err == nil {
			head = head[:n]
			break
		}
		if !errors.Is(err, errBigShort) || upTo == f.Size || int64(len(head)) >= most {
			return errBigCutOff
		}
		step = min(int64(len(head)), 16<<20)
	}
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	withHoles(out)
	_, werr := out.Write(head)
	return errors.Join(werr, out.Truncate(f.Size), out.Close())
}

// bigStretch fetches a small stretch of a file at once.
func bigStretch(ctx context.Context, f bigFileSpec, s span) ([]byte, error) {
	for try := 0; ; try++ {
		res, err := bigAsk(ctx, f.url(), s, false)
		if err == nil {
			var b []byte
			if err = bigAnswerOK(res, f.url(), s, false, f.Size); err == nil {
				if b, err = io.ReadAll(io.LimitReader(res.Body, s.To-s.From)); err == nil && int64(len(b)) < s.To-s.From {
					err = io.ErrUnexpectedEOF
				}
			}
			res.Body.Close()
			if err == nil {
				return b, nil
			}
		}
		var page errBigPage
		if errors.As(err, &page) {
			return nil, err
		}
		if try >= 4 || rest(ctx, time.Duration(2+2*try)*bigLookWait) != nil {
			return nil, errBigNoHF
		}
	}
}

var errBigShort = errors.New("the beginning goes on")

// ggufHeadLen is how long the beginning of a model's file is: everything up to its numbers. b is as much of the file as
// is here; errBigShort says that it isn't enough.
func ggufHeadLen(b []byte) (int, error) {
	at := 0
	take := func(n uint64) ([]byte, error) {
		if n > 1<<31 {
			return nil, errNotGGUF
		}
		if n > uint64(len(b)-at) {
			return nil, errBigShort
		}
		v := b[at : at+int(n)]
		at += int(n)
		return v, nil
	}
	u32 := func() (uint32, error) {
		v, err := take(4)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint32(v), nil
	}
	u64 := func() (uint64, error) {
		v, err := take(8)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint64(v), nil
	}
	str := func() error {
		n, err := u64()
		if err == nil {
			_, err = take(n)
		}
		return err
	}
	widths := map[uint32]uint64{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}
	if magic, err := take(4); err != nil {
		return 0, err
	} else if string(magic) != "GGUF" {
		return 0, errNotGGUF
	}
	version, err := u32()
	if err != nil {
		return 0, err
	}
	tensors, err := u64()
	if err != nil {
		return 0, err
	}
	keys, err := u64()
	if err != nil {
		return 0, err
	}
	if version < 2 || version > 1000 || keys > 1<<20 || tensors > 1<<22 {
		return 0, errNotGGUF
	}
	value := func(kind uint32) error {
		if w, ok := widths[kind]; ok {
			_, err := take(w)
			return err
		}
		switch kind {
		case 8:
			return str()
		case 9:
			of, err := u32()
			if err != nil {
				return err
			}
			n, err := u64()
			if err != nil {
				return err
			}
			if n > 1<<28 {
				return errNotGGUF
			}
			if w, ok := widths[of]; ok {
				_, err := take(n * w)
				return err
			}
			if of != 8 {
				return errNotGGUF
			}
			for range n {
				if err := str(); err != nil {
					return err
				}
			}
			return nil
		}
		return errNotGGUF
	}
	for range keys {
		if err := str(); err != nil {
			return 0, err
		}
		kind, err := u32()
		if err != nil {
			return 0, err
		}
		if err := value(kind); err != nil {
			return 0, err
		}
	}
	for range tensors {
		if err := str(); err != nil {
			return 0, err
		}
		dims, err := u32()
		if err != nil {
			return 0, err
		}
		if dims > 8 {
			return 0, errNotGGUF
		}
		if _, err := take(uint64(dims)*8 + 4 + 8); err != nil { // its sizes, its kind, and where it begins
			return 0, err
		}
	}
	return at, nil
}
