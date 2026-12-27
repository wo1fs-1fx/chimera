package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// edit3d.go: editing a chat's 3D models by hand, in Chimera3D Studio, over the chat (Dec 14 2026, the
// user's ask: "users should be able to directly edit 3d objects in the chats that can be applied to game or
// assets the asset gets used for").
//
// Chimera3D is the user's command-driven 3D tool for local agents (its own repository, its own Python in a
// .venv); its Studio is a small web app on 127.0.0.1 made to be shown inside another page. Chimera starts the
// Studio's server on the first Edit and the page shows it in a frame. The Studio edits a working copy, never
// the model itself; each time you save there, Chimera writes your version everywhere that model is used:
// the file in the chat's folder that the chat's game loads, the reply's 3D preview (a new file on the reply,
// so no copy the browser kept is shown), and, when you tick it, the shelf's copy later games are given. The
// first version of each is kept, so Put back the original works later too.
//
// Only the Mac's own window can show the Studio (it listens on 127.0.0.1): a phone is told so.

const (
	edit3dMax       = 256 << 20        // a model to edit
	edit3dStartWait = 90 * time.Second // the Studio's first start (Python and numpy from a cold disk)
	edit3dIdle      = 15 * time.Minute // stopped this long after the last editor closed
	edit3dOrigMax   = 400              // originals kept
)

// edit3dGone is how long an edit is kept whose window has gone without a word. Tests have less patience.
var edit3dGone = 2 * time.Minute

// edit3dExts are the formats edited here: whole in one file, as Chimera3D writes them back.
var edit3dExts = []string{".glb", ".ply", ".stl"}

// Edit3DView is the window's line on it: whether models can be edited here, and why not.
type Edit3DView struct {
	OK    bool   `json:"ok"`
	Why   string `json:"why,omitempty"`
	Where string `json:"where,omitempty"` // the Chimera3D folder it uses
	Open  int    `json:"open,omitempty"`  // edits open now (a window closing closes its own)
}

type edit3dTarget struct {
	Kind     string `json:"kind"`  // folder, reply, shelf
	Label    string `json:"label"` // what the window says
	Optional bool   `json:"optional,omitempty"`
	Rel      string `json:"-"` // folder: its path in the chat's folder
	FileID   string `json:"-"` // reply: the file's id on its message (a new one each save)
	Shelf    string `json:"-"` // shelf: the item's id
	Key      string `json:"-"` // its original's key
	Sum      string `json:"-"` // its bytes when opened or last written here: other bytes are someone else's
}

type edit3dEdit struct {
	ID, Chat, Name string
	Work           string // the working copy the Studio has open
	seq            int
	Targets        []*edit3dTarget
	Bones, Anims   int             // the model's rig when opened
	KeepsRig       bool            // the Studio kept that skeleton (a Chimera3D with the Rig tools)
	made           map[string]bool // reply files this edit made, removed when replaced again
	Studio         string          // the Studio's address it was opened in
	lines, gone    int             // the windows it's open in, and how often it had none (line)
}

type edit3dOriginal struct {
	Sum  string    `json:"sum"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	// Shelf: a shelf item's record as it was (its size and facts, as the asset pipeline measured them), so Put
	// back gives the shelf its item exactly as it was, not measured again.
	Shelf *shelfRecord `json:"shelf,omitempty"`
}

type shelfRecord struct {
	Size  float64    `json:"size,omitempty"`
	Facts assetFacts `json:"facts"`
}

// Edit3D runs the Studio for the window, and the edits open in it.
type Edit3D struct {
	a   *App
	mu  sync.Mutex
	dir string // <data>/edit3d

	foundAt         time.Time
	home, py, notOK string

	startMu sync.Mutex // one start at a time
	cmd     *exec.Cmd
	stdin   io.WriteCloser // held open: the Studio stops when it closes (--parent-pipe)
	done    chan struct{}
	url     string // "http://127.0.0.1:PORT/"
	token   string
	origins []string
	logTail *studioLog

	edits   map[string]*edit3dEdit
	opening int       // edits that are being opened, which the Studio may take a while for
	swept   sync.Once // before the first edit: what an earlier Chimera left in work/
	idle    *time.Timer
	// studioArgs: tests start a stand-in Studio instead.
	studioArgs func(home, py string) []string
}

func NewEdit3D(a *App, dataDir string) *Edit3D {
	return &Edit3D{a: a, dir: filepath.Join(absPath(dataDir), "edit3d"), edits: map[string]*edit3dEdit{}}
}

// absPath: the Studio runs in Chimera3D's folder, so every path it's given is a full one.
func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// ---------- finding Chimera3D ----------

// chimera3dPlaces are where Chimera3D is looked for: $CHIMERA3D_HOME, then where it's usually cloned.
func chimera3dPlaces() []string {
	var out []string
	if h := strings.TrimSpace(os.Getenv("CHIMERA3D_HOME")); h != "" {
		out = append(out, h)
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, p := range []string{"chimera-tools/Chimera3D", "Chimera3D", "Desktop/Chimera3D", "Developer/Chimera3D", "Documents/Chimera3D", "code/Chimera3D"} {
			out = append(out, filepath.Join(home, filepath.FromSlash(p)))
		}
	}
	return out
}

func venvPython(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, ".venv", "Scripts", "python.exe")
	}
	return filepath.Join(dir, ".venv", "bin", "python")
}

// find is where Chimera3D and its Python are, or why it can't be used; looked at again after 30 s.
func (e *Edit3D) find() (home, py, why string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.foundAt.IsZero() && time.Since(e.foundAt) < 30*time.Second {
		return e.home, e.py, e.notOK
	}
	e.foundAt = time.Now()
	e.home, e.py, e.notOK = "", "", ""
	var noVenv string
	for _, d := range chimera3dPlaces() {
		if !fileExists(filepath.Join(d, "chimera3d", "studio", "__main__.py")) {
			continue
		}
		p := venvPython(d)
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			if noVenv == "" {
				noVenv = d
			}
			continue
		}
		e.home, e.py = d, p
		return e.home, e.py, ""
	}
	if noVenv != "" {
		e.notOK = "Chimera3D is in " + tildePath(noVenv) + ", but without the Python of its own it runs on: run its install.sh there first."
	} else {
		e.notOK = "Chimera3D isn't on this computer (looked in " + tildePath(chimera3dPlaces()[0]) + " and the usual places; set CHIMERA3D_HOME to where it is)."
	}
	return "", "", e.notOK
}

func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// View is the window's line on editing models here.
func (e *Edit3D) View() Edit3DView {
	home, _, why := e.find()
	e.mu.Lock()
	open := len(e.edits) + e.opening
	e.mu.Unlock()
	return Edit3DView{OK: why == "", Why: why, Where: tildePath(home), Open: open}
}

// ---------- the Studio's server ----------

// studioLog keeps the last of what the Studio wrote, for an error to quote.
type studioLog struct {
	mu  sync.Mutex
	b   []byte
	out io.Writer
}

func (t *studioLog) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.out != nil {
		_, _ = t.out.Write(p)
	}
	t.b = append(t.b, p...)
	if len(t.b) > 8192 {
		t.b = append([]byte(nil), t.b[len(t.b)-4096:]...)
	}
	return len(p), nil
}

func (t *studioLog) last(lines int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	all := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.TrimSpace(strings.Join(all, "\n"))
}

// windowOrigins are the addresses the window is shown at on this port, which may frame the Studio.
func windowOrigins(host string) []string {
	_, port, err := net.SplitHostPort(host)
	if err != nil || port == "" {
		return nil
	}
	return []string{"http://127.0.0.1:" + port, "http://localhost:" + port, "http://[::1]:" + port}
}

// running is whether the Studio's server is up, and for these origins.
func (e *Edit3D) runningFor(origins []string) bool {
	if e.cmd == nil || e.done == nil {
		return false
	}
	select {
	case <-e.done:
		return false
	default:
	}
	for _, o := range origins {
		if !slices.Contains(e.origins, o) {
			return false
		}
	}
	return true
}

// ensure starts the Studio's server (with file open) unless it's running for these origins; it says
// whether it started it, so the caller knows file is open already.
func (e *Edit3D) ensure(ctx context.Context, origins []string, file string) (started bool, err error) {
	e.startMu.Lock()
	defer e.startMu.Unlock()
	e.mu.Lock()
	if e.runningFor(origins) {
		e.mu.Unlock()
		return false, nil
	}
	have := slices.Clone(e.origins)
	e.mu.Unlock()
	e.stop() // (one for other origins: started again for them all)
	home, py, why := e.find()
	if why != "" {
		return false, errors.New(why)
	}
	all := slices.Clone(origins)
	for _, o := range have {
		if !slices.Contains(all, o) {
			all = append(all, o)
		}
	}
	var args []string
	if e.studioArgs != nil {
		args = e.studioArgs(home, py)
	} else {
		args = []string{py, "-m", "chimera3d.studio"}
	}
	args = append(args, file, "--no-browser", "--port", "0")
	piped := runtime.GOOS != "windows"
	if piped { // it ends when the pipe does. On Windows a program it starts, Blender say, would stand still at that pipe
		args = append(args, "--parent-pipe")
	}
	for _, o := range all {
		args = append(args, "--allow-origin", o)
	}
	token := randomID(24)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = home
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "C3D_STUDIO_TOKEN", "PYTHONPATH", "PYTHONHOME", "CHIMERA_DATA":
			continue
		}
		env = append(env, kv)
	}
	// The token goes in its environment (other accounts can read a program's arguments); CHIMERA_DATA is
	// this Chimera's folder, whose chats the Studio's own Open from Chimera lists.
	cmd.Env = append(env, "C3D_STUDIO_TOKEN="+token, "PYTHONPATH="+home, "CHIMERA_DATA="+absPath(e.a.dataDir), "PYTHONUNBUFFERED=1")
	newProcessGroup(cmd) // (on Windows, with no window of its own)
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return false, err
	}
	logf, _ := os.OpenFile(filepath.Join(e.dir, "studio.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	tail := &studioLog{out: logf}
	cmd.Stderr = tail
	var stdin io.WriteCloser
	if piped {
		if stdin, err = cmd.StdinPipe(); err != nil {
			return false, err
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			logf.Close()
		}
		return false, fmt.Errorf("couldn't start Chimera3D Studio: %v", err)
	}
	var watch *childWatch
	if !piped {
		watch = startWatchdog(cmd, "") // it can't outlive Chimera
	}
	done := make(chan struct{})
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		said := false
		for sc.Scan() {
			line := sc.Text()
			if !said && strings.HasPrefix(line, "CHIMERA3D_STUDIO ") {
				said = true
				ready <- strings.TrimPrefix(line, "CHIMERA3D_STUDIO ")
				continue
			}
			_, _ = tail.Write([]byte(line + "\n"))
		}
	}()
	go func() {
		_ = cmd.Wait()
		watch.stop()
		if logf != nil {
			logf.Close()
		}
		close(done)
		e.mu.Lock()
		if e.done == done {
			e.cmd, e.stdin, e.url, e.token = nil, nil, "", ""
		}
		e.mu.Unlock()
	}()
	quit := func() { endStudio(cmd, stdin, done) }
	var line string
	select {
	case line = <-ready:
	case <-done:
		why := tail.last(6)
		if why == "" {
			why = "it stopped as it started"
		}
		return false, fmt.Errorf("Chimera3D Studio didn't start: %s", why)
	case <-time.After(edit3dStartWait):
		quit()
		return false, errors.New("Chimera3D Studio didn't start within 90 seconds")
	case <-ctx.Done():
		quit()
		return false, ctx.Err()
	}
	var hello struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if json.Unmarshal([]byte(line), &hello) != nil || !studioLocal(hello.URL) || hello.Token != token {
		quit()
		return false, errors.New("Chimera3D Studio started, but its ready line isn't one Chimera can use")
	}
	e.mu.Lock()
	e.cmd, e.stdin, e.done, e.url, e.token, e.origins, e.logTail = cmd, stdin, done, hello.URL, token, all, tail
	e.mu.Unlock()
	log.Printf("edit3d: Chimera3D Studio started at %s (pid %d)", hello.URL, cmd.Process.Pid)
	return true, nil
}

// studioLocal: the Studio's address is this computer's own.
func studioLocal(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "http" && p.Hostname() == "127.0.0.1" && p.Port() != ""
}

// stop ends the Studio's server: its pipe closed (it stops by itself), then its process group.
func (e *Edit3D) stop() {
	e.mu.Lock()
	cmd, stdin, done := e.cmd, e.stdin, e.done
	e.cmd, e.stdin, e.url, e.token, e.origins = nil, nil, "", "", nil
	e.mu.Unlock()
	if cmd != nil {
		endStudio(cmd, stdin, done)
	}
}

func endStudio(cmd *exec.Cmd, stdin io.Closer, done chan struct{}) {
	wait := time.Duration(0)
	if stdin != nil {
		wait = 3 * time.Second
		_ = stdin.Close()
	}
	select {
	case <-done:
	case <-time.After(wait):
		_ = terminateGroup(cmd)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			killGroup(cmd)
		}
	}
}

// Stop is for Chimera's quitting: the copies being edited go with the Studio.
func (e *Edit3D) Stop() {
	e.mu.Lock()
	if e.idle != nil {
		e.idle.Stop()
	}
	e.mu.Unlock()
	e.stop()
	_ = os.RemoveAll(filepath.Join(e.dir, "work"))
}

// call asks the Studio's API, with its token.
func (e *Edit3D) call(ctx context.Context, method, route string, body any) (map[string]any, error) {
	e.mu.Lock()
	base, token := e.url, e.token
	e.mu.Unlock()
	if base == "" {
		return nil, errors.New("Chimera3D Studio isn't running")
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+route, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-C3D-Token", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("Chimera3D Studio didn't answer: %v", err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("Chimera3D Studio answered %s", res.Status)
	}
	if res.StatusCode >= 400 {
		msg, _ := out["error"].(string)
		if msg == "" {
			msg, _ = out["message"].(string)
		}
		return out, fmt.Errorf("Chimera3D Studio: %s", strings.TrimSpace(msg+" ("+res.Status+")"))
	}
	return out, nil
}

// keptRig says whether the Studio kept the skeleton of the model it just opened: a Chimera3D that keeps rigs lists
// a rig on the mesh (scene.objects[].rig, its bones and animations); an older one opens the mesh alone.
func (e *Edit3D) keptRig(ctx context.Context) bool {
	out, err := e.call(ctx, "GET", "/api/state", nil)
	if err != nil {
		return false
	}
	sc, _ := out["scene"].(map[string]any)
	objs, _ := sc["objects"].([]any)
	for _, o := range objs {
		m, _ := o.(map[string]any)
		if rig, ok := m["rig"].(map[string]any); ok {
			if bones, _ := rig["bones"].([]any); len(bones) > 0 {
				return true
			}
		}
	}
	return false
}

// unsaved is the model being edited in another window with changes that aren't saved there, which opening one
// more would throw away; "" when nothing would be lost.
func (e *Edit3D) unsaved(ctx context.Context) string {
	e.mu.Lock()
	open := len(e.edits)
	e.mu.Unlock()
	if open == 0 {
		return ""
	}
	out, err := e.call(ctx, "GET", "/api/state", nil)
	if err != nil {
		return ""
	}
	doc, _ := out["doc"].(map[string]any)
	name, _ := doc["name"].(string)
	if dirty, _ := doc["dirty"].(bool); !dirty {
		return ""
	}
	return cmp.Or(name, "a model")
}

// openIn has the Studio open the working copy (it's started with it the first time).
func (e *Edit3D) openIn(ctx context.Context, origins []string, file string) error {
	started, err := e.ensure(ctx, origins, file)
	if err != nil || started {
		return err
	}
	out, err := e.call(ctx, "POST", "/api/open", map[string]string{"path": file})
	if err != nil {
		return err
	}
	if ok, _ := out["ok"].(bool); !ok {
		msg, _ := out["message"].(string)
		return fmt.Errorf("Chimera3D Studio couldn't open it: %s", strings.TrimPrefix(msg, "error: "))
	}
	return nil
}

// ---------- what an edit writes to ----------

func sumOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func edit3dExt(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if slices.Contains(edit3dExts, ext) {
		return ext
	}
	return ""
}

// modelBytesOK says why bytes aren't a model of that format, or "".
func modelBytesOK(ext string, b []byte) string {
	switch {
	case len(b) == 0:
		return "it's empty"
	case len(b) > edit3dMax:
		return "it's over 256 MB"
	case ext == ".glb" && (len(b) < 20 || string(b[:4]) != "glTF"):
		return "it isn't a GLB"
	case ext == ".ply" && !bytes.HasPrefix(b, []byte("ply")):
		return "it isn't a PLY"
	}
	return ""
}

// glbRig is a GLB's skeleton: its bones and animations (0, 0 for none, or for no GLB).
func glbRig(b []byte) (bones, anims int) {
	d, ok := glbDoc(b)
	if !ok {
		return 0, 0
	}
	for _, s := range d.Skins {
		bones += len(s.Joints)
	}
	if bones == 0 {
		return 0, 0
	}
	return bones, len(d.Animations)
}

func glbDoc(b []byte) (gltfDoc, bool) {
	var d gltfDoc
	if len(b) < 20 || string(b[:4]) != "glTF" || string(b[16:20]) != "JSON" {
		return d, false
	}
	n := int(binary.LittleEndian.Uint32(b[12:]))
	if n <= 0 || 20+n > len(b) {
		return d, false
	}
	return d, json.Unmarshal(b[20:20+n], &d) == nil
}

// glbMeasure is a GLB's size in metres (x, y, z: three.js's axes, which are glTF's) and its triangles,
// from its accessors' bounds through its nodes, as attach_facts.go reads a model.
func glbMeasure(b []byte) (size [3]float64, tris int, ok bool) {
	d, ok := glbDoc(b)
	if !ok {
		return size, 0, false
	}
	var bounds box3
	seen := 0
	var walk func(n int, parent [16]float64, depth int)
	walk = func(n int, parent [16]float64, depth int) {
		if n < 0 || n >= len(d.Nodes) || depth > 64 || seen > 100000 {
			return
		}
		seen++
		nd := d.Nodes[n]
		world := mat4Mul(parent, nodeMatrix(nd.Matrix, nd.Translation, nd.Rotation, nd.Scale))
		if nd.Mesh != nil && *nd.Mesh >= 0 && *nd.Mesh < len(d.Meshes) {
			for _, p := range d.Meshes[*nd.Mesh].Primitives {
				pos, has := p.Attributes["POSITION"]
				if !has || pos < 0 || pos >= len(d.Accessors) {
					continue
				}
				a := d.Accessors[pos]
				count := a.Count
				if p.Indices != nil && *p.Indices >= 0 && *p.Indices < len(d.Accessors) {
					count = d.Accessors[*p.Indices].Count
				}
				mode := 4
				if p.Mode != nil {
					mode = *p.Mode
				}
				switch mode {
				case 4:
					tris += count / 3
				case 5, 6:
					tris += max(0, count-2)
				}
				if len(a.Min) == 3 && len(a.Max) == 3 {
					for c := 0; c < 8; c++ {
						pt := vec3{a.Min[0], a.Min[1], a.Min[2]}
						for k := 0; k < 3; k++ {
							if c>>k&1 == 1 {
								pt[k] = a.Max[k]
							}
						}
						bounds.add(mat4Point(world, pt))
					}
				}
			}
		}
		for _, c := range nd.Children {
			walk(c, world, depth+1)
		}
	}
	var roots []int
	if len(d.Scenes) > 0 {
		s := 0
		if d.Scene != nil && *d.Scene >= 0 && *d.Scene < len(d.Scenes) {
			s = *d.Scene
		}
		roots = d.Scenes[s].Nodes
	} else {
		child := map[int]bool{}
		for _, nd := range d.Nodes {
			for _, c := range nd.Children {
				child[c] = true
			}
		}
		for i := range d.Nodes {
			if !child[i] {
				roots = append(roots, i)
			}
		}
	}
	for _, r := range roots {
		walk(r, mat4Identity(), 0)
	}
	if !bounds.ok {
		return size, tris, false
	}
	for k := 0; k < 3; k++ {
		size[k] = math.Round((bounds.max[k]-bounds.min[k])*1000) / 1000
	}
	return size, tris, true
}

// pagesLoading are the chat folder's pages that name rel (its game, say): what the window says it's used by.
func pagesLoading(folder, rel string) []string {
	ents, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	var out []string
	for _, en := range ents {
		n := en.Name()
		if en.IsDir() || strings.HasPrefix(n, ".") || !isPageFile(n) || len(out) >= 4 {
			continue
		}
		if info, err := en.Info(); err != nil || info.Size() > 4<<20 || !info.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(folder, n))
		if err == nil && bytes.Contains(b, []byte(rel)) {
			out = append(out, n)
		}
	}
	return out
}

// folderTwin is the file in the chat's folder a reply's model is a copy of: where it was saved for the
// chat's game (assets.go records it), else the same name in characters/ or assets/ or at the top, else a
// file there with the same bytes.
func folderTwin(folder string, f SessionFile, sum string) string {
	if folder == "" {
		return ""
	}
	same := func(rel string) bool {
		full, err := insideFolder(folder, rel)
		if err != nil {
			return false
		}
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() || st.Size() != int64(f.Bytes) && f.Bytes > 0 {
			return false
		}
		b, err := readPlainFile(full, edit3dMax)
		return err == nil && sumOf(b) == sum
	}
	var tries []string
	if f.Path != "" {
		tries = append(tries, f.Path)
	}
	tries = append(tries, "characters/"+f.Name, "assets/"+f.Name, f.Name)
	for _, rel := range tries {
		if same(rel) {
			return rel
		}
	}
	for _, dir := range []string{"assets", "characters"} {
		ents, err := os.ReadDir(filepath.Join(folder, dir))
		if err != nil {
			continue
		}
		for _, en := range ents {
			rel := dir + "/" + en.Name()
			if !en.IsDir() && edit3dExt(en.Name()) != "" && same(rel) {
				return rel
			}
		}
	}
	return ""
}

// shelfTwin is the shelf item with these bytes, if any.
func (a *App) shelfTwin(b []byte, sum string) (shelfItem, bool) {
	for _, it := range a.shelf.List() {
		if it.Bytes != len(b) {
			continue
		}
		p, ok := a.shelf.Path(it.ID, false)
		if !ok {
			continue
		}
		if d, err := readPlainFile(p, shelfFileMax); err == nil && sumOf(d) == sum {
			return it, true
		}
	}
	return shelfItem{}, false
}

func folderLabel(folder, rel string) string {
	l := rel + " in the chat's folder"
	if pages := pagesLoading(folder, rel); len(pages) > 0 {
		l += ", which " + andList(pages) + " loads"
	}
	return l
}

func shelfLabel(it shelfItem) string {
	return "the shelf's " + it.ID + " (later games get it)"
}

// replyFile finds a file on one of a chat's messages.
func replyFile(sess *Session, id string) (int, int, bool) {
	for i, m := range sess.Messages {
		for j, f := range m.Files {
			if f.ID == id {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

// ---------- originals ----------

func (e *Edit3D) originals() map[string]edit3dOriginal {
	out := map[string]edit3dOriginal{}
	readKept(filepath.Join(e.dir, "originals", "index.json"), &out)
	return out
}

// keepOriginal keeps what a target holds before the first time an edit writes over it.
func (e *Edit3D) keepOriginal(key, name string, b []byte, rec *shelfRecord) error {
	idx := e.originals()
	if _, ok := idx[key]; ok {
		return nil
	}
	dir := filepath.Join(e.dir, "originals")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	sum := sumOf(b)
	file := filepath.Join(dir, sum+edit3dExt(name))
	if !fileExists(file) {
		if err := writeFileAtomic(file, b); err != nil {
			return err
		}
	}
	idx[key] = edit3dOriginal{Sum: sum, Name: name, At: time.Now(), Shelf: rec}
	for len(idx) > edit3dOrigMax { // the oldest go, and their files once nothing else keeps them
		var old string
		for k, v := range idx {
			if old == "" || v.At.Before(idx[old].At) {
				old = k
			}
		}
		gone := idx[old]
		delete(idx, old)
		still := false
		for _, v := range idx {
			still = still || v.Sum == gone.Sum
		}
		if !still {
			_ = os.Remove(filepath.Join(dir, gone.Sum+edit3dExt(gone.Name)))
		}
	}
	b2, _ := json.MarshalIndent(idx, "", " ")
	return writeFileAtomic(filepath.Join(dir, "index.json"), b2)
}

func (e *Edit3D) original(key string) ([]byte, bool) {
	o, ok := e.originals()[key]
	if !ok {
		return nil, false
	}
	b, err := readPlainFile(filepath.Join(e.dir, "originals", o.Sum+edit3dExt(o.Name)), edit3dMax)
	return b, err == nil && sumOf(b) == o.Sum
}

// ---------- opening, saving, putting back ----------

type edit3dOpenReq struct {
	Chat  string `json:"chat"`
	File  string `json:"file"`  // a file on one of the chat's messages (a reply's 3D preview)
	Path  string `json:"path"`  // or a file in the chat's folder
	Shelf string `json:"shelf"` // or a model on the shelf
	Force bool   `json:"force"` // though another window's edit has changes that aren't saved (Unsaved)
}

// resolve finds the model an Edit names and everywhere it's used.
func (a *App) edit3dResolve(req edit3dOpenReq) (name string, data []byte, targets []*edit3dTarget, err error) {
	switch {
	case req.Shelf != "":
		it, ok := a.shelf.Get(req.Shelf)
		if !ok {
			return "", nil, nil, errors.New("That isn't on the shelf any more.")
		}
		p, _ := a.shelf.Path(it.ID, false)
		if data, err = readPlainFile(p, edit3dMax); err != nil {
			return "", nil, nil, errors.New("The shelf's file for it can't be read.")
		}
		name = it.Name + path.Ext(it.File)
		targets = []*edit3dTarget{{Kind: "shelf", Shelf: it.ID, Key: "shelf:" + it.ID, Label: shelfLabel(it), Sum: sumOf(data)}}
		return name, data, targets, nil
	case req.Chat == "":
		return "", nil, nil, errors.New("Say which chat the model is in.")
	}
	sess, err := a.sessions.Get(req.Chat)
	if err != nil {
		return "", nil, nil, errors.New("There's no such chat.")
	}
	switch {
	case req.File != "":
		i, j, ok := replyFile(sess, req.File)
		if !ok {
			return "", nil, nil, errors.New("That file isn't on the chat any more.")
		}
		f := sess.Messages[i].Files[j]
		name = f.Name
		if data, err = readPlainFile(a.sessions.FilePath(sess.ID, f.ID), edit3dMax); err != nil {
			return "", nil, nil, errors.New("The chat's copy of " + f.Name + " can't be read.")
		}
		sum := sumOf(data)
		if rel := folderTwin(sess.Folder, f, sum); rel != "" {
			targets = append(targets, &edit3dTarget{Kind: "folder", Rel: rel, Key: "folder:" + sess.ID + ":" + rel, Label: folderLabel(sess.Folder, rel), Sum: sum})
		}
		first := f.ID
		if f.Was != "" {
			first = f.Was
		}
		targets = append(targets, &edit3dTarget{Kind: "reply", FileID: f.ID, Key: "reply:" + sess.ID + ":" + first, Label: "the 3D preview on the reply", Sum: sum})
		if it, ok := a.shelfTwin(data, sum); ok {
			targets = append(targets, &edit3dTarget{Kind: "shelf", Shelf: it.ID, Key: "shelf:" + it.ID, Label: shelfLabel(it), Sum: sum, Optional: true})
		}
	case req.Path != "":
		if sess.Folder == "" {
			return "", nil, nil, errors.New("This chat has no folder.")
		}
		rel, err := cleanToolPath(sess.Folder, req.Path)
		if err != nil || rel == "" {
			return "", nil, nil, errors.New(req.Path + " isn't a file in the chat's folder.")
		}
		full, err := insideFolder(sess.Folder, rel)
		if err != nil {
			return "", nil, nil, errors.New(rel + " isn't in the chat's folder.")
		}
		if data, err = readPlainFile(full, edit3dMax); err != nil {
			return "", nil, nil, errors.New(rel + " can't be read: " + err.Error())
		}
		name = path.Base(rel)
		sum := sumOf(data)
		targets = append(targets, &edit3dTarget{Kind: "folder", Rel: rel, Key: "folder:" + sess.ID + ":" + rel, Label: folderLabel(sess.Folder, rel), Sum: sum})
		for _, m := range sess.Messages {
			for _, f := range m.Files {
				if f.Name != name || f.Bytes != len(data) {
					continue
				}
				if b, err := readPlainFile(a.sessions.FilePath(sess.ID, f.ID), edit3dMax); err == nil && sumOf(b) == sum {
					first := f.ID
					if f.Was != "" {
						first = f.Was
					}
					targets = append(targets, &edit3dTarget{Kind: "reply", FileID: f.ID, Key: "reply:" + sess.ID + ":" + first, Label: "the 3D preview on the reply", Sum: sum})
				}
			}
		}
		if it, ok := a.shelfTwin(data, sum); ok {
			targets = append(targets, &edit3dTarget{Kind: "shelf", Shelf: it.ID, Key: "shelf:" + it.ID, Label: shelfLabel(it), Sum: sum, Optional: true})
		}
	default:
		return "", nil, nil, errors.New("Say which model to edit.")
	}
	return name, data, targets, nil
}

// workCopy writes the working copy the Studio edits: <data>/edit3d/work/<edit>/<n>/<name>.
func (e *Edit3D) workCopy(ed *edit3dEdit, data []byte) error {
	ed.seq++
	dir := filepath.Join(e.dir, "work", ed.ID, fmt.Sprint(ed.seq))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := cleanFileName(ed.Name)
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	ed.Work = file
	return nil
}

type edit3dReply struct {
	ID       string          `json:"id"`
	URL      string          `json:"url"`    // the page to frame, with its token
	Studio   string          `json:"studio"` // its origin: messages from the frame come from there
	Name     string          `json:"name"`
	Targets  []*edit3dTarget `json:"targets"`
	Bones    int             `json:"bones,omitempty"` // a rigged model
	Anims    int             `json:"animations,omitempty"`
	KeepsRig bool            `json:"keeps_rig,omitempty"` // and the Studio kept its skeleton (its Rig tools edit it)
	Original bool            `json:"original,omitempty"`  // a version from before an earlier edit is kept: Put back
	// Unsaved: nothing was opened, since this model is being edited in another window with changes that aren't
	// saved, and the Studio shows one model at a time: the page asks first.
	Unsaved string `json:"unsaved,omitempty"`
}

func (e *Edit3D) reply(ed *edit3dEdit) edit3dReply {
	e.mu.Lock()
	base, token := e.url, e.token
	e.mu.Unlock()
	u, _ := url.Parse(base)
	studio := ""
	if u != nil {
		studio = u.Scheme + "://" + u.Host
	}
	r := edit3dReply{ID: ed.ID, URL: strings.TrimRight(base, "/") + "/?embed=1#token=" + url.QueryEscape(token), Studio: studio,
		Name: ed.Name, Targets: ed.Targets, Bones: ed.Bones, Anims: ed.Anims, KeepsRig: ed.KeepsRig}
	idx := e.originals()
	for _, t := range ed.Targets {
		if o, ok := idx[t.Key]; ok && o.Sum != t.Sum {
			r.Original = true
		}
	}
	return r
}

// Open starts an edit: the working copy, opened in the Studio.
func (e *Edit3D) Open(ctx context.Context, req edit3dOpenReq, origins []string) (edit3dReply, error) {
	if _, _, why := e.find(); why != "" {
		return edit3dReply{}, errors.New(why)
	}
	name, data, targets, err := e.a.edit3dResolve(req)
	if err != nil {
		return edit3dReply{}, err
	}
	ext := edit3dExt(name)
	if ext == "" {
		return edit3dReply{}, fmt.Errorf("%s can't be edited here: Chimera3D Studio edits GLB, PLY and STL models in one file.", name)
	}
	if why := modelBytesOK(ext, data); why != "" {
		return edit3dReply{}, fmt.Errorf("%s can't be edited: %s.", name, why)
	}
	if !req.Force {
		if other := e.unsaved(ctx); other != "" {
			return edit3dReply{Unsaved: other}, nil
		}
	}
	ed := &edit3dEdit{ID: randomID(6), Chat: req.Chat, Name: name, Targets: targets, made: map[string]bool{}}
	if ext == ".glb" {
		ed.Bones, ed.Anims = glbRig(data)
	}
	e.startMu.Lock() // (not while Chimera3D is being brought up to date: c3dWhileClosed)
	e.mu.Lock()
	e.opening++
	e.mu.Unlock()
	e.startMu.Unlock()
	defer func() {
		e.mu.Lock()
		e.opening--
		e.idleSoonLocked()
		e.mu.Unlock()
	}()
	e.swept.Do(func() { _ = os.RemoveAll(filepath.Join(e.dir, "work")) }) // a Chimera that ended in the middle of an edit
	if err := e.workCopy(ed, data); err != nil {
		return edit3dReply{}, err
	}
	if err := e.openIn(ctx, origins, ed.Work); err != nil {
		_ = os.RemoveAll(filepath.Join(e.dir, "work", ed.ID))
		return edit3dReply{}, err
	}
	if ed.Bones > 0 {
		ed.KeepsRig = e.keptRig(ctx)
	}
	if err := ctx.Err(); err != nil { // the window that asked is gone: nobody would ever close it
		_ = os.RemoveAll(filepath.Join(e.dir, "work", ed.ID))
		return edit3dReply{}, err
	}
	e.mu.Lock()
	ed.Studio = e.url
	e.edits[ed.ID] = ed
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	e.mu.Unlock()
	return e.reply(ed), nil
}

type edit3dConflict struct {
	Label string `json:"label"`
	Why   string `json:"why"`
}

type edit3dSaved struct {
	OK        bool             `json:"ok"`
	Wrote     []string         `json:"wrote,omitempty"`
	Skipped   []string         `json:"skipped,omitempty"` // and why: the shelf keeps a rigged character rigged
	Conflicts []edit3dConflict `json:"conflicts,omitempty"`
	Files     map[string]any   `json:"files,omitempty"` // reply files: old id → the new file
	RigLost   bool             `json:"rig_lost,omitempty"`
	Size      [3]float64       `json:"size,omitempty"`
	Triangles int              `json:"triangles,omitempty"`
}

// write puts each place's new bytes there (dataFor gives them; nil leaves that place alone); with force,
// also over a place someone else changed since it was opened. putBack: these are the originals going back,
// so none is kept as one.
func (e *Edit3D) write(ed *edit3dEdit, dataFor func(t *edit3dTarget) []byte, force, putBack bool) edit3dSaved {
	a := e.a
	out := edit3dSaved{Files: map[string]any{}}
	var sess *Session
	if ed.Chat != "" {
		var err error
		if sess, err = a.sessions.Get(ed.Chat); err != nil {
			out.Conflicts = append(out.Conflicts, edit3dConflict{"the chat", "it isn't there any more"})
			return out
		}
	}
	type place struct {
		t         *edit3dTarget
		full      string // folder
		now, data []byte
	}
	var places []place
	for _, t := range ed.Targets {
		data := dataFor(t)
		if data == nil {
			continue
		}
		p := place{t: t, data: data}
		var err error
		switch t.Kind {
		case "folder":
			if sess == nil || sess.Folder == "" {
				out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, "the chat has no folder now"})
				continue
			}
			var root string
			if root, err = filepath.EvalSymlinks(sess.Folder); err != nil {
				err = errors.New("the chat's folder isn't there now")
			} else if p.full, err = saveTarget(root, t.Rel, true); err == nil {
				p.now, _ = readReal(p.full)
			}
		case "reply":
			if sess == nil {
				continue
			}
			if i, j, ok := replyFile(sess, t.FileID); ok {
				p.now, err = readPlainFile(a.sessions.FilePath(sess.ID, sess.Messages[i].Files[j].ID), edit3dMax)
			} else {
				err = errors.New("the reply's file isn't there any more")
			}
		case "shelf":
			if it, ok := a.shelf.Get(t.Shelf); !ok {
				err = errors.New("it isn't on the shelf any more")
			} else if b, _ := glbRig(data); b == 0 && it.Kind == kindCharacter && edit3dExt(ed.Name) == ".glb" {
				out.Skipped = append(out.Skipped, t.Label+": the shelf keeps its rigged character, since later games animate it")
				continue
			} else if fp, ok := a.shelf.Path(it.ID, false); ok {
				p.now, err = readPlainFile(fp, edit3dMax)
			}
		}
		if err != nil {
			out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, err.Error()})
			continue
		}
		if !force && p.now != nil && sumOf(p.now) != t.Sum {
			out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, "it changed since you opened it here (the model or another window wrote it)"})
			continue
		}
		places = append(places, p)
	}
	if len(out.Conflicts) > 0 && !force {
		return out
	}
	for _, p := range places {
		t, data := p.t, p.data
		if !putBack && p.now != nil {
			var rec *shelfRecord
			if t.Kind == "shelf" {
				if it, ok := a.shelf.Get(t.Shelf); ok {
					rec = &shelfRecord{Size: it.Size, Facts: it.Facts}
				}
			}
			if err := e.keepOriginal(t.Key, ed.Name, p.now, rec); err != nil {
				out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, "couldn't keep its original first: " + err.Error()})
				continue
			}
		}
		switch t.Kind {
		case "folder":
			mode := os.FileMode(0o644)
			if st, err := os.Stat(p.full); err == nil {
				mode = st.Mode().Perm()
			}
			if err := writeReal(p.full, data, mode); err != nil {
				out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, err.Error()})
				continue
			}
		case "reply":
			// Put back: the reply shows its first version's own file again, when it's still there and the
			// same, so nothing marks it edited and no second copy is kept.
			var nf SessionFile
			again := false
			if putBack && sess != nil {
				if i, j, ok := replyFile(sess, t.FileID); ok {
					old := sess.Messages[i].Files[j]
					if b, err := readPlainFile(a.sessions.FilePath(ed.Chat, old.Was), edit3dMax); old.Was != "" && err == nil && bytes.Equal(b, data) {
						nf, again = SessionFile{ID: old.Was, Name: old.Name, MIME: old.MIME, Bytes: len(b), Path: old.Path, Note: rigTrouble(b)}, true
					}
				}
			}
			if !again {
				var err error
				if nf, err = a.sessions.SaveFile(ed.Chat, ed.Name, "", data); err != nil {
					out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, err.Error()})
					continue
				}
			}
			found := false
			_, err := a.sessions.Edit(ed.Chat, func(s *Session) {
				if i, j, ok := replyFile(s, t.FileID); ok {
					old := s.Messages[i].Files[j]
					if !again {
						nf.MIME, nf.Path, nf.Was = old.MIME, old.Path, old.Was
						if nf.Was == "" {
							nf.Was = old.ID // (its original's key stays the same)
						}
					}
					s.Messages[i].Files[j] = nf
					found = true
				}
			})
			if err != nil || !found {
				if !again {
					_ = os.Remove(a.sessions.FilePath(ed.Chat, nf.ID))
				}
				out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, "the reply's file isn't there any more"})
				continue
			}
			if ed.made[t.FileID] { // a version this edit made before: nothing shows it now
				_ = os.Remove(a.sessions.FilePath(ed.Chat, t.FileID))
				delete(ed.made, t.FileID)
			}
			if !again {
				ed.made[nf.ID] = true
			}
			out.Files[t.FileID] = nf
			t.FileID = nf.ID
		case "shelf":
			if o, ok := e.originals()[t.Key]; putBack && ok && o.Shelf != nil && o.Sum == sumOf(data) {
				if err := a.shelf.Restore(t.Shelf, data, o.Shelf.Size, o.Shelf.Facts); err != nil {
					out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, err.Error()})
					continue
				}
				break
			}
			size, tris, _ := glbMeasure(data)
			if err := a.shelf.Replace(t.Shelf, data, size, tris); err != nil {
				out.Conflicts = append(out.Conflicts, edit3dConflict{t.Label, err.Error()})
				continue
			}
		}
		t.Sum = sumOf(data)
		out.Wrote = append(out.Wrote, t.Label)
	}
	out.OK = len(out.Conflicts) == 0
	return out
}

// Saved writes what the Studio saved into the working copy everywhere the model is used.
func (e *Edit3D) Saved(id, savedPath string, shelf, force bool) (edit3dSaved, error) {
	e.mu.Lock()
	ed := e.edits[id]
	e.mu.Unlock()
	if ed == nil {
		return edit3dSaved{}, errors.New("This edit was closed: open the model again.")
	}
	if savedPath != "" && !samePath(savedPath, ed.Work) {
		return edit3dSaved{}, errors.New("The editor saved another file: a model opened in it since isn't this one. Close it and open the model again.")
	}
	data, err := readPlainFile(ed.Work, edit3dMax)
	if err != nil {
		return edit3dSaved{}, errors.New("The editor's copy can't be read: " + err.Error())
	}
	if why := modelBytesOK(edit3dExt(ed.Name), data); why != "" {
		return edit3dSaved{}, fmt.Errorf("What the editor saved can't be used: %s.", why)
	}
	out := e.write(ed, func(t *edit3dTarget) []byte {
		if t.Optional && !shelf {
			return nil
		}
		return data
	}, force, false)
	e.measured(&out, ed, data)
	return out, nil
}

// measured says what was saved: its size and triangles, and whether a rigged model lost its skeleton.
func (e *Edit3D) measured(out *edit3dSaved, ed *edit3dEdit, data []byte) {
	if edit3dExt(ed.Name) != ".glb" {
		return
	}
	if size, tris, ok := glbMeasure(data); ok {
		out.Size, out.Triangles = size, tris
	}
	bones, _ := glbRig(data)
	out.RigLost = ed.Bones > 0 && bones == 0
}

func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// PutBack writes each place's original back (the places an earlier edit changed), and opens it in the
// Studio again.
func (e *Edit3D) PutBack(ctx context.Context, id string, origins []string) (edit3dSaved, edit3dReply, error) {
	e.mu.Lock()
	ed := e.edits[id]
	e.mu.Unlock()
	if ed == nil {
		return edit3dSaved{}, edit3dReply{}, errors.New("This edit was closed: open the model again.")
	}
	var first []byte
	out := e.write(ed, func(t *edit3dTarget) []byte {
		b, ok := e.original(t.Key)
		if !ok {
			return nil
		}
		if first == nil {
			first = b
		}
		if sumOf(b) == t.Sum {
			return nil
		}
		return b
	}, true, true)
	if first == nil {
		return out, edit3dReply{}, errors.New("There's no earlier version of it kept: it's as it was made.")
	}
	e.measured(&out, ed, first)
	out.RigLost = false
	if err := e.workCopy(ed, first); err != nil {
		return out, edit3dReply{}, err
	}
	if err := e.openIn(ctx, origins, ed.Work); err != nil {
		return out, edit3dReply{}, err
	}
	ed.Bones, ed.Anims = glbRig(first)
	return out, e.reply(ed), nil
}

// Close forgets an edit; the Studio stops a while after the last one.
func (e *Edit3D) Close(id string) {
	e.mu.Lock()
	ed := e.edits[id]
	delete(e.edits, id)
	e.idleSoonLocked()
	e.mu.Unlock()
	if ed != nil {
		go func() { // (the Studio may still be writing it)
			time.Sleep(time.Minute)
			_ = os.RemoveAll(filepath.Join(e.dir, "work", ed.ID))
		}()
	}
}

// idleSoonLocked stops the Studio a while from now, unless a model is edited then. (e.mu is held.)
func (e *Edit3D) idleSoonLocked() {
	if len(e.edits) > 0 || e.cmd == nil {
		return
	}
	if e.idle != nil {
		e.idle.Stop()
	}
	e.idle = time.AfterFunc(edit3dIdle, func() {
		e.mu.Lock()
		still := len(e.edits) + e.opening
		e.mu.Unlock()
		if still == 0 {
			e.stop()
		}
	})
}

// line is a window that shows an edit, until over is called: as its connection ends, which it does with the window,
// however that ends. A window that closes says so. One whose page crashed doesn't, and the edit would keep the Studio
// up and every update waiting: it's closed a while after, when no window has come back to it.
func (e *Edit3D) line(id string) (over func(), ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ed := e.edits[id]
	if ed == nil {
		return nil, false
	}
	ed.lines++
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if ed.lines--; ed.lines > 0 || e.edits[id] != ed {
			return
		}
		ed.gone++
		n := ed.gone
		time.AfterFunc(edit3dGone, func() {
			e.mu.Lock()
			gone := e.edits[id] == ed && ed.lines == 0 && ed.gone == n
			e.mu.Unlock()
			if gone {
				log.Printf("edit3d: the window that had %s open is gone, so its edit is closed", ed.Name)
				e.Close(id)
			}
		})
	}, true
}

// ---------- routes ----------

func (a *App) edit3dRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/edit3d", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.edit3d.View())
	})
	mux.HandleFunc("POST /api/edit3d/open", func(w http.ResponseWriter, r *http.Request) {
		var req edit3dOpenReq
		if err := readJSON(r, &req, 4096); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		origins := windowOrigins(r.Host)
		if len(origins) == 0 {
			writeErr(w, 400, "Editing works in Chimera's own window.")
			return
		}
		out, err := a.edit3d.Open(r.Context(), req, origins)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, out)
	})
	mux.HandleFunc("GET /api/edit3d/{id}/line", func(w http.ResponseWriter, r *http.Request) {
		over, ok := a.edit3d.line(r.PathValue("id"))
		if !ok {
			writeErr(w, 404, "this edit is closed")
			return
		}
		defer over()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(200)
		_ = http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
		case <-a.quit:
		}
	})
	mux.HandleFunc("POST /api/edit3d/{id}/saved", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path  string `json:"path"`
			Shelf bool   `json:"shelf"`
			Force bool   `json:"force"`
		}
		if err := readJSON(r, &req, 8192); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		out, err := a.edit3d.Saved(r.PathValue("id"), req.Path, req.Shelf, req.Force)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/edit3d/{id}/putback", func(w http.ResponseWriter, r *http.Request) {
		saved, rep, err := a.edit3d.PutBack(r.Context(), r.PathValue("id"), windowOrigins(r.Host))
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"saved": saved, "edit": rep})
	})
	mux.HandleFunc("POST /api/edit3d/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		a.edit3d.Close(r.PathValue("id"))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
