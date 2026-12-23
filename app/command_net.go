package main

// The ways in and out of a command's fence (command_fence.go).
//
// Out: with the person's tick a command may use the internet, but only through a small proxy of Chimera's own,
// which the tools find in their environment as they would a company's. It connects to public addresses only
// (safeDial): a command never reaches the router, a printer or another computer on the person's network, whatever
// name it asks for, and Chimera can say which sites it talked to. It answers only who has its password, which that
// one command gets.
//
// In and out on Linux: bubblewrap gives a command a network of its own, where nothing of this computer's is. So
// Chimera's own program runs in there first (chimera --in-fence), starts the command, and passes connections
// through two files in a folder they share: in.sock, for whoever opens a server the command left running, and a
// file for each port outside that the command may reach.

import (
	"bufio"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// webDoor is one command's way to the internet.
type webDoor struct {
	ln    net.Listener
	srv   *http.Server
	token string
	out   *http.Transport

	mu    sync.Mutex
	hosts []string // the sites it reached, in order
	not   []string // and those it wasn't let reach
}

func newWebDoor() (*webDoor, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	d := &webDoor{ln: ln, token: randomID(16), out: &http.Transport{Proxy: nil, DialContext: safeDial, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second}}
	d.srv = &http.Server{Handler: d, ReadHeaderTimeout: 15 * time.Second}
	go func() { _ = d.srv.Serve(ln) }()
	return d, nil
}

func (d *webDoor) port() int { return d.ln.Addr().(*net.TCPAddr).Port }

// url is what the tools are given: http_proxy and its kin.
func (d *webDoor) url() string {
	return fmt.Sprintf("http://chimera:%s@127.0.0.1:%d", d.token, d.port())
}

func (d *webDoor) close() {
	if d != nil {
		_ = d.srv.Close()
		d.out.CloseIdleConnections()
	}
}

// reached are the sites the command talked to, and those it wasn't let.
func (d *webDoor) reached() (hosts, not []string) {
	if d == nil {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.hosts), slices.Clone(d.not)
}

func (d *webDoor) note(list *[]string, host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if host = shortLine(strings.ToLower(host), 100); !slices.Contains(*list, host) && len(*list) < 50 {
		*list = append(*list, host)
	}
}

// webPorts says whether a port is one a site or a package's home is on: not mail's, nor a computer's own services.
func webPorts(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && (n == 80 || n == 443 || n > 1023 && n < 65536)
}

func (d *webDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, given, _ := strings.Cut(r.Header.Get("Proxy-Authorization"), " ")
	b, _ := base64.StdEncoding.DecodeString(given)
	if _, pass, _ := strings.Cut(string(b), ":"); subtle.ConstantTimeCompare([]byte(pass), []byte(d.token)) != 1 {
		w.Header().Set("Proxy-Authenticate", `Basic realm="chimera"`)
		http.Error(w, "this way out belongs to another command", http.StatusProxyAuthRequired)
		return
	}
	target := r.Host
	if r.Method != http.MethodConnect {
		if r.URL.Scheme != "http" || r.URL.Host == "" {
			http.Error(w, "Chimera passes on http and https only", http.StatusBadRequest)
			return
		}
		target = r.URL.Host
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		host, port = strings.Trim(target, "[]"), "80"
	}
	if !webPorts(port) {
		d.note(&d.not, host+":"+port)
		http.Error(w, "Chimera doesn't let a command reach port "+port, http.StatusForbidden)
		return
	}
	if r.Method == http.MethodConnect {
		d.tunnel(w, r, host, port)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range []string{"Proxy-Authorization", "Proxy-Connection", "Connection", "Keep-Alive", "Te", "Trailer", "Upgrade"} {
		out.Header.Del(h)
	}
	res, err := d.out.RoundTrip(out)
	if err != nil {
		d.refuse(w, host, err)
		return
	}
	defer res.Body.Close()
	d.note(&d.hosts, host)
	for k, vs := range res.Header {
		w.Header()[k] = vs
	}
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(flushing{w}, res.Body)
}

// refuse answers for a site that couldn't be reached, or may not be: an address on the person's own network.
func (d *webDoor) refuse(w http.ResponseWriter, host string, err error) {
	why := err.Error()
	if strings.Contains(why, "its local network") {
		d.note(&d.not, host)
		why = host + " is on this computer or its local network, which a command doesn't reach"
	}
	http.Error(w, "Chimera couldn't reach "+host+": "+why, http.StatusBadGateway)
}

func (d *webDoor) tunnel(w http.ResponseWriter, r *http.Request, host, port string) {
	c, err := safeDial(r.Context(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		d.refuse(w, host, err)
		return
	}
	defer c.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no tunnel here", http.StatusInternalServerError)
		return
	}
	in, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer in.Close()
	d.note(&d.hosts, host)
	if _, err := in.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	passOn(in, buf.Reader, c)
}

// flushing sends each piece on as it comes: a tool shows its progress by it.
type flushing struct{ w http.ResponseWriter }

func (f flushing) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}

// passOn carries a connection's bytes both ways until both are done. from is what was read of a already.
func passOn(a net.Conn, from io.Reader, b net.Conn) {
	done := make(chan struct{}, 2)
	half := func(to net.Conn, r io.Reader) {
		_, _ = io.Copy(to, r)
		if h, ok := to.(interface{ CloseWrite() error }); ok {
			_ = h.CloseWrite()
		} else {
			_ = to.Close()
		}
		done <- struct{}{}
	}
	go half(b, from)
	go half(a, b)
	<-done
	<-done
}

// ---------- through a wall: a network of its own (Linux) ----------

const (
	doorIn   = "in.sock"
	doorOpen = '+' // the server answers: what follows is the connection
)

// outName is the shared file for a port outside.
func outName(port int) string { return fmt.Sprintf("out-%d.sock", port) }

// letOut serves, outside the fence, the ports of this computer the command inside may reach.
func letOut(dir string, ports []int) (stop func(), err error) {
	var all []net.Listener
	stop = func() {
		for _, l := range all {
			_ = l.Close()
		}
	}
	for _, p := range ports {
		ln, err := net.Listen("unix", filepath.Join(dir, outName(p)))
		if err != nil {
			stop()
			return nil, err
		}
		all = append(all, ln)
		go serveDoor(ln, func(c net.Conn) {
			to, err := dialHere(p)
			if err != nil {
				return
			}
			defer to.Close()
			passOn(c, c, to)
		})
	}
	return stop, nil
}

func serveDoor(ln net.Listener, each func(net.Conn)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() { defer c.Close(); each(c) }()
	}
}

// dialHere connects to a server on this computer, by either of its own addresses.
func dialHere(port int) (net.Conn, error) {
	var last error
	for _, h := range []string{"127.0.0.1", "::1"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(h, strconv.Itoa(port)), 2*time.Second)
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// dialInside connects, from outside, to a server in the fence whose door is dir.
func dialInside(dir string, port int) (net.Conn, error) {
	c, err := net.DialTimeout("unix", filepath.Join(dir, doorIn), 2*time.Second)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintf(c, "%d\n", port); err != nil {
		c.Close()
		return nil, err
	}
	b := make([]byte, 1)
	if _, err := io.ReadFull(c, b); err != nil || b[0] != doorOpen {
		c.Close()
		return nil, errors.New("nothing answers there")
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

// showInside puts a server in the fence on this computer's own address (or, with wide, on all of them), at the
// same port where that's free.
func showInside(dir string, port int, wide bool) (ln net.Listener, err error) {
	host := "127.0.0.1"
	if wide {
		host = ""
	}
	if ln, err = net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port))); err != nil {
		if ln, err = net.Listen("tcp", net.JoinHostPort(host, "0")); err != nil {
			return nil, err
		}
	}
	go serveDoor(ln, func(c net.Conn) {
		to, err := dialInside(dir, port)
		if err != nil {
			return
		}
		defer to.Close()
		passOn(c, c, to)
	})
	return ln, nil
}

// shellGone is a file at the door: the shell in the fence has ended well, and what it started in the background goes on.
const shellGone = "shell-gone"

var fenceGoesOn = procGoesOn // tests have no /proc

// runInFence is chimera --in-fence <folder> <ports> -- <command…>: the other side of the door, inside. It ends as
// the command does, and everything in there with it: so it stays as long as something of a command that worked does.
func runInFence(args []string) int {
	at := slices.Index(args, "--")
	if at != 2 || len(args) < 4 {
		fmt.Fprintln(os.Stderr, "chimera --in-fence <folder> <ports> -- <command>")
		return 2
	}
	stop, err := inFence(args[0], args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "Chimera's fence couldn't open its door:", err)
		return 126
	}
	defer stop()
	cmd := exec.Command(args[3], args[4:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		for s := range sig {
			_ = cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	var exit *exec.ExitError
	switch {
	case err == nil:
		if fenceGoesOn() && os.WriteFile(filepath.Join(args[0], shellGone), nil, 0o600) == nil {
			for wait := 50 * time.Millisecond; fenceGoesOn(); wait = min(2*wait, 2*time.Second) {
				time.Sleep(wait)
			}
		}
		return 0
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode()
	}
	return 1
}

// inFence opens the door's inner side: dir's in.sock for who comes in, and a server on each port that leads out.
func inFence(dir, ports string) (stop func(), err error) {
	var all []net.Listener
	stop = func() {
		for _, l := range all {
			_ = l.Close()
		}
	}
	ln, err := net.Listen("unix", filepath.Join(dir, doorIn))
	if err != nil {
		return nil, err
	}
	all = append(all, ln)
	go serveDoor(ln, func(c net.Conn) {
		r := bufio.NewReaderSize(c, 64)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := r.ReadString('\n')
		port, bad := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || bad != nil {
			return
		}
		_ = c.SetReadDeadline(time.Time{})
		to, err := dialHere(port)
		if err != nil {
			_, _ = c.Write([]byte{'-'})
			return
		}
		defer to.Close()
		if _, err := c.Write([]byte{doorOpen}); err == nil {
			passOn(c, r, to)
		}
	})
	for _, s := range strings.Split(ports, ",") {
		p, err := strconv.Atoi(s)
		if err != nil {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", s))
		if err != nil {
			continue // the command's own server may want it
		}
		all = append(all, ln)
		go serveDoor(ln, func(c net.Conn) {
			to, err := net.DialTimeout("unix", filepath.Join(dir, outName(p)), 2*time.Second)
			if err != nil {
				return
			}
			defer to.Close()
			passOn(c, c, to)
		})
	}
	return stop, nil
}

// ---------- what listens on this computer ----------

// answersHere says whether something on this computer takes connections at a port.
func answersHere(port int) bool {
	c, err := dialHere(port)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// answers4 is answersHere for 127.0.0.1 alone.
func answers4(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// passThrough shows, at a port of 127.0.0.1, a server that listens on this computer's other own address only.
func passThrough(port int) (net.Listener, error) {
	if !answersHere(port) {
		return nil, errors.New("no connection")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go serveDoor(ln, func(c net.Conn) {
		to, err := dialHere(port)
		if err != nil {
			return
		}
		defer to.Close()
		passOn(c, c, to)
	})
	return ln, nil
}

// answersWide says whether a port answers at this computer's address on its network too: then every device there
// can reach it, not only this computer.
func answersWide(port int) bool {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.IsLoopback() || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
			continue
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(n.IP.String(), strconv.Itoa(port)), time.Second)
		if err == nil {
			c.Close()
			return true
		}
		return false // one address says it for all
	}
	return false
}

// netstatPorts are the ports the programs pick says listen on, as Windows lists them.
func netstatPorts(pick func(pid string) bool) (out []int) {
	// TCP  127.0.0.1:7470  0.0.0.0:0  LISTENING  4312. (That word is in the person's own language.)
	for _, l := range strings.Split(runOut(5*time.Second, "netstat", "-ano"), "\n") {
		if f := strings.Fields(l); len(f) >= 4 && f[0] == "TCP" && (f[2] == "0.0.0.0:0" || f[2] == "[::]:0") && pick(f[len(f)-1]) {
			if _, p, err := splitPort(f[1]); err == nil && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// listening are the ports in use on this computer, from its own list of them.
func listening() []int {
	var out []int
	add := func(addr string) {
		if i := strings.LastIndexAny(addr, ".:"); i >= 0 {
			if p, err := strconv.Atoi(addr[i+1:]); err == nil && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	switch commandOS {
	case "linux":
		return procPorts("self", nil)
	case "windows":
		return netstatPorts(func(string) bool { return true })
	}
	for _, l := range strings.Split(runOut(3*time.Second, "/usr/sbin/netstat", "-an", "-p", "tcp"), "\n") {
		if f := strings.Fields(l); len(f) >= 6 && f[5] == "LISTEN" {
			add(f[3])
		}
	}
	return out
}
