package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// linuxFences has this computer be a Linux whose bubblewrap and unshare are stand-ins. Each writes down that it was
// started, and says why it can't while there's a file named after it in the folder this gives.
func linuxFences(t *testing.T, names ...string) (dir string, starts func(name string) int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	dir = t.TempDir()
	for _, name := range names {
		says := map[string]string{"bwrap": "bwrap: setting up uid map: Permission denied", "unshare": "unshare: write failed /proc/self/uid_map: Operation not permitted"}[name]
		script := "#!/bin/sh\necho \"$*\" >> '" + dir + "/" + name + ".log'\n[ ! -e '" + dir + "/no-" + name + "' ] || { echo 'something before it' >&2; echo '" + says + "' >&2; exit 1; }\n" +
			"while [ $# -gt 0 ] && [ \"$1\" != -- ]; do shift; done\nshift\n[ \"$1\" != true ] || exit 0\n[ \"$1 $2\" != '/bin/sh -c' ] || exit 0\nexec \"$@\"\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	system, says, tryFor := sandboxOS, appArmorSays, fenceTryFor
	fenceTryFor = time.Minute // (a stand-in's first start takes a while when much goes on)
	forget := func() {
		for _, f := range []*fenceTry{tryBwrap, tryUnshare} {
			f.mu.Lock()
			f.path, f.why, f.tried = "", "", time.Time{}
			f.mu.Unlock()
		}
	}
	forget()
	sandboxOS, appArmorSays = "linux", filepath.Join(dir, "apparmor")
	t.Cleanup(func() { sandboxOS, appArmorSays, fenceTryFor = system, says, tryFor; forget() })
	return dir, func(name string) int {
		b, _ := os.ReadFile(filepath.Join(dir, name+".log"))
		return strings.Count(string(b), "\n")
	}
}

func putFile(t *testing.T, path, words string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(words), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A bubblewrap that's installed but can't start (Ubuntu 24.04 allows it nothing) is as good as none: what needs a
// sandbox isn't started in one that can only fail, and everybody hears the reason it gives.
func TestABubblewrapThatCantStartIsNoFence(t *testing.T) {
	b := newDeskBench(t)
	dir, starts := linuxFences(t, "bwrap", "unshare")
	putFile(t, filepath.Join(dir, "no-bwrap"), "")
	putFile(t, filepath.Join(dir, "no-unshare"), "")
	putFile(t, appArmorSays, "1\n")
	const why = "bubblewrap can't start here: setting up uid map: Permission denied; Ubuntu's AppArmor keeps it from that, and Chimera's guide says under Linux how to allow it"
	for range 5 {
		if checkSandboxOK() || canSandbox() {
			t.Fatal("it counts as a sandbox")
		}
	}
	if b, u := starts("bwrap"), starts("unshare"); b != 1 || u != 1 {
		t.Errorf("tried %d and %d times, for ten questions", b, u)
	}
	if got := noSandboxHere(); got != why {
		t.Errorf("the reason: %s", got)
	}

	// Scripts and Heads get no command line that can only fail.
	if argv, _, ok := linuxSandbox("/usr/bin/python3", nil, t.TempDir()); ok {
		t.Errorf("a script would be started with %q", argv)
	}
	if argv, _, ok := linuxPluginSandbox("/bin/sh", nil, nil, []string{t.TempDir()}, nil, t.TempDir(), false, false); ok {
		t.Errorf("a Head would be started with %q", argv)
	}
	if argv, ok := (cmdFence{folder: b.folder}).wrap([]string{"true"}); ok {
		t.Errorf("a command would be started with %q", argv)
	}

	// A command is asked about every time, with the reason, and no yes for the chat.
	for range 2 {
		res, _, bad, asked := b.runIt("echo hello there")
		if len(asked) != 1 || asked[0].Chat != "" || !strings.Contains(strings.Join(asked[0].Lines, "\n"), "Nothing holds a command back on this computer ("+why+"): it can change or send anything you could.") {
			t.Fatalf("asked %+v", asked)
		}
		if bad || !strings.Contains(res, "hello there") {
			t.Errorf("run without a fence after a yes: %s", res)
		}
	}
	b.put("Documents/Chimera/My chat/a.py", "print(1)\n")
	if res, shown, bad, _ := b.call("run_script", `{"path":"a.py"}`); !bad || res != "Nothing was run: this computer can't make the sandbox scripts run in ("+why+")." {
		t.Errorf("run_script: %s (%s)", res, shown)
	}
	a := checkApp(t, Config{CheckResults: true})
	if _, says := a.scriptBlocker("run_python", pyScript(8, "import os")); says != "this computer can't make a sandbox for it ("+why+")" {
		t.Errorf("a long task's check: %s", says)
	}
	page, _ := engineApp(t, nil)
	if v := page.buildState().Settings.NoSandbox; v != why {
		t.Errorf("the page hears %q", v)
	}
	if _, says := a.turntableBlender(); says != "this computer can't run Blender in a sandbox ("+why+")" {
		t.Errorf("a turntable: %s", says)
	}

	// Without Ubuntu's restriction it's only what bubblewrap says, and with nothing installed what to install.
	putFile(t, appArmorSays, "0\n")
	if got := noSandboxHere(); got != "bubblewrap can't start here: setting up uid map: Permission denied" {
		t.Errorf("where AppArmor has nothing against it: %s", got)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if got := noFenceWhy(); got != "it needs bubblewrap: sudo apt install bubblewrap" || bwrapStuck() != "" {
		t.Errorf("without bubblewrap: %s", got)
	}
}

// One that hangs is no fence either.
func TestABubblewrapThatHangsIsNoFence(t *testing.T) {
	dir, _ := linuxFences(t, "bwrap")
	putFile(t, filepath.Join(dir, "bwrap"), "#!/bin/sh\nexec /bin/sleep 60\n")
	was := fenceTryFor
	fenceTryFor = 200 * time.Millisecond
	t.Cleanup(func() { fenceTryFor = was })
	if checkSandboxOK() || bwrapStuck() != "bubblewrap can't start here: it didn't end" {
		t.Errorf("said: %s", bwrapStuck())
	}
}

// Once the person has put it right the next command runs in its fence, without starting Chimera again. What only shows
// it on the page, every few seconds, doesn't start bubblewrap for that.
func TestABubblewrapPutRightIsAFenceAgain(t *testing.T) {
	dir, starts := linuxFences(t, "bwrap", "unshare")
	putFile(t, filepath.Join(dir, "no-bwrap"), "")
	if checkSandboxOK() || !canSandbox() {
		t.Fatal("unshare's is enough for a Head, and for nothing else")
	}
	if argv, _, ok := linuxPluginSandbox("/bin/sh", nil, nil, []string{t.TempDir()}, nil, t.TempDir(), false, false); !ok || filepath.Base(argv[0]) != "unshare" {
		t.Errorf("a Head beside a bubblewrap that can't start: %q", argv)
	}
	was := fenceAgain
	fenceAgain = 0
	t.Cleanup(func() { fenceAgain = was })
	if err := os.Remove(filepath.Join(dir, "no-bwrap")); err != nil {
		t.Fatal(err)
	}
	n := starts("bwrap")
	for range 5 {
		if checkSandboxOK() {
			t.Fatal("tried again for the page")
		}
	}
	if starts("bwrap") != n {
		t.Error("started for the page, every few seconds")
	}
	if !canFence() || !checkSandboxOK() || bwrapStuck() != "" {
		t.Errorf("put right, and still no fence: %s", bwrapStuck())
	}
	if argv, ok := (cmdFence{folder: dir}).wrap([]string{"true"}); !ok || argv[0] != filepath.Join(dir, "bwrap") {
		t.Errorf("a command: %q", argv)
	}
	n = starts("bwrap")
	for range 5 {
		canFence()
	}
	if starts("bwrap") != n {
		t.Error("one that works is tried each time")
	}
}

// A Head says why it can't run here, and can once there's a sandbox, without its probe being due.
func TestHeadsSayWhyThereIsNoSandbox(t *testing.T) {
	dir, _ := linuxFences(t, "bwrap", "unshare")
	putFile(t, filepath.Join(dir, "no-bwrap"), "")
	putFile(t, filepath.Join(dir, "no-unshare"), "")
	a := checkApp(t, Config{})
	head := filepath.Join(a.dataDir, "plugins", "says")
	if err := os.MkdirAll(head, 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(head, "plugin.json"), `{"chimera_plugin":1,"id":"says","name":"Says","version":"1","summary":"x","produces":["text/plain"],"entry":"run.sh","interpreter":"sh"}`)
	putFile(t, filepath.Join(head, "run.sh"), `echo '{"have": true}'`)
	a.tools.plugins = a.tools.scanPlugins(false)
	p := a.tools.plugins["says"]
	if p == nil || !p.Probe.Have || p.Err != "this computer can't sandbox Heads (bubblewrap can't start here: setting up uid map: Permission denied). You can choose to run them without one: Settings → Heads." {
		t.Fatalf("the Head: %+v", p)
	}
	for range 2 { // as it was looked at, and as it's found when it's to run
		if got := a.runPlugin(context.Background(), "step-1", "says", nil, nil); !strings.Contains(got.Error, "can't sandbox Heads (bubblewrap can't start here: setting up uid map: Permission denied).") {
			t.Errorf("asked for: %+v", got)
		}
		p.Err = ""
	}
	p.Err = noSandboxNote()
	was := assetPlatform
	assetPlatform = "linux/amd64"
	t.Cleanup(func() { assetPlatform = was })
	if n := allowHeadsNote(); !strings.HasPrefix(n, "Installed. Chimera can't sandbox Heads on this PC: bubblewrap can't start here: setting up uid map: Permission denied. Until then Heads run here only once you allow them") {
		t.Errorf("its row: %s", n)
	}
	_ = os.Remove(filepath.Join(dir, "no-bwrap"))
	old := fenceAgain
	fenceAgain = 0
	t.Cleanup(func() { fenceAgain = old })
	fencesAgain()
	if p := a.tools.scanPlugins(false)["says"]; p == nil || p.Err != "" {
		t.Errorf("once there's a sandbox: %+v", p)
	}
}
