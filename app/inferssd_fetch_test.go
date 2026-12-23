//go:build !windows

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// madeUpPackage is a stand-in for the makers' package for Windows, laid out as theirs is.
func madeUpPackage(t *testing.T, top, program string) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range [][2]string{{"bin/inferssd.exe", program}, {"bin/inferssd-server.exe", "#!/bin/sh\necho no\n"},
		{"engine-resources.json", "{}"}, {"licenses/LICENSE", "made up"}, {"python/Lib/some thing.py", strings.Repeat("x = 1\n", 400_000)}} {
		h := &zip.FileHeader{Name: top + "/" + f[0], Method: zip.Store}
		h.SetMode(0o755)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f[1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b.Bytes())
	return b.Bytes(), hex.EncodeToString(sum[:])
}

// On Windows nothing comes with Chimera, and nobody has run this there: the makers' package is played here,
// and so is a computer that runs it.
func TestOnWindowsInferSSDIsDownloadedOnce(t *testing.T) {
	a := NewApp(filepath.Join(t.TempDir(), "Zoë's data"), 0, 0, "http://127.0.0.1:1")
	p := NewInferSSD(a, a.dataDir)
	a.ssd, p.system = p, "windows-amd64"
	good := "#!/bin/sh\necho inferssd 9.9\n"
	files := map[string][]byte{}
	pins := ssdPins{Version: "9.9", MacOS: 15, Releases: map[string]pinnedFile{}}
	pin := func(system, name, top, program string) {
		b, sum := madeUpPackage(t, top, program)
		files["/wici-ai/inferssd/releases/download/9.9/"+name] = b
		pins.Releases[system] = pinnedFile{Path: name, Size: int64(len(b)), SHA256: sum}
	}
	pin("windows-amd64-vulkan", "inferssd-9.9-windows-x64-vulkan.zip", "inferssd-9.9-windows-x64-vulkan", good)
	pin("windows-amd64-cuda", "inferssd-9.9-windows-x64-cuda.zip", "inferssd-9.9-windows-x64-cuda", good)
	p.pins = pins
	var mu sync.Mutex
	var asked []string // what was asked of the makers, and from where on
	cut := 0           // the next answer ends after this many bytes
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, filepath.Base(r.URL.Path)+" "+r.Header.Get("Range"))
		n := cut
		cut = 0
		mu.Unlock()
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if n > 0 {
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b[:n])
			w.(http.Flusher).Flush()
			select {
			case <-hold:
			case <-r.Context().Done():
			}
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}))
	defer srv.Close()
	oldBase, oldDriver := githubBase, nvidiaDriver
	githubBase, nvidiaDriver = srv.URL, func() float64 { return 0 }
	defer func() { githubBase, nvidiaDriver = oldBase, oldDriver }()

	if why := p.WhyNot(); why != "" || p.there() {
		t.Fatalf("%q", why)
	}
	// With no room for it nothing is downloaded.
	free := freeBytesAt
	freeBytesAt = func(string) int64 { return 1_000_000 }
	defer func() { freeBytesAt = free }()
	if err := p.Ready(context.Background(), nil); err == nil || !strings.HasSuffix(err.Error(), "of free space, and this computer has 1 MB") || len(asked) != 0 {
		t.Errorf("%v; asked for %q", err, asked)
	}
	freeBytesAt = free
	// Stopped in the middle: what's there stays, and the next time goes on from it.
	cut = 1_000_000
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var said []string
	say := func(s string) {
		mu.Lock()
		said = append(said, s)
		mu.Unlock()
	}
	go func() { done <- p.Ready(ctx, say) }()
	soon(t, "how far the download is, in words", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(said, "Getting it ready: downloading the program that runs it, once (1 MB of 2 MB)…")
	})
	stop()
	if err := <-done; err != context.Canceled {
		t.Fatalf("stopped: %v", err)
	}
	close(hold)
	if err := p.Ready(context.Background(), say); err != nil {
		t.Fatal(err)
	}
	if !p.there() || p.program() != filepath.Join(p.dir(), "bin", "inferssd.exe") {
		t.Errorf("%q isn't there", p.program())
	}
	want := []string{"inferssd-9.9-windows-x64-vulkan.zip ", "inferssd-9.9-windows-x64-vulkan.zip bytes=1000000-"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked for %q", asked)
	}
	if said[len(said)-1] != "Getting it ready: unpacking the program that runs it, once…" {
		t.Errorf("%q", said)
	}
	left, _ := filepath.Glob(filepath.Join(strings.ReplaceAll(p.root, "[", "\\["), "*"))
	if len(left) != 1 {
		t.Errorf("only the program stays: %q", left)
	}
	// Once is enough.
	if err := p.Ready(context.Background(), nil); err != nil || len(asked) != 2 {
		t.Errorf("%v; asked %q", err, asked)
	}
	// Its models' chats and logs stay in Chimera's folder there too, and Vulkan reads all of a long text.
	env := p.Spec(ssdModel{ID: "m", First: `C:\models\m.gguf`, Context: 65536}).Env
	if !slices.Contains(env, "LOCALAPPDATA="+p.home()) || !slices.Contains(env, "GGML_VK_DISABLE_GRAPH_OPTIMIZE=1") {
		t.Errorf("%q", env)
	}
	if cmd := p.command(65536, 4096); slices.Contains(cmd, "--prompt-pass") || !slices.Contains(cmd, "--set") {
		t.Errorf("only Chimera's own starter knows --prompt-pass: %q", cmd)
	}

	// A newer NVIDIA driver, or a first NVIDIA card: the other package.
	nvidiaDriver = func() float64 { return 576.57 }
	if p.there() {
		t.Error("the package for other cards was taken for the one for NVIDIA's")
	}
	if err := p.Ready(context.Background(), nil); err != nil || asked[len(asked)-1] != "inferssd-9.9-windows-x64-cuda.zip " {
		t.Errorf("%v; %q", err, asked)
	}
	nvidiaDriver = func() float64 { return 551.61 } // too old for it
	if got := p.windowsRelease(); got != "windows-amd64-vulkan" {
		t.Error(got)
	}

	// What isn't as it should be is never used, and what was there stays.
	for _, c := range []struct{ what, top, program, says string }{
		{"another file of that size", "inferssd-9.9-windows-x64-vulkan", good, "it couldn't be downloaded: it came out different from the published file, so it was thrown away"},
		{"laid out another way", "something else", good, "what was downloaded isn't laid out as it should be"},
		{"a program that lacks something", "inferssd-9.9-windows-x64-vulkan", "#!/bin/sh\necho some.dll is missing\nexit 3\n", "it doesn't start on this computer: some.dll is missing"},
		{"another version's", "inferssd-9.9-windows-x64-vulkan", "#!/bin/sh\necho inferssd 9.8\n", "it doesn't start on this computer: inferssd 9.8"},
	} {
		pin("windows-amd64-vulkan", "inferssd-9.9-windows-x64-vulkan.zip", c.top, c.program)
		if strings.HasPrefix(c.what, "another file") {
			b := files["/wici-ai/inferssd/releases/download/9.9/inferssd-9.9-windows-x64-vulkan.zip"]
			b[len(b)/2] ^= 1
		}
		err := p.Ready(context.Background(), nil)
		if err == nil || err.Error() != "the program that runs big models couldn't be made ready: "+c.says {
			t.Errorf("%s: %v", c.what, err)
		}
		nvidiaDriver = func() float64 { return 600 }
		if !p.there() {
			t.Errorf("%s: the one that was there is gone", c.what)
		}
		nvidiaDriver = func() float64 { return 0 }
		_ = os.Remove(filepath.Join(p.root, "inferssd-9.9-windows-x64-vulkan.zip"))
	}
}

// On Linux an InferSSD that its own installer put there is used: its command is a script that names a list,
// and the list names the server.
func TestAnInferSSDInstalledOnLinuxIsFound(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.sys.RAMGB = 24
	p := NewInferSSD(a, a.dataDir)
	p.system = "linux-amd64"
	home := filepath.Join(t.TempDir(), "alex")
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "none"))
	if why := p.WhyNot(); why != "On Linux, install InferSSD first (github.com/wici-ai/inferssd)" {
		t.Errorf("%q", why)
	}
	if err := p.Ready(context.Background(), nil); err == nil || err.Error() != "This computer can't run big models: on Linux, install InferSSD first (github.com/wici-ai/inferssd)" {
		t.Errorf("%v", err)
	}
	put := func(file, text string) string {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return file
	}
	release := filepath.Join(home, ".local", "share", "inferssd", "a b")
	server := put(filepath.Join(release, "engine", "inferssd-server"), "x")
	list := put(filepath.Join(release, "engine-resources.json"), `{"binary": "engine/inferssd-server"}`)
	command := put(filepath.Join(home, ".local", "bin", "inferssd"), "#!/bin/sh\nexport INFERSSD_RESOURCES=${INFERSSD_RESOURCES:-'"+list+"'}\nexec '"+release+"/venv/bin/inferssd' \"$@\"\n")
	if p.WhyNot() != "" || p.program() != command || p.server() != server {
		t.Errorf("%q, %q, %q", p.WhyNot(), p.program(), p.server())
	}
	put(list, `{"binary": "`+server+`"}`)
	if p.server() != server {
		t.Errorf("named in full: %q", p.server())
	}
	for _, text := range []string{`{"binary": "gone"}`, `{}`, "no list"} {
		if put(list, text); p.server() != "" {
			t.Errorf("%s: %q", text, p.server())
		}
	}
	put(command, "\x7fELF")
	if p.server() != "" {
		t.Errorf("a program that names no list: %q", p.server())
	}
	if err := p.Ready(context.Background(), nil); err != nil {
		t.Error(err)
	}
	spec := p.Spec(ssdModel{ID: "m", First: "/models/m.gguf", Context: 65536})
	if spec.Command[0] != command || !isInferSSD(spec) || !slices.Contains(spec.Command, "host.headroom_mib=12288") || slices.Contains(spec.Command, "--prompt-pass") {
		t.Errorf("%q", spec.Command)
	}
	if !slices.Contains(spec.Env, "XDG_CACHE_HOME="+filepath.Join(p.home(), "cache")) || !slices.Contains(spec.Env, "GGML_VK_DISABLE_GRAPH_OPTIMIZE=1") ||
		slices.ContainsFunc(spec.Env, func(e string) bool { return strings.HasPrefix(e, "HOME=") }) { // its programs are found from the home folder
		t.Errorf("%q", spec.Env)
	}
	// Nothing is unpacked there, so the folder for what it writes isn't there yet as the first start looks for room.
	free := freeBytesAt
	defer func() { freeBytesAt = free }()
	freeBytesAt = func(dir string) int64 {
		if !fileExists(dir) {
			return 0
		}
		return 400e6
	}
	spec = p.Spec(ssdModel{ID: "m", Name: "M", First: writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{}), Context: 65536})
	if err := spec.SSD.before(context.Background(), &spec, nil); err == nil || !strings.Contains(err.Error(), "is nearly full (400 MB left)") {
		t.Errorf("%v", err)
	}
}
