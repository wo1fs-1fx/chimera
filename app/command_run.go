package main

// Running a model's command (run_command): a shell with nothing to type into it, in its fence, with an environment
// made for it, followed until it ends, its two minutes are over, or it turns out to be a server: one that printed
// an address on this computer which answers. Everything it started ends with it, and with Chimera, however that ends.

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ( // tests set their own
	commandMax   = 2 * time.Minute        // the longest one runs
	commandQuiet = 3 * time.Second        // a server that answers has to be quiet this long before it's left alone
	commandGrace = 3 * time.Second        // what one that's asked to stop gets before it's killed
	commandTick  = 200 * time.Millisecond // how often it's looked at
)

const commandKeeps = 256 << 10 // of what it prints, the end

// cmdRun is a command that runs, or ran.
type cmdRun struct {
	id     string
	cmd    *exec.Cmd
	out    *cmdOutput
	fence  cmdFence
	fenced bool
	wide   bool // the person let other devices reach what it serves
	tests  bool // it runs tests: a server it starts for them is no reason to leave it
	web    *webDoor
	began  time.Time

	exited chan struct{} // the shell has ended
	silent chan struct{} // nothing it started holds its output any more
	exit   int           // its exit status, once exited is closed
	tooBig bool          // it was ended for the memory it took (once exited is closed)
	ended  time.Time

	port    int         // where it serves, on this computer (0: it doesn't)
	shows   closer      // Linux: the listener that shows a server inside the fence
	watch   *childWatch // ends it with Chimera
	mem     *hog        // ends it when it fills the memory up (runaway.go)
	outside func()      // Linux: the ports outside it may reach

	grace    time.Duration // what it gets when it's asked to stop
	stopOnce sync.Once
	stopped  chan struct{} // everything of it is gone
}

type closer interface{ Close() error }

// commandGroups are the groups of programs the commands that run are in, each by the number of its first.
var commandGroups sync.Map

// startCommand starts line in the fence's folder. online gives it the internet, through a way out of its own. The
// fence's temporary folder and doors are made here, and go when the command is stopped or ends.
func startCommand(line string, f cmdFence, fenced, online, wide bool) (*cmdRun, error) {
	r := &cmdRun{id: randomID(8), grace: commandGrace, out: &cmdOutput{last: time.Now()}, fenced: fenced, wide: wide, tests: testRun.MatchString(line), exited: make(chan struct{}), silent: make(chan struct{}), stopped: make(chan struct{}), exit: -1}
	ok := false
	defer func() {
		if !ok {
			r.tidy()
		}
	}()
	tmp, err := os.MkdirTemp("", "chi-cmd-")
	if err != nil {
		return nil, err
	}
	f.tmp = resolved(tmp)
	r.fence = f
	for _, dir := range []string{filepath.Dir(f.cache), f.cache} {
		if err := ownFolder(dir); err != nil {
			return nil, err
		}
	}
	_ = os.Chtimes(f.cache, time.Time{}, time.Now()) // the ones unused longest go first (tidyCommandCache)
	argv := commandShell(line)
	if fenced {
		if online {
			if r.web, err = newWebDoor(); err != nil {
				return nil, err
			}
			f.proxy = r.web.port()
		}
		if sandboxOS == "linux" { // it has a network of its own: Chimera's program keeps the door in there
			f.door = filepath.Join(f.tmp, "door")
			if err := os.Mkdir(f.door, 0o700); err != nil {
				return nil, err
			}
			ports := slices.Clone(f.open)
			if f.proxy > 0 {
				ports = append(ports, f.proxy)
			}
			if r.outside, err = letOut(f.door, ports); err != nil {
				return nil, err
			}
			list := make([]string, len(ports))
			for i, p := range ports {
				list[i] = strconv.Itoa(p)
			}
			argv = append([]string{filepath.Join(f.door, "chimera"), "--in-fence", f.door, strings.Join(list, ","), "--"}, argv...)
		}
		r.fence = f
		wrapped, can := f.wrap(argv)
		if !can {
			return nil, fmt.Errorf("this computer can't make the fence commands run in")
		}
		argv = wrapped
	}
	argv = fewer(argv)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = f.folder
	cmd.Env = commandEnv(r.id, line, f, r.web, wide)
	commandGroup(cmd)
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = wr, wr
	r.cmd, r.began = cmd, time.Now()
	err = cmd.Start()
	wr.Close()
	if err != nil {
		rd.Close()
		return nil, err
	}
	ok = true
	commandGroups.Store(strconv.Itoa(cmd.Process.Pid), r.id)
	r.watch, r.mem = startWatchdog(cmd, ""), watchMemory(cmd)
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := rd.Read(buf)
			r.out.Write(buf[:n])
			if err != nil {
				break
			}
		}
		rd.Close()
		close(r.silent)
	}()
	go func() {
		_ = cmd.Wait()
		if s := cmd.ProcessState; s != nil {
			r.exit = s.ExitCode()
		}
		r.ended, r.tooBig = time.Now(), r.mem.stop()
		if at := r.wentOn(); !at.IsZero() {
			r.exit, r.ended = 0, at
		}
		close(r.exited)
	}()
	return r, nil
}

// wentOn is when the shell in a fence ended and something it started in the background went on there; else nothing.
// (Elsewhere that's seen by exited, and by what's still there: groupThere.)
func (r *cmdRun) wentOn() (at time.Time) {
	if r.fence.door != "" {
		if st, err := os.Lstat(filepath.Join(r.fence.door, shellGone)); err == nil {
			at = st.ModTime()
		}
	}
	return at
}

// tidy takes away what was made for it.
func (r *cmdRun) tidy() {
	if r.shows != nil {
		_ = r.shows.Close()
	}
	if r.outside != nil {
		r.outside()
	}
	r.web.close()
	r.watch.stop()
	if r.fence.tmp != "" {
		if err := os.RemoveAll(r.fence.tmp); err != nil {
			log.Printf("command: its temporary folder stays: %v", err)
		}
	}
}

// stop ends it and everything it started, and comes back once that's done.
func (r *cmdRun) stop() {
	r.stopOnce.Do(func() {
		if groupThere(r.cmd) {
			if runtime.GOOS == "windows" {
				killTree(r.cmd) // with what it started, while it's known whose that is
			}
			_ = terminateGroup(r.cmd)
			for until := time.Now().Add(r.grace); time.Now().Before(until) && groupThere(r.cmd); {
				time.Sleep(20 * time.Millisecond)
			}
			killTree(r.cmd)
		}
		commandGroups.Delete(strconv.Itoa(r.cmd.Process.Pid))
		stopStrays(r) // what left its group
		select {      // the last it had to say
		case <-r.silent:
		case <-time.After(500 * time.Millisecond):
		}
		<-r.exited
		r.tidy()
		close(r.stopped)
	})
	<-r.stopped
}

// over says whether it has ended, and what it started in the background too.
func (r *cmdRun) over() bool {
	select {
	case <-r.exited:
		return !groupThere(r.cmd)
	default:
		return false
	}
}

// How following a command came out.
const (
	cmdEnded   = "ended"
	cmdLeft    = "left"    // a server: it's running on
	cmdTooLong = "long"    // stopped after commandMax
	cmdStopped = "stopped" // the person stopped the reply
	cmdWide    = "wide"    // a server every device on the network could reach, which nobody had allowed: stopped
)

// follow waits until the command ends, or turns out to be a server.
func (r *cmdRun) follow(ctx context.Context, tick func()) string {
	until := r.began.Add(commandMax)
	t := time.NewTicker(commandTick)
	defer t.Stop()
	exited := r.exited
	var gone time.Time // the shell ended, and something it started in the background goes on
	var up time.Time   // it answers since then
	for {
		select {
		case <-ctx.Done():
			r.stop()
			return cmdStopped
		case <-exited:
			exited = nil
			select { // what's still on its way
			case <-r.silent:
			case <-time.After(300 * time.Millisecond):
			}
			if !groupThere(r.cmd) || r.exit != 0 {
				r.stop()
				return cmdEnded
			}
			gone = time.Now()
		case <-t.C:
			if exited != nil && !r.wentOn().IsZero() {
				exited, gone = nil, time.Now()
			}
		}
		if tick != nil {
			tick()
		}
		if r.port == 0 {
			r.port = r.serves(r.out.portsSaid())
		}
		if r.port > 0 {
			if !r.wide && answersWide(r.port) {
				r.stop()
				return cmdWide
			}
			if up.IsZero() {
				up = time.Now()
			}
			if !r.tests && (r.out.quiet() >= commandQuiet || time.Since(up) >= 5*commandQuiet) { // some print all the time
				return cmdLeft
			}
		}
		if !gone.IsZero() && (r.port == 0 || r.tests) && (!groupThere(r.cmd) || time.Since(gone) > commandGrace) {
			r.stop()
			return cmdEnded
		}
		if time.Now().After(until) {
			if r.port == 0 { // a server that didn't say where it is
				r.port = r.serves(r.groupPorts())
			}
			if r.port > 0 && (r.wide || !answersWide(r.port)) {
				return cmdLeft
			}
			r.stop()
			return cmdTooLong
		}
	}
}

// serves is the first of these ports that answers and is this command's own: not one in use before it began, nor
// one of Chimera's. (In a network of its own, behind a door, none of those are.)
func (r *cmdRun) serves(ports []int) int {
	for _, p := range ports {
		if r.fence.door == "" && slices.Contains(r.fence.closed, p) || slices.Contains(r.fence.open, p) || p == r.fence.proxy {
			continue
		}
		if r.fence.door == "" {
			if answersHere(p) {
				return p
			}
			continue
		}
		c, err := dialInside(r.fence.door, p)
		if err != nil {
			continue
		}
		c.Close()
		ln, err := showInside(r.fence.door, p, r.wide)
		if err != nil {
			continue
		}
		r.shows = ln
		_, port, _ := splitPort(ln.Addr().String())
		return port
	}
	return 0
}

func splitPort(addr string) (host string, port int, err error) {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return addr, 0, fmt.Errorf("no port in %s", addr)
	}
	port, err = strconv.Atoi(addr[i+1:])
	return addr[:i], port, err
}

// groupPorts are the ports its programs listen on, as the computer lists them.
func (r *cmdRun) groupPorts() (out []int) {
	switch commandOS {
	case "linux":
		return procGroupPorts(r.cmd.Process.Pid, r.fence.door != "")
	case "windows":
		its := jobPrograms(r.cmd)
		return netstatPorts(func(pid string) bool { return slices.Contains(its, pid) })
	}
	for _, l := range strings.Split(runOut(4*time.Second, "/usr/sbin/lsof", "-nP", "-a", "-g", strconv.Itoa(r.cmd.Process.Pid), "-iTCP", "-sTCP:LISTEN", "-Fn"), "\n") {
		if n, ok := strings.CutPrefix(l, "n"); ok {
			if _, p, err := splitPort(n); err == nil && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// ---------- what it prints ----------

// cmdOutput keeps the end of what a command prints, and the ports of the addresses in it.
type cmdOutput struct {
	mu    sync.Mutex
	buf   []byte
	cut   bool // the start is gone
	n     int64
	told  int64 // how much of it the model has had
	last  time.Time
	ports []int
}

var (
	// "Local: http://localhost:5173/", "http://0.0.0.0:8000/", "http://[::]:8000/". Another host's address isn't its own.
	addressSaid = regexp.MustCompile(`(?i)\bhttps?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]|\[::ffff:127\.0\.0\.1\]):(\d{2,5})\b`)
	// "Listening on port 3000", "Server running on :8080", "Serving HTTP on 0.0.0.0 port 8000".
	portSaid = regexp.MustCompile(`(?i)\b(?:listening|listen|running|started|serving|serve|available|ready|server|port)\b[^\n]{0,60}?(?:\bport\b\s*[:=]?\s*|[\s*@]:|localhost:|127\.0\.0\.1:|0\.0\.0\.0:)(\d{2,5})\b`)
	ansiCode = regexp.MustCompile("\x1b\\[[0-9;:?<=>]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b[@-Z\\\\^_=>c78]")
)

func (o *cmdOutput) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	from := max(0, len(o.buf)-400) // an address may come in two pieces
	o.buf = append(o.buf, p...)
	o.n += int64(len(p))
	o.last = time.Now()
	if len(o.ports) < 20 {
		s := ansiCode.ReplaceAllString(string(o.buf[from:]), "")
		for _, re := range []*regexp.Regexp{addressSaid, portSaid} {
			for _, g := range re.FindAllStringSubmatch(s, 20) {
				if n, err := strconv.Atoi(g[1]); err == nil && n > 0 && n < 65536 && !slices.Contains(o.ports, n) {
					o.ports = append(o.ports, n)
				}
			}
		}
	}
	if len(o.buf) > commandKeeps {
		o.buf, o.cut = append([]byte(nil), o.buf[len(o.buf)-commandKeeps/2:]...), true
	}
	return len(p), nil
}

func (o *cmdOutput) portsSaid() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.ports)
}

func (o *cmdOutput) quiet() time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Since(o.last)
}

// tell is the end of what it printed, as text: at most most characters. since gives only what came after the last
// time it was told. more says whether there was more before it.
func (o *cmdOutput) tell(most int, since bool) (text string, more bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	b := o.buf
	if fresh := o.n - o.told; since && fresh < int64(len(b)) {
		b = b[int64(len(b))-fresh:]
	}
	more = o.cut && len(b) == len(o.buf)
	o.told = o.n
	s := plainOutput(string(b))
	if r := []rune(s); len(r) > most {
		s, more = string(r[len(r)-most:]), true
		if i := strings.IndexByte(s, '\n'); i >= 0 && i < len(s)/2 { // from a whole line on
			s = s[i+1:]
		}
	}
	return s, more
}

// plainOutput is what a terminal would show of a program's output in the end: no colours, a line that was written
// over again and again (a progress bar) once.
func plainOutput(s string) string {
	s = ansiCode.ReplaceAllString(strings.ToValidUTF8(s, "\ufffd"), "")
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			l = l[j+1:]
		}
		lines[i] = strings.Map(func(r rune) rune {
			if r < ' ' && r != '\t' || r == 0x7f {
				return -1
			}
			return r
		}, l)
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// ---------- its environment ----------

// commandShell is the shell a line runs in.
func commandShell(line string) []string {
	if commandOS == "windows" {
		// npm, npx and what npm installs are scripts there, which Windows as it comes runs none of. (Bypass is for this one
		// process, and changes no setting.)
		return []string{"powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			"$ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[Text.Encoding]::UTF8\n" + line + "\nif ($LASTEXITCODE) { exit $LASTEXITCODE }"}
	}
	sh := "/bin/sh"
	if _, err := os.Stat("/bin/bash"); err == nil && commandOS == "linux" { // a Mac's sh is bash
		sh = "/bin/bash"
	}
	return []string{sh, "-c", line}
}

// passedOn are what a command gets of Chimera's own environment: the language, and where a few tools are.
var passedOn = regexp.MustCompile(`^(LANG|LC_[A-Z]+|TZ|USER|LOGNAME|JAVA_HOME|ANDROID_HOME|ANDROID_SDK_ROOT|GOROOT|DOTNET_ROOT|NVM_DIR|PYENV_ROOT|RBENV_ROOT|VOLTA_HOME|SDKMAN_DIR|DEVELOPER_DIR)$`)

// secretName is a variable's name that likely holds a key: on Windows, where a program needs most of the rest.
var secretName = regexp.MustCompile(`(?i)(key|token|secret|passw|credential|cookie|session|auth)`)

// commandEnv is what a command finds in its environment: nothing of the person's keys, no way to ask for anything,
// and caches that are Chimera's own.
func commandEnv(id, line string, f cmdFence, web *webDoor, wide bool) []string {
	home := homeDir()
	var env []string
	set := func(k, v string) {
		for i, kv := range env {
			if strings.HasPrefix(kv, k+"=") {
				env[i] = k + "=" + v
				return
			}
		}
		env = append(env, k+"="+v)
	}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if k != "" && (passedOn.MatchString(k) || runtime.GOOS == "windows" && !secretName.MatchString(k) && !strings.HasPrefix(strings.ToUpper(k), "CHIMERA")) {
			set(k, v)
		}
	}
	if os.Getenv("LANG") == "" && runtime.GOOS != "windows" { // an app opened from the Finder has none, and output would lose its accents
		set("LANG", map[bool]string{true: "en_US.UTF-8", false: "C.UTF-8"}[runtime.GOOS == "darwin"])
	}
	set("HOME", home)
	set("PATH", toolPath(home, f.python))
	set("PWD", f.folder)
	set("CHIMERA_COMMAND", id) // what it started is known by it (stopStrays)
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		set(k, f.tmp)
	}
	for k, v := range map[string]string{
		"SHELL": "/bin/sh", "TERM": "dumb", "NO_COLOR": "1", "CLICOLOR": "0", "PAGER": "cat", "GIT_PAGER": "cat", "MANPAGER": "cat", "LESS": "-FRX",
		"EDITOR": "true", "VISUAL": "true", "GIT_EDITOR": "true", "GIT_TERMINAL_PROMPT": "0", "GIT_SSH_COMMAND": "ssh -oBatchMode=yes", "BROWSER": "none",
		"PYTHONUNBUFFERED": "1", "PYTHONIOENCODING": "utf-8", "PIP_NO_INPUT": "1", "PIP_DISABLE_PIP_VERSION_CHECK": "1", "DEBIAN_FRONTEND": "noninteractive",
		"npm_config_fund": "false", "npm_config_audit": "false", "npm_config_update_notifier": "false", "npm_config_progress": "false",
		"HOMEBREW_NO_AUTO_UPDATE": "1", "HOMEBREW_NO_ENV_HINTS": "1", "GOTOOLCHAIN": "local", "GOTELEMETRY": "off", "NEXT_TELEMETRY_DISABLED": "1", "ASTRO_TELEMETRY_DISABLED": "1",
		"DOTNET_CLI_TELEMETRY_OPTOUT": "1", "DO_NOT_TRACK": "1",
	} {
		if runtime.GOOS != "windows" || k != "SHELL" {
			set(k, v)
		}
	}
	in := func(name string) string { return filepath.Join(f.cache, name) }
	for k, name := range map[string]string{
		"XDG_CACHE_HOME": "xdg", "npm_config_cache": "npm", "YARN_CACHE_FOLDER": "yarn", "YARN_GLOBAL_FOLDER": "yarn-global", "BUN_INSTALL_CACHE_DIR": "bun", "DENO_DIR": "deno",
		"PIP_CACHE_DIR": "pip", "UV_CACHE_DIR": "uv", "PYTHONPYCACHEPREFIX": "pycache", "MPLCONFIGDIR": "matplotlib", "GOCACHE": "go-build", "GOMODCACHE": "go-mod", "CARGO_HOME": "cargo",
		"HOMEBREW_CACHE": "homebrew", "COMPOSER_HOME": "composer", "GRADLE_USER_HOME": "gradle", "NUGET_PACKAGES": "nuget", "CLANG_MODULE_CACHE_PATH": "clang", "CCACHE_DIR": "ccache", "SWIFTPM_CUSTOM_CACHE_PATH": "swiftpm",
	} {
		set(k, in(name))
	}
	if own := commandFile(f.tmp, "npmrc", ""); own != "" { // the person's own holds their sign-ins, and stays closed
		set("npm_config_userconfig", own)
	}
	if mods := filepath.Join(home, "go", "pkg", "mod", "cache", "download"); home != "" && isDir(mods) { // what they have of Go's modules is used without the internet
		set("GOPROXY", strings.ReplaceAll(fileURL(mods), ",", "%2C")+",https://proxy.golang.org,direct")
		if web == nil {
			set("GONOSUMDB", "*") // go.sum is still held to; the list on the internet can't be asked
		}
	}
	if rust := filepath.Join(home, ".rustup"); home != "" && isDir(rust) {
		set("RUSTUP_HOME", rust)
	}
	// Git asks nobody for the person's sign-ins, and leaves no program of its own watching the folder.
	for i, kv := range [][2]string{{"credential.helper", ""}, {"core.fsmonitor", "false"}} {
		set(fmt.Sprintf("GIT_CONFIG_KEY_%d", i), kv[0])
		set(fmt.Sprintf("GIT_CONFIG_VALUE_%d", i), kv[1])
	}
	set("GIT_CONFIG_COUNT", "2")
	if strings.Contains(line, "pnpm") { // npm itself complains of it
		set("npm_config_store_dir", in("pnpm"))
	}
	if testRun.MatchString(line) { // a test runner that would wait for changes runs once
		set("CI", "true")
	}
	node := ""
	if !wide {
		set("HOST", "127.0.0.1")
		if hook := commandFile(f.tmp, "this-computer-only.cjs", nodeHereOnly); hook != "" && !strings.ContainsAny(hook, " \"\\") {
			node = "--require=" + hook
		} else if hook != "" {
			node = "--require=" + strconv.Quote(hook)
		}
	}
	if web != nil {
		for _, k := range []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "all_proxy"} {
			set(k, web.url())
		}
		set("NODE_USE_ENV_PROXY", "1")
		set("CARGO_HTTP_PROXY", web.url())
	} else if f.folder != "" && canFence() {
		set("npm_config_offline", "true") // it says what it lacks, rather than trying for a minute
		set("PIP_NO_INDEX", "1")
		set("CARGO_NET_OFFLINE", "true")
	}
	for _, k := range []string{"no_proxy", "NO_PROXY"} {
		set(k, "localhost,127.0.0.1,::1")
	}
	if node != "" {
		set("NODE_OPTIONS", node)
	}
	return env
}

var testRun = regexp.MustCompile(`(?i)\b(test|tests|jest|vitest|karma)\b`)

// nodeHereOnly has a Node server that doesn't say where it listens do so on this computer only, not on every
// address it has.
const nodeHereOnly = `// Chimera: a server a model's command starts answers this computer only, unless the person said otherwise.
const net = require("net"), listen = net.Server.prototype.listen;
const every = (h) => h === undefined || h === null || h === "" || h === "0.0.0.0" || h === "::";
net.Server.prototype.listen = function (...a) {
  const o = a[0];
  if (o && typeof o === "object" && !Array.isArray(o)) {
    if (o.port !== undefined && o.path === undefined && o.fd === undefined && every(o.host)) a[0] = Object.assign({}, o, { host: "127.0.0.1", ipv6Only: false });
  } else if (o === undefined || typeof o === "function" || typeof o === "number" || (typeof o === "string" && /^\d+$/.test(o))) {
    if (o === undefined || typeof o === "function") a.unshift(0);
    if (typeof a[1] === "string") { if (every(a[1])) a[1] = "127.0.0.1"; } else if (a[1] === undefined || a[1] === null) a.length > 1 ? (a[1] = "127.0.0.1") : a.push("127.0.0.1");
    else a.splice(1, 0, "127.0.0.1");
  }
  return listen.apply(this, a);
};
`

// commandFile puts a small file of Chimera's own in the command's temporary folder, which is new and still empty: never in
// the caches, where an earlier command could have left a link for Chimera to write through ("": it couldn't).
func commandFile(tmp, name, text string) string {
	if tmp == "" {
		return ""
	}
	p := filepath.Join(tmp, name)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ""
	}
	_, err = f.WriteString(text)
	if e := f.Close(); err != nil || e != nil {
		return ""
	}
	return p
}

// ownFolder makes a folder of Chimera's own, where there may be none, or a link that isn't Chimera's.
func ownFolder(dir string) error {
	if st, err := os.Lstat(dir); err == nil && !st.IsDir() {
		if err := os.Remove(dir); err != nil {
			return err
		}
	}
	return os.MkdirAll(dir, 0o700)
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
