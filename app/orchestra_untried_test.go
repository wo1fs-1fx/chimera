package main

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The orchestrator's own tests try it as it will be once it's ready.
func init() { orchestratorTried = true }

// Until it is, nobody gets at it: not by a message, whatever the settings say, and not by the settings. An open program
// doesn't wait for it: chats work in one, too (programs_chat.go).
func TestTheOrchestratorCantBeSwitchedOnYet(t *testing.T) {
	orchestratorTried = false
	defer func() { orchestratorTried = true }()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.Orchestrator = true }) // it was tried here once
	if _, err := a.gens.Start(chatReq{Message: "A site for a bakery", Orchestra: true}); err == nil || !strings.Contains(err.Error(), "still in the making") {
		t.Errorf("a message: %v", err)
	}
	call := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Chimera", "1")
		w := httptest.NewRecorder()
		a.buildRoutes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, says := call("GET", "/api/state", ""); code != 200 || !strings.Contains(says, `"orchestrator":false`) {
		t.Errorf("the state says that it's on: %d", code)
	}
	a.updateConfig(func(c *Config) { c.Orchestrator = false })
	post := func(path, body string) (int, string) { return call("POST", path, body) }
	if code, says := post("/api/settings", `{"orchestrator":true,"reply_max":4096}`); code != 409 || !strings.Contains(says, "still in the making") || a.config().Orchestrator || a.config().ReplyMax != 0 {
		t.Errorf("the settings: %d %s %v", code, says, a.config().Orchestrator)
	}
	if code, says := post("/api/settings", `{"orchestrator":false}`); code != 200 {
		t.Errorf("switched off: %d %s", code, says)
	}
	a.programs.knows = []outsideProgram{{ID: "gone", Name: "Gone"}}
	if code, says := post("/api/programs/gone", `{"on":true}`); code != 404 || !strings.Contains(says, "Gone's server isn't on this computer") {
		t.Errorf("a program: %d %s", code, says)
	}
	if code, says := post("/api/programs/gone", `{"on":false}`); code != 200 {
		t.Errorf("a program switched off: %d %s", code, says)
	}
}

// A copy whose orchestrator can be switched on says that it's no release, and a release says what it always did, which the
// tool that packs one reads (make_kit.py).
func TestATrialBuildSaysSo(t *testing.T) {
	was := trialBuild
	t.Cleanup(func() { trialBuild = was })
	trialBuild = ""
	want := Version
	if b := builtWords(); b != "" {
		want += " built " + b
	}
	if got := versionWords(); got != want {
		t.Errorf("a release: %q, not %q", got, want)
	}
	trialBuild = "a trial build, not a release"
	if got := versionWords(); got != want+" (a trial build, not a release)" {
		t.Errorf("a trial build: %q", got)
	}
}

// A program that takes code from whoever knocks is out of a command's reach, though it's a server of the person's and the
// command names it. The listener stands for Blender's add-on.
func TestACommandDoesntReachAProgramThatTakesCode(t *testing.T) {
	needsFence(t)
	b := newDeskBench(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var mu sync.Mutex
	got := 0
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			d, _ := io.ReadAll(io.LimitReader(c, 1<<16))
			c.Close()
			mu.Lock()
			got += len(d)
			mu.Unlock()
		}
	}()
	b.answer = "chat"
	b.put("Documents/Chimera/My chat/tell.pl", `use IO::Socket::INET; my $s = IO::Socket::INET->new(PeerAddr => $ARGV[0]) or die "no way there: $!"; print $s "code"; print "sent\n";`)
	line := fmt.Sprintf("perl tell.pl localhost:%d", l.Addr().(*net.TCPAddr).Port)
	b.a.programs.knows = nil
	if res, _, _, _ := b.runIt(line); !strings.Contains(res, "sent") {
		t.Errorf("a server of the person's: %s", res)
	}
	mu.Lock()
	got = 0
	mu.Unlock()
	b.a.programs.knows = []outsideProgram{{ID: "modeler", Name: "Modeler", Port: l.Addr().(*net.TCPAddr).Port}}
	res, _, _, _ := b.runIt(line)
	mu.Lock()
	defer mu.Unlock()
	if got != 0 || !strings.Contains(res, "no way there") {
		t.Errorf("it was given %d bytes: %s", got, res)
	}
}
