package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestBuiltInHeadsMatchTheRepo: the Heads Chimera carries for its installs are the
// repo's heads/, byte for byte (copy them again with cp -R ../heads/<id> builtin-heads/).
func TestBuiltInHeadsMatchTheRepo(t *testing.T) {
	for _, s := range append(append([]assetToolSpec{dustSpec}, assetToolSpecs...), assetToolSpecsPC...) {
		id := s.Head
		if id == "" {
			continue // the background remover: no Head of its own
		}
		repo := filepath.Join("..", "heads", id)
		if _, err := os.Stat(repo); err != nil {
			t.Skipf("no %s here", repo)
		}
		embedded := map[string]bool{}
		err := fs.WalkDir(builtinHeads, "builtin-heads/"+id, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := strings.TrimPrefix(p, "builtin-heads/"+id+"/")
			embedded[rel] = true
			want, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(rel)))
			if err != nil {
				t.Errorf("builtin-heads/%s/%s isn't in heads/: %v", id, rel, err)
				return nil
			}
			if got, _ := builtinHeads.ReadFile(p); !bytes.Equal(got, want) {
				t.Errorf("builtin-heads/%s/%s differs from heads/%s/%s", id, rel, id, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "__pycache__" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(repo, p)
			if id == "rig-transfer" && gitIgnoredRigFile(filepath.ToSlash(rel)) {
				return nil // a template built from a paid pack, or the 3D Head's copies: never shipped
			}
			if !embedded[filepath.ToSlash(rel)] && !strings.HasPrefix(d.Name(), ".") {
				t.Errorf("heads/%s/%s isn't in builtin-heads/", id, rel)
			}
			return nil
		})
	}
	// and what the installs pin matches the Studio's script
	script, err := os.ReadFile(filepath.Join("..", "scripts", "chimera-studio-install.sh"))
	if err == nil {
		for _, sha := range []string{hyPortSHA, hyUpstreamSHA} {
			if !bytes.Contains(script, []byte(sha)) {
				t.Errorf("chimera-studio-install.sh doesn't pin %s", sha)
			}
		}
	}
}

// gitIgnoredRigFile is what .gitignore keeps out of heads/rig-transfer: any template but the open
// one, and shape3d/.
func gitIgnoredRigFile(rel string) bool {
	return strings.HasPrefix(rel, "shape3d/") || strings.HasPrefix(rel, "templates/") && !strings.HasPrefix(rel, "templates/open-male/")
}

// ---------- a stand-in Hugging Face and GitHub ----------

type fakeHost struct {
	srv    *httptest.Server
	mu     sync.Mutex
	files  map[string][]byte // a model's: "repo/rev/path"
	paths  map[string][]byte // anything else, by its URL path
	ranges atomic.Int32      // requests that asked for part of a file
	gets   atomic.Int32
	slow   chan struct{} // when set, a file stops after its first half until this closes
	slowAt string        // only one whose address has this in it
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{files: map[string][]byte{}, paths: map[string][]byte{}}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		h.mu.Lock()
		slow := h.slow
		if !strings.Contains(p, h.slowAt) {
			slow = nil
		}
		var b []byte
		var ok bool
		if key, cdn := strings.CutPrefix(p, "cdn/"); cdn {
			b, ok = h.files[key]
		} else if parts := strings.SplitN(p, "/", 5); len(parts) == 5 && parts[2] == "resolve" {
			key := parts[0] + "/" + parts[1] + "/" + parts[3] + "/" + parts[4]
			_, ok = h.files[key]
			h.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			http.Redirect(w, r, "/cdn/"+key, http.StatusFound) // as Hugging Face sends files on to its CDN
			return
		} else {
			b, ok = h.paths["/"+p]
		}
		h.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		h.gets.Add(1)
		if r.Header.Get("Range") != "" {
			h.ranges.Add(1)
		}
		if slow != nil && r.Header.Get("Range") == "" && len(b) > 1 {
			w.Header().Set("Content-Length", fmt.Sprint(len(b)))
			w.WriteHeader(http.StatusOK)
			w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			select {
			case <-slow:
			case <-r.Context().Done():
			}
			return // the rest never comes: the download stalls or is stopped
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func gitBlobHash(b []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(b))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// model makes a stand-in model: files whose names end in .safetensors, .ckpt or .onnx
// are LFS files (checked by SHA-256), the rest small ones (by git blob hash).
func (h *fakeHost) model(repo, rev string, files map[string][]byte) hfModel {
	m := hfModel{Repo: repo, Rev: rev}
	h.mu.Lock()
	defer h.mu.Unlock()
	for p, b := range files {
		f := hfFile{Path: p, Size: int64(len(b))}
		if strings.HasSuffix(p, ".safetensors") || strings.HasSuffix(p, ".ckpt") || strings.HasSuffix(p, ".onnx") {
			f.SHA256 = sha256Hex(b)
		} else {
			f.Blob = gitBlobHash(b)
		}
		m.Files = append(m.Files, f)
		h.files[repo+"/"+rev+"/"+p] = b
	}
	slices.SortFunc(m.Files, func(a, b hfFile) int { return strings.Compare(a.Path, b.Path) })
	return m
}

func filler(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31) ^ seed
	}
	return b
}

// tarGz is a .tar.gz with everything under top/, as GitHub's source archives are.
func tarGz(t *testing.T, top string, files map[string]string, links map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "abc"}})
	_ = tw.WriteHeader(&tar.Header{Name: top + "/", Typeflag: tar.TypeDir, Mode: 0o755})
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		mode := int64(0o644)
		if strings.HasSuffix(n, ".sh") || strings.HasSuffix(n, "/uv") || n == "uv" || n == "uvx" {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: top + "/" + n, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(files[n]))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(files[n]))
	}
	for n, target := range links {
		_ = tw.WriteHeader(&tar.Header{Name: top + "/" + n, Typeflag: tar.TypeSymlink, Linkname: target})
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// On Windows a backslash parts folders as a slash does, so it counts as one in what a downloaded archive names: none of it
// lands outside the folder it's unpacked into.
func TestAnArchivesNamesStayInsideOnWindows(t *testing.T) {
	around := t.TempDir()
	b := tarGz(t, "top", map[string]string{`..\..\evil.txt`: "x", `a/..\..\..\..\evil.txt`: "x", `a\b.txt`: "x", "a/c.txt": "x"}, nil)
	if err := untarStrip(bytes.NewReader(b), filepath.Join(around, "in"), nil); err != nil {
		t.Fatal(err)
	}
	var got []string
	filepath.WalkDir(around, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(around, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return err
	})
	if want := []string{"in/a/b.txt", "in/a/c.txt"}; !slices.Equal(got, want) {
		t.Errorf("unpacked as %q, want %q", got, want)
	}
}

// pointAt sends every download to the stand-in, for this test.
func pointAt(t *testing.T, h *fakeHost) {
	oldHF, oldGH, oldCL, oldStall := hfBase, githubBase, codeloadBase, dlStall
	hfBase, githubBase, codeloadBase = h.srv.URL, h.srv.URL, h.srv.URL
	t.Cleanup(func() { hfBase, githubBase, codeloadBase, dlStall = oldHF, oldGH, oldCL, oldStall })
}

// TestHFDownloadsGoOnAndAreChecked: a model goes into the Hugging Face cache as
// huggingface_hub lays it out, a part already there is gone on from (a Range request),
// a file that comes out wrong is thrown away, and a part an interrupted download left is
// cleared unless a download still holds its lock.
func TestHFDownloadsGoOnAndAreChecked(t *testing.T) {
	h := newFakeHost(t)
	pointAt(t, h)
	big, cfg := filler(3<<20, 7), []byte(`{"_class_name": "AutoencoderKL"}`)
	m := h.model("Org/Model", "rev123", map[string][]byte{"vae/diffusion_pytorch_model.safetensors": big, "vae/config.json": cfg})
	cache := t.TempDir()
	root := hfRepoDir(cache, m.Repo)
	var bigFile hfFile
	for _, f := range m.Files {
		if f.SHA256 != "" {
			bigFile = f
		}
	}
	// a third of it already downloaded
	os.MkdirAll(filepath.Join(root, "blobs"), 0o755)
	os.WriteFile(filepath.Join(root, "blobs", bigFile.etag()+".incomplete"), big[:1<<20], 0o644)
	if got := m.missingInCache(cache); got != int64(len(big)+len(cfg))-1<<20 {
		t.Fatalf("missing before: %d", got)
	}
	var prog dlProgress
	prog.reset(m.size())
	fetch := func(ctx context.Context, f hfFile) error { return hfFetchToCache(ctx, cache, m, f, &prog) }
	if err := hfFetchAll(context.Background(), m, fetch); err != nil {
		t.Fatal(err)
	}
	if err := hfSetRef(cache, m); err != nil {
		t.Fatal(err)
	}
	if h.ranges.Load() != 1 {
		t.Errorf("%d Range requests, want 1 (the part already there)", h.ranges.Load())
	}
	if done, total, _ := prog.get(); done != total || total != m.size() {
		t.Errorf("progress %d of %d, want %d", done, total, m.size())
	}
	if ref, _ := os.ReadFile(filepath.Join(root, "refs", "main")); string(ref) != "rev123" {
		t.Errorf("refs/main = %q", ref)
	}
	for _, f := range m.Files {
		snap := filepath.Join(root, "snapshots", "rev123", filepath.FromSlash(f.Path))
		st, err := os.Lstat(snap)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s isn't a link: %v", f.Path, err)
			continue
		}
		target, _ := os.Readlink(snap)
		if filepath.IsAbs(target) || !strings.HasSuffix(target, "blobs/"+f.etag()) {
			t.Errorf("%s links to %s", f.Path, target)
		}
		want := big
		if f.Blob != "" {
			want = cfg
		}
		if got, _ := os.ReadFile(snap); !bytes.Equal(got, want) {
			t.Errorf("%s holds the wrong bytes", f.Path)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(root, "blobs", "*.incomplete")); len(left) > 0 {
		t.Errorf("parts left: %v", left)
	}
	if m.missingInCache(cache) != 0 {
		t.Error("the cache still lacks some of it")
	}
	// again: nothing is fetched
	before := h.gets.Load()
	if err := hfFetchAll(context.Background(), m, fetch); err != nil || h.gets.Load() != before {
		t.Errorf("a second run fetched again (%v)", err)
	}

	// what can't be read back just now isn't a wrong file
	if os.Getuid() > 0 { // (-1 on Windows)
		part := filepath.Join(t.TempDir(), "m.bin.incomplete")
		if err := os.WriteFile(part, []byte("four"), 0o200); err != nil {
			t.Fatal(err)
		}
		if err := fetchChecked(t.Context(), "http://127.0.0.1:1/", strings.TrimSuffix(part, ".incomplete"), 4, sha256Hex([]byte("four")), false, nil); !errors.Is(err, os.ErrPermission) || !fileExists(part) {
			t.Errorf("a part that can't be read back: %v, still there: %v", err, fileExists(part))
		}
	}

	// a file that doesn't match its published hash is thrown away
	bad := m
	bad.Files = []hfFile{{Path: "vae/diffusion_pytorch_model.safetensors", Size: int64(len(big)), SHA256: sha256Hex([]byte("something else"))}}
	other := t.TempDir()
	err := hfFetchAll(context.Background(), bad, func(ctx context.Context, f hfFile) error { return hfFetchToCache(ctx, other, bad, f, nil) })
	if err == nil || !strings.Contains(err.Error(), "different from the published file") || !strings.Contains(err.Error(), "vae/diffusion_pytorch_model.safetensors") {
		t.Errorf("a wrong file: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(hfRepoDir(other, m.Repo), "blobs", "*")); len(left) > 0 {
		t.Errorf("a wrong file left %v", left)
	}
	// a file that isn't there at all
	gone := hfModel{Repo: "Org/Model", Rev: "rev123", Files: []hfFile{{Path: "nope.json", Size: 3, Blob: "abc"}}}
	if err := hfFetchToCache(context.Background(), other, gone, gone.Files[0], nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a missing file: %v", err)
	}

	// parts an interrupted download left: cleared, unless a download holds the lock
	stale := filepath.Join(root, "blobs", "aaaa.incomplete")
	held := filepath.Join(root, "blobs", "bbbb.incomplete")
	os.WriteFile(stale, []byte("x"), 0o644)
	os.WriteFile(held, []byte("x"), 0o644)
	unlock, ok := lockTry(filepath.Join(cache, ".locks", filepath.Base(root), "bbbb.lock"))
	if !ok {
		t.Fatal("couldn't take a lock")
	}
	hfDropStale(cache, m)
	unlock()
	if fileExists(stale) || !fileExists(held) {
		t.Errorf("stale part there: %v, held part there: %v", fileExists(stale), fileExists(held))
	}
}

// TestADownloadStoppedGoesOnFromWhereItWas: Stop keeps the part, and the next download
// asks only for the rest; one that stalls is asked again.
func TestADownloadStoppedGoesOnFromWhereItWas(t *testing.T) {
	h := newFakeHost(t)
	pointAt(t, h)
	body := filler(2<<20, 3)
	h.paths["/files/u2net.onnx"] = body
	h.slow = make(chan struct{})
	dst := filepath.Join(t.TempDir(), "u2net.onnx")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- fetchChecked(ctx, h.srv.URL+"/files/u2net.onnx", dst, int64(len(body)), sha256Hex(body), false, nil)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for partSize(dst+".incomplete", int64(len(body))) < int64(len(body)/2) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	if got := partSize(dst+".incomplete", int64(len(body))); got != int64(len(body)/2) {
		t.Fatalf("the part holds %d bytes", got)
	}
	// a stall: asked again, and the rest comes as a range
	dlStall = 300 * time.Millisecond
	var prog dlProgress
	prog.reset(int64(len(body)))
	if err := fetchChecked(context.Background(), h.srv.URL+"/files/u2net.onnx", dst, int64(len(body)), sha256Hex(body), false, &prog); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, body) || fileExists(dst+".incomplete") {
		t.Error("the file isn't whole")
	}
	if h.ranges.Load() < 1 {
		t.Error("it didn't go on from the part")
	}
	if done, total, _ := prog.get(); done != total {
		t.Errorf("progress %d of %d", done, total)
	}
	close(h.slow)
}

// ---------- the installs, with a stand-in uv ----------

const fakeUV = `#!/bin/sh
echo "$@" >> "$FAKE_UV_LOG"
for last; do :; done
case "$1" in
--version) echo "uv 0.13.5 (fake)";;
tool)
  [ "$2" = uninstall ] && { rm -f "$HOME/.local/bin/mflux-generate-z-image-turbo"; exit 0; }
  mkdir -p "$HOME/.local/bin"
  printf '#!/usr/bin/env python3\n' > "$HOME/.local/bin/mflux-generate-z-image-turbo"
  chmod 755 "$HOME/.local/bin/mflux-generate-z-image-turbo"
  [ -z "$FAKE_PIP_HANGS" ] || exec sleep 60;;
venv)
  mkdir -p "$last/bin"
  rm -f "$last/bin/python"
  printf '#!/bin/sh\nexec "%s" "$@"\n' "$FAKE_PY" > "$last/bin/python" # (a link named python to Apple's own opens a window that offers its developer tools)
  chmod 755 "$last/bin/python";;
pip)
  [ -n "$FAKE_PIP_FAILS" ] && { echo "error: no wheels for pymeshlab" >&2; exit 2; }
  [ -z "$FAKE_PIP_HANGS" ] || exec sleep 60;;
esac
exit 0
`

type installRig struct {
	app  *App
	host *fakeHost
	home string
	log  string
}

func newInstallRig(t *testing.T) *installRig {
	if assetToolsUnsupported() != "" {
		t.Skip("the installs are for Macs with Apple silicon")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 for the Heads' probes")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"HF_HUB_CACHE", "HUNYUAN3D_MAC_DIR", "U2NET_HOME", "MFLUX_BIN", "CHIMERA_PLUGINS", "CHIMERA3D_HOME"} {
		t.Setenv(k, "")
	}
	r := &installRig{home: home, log: filepath.Join(t.TempDir(), "uv.log")}
	t.Setenv("FAKE_UV_LOG", r.log)
	t.Setenv("FAKE_PY", py)
	r.host = newFakeHost(t)
	pointAt(t, r.host)
	oldZ, oldH, oldUS, oldUH := zimageModel, hunyuanModel, u2netSize, u2netSHA256
	t.Cleanup(func() { zimageModel, hunyuanModel, u2netSize, u2netSHA256 = oldZ, oldH, oldUS, oldUH })
	zimageModel = r.host.model("Tongyi-MAI/Z-Image-Turbo", "zrev", map[string][]byte{
		"model_index.json": []byte(`{"_class_name": "ZImagePipeline"}`),
		"transformer/diffusion_pytorch_model.safetensors": filler(400_000, 1),
		"text_encoder/model.safetensors":                  filler(300_000, 2),
		"vae/diffusion_pytorch_model.safetensors":         filler(100_000, 3),
		"tokenizer/tokenizer.json":                        []byte(`{"version": "1.0"}`),
	})
	hunyuanModel = r.host.model("tencent/Hunyuan3D-2.1", "hrev", map[string][]byte{
		"README.md":                          []byte("# Hunyuan3D 2.1\n"),
		"hunyuan3d-dit-v2-1/config.yaml":     []byte("model: {}\n"),
		"hunyuan3d-dit-v2-1/model.fp16.ckpt": filler(500_000, 4),
		"hunyuan3d-vae-v2-1/config.yaml":     []byte("vae: {}\n"),
		"hunyuan3d-vae-v2-1/model.fp16.ckpt": filler(200_000, 5),
	})
	u2net := filler(150_000, 6)
	u2netSize, u2netSHA256 = int64(len(u2net)), sha256Hex(u2net)
	r.host.paths["/danielgatis/rembg/releases/download/v0.0.0/u2net.onnx"] = u2net
	r.host.paths["/"+hyPortRepo+"/tar.gz/"+hyPortSHA] = tarGz(t, "hunyuan3d-2.1-mac-"+hyPortSHA, map[string]string{
		"paint.py": "# the port's paint\n", "backend.py": "# backend\n", "requirements_mac.txt": "torch\ntrimesh\n",
		"launch.sh": "#!/bin/sh\n", "weights/.gitkeep": "",
	}, nil)
	r.host.paths["/"+hyUpstreamRepo+"/tar.gz/"+hyUpstreamSHA] = tarGz(t, "Hunyuan3D-2.1-"+hyUpstreamSHA, map[string]string{
		"hy3dshape/hy3dshape/pipelines.py": "# the shape pipeline\n", "hy3dshape/hy3dshape/__init__.py": "",
		"../../../escaped.txt": "out of bounds",
	}, map[string]string{"hy3dshape/link-out": "/etc/hosts"})
	uv := filepath.Join(t.TempDir(), "uv")
	if err := os.WriteFile(uv, []byte(fakeUV), 0o755); err != nil {
		t.Fatal(err)
	}
	r.app = NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	r.app.tools.ext["python"] = ToolInfo{ID: "python", Name: "Python", Have: true, Path: py}
	r.app.assetTools.uvOverride = uv
	return r
}

func (r *installRig) view(id string) AssetToolView {
	for _, v := range r.app.assetTools.Views() {
		if v.ID == id {
			return v
		}
	}
	return AssetToolView{}
}

// waitFor waits for the tool to be in one of states.
func (r *installRig) waitFor(t *testing.T, id string, states ...string) AssetToolView {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		v := r.view(id)
		if slices.Contains(states, v.State) {
			return v
		}
		if time.Now().After(deadline) {
			b, _ := json.MarshalIndent(v, "", " ")
			t.Fatalf("%s never got to %v:\n%s", id, states, b)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestInstallingThePictureAnd3DTools: both tools install from nothing into a home folder
// (the second waiting for the first), the Heads' own probes pass after, and everything is
// where the Heads look: mflux as a uv tool, the picture model in the Hugging Face cache,
// the Mac port with its Python, packages, weights and rembg's model. A Head already there
// is kept as it is, and an archive's links and names outside it are left out.
func TestInstallingThePictureAnd3DTools(t *testing.T) {
	r := newInstallRig(t)
	p := r.app.assetToolPaths()
	// the person's own copy of the picture Head stays as it is
	mine := filepath.Join(r.app.dataDir, "plugins", "zimage-mac")
	os.MkdirAll(mine, 0o755)
	for _, f := range []string{"plugin.json", "run.py"} {
		b, _ := builtinHeads.ReadFile("builtin-heads/zimage-mac/" + f)
		os.WriteFile(filepath.Join(mine, f), b, 0o644)
	}
	os.WriteFile(filepath.Join(mine, "mine.txt"), []byte("mine"), 0o644)
	if _, err := r.app.tools.refreshPlugin(mine); err != nil { // as the scan finds it
		t.Fatal(err)
	}
	// a file in the port's folder already: the code is merged in around it
	os.MkdirAll(p.weights(), 0o755)
	os.WriteFile(filepath.Join(p.weights(), "notes.txt"), []byte("keep me"), 0o644)

	z, hy := r.view("zimage"), r.view("hunyuan3d")
	if z.State != "missing" || z.Needs != "mflux and the model (1 MB)" || hy.State != "missing" ||
		hy.Needs != "the Mac port's code, Python 3.11 and its packages, the shape model (1 MB), the background remover's model and its Head" {
		t.Fatalf("before: %+v / %+v", z, hy)
	}
	if rb := r.view("rembg"); rb.State != "missing" || rb.Needs != "the u2net model (1 MB)" {
		t.Errorf("the background remover before: %+v", rb)
	}
	if z.NeedGB < 1.2 || z.NeedGB > 1.4 || z.FreeGB <= 0 || z.SizeGB != 34 { // mflux's room and a tiny model
		t.Errorf("room: need %.1f, free %.1f, size %.0f", z.NeedGB, z.FreeGB, z.SizeGB)
	}
	if err := r.app.assetTools.Install("zimage"); err != nil {
		t.Fatal(err)
	}
	if err := r.app.assetTools.Install("hunyuan3d"); err != nil {
		t.Fatal(err)
	}
	if v := r.view("hunyuan3d"); v.State != "waiting" || v.Job == nil || v.Job.After != "Z-Image Turbo pictures" {
		if v.State != "running" && v.State != "ready" { // the first may be done already
			t.Errorf("the second while the first runs: %+v", v)
		}
	}
	zv := r.waitFor(t, "zimage", "ready", "failed")
	hv := r.waitFor(t, "hunyuan3d", "ready", "failed")
	if zv.State != "ready" || hv.State != "ready" {
		t.Fatalf("after: %+v / %+v", zv, hv)
	}
	if rb := r.view("rembg"); rb.State != "ready" { // the 3D install got it too
		t.Errorf("the background remover after the 3D install: %+v", rb)
	}
	if zv.Needs != "" || hv.Needs != "" || zv.Note != "" {
		t.Errorf("still needs %q / %q (%q)", zv.Needs, hv.Needs, zv.Note)
	}

	// what uv was asked
	logged, _ := os.ReadFile(r.log)
	for _, want := range []string{
		"tool install --managed-python --python 3.14 mflux==0.24.0",
		"venv --seed --managed-python --python 3.11 " + filepath.Join(p.port, "venv"),
		"pip install --python " + p.venvPython() + " -r " + filepath.Join(p.port, "requirements_mac.txt") + " -c " + filepath.Join(p.port, ".chimera-constraints.txt") + " torch torchvision",
	} {
		if !strings.Contains(string(logged), want) {
			t.Errorf("uv wasn't asked %q:\n%s", want, logged)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(p.port, ".chimera-constraints.txt")); string(b) != hunyuanConstraints || !strings.Contains(string(b), "torch==2.14.1") {
		t.Error("the constraints file isn't the pinned one")
	}
	if !p.packagesThere() {
		t.Error("the packages aren't marked as installed")
	}
	// the picture model, as huggingface_hub keeps it
	root := hfRepoDir(filepath.Join(r.home, ".cache", "huggingface", "hub"), "Tongyi-MAI/Z-Image-Turbo")
	if ref, _ := os.ReadFile(filepath.Join(root, "refs", "main")); string(ref) != "zrev" {
		t.Errorf("refs/main: %q", ref)
	}
	if !sizeIs(filepath.Join(root, "snapshots", "zrev", "transformer", "diffusion_pytorch_model.safetensors"), 400_000) {
		t.Error("the transformer isn't in the cache")
	}
	// the 3D tool's parts
	for _, f := range []string{"paint.py", "requirements_mac.txt", "Hunyuan3D-2.1/hy3dshape/hy3dshape/pipelines.py",
		"weights/Hunyuan3D-2.1/hunyuan3d-dit-v2-1/model.fp16.ckpt", "weights/Hunyuan3D-2.1/hunyuan3d-vae-v2-1/config.yaml", "weights/Hunyuan3D-2.1/notes.txt"} {
		if !fileExists(filepath.Join(p.port, filepath.FromSlash(f))) {
			t.Errorf("%s isn't there", f)
		}
	}
	if fileExists(filepath.Join(p.port, "Hunyuan3D-2.1", "hy3dshape", "link-out")) || fileExists(filepath.Join(r.home, "escaped.txt")) ||
		fileExists(filepath.Join(p.port, "escaped.txt")) || fileExists(filepath.Join(p.port, "pax_global_header")) {
		t.Error("an archive's link or a name outside it got through")
	}
	if left, _ := filepath.Glob(filepath.Join(r.home, "chimera-tools", "*.partial")); len(left) > 0 {
		t.Errorf("left over: %v", left)
	}
	if !sizeIs(p.u2net, u2netSize) {
		t.Error("rembg's model isn't there")
	}
	// the Heads: the person's own kept, the 3D one added
	if !fileExists(filepath.Join(mine, "mine.txt")) {
		t.Error("the picture Head that was there was replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(r.app.dataDir, "plugins", "hunyuan3d-mac", "job.py")); len(b) == 0 {
		t.Error("the 3D Head wasn't added")
	}
	for _, id := range []string{"zimage-mac", "hunyuan3d-mac"} {
		if pl := r.app.tools.Plugin(id); pl == nil || !pl.Probe.Have {
			t.Errorf("%s isn't ready: %+v", id, pl)
		}
	}
	// Chimera starting again: the Heads are there but not looked at yet
	b := NewApp(r.app.dataDir, 0, 0, "http://127.0.0.1:1")
	for _, v := range b.assetTools.Views() {
		want := map[string]string{"zimage": "checking", "hunyuan3d": "checking", "rembg": "ready"}[v.ID]
		if want == "" {
			want = "missing"
		}
		if v.State != want || (v.Needs != "") != (want == "missing") {
			t.Errorf("just started, %s: %s (%q), want %s", v.ID, v.State, v.Needs, want)
		}
	}
	// again: nothing to do, and it says so quickly
	gets := r.host.gets.Load()
	if err := r.app.assetTools.Install("hunyuan3d"); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, "hunyuan3d", "ready")
	if r.host.gets.Load() != gets {
		t.Error("a second install downloaded again")
	}
}

// TestAnInstallThatStopsOrFails: Stop keeps what was downloaded and the next install goes
// on from it; a failing step says what failed; one with too little room doesn't start.
func TestAnInstallThatStopsOrFails(t *testing.T) {
	r := newInstallRig(t)
	r.host.slow = make(chan struct{})
	if err := r.app.assetTools.Install("zimage"); err != nil {
		t.Fatal(err)
	}
	root := hfRepoDir(filepath.Join(r.home, ".cache", "huggingface", "hub"), "Tongyi-MAI/Z-Image-Turbo")
	deadline := time.Now().Add(20 * time.Second)
	for {
		parts, _ := filepath.Glob(filepath.Join(root, "blobs", "*.incomplete"))
		if len(parts) > 0 {
			if v := r.view("zimage"); v.Job != nil && v.Job.Done > 0 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no download started: %+v", r.view("zimage"))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if v := r.view("zimage"); v.State != "running" || !strings.Contains(v.Job.Phase, "Downloading Z-Image Turbo") || v.Job.Total != zimageModel.size() {
		t.Errorf("while downloading: %+v", v.Job)
	}
	r.app.assetTools.Stop("zimage")
	if v := r.waitFor(t, "zimage", "stopped"); v.Needs == "" {
		t.Errorf("stopped: %+v", v)
	}
	if parts, _ := filepath.Glob(filepath.Join(root, "blobs", "*.incomplete")); len(parts) == 0 {
		t.Error("Stop threw the parts away")
	}
	close(r.host.slow)
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()
	if err := r.app.assetTools.Install("zimage"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "zimage", "ready", "failed"); v.State != "ready" {
		t.Fatalf("after going on: %+v", v)
	}
	if r.host.ranges.Load() == 0 {
		t.Error("it didn't go on from the parts")
	}

	// a step that fails says which
	t.Setenv("FAKE_PIP_FAILS", "1")
	if err := r.app.assetTools.Install("hunyuan3d"); err != nil {
		t.Fatal(err)
	}
	v := r.waitFor(t, "hunyuan3d", "failed")
	if !strings.Contains(v.Note, "its Python packages didn't install") || !strings.Contains(v.Note, "no wheels for pymeshlab") {
		t.Errorf("failed: %q", v.Note)
	}

	// too little room
	old := freeSpace
	freeSpace = func(string) int64 { return 1_500_000_000 }
	defer func() { freeSpace = old }()
	t.Setenv("FAKE_PIP_FAILS", "")
	err := r.app.assetTools.Install("hunyuan3d")
	if err == nil || !strings.Contains(err.Error(), "needs about") || !strings.Contains(err.Error(), "it has 1.5 GB") {
		t.Errorf("no room: %v", err)
	}
}

// stopsAsPackagesGoIn installs a tool, stops it as its packages go into its Python, and installs it again; it gives what uv
// was asked for that second time.
func (r *installRig) stopsAsPackagesGoIn(t *testing.T, id, step string) string {
	t.Helper()
	t.Setenv("FAKE_PIP_HANGS", "1")
	if err := r.app.assetTools.Install(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, step, func() bool {
		b, _ := os.ReadFile(r.log)
		return strings.Contains(string(b), step)
	})
	time.Sleep(50 * time.Millisecond) // its Python has been written
	r.app.assetTools.Stop(id)
	if v := r.waitFor(t, id, "stopped", "ready", "failed"); v.State != "stopped" || v.Needs == "" {
		t.Fatalf("%s, stopped: %+v", id, v)
	}
	os.Remove(r.log)
	t.Setenv("FAKE_PIP_HANGS", "")
	if err := r.app.assetTools.Install(id); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, id, "ready", "failed"); v.State != "ready" {
		t.Fatalf("%s, once more: %+v", id, v)
	}
	b, _ := os.ReadFile(r.log)
	return string(b)
}

// Packages go into a Python one by one, each with its name first. uv takes one that came by name only for installed, so
// after a Stop in the middle of that its Python is made anew.
func TestAStopAsPackagesGoInIsMended(t *testing.T) {
	r := newInstallRig(t)
	if got := r.stopsAsPackagesGoIn(t, "zimage", "tool install"); !strings.HasPrefix(got, "tool uninstall mflux\ntool install ") {
		t.Errorf("mflux: uv was asked for\n%s", got)
	}
	// Here only the first of its code's files had come into place, too, when something ended the install before.
	port := filepath.Join(r.home, "chimera-tools", "hunyuan3d-2.1-mac")
	if err := errors.Join(os.MkdirAll(port, 0o755), os.WriteFile(filepath.Join(port, "paint.py"), nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	got := r.stopsAsPackagesGoIn(t, "hunyuan3d", "pip install")
	if !strings.Contains(got, " --clear "+filepath.Join(port, "venv")+"\n") {
		t.Errorf("Hunyuan3D: uv was asked for\n%s", got)
	}
	if fileExists(packagesHalf(port)) {
		t.Error("a finished install counts as half of one")
	}
}

// What an install that failed says: words, when there's no internet or no room; else what went wrong.
func TestAnInstallWithoutInternetOrRoomSaysSo(t *testing.T) {
	down := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "codeload.github.com", IsNotFound: true}}
	const noNet = " can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has."
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("Chimera3D: %w", &url.Error{Op: "Get", URL: "https://codeload.github.com/a/b/tar.gz/c", Err: down}), "GitHub" + noNet},
		{fmt.Errorf("it couldn't be downloaded: %w", down), "What it downloads from" + noNet},
		{io.ErrUnexpectedEOF, "What it downloads from" + noNet},
		{errors.New("its Python packages didn't install: uv pip: exit status 2: error: Failed to fetch: `https://pypi.org/simple/numpy/`\n  Caused by: client error (Connect)\n  Caused by: dns error: failed to lookup address information"), "What it downloads from" + noNet},
		{&os.PathError{Op: "write", Path: "/Users/alex/x.incomplete", Err: syscall.ENOSPC}, "The disk is full. Make some room and try again: it goes on from what it has."},
		{&url.Error{Op: "Get", URL: "https://github.com/a", Err: &tls.CertificateVerificationError{Err: errors.New("x509: certificate has expired or is not yet valid")}}, ""},
		{errors.New("github.com said 404 Not Found"), ""},
	} {
		if got := fetchWords(c.err); got != c.want {
			t.Errorf("%v\nis said as %q, want %q", c.err, got, c.want)
		}
	}
}

// TestTheBackgroundRemoverInstallsAlone: rembg's model has a button of its own (the
// person's ask): it downloads only that, needs no uv and adds no Head.
func TestTheBackgroundRemoverInstallsAlone(t *testing.T) {
	r := newInstallRig(t)
	if err := r.app.assetTools.Install("rembg"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "rembg", "ready", "failed"); v.State != "ready" || v.Needs != "" {
		t.Fatalf("after: %+v", v)
	}
	p := r.app.assetToolPaths()
	if !sizeIs(p.u2net, u2netSize) {
		t.Error("the model isn't there")
	}
	if b, _ := os.ReadFile(r.log); len(b) > 0 {
		t.Errorf("uv was asked: %s", b)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.app.dataDir, "plugins")); len(entries) > 0 {
		t.Errorf("a Head was added: %v", entries)
	}
	if v := r.view("hunyuan3d"); strings.Contains(v.Needs, "background remover") {
		t.Errorf("the 3D tool still asks for it: %q", v.Needs)
	}
}

// TestChimeraFetchesItsOwnUV: uv comes from its release, checked, once.
func TestChimeraFetchesItsOwnUV(t *testing.T) {
	if assetToolsUnsupported() != "" {
		t.Skip("Macs with Apple silicon only")
	}
	h := newFakeHost(t)
	pointAt(t, h)
	tgz := tarGz(t, "uv-aarch64-apple-darwin", map[string]string{
		"uv": "#!/bin/sh\necho 'uv " + uvVersion + " (fake)'\n", "uvx": "#!/bin/sh\n", "README.md": "not wanted",
	}, nil)
	h.paths["/astral-sh/uv/releases/download/"+uvVersion+"/uv-aarch64-apple-darwin.tar.gz"] = tgz
	oldSize, oldSum := uvTarSize, uvTarSHA256
	defer func() { uvTarSize, uvTarSHA256 = oldSize, oldSum }()
	uvTarSize, uvTarSHA256 = int64(len(tgz)), sha256Hex(tgz)
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	at := NewAssetTools(a)
	p := a.assetToolPaths()
	got, err := at.uvPath(context.Background(), p, &assetJobRun{})
	if err != nil || got != p.uv {
		t.Fatalf("uv: %q, %v", got, err)
	}
	if st, err := os.Stat(p.uv); err != nil || st.Mode()&0o111 == 0 || fileExists(filepath.Join(filepath.Dir(p.uv), "README.md")) {
		t.Errorf("uv isn't there as a program (%v), or more came with it", err)
	}
	gets := h.gets.Load()
	if _, err := at.uvPath(context.Background(), p, &assetJobRun{}); err != nil || h.gets.Load() != gets {
		t.Errorf("a second time fetched it again (%v)", err)
	}
	// Wanted by an install and by a chat's script in the same moment, it's fetched once.
	os.Remove(p.uv)
	h.mu.Lock()
	h.slow = make(chan struct{})
	h.mu.Unlock()
	gets = h.gets.Load()
	both := make(chan error, 2)
	fetch := func() {
		_, err := at.uvPath(context.Background(), p, &assetJobRun{})
		both <- err
	}
	go fetch()
	part := filepath.Join(filepath.Dir(p.uv), "uv-aarch64-apple-darwin.tar.gz.incomplete")
	for end := time.Now().Add(20 * time.Second); partSize(part, uvTarSize) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	go fetch()
	time.Sleep(300 * time.Millisecond)
	called, stop := context.WithCancel(context.Background())
	stop()
	if _, err := at.uvPath(called, p, &assetJobRun{}); !errors.Is(err, context.Canceled) {
		t.Errorf("one that was stopped waited for it: %v", err)
	}
	h.mu.Lock()
	close(h.slow)
	h.slow = nil
	h.mu.Unlock()
	if one, two := <-both, <-both; one != nil || two != nil || h.gets.Load() != gets+2 { // its first half, then the rest
		t.Errorf("both at once: %v, %v, asked %d times", one, two, h.gets.Load()-gets)
	}
	// one that doesn't match its published hash isn't used
	os.Remove(p.uv)
	uvTarSHA256 = sha256Hex([]byte("another"))
	if _, err := at.uvPath(context.Background(), p, &assetJobRun{}); err == nil || !strings.Contains(err.Error(), "different from the published file") {
		t.Errorf("a wrong uv: %v", err)
	}
}

// TestAssetToolRoutes: the list, and installs or stops of tools there aren't.
func TestAssetToolRoutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CHIMERA_CHROME", os.Args[0]) // a browser of the person's own
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	h := a.routes()
	do := func(method, path string, chimera bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Host = "127.0.0.1:7470"
		if chimera {
			req.Header.Set("X-Chimera", "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	w := do("GET", "/api/asset-tools", false)
	var list []AssetToolView
	var ids []string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	for _, v := range list {
		if v.ID != dustSpec.ID && v.ID != "edit" && v.ID != "songs" { // there only once they've been tried (asset_tools_dust_test.go, asset_tools_songs_test.go)
			ids = append(ids, v.ID)
		}
	}
	want := "zimage hunyuan3d trellis rig scenes blender chimera3d rembg"
	if ownChromeUnsupported() == "" { // whatever browser is there (asset_tools_chrome_test.go)
		want += " chrome"
	}
	if strings.Join(ids, " ") != want {
		t.Fatalf("list: %v", ids)
	}
	if w := do("POST", "/api/asset-tools/houdini/install", true); w.Code != 400 || !strings.Contains(w.Body.String(), "no tool called") {
		t.Errorf("unknown install: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/api/asset-tools/houdini/stop", true); w.Code != 404 {
		t.Errorf("unknown stop: %d", w.Code)
	}
	if w := do("POST", "/api/asset-tools/zimage/install", false); w.Code != 403 {
		t.Errorf("without X-Chimera: %d", w.Code)
	}
	var st struct {
		AssetTools []AssetToolView `json:"asset_tools"`
	}
	if w := do("GET", "/api/state", false); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || len(st.AssetTools) != len(list) {
		t.Errorf("the state lacks them: %d", w.Code)
	}
}

// TestTheModelsPageShowsTheTools: the page's part, checked with Node when there is one
// (testdata/web_asset_tools_test.js).
func TestTheModelsPageShowsTheTools(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_asset_tools_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// ---------- a Windows PC's route, tried here with stand-ins ----------

// fakeUVWin is uv on a pretend PC: a venv gets Scripts/python.exe, which answers the CUDA
// question with $FAKE_CUDA_JSON and runs the real Python for anything else.
const fakeUVWin = `#!/bin/sh
echo "$@" >> "$FAKE_UV_LOG"
for last; do :; done
case "$1" in
--version) echo "uv 0.13.5 (fake)";;
venv)
  mkdir -p "$last/Scripts"
  printf '#!/bin/sh\ncase "$*" in *torch.cuda*) echo "$FAKE_CUDA_JSON";; *) exec "$FAKE_PY" "$@";; esac\n' > "$last/Scripts/python.exe"
  chmod 755 "$last/Scripts/python.exe";;
pip) [ -n "$FAKE_PIP_FAILS" ] && { echo "error: no wheels" >&2; exit 2; };;
esac
exit 0
`

const fakeCUDA = `{"cuda": true, "name": "Stand-in RTX 3080 Ti Laptop GPU", "vram": 17179869184, "torch": "2.14.1+cu126"}`

// newWindowsRig is newInstallRig on a pretend Windows PC.
func newWindowsRig(t *testing.T) *installRig {
	r := newInstallRig(t)
	old := assetPlatform
	assetPlatform = "windows/amd64"
	t.Cleanup(func() { assetPlatform = old })
	oldIdx := torchIndexWin
	torchIndexWin = r.host.srv.URL + "/whl/cu126"
	t.Cleanup(func() { torchIndexWin = oldIdx })
	t.Setenv("ZIMAGE_WIN_DIR", "")
	t.Setenv("HUNYUAN3D_WIN_DIR", "")
	t.Setenv("FAKE_CUDA_JSON", fakeCUDA)
	if err := os.WriteFile(r.app.assetTools.uvOverride, []byte(fakeUVWin), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

// TestInstallingOnAWindowsPC: on a PC each tool gets a Python of its own (uv's 3.11, PyTorch
// first from PyTorch's CUDA index, then the rest from its pinned list), the card is asked
// about, the models go into the tool's folder as plain files, the Windows Heads are added
// and their probes pass; on a real PC the Heads then wait for the person's OK.
func TestInstallingOnAWindowsPC(t *testing.T) {
	r := newWindowsRig(t)
	p := r.app.assetToolPaths()
	if p.zimageWin != filepath.Join(r.home, "chimera-tools", "zimage-win") || filepath.Base(p.uv) != "uv.exe" {
		t.Fatalf("paths: %+v", p)
	}
	z, hy := r.view("zimage"), r.view("hunyuan3d")
	if z.State != "missing" || z.Needs != "Python 3.11 with PyTorch for CUDA and diffusers, the model (1 MB) and its Head" || z.SizeGB != 40 ||
		hy.Needs != "Tencent's Hunyuan3D 2.1 code, Python 3.11 with PyTorch for CUDA and its packages, the shape model (1 MB), the background remover's model and its Head" {
		t.Fatalf("before: %+v / %+v", z, hy)
	}
	for _, id := range []string{"zimage", "hunyuan3d"} {
		if err := r.app.assetTools.Install(id); err != nil {
			t.Fatal(err)
		}
	}
	zv := r.waitFor(t, "zimage", "ready", "failed")
	hv := r.waitFor(t, "hunyuan3d", "ready", "failed")
	if zv.State != "ready" || hv.State != "ready" {
		t.Fatalf("after: %+v / %+v", zv, hv)
	}
	logged, _ := os.ReadFile(r.log)
	for _, dir := range []string{p.zimageWin, p.hunyuanWin} {
		py := filepath.Join(dir, "venv", "Scripts", "python.exe")
		for _, want := range []string{
			"venv --seed --managed-python --python 3.11 " + filepath.Join(dir, "venv"),
			"pip install --python " + py + " --index-url " + torchIndexWin + " torch==2.14.1+cu126 torchvision==0.29.1+cu126",
			"pip install --python " + py + " -r " + filepath.Join(dir, ".chimera-requirements.txt"),
		} {
			if !strings.Contains(string(logged), want) {
				t.Errorf("uv wasn't asked %q:\n%s", want, logged)
			}
		}
		var g cudaFacts
		if b, err := os.ReadFile(filepath.Join(dir, "venv", ".chimera-cuda.json")); err != nil || json.Unmarshal(b, &g) != nil || !g.CUDA || g.Name == "" {
			t.Errorf("%s: what the card said isn't kept: %v", dir, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(p.zimageWin, ".chimera-requirements.txt")); string(b) != zimageWinLock || !strings.Contains(string(b), "diffusers==0.42.1") {
		t.Error("the picture tool's list isn't its pinned one")
	}
	if b, _ := os.ReadFile(filepath.Join(p.hunyuanWin, ".chimera-requirements.txt")); string(b) != hunyuanWinLock || !strings.Contains(string(b), "transformers==4.57.6") {
		t.Error("the 3D tool's list isn't its pinned one")
	}
	if strings.Contains(zimageWinLock, "torch==") || strings.Contains(hunyuanWinLock, "torch==") {
		t.Error("a pinned list names PyTorch, which would come from the package index without CUDA")
	}
	// the models as plain files, the code, rembg's model
	st, err := os.Lstat(filepath.Join(p.zimageWin, "model", "transformer", "diffusion_pytorch_model.safetensors"))
	if err != nil || !st.Mode().IsRegular() || st.Size() != 400_000 {
		t.Errorf("the picture model isn't there as a plain file: %v", err)
	}
	for _, f := range []string{"Hunyuan3D-2.1/hy3dshape/hy3dshape/pipelines.py", "weights/Hunyuan3D-2.1/hunyuan3d-dit-v2-1/model.fp16.ckpt", "weights/Hunyuan3D-2.1/hunyuan3d-vae-v2-1/config.yaml"} {
		if !fileExists(filepath.Join(p.hunyuanWin, filepath.FromSlash(f))) {
			t.Errorf("%s isn't there", f)
		}
	}
	if !sizeIs(p.u2net, u2netSize) {
		t.Error("rembg's model isn't there")
	}
	for _, id := range []string{"zimage-win", "hunyuan3d-win"} {
		if pl := r.app.tools.Plugin(id); pl == nil || !pl.Probe.Have {
			t.Errorf("%s isn't ready: %+v", id, pl)
		}
	}
	// a real PC: the Heads wait for "Run Heads without a sandbox"
	r.app.tools.mu.Lock()
	r.app.tools.plugins["zimage-win"].Err = noSandboxNote()
	r.app.tools.mu.Unlock()
	if v := r.view("zimage"); v.State != "allow" || v.Note != allowHeadsNote() || v.Needs != "" {
		t.Errorf("waiting for the OK: %+v", v)
	}
	// again: nothing to download or install
	gets, before := r.host.gets.Load(), len(logged)
	if err := r.app.assetTools.Install("hunyuan3d"); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, "hunyuan3d", "ready")
	if after, _ := os.ReadFile(r.log); r.host.gets.Load() != gets || len(after) != before {
		t.Error("a second install did it again")
	}
}

// TestAWindowsPCWhoseCardPyTorchCantSee: the install stops and says to update the driver;
// the Python isn't counted as done, so the next install asks again.
func TestAWindowsPCWhoseCardPyTorchCantSee(t *testing.T) {
	r := newWindowsRig(t)
	t.Setenv("FAKE_CUDA_JSON", `{"cuda": false, "torch": "2.14.1+cu126", "why": "torch 2.14.1+cu126, built for CUDA 12.6, finds no CUDA device"}`)
	if err := r.app.assetTools.Install("zimage"); err != nil {
		t.Fatal(err)
	}
	v := r.waitFor(t, "zimage", "failed")
	if !strings.Contains(v.Note, "can't use an NVIDIA card here (torch 2.14.1+cu126, built for CUDA 12.6, finds no CUDA device)") || !strings.Contains(v.Note, "Update the NVIDIA driver") {
		t.Errorf("no card: %q", v.Note)
	}
	if !strings.Contains(v.Needs, "Python 3.11 with PyTorch for CUDA") {
		t.Errorf("the Python counts as done: %q", v.Needs)
	}
}

// TestChimeraFetchesItsOwnUVOnWindows: uv.exe from its Windows zip, checked.
func TestChimeraFetchesItsOwnUVOnWindows(t *testing.T) {
	if assetToolsUnsupported() != "" {
		t.Skip("Macs with Apple silicon only")
	}
	h := newFakeHost(t)
	pointAt(t, h)
	old := assetPlatform
	assetPlatform = "windows/amd64"
	defer func() { assetPlatform = old }()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"uv.exe": "#!/bin/sh\necho 'uv " + uvVersion + " (fake)'\n", "uvx.exe": "#!/bin/sh\n", "uvw.exe": "#!/bin/sh\n"} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	h.paths["/astral-sh/uv/releases/download/"+uvVersion+"/uv-x86_64-pc-windows-msvc.zip"] = buf.Bytes()
	oldSize, oldSum := uvZipSize, uvZipSHA256
	defer func() { uvZipSize, uvZipSHA256 = oldSize, oldSum }()
	uvZipSize, uvZipSHA256 = int64(buf.Len()), sha256Hex(buf.Bytes())
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	at := NewAssetTools(a)
	p := a.assetToolPaths()
	got, err := at.uvPath(context.Background(), p, &assetJobRun{})
	if err != nil || got != p.uv || filepath.Base(got) != "uv.exe" {
		t.Fatalf("uv: %q, %v", got, err)
	}
	if fileExists(filepath.Join(filepath.Dir(p.uv), "uvw.exe")) || !fileExists(filepath.Join(filepath.Dir(p.uv), "uvx.exe")) {
		t.Error("the wrong files came out of the zip")
	}
}

// TestChimerasOwnHeadsAreKeptUpToDate: a Head Chimera installed, unchanged since, is
// replaced when Chimera carries a newer one; one the person changed, or their own copy, isn't.
func TestChimerasOwnHeadsAreKeptUpToDate(t *testing.T) {
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	dir, err := a.installBuiltinHead("zimage-win")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := builtinHeads.ReadFile("builtin-heads/zimage-win/run.py")
	if got, _ := os.ReadFile(filepath.Join(dir, "run.py")); !bytes.Equal(got, want) || a.builtinHeadsRecord()["zimage-win"] != embeddedHeadSum("zimage-win") {
		t.Fatal("not installed and recorded")
	}
	// an older Chimera's copy, as it put it there: brought up to date
	os.WriteFile(filepath.Join(dir, "run.py"), []byte("# the old one\n"), 0o644)
	rec := a.builtinHeadsRecord()
	rec["zimage-win"] = dirHeadSum(dir)
	a.saveBuiltinHeadsRecord(rec)
	NewAssetTools(a).UpdateHeads()
	if got, _ := os.ReadFile(filepath.Join(dir, "run.py")); !bytes.Equal(got, want) {
		t.Error("Chimera's own older copy wasn't brought up to date")
	}
	// one the person changed since: left alone
	os.WriteFile(filepath.Join(dir, "run.py"), []byte("# mine now\n"), 0o644)
	if _, err := a.installBuiltinHead("zimage-win"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(got) != "# mine now\n" {
		t.Error("a changed copy was replaced")
	}
	// the person's own copy that Chimera never put there: left alone
	own := filepath.Join(a.dataDir, "plugins", "hunyuan3d-win")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "plugin.json"), []byte(`{"id": "hunyuan3d-win"}`), 0o644)
	if _, err := a.installBuiltinHead("hunyuan3d-win"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "plugin.json")); string(b) != `{"id": "hunyuan3d-win"}` || fileExists(filepath.Join(own, "run.py")) {
		t.Error("someone's own Head was replaced")
	}
	// hidden files and caches don't count as changes
	os.WriteFile(filepath.Join(dir, "run.py"), want, 0o644)
	os.MkdirAll(filepath.Join(dir, "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(dir, "__pycache__", "run.cpython-311.pyc"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), 0o644)
	if dirHeadSum(dir) != embeddedHeadSum("zimage-win") {
		t.Error("a cache or a hidden file counted as a change")
	}
}

// A Head's folder isn't replaced under a run of it: the run finds the files it began with to its end, and a newer copy
// goes in after it. An install waits for that, and says so.
func TestAHeadAtWorkIsBroughtUpToDateAfterIt(t *testing.T) {
	r := newInstallRig(t)
	if !canSandbox() {
		t.Skip("runs a Head")
	}
	defer func(d time.Duration) { headAgain = d }(headAgain)
	headAgain = 100 * time.Millisecond
	a := r.app
	dir := filepath.Join(a.dataDir, "plugins", "zimage-mac")
	older := func() { // a copy as an older Chimera put it there, whose run takes until it's told to go on
		t.Helper()
		os.RemoveAll(dir)
		os.MkdirAll(dir, 0o755)
		for name, body := range map[string]string{
			"plugin.json": `{"chimera_plugin": 1, "id": "zimage-mac", "name": "Pictures", "version": "0.0.1", "summary": "draws", "accepts": ["image/png"],
				"optional_input": true, "produces": ["image/png"], "entry": "run.py", "interpreter": "python3", "timeout_s": 60}`,
			"words.txt": "the older one's words",
			"run.py": `
import json, os, sys, time
if "--probe" in sys.argv:
    print(json.dumps({"have": True}))
    sys.exit(0)
sys.stderr.write(json.dumps({"event": "progress", "message": "at work"}) + "\n")
sys.stderr.flush()
while not os.path.exists(os.path.join(os.environ["CHIMERA_CACHE"], "go on")):
    time.sleep(0.02)
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "words.txt")) as f:
    print(json.dumps({"ok": True, "summary": f.read()}))
`} {
			os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
		}
		a.saveBuiltinHeadsRecord(map[string]string{"zimage-mac": dirHeadSum(dir)})
		a.tools.scan()
	}
	goOn := filepath.Join(a.dataDir, "plugin-cache", "zimage-mac", "go on")
	begin := func() chan pluginRunResult {
		os.Remove(goOn)
		at, done := make(chan bool, 1), make(chan pluginRunResult, 1)
		go func() {
			done <- a.runPlugin(context.Background(), "s1", "zimage-mac", []byte(`{"request": "a fox"}`), func(s string, _ float64) { at <- true })
		}()
		select {
		case <-at:
		case res := <-done:
			t.Fatalf("the run ended at once: %+v", res)
		}
		return done
	}
	finish := func(done chan pluginRunResult) {
		t.Helper()
		os.WriteFile(goOn, nil, 0o644)
		if res := <-done; !res.OK || res.Summary != "the older one's words" {
			t.Errorf("the run lost its own files: %+v", res)
		}
	}
	older()
	done := begin()
	a.assetTools.UpdateHeads()
	time.Sleep(3 * headAgain)
	if !fileExists(filepath.Join(dir, "words.txt")) {
		t.Error("its folder was replaced in the middle of its run")
	}
	finish(done)
	for end := time.Now().Add(20 * time.Second); a.tools.Plugin("zimage-mac").Manifest.Version == "0.0.1"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it was never brought up to date")
		}
	}
	if dirHeadSum(dir) != embeddedHeadSum("zimage-mac") {
		t.Error("brought up to date it isn't the one Chimera carries")
	}

	// Installed again, its row says what it waits for, and Stop ends the wait.
	older()
	done = begin()
	installs := func() string { // what the row says once the install is that far
		t.Helper()
		if err := a.assetTools.Install("zimage"); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			v := r.view("zimage")
			if v.Job == nil || v.Job.State != "running" || strings.HasPrefix(v.Job.Phase, "Waiting for the job") || time.Now().After(end) {
				return fmt.Sprintf("%s, %+v", v.State, v.Job)
			}
		}
	}
	if said := installs(); !strings.Contains(said, "Waiting for the job its Head is at now") {
		t.Errorf("the row says %s", said)
	}
	a.assetTools.Stop("zimage")
	r.waitFor(t, "zimage", "stopped", "ready")
	installs()
	if !fileExists(filepath.Join(dir, "words.txt")) {
		t.Error("an install replaced its folder in the middle of its run")
	}
	finish(done)
	if v := r.waitFor(t, "zimage", "ready", "failed"); v.State != "ready" || dirHeadSum(dir) != embeddedHeadSum("zimage-mac") {
		t.Errorf("after the run: %+v", v)
	}
}

// A Chimera that ended in the middle of replacing one of its own Heads, between one move and the other, finds the copy that
// was there when it starts again, and brings it up to date. What such an end leaves is no Head, and goes.
func TestAHeadCutOffAsItWasReplacedIsBack(t *testing.T) {
	a := &App{dataDir: t.TempDir(), subs: map[chan struct{}]struct{}{}}
	dir, err := a.installBuiltinHead("zimage-win")
	if err != nil {
		t.Fatal(err)
	}
	plugins := filepath.Dir(dir)
	os.WriteFile(filepath.Join(dir, "run.py"), []byte("# the old one\n"), 0o644)
	a.saveBuiltinHeadsRecord(map[string]string{"zimage-win": dirHeadSum(dir)})
	leave := func(name string) { // what's being put there, or was
		os.MkdirAll(filepath.Join(plugins, name), 0o755)
		os.WriteFile(filepath.Join(plugins, name, "plugin.json"), []byte(`{"id": "zimage-win"}`), 0o644)
	}
	os.Rename(dir, filepath.Join(plugins, ".zimage-win.old"))
	leave(".zimage-win.new")
	if got := pluginDirs(a.dataDir); len(got) > 0 {
		t.Errorf("half a Head is taken for one: %v", got)
	}
	installBuiltinHeads(a.dataDir) // Chimera starts
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(b) != "# the old one\n" {
		t.Fatalf("the copy that was there isn't back: %q", b)
	}
	NewAssetTools(a).UpdateHeads()
	if dirHeadSum(dir) != embeddedHeadSum("zimage-win") {
		t.Error("it wasn't brought up to date")
	}
	// The new one was in its place already; and what an older Chimera left, whose names weren't hidden.
	for _, left := range []string{".zimage-win.old", ".zimage-win.new", "zimage-win.partial", "hunyuan3d-win.partial"} {
		leave(left)
	}
	installBuiltinHeads(a.dataDir)
	left, _ := os.ReadDir(plugins)
	if len(left) != 2 || left[0].Name() != ".chimera-heads.json" || left[1].Name() != "zimage-win" || dirHeadSum(dir) != embeddedHeadSum("zimage-win") {
		t.Errorf("the heads folder: %v", left)
	}
	// A new one that can't go there leaves the one that's there.
	if err := putFolder(filepath.Join(plugins, "nothing"), dir); err == nil || dirHeadSum(dir) != embeddedHeadSum("zimage-win") {
		t.Errorf("after one that couldn't be put there (%v) the Head isn't whole", err)
	}

	// Mixxer's is one the person deleted when it's gone, so it has to be back before that's looked at.
	was := builtinHeadsWanted["mixxer"]
	builtinHeadsWanted["mixxer"] = func() (bool, string) { return true, "" }
	defer func() { builtinHeadsWanted["mixxer"] = was }()
	installBuiltinHeads(a.dataDir)
	mixxer := filepath.Join(plugins, "mixxer")
	os.Rename(mixxer, filepath.Join(plugins, ".mixxer.old"))
	if installBuiltinHeads(a.dataDir); !fileExists(filepath.Join(mixxer, "run.py")) || len(loadHeadsState(a.dataDir).Removed) > 0 {
		t.Error("Mixxer's Head, cut off as it was replaced, counts as deleted")
	}
}

// A disk in use has a little more or less room at every look. The page isn't told of that: its whole
// state would go to it again each time, for a figure that shows the same.
func TestTheRoomOnADiskIsToldAsItsShown(t *testing.T) {
	for _, c := range []struct{ last, free, want int64 }{
		{0, 268_253_495_296, 268_000_000_000},
		{268_000_000_000, 268_757_599_488, 268_000_000_000},
		{268_000_000_000, 267_300_000_000, 268_000_000_000},
		{268_000_000_000, 269_100_000_000, 269_000_000_000},
		{36_000_000_000, 36_070_000_000, 36_000_000_000},
		{36_000_000_000, 35_840_000_000, 35_800_000_000},
		{100_000_000_000, 99_960_000_000, 100_000_000_000},
		{900_000_000, 899_400_000, 900_000_000},
		{900_000_000, 850_700_000, 851_000_000},
		{0, 0, 0},
	} {
		if got := freeAsShown(c.last, c.free); got != c.want {
			t.Errorf("%d after %d: told %d, want %d", c.free, c.last, got, c.want)
		}
	}
	t.Setenv("HOME", t.TempDir()) // where nothing is installed, so every tool says how much room there is
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	was := freeSpace(homeDir()) - 5e5 // as it was a moment ago
	if was < 1e9 {
		t.Skip("no room here to tell of")
	}
	a.assetTools.freeShown = was
	told := 0
	for _, v := range a.assetTools.Views() {
		if v.FreeGB == 0 {
			continue // it can't be installed here
		}
		if told++; v.FreeGB != freeShown(float64(was)/1e9, v.NeedGB) {
			t.Errorf("half a megabyte more is told: %s has %v GB, a moment ago %v", v.ID, v.FreeGB, freeShown(float64(was)/1e9, v.NeedGB))
		}
	}
	if told == 0 {
		t.Skip("no tool can be installed here")
	}
}
