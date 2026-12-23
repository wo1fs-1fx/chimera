//go:build !windows

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// What other programs were started with, and their environment, stays theirs: people keep their keys there. A program
// in a fence sees itself and what it started, whatever group of programs that is in.
func TestOtherProgramsEnvironmentIsTheirs(t *testing.T) {
	if os.Getenv("STANDIN_WITH_A_KEY") != "" { // the other program: this one, started again
		time.Sleep(time.Minute)
		return
	}
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's fence: bubblewrap gives each a list of programs of its own (TestBubblewrapHidesOtherPrograms)")
	}
	perl, _ := filepath.Glob("/usr/bin/perl5.[0-9]*") // /usr/bin/perl starts it, which a script's fence doesn't let it
	if len(perl) == 0 {
		t.Skip("no perl to look with")
	}
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	theirs := exec.Command(os.Args[0], "-test.run=^TestOtherProgramsEnvironmentIsTheirs$", "--", "a-word-of-theirs")
	theirs.Env = []string{"STANDIN_WITH_A_KEY=made-up-123", "HOME=" + b.home}
	if err := theirs.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = theirs.Process.Kill(); _ = theirs.Wait() }()
	pid := fmt.Sprint(theirs.Process.Pid)
	const look = `
for my $pid (@ARGV) {
  for my $how (49, 38) { # KERN_PROCARGS2 and the older KERN_PROCARGS
    my ($mib, $n, $buf) = (pack("iii", 1, $how, $pid), pack("Q", 1 << 20), "\0" x (1 << 20));
    if (syscall(202, $mib, 3, $buf, $n, 0, 0) != 0) { print "$pid: closed\n"; next }
    $buf = substr($buf, 0, unpack("Q", $n));
    print "$pid: open", ($buf =~ /made-up-123/ ? ", its key" : ""), ($buf =~ /a-word-of-theirs/ ? ", its words" : ""), "\n";
  }
}
`
	at := b.put("Documents/Chimera/My chat/look.pl", look)
	open := pid + ": open, its key, its words\n"
	read := func() string { out, _ := exec.Command(perl[0], at, pid).CombinedOutput(); return string(out) }
	waitFor(t, "the other program to be there", func() bool { return strings.Count(read(), open) == 2 })
	closed := func(what, out string) {
		t.Helper()
		if strings.Count(out, pid+": closed\n") != 2 || strings.Contains(out, "made-up-123") {
			t.Errorf("%s: %s", what, out)
		}
	}
	res, _, bad, _ := b.runIt("perl look.pl " + pid)
	closed("a command", res)
	if res, _, bad, _ = b.runIt(`set -m; sleep 5 & perl look.pl $! $$ | sed "s/^$!:/child:/; s/^$$:/shell:/"; kill $!; nohup echo "nohup starts things"`); bad ||
		strings.Count(res, "child: open\n") != 2 || strings.Count(res, "shell: open\n") != 2 || !strings.Contains(res, "\nnohup starts things\n") {
		t.Errorf("a command's own programs: %s", res)
	}
	// A script, and a Head, which may start others: pgrep asks a program of macOS's own.
	dir := resolved(t.TempDir())
	putFile(t, filepath.Join(dir, "look.pl"), look)
	run := func(argv []string, ok bool) string {
		t.Helper()
		if !ok {
			t.Fatal("no fence")
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	argv, _, ok := sandboxedWith(perl[0], []string{"look.pl", pid}, dir)
	closed("a script", run(argv, ok))
	argv, _, ok = macPluginSandbox("/bin/sh", []string{"-c", "perl look.pl " + pid + "; pgrep -lf a-word-of-theirs || echo none"}, []string{dir}, []string{dir}, nil, pluginNet{})
	if out := run(argv, ok); !strings.Contains(out, "none\n") || strings.Contains(out, "a-word-of-theirs") {
		t.Errorf("a Head's pgrep: %s", out)
	} else {
		closed("a Head", out)
	}
	if p := macScriptProfile("/usr/bin/python3", dir); !strings.Contains(p, `(global-name "com.apple.sysmond")`) {
		t.Errorf("what pgrep asks is open to a script:\n%s", p)
	}
}

// On Linux a program's own /proc shows it no others: each fence of bubblewrap's has a list of programs of its own.
func TestBubblewrapHidesOtherPrograms(t *testing.T) {
	dir := t.TempDir()
	for what, argv := range map[string][]string{
		"a command": cmdFence{folder: dir, tmp: dir, cache: dir}.bwrapArgs("bwrap"),
		"a script":  bwrapScriptArgs("bwrap", "/usr/bin/python3", nil, dir),
		"a Head":    bwrapArgs("bwrap", "/usr/bin/python3", nil, nil, []string{dir}, nil, false, false),
	} {
		all := " " + strings.Join(argv, " ") + " "
		if i, j := strings.Index(all, " --ro-bind / / "), strings.LastIndex(all, " --proc /proc "); !strings.Contains(all, " --unshare-all ") || i < 0 || j < i {
			t.Errorf("%s sees other programs: %s", what, all)
		}
	}
}

// lsof finds a server the command itself started; one that's somebody else's isn't taken for a free port.
func TestWhatACommandSeesOfPorts(t *testing.T) {
	needsFence(t)
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("no lsof")
	}
	b := newDeskBench(t)
	quick(t)
	defer b.a.stopAllCommands()
	const hint = "a program it doesn't list may be running all the same."
	p := aPort(t)
	res, _, bad, _ := b.runIt(fmt.Sprintf("%s > said.txt & sleep 1; lsof -nP -iTCP:%d -sTCP:LISTEN; kill $!", perlServer("127.0.0.1", p, "up"), p))
	if bad || !strings.Contains(res, fmt.Sprintf(":%d (LISTEN)", p)) {
		t.Errorf("its own: %s", res)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	at := ln.Addr().(*net.TCPAddr).Port
	for _, line := range []string{fmt.Sprintf("lsof -nP -iTCP:%d -sTCP:LISTEN || echo free", at), fmt.Sprintf("lsof -ti:%d | xargs kill", at)} {
		if res, _, _, _ = b.runIt(line); strings.Contains(res, "LISTEN)") || !strings.Contains(res, hint) {
			t.Errorf("%s: %s", line, res)
		}
	}
	if res, _, _, _ = b.runIt("echo lsofa"); strings.Contains(res, hint) {
		t.Errorf("nothing was looked for: %s", res)
	}
}

// What people run most goes on as it did in there: programs that start others, wait for them and look at them.
func TestEverydayProgramsRunInAFence(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	commandMax = time.Minute // (a compiler's first start takes a while)
	const in = "Documents/Chimera/My chat/"
	b.put(in+"package.json", `{"name": "lamps", "version": "1.0.0", "scripts": {"test": "node test.js"}}`)
	b.put(in+"test.js", `const { execFileSync, fork } = require("child_process");
if (process.send) process.exit(3);
console.log("sum", execFileSync(process.execPath, ["-p", "6 * 7"]).toString().trim(), process.memoryUsage().rss > 0);
fork(__filename).on("exit", (n) => console.log("child", n));
`)
	b.put(in+"pool.py", "import multiprocessing as m\ndef f(x): return x * x\nif __name__ == '__main__':\n    with m.get_context('spawn').Pool(2) as p: print(p.map(f, range(4)))\n")
	b.put(in+"a.c", "#include <stdio.h>\nint main(void) { puts(\"from c\"); return 0; }\n")
	b.put(in+"a.swift", "print(\"from swift\")\n")
	path := toolPath(b.home, "")
	for _, c := range [][3]string{ // what it needs, the line, what it prints
		{"node", "node test.js", "sum 42 true\nchild 3\n"},
		{"npm", "npm test --silent", "sum 42 true\nchild 3\n"},
		{"python3", "python3 pool.py", "[0, 1, 4, 9]\n"},
		{"git", "git init -q r && cd r && echo a > a && git add a && git -c user.name=Alex -c user.email=alex@example.com commit -qm first && git gc -q && git log --format=%s", "first\n"},
		{"cc", "cc a.c -o a && ./a", "from c\n"},
		{"swiftc", "swiftc a.swift -o s && ./s", "from swift\n"},
	} {
		there := false
		for _, dir := range filepath.SplitList(path) {
			there = there || fileOrDir(filepath.Join(dir, c[0]))
		}
		if !there || c[0] != "node" && c[0] != "npm" && runtime.GOOS == "darwin" && !developerTools() {
			continue
		}
		if res, _, bad, _ := b.runIt(c[1]); bad || !strings.Contains(res, "```\n"+c[2]+"```") {
			t.Errorf("%s: %s", c[1], res)
		}
	}
}

// Apple's own tools put a file together in a folder all programs of the person's share. Theirs in it are open to a command,
// and nobody else's.
func TestApplesToolsWriteInAFence(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's fence")
	}
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	b.put("Documents/Chimera/My chat/a.txt", "Dear Sam\n")
	if res, _, bad, _ := b.runIt("textutil -convert html a.txt && grep -c Sam a.html"); bad || !strings.Contains(res, "```\n1\n```") {
		t.Errorf("textutil: %s", res)
	}
	theirs := filepath.Join(macTemp(), "TemporaryItems", "NSIRD_Letters_"+randomID(4))
	if err := errors.Join(os.MkdirAll(theirs, 0o700), os.WriteFile(filepath.Join(theirs, "letter.txt"), []byte("my secret plan"), 0o600)); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(theirs)
	at := "T=$(getconf DARWIN_USER_TEMP_DIR)TemporaryItems/" + filepath.Base(theirs) // (a path it names is asked about)
	for _, line := range []string{at + `; cat "$T/letter.txt"`, at + `; echo x > "$T/new.txt"`} {
		if res, _, _, _ := b.runIt(line); !strings.Contains(res, "Operation not permitted") || strings.Contains(res, "my secret plan") || fileExists(filepath.Join(theirs, "new.txt")) {
			t.Errorf("%s: %s", line, res)
		}
	}
	if res, _, _, _ := b.runIt("echo 'swift build: sandbox-exec: sandbox_apply: Operation not permitted'; exit 1"); !strings.Contains(res, "Run it again with --disable-sandbox") {
		t.Errorf("Swift's own fence: %s", res)
	}
}

// A project's own src/users/admin isn't somebody's home folder. A backup's copy of one is, also in a chat's folder.
func TestAProjectsUsersArentHomeFolders(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	quick(t)
	const in = "Documents/Chimera/My chat/"
	b.put(in+"src/users/admin/library/a.ts", "export const a = 1\n")
	b.put(in+"app/home/alex/.ssh/config", "a made-up one\n")
	for line, want := range map[string]string{"cat src/users/admin/library/a.ts": "export const a = 1", "cat app/home/alex/.ssh/config": "a made-up one"} {
		if res, _, bad, _ := b.runIt(line); bad || !strings.Contains(res, want) {
			t.Errorf("%s: %s", line, res)
		}
	}
	b.put(in+"old/Users/alex/Desktop/a.txt", "x\n")
	b.put(in+"old/Users/alex/Documents/a.txt", "x\n")
	b.put(in+"old/Users/alex/.ssh/config", "a real one\n")
	if res, _, bad, _ := b.runIt("cat old/Users/alex/.ssh/config"); !bad || strings.Contains(res, "a real one") {
		t.Errorf("a backup's: %s", res)
	}
}

// A picture drawn on the processor, by a command.
func TestRealBlenderDrawsInACommandsFence(t *testing.T) {
	needsFence(t)
	blender := vmcRealBlender(t)
	b := newDeskBench(t)
	b.put("Documents/Chimera/My chat/draw.py", `import bpy, os
s = bpy.context.scene
s.render.engine, s.cycles.device, s.cycles.samples = "CYCLES", "CPU", 1
s.render.resolution_x = s.render.resolution_y = 16
s.render.filepath = os.path.join(os.getcwd(), "small.png")
bpy.ops.render.render(write_still=True)
print("drawn")
`)
	res, _, bad, _ := b.runIt("'" + blender + "' -b --factory-startup --python-exit-code 1 --python draw.py")
	if pic := b.read("Documents/Chimera/My chat/small.png"); bad || !strings.Contains(res, "\ndrawn\n") || !strings.HasPrefix(pic, "\x89PNG") {
		t.Errorf("%d bytes of a picture: %s", len(pic), res)
	}
}
