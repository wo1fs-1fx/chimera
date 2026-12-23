package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The builds the tests' updates are about.
const (
	stampA = "2026-12-20T10:00:00Z"
	stampB = "2026-12-21T10:00:00Z"
	stampC = "2026-12-22T10:00:00Z"
	stampD = "2026-12-23T10:00:00Z"
)

func newTestKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func onlyKey(key ed25519.PrivateKey) func() []ed25519.PublicKey {
	return func() []ed25519.PublicKey { return []ed25519.PublicKey{key.Public().(ed25519.PublicKey)} }
}

// oneProgram is a system's Chimera that is one program.
func oneProgram(name string, b []byte) updatePlatform {
	return updatePlatform{Program: name, Bytes: int64(len(b)), Files: []updateFile{{Path: name, SHA256: sumOf(b), Size: int64(len(b)), Run: true}}}
}

// macApp is a Mac's Chimera with these files.
func macApp(files map[string]string) updatePlatform {
	p := updatePlatform{Program: "Contents/MacOS/chimera"}
	for name, body := range files {
		p.Files = append(p.Files, updateFile{Path: name, SHA256: sumOf([]byte(body)), Size: int64(len(body)), Run: strings.HasPrefix(name, "Contents/MacOS/")})
		p.Bytes += int64(len(body))
	}
	return p
}

func testManifest(built string, systems map[string]updatePlatform) updateManifest {
	return updateManifest{Format: 1, App: "chimera", Version: "1.3.1", Built: built, Platforms: systems}
}

func signed(t *testing.T, key ed25519.PrivateKey, m any) (raw, sig []byte) {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw, ed25519.Sign(key, append([]byte("chimera-update-v1\n"), raw...))
}

// writeUpdate puts an update into a folder as build.sh leaves it: blobs are the files' bytes.
func writeUpdate(t *testing.T, key ed25519.PrivateKey, m updateManifest, blobs ...[]byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "update")
	raw, sig := signed(t, key, m)
	files := map[string][]byte{"manifest.json": raw, "manifest.sig": []byte(base64.StdEncoding.EncodeToString(sig) + "\n")}
	for _, b := range blobs {
		files["blobs/"+sumOf(b)] = b
	}
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAnUpdateCountsOnlyWithTheRightSignature(t *testing.T) {
	key, other := newTestKey(t), newTestKey(t)
	m := testManifest(stampB, map[string]updatePlatform{"linux/amd64": oneProgram("chimera", []byte("new"))})
	raw, sig := signed(t, key, m)
	keys := []ed25519.PublicKey{other.Public().(ed25519.PublicKey), key.Public().(ed25519.PublicKey)}
	got, by, err := openManifest(raw, sig, keys)
	if err != nil || got.Built != stampB || by != updateKeyID(keys[1]) {
		t.Fatalf("a signed one: %+v %q %v", got, by, err)
	}
	if _, _, err := openManifest(raw, sig, keys[:1]); !errors.Is(err, errUnsigned) {
		t.Errorf("signed by a key this build doesn't take: %v", err)
	}
	if _, _, err := openManifest(raw, sig, nil); !errors.Is(err, errUnsigned) {
		t.Errorf("a build without a key: %v", err)
	}
	if _, _, err := openManifest(raw, nil, keys); !errors.Is(err, errUnsigned) {
		t.Errorf("no signature: %v", err)
	}
	// What's signed says what it's for: the key's signature on the same bytes alone isn't one.
	if _, _, err := openManifest(raw, ed25519.Sign(key, raw), keys); !errors.Is(err, errUnsigned) {
		t.Errorf("a signature on the bytes alone: %v", err)
	}
	for i := 0; i < len(raw); i += 7 {
		bad := bytes.Clone(raw)
		bad[i] ^= 1
		if _, _, err := openManifest(bad, sig, keys); !errors.Is(err, errUnsigned) {
			t.Fatalf("byte %d changed: %v", i, err)
		}
	}
	// The same words laid out differently are other bytes.
	var again bytes.Buffer
	_ = json.Indent(&again, raw, "", "  ")
	if _, _, err := openManifest(again.Bytes(), sig, keys); !errors.Is(err, errUnsigned) {
		t.Errorf("laid out differently: %v", err)
	}
	if _, _, err := openManifest(append(bytes.Repeat([]byte(" "), updateManifestMax), raw...), sig, keys); err == nil {
		t.Error("a manifest past the limit was read")
	}
}

func TestASignedUpdateIsStillLookedOver(t *testing.T) {
	key := newTestKey(t)
	keys := onlyKey(key)()
	prog := func() updatePlatform { return oneProgram("chimera", []byte("new")) }
	app := func(change func(p *updatePlatform)) map[string]updatePlatform {
		p := macApp(map[string]string{"Contents/MacOS/chimera": "p", "Contents/Info.plist": "i"})
		change(&p)
		return map[string]updatePlatform{"darwin/arm64": p}
	}
	add := func(name string) func(p *updatePlatform) {
		return func(p *updatePlatform) {
			p.Files = append(p.Files, updateFile{Path: name, SHA256: sumOf([]byte("x")), Size: 1})
			p.Bytes++
		}
	}
	link := func(name, to string) func(p *updatePlatform) {
		return func(p *updatePlatform) { p.Files = append(p.Files, updateFile{Path: name, Link: to}) }
	}
	open := func(m updateManifest) error {
		raw, sig := signed(t, key, m)
		_, _, err := openManifest(raw, sig, keys)
		return err
	}
	for name, change := range map[string]func(p *updatePlatform){
		"nothing":                 func(*updatePlatform) {},
		"a file more":             add("Contents/Resources/a b (1).txt"),
		"a link beside it":        link("Contents/Resources/now", "a"),
		"a link up inside it":     link("Contents/Frameworks/X.framework/X", "Versions/Current/X"),
		"a link to a folder up":   link("Contents/Resources/deep/up", "../../MacOS"),
		"a name with other signs": add("Contents/Resources/Überraschung.txt"),
	} {
		if err := open(testManifest(stampB, app(change))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, change := range map[string]func(p *updatePlatform){
		"up and out":             add("../evil"),
		"up in the middle":       add("Contents/../../evil"),
		"up inside":              add("Contents/x/../y"),
		"from the top":           add("/etc/evil"),
		"a backslash":            add(`Contents\evil`),
		"a drive":                add("C:evil"),
		"a stream":               add("Contents/a:b"),
		"an empty part":          add("Contents//evil"),
		"this folder":            add("./evil"),
		"a folder's end":         add("Contents/"),
		"no name":                add(""),
		"a line end":             add("Contents/a\nb"),
		"a hidden sign":          add("Contents/a\u202eb"),
		"a dot at the end":       add("Contents/a."),
		"a space at the end":     add("Contents/a "),
		"twice":                  add("Contents/Info.plist"),
		"twice but for its case": add("contents/INFO.plist"),
		"below a file":           add("Contents/Info.plist/x"),
		"a link out":             link("Contents/x", "../../evil"),
		"a link from the top":    link("Contents/x", "/etc"),
		"a link to itself":       link("Contents/x", ""),
		"a link down and out":    link("Contents/x", "a/../../../evil"),
		"a link to the whole":    link("Contents/x", ".."),
		"a file through a link":  func(p *updatePlatform) { link("Contents/x", "MacOS")(p); add("Contents/x/y")(p) },
		"a link with a sum": func(p *updatePlatform) {
			link("Contents/x", "MacOS")(p)
			p.Files[len(p.Files)-1].SHA256 = sumOf(nil)
		},
		"no sum": func(p *updatePlatform) { add("Contents/x")(p); p.Files[len(p.Files)-1].SHA256 = "" },
		"a sum that's a path": func(p *updatePlatform) {
			add("Contents/x")(p)
			p.Files[len(p.Files)-1].SHA256 = "../" + sumOf(nil)[3:]
		},
		"a size below nothing": func(p *updatePlatform) { add("Contents/x")(p); p.Files[len(p.Files)-1].Size = -1; p.Bytes -= 2 },
		"too big a file": func(p *updatePlatform) {
			add("Contents/x")(p)
			p.Files[len(p.Files)-1].Size = 3 << 30
			p.Bytes += 3<<30 - 1
		},
		"another size in all":     func(p *updatePlatform) { p.Bytes++ },
		"no program":              func(p *updatePlatform) { p.Program = "Contents/MacOS/other" },
		"a program that isn't":    func(p *updatePlatform) { p.Program = "Contents/Info.plist" },
		"a program elsewhere":     func(p *updatePlatform) { add("run")(p); p.Files[len(p.Files)-1].Run = true; p.Program = "run" },
		"a file with no way in":   func(p *updatePlatform) { p.Files = nil; p.Bytes = 0 },
		"more files than there'd": func(p *updatePlatform) { p.Files = make([]updateFile, updateFilesMax+1) },
	} {
		if err := open(testManifest(stampB, app(change))); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	for name, change := range map[string]func(m *updateManifest){
		"a later kind":          func(m *updateManifest) { m.Format = 2 },
		"another program's":     func(m *updateManifest) { m.App = "other" },
		"no version":            func(m *updateManifest) { m.Version = "" },
		"words for a version":   func(m *updateManifest) { m.Version = "1.3.0; rm" },
		"no time":               func(m *updateManifest) { m.Built = "" },
		"another way to say it": func(m *updateManifest) { m.Built = "2026-12-21T04:00:00-06:00" },
		"for nobody":            func(m *updateManifest) { m.Platforms = nil },
		"a system that isn't":   func(m *updateManifest) { m.Platforms["../x"] = prog() },
		"a PC's in two files":   func(m *updateManifest) { p := prog(); add("more")(&p); m.Platforms["linux/amd64"] = p },
		"a PC's in a folder":    func(m *updateManifest) { m.Platforms["linux/amd64"] = oneProgram("bin/chimera", []byte("new")) },
		"a PC's that is a link": func(m *updateManifest) {
			m.Platforms["linux/amd64"] = updatePlatform{Program: "chimera", Files: []updateFile{{Path: "chimera", Link: "x", Run: true}}}
		},
		"a Mac's without its app": func(m *updateManifest) { m.Platforms["darwin/arm64"] = prog() },
	} {
		m := testManifest(stampB, map[string]updatePlatform{"linux/amd64": prog()})
		if err := open(m); err != nil {
			t.Fatal(err)
		}
		change(&m)
		if err := open(m); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	m := testManifest(stampB, map[string]updatePlatform{"linux/amd64": prog()})
	m.Format = 2
	if err := open(m); err == nil || !strings.Contains(err.Error(), "later Chimera") {
		t.Errorf("a later kind of update says: %v", err)
	}
}

func TestOnlyANewerBuildTakesThisOnesPlace(t *testing.T) {
	m := testManifest(stampB, nil) // 1.3.1
	for _, c := range []struct{ version, stamp, says string }{
		{"1.3.0", stampA, ""},
		{"1.3.1", stampA, ""},
		{"1.3.1", stampB, "already"},
		{"1.3.1", stampC, "older"},
		{"1.3.0", stampC, "older"}, // a version more, but built before
		{"1.4.0", stampA, "older"}, // built after, but a version less
		{"1.3.0", "", "doesn't say when it was built"},
		{"1.3.0", "yesterday", "doesn't say when it was built"},
	} {
		err := m.newerThan(c.version, c.stamp)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("over %s built %q: %v, want %q", c.version, c.stamp, err, c.says)
		}
	}
}

func TestTheKeyUpdatesAreSignedWith(t *testing.T) {
	file := filepath.Join(t.TempDir(), "my key")
	var out, errs bytes.Buffer
	run := func(args ...string) (int, string, string) {
		out.Reset()
		errs.Reset()
		code, ok := runUpdateCLI(args, &out, &errs)
		if !ok {
			t.Fatalf("%q isn't about updates", args)
		}
		return code, out.String(), errs.String()
	}
	if code, said, bad := run("--update-key", "make", file); code != 0 || bad != "" {
		t.Fatalf("make: %d %s %s", code, said, bad)
	}
	fi, err := os.Stat(file)
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("the key's file: %v %v", fi, err)
	}
	before, _ := os.ReadFile(file)
	if code, _, bad := run("--update-key", "make", file); code == 0 || !strings.Contains(bad, "isn't written over") {
		t.Errorf("a second key over the first: %d %s", code, bad)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Error("the key was written over")
	}
	code, public, _ := run("--update-key", "public", file)
	key, err := readUpdateKey(file)
	if err != nil || code != 0 || strings.TrimSpace(public) != publicWords(key) {
		t.Fatalf("public: %d %q %v", code, public, err)
	}
	if strings.Contains(public, strings.Fields(string(before))[len(strings.Fields(string(before)))-1]) {
		t.Error("the private half was printed")
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(file, 0o644)
		if code, _, bad := run("--update-key", "public", file); code == 0 || !strings.Contains(bad, "chmod 600") {
			t.Errorf("a key others can read: %d %s", code, bad)
		}
		_ = os.Chmod(file, 0o600)
	}
	other := filepath.Join(t.TempDir(), "words")
	_ = os.WriteFile(other, []byte("hello\n"), 0o600)
	if code, _, bad := run("--update-key=public", other); code == 0 || !strings.Contains(bad, "isn't an update key") {
		t.Errorf("another file: %d %s", code, bad)
	}

	// What a build accepts.
	was := updateKeyExtra
	defer func() { updateKeyExtra = was }()
	updateKeyExtra = ""
	if n := len(acceptedUpdateKeys()); n != len(updateKeys) {
		t.Errorf("a build without UPDATE_KEY accepts %d keys", n)
	}
	updateKeyExtra = strings.TrimSpace(public)
	if keys := acceptedUpdateKeys(); len(keys) != len(updateKeys)+1 || !keys[len(keys)-1].Equal(key.Public()) {
		t.Errorf("a build with it accepts %v", keys)
	}
	updateKeyExtra = "bm90IGEga2V5"
	if n := len(acceptedUpdateKeys()); n != len(updateKeys) {
		t.Errorf("words that are no key count as one")
	}
	if _, ok := runUpdateCLI([]string{"--ui-port", "7000"}, &out, &errs); ok {
		t.Error("other arguments were taken for an update's")
	}
}

// fakeBuilds makes files that look like build.sh's: a Mac app, a program for a PC and one for Linux.
func fakeBuilds(t *testing.T, key ed25519.PrivateKey, built string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	put := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	body := "a program built " + built + " with " + publicWords(key)
	put("Chimera.app/Contents/MacOS/chimera", body+" for a Mac", 0o755)
	put("Chimera.app/Contents/MacOS/ChimeraApp", "its window", 0o755)
	put("Chimera.app/Contents/Info.plist", "<plist/>", 0o644)
	put("Chimera.app/Contents/Resources/chimera.icns", "icon", 0o644)
	put("Chimera.app/Contents/Resources/.DS_Store", "Finder's", 0o644)
	if err := os.Symlink("chimera.icns", filepath.Join(dir, "Chimera.app/Contents/Resources/also.icns")); err != nil {
		t.Skip(err)
	}
	return map[string]string{
		"darwin/arm64":  filepath.Join(dir, "Chimera.app"),
		"windows/amd64": put("windows/Chimera.exe", body+" for Windows", 0o755),
		"linux/amd64":   put("linux/chimera", body+" for Linux", 0o755),
	}
}

func TestMakingAnUpdateAndPuttingItIntoTheStore(t *testing.T) {
	key := newTestKey(t)
	builds := fakeBuilds(t, key, stampB)
	out := filepath.Join(t.TempDir(), "dist", "update")
	m, err := makeUpdate(key, stampB, out, builds)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.platforms(), " "); got != "darwin/arm64 linux/amd64 windows/amd64" || m.Version != Version {
		t.Fatalf("it's for %s, version %s", got, m.Version)
	}
	mac := m.Platforms["darwin/arm64"]
	var names []string
	for _, f := range mac.Files {
		names = append(names, fmt.Sprintf("%s run=%v link=%s", f.Path, f.Run, f.Link))
	}
	want := "Contents/Info.plist run=false link=\nContents/MacOS/ChimeraApp run=true link=\nContents/MacOS/chimera run=true link=\nContents/Resources/also.icns run=false link=chimera.icns\nContents/Resources/chimera.icns run=false link="
	if strings.Join(names, "\n") != want {
		t.Errorf("the Mac app's files:\n%s", strings.Join(names, "\n"))
	}
	file := filepath.Join(filepath.Dir(out), "Chimera-update.zip")
	if err := zipUpdate(out, file, m.builtTime()); err != nil {
		t.Fatal(err)
	}
	if again, err := makeUpdate(key, stampB, out, builds); err != nil || again.Built != stampB { // over the one before
		t.Fatalf("again: %v", err)
	}

	// Only builds that say what they are, and that take the next update too.
	if _, err := makeUpdate(key, stampC, out, builds); err == nil || !strings.Contains(err.Error(), "wasn't built at") {
		t.Errorf("builds of another time: %v", err)
	}
	if _, err := makeUpdate(newTestKey(t), stampB, out, builds); err == nil || !strings.Contains(err.Error(), "UPDATE_KEY") {
		t.Errorf("builds that don't take this key: %v", err)
	}
	papers := filepath.Join(t.TempDir(), "papers")
	_ = os.MkdirAll(papers, 0o755)
	_ = os.WriteFile(filepath.Join(papers, "taxes.txt"), []byte("mine"), 0o644)
	if _, err := makeUpdate(key, stampB, papers, builds); err == nil || !fileExists(filepath.Join(papers, "taxes.txt")) {
		t.Errorf("somebody's folder was used: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), "*.new-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}

	for _, from := range []string{out, file} {
		s := newUpdateStore(t.TempDir())
		s.keys = onlyKey(key)
		got, err := s.add(from, "1.3.0", stampA)
		if err != nil || got.Built != stampB {
			t.Fatalf("%s: %v", filepath.Base(from), err)
		}
		p := s.offered()
		if p == nil || !p.whole() || p.from != "" || filepath.Base(p.dir) != "20261221T100000Z" {
			t.Fatalf("what's kept of %s: %+v", filepath.Base(from), p)
		}
		if _, size, ok := s.file(mac.Files[1].SHA256); !ok || size != int64(len("its window")) {
			t.Errorf("a file by its sum: %d %v", size, ok)
		}
		if _, _, ok := s.file(sumOf([]byte("something else"))); ok {
			t.Error("a file that no update names")
		}
		if _, _, ok := s.file("../manifest.json"); ok {
			t.Error("a path for a sum")
		}
		if left, _ := filepath.Glob(filepath.Join(s.dir, ".adding-*")); len(left) > 0 {
			t.Errorf("left behind: %v", left)
		}
	}
}

func TestWhatTheStoreDoesntTake(t *testing.T) {
	key := newTestKey(t)
	prog := []byte("the new program")
	m := testManifest(stampB, map[string]updatePlatform{"linux/amd64": oneProgram("chimera", prog)})
	store := func() *updateStore {
		s := newUpdateStore(t.TempDir())
		s.keys = onlyKey(key)
		return s
	}
	refused := func(name, from, stamp, says string, s *updateStore) {
		t.Helper()
		if _, err := s.add(from, "1.3.0", stamp); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want %q", name, err, says)
		}
		if s.look(); s.offered() != nil {
			t.Errorf("%s: it's offered", name)
		}
		if left, _ := filepath.Glob(filepath.Join(s.dir, "*")); len(left) > 0 {
			t.Errorf("%s: left behind: %v", name, left)
		}
	}
	good := writeUpdate(t, key, m, prog)
	refused("somebody else's", writeUpdate(t, newTestKey(t), m, prog), stampA, "isn't signed", store())
	refused("an older one", good, stampC, "older Chimera", store())
	nokey := store()
	nokey.keys = func() []ed25519.PublicKey { return nil }
	refused("a build without a key", good, stampA, "without an update key", nokey)
	changed := writeUpdate(t, key, m, prog)
	_ = os.WriteFile(filepath.Join(changed, "blobs", sumOf(prog)), []byte("the bad program"), 0o644)
	refused("a changed file", changed, stampA, "isn't the one that was signed", store())
	longer := writeUpdate(t, key, m, prog)
	_ = os.WriteFile(filepath.Join(longer, "blobs", sumOf(prog)), append(bytes.Clone(prog), '!'), 0o644)
	refused("a longer file", longer, stampA, "isn't the one that was signed", store())
	refused("a missing file", writeUpdate(t, key, m), stampA, "missing", store())
	refused("no update", t.TempDir(), stampA, "no update in it", store())
	refused("nothing", filepath.Join(t.TempDir(), "gone"), stampA, "", store())
	unsigned := writeUpdate(t, key, m, prog)
	_ = os.Remove(filepath.Join(unsigned, "manifest.sig"))
	refused("an unsigned one", unsigned, stampA, "isn't signed", store())
	if runtime.GOOS != "windows" {
		linked := writeUpdate(t, key, m, prog)
		blob := filepath.Join(linked, "blobs", sumOf(prog))
		aside := filepath.Join(t.TempDir(), "aside")
		_ = os.Rename(blob, aside)
		_ = os.Symlink(aside, blob)
		refused("a link for a file", linked, stampA, "missing", store())
	}
	far := testManifest(time.Now().Add(30*24*time.Hour).UTC().Format(time.RFC3339), m.Platforms)
	refused("one from a clock that's wrong", writeUpdate(t, key, far, prog), stampA, "clock", store())
	was := diskFree
	diskFree = func(string) int64 { return updateRoom - 1 }
	refused("a full disk", good, stampA, "isn't room", store())
	diskFree = was

	// The one that runs here already is taken: the others may need it.
	s := store()
	if _, err := s.add(good, "1.3.0", stampB); err != nil || s.offered() == nil {
		t.Errorf("this computer's own build: %v", err)
	}
}

func TestAZipWithMoreInItThanAnUpdate(t *testing.T) {
	key := newTestKey(t)
	prog := []byte("the new program")
	m := testManifest(stampB, map[string]updatePlatform{"linux/amd64": oneProgram("chimera", prog)})
	raw, sig := signed(t, key, m)
	file := filepath.Join(t.TempDir(), "u.zip")
	f, _ := os.Create(file)
	z := zip.NewWriter(f)
	for _, e := range []struct{ name, body string }{ // as Finder zips a folder, and with a way out of it
		{"__MACOSX/update/manifest.json", "x"},
		{"update/manifest.json", string(raw)},
		{"update/manifest.sig", base64.StdEncoding.EncodeToString(sig)},
		{"update/blobs/" + sumOf(prog), string(prog)},
		{"../../evil", "out"},
		{"update/blobs/../../evil", "out"},
	} {
		w, _ := z.Create(e.name)
		io.WriteString(w, e.body)
	}
	z.Close()
	f.Close()
	s := newUpdateStore(filepath.Join(t.TempDir(), "a", "b"))
	s.keys = onlyKey(key)
	if _, err := s.add(file, "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	n := 0
	_ = filepath.Walk(filepath.Dir(filepath.Dir(filepath.Dir(s.dir))), func(p string, fi os.FileInfo, _ error) error {
		if strings.Contains(p, "evil") {
			t.Errorf("%s was written", p)
		}
		if !fi.IsDir() {
			n++
		}
		return nil
	})
	if n != 3 { // the manifest, its signature and the program
		t.Errorf("%d files were written", n)
	}
}

// The newest one here is the one that's offered, whichever was added last: the command says so.
func TestAddingAnOlderUpdateSaysWhichIsOffered(t *testing.T) {
	key, dir, prog := newTestKey(t), t.TempDir(), []byte("the new program")
	was := updateKeyExtra
	updateKeyExtra = publicWords(key)
	defer func() { updateKeyExtra = was }()
	made := func(stamp string) string {
		return writeUpdate(t, key, testManifest(stamp, map[string]updatePlatform{"linux/amd64": oneProgram("chimera", prog)}), prog)
	}
	if _, err := newUpdateStore(dir).add(made(stampC), Version, stampA); err != nil {
		t.Fatal(err)
	}
	var out, errs strings.Builder
	if code := addUpdateCLI(dir, made(stampB), &out, &errs); code != 1 || out.Len() > 0 || !strings.Contains(errs.String(), "a newer one is here already, built "+stampC) {
		t.Errorf("%d %q %q", code, out.String(), errs.String())
	}
}

func TestTheStoreKeepsTwoAndSeesNewOnes(t *testing.T) {
	key := newTestKey(t)
	data := t.TempDir()
	running, other := newUpdateStore(data), newUpdateStore(data) // the Chimera that runs, and `chimera --add-update`
	running.keys, other.keys = onlyKey(key), onlyKey(key)
	if running.look() || running.offered() != nil {
		t.Fatal("an empty store has something")
	}
	for i, stamp := range []string{stampA, stampC, stampB, stampD} {
		prog := []byte("program " + stamp)
		if _, err := other.add(writeUpdate(t, key, testManifest(stamp, map[string]updatePlatform{"linux/amd64": oneProgram("chimera", prog)}), prog), "1.3.0", ""); err != nil {
			t.Fatal(err)
		}
		if !running.look() && i != 2 { // (the third is older than the two that are kept)
			t.Errorf("%s wasn't noticed", stamp)
		}
		if running.look() {
			t.Errorf("%s was noticed twice", stamp)
		}
	}
	var kept []string
	for _, p := range running.all() {
		kept = append(kept, p.manifest.Built)
	}
	if strings.Join(kept, " ") != stampD+" "+stampC || running.offered().manifest.Built != stampD {
		t.Errorf("kept: %v", kept)
	}
	if dirs, _ := os.ReadDir(running.dir); len(dirs) != 2 {
		t.Errorf("%d folders are left", len(dirs))
	}
	// A file that's gone makes it one that can't be offered.
	p := running.offered()
	_ = os.Remove(p.blob(p.manifest.Platforms["linux/amd64"].Files[0].SHA256))
	fresh := newUpdateStore(data)
	fresh.keys = onlyKey(key)
	if fresh.look(); fresh.offered() == nil || fresh.offered().manifest.Built != stampC {
		t.Errorf("one with a file missing is offered")
	}
	// And one that somebody put there without a signature counts for nothing, nor does another name.
	_ = os.WriteFile(filepath.Join(p.dir, "manifest.sig"), []byte("AAAA"), 0o600)
	_ = os.Rename(filepath.Join(running.dir, "20261222T100000Z"), filepath.Join(running.dir, "20271222T100000Z"))
	fresh = newUpdateStore(data)
	fresh.keys = onlyKey(key)
	if fresh.look(); len(fresh.all()) != 0 {
		t.Errorf("%d are taken", len(fresh.all()))
	}
}
