//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a line starts in the background (a server, and then a question to it) goes on when the line has ended, or
// doesn't: in this computer's fence, in Linux's, and on a Linux computer without one.

// The tests' own program is Chimera's inside a fence. In a stand-in for one (linuxRoom) the group's first program isn't
// number 1, and there may be no /proc: ps tells there.
func init() {
	if len(os.Args) < 2 || os.Args[1] != "--in-fence" {
		return
	}
	if me, group := strconv.Itoa(os.Getpid()), strconv.Itoa(syscall.Getpgrp()); group != "1" {
		fenceGoesOn = func() bool {
			return slices.ContainsFunc(strings.Split(runOut(5*time.Second, "ps", "-ax", "-o", "pid=,ppid=,pgid="), "\n"), func(l string) bool {
				f := strings.Fields(l)
				return len(f) == 3 && f[2] == group && f[0] != group && f[0] != me && f[1] != me
			})
		}
	}
	os.Exit(runInFence(os.Args[2:]))
}

// linuxRoom puts a stand-in in bubblewrap's place, which runs what it's given: like the real one it ends with its first
// program, and everything that program started with it.
func linuxRoom(t *testing.T) {
	t.Helper()
	dir, _ := linuxFences(t)
	shellOf(t, "linux")
	putFile(t, filepath.Join(dir, "bwrap"), `#!/usr/bin/perl
while (@ARGV) {
	my $is = shift @ARGV;
	last if $is eq '--';
	symlink $ARGV[0], $ARGV[1] if $is eq '--ro-bind' && $ARGV[1] =~ m{/door/chimera$};
}
my $first = fork;
if (!$first) { exec @ARGV; exit 127 }
waitpid $first, 0;
my $how = $?;
exit($how >> 8) if getpgrp(0) != $$; # Chimera only tries it, in a group that isn't its own
for (`+"`ps -ax -o pid=,pgid=`"+`) {
	my ($pid, $group) = split;
	kill 'KILL', $pid if $group == getpgrp(0) && $pid != $$;
}
exit($how & 127 ? 1 : $how >> 8);
`)
	short, err := os.MkdirTemp("/tmp", "chi") // the door's path has to be short
	if err == nil {
		err = os.Chmod(filepath.Join(dir, "bwrap"), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	t.Setenv("TMPDIR", short)
}

// linuxBare is a Linux computer without a fence.
func linuxBare(t *testing.T) {
	t.Helper()
	was := canFence
	t.Cleanup(func() { canFence = was })
	canFence = func() bool { return false }
	shellOf(t, "linux")
}

// askServer asks a server at a port of this computer, once it's there, and prints its answer.
func askServer(port any) string {
	return fmt.Sprintf(`perl -MIO::Socket::INET -e 'for (1..200) {my $c=IO::Socket::INET->new(PeerAddr=>"127.0.0.1",PeerPort=>%v); if ($c) {print $c "GET /x HTTP/1.0\r\n\r\n"; print <$c>; exit 0} select undef,undef,undef,0.05} exit 9'`, port)
}

func TestAServerInTheBackgroundGoesOn(t *testing.T) {
	for name, on := range map[string]func(*testing.T){
		"in this computer's fence": needsFence,
		"in Linux's fence":         linuxRoom,
		"on Linux without a fence": linuxBare,
	} {
		t.Run(name, func(t *testing.T) {
			b := newDeskBench(t)
			on(t)
			quick(t)
			defer b.a.stopAllCommands()
			server := func() (line string, port int) {
				port = aPort(t)
				return perlServer("127.0.0.1", port, fmt.Sprintf("Local: http://localhost:%d/", port)) + " & ", port
			}

			line, p := server()
			res, _, bad, _ := b.runIt(line + askServer(p))
			g := regexp.MustCompile(`it was left running: number 1, at http://localhost:(\d+)\.`).FindStringSubmatch(res)
			if bad || g == nil || !strings.Contains(res, "<h1>hello</h1>") {
				t.Fatalf("a server, and a question to it: %s", res)
			}
			// It's on the page, counts as one that runs, and the chat's next command reaches it.
			if v := b.a.commands.views(); len(v) != 1 || v[0].URL != "http://localhost:"+g[1] || b.a.commands.going("") != 1 {
				t.Fatalf("the page is told %+v", v)
			}
			if res, _, bad, _ := b.runIt(askServer(g[1])); bad || !strings.Contains(res, "<h1>hello</h1>") {
				t.Errorf("the next command asks it: %s", res)
			}
			if res, _, bad, asked := b.runIt(line + askServer(p)); bad || len(asked) != 0 || !strings.Contains(res, "It's running already: number 1") {
				t.Errorf("the same line again: %s", res)
			}
			b.a.stopChatCommands(b.ts.permits.chat)
			if len(b.a.commands.views()) != 0 || answersHere(p) {
				t.Error("stopped, it goes on")
			}

			// Its answer still comes when it ends by itself, and a program that's no server is stopped after a moment. Both
			// ended as their shell did, and when it did.
			if res, _, bad, _ = b.runIt("(sleep 0.4; echo later) & echo now"); bad || !strings.Contains(res, "It ended with exit status 0 (it worked) in 0.") || !strings.Contains(res, "now\nlater\n") {
				t.Errorf("something that takes a moment longer: %s", res)
			}
			res, _, bad, _ = b.runIt("sleep 300 & echo it is $!")
			g = regexp.MustCompile(`it is (\d+)`).FindStringSubmatch(res)
			if bad || g == nil || !strings.Contains(res, "It ended with exit status 0 (it worked) in 0.") {
				t.Fatalf("no server: %s", res)
			}
			if pid, _ := strconv.Atoi(g[1]); syscall.Kill(pid, 0) == nil {
				t.Error("it goes on, and nobody knows")
			}

			// A line that failed leaves nothing, and neither does one that runs tests: its server was for them.
			line, p = server()
			if res, _, bad, _ = b.runIt(line + askServer(p) + "; exit 3"); !bad || !strings.Contains(res, "It ended with exit status 3") || answersHere(p) {
				t.Errorf("a line that failed: %s", res)
			}
			line, p = server()
			began := time.Now()
			if res, _, bad, _ = b.runIt("echo test; " + line + askServer(p)); bad || !strings.Contains(res, "It ended with exit status 0") || answersHere(p) || time.Since(began) >= commandMax {
				t.Errorf("a test run, after %s: %s", time.Since(began), res)
			}
			if n := b.a.commands.going(""); n != 0 {
				t.Errorf("%d are left", n)
			}
		})
	}
}

// A server that takes leave of the line that started it (redis-server --daemonize yes) ends with it all the same: on
// Linux it's known by its environment, which the system shows.
func TestAServerThatLeftIsFoundOnLinux(t *testing.T) {
	b := newDeskBench(t)
	linuxBare(t)
	quick(t)
	dir := madeUpProc(t, nil)
	p := aPort(t)
	leaves := func(says string) string {
		return fmt.Sprintf(`perl -MPOSIX -MIO::Socket::INET -e '$|=1; my $s=IO::Socket::INET->new(LocalAddr=>"127.0.0.1",LocalPort=>%d,Listen=>5,ReuseAddr=>1) or die "no socket: $!"; exit if fork; POSIX::setsid(); mkdir "%s/$$"; open my $e, ">", "%s/$$/environ"; print $e join("\0", map {"$_=$ENV{$_}"} sort keys %%ENV), "\0"; close $e; open STDOUT, ">", "/dev/null"; open STDERR, ">", "/dev/null"; open my $u, ">", "up"; close $u; alarm 60; while (my $c=$s->accept) {close $c}'; while [ ! -e up ]; do sleep 0.05; done; rm up; echo %s`, p, dir, dir, says)
	}
	other := exec.Command("sleep", "60") // another chat's
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Process.Kill(); _ = other.Wait() }()
	if err := os.Mkdir(filepath.Join(dir, strconv.Itoa(other.Process.Pid)), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, strconv.Itoa(other.Process.Pid), "environ"), "HOME=/\x00CHIMERA_COMMAND=another\x00")
	if res, _, bad, _ := b.runIt(leaves("started")); bad || !strings.Contains(res, "It ended with exit status 0") || !strings.Contains(res, "started") {
		t.Fatalf("%s", res)
	}
	waitFor(t, "it to end with its line", func() bool { return !answersHere(p) })
	ended := make(chan struct{})
	go func() { _, _ = other.Process.Wait(); close(ended) }()
	select {
	case <-ended:
		t.Error("another command's program was ended with it")
	case <-time.After(200 * time.Millisecond):
	}
}

// A server that doesn't say where it is is found by what its programs listen on, on each system.
func TestTheProgramsOfACommandAndTheirPorts(t *testing.T) {
	stat := func(pid, parent, group int) string {
		return fmt.Sprintf("%d (node (dev)) S %d %d %d 0 -1 4194304 2000 0 0 0 1 1 7 8 20 0 12 0 5000 100000000 2500\n", pid, parent, group, group)
	}
	me := os.Getpid()
	dir := madeUpProc(t, map[string]string{
		"500/stat": stat(500, 1, 500), "501/stat": stat(501, 500, 500), // a command without a fence
		"502/stat": stat(502, 1, 502),                                  // another program
		"600/stat": stat(600, 1, 600), "601/stat": stat(601, 600, 601), // a fence, and its first program inside
		"self/net/tcp": procListens(3000, 3001, 3002), "601/net/tcp": procListens(5000), "601/net/tcp6": procListens(5001),
		fmt.Sprintf("%d/stat", me): stat(me, 1, 1), "1/stat": stat(1, 0, 1),
	})
	for at, to := range map[string]string{"501/fd/3": "socket:[31231]", "501/fd/4": "/dev/null", "502/fd/3": "socket:[31230]"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(at)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, filepath.Join(dir, at)); err != nil {
			t.Fatal(err)
		}
	}
	if got := procGroupPorts(500, false); !slices.Equal(got, []int{3001}) {
		t.Errorf("without a fence: %v", got)
	}
	if got := procGroupPorts(600, true); !slices.Equal(got, []int{5000, 5001}) {
		t.Errorf("in a fence: %v", got)
	}
	if got := procGroupPorts(700, false); len(got) != 0 {
		t.Errorf("one that's gone: %v", got)
	}

	// Inside a fence what the shell left is what's in its group, but for the fence's first program and Chimera's.
	if procGoesOn() {
		t.Error("nothing goes on")
	}
	if err := os.Mkdir(filepath.Join(dir, "9"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "9", "stat"), stat(9, 1, 9)) // it left the group
	if procGoesOn() {
		t.Error("one that left the group counts")
	}
	putFile(t, filepath.Join(dir, "9", "stat"), stat(9, 1, 1))
	if !procGoesOn() {
		t.Error("what goes on isn't seen")
	}
	procDir = filepath.Join(dir, "none")
	if procGoesOn() {
		t.Error("without /proc everything goes on")
	}

	bin := t.TempDir()
	putFile(t, filepath.Join(bin, "netstat"), "#!/bin/sh\n[ \"$*\" = -ano ] || exit 1\nprintf '  TCP    127.0.0.1:3000   0.0.0.0:0   LISTENING   41\\r\\n  TCP    [::1]:3001   [::]:0   LISTENING   412\\r\\n  TCP    127.0.0.1:3002   127.0.0.1:50123   ESTABLISHED   412\\r\\n'\n")
	if err := os.Chmod(filepath.Join(bin, "netstat"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if got := netstatPorts(func(pid string) bool { return pid == "412" }); !slices.Equal(got, []int{3001}) {
		t.Errorf("on Windows: %v", got)
	}
}
