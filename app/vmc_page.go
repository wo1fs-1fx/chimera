package main

// The page subject for the visual memory (vmc.go): a web page a model is improving (an .html file and
// the files it uses), pictured the same way every round so a change can be seen and named ("the hero
// heading moved 40 px down").
//
// Keep copies the page and the files it names (Plan: and what those name, up to vmcPageKeepMost) into the
// round's state/. Render serves that copy, never the live project, from a server of its own on
// 127.0.0.1, and opens it in a hidden Chrome held as
// heldChrome holds the chat's checked pages (web_guard.go): it reaches its own server and the code
// libraries, nothing else, so its pictures don't depend on the internet beyond the libraries. Each load
// (one per window size) is a fresh tab whose clock starts at 2026-01-01 12:00:00 UTC on Chrome's virtual
// time, with vmc_page.js in it before the page's own scripts (its top comment says what it holds still
// and why): the page gets two seconds of its own time, a frame every 1/60 s, then it's held still and
// taken. Its videos are let come to their first frame in steps of no time (media), and animated pictures
// hold their first frame.
//
// The views (Setup picks them when none are given):
//
//	desktop       the window at 1,440 × 900, the page's top
//	phone         390 × 844 as a phone (its user agent, touch, a phone's layout), device scale 1
//	full          the whole page at desktop width, up to vmcPageFullMost pixels (Height says how much),
//	              put together a window at a time as check_page's full_page does (a header fixed to the
//	              window shows once, a section that fades in as it's scrolled to shows, lazy pictures load)
//	section-N     a main section of the page (From: its selector), cut from the same whole page by its box
//	NAME (WxH)    any other window size; under vmcPageMobileBelow pixels wide it's a phone's
//
// Every view is the clay pass only: a page is its own picture (opaque, its own colours) and has no ids,
// parts or look passes. The pictures are at the page's own CSS pixels (device scale 1), so the rig's Size
// doesn't apply to them and a box in a view is in the same pixels as the picture.
//
// The facts are the page's landmarks (vmc_page.js landmarks()) measured at desktop width, as VMCParts:
// Name its path from the nearest element with an id, unique in the page, a step that's one of several of
// its kind named by what it says rather than by its place ("section#features > div > article(Numbers you
// trust) > h3"), so adding or moving one renames none of the others; Type its tag, Box and Dims in page
// pixels, Loc its middle,
// Parent the landmark it's in, Text its first 60 characters, TextHash its own words (those not inside a
// landmark in it, so an edit to a heading changes the heading and not every section around it), Font,
// Color and Bg (what shows: Bg the backgrounds behind it laid over each other), and OwnColor and OwnBg (its
// own, as its style gives them). Per view, Boxes holds each landmark's box in that view's pixels and Out the
// landmarks outside it (for a section, those of its own that its picture doesn't show).

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed vmc_page.js
var vmcPageJS string

const (
	vmcPageDesktopW, vmcPageDesktopH = 1440, 900
	vmcPagePhoneW, vmcPagePhoneH     = 390, 844
	vmcPageMobileBelow               = 768   // a window narrower than this is a phone's
	vmcPageFullMost                  = 4000  // pixels of the page the full view takes, unless its Height says otherwise
	vmcPageSectionMost               = 4000  // pixels of a section its view takes
	vmcPageScrollMost                = 12000 // pixels of the page a render scrolls through, at most
	vmcPageSectionsMost              = 6
	vmcPageLandmarksMost             = 300
	vmcPageFirstFrames               = 120 // the page's first 2 s, a frame every 1/60 s
	vmcPageScrollFrames              = 60  // 1 s after each scroll: a section that fades in as it's scrolled to
	vmcPageSeenFrames                = 6   // ...and after it's held still, for what only then heard it came into view
	vmcPageKeepFilesMost             = 2000
	// vmcPageStarveMost is how many tasks a page may run in a row before its time is moved on all the same:
	// a page that always has one waiting (a scheduler posting to a MessageChannel) never lets its time run by
	// itself, so its frames never came. Counted in tasks, so such a page gets about as far every round, though
	// not always to the task: Chrome's own work on the page's thread, which runs in real time, counts too.
	vmcPageStarveMost = 100
	vmcPageKeptNote   = ".vmc-page.json" // in state/: what Keep left out (hidden, so never served)

	vmcPageDesktopUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
	vmcPagePhoneUA   = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
)

var (
	vmcPageKeepMost   int64 = 50 << 20                                     // bytes of the page's folder kept
	vmcPageSettleMost       = 10 * time.Second                             // real time a page gets for its first 2 s, or for a scroll
	vmcPageRenderMost       = 4 * time.Minute                              // a whole render
	vmcPageMediaMost        = 5 * time.Second                              // real time the videos in a window get to come to a frame
	vmcPageClock            = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) // where every load's clock starts
)

// newVMCPageRenderer is the renderer for kind "page".
func newVMCPageRenderer() vmcRenderer { return vmcPageRenderer{} }

type vmcPageRenderer struct{}

// ---------- setup ----------

// Setup picks the views when none are given: desktop, phone, full and up to vmcPageSectionsMost of the
// page's main sections (found in a hidden Chrome, on a copy of the page). Views given are kept and
// filled in: a full view's width and how much it takes, a section's window, and each section's selector
// checked on the page, since the rig is frozen and a typo would stay for good.
func (vmcPageRenderer) Setup(ctx context.Context, project string, rig *VMCRig) error {
	if ext := strings.ToLower(path.Ext(rig.Subject)); ext != ".html" && ext != ".htm" {
		return fmt.Errorf("a page is an .html file, not %s", path.Base(rig.Subject))
	}
	rig.Passes = []string{"clay"}
	if len(rig.Views) == 0 {
		type section struct {
			Sel string `json:"sel"`
		}
		secs, err := vmcPageLook(ctx, project, *rig, func(ctx context.Context, t *vmcPageTab) ([]section, error) {
			var out []section
			err := t.evalJSON(ctx, fmt.Sprintf("__vmc.sections({most: %d})", vmcPageSectionsMost), &out)
			return out, err
		})
		if err != nil {
			return err
		}
		rig.Views = []VMCView{
			{Name: "desktop", Kind: "viewport", Width: vmcPageDesktopW, Height: vmcPageDesktopH},
			{Name: "phone", Kind: "viewport", Width: vmcPagePhoneW, Height: vmcPagePhoneH},
			{Name: "full", Kind: "full", Width: vmcPageDesktopW, Height: vmcPageFullMost},
		}
		for i, s := range secs {
			rig.Views = append(rig.Views, VMCView{Name: fmt.Sprintf("section-%d", i+1), Kind: "section", From: s.Sel,
				Width: vmcPageDesktopW, Height: vmcPageDesktopH})
		}
		rig.Main = "desktop"
		return nil
	}
	var sels []string
	for i := range rig.Views {
		v := &rig.Views[i]
		switch v.Kind {
		case "viewport":
			if v.Width <= 0 || v.Height <= 0 {
				v.Width, v.Height = vmcPageDesktopW, vmcPageDesktopH
			}
			if v.Width < 64 || v.Height < 64 {
				return fmt.Errorf("view %s is %d × %d pixels: a page's window is at least 64 × 64", v.Name, v.Width, v.Height)
			}
		case "full":
			if v.Width <= 0 {
				v.Width = vmcPageDesktopW
			}
			if v.Height <= 0 {
				v.Height = vmcPageFullMost
			}
			if v.Width < 64 || v.Height < 64 {
				return fmt.Errorf("view %s is %d pixels wide and takes %d pixels of the page: at least 64 each", v.Name, v.Width, v.Height)
			}
		case "section":
			if strings.TrimSpace(v.From) == "" {
				return fmt.Errorf("view %s needs the selector of the part of the page it shows", v.Name)
			}
			v.From = strings.TrimSpace(v.From)
			if v.Width <= 0 || v.Height <= 0 {
				v.Width, v.Height = vmcPageDesktopW, vmcPageDesktopH
			}
			if v.Width < 64 || v.Height < 64 {
				return fmt.Errorf("view %s is taken in a %d × %d window: a page's window is at least 64 × 64", v.Name, v.Width, v.Height)
			}
			sels = append(sels, v.From)
		default:
			return fmt.Errorf("a page's views are windows (desktop, phone, NAME=WIDTHxHEIGHT), full and section=SELECTOR, not %s (a %s view)", v.Name, v.Kind)
		}
	}
	if len(sels) == 0 {
		return nil
	}
	type found struct {
		Bad   string `json:"bad"`
		Count int    `json:"count"`
		Shown bool   `json:"shown"`
	}
	type look struct {
		Found []found  `json:"found"`
		IDs   []string `json:"ids"`
	}
	res, err := vmcPageLook(ctx, project, *rig, func(ctx context.Context, t *vmcPageTab) (look, error) {
		var out look
		arg, _ := json.Marshal(sels)
		err := t.evalJSON(ctx, "({found: __vmc.check("+string(arg)+"), ids: __vmc.ids()})", &out)
		return out, err
	})
	if err != nil {
		return err
	}
	k := 0
	for _, v := range rig.Views {
		if v.Kind != "section" || k >= len(res.Found) {
			continue
		}
		f := res.Found[k]
		k++
		switch {
		case f.Bad != "":
			return fmt.Errorf("view %s: `%s` isn't a selector Chrome can read (%s)", v.Name, v.From, strings.TrimSuffix(f.Bad, "."))
		case f.Count == 0:
			ids := "nothing on it has an id"
			if len(res.IDs) > 0 {
				ids = "its ids: #" + strings.Join(res.IDs, ", #")
			}
			return fmt.Errorf("view %s: `%s` matches nothing on the page (%s)", v.Name, v.From, ids)
		case !f.Shown:
			return fmt.Errorf("view %s: `%s` matches something that isn't showing at %s px wide, so it has no picture", v.Name, v.From, fmtNum(v.Width))
		}
	}
	return nil
}

// vmcPageLook opens the page as it is now in the project (a copy of it, as a round's state would be) at
// desktop width and runs do on it: Setup's look at the page.
func vmcPageLook[T any](ctx context.Context, project string, rig VMCRig, do func(context.Context, *vmcPageTab) (T, error)) (T, error) {
	var zero T
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tmp, err := vmcTempDir("page")
	if err != nil {
		return zero, err
	}
	defer os.RemoveAll(tmp)
	if _, err := (vmcPageRenderer{}).Keep(ctx, project, rig, tmp); err != nil {
		return zero, err
	}
	b, err := vmcPageBrowse(ctx, tmp, rig)
	if err != nil {
		return zero, err
	}
	defer b.close()
	t, err := b.load(ctx, vmcPageWindow{w: vmcPageDesktopW, h: vmcPageDesktopH})
	if err != nil {
		return zero, err
	}
	defer t.close()
	return do(ctx, t)
}

// ---------- keeping the page ----------

// Plan is what a round keeps of the page, laid out as in the project: the page, the files it names (in its
// tags and styles, then in quotes in it), what those name in turn (a stylesheet's fonts and pictures, a
// script's models and data, a glTF's buffers, an OBJ's materials and theirs), then the files of a folder its
// code puts names together in ("sprites/" + name, `img/${n}.png`), in that order, all inside the page's
// folder, up to vmcPageKeepMost bytes and vmcPageKeepFilesMost files: what didn't fit is noted in
// state/.vmc-page.json for Render to say. A file the page doesn't name isn't kept, so a folder of unused
// files neither costs a copy a round (1,500 of them did: 9 s a snap) nor makes a round when it changes.
// Hidden files, a visual memory's folder (this one, or another) and links out of the project are left out.
func (vmcPageRenderer) Plan(ctx context.Context, project string, rig VMCRig) (vmcKeepPlan, error) {
	if _, err := vmcSafeRel(project, rig.Subject); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return nil, err
	}
	subject := path.Clean(strings.ReplaceAll(rig.Subject, "\\", "/"))
	folder := path.Dir(subject) // the page's folder, relative to the project ("." at its top)
	ledger := rig.Dir
	if real, err := filepath.EvalSymlinks(ledger); err == nil {
		ledger = real
	}
	type file struct {
		rel  string // relative to the project, with slashes
		src  string // the file to copy (a link's target)
		size int64
	}
	var files []file
	seen := map[string]bool{}
	type text struct{ rel, body string }
	var texts []text
	read := 0 // bytes of the texts read for names
	add := func(rel string) {
		if seen[rel] {
			return
		}
		seen[rel] = true
		src, size, ok := vmcPageKeepable(root, folder, ledger, rel)
		if !ok {
			return
		}
		files = append(files, file{rel: rel, src: src, size: size})
		if vmcPageScanned(rel) && size <= vmcPageTextMost && len(texts) < vmcPageTextsMost && read+int(size) <= vmcPageTextsBytes {
			if b, err := os.ReadFile(src); err == nil {
				texts = append(texts, text{rel: rel, body: string(b)})
				read += len(b)
			}
		}
	}
	add(subject)
	if len(files) == 0 {
		return nil, fmt.Errorf("the page %s can't be kept (it's a link out of the project, or hidden)", subject)
	}
	var folders []string
	for i := 0; i < len(texts); i++ { // what a file names, and what that names in turn
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t := texts[i]
		for _, ref := range vmcPageRawRefs(t.body, t.rel) {
			for _, rel := range vmcPageResolve(ref, t.rel, folder) {
				add(rel)
			}
		}
		for _, ref := range vmcPageFolderRefs(t.body) {
			for _, rel := range vmcPageResolve(ref, t.rel, folder) {
				if !slices.Contains(folders, rel) {
					folders = append(folders, rel)
				}
			}
		}
	}
	for _, dir := range folders { // a folder its code puts names together in: all of it, nearest first
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, rel := range vmcPageFolderFiles(root, folder, ledger, dir) {
			add(rel)
		}
	}
	var plan vmcKeepPlan
	var kept int64
	leftFiles, leftBytes := 0, int64(0)
	for _, f := range files {
		if f.rel != subject && (kept+f.size > vmcPageKeepMost || len(plan) >= vmcPageKeepFilesMost) {
			leftFiles++
			leftBytes += f.size
			continue
		}
		plan = append(plan, vmcKeepFile{Rel: f.rel, Src: f.src, Sum: true})
		kept += f.size
	}
	if leftFiles > 0 {
		note, err := vmcJSONBytes(vmcPageLeft{Files: leftFiles, Bytes: leftBytes})
		if err != nil {
			return nil, err
		}
		plan = append(plan, vmcKeepFile{Rel: vmcPageKeptNote, Data: note, Sum: true})
	}
	return plan, nil
}

// Keep copies what Plan says into state/ and gives the state's sum.
func (r vmcPageRenderer) Keep(ctx context.Context, project string, rig VMCRig, state string) (string, error) {
	return vmcKeepNow(ctx, r, project, rig, state)
}

const (
	vmcPageTextsMost  = 100      // files a page's plan reads for the names in them
	vmcPageTextMost   = 2 << 20  // bytes of one of them
	vmcPageTextsBytes = 16 << 20 // and of all of them
)

// vmcPageKeepable is a file of the page's folder a round may keep (rel relative to the project): not
// hidden, not in a visual memory's folder, a link only when it stays in the project, a plain file. It gives
// the file to copy (a link's target) and its size.
func vmcPageKeepable(root, folder, ledger, rel string) (string, int64, bool) {
	if !vmcStateRel(rel) || folder != "." && !strings.HasPrefix(rel, folder+"/") {
		return "", 0, false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return "", 0, false
		}
	}
	for d := path.Dir(rel); d != "." && d != folder; d = path.Dir(d) {
		if vmcPageIsLedger(filepath.Join(root, filepath.FromSlash(d))) {
			return "", 0, false // another subject's visual memory: every round of it would come into each of this page's
		}
	}
	src, err := vmcSafeRel(root, rel) // a link that stays in the project, to nothing hidden
	if err != nil || ledger != "" && vmcInside(ledger, src) {
		return "", 0, false
	}
	st, err := os.Stat(src)
	if err != nil || !st.Mode().IsRegular() {
		return "", 0, false
	}
	return src, st.Size(), true
}

// vmcPageScanned says whether a file's text is read for the files it names.
func vmcPageScanned(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html", ".htm", ".xhtml", ".svg", ".css", ".js", ".mjs", ".cjs", ".json", ".webmanifest", ".gltf", ".mtl", ".obj":
		return true
	}
	return false
}

// vmcPageResolve is where a name a file of the page gives points, as paths relative to the project inside the
// page's folder: from its folder's top when it starts with "/" (the page's server's top is its folder), else
// beside the file that names it (a stylesheet's url(), a module's import, a glTF's buffer) and beside the page
// (a script's fetch and load go by the page's address). A link elsewhere, an anchor or data gives none.
func vmcPageResolve(ref, from, folder string) []string {
	u := strings.TrimSpace(ref)
	if u == "" || strings.HasPrefix(u, "#") || strings.HasPrefix(u, "//") || vmcPageSchRe.MatchString(u) {
		return nil
	}
	u, _, _ = strings.Cut(u, "#")
	u, _, _ = strings.Cut(u, "?")
	if p, err := url.PathUnescape(u); err == nil {
		u = p
	}
	if u == "" {
		return nil
	}
	var out []string
	in := func(rel string) {
		if (folder == "." || strings.HasPrefix(rel, folder+"/")) && vmcStateRel(rel) && !slices.Contains(out, rel) {
			out = append(out, rel)
		}
	}
	if strings.HasPrefix(u, "/") {
		in(path.Join(folder, u))
		return out
	}
	in(path.Join(path.Dir(from), u))
	in(path.Join(folder, u))
	return out
}

var (
	vmcPageStringRe = regexp.MustCompile("[\"'`]([^\"'`\\s<>]{1,240})[\"'`]")
	vmcPageFileRe   = regexp.MustCompile(`\.[A-Za-z0-9]{1,8}$`)
	vmcPageTmplRe   = regexp.MustCompile(`\$\{[^}]*\}`)
)

// vmcPageRawRefs are the names a file of the page gives other files, as written there (not yet resolved):
// in its attributes and styles (src, href, srcset, url(…)), in quotes, and an OBJ's or MTL's own (mtllib,
// map_Kd and the like, which aren't quoted).
func vmcPageRawRefs(text, rel string) []string {
	var raw []string
	switch strings.ToLower(path.Ext(rel)) {
	case ".obj", ".mtl":
		for _, line := range strings.Split(text, "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			if k := strings.ToLower(f[0]); k == "mtllib" || strings.HasPrefix(k, "map_") || k == "bump" || k == "disp" || k == "decal" || k == "norm" || k == "refl" {
				raw = append(raw, f[len(f)-1])
			}
		}
	}
	for _, m := range vmcPageAttrRe.FindAllStringSubmatch(text, -1) {
		v := m[1] + m[2] + m[3]
		if strings.Contains(strings.ToLower(m[0]), "srcset") {
			for _, part := range strings.Split(v, ",") {
				if f := strings.Fields(part); len(f) > 0 {
					raw = append(raw, f[0])
				}
			}
			continue
		}
		raw = append(raw, v)
	}
	for _, m := range vmcPageURLRe.FindAllStringSubmatch(text, -1) {
		raw = append(raw, m[1]+m[2]+m[3])
	}
	for _, m := range vmcPageQuoteRe.FindAllStringSubmatch(text, -1) {
		raw = append(raw, m[1])
	}
	return raw
}

// vmcPageFolderRefs are the folders a file's code puts names together in, as written there: a quoted
// string that isn't a file's name but holds a folder ("sprites/", "frames/run_"), and a template's literal
// part (`img/${n}.png` gives "img/"). Each gives the part up to its last slash.
func vmcPageFolderRefs(text string) []string {
	var out []string
	for _, m := range vmcPageStringRe.FindAllStringSubmatch(text, -1) {
		q := m[1]
		if strings.Contains(q, "//") || vmcPageSchRe.MatchString(q) {
			continue
		}
		pieces := vmcPageTmplRe.Split(q, -1)
		tmpl := len(pieces) > 1
		for _, piece := range pieces {
			if !tmpl && vmcPageFileRe.MatchString(piece) {
				continue // a file's own name: that file is named, not its folder
			}
			i := strings.LastIndex(piece, "/")
			if i < 0 {
				continue
			}
			if dir := strings.TrimSuffix(piece[:i+1], "/"); strings.Trim(dir, "./") != "" {
				out = append(out, dir+"/")
			}
		}
	}
	return out
}

// vmcPageFolderFiles are the files of a folder of the page's folder (rel relative to the project) that a
// round may keep, nearest first, then by name: none of node_modules, hidden or a visual memory's folder.
func vmcPageFolderFiles(root, folder, ledger, rel string) []string {
	rel = strings.TrimSuffix(rel, "/")
	if !vmcStateRel(rel) || folder != "." && rel != folder && !strings.HasPrefix(rel, folder+"/") {
		return nil
	}
	top := filepath.Join(root, filepath.FromSlash(rel))
	if st, err := os.Stat(top); err != nil || !st.IsDir() {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		r, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != top && (strings.HasPrefix(name, ".") || name == "node_modules" || vmcPageIsLedger(p) || ledger != "" && vmcInside(ledger, p)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasPrefix(name, ".") && len(out) < vmcPageKeepFilesMost {
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := strings.Count(out[i], "/"), strings.Count(out[j], "/"); a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out
}

// vmcPageLeft is what Plan left out of the files the page names (past what a page keeps).
type vmcPageLeft struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// vmcPageIsLedger says whether a folder is a visual memory's (vmc.json and rounds/ in it): another
// subject's, kept beside this page, would bring every round of its own into each of this page's.
func vmcPageIsLedger(dir string) bool {
	return fileExists(filepath.Join(dir, "vmc.json")) && fileExists(filepath.Join(dir, "rounds"))
}

var (
	vmcPageAttrRe = regexp.MustCompile(`(?i)\s(?:src|href|poster|data|srcset|data-src|data-srcset|imagesrcset)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	vmcPageURLRe  = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)'"\s]+))\s*\)`)
	vmcPageSchRe  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

var vmcPageQuoteRe = regexp.MustCompile("[\"'`]([^\"'`\\s<>(){}?#]{1,240}\\.[A-Za-z0-9]{1,8})(?:[?#][^\"'`\\s]*)?[\"'`]")

// vmcPageQuoted are the paths in quotes in a page or a script ("assets/ship.glb"), as paths in the
// page's folder.
func vmcPageQuoted(text string) []string {
	var out []string
	for _, m := range vmcPageQuoteRe.FindAllStringSubmatch(text, -1) {
		u := m[1]
		if strings.HasPrefix(u, "//") || vmcPageSchRe.MatchString(u) {
			continue
		}
		if c := path.Clean("/" + u); c != "/" {
			out = append(out, c[1:])
		}
	}
	return out
}

// vmcPageRefs are the files a page names in its attributes and styles (src, href, srcset, url(…)),
// in order, as paths in its folder: what a browser asks its server for, with "/" its folder's top.
func vmcPageRefs(page string) []string {
	var raw []string
	for _, m := range vmcPageAttrRe.FindAllStringSubmatch(page, -1) {
		v := m[1] + m[2] + m[3]
		if strings.Contains(strings.ToLower(m[0]), "srcset") {
			for _, part := range strings.Split(v, ",") {
				if f := strings.Fields(part); len(f) > 0 {
					raw = append(raw, f[0])
				}
			}
			continue
		}
		raw = append(raw, v)
	}
	for _, m := range vmcPageURLRe.FindAllStringSubmatch(page, -1) {
		raw = append(raw, m[1]+m[2]+m[3])
	}
	var out []string
	for _, u := range raw {
		u = strings.TrimSpace(u)
		if u == "" || strings.HasPrefix(u, "#") || strings.HasPrefix(u, "//") || vmcPageSchRe.MatchString(u) {
			continue
		}
		u, _, _ = strings.Cut(u, "#")
		u, _, _ = strings.Cut(u, "?")
		if p, err := url.PathUnescape(u); err == nil {
			u = p
		}
		if c := path.Clean("/" + u); c != "/" {
			out = append(out, c[1:])
		}
	}
	return out
}

// ---------- serving the kept page ----------

// vmcPageTypes are what the page's server says its files are. A table of its own, not the computer's
// (mime.TypeByExtension reads system files), so a page renders the same on every computer: a module
// script served as anything but JavaScript doesn't run.
var vmcPageTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".xhtml": "application/xhtml+xml",
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".cjs": "text/javascript; charset=utf-8", ".json": "application/json", ".map": "application/json",
	".webmanifest": "application/manifest+json", ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg",
	".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon",
	".bmp": "image/bmp", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg", ".mov": "video/quicktime",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".oga": "audio/ogg", ".m4a": "audio/mp4",
	".flac": "audio/flac", ".glb": "model/gltf-binary", ".gltf": "model/gltf+json", ".wasm": "application/wasm",
	".txt": "text/plain; charset=utf-8", ".md": "text/markdown; charset=utf-8", ".csv": "text/csv; charset=utf-8",
	".xml": "application/xml", ".pdf": "application/pdf", ".obj": "text/plain; charset=utf-8",
	".mtl": "text/plain; charset=utf-8",
}

// vmcPageFiles serves a kept page's folder (state/<the page's folder>): plain files only, never a
// folder's listing, a hidden file or anything a link leads to outside it.
type vmcPageFiles struct{ root string } // absolute, links resolved

func (f vmcPageFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	full, ok := f.file(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	fh, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	ct := vmcPageTypes[strings.ToLower(filepath.Ext(full))]
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// No Last-Modified: a copy's time differs each round, and a page can show document.lastModified.
	http.ServeContent(w, r, st.Name(), time.Time{}, fh)
}

// file is the file a request's path names, if it may be served. The folder's top is its index.html
// (as a site's server answers it, and as a single-page app expects to be opened); no folder is listed.
func (f vmcPageFiles) file(p string) (string, bool) {
	if p == "/" || p == "" {
		for _, index := range []string{"index.html", "index.htm"} {
			if real, err := filepath.EvalSymlinks(filepath.Join(f.root, index)); err == nil && vmcInside(f.root, real) {
				return real, true
			}
		}
		return "", false
	}
	if strings.HasSuffix(p, "/") {
		return "", false // a folder: no listings
	}
	clean := path.Clean("/" + p)
	if clean == "/" {
		return "", false
	}
	for _, seg := range strings.Split(clean[1:], "/") {
		if seg == "" || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	real, err := filepath.EvalSymlinks(filepath.Join(f.root, filepath.FromSlash(clean[1:])))
	if err != nil || !vmcInside(f.root, real) {
		return "", false
	}
	return real, true
}

// ---------- a hidden Chrome for one render ----------

// vmcPageBrowser is a render's server and hidden Chrome: the page's folder served on 127.0.0.1, Chrome
// held to it and the code libraries, and the tab Chrome started with, which makes the others.
type vmcPageBrowser struct {
	srv    *http.Server
	port   int
	page   string // the page's address
	h      *headless
	ctl    *cdpConn
	unhold func()
	init   string // vmc_page.js with the rig's seed
}

// vmcPageBrowse serves state's copy of the page and starts Chrome for it.
func vmcPageBrowse(ctx context.Context, state string, rig VMCRig) (*vmcPageBrowser, error) {
	chrome := chromePath()
	if chrome == "" {
		return nil, errors.New("a page is pictured in a hidden Chrome, and there's no Chrome (or Chromium, or Edge) on this computer" + getChrome())
	}
	subject := path.Clean(strings.ReplaceAll(rig.Subject, "\\", "/"))
	root, err := filepath.EvalSymlinks(filepath.Join(state, filepath.FromSlash(path.Dir(subject))))
	if err != nil {
		return nil, fmt.Errorf("the kept page's folder is missing: %w", err)
	}
	if !fileExists(filepath.Join(root, path.Base(subject))) {
		return nil, fmt.Errorf("the kept page, %s, is missing", subject)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("couldn't serve the page: %w", err)
	}
	b := &vmcPageBrowser{port: ln.Addr().(*net.TCPAddr).Port}
	b.srv = &http.Server{Handler: vmcPageFiles{root: root}, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = b.srv.Serve(ln) }()
	b.page = fmt.Sprintf("http://127.0.0.1:%d/", b.port)
	if base := strings.ToLower(path.Base(subject)); base != "index.html" && (base != "index.htm" || fileExists(filepath.Join(root, "index.html"))) {
		b.page += escapePath(path.Base(subject)) // an index page is opened at its folder's top, as a site's is
	}
	opts, _ := json.Marshal(map[string]any{"seed": uint32(rig.Seed)})
	b.init = strings.TrimSpace(vmcPageJS) + "(" + string(opts) + ");"
	extra, unhold, err := heldChrome(b.port)
	if err != nil {
		b.close()
		return nil, fmt.Errorf("couldn't keep the page off the internet: %w", err)
	}
	b.unhold = unhold
	// Animated pictures (GIF, WebP, APNG) hold their first frame: Chrome moves them on in real time, so one
	// showed another frame every round.
	extra = append(extra, "--lang=en-US", "--force-color-profile=srgb", "--disable-renderer-backgrounding",
		"--disable-background-timer-throttling", "--disable-backgrounding-occluded-windows", "--blink-settings=imageAnimationPolicy=2")
	if b.h, err = startHeadless(ctx, chrome, vmcPageDesktopW, vmcPageDesktopH, extra...); err != nil {
		b.close()
		return nil, fmt.Errorf("Chrome couldn't start here: %w", err)
	}
	ws, err := b.h.pageSocket(ctx)
	if err != nil {
		b.close()
		return nil, err
	}
	if b.ctl, err = cdpDial(ctx, ws); err != nil {
		b.close()
		return nil, fmt.Errorf("couldn't talk to Chrome: %w", err)
	}
	go func() {
		for range b.ctl.events {
		}
	}()
	// No downloads: a page's own download link must not put a file in the person's Downloads.
	deny := map[string]any{"behavior": "deny"}
	if _, err := b.ctl.call(ctx, "Browser.setDownloadBehavior", deny); err != nil {
		_, _ = b.ctl.call(ctx, "Page.setDownloadBehavior", deny)
	}
	return b, nil
}

func (b *vmcPageBrowser) close() {
	if b == nil {
		return
	}
	if b.ctl != nil {
		b.ctl.close()
	}
	b.h.stop()
	if b.srv != nil {
		b.srv.Close()
	}
	if b.unhold != nil {
		b.unhold()
	}
}

// vmcPageWindow is the window a load's tab has.
type vmcPageWindow struct {
	w, h   int
	mobile bool
}

func (w vmcPageWindow) words() string {
	s := fmt.Sprintf("%s × %s window", fmtNum(w.w), fmtNum(w.h))
	if w.mobile {
		s += " as a phone"
	}
	return s
}

// vmcPageTab is one load of the page: a tab of its own (a fresh one, since a tab's virtual time can't
// be set back to its start), its events, and how far its clock has gone.
type vmcPageTab struct {
	b      *vmcPageBrowser
	id     string
	cc     *cdpConn
	win    vmcPageWindow
	log    *pageLog
	budget chan struct{} // a virtual-time step ran out
	frames int           // the page's frames run so far
	ms     int           // its virtual time so far, in milliseconds
	notes  []string
	mu     sync.Mutex
	dialog []string // what its dialogs said (each answered)
	// real: a script that never stopped was stopped (stuck), and its clock runs in real time from
	// then on: Chrome gives no picture of a tab held on virtual time after that.
	real bool
	// mediaGone: a video had no frame to show after vmcPageMediaMost: not waited for again in this tab.
	mediaGone bool
}

// load opens the page in a new tab with window win, gives it its first two seconds a frame at a time,
// and holds it still.
func (b *vmcPageBrowser) load(ctx context.Context, win vmcPageWindow) (*vmcPageTab, error) {
	res, err := b.ctl.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		return nil, fmt.Errorf("Chrome couldn't open a tab: %w", err)
	}
	var tg struct {
		TargetID string `json:"targetId"`
	}
	if json.Unmarshal(res, &tg) != nil || tg.TargetID == "" {
		return nil, errors.New("Chrome couldn't open a tab")
	}
	t := &vmcPageTab{b: b, id: tg.TargetID, win: win, budget: make(chan struct{}, 1)}
	t.log = &pageLog{base: fmt.Sprintf("http://127.0.0.1:%d/", b.port), loaded: make(chan struct{}), requests: map[string]string{},
		seenFail: map[string]bool{}, held: true}
	if t.cc, err = cdpDial(ctx, fmt.Sprintf("ws://127.0.0.1:%d/devtools/page/%s", b.h.port, tg.TargetID)); err != nil {
		_, _ = b.ctl.call(ctx, "Target.closeTarget", map[string]any{"targetId": tg.TargetID})
		return nil, fmt.Errorf("couldn't talk to Chrome's tab: %w", err)
	}
	go t.events()
	ua, platform := vmcPageDesktopUA, "MacIntel"
	if win.mobile {
		ua, platform = vmcPagePhoneUA, "iPhone"
	}
	touch := map[string]any{"enabled": false}
	if win.mobile {
		touch = map[string]any{"enabled": true, "maxTouchPoints": 5}
	}
	for _, c := range []struct {
		method   string
		params   any
		optional bool // an older Chrome may not have it: the page renders without it
	}{
		{"Page.enable", nil, false}, {"Runtime.enable", nil, false}, {"Network.enable", nil, true}, {"Log.enable", nil, true},
		// Each load a first visit: nothing an earlier load (another window's) stored, set or registered.
		{"Storage.clearDataForOrigin", map[string]any{"origin": fmt.Sprintf("http://127.0.0.1:%d", b.port), "storageTypes": "all"}, true},
		{"Network.clearBrowserCookies", nil, true},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": b.init}, false},
		{"Emulation.setDeviceMetricsOverride", map[string]any{"width": win.w, "height": win.h, "deviceScaleFactor": 1,
			"mobile": win.mobile, "screenWidth": win.w, "screenHeight": win.h}, false},
		{"Emulation.setTouchEmulationEnabled", touch, true},
		{"Emulation.setUserAgentOverride", map[string]any{"userAgent": ua, "acceptLanguage": "en-US,en", "platform": platform}, true},
		{"Emulation.setTimezoneOverride", map[string]any{"timezoneId": "UTC"}, true},
		{"Emulation.setLocaleOverride", map[string]any{"locale": "en-US"}, true},
		{"Emulation.setEmulatedMedia", map[string]any{"media": "", "features": []map[string]string{
			{"name": "prefers-color-scheme", "value": "light"}, {"name": "prefers-reduced-motion", "value": "no-preference"}}}, true},
		// CSS animations move only as the page's frames are run (vmc_page.js frame), not in real time.
		{"Animation.setPlaybackRate", map[string]any{"playbackRate": 0}, true},
		{"Emulation.setVirtualTimePolicy", map[string]any{"policy": "pause", "initialVirtualTime": float64(vmcPageClock.Unix())}, false},
	} {
		if _, err := t.cc.call(ctx, c.method, c.params); err != nil && !c.optional {
			t.close()
			return nil, fmt.Errorf("Chrome didn't do what was asked (%s: %v)", c.method, err)
		}
	}
	nav, err := t.cc.call(ctx, "Page.navigate", map[string]any{"url": b.page})
	if err != nil {
		t.close()
		return nil, fmt.Errorf("Chrome couldn't open the page: %w", err)
	}
	var n struct {
		ErrorText string `json:"errorText"`
	}
	if json.Unmarshal(nav, &n) == nil && n.ErrorText != "" {
		t.close()
		return nil, fmt.Errorf("Chrome couldn't open the page: %s", n.ErrorText)
	}
	if !t.drive(ctx, vmcPageFirstFrames) {
		t.notes = append(t.notes, fmt.Sprintf("In the %s the page hadn't run its first 2 s after %s (something it loads was slow, or a script kept working), so it was taken as it was then.",
			win.words(), durWords(vmcPageSettleMost)))
	}
	t.freeze(ctx, true)
	return t, nil
}

// events takes the tab's events: a step of virtual time ending, a dialog (answered, so the page isn't
// stuck behind it), and what the page said (pageLog: script errors, files it couldn't load, sites it was
// kept from).
func (t *vmcPageTab) events() {
	for m := range t.cc.events {
		switch m.Method {
		case "Emulation.virtualTimeBudgetExpired":
			select {
			case t.budget <- struct{}{}:
			default:
			}
		case "Page.javascriptDialogOpening":
			var p struct {
				Message       string `json:"message"`
				Type          string `json:"type"`
				DefaultPrompt string `json:"defaultPrompt"`
			}
			_ = json.Unmarshal(m.Params, &p)
			answer := map[string]any{"accept": p.Type != "beforeunload"}
			if p.Type == "prompt" {
				answer["promptText"] = p.DefaultPrompt
			}
			t.mu.Lock()
			if p.Type != "beforeunload" && len(t.dialog) < 3 {
				t.dialog = append(t.dialog, capRunes(strings.Join(strings.Fields(p.Message), " "), 120))
			}
			t.mu.Unlock()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, _ = t.cc.call(ctx, "Page.handleJavaScriptDialog", answer)
			}()
		default:
			t.log.take(m)
		}
	}
}

func (t *vmcPageTab) close() {
	if t == nil || t.cc == nil {
		return
	}
	t.cc.close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = t.b.ctl.call(ctx, "Target.closeTarget", map[string]any{"targetId": t.id})
}

// drive runs n of the page's frames: each moves its virtual time on 1/60 s (16 or 17 whole
// milliseconds, so 60 frames are exactly a second), waiting while what it loads is still coming (and
// moving on after vmcPageStarveMost of its tasks in a row), then runs the animation frames it asked for. It gives up after vmcPageSettleMost of real time (a page that
// waits on something that never comes, or a script that never stops) and says whether it got through.
// A tab on real time (stuck) has its frames run 1/60 s of real time apart.
func (t *vmcPageTab) drive(ctx context.Context, n int) bool {
	dctx, cancel := context.WithTimeout(ctx, vmcPageSettleMost)
	defer cancel()
	stop := func() bool {
		if ctx.Err() == nil {
			t.stuck(ctx)
		}
		return false
	}
	for k := 0; k < n; k++ {
		next := ((t.frames+1)*1000 + 30) / 60
		if t.real {
			select {
			case <-time.After(time.Duration(next-t.ms) * time.Millisecond):
			case <-dctx.Done():
				return stop()
			}
		} else {
			select {
			case <-t.budget: // a step that ended after it was given up on
			default:
			}
			if _, err := t.cc.call(dctx, "Emulation.setVirtualTimePolicy", map[string]any{"policy": "pauseIfNetworkFetchesPending", "budget": next - t.ms,
				"maxVirtualTimeTaskStarvationCount": vmcPageStarveMost}); err != nil {
				return stop()
			}
			select {
			case <-t.budget:
			case <-dctx.Done():
				return stop()
			}
		}
		t.ms, t.frames = next, t.frames+1
		// An error other than running out of time (the page still on its way in, say) is no matter.
		if _, err := t.cc.call(dctx, "Runtime.evaluate", map[string]any{"expression": "window.__vmc && __vmc.frame()", "returnByValue": true}); err != nil && dctx.Err() != nil {
			return stop()
		}
	}
	return true
}

// stuck holds virtual time where it is or, when the page doesn't answer (a script that never stops),
// stops what it's running so it can still be taken, and from then on lets its clock run in real time.
func (t *vmcPageTab) stuck(ctx context.Context) {
	if !t.answers(ctx) {
		_, _ = t.cc.call(ctx, "Runtime.terminateExecution", nil)
		if !t.real {
			t.notes = append(t.notes, fmt.Sprintf("In the %s the page's script didn't stop working, so Chimera stopped it to take the picture, and its time ran on as a clock's: this picture may differ from round to round.",
				t.win.words()))
		}
		t.real = true
	}
	policy := "pause"
	if t.real {
		policy = "advance"
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, _ = t.cc.call(pctx, "Emulation.setVirtualTimePolicy", map[string]any{"policy": policy})
}

// answers says whether the page answers a call within a second.
func (t *vmcPageTab) answers(ctx context.Context) bool {
	actx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, err := t.cc.call(actx, "Runtime.evaluate", map[string]any{"expression": "1", "returnByValue": true})
	return err == nil
}

// freeze holds the page still (vmc_page.js freeze, or again after a scroll) and waits until what it
// shows is drawn. Its videos get to a frame first, and again once they're set back to their start.
func (t *vmcPageTab) freeze(ctx context.Context, first bool) {
	t.media(ctx)
	t.hold(ctx, first)
	if t.media(ctx) {
		t.hold(ctx, false)
	}
}

// media lets the page's videos in the window come to a frame they can show (vmc_page.js waiting): one
// that plays, or plays by itself, with no frame yet, and one seeking. Chrome draws nothing of a page while
// a video it plays has no frame (no screenshot, no frame for the page's own waits), and the page takes in
// the frames its videos decode (on a thread of their own, in real time) only as its own time runs, which
// Chimera holds. So it gets steps of no time: what the page has to do now runs, and its clock stays where
// it is (a virtual-time budget of 0). Says whether it waited for any. A video that's no further after
// vmcPageMediaMost is left as it is, with a note (shot lets the page's time run if Chrome then draws
// nothing).
func (t *vmcPageTab) media(ctx context.Context) bool {
	if t.real || t.mediaGone {
		return false // the page's clock runs (or a video never came): nothing to wait for here
	}
	waited := false
	deadline := time.Now().Add(vmcPageMediaMost)
	for ctx.Err() == nil {
		var n int
		if t.evalJSON(ctx, "window.__vmc ? __vmc.waiting() : 0", &n) != nil || n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.mediaGone = true
			t.notes = append(t.notes, fmt.Sprintf("In the %s a video on the page had no frame to show after %s, so it may show differently from round to round.",
				t.win.words(), durWords(vmcPageMediaMost)))
			break
		}
		waited = true
		sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := t.cc.call(sctx, "Emulation.setVirtualTimePolicy", map[string]any{"policy": "pauseIfNetworkFetchesPending", "budget": 0})
		cancel()
		if err != nil {
			break
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	if waited {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, _ = t.cc.call(pctx, "Emulation.setVirtualTimePolicy", map[string]any{"policy": "pause"})
		cancel()
	}
	return waited
}

// hold runs vmc_page.js freeze (or again, after a scroll) and waits until what it shows is drawn.
func (t *vmcPageTab) hold(ctx context.Context, first bool) {
	expr := "window.__vmc ? __vmc.again() : true"
	if first {
		expr = "window.__vmc ? __vmc.freeze() : true"
	}
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := t.cc.call(fctx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true})
	if err != nil {
		if ctx.Err() == nil && !t.answers(ctx) {
			t.stuck(ctx)
		}
		return
	}
	if first {
		var r struct {
			Result struct {
				Value struct {
					Fonts bool `json:"fonts"`
				} `json:"value"`
			} `json:"result"`
		}
		if json.Unmarshal(res, &r) == nil && !r.Result.Value.Fonts {
			t.notes = append(t.notes, fmt.Sprintf("In the %s the page's fonts were still loading when it was taken.", t.win.words()))
		}
	}
}

// evalJSON runs an expression in the page (a promise is waited for) and reads its value into v.
func (t *vmcPageTab) evalJSON(ctx context.Context, expr string, v any) error {
	ectx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := t.cc.call(ectx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true})
	if err != nil {
		return fmt.Errorf("the page didn't answer Chimera (%v)", err)
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return err
	}
	if r.Exception != nil {
		why := r.Exception.Text
		if r.Exception.Exception != nil && r.Exception.Exception.Description != "" {
			why, _, _ = strings.Cut(r.Exception.Exception.Description, "\n")
		}
		return fmt.Errorf("Chimera's measuring failed in the page (%s)", why)
	}
	if len(r.Result.Value) == 0 {
		return errors.New("the page gave Chimera nothing back (its measuring wasn't installed)")
	}
	return json.Unmarshal(r.Result.Value, v)
}

// shot is a screenshot of the tab's window. A page whose script has stopped answering is stopped
// (stuck) and asked once more. One that answers while Chrome still draws nothing of it (something on it
// waits for its time to run, as a video with no frame does) has its time let run, with a note, and is
// asked once more.
func (t *vmcPageTab) shot(ctx context.Context) (*image.NRGBA, error) {
	var res json.RawMessage
	var err error
	for try := 0; try < 3; try++ {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		res, err = t.cc.call(sctx, "Page.captureScreenshot", map[string]any{"format": "png"})
		cancel()
		if err == nil || ctx.Err() != nil || try == 2 {
			break
		}
		if try == 0 || t.real {
			t.stuck(ctx)
			continue
		}
		t.real = true
		t.notes = append(t.notes, fmt.Sprintf("In the %s Chrome drew nothing of the page while its time was held, so its time was let run to take the picture: this picture may differ from round to round.",
			t.win.words()))
		pctx, pcancel := context.WithTimeout(ctx, 5*time.Second)
		_, _ = t.cc.call(pctx, "Emulation.setVirtualTimePolicy", map[string]any{"policy": "advance"})
		pcancel()
	}
	if err != nil {
		if ctx.Err() == nil && !t.answers(ctx) { // stopped scripts and all: it's Chrome itself (page_stuck.go)
			chromeSilent()
		}
		return nil, fmt.Errorf("Chrome gave no picture of the page (%v)", err)
	}
	var r struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("Chrome's picture of the page couldn't be read: %v", err)
	}
	return vmcNRGBA(img), nil
}

// scrollTo scrolls the page y pixels down and says where it got to.
func (t *vmcPageTab) scrollTo(ctx context.Context, y int) (int, error) {
	var got int
	err := t.evalJSON(ctx, fmt.Sprintf("__vmc.scrollTo(%d)", y), &got)
	return got, err
}

// ---------- rendering ----------

// vmcPageMetrics is how big the page is in a tab.
type vmcPageMetrics struct {
	Height int     `json:"height"` // what scrolls, in CSS pixels
	Width  int     `json:"width"`
	VW     int     `json:"vw"` // the window, in CSS pixels
	VH     int     `json:"vh"`
	Scale  float64 `json:"scale"` // the window's pixels a CSS pixel takes (a phone's page laid out wider than its screen is shown smaller)
	Left   float64 `json:"left"`  // where the window is on the page
	Top    float64 `json:"top"`
	Inner  string  `json:"inner"` // what scrolls when the window doesn't
}

// vmcPageMark is a landmark as vmc_page.js measures it.
type vmcPageMark struct {
	Name     string `json:"name"`
	Tag      string `json:"tag"`
	Parent   string `json:"parent"`
	Box      [4]int `json:"box"`     // x, y, w, h in page pixels
	Shown    bool   `json:"shown"`   // it shows now
	Present  bool   `json:"present"` // it's laid out, though it may be see-through for now (it fades in as it's scrolled to)
	Text     string `json:"text"`
	Hash     string `json:"hash"`
	Font     string `json:"font"`
	Color    string `json:"color"`
	Bg       string `json:"bg"`
	OwnColor string `json:"own_color"`
	OwnBg    string `json:"own_bg"`
}

// vmcPageSection is a section view's part of the page, as found in a tab.
type vmcPageSection struct {
	Bad    string   `json:"bad"`
	Count  int      `json:"count"`
	Shown  bool     `json:"shown"`
	Box    [4]int   `json:"box"`
	Name   string   `json:"name"`
	Inside []string `json:"inside"`
}

type vmcPageMarks struct {
	Parts    []vmcPageMark    `json:"parts"`
	Sections []vmcPageSection `json:"sections"`
	Metrics  vmcPageMetrics   `json:"metrics"`
}

// Render pictures the kept page in every view and measures its landmarks. Each window size is a load of
// its own; the desktop one comes first, since the landmarks are measured at desktop width.
func (vmcPageRenderer) Render(ctx context.Context, state string, rig VMCRig, views string) (VMCFacts, error) {
	ctx, cancel := context.WithTimeout(ctx, vmcPageRenderMost)
	defer cancel()
	facts := VMCFacts{Version: vmcVersion, Kind: "page", Units: "px", Parts: []VMCPart{}, Views: map[string]VMCViewFacts{}}
	var notes []string
	var left vmcPageLeft
	if vmcReadJSON(filepath.Join(state, vmcPageKeptNote), &left) == nil && left.Files > 0 {
		notes = append(notes, fmt.Sprintf("%s the page names (%s) %s kept with it: a page keeps up to %s in %s, so the page may miss them.",
			countOf(left.Files, "file", "files"), humanBytes(left.Bytes), map[bool]string{true: "wasn't", false: "weren't"}[left.Files == 1],
			humanBytes(vmcPageKeepMost), countOf(vmcPageKeepFilesMost, "file", "files")))
	}
	for _, p := range rig.Passes {
		if p != "clay" {
			notes = append(notes, "A page has only the clay pass, its own picture: the ids, parts and look passes are Blender's.")
			break
		}
	}
	b, err := vmcPageBrowse(ctx, state, rig)
	if err != nil {
		return VMCFacts{}, err
	}
	defer b.close()

	// The windows the views need, the desktop one first.
	desktop := vmcPageWindow{w: vmcPageDesktopW, h: vmcPageDesktopH}
	wins := []vmcPageWindow{desktop}
	byWin := map[vmcPageWindow][]VMCView{}
	for _, v := range rig.Views {
		w := vmcPageWindowFor(v)
		if _, ok := byWin[w]; !ok && w != desktop {
			wins = append(wins, w)
		}
		byWin[w] = append(byWin[w], v)
	}
	var parts map[string]bool // the landmarks' names, from the desktop load
	var logs []*pageLog
	var dialogs []string
	for _, win := range wins {
		t, err := b.load(ctx, win)
		if err != nil {
			return VMCFacts{}, err
		}
		got, err := vmcPageTake(ctx, t, byWin[win], views, win == desktop)
		t.close()
		if err != nil {
			return VMCFacts{}, err
		}
		notes = append(notes, t.notes...)
		notes = append(notes, got.notes...)
		logs = append(logs, t.log)
		t.mu.Lock()
		dialogs = append(dialogs, t.dialog...)
		t.mu.Unlock()
		if win == desktop {
			parts = map[string]bool{}
			seen := map[string]bool{}
			for _, m := range got.marks.Parts {
				if seen[m.Name] {
					continue // never two parts of one name
				}
				seen[m.Name] = true
				parts[m.Name] = true
				facts.Parts = append(facts.Parts, vmcPagePart(m))
			}
		}
		for name, vf := range got.views {
			facts.Views[name] = vmcPageOnlyParts(vf, parts)
		}
	}
	facts.Notes = append(notes, vmcPageSaid(logs, dialogs)...)
	return facts, nil
}

// vmcPageWindowFor is the window a view is taken in: a full or section view's is desktop's height at its
// own width.
func vmcPageWindowFor(v VMCView) vmcPageWindow {
	switch v.Kind {
	case "viewport":
		w := vmcPageWindow{w: v.Width, h: v.Height}
		if w.w <= 0 || w.h <= 0 {
			w.w, w.h = vmcPageDesktopW, vmcPageDesktopH
		}
		w.mobile = w.w < vmcPageMobileBelow
		return w
	case "section":
		w := vmcPageWindow{w: v.Width, h: v.Height}
		if w.w <= 0 || w.h <= 0 {
			w.w, w.h = vmcPageDesktopW, vmcPageDesktopH
		}
		return w
	}
	w := vmcPageWindow{w: v.Width, h: vmcPageDesktopH}
	if w.w <= 0 {
		w.w = vmcPageDesktopW
	}
	return w
}

// vmcPagePart is a landmark as a part.
func vmcPagePart(m vmcPageMark) VMCPart {
	x, y, w, h := float64(m.Box[0]), float64(m.Box[1]), float64(m.Box[2]), float64(m.Box[3])
	return VMCPart{Name: m.Name, Type: m.Tag, Parent: m.Parent, Loc: [3]float64{x + w/2, y + h/2, 0}, Rot: [4]float64{1, 0, 0, 0},
		Scale: [3]float64{1, 1, 1}, Box: [2][3]float64{{x, y, 0}, {x + w, y + h, 0}}, Dims: [3]float64{w, h, 0}, Render: m.Shown,
		Text: m.Text, TextHash: m.Hash, Font: m.Font, Color: m.Color, Bg: m.Bg, OwnColor: m.OwnColor, OwnBg: m.OwnBg}
}

// vmcPageOnlyParts keeps a view's boxes of the landmarks that are parts (a landmark only another window's
// layout has can't be named as a part).
func vmcPageOnlyParts(vf VMCViewFacts, parts map[string]bool) VMCViewFacts {
	if parts == nil {
		return vf
	}
	for name := range vf.Boxes {
		if !parts[name] {
			delete(vf.Boxes, name)
		}
	}
	var out []string
	for _, name := range vf.Out {
		if parts[name] {
			out = append(out, name)
		}
	}
	vf.Out = out
	return vf
}

// vmcPageTaken is what one load gave: its views' facts, its landmarks, and notes.
type vmcPageTaken struct {
	views map[string]VMCViewFacts
	marks vmcPageMarks
	notes []string
}

// vmcPageTake takes a loaded tab's views: its window, then (scrolling down) the whole page for full and
// section views, then its landmarks. The desktop load always scrolls through the page, so what fades in
// as it's scrolled to has before the landmarks are measured. What can't be measured becomes a note: the
// pictures are taken all the same.
func vmcPageTake(ctx context.Context, t *vmcPageTab, vs []VMCView, views string, desktop bool) (vmcPageTaken, error) {
	out := vmcPageTaken{views: map[string]VMCViewFacts{}}
	top, err := t.shot(ctx)
	if err != nil {
		return out, err
	}
	m := vmcPageMetrics{VW: top.Rect.Dx(), VH: top.Rect.Dy(), Height: top.Rect.Dy(), Scale: 1}
	measured := true
	if err := t.evalJSON(ctx, "__vmc.metrics()", &m); err != nil {
		measured = false
		out.notes = append(out.notes, fmt.Sprintf("In the %s the page couldn't be measured (%v), so only its window was taken.", t.win.words(), err))
	}
	var full []VMCView
	var secs []string
	fullMost := 0
	for _, v := range vs {
		switch v.Kind {
		case "full":
			full = append(full, v)
			fullMost = max(fullMost, vmcPageFullHeight(v))
		case "section":
			secs = append(secs, v.From)
		}
	}
	// How far down to go: the full views' part of the page and the sections' bottoms; for the desktop
	// load, all of it.
	end := min(m.Height, max(fullMost, m.VH))
	switch {
	case desktop:
		end = m.Height
	case len(secs) > 0:
		var pre vmcPageMarks
		arg, _ := json.Marshal(map[string]any{"most": 1, "sections": secs})
		if t.evalJSON(ctx, "__vmc.landmarks("+string(arg)+")", &pre) == nil {
			for _, s := range pre.Sections {
				if s.Count > 0 {
					end = max(end, s.Box[1]+min(s.Box[3], vmcPageSectionMost))
				}
			}
		}
	}
	end = min(end, m.Height, vmcPageScrollMost)
	keep := len(full) > 0 || len(secs) > 0 // put the windows together, or only scroll through
	page, covered, scrolled := top, top.Rect.Dy(), false
	if measured {
		page, covered, scrolled = vmcPageScroll(ctx, t, m, top, end, keep)
	}
	if scrolled {
		if !t.drive(ctx, vmcPageScrollFrames) {
			out.notes = append(out.notes, fmt.Sprintf("In the %s the page hadn't settled after %s back at its top, so its landmarks were measured as it was then.",
				t.win.words(), durWords(vmcPageSettleMost)))
		}
		t.freeze(ctx, false)
	}
	most := vmcPageLandmarksMost
	if !desktop {
		most = 5000 // every landmark: only the parts' names are kept (vmcPageOnlyParts)
	}
	arg, _ := json.Marshal(map[string]any{"most": most, "sections": secs})
	if measured {
		if err := t.evalJSON(ctx, "__vmc.landmarks("+string(arg)+")", &out.marks); err != nil {
			out.notes = append(out.notes, fmt.Sprintf("In the %s the page's landmarks couldn't be measured (%v).", t.win.words(), err))
			out.marks = vmcPageMarks{}
		}
	}
	marks := out.marks
	if m.Inner != "" && (len(full) > 0 || len(secs) > 0) {
		out.notes = append(out.notes, fmt.Sprintf("In the %s the window doesn't scroll (`%s` in it does), so the full and section views show only what's in the window.",
			t.win.words(), m.Inner))
	}
	k := 0
	for _, v := range vs {
		var img *image.NRGBA
		var vf VMCViewFacts
		switch v.Kind {
		case "viewport":
			img = top
			vf = vmcPageBoxes(marks.Parts, image.Rect(0, 0, top.Rect.Dx(), top.Rect.Dy()), marks.Metrics)
		case "full":
			h := min(covered, vmcPageFullHeight(v))
			img = vmcPageCrop(page, image.Rect(0, 0, page.Rect.Dx(), h))
			vf = vmcPageBoxes(marks.Parts, image.Rect(0, 0, img.Rect.Dx(), h), vmcPageMetrics{Scale: 1})
			switch {
			case m.Height > vmcPageFullHeight(v) && covered >= vmcPageFullHeight(v):
				out.notes = append(out.notes, fmt.Sprintf("The page is %s px tall at %s px wide: the %s view takes its top %s px.",
					fmtNum(m.Height), fmtNum(m.VW), v.Name, fmtNum(vmcPageFullHeight(v))))
			case covered < min(m.Height, vmcPageFullHeight(v)) && m.Inner == "":
				out.notes = append(out.notes, fmt.Sprintf("The page is %s px tall, but it scrolled only %s px down, so the %s view stops there.",
					fmtNum(m.Height), fmtNum(covered), v.Name))
			}
		case "section":
			var s vmcPageSection
			if k < len(marks.Sections) {
				s = marks.Sections[k]
			} else if !measured {
				s.Bad = "the page couldn't be measured"
			}
			k++
			var note string
			img, vf, note = vmcPageSectionView(v, s, page, covered, marks.Parts)
			if note != "" {
				out.notes = append(out.notes, note)
			}
		default: // only a vmc.json changed by hand has one: Setup refuses them
			out.notes = append(out.notes, fmt.Sprintf("%s is a %s view, which a page doesn't have, so it has no picture.", v.Name, v.Kind))
			continue
		}
		if err := vmcWritePNG(filepath.Join(views, v.Name+".clay.png"), img); err != nil {
			return out, err
		}
		out.views[v.Name] = vf
	}
	return out, nil
}

// vmcPageFullHeight is how much of the page a full view takes.
func vmcPageFullHeight(v VMCView) int {
	if v.Height > 0 {
		return v.Height
	}
	return vmcPageFullMost
}

// vmcPageScroll scrolls the page down to end a window at a time, as check_page's full_page does (its
// windows overlapping by pageFullOverlap pixels, a later one drawn from pageFullCut down), each window
// taken once the page has had a second of its time where it was scrolled to and been held still again.
// A header fixed to the top of the window shows in the first window only (vmc_page.js hideFixed). With keep it puts the windows together
// into one picture of the page, from its top down to covered (top is the first window, taken already);
// without it, it only scrolls (so what fades in as it's scrolled to has). It ends back at the top, and
// says whether it scrolled at all.
func vmcPageScroll(ctx context.Context, t *vmcPageTab, m vmcPageMetrics, top *image.NRGBA, end int, keep bool) (page *image.NRGBA, covered int, scrolled bool) {
	vw, vh := top.Rect.Dx(), top.Rect.Dy()
	covered = min(vh, max(end, 1))
	page = top
	if keep && end > vh {
		page = image.NewNRGBA(image.Rect(0, 0, vw, end))
		draw.Draw(page, top.Rect, top, image.Point{}, draw.Src)
	}
	if m.Inner != "" || end <= vh || m.Scale != 1 {
		return vmcPageCrop(page, image.Rect(0, 0, vw, covered)), covered, false
	}
	var hid int
	if t.evalJSON(ctx, "__vmc.hideFixed(true)", &hid) != nil {
		return vmcPageCrop(page, image.Rect(0, 0, vw, covered)), covered, false
	}
	scrolled = true
	at := 0
	for covered < end && ctx.Err() == nil {
		got, err := t.scrollTo(ctx, at+vh-pageFullOverlap)
		if err != nil || got <= at {
			break // it scrolls no farther (its height changed, or something holds it)
		}
		at = got
		if !t.drive(ctx, vmcPageScrollFrames) {
			t.notes = append(t.notes, fmt.Sprintf("In the %s the page hadn't settled %s px down after %s, so it was taken there as it was.",
				t.win.words(), fmtNum(at), durWords(vmcPageSettleMost)))
		}
		t.freeze(ctx, false)
		// What came into view may ask to be shown (a section that fades in as it's scrolled to, through an
		// IntersectionObserver): the page hears so in a task its held clock hadn't let run yet, which left it
		// see-through in this window. A few more of its frames, and it's held still again.
		if t.drive(ctx, vmcPageSeenFrames) {
			t.freeze(ctx, false)
		}
		if keep {
			win, err := t.shot(ctx)
			if err != nil || win.Rect.Dx() != vw || win.Rect.Dy() != vh {
				break // not a window as measured (or none)
			}
			draw.Draw(page, image.Rect(0, at+pageFullCut, vw, min(at+vh, page.Rect.Dy())), win, image.Pt(0, pageFullCut), draw.Src)
		}
		covered = min(at+vh, end)
	}
	_ = t.evalJSON(ctx, "__vmc.hideFixed(false)", &hid)
	_, _ = t.scrollTo(ctx, 0)
	return vmcPageCrop(page, image.Rect(0, 0, vw, covered)), covered, scrolled
}

// vmcPageCrop is r of img, as a picture of its own from (0, 0) (img itself when r is all of it).
func vmcPageCrop(img *image.NRGBA, r image.Rectangle) *image.NRGBA {
	r = r.Intersect(img.Rect)
	if r == img.Rect && r.Min == (image.Point{}) {
		return img
	}
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Rect, img, r.Min, draw.Src)
	return out
}

// vmcPageSectionView is a section view's picture, cut from the whole page by the section's box, its
// boxes, and a note when it couldn't be (its picture is then blank).
func vmcPageSectionView(v VMCView, s vmcPageSection, page *image.NRGBA, covered int, marks []vmcPageMark) (*image.NRGBA, VMCViewFacts, string) {
	blank := func(why string) (*image.NRGBA, VMCViewFacts, string) {
		img := image.NewNRGBA(image.Rect(0, 0, page.Rect.Dx(), 120))
		draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{230, 230, 230, 255}), image.Point{}, draw.Src)
		return img, VMCViewFacts{}, fmt.Sprintf("%s (`%s`) %s, so its picture is blank.", v.Name, v.From, why)
	}
	switch {
	case s.Bad != "":
		return blank("couldn't be found (" + strings.TrimSuffix(s.Bad, ".") + ")")
	case s.Count == 0:
		return blank("matches nothing on the page now")
	case !s.Shown:
		return blank("matches something that isn't showing now")
	}
	x0, y0 := max(0, s.Box[0]), max(0, s.Box[1])
	x1, y1 := min(page.Rect.Dx(), s.Box[0]+s.Box[2]), s.Box[1]+s.Box[3]
	note := ""
	if s.Box[3] > vmcPageSectionMost {
		y1 = s.Box[1] + vmcPageSectionMost
		note = fmt.Sprintf("%s (`%s`) is %s px tall: its view takes its top %s px.", v.Name, v.From, fmtNum(s.Box[3]), fmtNum(vmcPageSectionMost))
	}
	if y1 > covered {
		if y0 >= covered {
			return blank(fmt.Sprintf("starts %s px down, past the %s px the page was taken to", fmtNum(s.Box[1]), fmtNum(covered)))
		}
		y1 = covered
		note = fmt.Sprintf("%s (`%s`) goes on past the %s px the page was taken to: its view stops there.", v.Name, v.From, fmtNum(covered))
	}
	if x1 <= x0 || y1 <= y0 {
		return blank("has no size now")
	}
	crop := image.Rect(x0, y0, x1, y1)
	vf := vmcPageBoxes(marks, crop, vmcPageMetrics{Scale: 1})
	// Out: of the section's own landmarks, those its picture doesn't show.
	inside := map[string]bool{}
	for _, n := range s.Inside {
		inside[n] = true
	}
	var out []string
	for _, n := range vf.Out {
		if inside[n] {
			out = append(out, n)
		}
	}
	vf.Out = out
	return vmcPageCrop(page, crop), vf, note
}

// vmcPageBoxes is a view's boxes: each landmark that shows in the view (rect: the view's part of the
// page, in the page's pixels) with its whole box in the view's pixels (it may reach past the view's
// edges), and in Out each one laid out outside it. m says how the page's pixels sit in the view: a
// phone's page laid out wider than its screen is shown smaller (Scale), from where the window is on the
// page (Left, Top); a full or section view is the page's pixels as they are.
func vmcPageBoxes(marks []vmcPageMark, rect image.Rectangle, m vmcPageMetrics) VMCViewFacts {
	scale := m.Scale
	if scale <= 0 {
		scale = 1
	}
	at := func(v int, from float64) int { return vmcRound((float64(v) - from) * scale) }
	vf := VMCViewFacts{Boxes: map[string][4]int{}}
	view := image.Rect(0, 0, rect.Dx(), rect.Dy())
	for _, p := range marks {
		left, top := float64(rect.Min.X)+m.Left, float64(rect.Min.Y)+m.Top
		x0, y0 := at(p.Box[0], left), at(p.Box[1], top)
		x1, y1 := at(p.Box[0]+p.Box[2], left), at(p.Box[1]+p.Box[3], top)
		switch in := image.Rect(x0, y0, x1, y1).Overlaps(view); {
		case in && p.Shown:
			vf.Boxes[p.Name] = [4]int{x0, y0, x1 - x0, y1 - y0}
		case !in && p.Present:
			vf.Out = append(vf.Out, p.Name)
		}
	}
	if len(vf.Boxes) == 0 {
		vf.Boxes = nil
	}
	return vf
}

func vmcRound(f float64) int {
	if f < 0 {
		return -int(-f + 0.5)
	}
	return int(f + 0.5)
}

// vmcPageSaid is what the page said as it was taken, for the facts' notes: the dialogs it opened, the
// script errors it threw, the files it couldn't load and the sites it was kept from, a few of each.
func vmcPageSaid(logs []*pageLog, dialogs []string) []string {
	var thrown, failed, kept []string
	add := func(list *[]string, s string) {
		for _, x := range *list {
			if x == s {
				return
			}
		}
		*list = append(*list, s)
	}
	for _, l := range logs {
		l.mu.Lock()
		for _, s := range l.exceptions {
			add(&thrown, s)
		}
		for _, s := range l.errors {
			add(&thrown, s)
		}
		for _, s := range l.failed {
			add(&failed, strings.ReplaceAll(s, "not in the chat's folder", "not in the page's folder"))
		}
		for _, h := range l.keptHosts() {
			add(&kept, h)
		}
		l.mu.Unlock()
	}
	var out []string
	few := func(list []string) string {
		if len(list) > 3 {
			return strings.Join(list[:3], "; ") + fmt.Sprintf("; and %d more", len(list)-3)
		}
		return strings.Join(list, "; ")
	}
	if len(dialogs) > 0 {
		out = append(out, "The page opened a dialog, answered OK: "+quoteList(dialogs)+".")
	}
	if len(thrown) > 0 {
		out = append(out, "The page's scripts reported errors as it was taken: "+few(thrown)+".")
	}
	if len(failed) > 0 {
		out = append(out, "The page couldn't load: "+few(failed)+".")
	}
	if len(kept) > 0 {
		out = append(out, "The page was kept from loading from "+andList(kept)+": a page is pictured with its own folder and the code libraries only.")
	}
	return out
}
