package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// testCard is a small GLB (two crossed cards) height metres tall.
func testCard(t *testing.T, name string, height float64) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 16))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.SetNRGBA(1, 1, color.NRGBA{20, 120, 40, 255})
	b, _, err := cardGLB(name, img, height)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// riggedGLB is a GLB whose JSON says it has a skeleton of bones and anims animations (no geometry:
// only its rig is read).
func riggedGLB(bones, anims int) []byte {
	joints := make([]int, bones)
	for i := range joints {
		joints[i] = i
	}
	doc := map[string]any{"asset": map[string]string{"version": "2.0"}, "skins": []any{map[string]any{"joints": joints}}}
	var an []any
	for i := 0; i < anims; i++ {
		an = append(an, map[string]any{"name": "clip", "samplers": []any{}, "channels": []any{}})
	}
	if anims > 0 {
		doc["animations"] = an
	}
	js, _ := json.Marshal(doc)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var b bytes.Buffer
	b.WriteString("glTF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(2))
	_ = binary.Write(&b, binary.LittleEndian, uint32(12+8+len(js)))
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(js)))
	b.WriteString("JSON")
	b.Write(js)
	return b.Bytes()
}

// standInStudio is a stand-in for Chimera3D Studio's server: the ready line, /api/open with the token,
// stopping when its standard input closes. What it's asked goes to log, a line of JSON each. With
// STANDIN_RIG set it's a Studio that keeps skeletons: GET /api/state lists a rig on its mesh. While there's a file
// named after the log with .dirty at its end, its crate.glb has changes that aren't saved; with .slow, it takes
// three seconds to open a model.
const standInStudio = `
import json, os, sys, threading, time, http.server
token = os.environ["C3D_STUDIO_TOKEN"]
log = open(os.environ["STANDIN_LOG"], "a")
def say(x):
    log.write(json.dumps(x) + "\n"); log.flush()
say({"start": sys.argv[1:], "data": os.environ.get("CHIMERA_DATA"), "path": os.environ.get("PYTHONPATH")})
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        dirty = os.path.isfile(os.environ["STANDIN_LOG"] + ".dirty")
        if self.headers.get("X-C3D-Token") != token or self.path != "/api/state" or not (os.environ.get("STANDIN_RIG") or dirty):
            self.send_response(404); self.end_headers(); return
        obj = {"name": "character", "kind": "mesh", "rig": {"bones": ["root", "pelvis"], "parents": [-1, 0], "clips": []}}
        b = json.dumps({"doc": {"name": "crate.glb", "dirty": dirty}, "scene": {"objects": [obj]}}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_POST(self):
        n = int(self.headers.get("Content-Length") or 0)
        body = json.loads(self.rfile.read(n) or b"{}")
        if self.headers.get("X-C3D-Token") != token:
            self.send_response(401); self.end_headers(); return
        out = {"ok": False}
        if self.path == "/api/open":
            say({"open": body.get("path")})
            if os.path.isfile(os.environ["STANDIN_LOG"] + ".slow"):
                time.sleep(3)
            out = {"ok": os.path.isfile(body.get("path") or ""), "message": "opened"}
        b = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def log_message(self, *a):
        pass
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
print("CHIMERA3D_STUDIO " + json.dumps({"url": "http://127.0.0.1:%d/" % srv.server_address[1], "token": token, "pid": os.getpid(), "version": "test"}), flush=True)
def wait():
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    say({"stopped": True})
    srv.shutdown()
threading.Thread(target=wait, daemon=True).start()
srv.serve_forever()
`

type standInLog struct {
	Start []string `json:"start"`
	Data  string   `json:"data"`
	Open  string   `json:"open"`
	Stop  bool     `json:"stopped"`
}

func readStandInLog(t *testing.T, p string) []standInLog {
	t.Helper()
	b, _ := os.ReadFile(p)
	var out []standInLog
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		var x standInLog
		if err := json.Unmarshal([]byte(l), &x); err != nil {
			t.Fatalf("stand-in log %q: %v", l, err)
		}
		out = append(out, x)
	}
	return out
}

// fakeChimera3D is a Chimera3D folder Chimera can find: its Studio and the Python of its own.
func fakeChimera3D(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "Chimera3D")
	for _, f := range []string{"chimera3d/studio/__main__.py", ".venv/bin/python"} {
		p := filepath.Join(home, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestChimera3DIsFoundWhereItIs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	home := fakeChimera3D(t)
	t.Setenv("CHIMERA3D_HOME", home)
	e := NewEdit3D(nil, t.TempDir())
	if v := e.View(); !v.OK || v.Why != "" || !strings.HasSuffix(v.Where, "Chimera3D") {
		t.Fatalf("found: %+v", v)
	}
	if err := os.Remove(venvPython(home)); err != nil {
		t.Fatal(err)
	}
	e = NewEdit3D(nil, t.TempDir())
	if v := e.View(); v.OK || !strings.Contains(v.Why, "install.sh") {
		t.Fatalf("no .venv: %+v", v)
	}
	t.Setenv("CHIMERA3D_HOME", filepath.Join(t.TempDir(), "nothing"))
	e = NewEdit3D(nil, t.TempDir())
	if v := e.View(); v.OK || !strings.Contains(v.Why, "isn't on this computer") {
		t.Fatalf("none: %+v", v)
	}
}

func TestAGLBsSizeAndRigAreRead(t *testing.T) {
	size, tris, ok := glbMeasure(testCard(t, "tree", 2.5))
	if !ok || size[1] != 2.5 || tris != 8 || size[0] <= 0 {
		t.Fatalf("card: %v %d %v", size, tris, ok)
	}
	if b, a := glbRig(riggedGLB(65, 20)); b != 65 || a != 20 {
		t.Fatalf("rig: %d bones, %d animations", b, a)
	}
	if b, a := glbRig(testCard(t, "tree", 1)); b != 0 || a != 0 {
		t.Fatalf("no rig: %d bones, %d animations", b, a)
	}
	if _, _, ok := glbMeasure([]byte("not a model")); ok {
		t.Fatal("measured something that isn't a GLB")
	}
}

type editRig struct {
	t       *testing.T
	a       *App
	sess    *Session
	folder  string
	log     string
	orig    []byte
	fileID  string
	shelfID string
	mux     http.Handler
}

func newEditRig(t *testing.T) *editRig {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 for the stand-in Studio")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CHIMERA3D_HOME", fakeChimera3D(t))
	r := &editRig{t: t, a: NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")}
	script := filepath.Join(t.TempDir(), "studio.py")
	if err := os.WriteFile(script, []byte(standInStudio), 0o644); err != nil {
		t.Fatal(err)
	}
	r.log = filepath.Join(t.TempDir(), "studio.log")
	t.Setenv("STANDIN_LOG", r.log)
	r.a.edit3d.studioArgs = func(home, py string) []string { return []string{"python3", script} }
	t.Cleanup(r.a.edit3d.Stop)
	r.mux = r.a.handler()

	// A game chat: its folder holds the game and the crate it loads; the reply shows the crate in 3D,
	// and the shelf keeps it for later games.
	r.folder = filepath.Join(t.TempDir(), "Crate game")
	if err := os.MkdirAll(filepath.Join(r.folder, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.orig = testCard(t, "crate", 1)
	must(t, os.WriteFile(filepath.Join(r.folder, "assets", "crate.glb"), r.orig, 0o644))
	must(t, os.WriteFile(filepath.Join(r.folder, "index.html"), []byte(`<script>load("assets/crate.glb")</script>`), 0o644))
	r.sess = r.a.sessions.New()
	r.sess.Folder = r.folder
	sf, err := r.a.sessions.SaveFile(r.sess.ID, "crate.glb", "model/gltf-binary", r.orig)
	must(t, err)
	sf.Path = "assets/crate.glb"
	r.fileID = sf.ID
	r.sess.Messages = []SessionMessage{{Role: "user", Content: "make a crate game"}, {Role: "assistant", Content: "Here's the crate.", Files: []SessionFile{sf}}}
	must(t, r.a.sessions.Save(r.sess))
	it, err := r.a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "crate", Kind: kindObject, Look: "a wooden crate", Size: 1}, Data: r.orig, MIME: "model/gltf-binary"})
	must(t, err)
	r.shelfID = it.ID
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (r *editRig) post(path string, body any, out any) int {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.Host = "127.0.0.1:7470"
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, req)
	if out != nil {
		// A fresh value each time: decoding into the last answer would keep the fields this one leaves out.
		v := reflect.ValueOf(out).Elem()
		v.Set(reflect.Zero(v.Type()))
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			r.t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	return w.Code
}

func (r *editRig) work(id string) string {
	r.a.edit3d.mu.Lock()
	defer r.a.edit3d.mu.Unlock()
	if ed := r.a.edit3d.edits[id]; ed != nil {
		return ed.Work
	}
	return ""
}

func (r *editRig) replyFile() SessionFile {
	s, err := r.a.sessions.Get(r.sess.ID)
	must(r.t, err)
	return s.Messages[1].Files[0]
}

func (r *editRig) folderBytes() []byte {
	b, err := os.ReadFile(filepath.Join(r.folder, "assets", "crate.glb"))
	must(r.t, err)
	return b
}

func (r *editRig) shelfBytes() []byte {
	p, ok := r.a.shelf.Path(r.shelfID, false)
	if !ok {
		r.t.Fatal("the shelf item went")
	}
	b, err := os.ReadFile(p)
	must(r.t, err)
	return b
}

// Edit on a reply's model: the Studio is started with a working copy, and each save there goes into the
// file the chat's game loads and a new file on the reply (the shelf's copy only when ticked); a place
// someone else changed meanwhile is asked about; the first version of each is kept, and Put back brings
// it back everywhere.
func TestEditingAModelPutsItWhereItsUsed(t *testing.T) {
	r := newEditRig(t)
	var open edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"chat": r.sess.ID, "file": r.fileID}, &open); code != 200 {
		t.Fatalf("open: %d %+v", code, open)
	}
	if !strings.Contains(open.URL, "?embed=1#token=") || !strings.HasPrefix(open.Studio, "http://127.0.0.1:") || open.Name != "crate.glb" || open.Bones != 0 || open.Original {
		t.Fatalf("open: %+v", open)
	}
	labels := []string{}
	for _, tg := range open.Targets {
		labels = append(labels, tg.Kind+":"+tg.Label)
	}
	want := []string{"folder:assets/crate.glb in the chat's folder, which index.html loads", "reply:the 3D preview on the reply", "shelf:the shelf's " + r.shelfID + " (later games get it)"}
	if strings.Join(labels, "|") != strings.Join(want, "|") || !open.Targets[2].Optional {
		t.Fatalf("targets: %q", labels)
	}
	work := r.work(open.ID)
	shelf0, _ := r.a.shelf.Get(r.shelfID) // its record before any edit, which Put back gives back
	if v := r.a.edit3d.View(); v.Open != 1 {
		t.Fatalf("edits open: %d", v.Open)
	}
	got := readStandInLog(t, r.log)
	if len(got) != 1 || got[0].Start[0] != work || got[0].Data != r.a.dataDir || !strings.Contains(strings.Join(got[0].Start, " "), "--allow-origin http://127.0.0.1:7470 --allow-origin http://localhost:7470") || !strings.Contains(strings.Join(got[0].Start, " "), "--parent-pipe") {
		t.Fatalf("started with %+v (work %s)", got, work)
	}
	if b, _ := os.ReadFile(work); !bytes.Equal(b, r.orig) {
		t.Fatal("the working copy isn't the model")
	}

	// The Studio saves its copy (here: the stand-in's bytes, a taller crate); Chimera writes it where it's used.
	edited := testCard(t, "crate", 2)
	must(t, os.WriteFile(work, edited, 0o600))
	var saved edit3dSaved
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": work}, &saved); code != 200 || !saved.OK || len(saved.Wrote) != 2 || saved.Size[1] != 2 {
		t.Fatalf("saved: %d %+v", code, saved)
	}
	if !bytes.Equal(r.folderBytes(), edited) {
		t.Fatal("the game's crate wasn't written")
	}
	f1 := r.replyFile()
	if f1.ID == r.fileID || f1.Was != r.fileID || f1.Path != "assets/crate.glb" || f1.Name != "crate.glb" || f1.MIME != "model/gltf-binary" || f1.Bytes != len(edited) {
		t.Fatalf("the reply's file: %+v", f1)
	}
	if b, _ := os.ReadFile(r.a.sessions.FilePath(r.sess.ID, f1.ID)); !bytes.Equal(b, edited) {
		t.Fatal("the reply's new file isn't the edit")
	}
	if !bytes.Equal(r.shelfBytes(), r.orig) {
		t.Fatal("the shelf changed though it wasn't ticked")
	}

	// Again with the shelf ticked: its copy and facts too; the reply's version before goes.
	edited2 := testCard(t, "crate", 3)
	must(t, os.WriteFile(work, edited2, 0o600))
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": work, "shelf": true}, &saved); code != 200 || !saved.OK || len(saved.Wrote) != 3 {
		t.Fatalf("saved with the shelf: %d %+v", code, saved)
	}
	if !bytes.Equal(r.shelfBytes(), edited2) {
		t.Fatal("the shelf's copy wasn't written")
	}
	if it, _ := r.a.shelf.Get(r.shelfID); it.Facts.Size[1] != 3 || it.Size != 3 || it.Bytes != len(edited2) {
		t.Fatalf("the shelf's facts: %+v", it)
	}
	f2 := r.replyFile()
	if f2.Was != r.fileID || fileExists(r.a.sessions.FilePath(r.sess.ID, f1.ID)) || !fileExists(r.a.sessions.FilePath(r.sess.ID, r.fileID)) {
		t.Fatalf("the reply's versions: %+v (the one before should go, the first stay)", f2)
	}

	// The model wrote the game's crate meanwhile: asked about, nothing written, then written when forced.
	theirs := testCard(t, "crate", 5)
	must(t, os.WriteFile(filepath.Join(r.folder, "assets", "crate.glb"), theirs, 0o644))
	edited3 := testCard(t, "crate", 4)
	must(t, os.WriteFile(work, edited3, 0o600))
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": work}, &saved); code != 200 || saved.OK || len(saved.Conflicts) != 1 || !strings.Contains(saved.Conflicts[0].Why, "changed since you opened it") || len(saved.Wrote) != 0 {
		t.Fatalf("a changed place: %d %+v", code, saved)
	}
	if !bytes.Equal(r.folderBytes(), theirs) || r.replyFile().ID != f2.ID {
		t.Fatal("something was written though a place had changed")
	}
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": work, "force": true}, &saved); code != 200 || !saved.OK || !bytes.Equal(r.folderBytes(), edited3) {
		t.Fatalf("forced: %d %+v", code, saved)
	}

	// Another file saved in the editor isn't this model's.
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": filepath.Join(r.folder, "other.glb")}, nil); code != 409 {
		t.Fatalf("another file's save: %d", code)
	}

	// Put back: each place gets its first version, and the editor opens it again.
	var pb struct {
		Saved edit3dSaved `json:"saved"`
		Edit  edit3dReply `json:"edit"`
	}
	if code := r.post("/api/edit3d/"+open.ID+"/putback", map[string]any{}, &pb); code != 200 || !pb.Saved.OK || len(pb.Saved.Wrote) != 3 || pb.Saved.Size[1] != 1 {
		t.Fatalf("put back: %d %+v", code, pb)
	}
	if !bytes.Equal(r.folderBytes(), r.orig) || !bytes.Equal(r.shelfBytes(), r.orig) {
		t.Fatal("the originals didn't go back")
	}
	if it, _ := r.a.shelf.Get(r.shelfID); it.Size != shelf0.Size || !reflect.DeepEqual(it.Facts, shelf0.Facts) || it.Bytes != shelf0.Bytes {
		t.Fatalf("the shelf's record after Put back: %+v, was %+v", it, shelf0)
	}
	// The reply shows its first file again (not marked edited), and the versions this edit made are gone.
	f3 := r.replyFile()
	if b, _ := os.ReadFile(r.a.sessions.FilePath(r.sess.ID, f3.ID)); !bytes.Equal(b, r.orig) || f3.ID != r.fileID || f3.Was != "" || f3.Path != "assets/crate.glb" {
		t.Fatalf("the reply's original: %+v", f3)
	}
	if ents, _ := os.ReadDir(filepath.Dir(r.a.sessions.FilePath(r.sess.ID, r.fileID))); len(ents) != 1 {
		t.Fatalf("the chat's files after Put back: %d (only the first should be left)", len(ents))
	}
	w2 := r.work(open.ID)
	if w2 == work {
		t.Fatal("put back reopened the same working copy")
	}
	if got := readStandInLog(t, r.log); got[len(got)-1].Open != w2 {
		t.Fatalf("the editor wasn't given the original: %+v", got)
	}

	// Opened again later: Put back is offered while a place differs from its original.
	r.a.edit3d.Close(open.ID)
	if v := r.a.edit3d.View(); v.Open != 0 {
		t.Fatalf("edits open after Done: %d", v.Open)
	}
	must(t, os.WriteFile(filepath.Join(r.folder, "assets", "crate.glb"), edited, 0o644))
	var again edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"chat": r.sess.ID, "path": "assets/crate.glb"}, &again); code != 200 || !again.Original || len(again.Targets) != 1 || again.Targets[0].Kind != "folder" {
		t.Fatalf("the folder's crate, opened again: %d %+v", code, again)
	}
	r.a.edit3d.Close(again.ID)

	// The Studio stops with Chimera: its standard input closes.
	r.a.edit3d.Stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := readStandInLog(t, r.log)
		if got[len(got)-1].Stop {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the Studio didn't stop when Chimera did")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The Studio shows one model at a time, so a second window's edit takes the place of the first one's: not
// without asking while that has changes that aren't saved, which went without a word.
func TestASecondWindowsEditAsksFirst(t *testing.T) {
	r := newEditRig(t)
	crate, onShelf := map[string]any{"chat": r.sess.ID, "file": r.fileID}, map[string]any{"shelf": r.shelfID}
	var first, second edit3dReply
	if code := r.post("/api/edit3d/open", crate, &first); code != 200 || first.ID == "" {
		t.Fatalf("open: %d %+v", code, first)
	}
	must(t, os.WriteFile(r.log+".dirty", nil, 0o644))
	if code := r.post("/api/edit3d/open", onShelf, &second); code != 200 || second.Unsaved != "crate.glb" || second.ID != "" || second.URL != "" {
		t.Fatalf("a second one while the first has changes: %d %+v", code, second)
	}
	if n := len(readStandInLog(t, r.log)); n != 1 || r.a.edit3d.View().Open != 1 {
		t.Fatalf("the Studio was asked for something, or an edit was begun: %d lines, %d open", n, r.a.edit3d.View().Open)
	}
	onShelf["force"] = true
	if code := r.post("/api/edit3d/open", onShelf, &second); code != 200 || second.Unsaved != "" || second.ID == "" {
		t.Fatalf("the person said yes: %d %+v", code, second)
	}
	r.a.edit3d.Close(first.ID)
	r.a.edit3d.Close(second.ID)
	delete(onShelf, "force")
	if code := r.post("/api/edit3d/open", onShelf, &second); code != 200 || second.Unsaved != "" || second.ID == "" {
		t.Fatalf("with no other window editing, changes left in the Studio were let go already: %d %+v", code, second)
	}
	must(t, os.Remove(r.log+".dirty"))
	if code := r.post("/api/edit3d/open", crate, &first); code != 200 || first.Unsaved != "" || first.ID == "" {
		t.Fatalf("the other one has nothing unsaved: %d %+v", code, first)
	}
}

// What the page does with that (testdata/web_edit3d_test.js, with Node).
func TestThePageAsksBeforeASecondEdit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_edit3d_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// The copies the Studio edits go when Chimera quits in the middle of an edit, and what a Chimera that
// was ended left of them goes before the next edit: they stayed in the data folder for good.
func TestAnEditCutShortLeavesNoCopies(t *testing.T) {
	r := newEditRig(t)
	copies := filepath.Join(r.a.dataDir, "edit3d", "work")
	must(t, os.MkdirAll(filepath.Join(copies, "0123456789ab", "1"), 0o700))
	must(t, os.WriteFile(filepath.Join(copies, "0123456789ab", "1", "old.glb"), r.orig, 0o600))
	var open, second edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"chat": r.sess.ID, "file": r.fileID}, &open); code != 200 {
		t.Fatalf("open: %d %+v", code, open)
	}
	if code := r.post("/api/edit3d/open", map[string]string{"shelf": r.shelfID}, &second); code != 200 {
		t.Fatalf("a second one: %d %+v", code, second)
	}
	ents, err := os.ReadDir(copies)
	must(t, err)
	if len(ents) != 2 || !fileExists(r.work(open.ID)) || !fileExists(r.work(second.ID)) {
		t.Fatalf("while two are edited, their copies and nothing older: %v", ents)
	}
	r.a.edit3d.Stop()
	if fileExists(copies) {
		t.Fatal("the copies are still there once Chimera has quit")
	}
}

// A rigged character: the window is told its skeleton will be lost, and the shelf keeps its rigged
// copy, since later games animate it.
func TestARiggedCharacterKeepsItsRigOnTheShelf(t *testing.T) {
	r := newEditRig(t)
	rig := riggedGLB(65, 20)
	it, err := r.a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "knight", Kind: kindCharacter, Look: "a knight"}, Data: rig, MIME: "model/gltf-binary"})
	must(t, err)
	var open edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"shelf": it.ID}, &open); code != 200 || open.Bones != 65 || open.Anims != 20 || len(open.Targets) != 1 || open.Targets[0].Kind != "shelf" || open.KeepsRig {
		t.Fatalf("open: %d %+v", code, open)
	}
	must(t, os.WriteFile(r.work(open.ID), testCard(t, "knight", 1.8), 0o600))
	var saved edit3dSaved
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": r.work(open.ID)}, &saved); code != 200 || !saved.RigLost || len(saved.Wrote) != 0 || len(saved.Skipped) != 1 {
		t.Fatalf("saved: %d %+v", code, saved)
	}
	p, _ := r.a.shelf.Path(it.ID, false)
	if b, _ := os.ReadFile(p); !bytes.Equal(b, rig) {
		t.Fatal("the shelf's rigged knight was written over")
	}
}

// A Studio that keeps skeletons (Chimera3D's Rig tools): the window is told so, and the rigged character it
// saves goes on the shelf too, rig and all.
func TestARiggedCharacterEditedWithItsRig(t *testing.T) {
	t.Setenv("STANDIN_RIG", "1")
	r := newEditRig(t)
	rig := riggedGLB(65, 20)
	it, err := r.a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "knight", Kind: kindCharacter, Look: "a knight"}, Data: rig, MIME: "model/gltf-binary"})
	must(t, err)
	var open edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"shelf": it.ID}, &open); code != 200 || open.Bones != 65 || open.Anims != 20 || !open.KeepsRig {
		t.Fatalf("open: %d %+v", code, open)
	}
	fitted := riggedGLB(65, 21) // (the Studio's save: the same skeleton, changed)
	must(t, os.WriteFile(r.work(open.ID), fitted, 0o600))
	var saved edit3dSaved
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": r.work(open.ID)}, &saved); code != 200 || saved.RigLost || len(saved.Wrote) != 1 || len(saved.Skipped) != 0 {
		t.Fatalf("saved: %d %+v", code, saved)
	}
	p, _ := r.a.shelf.Path(it.ID, false)
	if b, _ := os.ReadFile(p); !bytes.Equal(b, fitted) {
		t.Fatal("the shelf's knight isn't the version saved with its rig")
	}
}

// What was said of a model goes once it's mended by hand, and comes back with the first version (assets_rig.go).
func TestWhatsOffWithAModelIsMeasuredAgainAfterAnEdit(t *testing.T) {
	t.Setenv("STANDIN_RIG", "1")
	r := newEditRig(t)
	sf, err := r.a.sessions.SaveFile(r.sess.ID, "knight.glb", "model/gltf-binary", walker(t, handOnThigh))
	must(t, err)
	r.sess.Messages[1].Files = []SessionFile{sf}
	must(t, r.a.sessions.Save(r.sess))
	var open edit3dReply
	if code := r.post("/api/edit3d/open", map[string]string{"chat": r.sess.ID, "file": sf.ID}, &open); code != 200 || r.replyFile().Note != handOnThighSays {
		t.Fatalf("open: %d %+v, %q", code, open, r.replyFile().Note)
	}
	must(t, os.WriteFile(r.work(open.ID), walker(t, walkerIs{}), 0o600))
	var saved edit3dSaved
	if code := r.post("/api/edit3d/"+open.ID+"/saved", map[string]any{"path": r.work(open.ID)}, &saved); code != 200 || !saved.OK || r.replyFile().Note != "" || r.replyFile().ID == sf.ID {
		t.Fatalf("mended: %d %+v, %q", code, saved, r.replyFile().Note)
	}
	if code := r.post("/api/edit3d/"+open.ID+"/putback", map[string]any{}, nil); code != 200 || r.replyFile().Note != handOnThighSays || r.replyFile().ID != sf.ID {
		t.Fatalf("put back: %d, %q", code, r.replyFile().Note)
	}
}

// What can't be edited says why; a phone is told to use the Mac's window.
func TestWhatCantBeEditedSaysWhy(t *testing.T) {
	r := newEditRig(t)
	must(t, os.WriteFile(filepath.Join(r.folder, "assets", "rock.gltf"), []byte(`{"asset":{"version":"2.0"}}`), 0o644))
	must(t, os.WriteFile(filepath.Join(r.folder, "assets", "fake.glb"), []byte("not a model at all"), 0o644))
	for _, c := range []struct{ path, want string }{
		{"assets/rock.gltf", "GLB, PLY and STL"},
		{"assets/fake.glb", "it isn't a GLB"},
		{"../outside.glb", "isn't in the chat's folder"},
		{"assets/missing.glb", "isn't in the chat's folder"},
	} {
		var e map[string]string
		if code := r.post("/api/edit3d/open", map[string]string{"chat": r.sess.ID, "path": c.path}, &e); code != 409 || !strings.Contains(e["error"], c.want) {
			t.Errorf("%s: %d %q", c.path, code, e["error"])
		}
	}
	req := httptest.NewRequest("POST", "/api/edit3d/open", nil)
	if why := phoneRefused(req); !strings.Contains(why, "on the Mac") {
		t.Fatalf("a phone: %q", why)
	}
	if got := readStandInLog(t, r.log); len(got) != 0 {
		t.Fatalf("the Studio was started for something it can't edit: %+v", got)
	}
}

// A chat's models are asked about again each time they're loaded, so a game shows an edit at once.
func TestAChatFoldersModelsAreNotKeptStale(t *testing.T) {
	r := newEditRig(t)
	tok := r.a.previews.addFile("index.html", r.folder)
	req := httptest.NewRequest("GET", "/preview/"+tok+"/assets/crate.glb", nil)
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || !bytes.Equal(w.Body.Bytes(), r.orig) {
		t.Fatalf("the crate: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
}

// With Chimera3D on this computer: the real Studio opens a model, a command line changes it, its Save
// writes the working copy, and Chimera puts that in the chat's folder.
func TestEditingAModelInTheRealStudio(t *testing.T) {
	e := NewEdit3D(nil, t.TempDir())
	home, _, why := e.find()
	if why != "" {
		t.Skip(why)
	}
	t.Setenv("CHIMERA3D_DATA", t.TempDir()) // (the Studio's scenes go there, not into the real data folder)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.edit3d.Stop)
	folder := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(folder, "assets"), 0o755))
	orig := testCard(t, "crate", 1)
	must(t, os.WriteFile(filepath.Join(folder, "assets", "crate.glb"), orig, 0o644))
	sess := a.sessions.New()
	sess.Folder = folder
	must(t, a.sessions.Save(sess))
	open, err := a.edit3d.Open(t.Context(), edit3dOpenReq{Chat: sess.ID, Path: "assets/crate.glb"}, windowOrigins("127.0.0.1:7470"))
	if err != nil {
		t.Fatalf("open (Chimera3D in %s): %v", home, err)
	}
	st, err := a.edit3d.call(t.Context(), "GET", "/api/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(st["scene"])
	var scene struct {
		Objects []struct {
			Name string `json:"name"`
		} `json:"objects"`
	}
	_ = json.Unmarshal(b, &scene)
	if len(scene.Objects) == 0 {
		t.Fatalf("the Studio shows no objects: %s", b)
	}
	run, err := a.edit3d.call(t.Context(), "POST", "/api/run", map[string]any{"lines": []string{"scale " + scene.Objects[0].Name + " 2"}})
	if err != nil || run["ok"] != true {
		t.Fatalf("run: %v %v", run, err)
	}
	sv, err := a.edit3d.call(t.Context(), "POST", "/api/save", map[string]any{})
	if err != nil || sv["ok"] != true {
		t.Fatalf("save: %v %v", sv, err)
	}
	saved, err := a.edit3d.Saved(open.ID, "", false, false)
	if err != nil || !saved.OK {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	b, err = os.ReadFile(filepath.Join(folder, "assets", "crate.glb"))
	must(t, err)
	size, _, ok := glbMeasure(b)
	if !ok || size[1] < 1.95 || size[1] > 2.05 {
		t.Fatalf("the crate after scale 2 is %v tall (it was 1)", size)
	}
}

// skinnedGLB is a small rigged character the real Studio can read: a triangle on three joints (hips, spine, head),
// bound in its rest pose, with one animation turning the spine.
func skinnedGLB() []byte {
	var bin bytes.Buffer
	var views, accs []any
	add := func(data any, comp int, typ string, count int, minmax ...[]float64) int {
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		off := bin.Len()
		_ = binary.Write(&bin, binary.LittleEndian, data)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": off, "byteLength": bin.Len() - off})
		a := map[string]any{"bufferView": len(views) - 1, "componentType": comp, "type": typ, "count": count}
		if len(minmax) == 2 {
			a["min"], a["max"] = minmax[0], minmax[1]
		}
		accs = append(accs, a)
		return len(accs) - 1
	}
	pos := add([]float32{-0.2, 0, 0, 0.2, 0, 0, 0, 1.8, 0}, 5126, "VEC3", 3, []float64{-0.2, 0, 0}, []float64{0.2, 1.8, 0})
	joints := add([]uint8{0, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0}, 5121, "VEC4", 3)
	weights := add([]float32{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}, 5126, "VEC4", 3)
	ident := func(y float32) []float32 { return []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, -y, 0, 1} }
	ibm := add(append(append(ident(0), ident(1)...), ident(2)...), 5126, "MAT4", 3)
	idx := add([]uint16{0, 1, 2}, 5123, "SCALAR", 3)
	times := add([]float32{0, 1}, 5126, "SCALAR", 2, []float64{0}, []float64{1})
	rots := add([]float32{0, 0, 0, 1, 0, 0, 0.3826834, 0.9238795}, 5126, "VEC4", 2)
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	doc := map[string]any{
		"asset": map[string]string{"version": "2.0"}, "scene": 0, "scenes": []any{map[string]any{"nodes": []int{0, 3}}},
		"nodes": []any{map[string]any{"name": "hips", "children": []int{1}}, map[string]any{"name": "spine", "translation": []float64{0, 1, 0}, "children": []int{2}},
			map[string]any{"name": "head", "translation": []float64{0, 1, 0}}, map[string]any{"name": "body", "mesh": 0, "skin": 0}},
		"meshes": []any{map[string]any{"name": "body", "primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": pos, "JOINTS_0": joints, "WEIGHTS_0": weights}, "indices": idx}}}},
		"skins":  []any{map[string]any{"joints": []int{0, 1, 2}, "inverseBindMatrices": ibm}},
		"animations": []any{map[string]any{"name": "Idle", "samplers": []any{map[string]any{"input": times, "output": rots}},
			"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 1, "path": "rotation"}}}}},
		"buffers": []any{map[string]any{"byteLength": bin.Len()}}, "bufferViews": views, "accessors": accs,
	}
	js, _ := json.Marshal(doc)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var b bytes.Buffer
	b.WriteString("glTF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(2))
	_ = binary.Write(&b, binary.LittleEndian, uint32(12+8+len(js)+8+bin.Len()))
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(js)))
	b.WriteString("JSON")
	b.Write(js)
	_ = binary.Write(&b, binary.LittleEndian, uint32(bin.Len()))
	b.WriteString("BIN\x00")
	b.Write(bin.Bytes())
	return b.Bytes()
}

// A rigged character in the real Studio, when Chimera3D has the Rig tools: it keeps its skeleton, a bone command
// runs, and the save that reaches the game's file and the shelf is still rigged, with its names and animation.
func TestEditingARiggedCharacterInTheRealStudio(t *testing.T) {
	e := NewEdit3D(nil, t.TempDir())
	if _, _, why := e.find(); why != "" {
		t.Skip(why)
	}
	t.Setenv("CHIMERA3D_DATA", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.edit3d.Stop)
	folder := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(folder, "characters"), 0o755))
	orig := skinnedGLB()
	if b, n := glbRig(orig); b != 3 || n != 1 {
		t.Fatalf("the test character: %d bones, %d animations", b, n)
	}
	must(t, os.WriteFile(filepath.Join(folder, "characters", "body.glb"), orig, 0o644))
	sess := a.sessions.New()
	sess.Folder = folder
	must(t, a.sessions.Save(sess))
	it, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "body", Kind: kindCharacter, Look: "a stick figure"}, Data: orig, MIME: "model/gltf-binary"})
	must(t, err)
	open, err := a.edit3d.Open(t.Context(), edit3dOpenReq{Shelf: it.ID}, windowOrigins("127.0.0.1:7470"))
	if err != nil {
		t.Fatal(err)
	}
	if !open.KeepsRig {
		t.Skip("this Chimera3D keeps meshes only (no Rig tools)")
	}
	run, err := a.edit3d.call(t.Context(), "POST", "/api/run", map[string]any{"lines": []string{"bone body spine move 0,0,0.1"}})
	if err != nil || run["ok"] != true {
		t.Fatalf("run: %v %v", run, err)
	}
	if sv, err := a.edit3d.call(t.Context(), "POST", "/api/save", map[string]any{}); err != nil || sv["ok"] != true {
		t.Fatalf("save: %v %v", sv, err)
	}
	saved, err := a.edit3d.Saved(open.ID, "", false, false)
	if err != nil || !saved.OK || saved.RigLost || len(saved.Wrote) != 1 {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	p, _ := a.shelf.Path(it.ID, false)
	b, err := os.ReadFile(p)
	must(t, err)
	if bones, anims := glbRig(b); bones != 3 || anims != 1 || bytes.Equal(b, orig) {
		t.Fatalf("the shelf's character after the bone edit: %d bones, %d animations, changed %v", bones, anims, !bytes.Equal(b, orig))
	}
	d, ok := glbDoc(b)
	if !ok {
		t.Fatal("the saved character isn't a GLB")
	}
	var names []string
	for _, n := range d.Nodes {
		names = append(names, n.Name)
	}
	if !slices.Contains(names, "hips") || !slices.Contains(names, "spine") || !slices.Contains(names, "body") {
		t.Fatalf("its node names (games find bones by name): %v", names)
	}
}

// The Studio runs in Chimera3D's own folder, so a data folder given as a relative path (a test copy's) still
// reaches it whole.
func TestTheStudioIsGivenFullPaths(t *testing.T) {
	if e := NewEdit3D(nil, "some/data"); !filepath.IsAbs(e.dir) {
		t.Fatalf("the editor's folder: %s", e.dir)
	}
}
