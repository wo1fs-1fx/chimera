package main

// Tools for an engine's model (engines.go): reading the chat's folder, and having a
// vision model on this computer look at a picture in it. Engines read only text and
// get only the chat, so without tools DeepSeek was told about a message's files once,
// in the note after it, and guessed the rest (the user's yes, Nov 12). The tools read
// only inside the chat's folder (insideFolder: no "..", no hidden files, no links out
// of it), change nothing, run nothing and never go online.
//
// The model asks for them the OpenAI way (the request's "tools", the reply's
// "tool_calls"); InferSSD turns DeepSeek V4.1's own DSML calls into those and back. A
// reply then goes in rounds: thinking, perhaps a few words, the calls; Chimera runs
// them and asks again with what they gave back, until the model answers.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ToolRound is a step of an engine's reply that ended in tool calls: what the model
// thought and wrote before them, and each call with what it gave back.
type ToolRound struct {
	Thinking  string     `json:"thinking,omitempty"`
	Text      string     `json:"text,omitempty"`
	ThinkSecs float64    `json:"think_s,omitempty"`
	Calls     []ToolCall `json:"calls"`
}

// ToolCall is one call: as the model asked for it, and what it got back.
type ToolCall struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result string          `json:"result"`
	Error  bool            `json:"error,omitempty"`
	Shown  string          `json:"shown"` // a line for the page: "Read `src/main.js`, lines 1 to 400 of 812"
	Secs   float64         `json:"secs,omitempty"`
}

// engineToolDefs is the request's "tools". It's the same on every request: the
// model's template puts it in the system prompt, so a change would make the server
// read the whole chat again.
var engineToolDefs = json.RawMessage(`[
{"type":"function","function":{"name":"list_files","description":"List what is in this chat's folder, or in a folder inside it: each file with what it is and its size (a picture with its size in pixels), and each folder with how many files it holds. Hidden files are left out.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"A folder inside the chat's folder, like \"src\" or \"assets/images\". Leave it out for the chat's folder itself."},"recursive":{"type":"boolean","description":"Also list what is in the folders inside it (up to 400 lines)."}},"required":[]}}},
{"type":"function","function":{"name":"read_file","description":"Read a text file in this chat's folder: code, pages, Markdown, CSV, JSON, SVG, .obj, .mtl and the like, or a Word file's words. It gives up to 400 lines at a time; ask for more with start_line.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The file's path in the chat's folder, like \"src/main.js\"."},"start_line":{"type":"integer","description":"The first line to give (1 is the file's first line). Default 1."},"max_lines":{"type":"integer","description":"How many lines to give, up to 2000. Default 400."}},"required":["path"]}}},
{"type":"function","function":{"name":"search_files","description":"Find the lines that contain some text in the text files of this chat's folder. Each match comes as path:line number: the line. Up to 200 matches.","parameters":{"type":"object","properties":{"text":{"type":"string","description":"What to look for. Capitals don't matter."},"path":{"type":"string","description":"A folder or a file in the chat's folder to search. Leave it out to search all of it."},"regex":{"type":"boolean","description":"Read text as a regular expression (RE2, as Go reads them)."}},"required":["text"]}}},
{"type":"function","function":{"name":"look_at","description":"Have a vision model on this computer look at a picture in this chat's folder (PNG, JPEG, WebP, GIF, HEIC, TIFF and the like) and answer a question about it. You can't see pictures yourself: ask for what you need to know, such as what it shows, its colours, where things are in it or the words in it.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The picture's path in the chat's folder."},"question":{"type":"string","description":"What to find out about the picture."}},"required":["path","question"]}}}
]`)

// toolDefTokens is about what the tools add to every request, counted as Chimera
// counts: their definitions, and the instructions the template puts around them.
var toolDefTokens = estimateTokens(string(engineToolDefs)) + 300

const (
	toolCallsMax     = 60     // in one reply
	toolResultMax    = 48_000 // characters one call gives back (about 16,000 tokens)
	readLinesDefault = 400
	readLinesMax     = 2000
	readLineMax      = 2000 // characters of one line given back
	listMax          = 400  // lines of a listing
	listWalkMax      = 20_000
	searchMax        = 200 // matches
	searchBytesMax   = 64 << 20
	searchTime       = 15 * time.Second
	lookTime         = 2 * time.Minute
)

// toolSet runs one reply's tool calls.
type toolSet struct {
	app    *App
	engine string // its name, for what the look says
	folder string // the chat's folder ("" when it has none)
	calls  int
	looker string // a vision model this reply loaded into Ollama, to let go of after
}

// toolArgs is what any of the tools takes. The model may write a number or a yes as
// a string, so those are read either way.
type toolArgs struct {
	Path      string   `json:"path"`
	Recursive flexBool `json:"recursive"`
	StartLine flexInt  `json:"start_line"`
	MaxLines  flexInt  `json:"max_lines"`
	Text      string   `json:"text"`
	Regex     flexBool `json:"regex"`
	Question  string   `json:"question"`
}

type flexInt int

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("%s isn't a number", string(b))
	}
	*n = flexInt(f)
	return nil
}

type flexBool bool

func (v *flexBool) UnmarshalJSON(b []byte) error {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(string(b)), `"`)) {
	case "true", "yes", "1":
		*v = true
	case "false", "no", "0", "", "null":
		*v = false
	default:
		return fmt.Errorf("%s isn't true or false", string(b))
	}
	return nil
}

// run runs one call. It gives what goes back to the model, a line for the page, and
// whether the call failed.
func (ts *toolSet) run(ctx context.Context, name string, args json.RawMessage) (string, string, bool) {
	ts.calls++
	if ts.calls > toolCallsMax {
		return fmt.Sprintf("Not run: this reply has made %d tool calls, the most one reply can. Answer with what you have.", toolCallsMax),
			"Not run: the most tool calls one reply can make", true
	}
	var a toolArgs
	if s := strings.TrimSpace(string(args)); s != "" && s != "null" && s != "{}" {
		if err := json.Unmarshal(args, &a); err != nil {
			return "Not run: its arguments couldn't be read (" + err.Error() + "). Give them as a JSON object.", "Couldn't read what it asked " + name + " for", true
		}
	}
	switch name {
	case "list_files":
		return ts.list(a)
	case "read_file":
		return ts.read(a)
	case "search_files":
		return ts.search(ctx, a)
	case "look_at":
		return ts.look(ctx, a)
	}
	return fmt.Sprintf("There's no tool called %q here. The tools are list_files, read_file, search_files and look_at.", name), "Asked for a tool there isn't: " + name, true
}

// toolStatus is what the reply's status line says while a call runs.
func toolStatus(name string, args json.RawMessage, vision string) string {
	var a toolArgs
	_ = json.Unmarshal(args, &a)
	p := strings.TrimSpace(a.Path)
	switch name {
	case "list_files":
		if p == "" || p == "." {
			return "Listing the chat's folder…"
		}
		return "Listing " + p + "…"
	case "read_file":
		return "Reading " + p + "…"
	case "search_files":
		return fmt.Sprintf("Searching the folder for %q…", shortLine(a.Text, 60))
	case "look_at":
		if vision != "" {
			return "Looking at " + p + " with " + vision + "…"
		}
		return "Looking at " + p + "…"
	}
	return "Running " + name + "…"
}

var errOutside = errors.New("outside")

// cleanToolPath is a path the model gave, as one inside the chat's folder: slashes
// either way, "./" in front, or the folder's own full path in front (the files' note
// gives it) are all taken; "" and "." are the folder itself.
func cleanToolPath(folder, p string) (string, error) {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), "`\"'"))
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.ToSlash(home) + p[1:]
		}
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(filepath.FromSlash(p)) {
		rel := ""
		found := false
		roots := []string{filepath.ToSlash(filepath.Clean(folder))}
		if real, err := filepath.EvalSymlinks(folder); err == nil {
			roots = append(roots, filepath.ToSlash(real))
		}
		for _, root := range roots {
			switch {
			case p == root || p == root+"/":
				rel, found = "", true
			case strings.HasPrefix(p, root+"/"):
				rel, found = p[len(root)+1:], true
			}
			if found {
				break
			}
		}
		if !found {
			return "", errOutside
		}
		p = rel
	}
	var parts []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "/"), nil
}

// where finds a path the model gave in the chat's folder. Its errors are what the
// model is told.
func (ts *toolSet) where(p string) (full, rel string, err error) {
	if ts.folder == "" {
		return "", "", errors.New("This chat has no folder yet, so there's nothing to read: the person can attach files, or pick a folder for the chat in its menu.")
	}
	rel, err = cleanToolPath(ts.folder, p)
	if err != nil {
		return "", "", fmt.Errorf("`%s` is outside this chat's folder (%s): the tools read only inside it.", strings.TrimSpace(p), ts.folder)
	}
	full, err = insideFolder(ts.folder, rel)
	if err == nil {
		return full, rel, nil
	}
	switch {
	case rel == "" && errors.Is(err, fs.ErrNotExist):
		return "", rel, fmt.Errorf("This chat's folder (%s) isn't there any more.", ts.folder)
	case errors.Is(err, fs.ErrNotExist):
		msg := fmt.Sprintf("There's no `%s` in this chat's folder.", rel)
		if near := nearNames(ts.folder, rel); len(near) > 0 {
			msg += " Close to it: `" + strings.Join(near, "`, `") + "`."
		}
		return "", rel, errors.New(msg)
	case err.Error() == "refused":
		return "", rel, fmt.Errorf("`%s` is hidden or leads out of this chat's folder: the tools read only what's inside it and not hidden.", rel)
	}
	return "", rel, fmt.Errorf("`%s` can't be opened: %v", rel, err)
}

// nearNames are up to five names in the folder a missing path was meant to be in
// (or the nearest folder of it there is) that look like the one asked for.
func nearNames(folder, rel string) []string {
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	for dir != "" {
		if full, err := insideFolder(folder, dir); err == nil {
			if st, err := os.Stat(full); err == nil && st.IsDir() {
				break
			}
		}
		dir = path.Dir(dir)
		if dir == "." {
			dir = ""
		}
	}
	full, err := insideFolder(folder, dir)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil
	}
	stem := strings.ToLower(strings.TrimSuffix(base, path.Ext(base)))
	var out []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") {
			continue
		}
		l := strings.ToLower(n)
		ls := strings.TrimSuffix(l, path.Ext(l))
		if stem != "" && ls != "" && (strings.Contains(l, stem) || strings.Contains(stem, ls) || len(stem) >= 4 && editDistance(stem, ls) <= 2) {
			if dir != "" {
				n = dir + "/" + n
			}
			if e.IsDir() {
				n += "/"
			}
			out = append(out, n)
		}
		if len(out) == 5 {
			break
		}
	}
	return out
}

// editDistance is how many letters must change to turn a into b (Levenshtein).
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// shownPath is a path as the page names it.
func shownPath(rel string, dir bool) string {
	switch {
	case rel == "":
		return "the chat's folder"
	case dir:
		return "`" + rel + "/`"
	}
	return "`" + rel + "`"
}

// ---------- list_files ----------

func (ts *toolSet) list(a toolArgs) (string, string, bool) {
	full, rel, err := ts.where(a.Path)
	if err != nil {
		return err.Error(), "Couldn't list " + shownPath(rel, true), true
	}
	st, err := os.Stat(full)
	if err != nil {
		return fmt.Sprintf("%s can't be opened: %v", shownPath(rel, true), err), "Couldn't list " + shownPath(rel, true), true
	}
	if !st.IsDir() {
		return fmt.Sprintf("`%s` is a file, not a folder: read it with read_file (or, for a picture, look at it with look_at).", rel),
			"Couldn't list `" + rel + "`: it's a file", true
	}
	join := func(name string) string {
		if rel == "" {
			return name
		}
		return rel + "/" + name
	}
	type folderInfo struct {
		rel   string
		files int
		bytes int64
		more  bool
	}
	var (
		files   []AttachedFile
		folders []folderInfo
		total   int64
		cut     bool
	)
	// countIn counts the files a folder holds, all the way down (hidden ones left out).
	countIn := func(dirFull string) (int, int64, bool) {
		n, size, more := 0, int64(0), false
		_ = filepath.WalkDir(dirFull, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if p != dirFull && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				n++
				if info, err := d.Info(); err == nil {
					size += info.Size()
				}
			}
			if n >= listWalkMax {
				more = true
				return filepath.SkipAll
			}
			return nil
		})
		return n, size, more
	}
	if a.Recursive {
		_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == full {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			r, _ := filepath.Rel(full, p)
			r = join(filepath.ToSlash(r))
			switch {
			case d.IsDir():
				folders = append(folders, folderInfo{rel: r})
			case d.Type().IsRegular():
				info, err := d.Info()
				if err != nil {
					return nil
				}
				files = append(files, AttachedFile{Path: r, Bytes: info.Size()})
				total += info.Size()
			}
			if len(files) >= listWalkMax {
				cut = true
				return filepath.SkipAll
			}
			return nil
		})
	} else {
		entries, _ := os.ReadDir(full)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			r := join(e.Name())
			target, err := insideFolder(ts.folder, r) // a link is listed only if it stays inside
			if err != nil {
				continue
			}
			info, err := os.Stat(target)
			if err != nil {
				continue
			}
			if info.IsDir() {
				n, size, more := countIn(target)
				folders = append(folders, folderInfo{rel: r, files: n, bytes: size, more: more})
				total += size
				continue
			}
			if info.Mode().IsRegular() {
				files = append(files, AttachedFile{Path: r, Bytes: info.Size()})
				total += info.Size()
			}
		}
	}
	sort.Slice(folders, func(i, j int) bool { return natLess(folders[i].rel, folders[j].rel) })
	order := attachOrder(files)
	facts := make([]fileFacts, len(files))
	deadline := time.Now().Add(4 * time.Second)
	for _, i := range order {
		fp := filepath.Join(ts.folder, filepath.FromSlash(files[i].Path))
		if time.Now().Before(deadline) {
			facts[i] = quickFacts(fp, files[i].Path, files[i].Bytes)
		} else {
			facts[i] = factsByName(files[i].Path)
		}
	}
	where := shownPath(rel, true)
	if rel == "" {
		where = "This chat's folder (" + ts.folder + ")"
	}
	if len(files) == 0 && len(folders) == 0 {
		return where + " is empty.", "Listed " + shownPath(rel, true) + ": it's empty", false
	}
	var out []string
	if a.Recursive {
		out = append(out, fmt.Sprintf("%s holds %s in %s, %s in all:", upperFirst(where), countOf(len(files), "file", "files"),
			countOf(len(folders)+1, "folder", "folders"), humanBytes(total)))
	} else {
		out = append(out, fmt.Sprintf("%s holds %s and %s, %s in all:", upperFirst(where), countOf(len(files), "file", "files"),
			countOf(len(folders), "folder", "folders"), humanBytes(total)))
	}
	var lines []string
	if !a.Recursive {
		for _, f := range folders {
			l := fmt.Sprintf("- `%s/` (folder): %s, %s", f.rel, countOf(f.files, "file", "files"), humanBytes(f.bytes))
			if f.more {
				l = fmt.Sprintf("- `%s/` (folder): over %s files", f.rel, fmtNum(f.files))
			}
			lines = append(lines, l)
		}
	}
	for _, l := range attachLines(files, facts, order) {
		text := l.text
		if x := facts[l.idx]; !l.seq && x.Kind == "text" && x.Detail == "" && files[l.idx].Bytes <= 2<<20 && time.Now().Before(deadline) {
			text += ", " + countOf(countLines(filepath.Join(ts.folder, filepath.FromSlash(files[l.idx].Path))), "line", "lines")
		}
		lines = append(lines, text)
	}
	if len(lines) > listMax {
		rest := len(lines) - listMax
		lines = append(lines[:listMax], fmt.Sprintf("…and %s more (list a folder inside it to see them).", countOf(rest, "line", "lines")))
	}
	if cut {
		lines = append(lines, fmt.Sprintf("…it holds over %s files; the listing stopped there.", fmtNum(listWalkMax)))
	}
	out = append(out, lines...)
	shown := fmt.Sprintf("Listed %s: %s, %s", shownPath(rel, true), countOf(len(files), "file", "files"), countOf(len(folders), "folder", "folders"))
	if a.Recursive {
		shown += ", all the way down"
	}
	return capResult(strings.Join(out, "\n")), shown, false
}

// quickFacts is what a file is, for a listing: read from its first bytes, without
// reading a 3D model through (that takes a while for a big one).
func quickFacts(full, rel string, size int64) fileFacts {
	if x, ok := model3DByName(rel); ok {
		return x
	}
	x := readFacts(full, rel, size, func(string) bool { return false })
	if x.Words != "" { // a Word file: its words aren't in a listing, read_file gives them
		x.Detail, x.Words = "read_file gives its words", ""
	}
	return x
}

func model3DByName(rel string) (fileFacts, bool) {
	switch strings.ToLower(path.Ext(rel)) {
	case ".obj":
		return fileFacts{Kind: "3d", Format: "OBJ"}, true
	case ".glb":
		return fileFacts{Kind: "3d", Format: "glTF binary"}, true
	case ".gltf":
		return fileFacts{Kind: "3d", Format: "glTF"}, true
	case ".fbx":
		return fileFacts{Kind: "3d", Format: "FBX"}, true
	case ".stl":
		return fileFacts{Kind: "3d", Format: "STL"}, true
	case ".ply":
		return fileFacts{Kind: "3d", Format: "PLY"}, true
	case ".blend":
		return fileFacts{Kind: "3d", Format: "Blender file"}, true
	}
	return fileFacts{}, false
}

// factsByName is what a file is by its name alone (when there's no time to read it).
func factsByName(rel string) fileFacts {
	if x, ok := model3DByName(rel); ok {
		return x
	}
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".heic", ".tif", ".tiff", ".bmp", ".svg":
		return fileFacts{Kind: "picture", Format: strings.ToUpper(strings.TrimPrefix(ext, "."))}
	case ".mp4", ".mov", ".webm", ".m4v", ".mkv", ".avi":
		return fileFacts{Kind: "video", Format: strings.ToUpper(strings.TrimPrefix(ext, "."))}
	case ".mp3", ".wav", ".m4a", ".aac", ".flac", ".ogg", ".aiff":
		return fileFacts{Kind: "audio", Format: strings.ToUpper(strings.TrimPrefix(ext, "."))}
	}
	if f := textFormat(ext); f != "plain text" || ext == ".txt" {
		return fileFacts{Kind: "text", Format: f}
	}
	return fileFacts{Kind: "other", Format: strings.ToUpper(strings.TrimPrefix(ext, "."))}
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || r < 'a' || r > 'z' {
		return s
	}
	return string(r-'a'+'A') + s[n:]
}

// capResult keeps what a call gives back to toolResultMax characters.
func capResult(s string) string {
	if len(s) <= toolResultMax {
		return s
	}
	cut := s[:toolResultMax]
	if i := strings.LastIndex(cut, "\n"); i > toolResultMax/2 {
		cut = cut[:i]
	}
	return strings.ToValidUTF8(cut, "") + fmt.Sprintf("\n[Chimera: cut here, at about %s characters, to keep it short.]", fmtNum(len(cut)))
}

// ---------- read_file ----------

func (ts *toolSet) read(a toolArgs) (string, string, bool) {
	if strings.TrimSpace(a.Path) == "" {
		return "Say which file: read_file needs its path in the chat's folder.", "Asked to read a file without saying which", true
	}
	full, rel, err := ts.where(a.Path)
	if err != nil {
		return err.Error(), "Couldn't read " + shownPath(rel, false), true
	}
	st, err := os.Stat(full)
	if err != nil {
		return fmt.Sprintf("`%s` can't be opened: %v", rel, err), "Couldn't read `" + rel + "`", true
	}
	if st.IsDir() {
		return fmt.Sprintf("%s is a folder: list it with list_files.", shownPath(rel, true)), "Couldn't read " + shownPath(rel, true) + ": it's a folder", true
	}
	x := quickFacts(full, rel, st.Size())
	start, want := int(a.StartLine), int(a.MaxLines)
	if start < 1 {
		start = 1
	}
	if want <= 0 {
		want = readLinesDefault
	}
	if want > readLinesMax {
		want = readLinesMax
	}
	format := x.Format
	var src io.Reader
	switch {
	case x.Format == "Word":
		words := docxWords(full)
		if words == "" {
			return fmt.Sprintf("`%s` is a Word file whose words couldn't be read here.", rel), "Couldn't read `" + rel + "`", true
		}
		src = strings.NewReader(words)
		format = "a Word file's words"
	case !looksText(readHead(full, 64<<10)) || x.Kind == "picture" && x.Format != "SVG" || x.Kind == "video" || x.Kind == "audio" || x.Kind == "font" || x.Kind == "archive":
		what := factsWords(x, st.Size(), 1)
		msg := fmt.Sprintf("`%s` isn't text (it's a %s), so there are no words in it to read.", rel, what)
		if x.Kind == "picture" {
			msg += " Look at it with look_at instead."
		}
		if x.Warn != "" {
			msg += " " + strings.TrimSuffix(x.Warn, ".") + "."
		}
		return msg, "Couldn't read `" + rel + "`: it isn't text", true
	default:
		f, err := os.Open(full)
		if err != nil {
			return fmt.Sprintf("`%s` can't be opened: %v", rel, err), "Couldn't read `" + rel + "`", true
		}
		defer f.Close()
		src = f
		if format == "" || x.Kind != "text" && x.Kind != "3d" && x.Format != "SVG" {
			format = textFormat(strings.ToLower(path.Ext(rel)))
		}
	}
	r := bufio.NewReaderSize(src, 256<<10)
	var body strings.Builder
	n, got, last, stoppedAt := 0, 0, 0, 0
	for got < want && stoppedAt == 0 {
		line, more, any, eof := nextLine(r, readLineMax)
		if !any {
			break
		}
		n++
		if n >= start {
			s := strings.ToValidUTF8(string(line), "�")
			if more > 0 {
				s = strings.ToValidUTF8(string(line), "") + fmt.Sprintf(" … [%s more characters on this line]", fmtNum(more))
			}
			if body.Len()+len(s) > toolResultMax-400 && got > 0 {
				stoppedAt = n // read, not given
				break
			}
			body.WriteString(s)
			body.WriteByte('\n')
			got++
			last = n
		}
		if eof {
			break
		}
	}
	n += countRest(r)
	if n == 0 {
		return fmt.Sprintf("`%s` (%s) is empty.", rel, format), "Read `" + rel + "`: it's empty", false
	}
	if got == 0 {
		return fmt.Sprintf("`%s` has %s, so there's nothing from line %s on.", rel, countOf(n, "line", "lines"), fmtNum(start)),
			fmt.Sprintf("Read `%s`: nothing from line %s on", rel, fmtNum(start)), true
	}
	head := fmt.Sprintf("`%s` (%s, %s), lines %s to %s:", rel, format, countOf(n, "line", "lines"), fmtNum(start), fmtNum(last))
	if start == 1 && last == n {
		head = fmt.Sprintf("`%s` (%s, %s, all of it):", rel, format, countOf(n, "line", "lines"))
	}
	out := head + "\n" + body.String()
	if last < n {
		why := ""
		if stoppedAt > 0 {
			why = " (stopped there to keep it short)"
		}
		out += fmt.Sprintf("[Chimera: %s more after these%s; read on with start_line %d.]", countOf(n-last, "line", "lines"), why, last+1)
	}
	shown := fmt.Sprintf("Read `%s`, lines %s to %s of %s", rel, fmtNum(start), fmtNum(last), fmtNum(n))
	if start == 1 && last == n {
		shown = fmt.Sprintf("Read `%s` (%s)", rel, countOf(n, "line", "lines"))
	}
	return out, shown, false
}

// nextLine reads one line, keeping at most keep bytes of it (without its line end);
// more is how many bytes of it were left out. any is false at the end of the text,
// and eof says the text ended with this line.
func nextLine(r *bufio.Reader, keep int) (line []byte, more int, any, eof bool) {
	for {
		chunk, err := r.ReadSlice('\n')
		if len(chunk) > 0 {
			any = true
		}
		done := err != bufio.ErrBufferFull
		if done && len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			chunk = chunk[:len(chunk)-1]
			if len(chunk) > 0 && chunk[len(chunk)-1] == '\r' {
				chunk = chunk[:len(chunk)-1]
			}
		}
		take := min(len(chunk), max(0, keep-len(line)))
		line = append(line, chunk[:take]...)
		more += len(chunk) - take
		if !done {
			continue
		}
		if more == 0 && len(line) > 0 && line[len(line)-1] == '\r' { // a \r\n split across reads
			line = line[:len(line)-1]
		}
		return line, more, any, err != nil
	}
}

// countRest counts the lines left in r.
func countRest(r *bufio.Reader) int {
	n, last, any := 0, byte('\n'), false
	buf := make([]byte, 1<<20)
	for {
		k, err := r.Read(buf)
		if k > 0 {
			any = true
			n += bytes.Count(buf[:k], []byte{'\n'})
			last = buf[k-1]
		}
		if err != nil {
			break
		}
	}
	if any && last != '\n' {
		n++
	}
	return n
}

// ---------- search_files ----------

func (ts *toolSet) search(ctx context.Context, a toolArgs) (string, string, bool) {
	text := a.Text
	if strings.TrimSpace(text) == "" {
		return "Say what to look for: search_files needs text.", "Asked to search for nothing", true
	}
	var match func(string) int // where in the line it is, or -1
	if a.Regex {
		re, err := regexp.Compile("(?i)" + text)
		if err != nil {
			return "That isn't a regular expression Go can read: " + err.Error(), fmt.Sprintf("Couldn't search for %q", shortLine(text, 60)), true
		}
		match = func(l string) int {
			if loc := re.FindStringIndex(l); loc != nil {
				return loc[0]
			}
			return -1
		}
	} else {
		low := strings.ToLower(text)
		match = func(l string) int { return strings.Index(strings.ToLower(l), low) }
	}
	full, rel, err := ts.where(a.Path)
	if err != nil {
		return err.Error(), fmt.Sprintf("Couldn't search for %q", shortLine(text, 60)), true
	}
	sctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	var (
		hits        []string
		inFiles     = map[string]bool{}
		read        int64
		texts, big  int
		stopped     string
		perFile     = map[string]int{}
		searchedOne = false
	)
	root, err := filepath.EvalSymlinks(ts.folder) // the paths walked are under the real folder (insideFolder)
	if err != nil {
		root = ts.folder
	}
	visit := func(p string) {
		r, err := filepath.Rel(root, p)
		if err != nil {
			return
		}
		r = filepath.ToSlash(r)
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		if info.Size() > textMax {
			big++
			return
		}
		head := readHead(p, 8<<10)
		if !looksText(head) {
			return
		}
		f, err := os.Open(p)
		if err != nil {
			return
		}
		defer f.Close()
		texts++
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
		n := 0
		for sc.Scan() {
			n++
			l := sc.Text()
			read += int64(len(l)) + 1
			if i := match(l); i >= 0 {
				if len(hits) >= searchMax {
					stopped = fmt.Sprintf("stopped at %d matches", searchMax)
					return
				}
				perFile[r]++
				inFiles[r] = true
				hits = append(hits, fmt.Sprintf("%s:%d: %s", r, n, around(l, i, 240)))
			}
			if n%4096 == 0 && sctx.Err() != nil {
				return
			}
		}
	}
	st, err := os.Stat(full)
	if err != nil {
		return fmt.Sprintf("%s can't be opened: %v", shownPath(rel, false), err), fmt.Sprintf("Couldn't search for %q", shortLine(text, 60)), true
	}
	if !st.IsDir() {
		searchedOne = true
		visit(full)
	} else {
		var paths []string
		_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if p != full && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				paths = append(paths, p)
			}
			if len(paths) >= listWalkMax {
				return filepath.SkipAll
			}
			return nil
		})
		sort.Slice(paths, func(i, j int) bool { return natLess(paths[i], paths[j]) })
		for _, p := range paths {
			if stopped != "" {
				break
			}
			if sctx.Err() != nil {
				stopped = fmt.Sprintf("stopped after %d seconds", int(searchTime.Seconds()))
				break
			}
			if read > searchBytesMax {
				stopped = fmt.Sprintf("stopped after reading %s", humanBytes(read))
				break
			}
			visit(p)
		}
	}
	if ctx.Err() != nil {
		return "Stopped.", "Stopped searching", true
	}
	where := "this chat's folder"
	if rel != "" {
		where = shownPath(rel, !searchedOne)
	}
	q := fmt.Sprintf("%q", text)
	if len(hits) == 0 {
		msg := fmt.Sprintf("No line in %s has %s (%s searched).", where, q, countOf(texts, "text file", "text files"))
		if big > 0 {
			msg += fmt.Sprintf(" %s over %s weren't searched.", countOf(big, "file", "files"), humanBytes(textMax))
		}
		if stopped != "" {
			msg += " The search " + stopped + "."
		}
		return msg, fmt.Sprintf("Searched for %s: no matches", shortLine(q, 70)), false
	}
	head := fmt.Sprintf("%s for %s in %s:", countOf(len(hits), "match", "matches"), q, countOf(len(inFiles), "file", "files"))
	out := head + "\n" + strings.Join(hits, "\n")
	if stopped != "" {
		out += "\n[Chimera: the search " + stopped + ". Search a folder or a file inside, or for more words, to narrow it.]"
	}
	if big > 0 {
		out += fmt.Sprintf("\n[Chimera: %s over %s weren't searched.]", countOf(big, "file", "files"), humanBytes(textMax))
	}
	return capResult(out), fmt.Sprintf("Searched for %s: %s in %s", shortLine(q, 70), countOf(len(hits), "match", "matches"), countOf(len(inFiles), "file", "files")), false
}

// around is a long line cut to about n characters around where its match is.
func around(l string, at, n int) string {
	l = strings.TrimRight(l, "\r")
	if len(l) <= n {
		return strings.ToValidUTF8(l, "�")
	}
	from := at - n/3
	if from < 0 {
		from = 0
	}
	to := from + n
	if to > len(l) {
		to, from = len(l), max(0, len(l)-n)
	}
	s := strings.ToValidUTF8(l[from:to], "")
	if from > 0 {
		s = "…" + s
	}
	if to < len(l) {
		s += "…"
	}
	return s
}

// ---------- look_at ----------

const lookAtSystem = "You look at a picture for someone who can't see it, and answer their question about it. Be concrete and plain, say only what you can see, and say so when you can't tell."

func (ts *toolSet) look(ctx context.Context, a toolArgs) (string, string, bool) {
	if strings.TrimSpace(a.Path) == "" {
		return "Say which picture: look_at needs its path in the chat's folder.", "Asked to look at a picture without saying which", true
	}
	q := strings.TrimSpace(a.Question)
	if q == "" {
		q = "What does this picture show?"
	}
	full, rel, err := ts.where(a.Path)
	if err != nil {
		return err.Error(), "Couldn't look at " + shownPath(rel, false), true
	}
	shownQ := fmt.Sprintf("Looked at `%s`: %s", rel, shortLine(q, 90))
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return fmt.Sprintf("%s is a folder, not a picture.", shownPath(rel, true)), "Couldn't look at " + shownPath(rel, true), true
	}
	x := readFacts(full, rel, st.Size(), func(string) bool { return false })
	switch {
	case x.Kind == "picture" && x.Format == "SVG":
		return fmt.Sprintf("`%s` is an SVG, which is code: read it with read_file.", rel), "Couldn't look at `" + rel + "`: it's an SVG", true
	case x.Kind != "picture":
		msg := fmt.Sprintf("`%s` isn't a picture (it's a %s): look_at looks at pictures.", rel, factsWords(x, st.Size(), 1))
		if x.Kind == "3d" {
			msg += " A turntable of it, if there is one (a folder of frames named after it), has pictures to look at."
		}
		return msg, "Couldn't look at `" + rel + "`: it isn't a picture", true
	}
	m, ok := ts.app.describeModel()
	if !ok {
		return "There's no vision model on this computer to look with (Chimera looks with qwen3.8 from Ollama), so nothing looked at it.",
			"Couldn't look at `" + rel + "`: no vision model here", true
	}
	client := ts.app.ollama.Client()
	loaded := ts.looker != "" || ollamaLoaded(ctx, client, m.Name)
	if !loaded {
		// The engine is running (this is its reply): only if there's room beside it (the user's choice, Nov 9).
		free, known := freeMemoryNow()
		if ok, why := roomBeside(m.SizeBytes, free, known); !ok {
			return fmt.Sprintf("Nothing looked at `%s`: there isn't room in memory for %s beside %s right now (%s).", rel, m.Name, ts.engine, why),
				fmt.Sprintf("Couldn't look at `%s`: no room in memory for %s", rel, m.Name), true
		}
	}
	data, filled, _, err := visionCopy(ctx, full, x)
	if err != nil {
		return fmt.Sprintf("`%s` (%s) couldn't be looked at: %v.", rel, factsWords(x, st.Size(), 1), strings.TrimSuffix(err.Error(), ".")),
			"Couldn't look at `" + rel + "`", true
	}
	prompt := q
	if filled != "" {
		prompt += fmt.Sprintf(describeFilled, filled)
	}
	prompt += "\nAnswer in plain words, in at most 200 words."
	lctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	ans, err := client.ChatImageN(lctx, m.Name, lookAtSystem, prompt, data, nil, 700)
	if !loaded && ts.looker == "" {
		ts.looker = m.Name // it's loaded now, for the rest of this reply
	}
	if err != nil {
		if ctx.Err() != nil {
			return "Stopped.", "Stopped looking at `" + rel + "`", true
		}
		return fmt.Sprintf("%s couldn't answer about `%s`: %v.", m.Name, rel, strings.TrimSuffix(err.Error(), ".")), "Couldn't look at `" + rel + "`", true
	}
	ans = strings.TrimSpace(ans)
	if ans == "" {
		return fmt.Sprintf("%s said nothing about `%s`.", m.Name, rel), shownQ, true
	}
	how := fmt.Sprintf("shown to it at most %d pixels across", describePx)
	if filled != "" {
		how += fmt.Sprintf(", its see-through parts on %s grey", filled)
	}
	return capResult(fmt.Sprintf("%s, a vision model on this computer, looked at `%s` (%s; %s) and answered:\n%s", m.Name, rel, factsWords(x, st.Size(), 1), how, ans)), shownQ, false
}

// finish lets go of a vision model the reply loaded, unless something else uses it now.
func (ts *toolSet) finish() {
	if ts == nil || ts.looker == "" || ts.app.ollama == nil || ts.app.ollamaBusy(ts.looker) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = ts.app.ollama.Client().Unload(ctx, ts.looker)
	ts.looker = ""
}

// ollamaLoaded says whether Ollama has the model in memory now.
func ollamaLoaded(ctx context.Context, client *OllamaClient, name string) bool {
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ps, err := client.PS(pctx)
	if err != nil {
		return false
	}
	for _, x := range ps {
		if normModel(x.Name) == normModel(name) {
			return true
		}
	}
	return false
}
