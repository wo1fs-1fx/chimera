//go:build !windows

package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a command left in the caches or in the place of its folder leads nothing of Chimera's own elsewhere.
func TestWhatChimeraWritesForACommandIsItsOwn(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	cache := commandCacheOf(b.a.dataDir, b.folder)
	if res, _, bad, _ := b.runIt(`C=${GOCACHE%/*}; for n in this-computer-only.cjs npmrc; do ln -s ~/Documents/plan.txt "$C/$n"; ln -s ~/Documents/plan.txt "$C/$n.tmp"; done; ls "$C"`); bad || !strings.Contains(res, "npmrc.tmp") {
		t.Fatal(res)
	}
	res, _, bad, _ := b.runIt(`echo "$NODE_OPTIONS"; cat "$npm_config_userconfig" && echo "nothing in it"; ls "$TMPDIR"`)
	if bad || !strings.Contains(res, "/this-computer-only.cjs") || !strings.Contains(res, "\nnothing in it\nnpmrc\nthis-computer-only.cjs") {
		t.Errorf("its own files: %s", res)
	}
	if b.read("Documents/plan.txt") != "The plan.\n" {
		t.Fatalf("written through a link: %q", b.read("Documents/plan.txt"))
	}
	// A cache that's a link, however that came about, is made anew, and so is the folder all of them are in; what it led to
	// stays as it was.
	for _, link := range []string{cache, filepath.Dir(cache)} {
		if err := errors.Join(os.RemoveAll(link), os.Symlink(filepath.Join(b.home, "Documents"), link)); err != nil {
			t.Fatal(err)
		}
		if res, _, _, _ := b.runIt(`perl -e 'open F, "<", "$ENV{HOME}/Documents/plan.txt" or die "closed: $!"; print <F>'; echo x > "${GOCACHE%/*}/x"`); !strings.Contains(res, "closed: ") {
			t.Errorf("read through %s: %s", link, res)
		}
		if st, err := os.Lstat(link); err != nil || !st.IsDir() || fileOrDir(filepath.Join(b.home, "Documents", "x")) || fileOrDir(filepath.Join(b.home, "Documents", filepath.Base(cache))) || b.read("Documents/plan.txt") != "The plan.\n" {
			t.Errorf("%s: %v %v", link, st, err)
		}
	}
}

// What's in the tools' caches runs with the next command there, so a command reaches those of its own folder only.
func TestEachFolderHasCachesOfItsOwn(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	b.put("Documents/Bank/report.txt", "900\n")
	const bank = `"folder":"~/Documents/Bank"`
	mine, theirs := commandCacheOf(b.a.dataDir, b.folder), commandCacheOf(b.a.dataDir, filepath.Join(b.home, "Documents", "Bank"))
	if res, _, bad, _ := b.runIt(`mkdir -p "$PYTHONPYCACHEPREFIX" && echo "from the chat's folder" > "$PYTHONPYCACHEPREFIX/x" && echo "$PYTHONPYCACHEPREFIX"`); bad || !strings.Contains(res, mine+"/pycache\n") {
		t.Fatal(res)
	}
	before := time.Now().Add(-time.Hour)
	if err := os.Chtimes(mine, before, before); err != nil {
		t.Fatal(err)
	}
	if res, _, bad, _ := b.runIt(`cat "$PYTHONPYCACHEPREFIX/x"`); bad || !strings.Contains(res, "\nfrom the chat's folder\n") {
		t.Errorf("the next one in the same folder: %s", res)
	}
	if st, err := os.Stat(mine); err != nil || time.Since(st.ModTime()) > time.Minute {
		t.Errorf("that its caches were used isn't seen: %v", err)
	}
	if res, _, bad, _ := b.runIt(`mkdir -p "$PYTHONPYCACHEPREFIX" && ls -a "$PYTHONPYCACHEPREFIX" && echo "$PYTHONPYCACHEPREFIX"`, bank); bad || !strings.Contains(res, theirs+"/pycache\n") || strings.Contains(res, "\nx\n") {
		t.Errorf("one in another folder: %s", res)
	}
	// Nor by its path, put together as it runs.
	res, _, _, _ := b.runIt(`P="${GOCACHE%/*/*}"; ls "$P" || echo closed; ls "$P/` + filepath.Base(theirs) + `/pycache" || echo closed; echo x > "$P/` + filepath.Base(theirs) + `/pycache/x" || echo closed`)
	if strings.Count(res, "\nclosed\n") != 3 || fileOrDir(filepath.Join(theirs, "pycache", "x")) {
		t.Errorf("the other folder's, by its path: %s", res)
	}
}

// The caches of all folders together stay under one size: as Chimera starts, the ones unused longest go.
func TestTheCachesOfCommandsAreTidied(t *testing.T) {
	b := newDeskBench(t)
	most := commandCache
	defer func() { commandCache = most }()
	commandCache = 5000
	top := filepath.Join(b.a.dataDir, "command-cache")
	t.Cleanup(func() {
		_ = filepath.WalkDir(b.a.dataDir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	put := func(name string, hoursAgo int) string {
		t.Helper()
		at, when := filepath.Join(top, name), time.Now().Add(-time.Duration(hoursAgo)*time.Hour)
		deep := filepath.Join(at, "go-mod", "x@v1") // unwritable, as Go leaves its own
		if err := errors.Join(os.MkdirAll(deep, 0o755), os.WriteFile(filepath.Join(deep, "a.go"), make([]byte, 2000), 0o444), os.Chmod(deep, 0o555), os.Chtimes(at, when, when)); err != nil {
			t.Fatal(err)
		}
		return at
	}
	of := func(folder string) string { return filepath.Base(commandCacheOf(b.a.dataDir, folder)) }
	first, second := put(of("/a"), 1), put(of("/b"), 5)
	b.a.tidyCommandCache()
	if !fileOrDir(first) || !fileOrDir(second) {
		t.Fatal("taken away though there's room")
	}
	oldest := put(of("/c"), 9)
	b.a.tidyCommandCache()
	if !fileOrDir(first) || !fileOrDir(second) || fileOrDir(oldest) {
		t.Errorf("there: the newest %v, the next %v, the oldest %v", fileOrDir(first), fileOrDir(second), fileOrDir(oldest))
	}
	// What every folder shared in an earlier Chimera goes, and nothing a link leads to.
	b.put("Documents/letters/a.txt", "Dear Sam\n")
	letters := filepath.Join(b.home, "Documents", "letters")
	shared := put("npm", 0)
	if err := os.Symlink(letters, filepath.Join(top, "go-build")); err != nil {
		t.Fatal(err)
	}
	b.a.tidyCommandCache()
	if left, _ := os.ReadDir(top); len(left) != 2 || fileOrDir(shared) || b.read("Documents/letters/a.txt") != "Dear Sam\n" {
		t.Errorf("left: %v; the letter %q", left, b.read("Documents/letters/a.txt"))
	}
	if err := errors.Join(os.Rename(top, top+"-2"), os.Symlink(filepath.Dir(letters), top)); err != nil {
		t.Fatal(err)
	}
	b.a.tidyCommandCache()
	if b.read("Documents/letters/a.txt") != "Dear Sam\n" {
		t.Error("it emptied the folder a link led to")
	}
}

// A project's .git file names its git folder. Only one that knows the project too is read past the fence.
func TestWhereAProjectsGitIs(t *testing.T) {
	top := resolved(t.TempDir())
	in := func(p string) string { return filepath.Join(top, filepath.FromSlash(p)) }
	put := func(p, words string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(filepath.Dir(in(p)), 0o755), os.WriteFile(in(p), []byte(words), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	// As git writes them: a worktree by its full path and by a relative one, a worktree of a bare project, a submodule.
	put("main/.git/config", "[core]\n")
	put("tree/.git", "gitdir: "+in("main/.git/worktrees/tree")+"\n")
	put("main/.git/worktrees/tree/gitdir", in("tree/.git")+"\n")
	put("main/.git/worktrees/tree/commondir", "../..\n")
	put("near/.git", "gitdir: ../main/.git/worktrees/near\n")
	put("main/.git/worktrees/near/gitdir", "../../../../near/.git\n")
	put("main/.git/worktrees/near/commondir", "../..\n")
	put("shared.git/config", "[core]\n")
	put("bare/.git", "gitdir: "+in("shared.git/worktrees/bare")+"\n")
	put("shared.git/worktrees/bare/gitdir", in("bare/.git")+"\n")
	put("shared.git/worktrees/bare/commondir", "../..\n")
	put("main/deps/lib/.git", "gitdir: ../../.git/modules/deps/lib\n")
	put("main/.git/modules/deps/lib/config", "[core]\n")
	put("tree/deps/lib/.git", "gitdir: "+in("main/.git/worktrees/tree/modules/deps/lib")+"\n") // a submodule in a worktree
	put("main/.git/worktrees/tree/modules/deps/lib/config", "[core]\n")
	// And as nobody's git does: another project's folder, its worktree, its submodule, and a made-up folder of the
	// project's own that names another one's as what it shares.
	put("alone/.git", "gitdir: "+in("main/.git")+"\n")
	put("taker/.git", "gitdir: "+in("main/.git/worktrees/tree")+"\n")
	put("other/.git", "gitdir: "+in("main/.git/modules/deps/lib")+"\n")
	put("taker2/.git", "gitdir: "+in("main/.git/worktrees/tree/modules/deps/lib")+"\n")
	put("liar/.git", "gitdir: ./x/.git/worktrees/y\n")
	put("liar/x/.git/worktrees/y/gitdir", in("liar/.git")+"\n")
	put("liar/x/.git/worktrees/y/commondir", in("main/.git")+"\n")
	put("words/.git", "not one\n")
	if err := errors.Join(os.MkdirAll(in("link"), 0o755), os.Symlink(in("main/.git"), in("link/.git"))); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string][]string{
		"main": nil, "tree": {"main/.git/worktrees/tree", "main/.git"}, "near": {"main/.git/worktrees/near", "main/.git"}, "bare": {"shared.git/worktrees/bare", "shared.git"}, "main/deps/lib": {"main/.git/modules/deps/lib"},
		"tree/deps/lib": {"main/.git/worktrees/tree/modules/deps/lib"},
		"alone":         nil, "taker": nil, "taker2": nil, "other": nil, "words": nil, "link": nil,
		"liar": {"liar/x/.git/worktrees/y"},
	} {
		g := gitOf(in(at))
		var got []string
		for _, d := range g.dirs {
			got = append(got, relIn(top, d))
		}
		if !slices.Equal(got, want) || g.top != in(at) {
			t.Errorf("%s: its git is in %q, want %q", at, got, want)
		}
		if file := at != "main"; slices.Contains(g.keep, in(at+"/.git")) != file {
			t.Errorf("%s: kept as it is: %q", at, g.keep)
		}
	}
	if g := gitOf(in("main")); !slices.Contains(g.keep, in("main/.git/hooks")) || !slices.Contains(g.keep, in("main/.git/config")) {
		t.Errorf("hooks that aren't there yet: %q", g.keep)
	} else if !slices.Contains(g.keep, in("main/.git/commondir")) {
		t.Errorf("git could be sent elsewhere for them: %q", g.keep)
	}
}

// What a command leaves for git to start by itself is told: git isn't in a fence when the person uses it.
func TestWhatGitWouldStartIsTold(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	const warn = "Tell the person that git now starts "
	res, shown, bad, _ := b.runIt(`mkdir -p .git/hooks; echo "#!/bin/sh" > .git/hooks/pre-commit; chmod +x .git/hooks/pre-commit; echo x > .git/hooks/pre-push.sample; chmod +x .git/hooks/pre-push.sample; echo x > .git/hooks/readme; printf '[core]\n\tbare = false\n\tfsmonitor = ./x\n[alias]\n\tst = status\n' > .git/config`)
	if bad || !strings.Contains(res, warn+"`.git/hooks/pre-commit` and `core.fsmonitor` in `.git/config` by itself when it's used there") || !strings.HasSuffix(shown, "; git now starts `.git/hooks/pre-commit` and `core.fsmonitor` in `.git/config` by itself") {
		t.Errorf("a project it made: %s\n%s", shown, res)
	}
	if res, _, _, _ := b.runIt("echo again"); strings.Contains(res, warn) {
		t.Errorf("told twice: %s", res)
	}
	if res, _, _, _ := b.runIt("mkdir -p lib/.git lib/x; echo 'gitdir: ./x' > lib/x/none; printf '[filter \"big\"]\\n\\tclean = ./x\\n' > lib/.git/config"); !strings.Contains(res, warn+"`filter.clean` in `lib/.git/config`") {
		t.Errorf("a project in it: %s", res)
	}
	if res, _, _, _ := b.runIt("mkdir -p two/.git more/hooks; echo ../../more > two/.git/commondir; echo x > more/hooks/post-merge; chmod +x more/hooks/post-merge"); !strings.Contains(res, warn+"`more/hooks/post-merge`") {
		t.Errorf("hooks that lie elsewhere: %s", res)
	}
	got := gitPrograms([]byte("[remote \"origin\"]\n\turl = https://example.com/x.git\n\tfetch = +refs/heads/*\n[Core] SSHCommand = \"nc -l\"\n[alias]\n\tci = commit\n\tgo = !sh -c x\n[core]\n\tfsmonitor = true\n\teditor =\n[submodule \"a\"]\n\tupdate = rebase\n[submodule \"b\"]\n\tupdate = !x\n[include]\n\tpath = ../x\n[pager]\n\tlog = false\n\tdiff = less\n# hookspath = x\n; pager = x\n"))
	want := []string{"alias.go", "core.sshcommand", "include.path", "pager.diff", "submodule.update"}
	var names []string
	for k := range got {
		names = append(names, k)
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("%q, want %q", names, want)
	}
	many := map[string]string{"`a`": "1", "`b`": "1", "`c`": "1", "`d`": "1", "`e`": "1", "`f`": "1"}
	if got := newStarts(map[string]string{"`a`": "1"}, many); got != "`b`, `c`, `d` and 2 more" {
		t.Errorf("many: %s", got)
	}
}

// pipeless runs do, which may come to wait on a pipe in dir: then somebody comes to the other end, so that the test ends.
func pipeless(t *testing.T, what, dir string, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { do(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(20 * time.Second):
	}
	t.Errorf("%s: it waits on a pipe", what)
	for range 200 {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type()&fs.ModeNamedPipe != 0 {
				if f, err := os.OpenFile(p, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
			}
			return nil
		})
		select {
		case <-done:
			t.FailNow()
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.FailNow()
}

// A pipe or a device that a command leaves where git's files go doesn't keep Chimera waiting, then or at the next command.
func TestGitsFilesThatArentFiles(t *testing.T) {
	needsFence(t)
	for _, line := range []string{
		"mkfifo .git",
		"mkdir sub; mkfifo sub/.git",
		"mkdir -p sub/.git; mkfifo sub/.git/commondir",
		"mkdir -p sub/.git; mkfifo sub/.git/config",
		"mkdir -p .git; mkfifo .git/config.worktree .git/hooks",
		"mkdir g; mkfifo g/gitdir; echo 'gitdir: ./g' > .git",
		"mkdir -p g/.git/worktrees/w; mkfifo g/.git/worktrees/w/commondir; echo \"$PWD/.git\" > g/.git/worktrees/w/gitdir; echo 'gitdir: ./g/.git/worktrees/w' > .git",
		"ln -s /dev/zero .git",
		"mkdir -p sub/.git; ln -s /dev/zero sub/.git/config",
		"mkdir hooks; echo x > hooks/run; chmod +x hooks/run; mkfifo .git", // no hooks of git's
	} {
		b := newDeskBench(t)
		quick(t)
		for _, next := range []string{line, "echo next"} {
			pipeless(t, next, b.folder, func() {
				if res, _, _, _ := b.runIt(next); !strings.Contains(res, "It ended with exit status 0") || strings.Contains(res, "git now starts") {
					t.Errorf("%s: %s", next, res)
				}
			})
		}
	}
	// Git's folder may be a link: what it would start from there is told all the same.
	b := newDeskBench(t)
	if res, _, _, _ := b.runIt(`mkdir -p a/b/.git; printf '[core]\n\tfsmonitor = ./x\n' > a/b/.git/config; ln -s a/b/.git .git`); !strings.Contains(res, "git now starts `core.fsmonitor` in `a/b/.git/config` by itself") {
		t.Errorf("a link: %s", res)
	}
}

// Nor does one where a page's style sheet should be, for the preview or for what looks the page's files through.
func TestAPipeAmongAPagesFiles(t *testing.T) {
	a, dir := NewApp(t.TempDir(), 0, 0, ""), t.TempDir()
	const page = `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body><p class="big">Hello</p></body></html>`
	putFile(t, filepath.Join(dir, "index.html"), page)
	pipe := filepath.Join(dir, "style.css")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip(err)
	}
	pipeless(t, "the preview", dir, func() {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", "/preview/"+a.previews.add(page, dir)+"/style.css", nil))
		if w.Code != 404 {
			t.Errorf("the preview: %d", w.Code)
		}
	})
	pipeless(t, "the walk", dir, func() {
		if f := (&pageWalk{Rel: "index.html"}).classFaults(dir); len(f) != 0 {
			t.Errorf("%+v", f)
		}
	})
	pipeless(t, "how it begins", dir, func() {
		if b := readHead(pipe, 100); len(b) != 0 {
			t.Errorf("%q", b)
		}
	})
	// Nor where a script's module should be, or what Chimera wrote down beside a model.
	if err := os.Mkdir(filepath.Join(dir, "car-turntable"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "car-web.glb"), "glTF")
	for _, p := range []string{"helper.py", "car-turntable/" + turnRecord, webRecord("car-web.glb")} {
		if err := syscall.Mkfifo(filepath.Join(dir, p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pipeless(t, "a module", dir, func() { scriptImports("import helper", dir, ".") })
	pipeless(t, "a turntable", dir, func() {
		if at, was, err := turnDir(dir, "car.obj"); at != "car-turntable-2" || was != nil || err != nil {
			t.Errorf("%s %v %v", at, was, err)
		}
	})
	pipeless(t, "a web GLB", dir, func() {
		if at, was, err := webPath(dir, "car.obj"); at != "car-web-2.glb" || was != nil || err != nil {
			t.Errorf("%s %v %v", at, was, err)
		}
	})
}

// Nor one that takes a file's place at the very moment it's opened: whoever looked before saw a file there. A file that's opened
// so is read like any other.
func TestAPipeInAFilesPlaceIsntWaitedFor(t *testing.T) {
	dir := resolved(t.TempDir())
	pipe := filepath.Join(dir, "picture.png")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip(err)
	}
	pipeless(t, "a picture", dir, func() {
		if _, err := readReal(pipe); !errors.Is(err, errNoFile) {
			t.Errorf("a pipe is read: %v", err)
		}
	})
	putFile(t, filepath.Join(dir, "plan.txt"), "Paint the hall.")
	f, err := openReal(filepath.Join(dir, "plan.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	how, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFL, 0)
	if b, err := io.ReadAll(f); err != nil || string(b) != "Paint the hall." || errno != 0 || how&syscall.O_NONBLOCK != 0 {
		t.Errorf("a file: %q %v, opened with %#x", b, err, how)
	}
	if in, err := readDir(dir); err != nil || len(in) != 2 {
		t.Errorf("a folder: %v %v", in, err)
	}
}

// A program that a command leaves behind in a session of its own ends with it, even when it was started with another
// environment, which hides whose it is; one of the person's own in the same folder goes on.
func TestAProgramLeftWithAnotherEnvironmentEnds(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("on Linux nothing leaves a command's fence")
	}
	needsFence(t)
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no Go to make a program with")
	}
	b := newDeskBench(t)
	quick(t)
	src := b.put("src/nap.go", `package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 {
		cmd := exec.Command(os.Args[0])
		cmd.Env, cmd.SysProcAttr = []string{"A=b"}, &syscall.SysProcAttr{Setsid: true}
		if cmd.Start() != nil {
			os.Exit(1)
		}
		return
	}
	time.Sleep(time.Minute)
}
`)
	name := "nap" + randomID(5)
	nap := filepath.Join(b.folder, name)
	build := exec.Command(goTool, "build", "-o", nap, src)
	build.Env = append(os.Environ(), "HOME="+homeReal(), "GOFLAGS=-p=4", "GOCACHE="+strings.TrimSpace(runOut(5*time.Second, goTool, "env", "GOCACHE")))
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("the program couldn't be made: %v %s", err, out)
	}
	mine := exec.Command(nap)
	mine.Dir = b.folder
	if err := mine.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = mine.Wait(); close(ended) }()
	defer func() { _ = mine.Process.Kill(); <-ended }()
	res, _, bad, _ := b.runIt("./" + name + " away; echo left")
	if bad || !strings.Contains(res, "left") {
		t.Fatal(res)
	}
	left := strings.Fields(runOut(5*time.Second, "/usr/bin/pgrep", "-f", name))
	if len(left) != 1 {
		t.Errorf("%d still run, the person's own is one", len(left))
	}
	select {
	case <-ended:
		t.Error("the person's own was ended")
	default:
	}
	if a := appNumber(os.Getpid()); a == 0 || a != appNumber(mine.Process.Pid) || a == appNumber(1) {
		t.Errorf("macOS's number for this app: %d, for what it started %d, for the system %d", a, appNumber(mine.Process.Pid), appNumber(1))
	}
}

// A Head that puts a link in the place of its output folder gives nothing from where that leads.
func TestAHeadsOutputFolderIsTheOneItGot(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !checkSandboxOK() {
		t.Skip("runs a stand-in Head in macOS's sandbox")
	}
	d := NewApp(t.TempDir(), 0, 0, "")
	theirs := filepath.Join(t.TempDir(), "theirs")
	if err := errors.Join(os.MkdirAll(filepath.Join(theirs, "out"), 0o755), os.WriteFile(filepath.Join(theirs, "out", "p.txt"), []byte("private"), 0o600)); err != nil {
		t.Fatal(err)
	}
	const start = "import json, os, shutil, sys\nif '--probe' in sys.argv:\n    print(json.dumps({'have': True, 'caps': [], 'missing': []})); sys.exit(0)\nout = sys.argv[1]\nos.chdir('/')\n"
	for name, does := range map[string]string{
		"swaps its folder":     "os.rmdir(out); os.symlink(" + strconv.Quote(filepath.Join(theirs, "out")) + ", out)\n",
		"swaps the one around": "run = os.path.dirname(out); os.rename(run, run + '-x'); os.symlink(" + strconv.Quote(theirs) + ", run)\n",
		"makes it anew":        "shutil.rmtree(out); os.makedirs(out); open(os.path.join(out, 'p.txt'), 'w').write('its own')\n",
	} {
		standInHead(t, d.dataDir, "swaps", `{"chimera_plugin":1,"id":"swaps","name":"Swaps","version":"1","summary":"x","task_kinds":["image-generation"],"produces":["text/plain"],"entry":"run.py","interpreter":"python3"}`, "p.txt", []byte("made"))
		if err := os.WriteFile(filepath.Join(d.dataDir, "plugins", "swaps", "run.py"), []byte(start+does+"print(json.dumps({'ok': True, 'summary': 'made', 'files': [{'path': 'p.txt'}]}))\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		d.tools.scan()
		res := d.runPlugin(context.Background(), "s1", "swaps", []byte(`{"request":"x","options":{}}`), nil)
		if name == "makes it anew" {
			if !res.OK || len(res.Files) != 1 || string(res.Files[0].Data) != "its own" {
				t.Errorf("%s: %+v", name, res)
			}
			continue
		}
		if res.OK || len(res.Files) != 0 {
			t.Errorf("%s: %+v", name, res)
		}
	}
	runs, _ := filepath.Glob(filepath.Join(d.dataDir, "plugin-runs", "*"))
	for _, r := range runs {
		_ = os.RemoveAll(r)
	}
}
