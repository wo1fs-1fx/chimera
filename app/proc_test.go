package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// madeUpProc puts files in /proc's place.
func madeUpProc(t *testing.T, files map[string]string) string {
	t.Helper()
	was := procDir
	t.Cleanup(func() { procDir = was })
	procDir = t.TempDir()
	for name, words := range files {
		at := filepath.Join(procDir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		putFile(t, at, words)
	}
	return procDir
}

// procListens is /proc/net/tcp with these ports listened on, and one connection.
func procListens(ports ...int) string {
	var b strings.Builder
	b.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
	for i, p := range ports {
		fmt.Fprintf(&b, "%4d: 0100007F:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 3123%d 1 0000000000000000 100 0 0 10 0\n", i, p, i)
	}
	fmt.Fprintf(&b, "%4d: 0100007F:9C40 0100007F:1D2E 01 00000000:00000000 02:000005DC 00000000  1000        0 31239 2 0000000000000000 20 4 30 10 -1\n", len(ports))
	return b.String()
}

func TestThePortsInUseOnEachSystem(t *testing.T) {
	madeUpProc(t, map[string]string{
		"self/net/tcp": procListens(7470, 8080),
		"self/net/tcp6": "  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
			"   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41234 1 0000000000000000 100 0 0 10 0\n" +
			"   1: 00000000000000000000000001000000:2CAA 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41235 1 0000000000000000 100 0 0 10 0\n   2: half a li",
	})
	shellOf(t, "linux")
	if got := listening(); !slices.Equal(got, []int{7470, 8080, 11434}) {
		t.Errorf("on Linux: %v", got)
	}
	procDir = filepath.Join(t.TempDir(), "none")
	if got := listening(); len(got) != 0 {
		t.Errorf("with nothing to read: %v", got)
	}

	bin := t.TempDir()
	putFile(t, filepath.Join(bin, "netstat"), "#!/bin/sh\n[ \"$*\" = -an ] || exit 1\ncat <<'X'\r\n\r\nAktive Verbindungen\r\n\r\n  Proto  Lokale Adresse         Remoteadresse          Status\r\n"+
		"  TCP    0.0.0.0:135            0.0.0.0:0              ABHÖREN\r\n  TCP    127.0.0.1:7470         0.0.0.0:0              ABHÖREN\r\n  TCP    127.0.0.1:7470         127.0.0.1:50123        HERGESTELLT\r\n"+
		"  TCP    192.0.2.7:50124        198.51.100.4:443       HERGESTELLT\r\n  TCP    [::]:135               [::]:0                 ABHÖREN\r\n  TCP    [::1]:11434            [::]:0                 ABHÖREN\r\n"+
		"  UDP    0.0.0.0:5353           *:*                    \r\nX\n")
	if err := os.Chmod(filepath.Join(bin, "netstat"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	shellOf(t, "windows")
	if got := listening(); !slices.Equal(got, []int{135, 7470, 11434}) {
		t.Errorf("on Windows: %v", got)
	}
}

// A command that only speaks of a server that was there before it isn't one: its answer comes.
func TestAServerThatWasThereIsNobodysCommand(t *testing.T) {
	b := newDeskBench(t)
	quick(t)
	defer b.a.stopAllCommands()
	was := canFence
	t.Cleanup(func() { canFence = was })
	canFence = func() bool { return false }
	shellOf(t, "linux")
	there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the person's own") }))
	defer there.Close()
	p := there.Listener.Addr().(*net.TCPAddr).Port
	madeUpProc(t, map[string]string{"self/net/tcp": procListens(22, p)})
	for _, says := range []string{fmt.Sprintf("Asking http://localhost:%d for a summary", p), fmt.Sprintf("Error: listen EADDRINUSE: address already in use 127.0.0.1:%d", p)} {
		res, _, bad, _ := b.runIt(fmt.Sprintf("echo '%s'; sleep 1; echo 'THE ANSWER: forty-two'", says))
		if bad || !strings.Contains(res, "THE ANSWER: forty-two") || strings.Contains(res, "left running") {
			t.Errorf("%s: %s", says, res)
		}
	}

	// In a network of its own the same port is another one.
	dir, err := os.MkdirTemp("/tmp", "chi") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	stop, err := inFence(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	r := &cmdRun{fence: cmdFence{closed: []int{p}}}
	if got := r.serves([]int{p}); got != 0 {
		t.Errorf("one in use before it began is its own: %d", got)
	}
	r.fence.door = dir
	if got := r.serves([]int{p}); got == 0 {
		t.Error("its own server, at a port that's in use outside, isn't found")
	} else {
		r.shows.Close()
	}
}
