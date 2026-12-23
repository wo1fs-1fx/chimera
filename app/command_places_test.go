//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What a command left in the caches or in the place of its folder leads nothing of Chimera's own elsewhere.
func TestWhatChimeraWritesForACommandIsItsOwn(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	cache := filepath.Join(b.a.dataDir, "command-cache")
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
	// A cache that's a link, however that came about, is made anew; what it led to stays as it was.
	if err := errors.Join(os.RemoveAll(cache), os.Symlink(filepath.Join(b.home, "Documents"), cache)); err != nil {
		t.Fatal(err)
	}
	if res, _, _, _ := b.runIt(`perl -e 'open F, "<", "$ENV{HOME}/Documents/plan.txt" or die "closed: $!"; print <F>'; echo x > "${GOCACHE%/*}/x"`); !strings.Contains(res, "closed: ") {
		t.Errorf("read through the cache: %s", res)
	}
	if st, err := os.Lstat(cache); err != nil || !st.IsDir() || fileOrDir(filepath.Join(b.home, "Documents", "x")) || b.read("Documents/plan.txt") != "The plan.\n" {
		t.Errorf("the cache: %v %v", st, err)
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
	// And as nobody's git does: another project's folder, its worktree, its submodule, and a made-up folder of the
	// project's own that names another one's as what it shares.
	put("alone/.git", "gitdir: "+in("main/.git")+"\n")
	put("taker/.git", "gitdir: "+in("main/.git/worktrees/tree")+"\n")
	put("other/.git", "gitdir: "+in("main/.git/modules/deps/lib")+"\n")
	put("liar/.git", "gitdir: ./x/.git/worktrees/y\n")
	put("liar/x/.git/worktrees/y/gitdir", in("liar/.git")+"\n")
	put("liar/x/.git/worktrees/y/commondir", in("main/.git")+"\n")
	put("words/.git", "not one\n")
	if err := errors.Join(os.MkdirAll(in("link"), 0o755), os.Symlink(in("main/.git"), in("link/.git"))); err != nil {
		t.Fatal(err)
	}
	for at, want := range map[string][]string{
		"main": nil, "tree": {"main/.git/worktrees/tree", "main/.git"}, "near": {"main/.git/worktrees/near", "main/.git"}, "bare": {"shared.git/worktrees/bare", "shared.git"}, "main/deps/lib": {"main/.git/modules/deps/lib"},
		"alone": nil, "taker": nil, "other": nil, "words": nil, "link": nil,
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
