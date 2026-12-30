package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The tabs over a page's preview (Dec 27 2026): Effects, the looks of /fx with their sliders, without a model ("is it possible
// to have like an 'effects' tab at the top where a drop down menu can be used to tweak it?"), and C3D assets, every 3D model in
// the scene with a slider for its size and a way into Chimera3D ("so i could for example make the church larger or the graves
// smaller"). What's changed shows at once, and is kept in the page itself, as Edit keeps a change (web/page-tabs.js).
//
// The page a model wrote runs in a sandbox and can't be reached from the chat. So a page shown in a chat gets a script of
// Chimera's first (page_tools.js), which does it there and hears of it by messages. Only a frame in a chat asks for that
// (?in=chat): a page opened in a window of its own, the plays of pages and the checks get it as it was written.
//
// What's kept are two small blocks of the page: the sizes, right after its import map (c3d-sizes.js, beside the page, does
// them), and the look, right before </body> (the skill fx's files do it). As it is again, they're gone.

//go:embed page_tools.js
var pageToolsJS string

//go:embed c3d-sizes.js
var c3dSizesJS []byte

const c3dSizesFile = "c3d-sizes.js"

// inChat: a chat's own frame asks for this page.
func inChat(r *http.Request) bool { return r.URL.Query().Get("in") == "chat" }

// shownPage is a page as this request gets it: with somewhere to keep things when it's opened (page_storage.go), with the
// script for thumbs on a phone (phone_preview.go), with the one for the tabs in a chat, and else as it was written.
func shownPage(r *http.Request, page string) string {
	if opensPage(r) {
		page = withStorage(page)
	}
	if inChat(r) {
		page = withPageTools(page)
	}
	if onPhonePreview(r) {
		page = withPhoneScript(page) // thumb controls for a game played with keys
	}
	return page
}

var (
	pageModuleRe = regexp.MustCompile(`(?i)<script\b[^>]*\btype\s*=\s*["']?module\b[^>]*>`)
	pageLoaderRe = regexp.MustCompile(`["']([^"'\s]*/GLTFLoader(?:\.min)?\.js)["']`)
	pageThreeRe  = regexp.MustCompile(`\bfrom\s*["'](three(?:/webgpu)?|https?://[^"'\s]*/three(?:@[\w.^~-]+)?(?:/build/three(?:\.\w+)*\.js)?)["']`)
	pageModelsRe = regexp.MustCompile(`(?i)\.gl(?:b|tf)\b|air-kit\.js|GLTFLoader`)
)

// withPageTools is a page with that script first, and with its own model loader handed to it before the page's scripts run.
func withPageTools(page string) string {
	if at, three, loader := pageModels(page); at >= 0 {
		page = page[:at] + `<script type="module">import * as THREE from "` + three + `"; import { GLTFLoader } from "` + loader + `"; import * as c3d from "./` + c3dSizesFile +
			`"; window.__chimeraTools?.models(c3d, THREE, GLTFLoader);</script>` + page[at:]
	}
	return firstInHead(page, "<script>"+pageToolsJS+"</script>")
}

// pageModels is where a page's 3D models can be caught as they load (-1: it loads none), and by which names it knows three.js
// and the loader. The very ones the page uses have to be imported, before the page's own modules and after its import map:
// WebKit takes no map once a module has begun.
func pageModels(page string) (at int, three, loader string) {
	if !pageModelsRe.MatchString(page) {
		return -1, "", ""
	}
	three, loader = "three", "three/addons/loaders/GLTFLoader.js"
	if m := pageLoaderRe.FindStringSubmatch(page); m != nil {
		loader = m[1]
	}
	if m := pageThreeRe.FindStringSubmatch(page); m != nil {
		three = m[1]
	}
	maps := importMapRe.FindAllStringIndex(page, -1)
	switch first := pageModuleRe.FindStringIndex(page); {
	case len(maps) > 0:
		return maps[len(maps)-1][1], three, loader
	case first != nil && strings.Contains(loader, "://"):
		return first[0], three, loader
	}
	return -1, "", "" // no module could find it by that name
}

var pageCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)

// firstInHead puts a script first in a page: right after <head>, else after <html>, else after the doctype, else at the very
// start, and always before its own first script: that may hold another page in its words, with a <head>. What a comment says of
// such tags doesn't count. The page is otherwise as written, and one in UTF-16 (a report of PowerShell's) gets no script: in
// other letters than its own that would spoil it.
func firstInHead(page, script string) string {
	if strings.HasPrefix(page, "\xff\xfe") || strings.HasPrefix(page, "\xfe\xff") {
		return page
	}
	mark := ""
	if strings.HasPrefix(page, "\ufeff") { // UTF-8's own stays the first of all
		mark, page = page[:3], page[3:]
	}
	top := pageCommentRe.ReplaceAllStringFunc(page, func(s string) string { return strings.Repeat(" ", len(s)) })
	if loc := scriptOpenRe.FindStringIndex(top); loc != nil {
		top = top[:loc[0]]
	}
	for _, re := range []*regexp.Regexp{headOpenRe, htmlOpenRe, doctypeRe} {
		if loc := re.FindStringIndex(top); loc != nil {
			return mark + page[:loc[1]] + script + page[loc[1]:]
		}
	}
	return mark + script + page
}

// ---------- kept in the page ----------

var (
	keptSizesRe    = regexp.MustCompile(`(?s)\n?<script type="module" id="c3d-sizes">.*?</script>`)
	keptLookRe     = regexp.MustCompile(`(?s)<script id="page-look">.*?</script>\n?`)
	keptLookNameRe = regexp.MustCompile(`<script id="page-look">fx\(\{ look: ("(?:[^"\\]|\\.)*")`)
	fxFilesRe      = regexp.MustCompile(`(?i)<script\b[^>]*\bsrc\s*=\s*["'](?:\./)?(?:looks|fx)\.js["'][^>]*>\s*</script\s*>\n?`)
	fxCallRe       = regexp.MustCompile(`\bfx\s*\(`)
	fxNameRe       = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]{0,30}$`)
)

// pageWithSizes is a page whose 3D models have those sizes: 1, or not named, is as it was made.
func pageWithSizes(page string, sizes map[string]float64) (string, error) {
	page = keptSizesRe.ReplaceAllString(page, "")
	var said []string
	for name, k := range sizes {
		if math.IsNaN(k) || k < 0.01 || k > 100 || len(name) > 200 {
			return "", errors.New("that's no size Chimera can keep")
		}
		if k = math.Round(k*1000) / 1000; k != 1 {
			said = append(said, jsText(name)+": "+strconv.FormatFloat(k, 'f', -1, 64))
		}
	}
	if len(said) == 0 {
		return page, nil
	}
	sort.Strings(said)
	at, three, loader := pageModels(page)
	if at < 0 {
		return "", errors.New("this page loads its 3D models in a way of its own, so their sizes can only be shown here, not kept")
	}
	return page[:at] + `
<script type="module" id="c3d-sizes">
// The sizes of the 3D models, set by hand in Chimera (C3D assets, over the preview). 1 is as the page has it, 1.25 a quarter larger.
import * as THREE from "` + three + `"; import { GLTFLoader } from "` + loader + `"; import { sizes } from "./` + c3dSizesFile + `";
sizes(THREE, GLTFLoader, { ` + strings.Join(said, ", ") + ` });
</script>` + page[at:], nil
}

// pageWithLook is a page whose picture has that look (skills/fx): its name under "look", and the numbers and colours that were
// set by hand. nil takes it away. What the page does with fx() by itself stays, and goes first.
func pageWithLook(page string, look map[string]any) (string, error) {
	page = keptLookRe.ReplaceAllString(page, "")
	bare := fxFilesRe.ReplaceAllString(page, "")
	own := fxCallRe.MatchString(bare)
	name, _ := look["look"].(string)
	if name == "" || strings.EqualFold(name, "none") {
		if name = "none"; len(look) <= 1 {
			if !own { // nothing on it uses them any more
				return bare, nil
			}
			look = map[string]any{}
		}
	}
	said := []string{"look: " + jsText(name)}
	keys := make([]string, 0, len(look))
	for k := range look {
		if k != "look" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !fxNameRe.MatchString(k) {
			return "", fmt.Errorf("there's no setting %q", shortLine(k, 40))
		}
		switch v := look[k].(type) {
		case float64:
			if math.IsNaN(v) || math.Abs(v) > 1000 {
				return "", fmt.Errorf("%s can't be that", k)
			}
			said = append(said, k+": "+strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64))
		case string:
			if len(v) > 400 {
				return "", fmt.Errorf("%s can't be that long", k)
			}
			said = append(said, k+": "+jsText(v))
		default:
			return "", fmt.Errorf("%s can't be that", k)
		}
	}
	files := ""
	for _, f := range []string{"looks.js", "fx.js"} {
		if !strings.Contains(strings.Join(fxFilesRe.FindAllString(page, -1), ""), f) {
			files += `<script src="` + f + "\"></script>\n"
		}
	}
	if !own {
		said = append(said, "panel: false") // over the preview there's the tab
	}
	block := files + `<script id="page-look">fx({ ` + strings.Join(said, ", ") + " }); // the look set by hand in Chimera (Effects, over the preview)</script>\n"
	low := strings.ToLower(page)
	for _, end := range []string{"</body>", "</html>"} {
		if at := strings.LastIndex(low, end); at >= 0 {
			return page[:at] + block + page[at:], nil
		}
	}
	return strings.TrimRight(page, "\n") + "\n" + block, nil
}

// jsText is a text as a script in a page says it: nothing in it can end the script.
func jsText(s string) string { b, _ := json.Marshal(s); return string(b) }

// ---------- the files beside it ----------

// besideFile is a file that belongs beside a page and isn't there: one of a skill's (a chat without a folder has none of them,
// and one whose page got a look by hand may not have them yet), or c3d-sizes.js.
func (a *App) besideFile(rel string) ([]byte, bool) {
	name := path.Base(rel)
	if name == c3dSizesFile {
		return c3dSizesJS, true
	}
	if a.skills == nil || !besideNameRe.MatchString(name) {
		return nil, false
	}
	for _, sk := range a.skills.List() {
		if slices.Contains(sk.Beside, name) {
			if b, err := os.ReadFile(filepath.Join(sk.Dir, "assets", name)); err == nil {
				return b, true
			}
		}
	}
	return nil, false
}

// putPageFiles puts what a page kept that way needs beside it: a page opened from the folder, or taken along with it, works too.
func (a *App) putPageFiles(folder, page string) error {
	if keptLookRe.MatchString(page) {
		if sk, ok := a.skills.Get("fx"); ok {
			if _, err := putBeside(sk, folder); err != nil {
				return err
			}
			m := keptLookNameRe.FindStringSubmatch(page)
			if b, err := readReal(filepath.Join(folder, "looks.js")); m != nil && m[1] != `"none"` && err == nil && !asItWasPut(b) && !bytes.Contains(b, []byte(m[1])) {
				return fmt.Errorf("the looks.js in this chat's folder is one you changed, and it has no look %s", m[1])
			}
		}
	}
	if !keptSizesRe.MatchString(page) {
		return nil
	}
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return errors.New("the chat's folder can't be opened")
	}
	dst, err := saveTarget(root, c3dSizesFile, false)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		old, err := readReal(dst)
		if err != nil || bytes.Equal(old, c3dSizesJS) {
			return err
		}
		if !sameFirstLine(old, c3dSizesJS) {
			return fmt.Errorf("the chat's folder has a %s of its own, which Chimera leaves as it is", c3dSizesFile)
		}
	}
	return writeReal(dst, c3dSizesJS, 0o644)
}

// ---------- asked by the tabs ----------

type pageChange struct {
	HTML  string             `json:"html"`  // the page, as a reply has it
	Path  string             `json:"path"`  // or: its path in the chat's folder, where it's changed
	Look  map[string]any     `json:"look"`  // the look it's to have: {} takes it away, null leaves it as it is
	Sizes map[string]float64 `json:"sizes"` // and the sizes of its 3D models, in the same way
}

func (c pageChange) of(page string) (out string, err error) {
	out = page
	if c.Sizes != nil {
		out, err = pageWithSizes(out, c.Sizes)
	}
	if c.Look != nil && err == nil {
		out, err = pageWithLook(out, c.Look)
	}
	return out, err
}

func (a *App) pageToolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/effects", func(w http.ResponseWriter, r *http.Request) { // for a page that hasn't got them
		var code []string
		for _, name := range []string{"looks.js", "fx.js"} { // the person's own looks among them
			b, ok := a.besideFile(name)
			if !ok {
				writeErr(w, 404, "The skill fx has the effects, and it isn't here. Library, Skills, can bring it back.")
				return
			}
			code = append(code, string(b))
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"code": code})
	})
	mux.HandleFunc("POST /api/sessions/{id}/page-change", func(w http.ResponseWriter, r *http.Request) {
		var req pageChange
		if err := readJSON(r, &req, previewMax+(1<<16)); err != nil || (req.HTML == "") == (req.Path == "") {
			writeErr(w, 400, "bad request")
			return
		}
		sess, err := a.sessions.Get(r.PathValue("id"))
		if err != nil {
			writeErr(w, 404, "no such chat")
			return
		}
		folder, page, full := sess.Folder, req.HTML, ""
		if req.Path != "" {
			if page, full, err = readFolderPage(sess.Folder, req.Path); err != nil {
				writeErr(w, 409, err.Error())
				return
			}
			folder = filepath.Dir(full)
		}
		out, err := req.of(page)
		if err == nil && folder != "" {
			err = a.putPageFiles(folder, out)
		}
		if err == nil && full != "" && out != page {
			err = writeReal(full, []byte(out), 0o644)
		}
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"html": out, "changed": out != page})
	})
}

// readFolderPage is a page of a chat's folder and where it is.
func readFolderPage(folder, rel string) (page, full string, err error) {
	if folder == "" {
		return "", "", errors.New("This chat has no folder now, so its pages can't be changed.")
	}
	if rel, err = cleanToolPath(folder, rel); err == nil && isPageFile(rel) {
		full, err = insideFolder(folder, rel)
	}
	if err != nil || full == "" {
		return "", "", errors.New("That page isn't in this chat's folder.")
	}
	f, err := openReal(full)
	if err != nil {
		return "", "", errors.New("That page can't be read.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, previewMax+1))
	if err != nil || len(b) > previewMax {
		return "", "", errors.New("That page can't be read.")
	}
	return string(b), full, nil
}
