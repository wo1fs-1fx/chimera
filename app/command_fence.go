package main

// The fence around a command a model runs (run_command, tool set 13). What the person said yes to is a line of
// text that starts any number of programs, so the fence decides what those can do, not what the line says:
//
//   - they change files only in the command's folder, in a temporary folder of their own and in caches that are
//     Chimera's own (a build needs those of go, npm, pip, cargo and the like);
//   - of the person's own files they read that folder, what the command itself names and the person was shown,
//     and the places where languages and their packages are installed. Keys, passwords, browsers, mail and
//     Chimera's own data stay closed (privatePlaces), and so do programs saved from the web;
//   - no internet, unless the person ticked it. Then it goes through a way out of Chimera's own, which reaches
//     public addresses only: not the other devices on their network (command_net.go);
//   - on this computer they reach servers they start themselves, those this chat left running, and a port the
//     command names. Never Chimera's own: a command that could call it could answer its own questions;
//   - no other program's signals, no Apple Events, no apps opened, no keychain, no clipboard, nothing left with
//     the system to run later, and no sudo.
//
// A Mac's is sandbox-exec, as for scripts and Heads (runner.go, plugins.go); Linux's is bubblewrap, with a
// network of its own. Elsewhere there's none, and the question says so.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// cmdFence is what one command may do.
type cmdFence struct {
	folder string   // its folder, by its real path
	tmp    string   // its own temporary folder
	cache  string   // the tools' caches, Chimera's own
	reads  []string // what else it may read of the person's
	keep   []string // in its folder, but never changed: what programs outside the fence start from
	shut   []string // never read nor changed
	noRun  []string // programs saved from the web: never read, so never run
	keys   []string // files that hold keys in the folders it only reads (keysBeside): never read
	open   []int    // ports on this computer it may reach besides its own servers'
	closed []int    // ports it may not: in use before it started, and Chimera's own
	proxy  int      // the port of Chimera's way out (0: no internet)
	door   string   // Linux: the folder of the way in and out of its own network (command_net.go)
	python string   // the folder of Chimera's own Python for scripts, when it's there (script_python.go)
	fakes  []string // a Mac's programs that only offer to install Apple's developer tools (standIns)
}

// canFence says whether commands can be fenced here (tests try a computer without a fence too).
var canFence = func() bool {
	fencesAgain()
	return checkSandboxOK()
}

// wrap is the command line that runs argv inside the fence. ok is false where there's none.
func (f cmdFence) wrap(argv []string) (out []string, ok bool) {
	if !canFence() {
		return nil, false
	}
	switch sandboxOS {
	case "darwin":
		p, err := exec.LookPath("sandbox-exec")
		if err != nil {
			return nil, false
		}
		return append([]string{p, "-p", f.macProfile()}, argv...), true
	case "linux":
		p, _ := tryBwrap.here(fenceKept)
		return append(f.bwrapArgs(p), argv...), p != ""
	}
	return nil, false
}

// ---------- a Mac ----------

// macServices are the system services a build may ask: who the user is, the log, changes in folders, and the
// GPU's compiler. Everything else a program could have done for it stays out: opening apps, the keychain, the
// clipboard, the screen, sound, notifications, settings, mounting.
var macServices = []string{
	"com.apple.system.opendirectoryd.libinfo", "com.apple.system.opendirectoryd.membership", "com.apple.system.notification_center",
	"com.apple.system.logger", "com.apple.logd", "com.apple.logd.events", "com.apple.diagnosticd", "com.apple.FSEvents",
	"com.apple.SystemConfiguration.configd", "com.apple.bsd.dirhelper",
}

// macWebServices are what checking a site's certificate asks besides.
var macWebServices = []string{"com.apple.trustd", "com.apple.trustd.agent"}

// macNeverRun are programs that do things for the person or the system. Most could do nothing in the fence
// anyway (sudo can't become root in one): not starting says so plainly.
var macNeverRun = []string{
	"/usr/bin/sudo", "/usr/bin/su", "/usr/bin/login", "/usr/bin/osascript", "/usr/bin/open", "/bin/launchctl", "/usr/bin/security", "/usr/sbin/screencapture",
	"/usr/bin/pbcopy", "/usr/bin/pbpaste", "/usr/bin/automator", "/usr/bin/shortcuts", "/usr/bin/say", "/usr/bin/afplay", "/usr/bin/crontab", "/usr/bin/at",
	"/usr/bin/tccutil", "/usr/bin/hdiutil", "/usr/sbin/diskutil", "/usr/bin/ssh-add", "/usr/bin/ssh-agent",
}

// standIns are the Mac's git, python3, make, cc and the like where Apple's developer tools aren't installed: each is
// the same small program, which offers the person to install them. Starting one would put that on their screen.
func standIns() (out []string) {
	if runtime.GOOS != "darwin" || developerTools() {
		return nil
	}
	one, err := os.Stat("/usr/bin/python3")
	if err != nil {
		return nil
	}
	entries, _ := os.ReadDir("/usr/bin")
	for _, e := range entries {
		if st, err := e.Info(); err == nil && os.SameFile(one, st) {
			out = append(out, "/usr/bin/"+e.Name())
		}
	}
	return out
}

// macProfile is the fence in sandbox-exec's words. Later rules win, with two traps. When a profile's last rules on
// a thing say what its first one said ("no network"), sandbox-exec leaves them out, and what came between holds:
// that's why the network isn't closed with (deny network*) first (TestAFencedCommandReachesOnlyItsOwnServers). And a
// rule on one kind (file-read-data) wins over every rule on all of them (file-read*), whichever comes later: so
// files are closed and opened with file-read* alone, but for what may be seen of a closed one (file-read-metadata).
func (f cmdFence) macProfile() string {
	var b strings.Builder
	rule := func(verb, kind string, paths []string, more string) {
		if len(paths) == 0 && more == "" {
			return // a rule with nothing to match would match everything
		}
		fmt.Fprintf(&b, "\n(%s", verb)
		for _, p := range paths {
			fmt.Fprintf(&b, " (%s %s)", kind, sbplQuote(p))
		}
		b.WriteString(more + ")")
	}
	names := func(kind string, list []string) string {
		var s strings.Builder
		for _, n := range list {
			fmt.Fprintf(&s, " (%s %s)", kind, sbplQuote(n))
		}
		return s.String()
	}
	ports := func(verb string, list []int) {
		if len(list) > 0 {
			fmt.Fprintf(&b, "\n(%s network-outbound", verb)
			for _, p := range list {
				fmt.Fprintf(&b, " (remote ip \"localhost:%d\")", p)
			}
			b.WriteString(")")
		}
	}
	b.WriteString("(version 1)\n(allow default)")

	// The network: servers of its own on this computer, and Chimera's way out.
	b.WriteString("\n(deny network-outbound (remote ip \"*:*\"))\n(allow network-outbound (remote tcp \"localhost:*\"))")
	ports("deny", f.closed)
	open := slices.Clone(f.open)
	if f.proxy > 0 {
		open = append(open, f.proxy)
	}
	ports("allow", open)
	b.WriteString("\n(deny network-bind network-inbound (local ip \"*:*\"))\n(allow network-bind network-inbound (local ip \"localhost:*\"))")
	b.WriteString("\n(deny network* (remote unix-socket) (local unix-socket))") // docker's, tmux's, the ssh agent's
	own := []string{f.folder, f.tmp}
	rule("allow network*", "remote unix-socket", nil, unixIn(own))

	// Files. The home folders and other disks are closed but for what's named; that a file is there may be seen,
	// or a tool that looks for its settings on the way up would stop on it.
	homes := uniquePaths([]string{"/Users", "/Volumes", "/private/var/root", homeDir(), homeReal(), "/private/tmp", "/private/var/tmp", "/private/var/folders"})
	rule("deny file-read*", "subpath", homes, "")
	rule("allow file-read-metadata", "subpath", homes, "")
	rule("deny file-read*", "subpath", f.shut, "")
	mine := uniquePaths([]string{f.folder, f.tmp, f.cache})
	reads := uniquePaths(append(slices.Clone(f.reads), mine...))
	shared := ` (regex #"^/private/tmp/") (regex #"^/private/var/folders/[^/]+/[^/]+/T/(tmp\.|xcrun_db)")` + // mktemp's, whatever TMPDIR says
		// and where Apple's own command line tools put a file together. Other programs' documents pass through there too.
		` (regex #"^/private/var/folders/[^/]+/[^/]+/T/TemporaryItems(/NSIRD_(textutil|plutil|sips|qlmanage|xcodebuild|swift[^/]*)_[^/]*(/|$)|$)")`
	rule("allow file-read*", "subpath", reads, shared)
	rule("allow file-read-metadata", "literal", ancestors(mine), "")
	b.WriteString("\n(deny file-write*)")
	rule("allow file-write*", "subpath", mine, ` (literal "/dev/null") (literal "/dev/zero") (regex #"^/dev/fd/") (literal "/dev/dtracehelper")`+shared)
	if theirs := append(thereAlready("/private/tmp", ""), thereAlready(macTemp(), "tmp.")...); len(theirs) > 0 { // other programs' things in there
		rule("deny file-read* file-write*", "subpath", theirs, "")
		rule("allow file-read*", "subpath", reads, "")
		rule("allow file-write*", "subpath", mine, "")
	}
	rule("deny file-read*", "subpath", shutInside(f.shut, append(slices.Clone(f.reads), f.folder)), "") // a private place in a folder it reads
	rule("deny file-read* file-write* process-exec*", "literal", f.noRun, "")
	rule("deny file-read*", "literal", f.keys, "")
	closed := append(slices.Clone(f.keep), shutInside(f.shut, []string{f.folder})...)
	rule("deny file-write*", "subpath", uniquePaths(closed), "")
	rule("deny file-write-unlink", "literal", stayPut([]string{f.folder, f.cache}, append(closed, f.noRun...)), "")

	// What programs can have others do for them.
	services := slices.Clone(macServices)
	if f.proxy > 0 {
		services = append(services, macWebServices...)
	}
	b.WriteString("\n(deny mach-lookup)\n(allow mach-lookup" + names("global-name", services) + ` (xpc-service-name "com.apple.MTLCompilerService"))`)
	b.WriteString("\n(deny appleevent-send)\n(deny job-creation)\n(deny user-preference-write)\n(deny signal)\n(allow signal (target same-sandbox))" + macOthersShut)
	b.WriteString("\n(deny process-exec*" + names("literal", append(slices.Clone(macNeverRun), f.fakes...)) + ")")
	return b.String()
}

func unixIn(dirs []string) string {
	var b strings.Builder
	for _, d := range uniquePaths(dirs) {
		fmt.Fprintf(&b, " (remote unix-socket (subpath %s)) (local unix-socket (subpath %s))", sbplQuote(d), sbplQuote(d))
	}
	return b.String()
}

// uniquePaths are full paths and what they really are, each once, without empty ones and the disk's top.
func uniquePaths(paths []string) (out []string) {
	for _, p := range paths {
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		for _, q := range []string{filepath.Clean(p), resolved(p)} {
			if q != filepath.Dir(q) && !slices.Contains(out, q) {
				out = append(out, q)
			}
		}
	}
	return out
}

// stayPut are the folders that a command can't move or take away: those it was given, and those in them on the way to
// a place it may not change or run. All of these are known by their paths. With .git moved aside, the hooks in it would
// lie open under another name; and with a link left where the chat's folder was, everything done there next, by
// Chimera, by git or by the person, would happen wherever that link leads.
func stayPut(given, places []string) []string {
	given = uniquePaths(given)
	out := slices.Clone(given)
	for _, p := range uniquePaths(places) {
		for _, g := range given {
			for up := filepath.Dir(p); inDir(g, up) && !slices.Contains(out, up); up = filepath.Dir(up) {
				out = append(out, up)
			}
		}
	}
	return out
}

// shutInside are the closed places that lie in one of dirs.
func shutInside(shut, dirs []string) (out []string) {
	for _, s := range shut {
		for _, d := range uniquePaths(dirs) {
			if inDirFold(d, s) && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// thereAlready is what a folder everyone's programs share holds as the command starts, of the names that begin with
// first: a command makes files of its own there, and reads and changes nobody else's.
func thereAlready(dir, first string) (out []string) {
	entries, err := os.ReadDir(dir)
	if err != nil || dir == "" {
		return nil
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), first) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	if len(out) > 2000 {
		return []string{dir}
	}
	return out
}

// macTemp is the folder macOS gives this person's programs for their temporary files.
var macTemp = sync.OnceValue(func() string {
	if p := strings.TrimSpace(runOut(3*time.Second, "/usr/bin/getconf", "DARWIN_USER_TEMP_DIR")); p != "" {
		return resolved(p)
	}
	return ""
})

// ---------- Linux ----------

// bwrapArgs is the fence in bubblewrap's words: a network and a list of programs of its own, the home folders and
// /tmp empty but for what's named, everything else read only.
func (f cmdFence) bwrapArgs(bwrap string) []string {
	args := []string{bwrap, "--die-with-parent", "--new-session", "--unshare-all", "--hostname", "chimera", "--cap-drop", "ALL", "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev",
		"--tmpfs", "/tmp", "--tmpfs", "/run", "--tmpfs", "/var/tmp"}
	for _, h := range uniquePaths([]string{"/home", "/root", "/mnt", "/media", "/srv", homeDir(), homeReal()}) {
		if st, err := os.Stat(h); err == nil && st.IsDir() {
			args = append(args, "--tmpfs", h)
		}
	}
	there := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	reads := uniquePaths(f.reads)
	links, reads := sandboxLinks(reads)
	for _, r := range reads {
		if there(r) {
			args = append(args, "--ro-bind", r, r)
		}
	}
	for _, l := range links {
		args = append(args, "--symlink", l[0], l[1])
	}
	given := uniquePaths([]string{f.folder, f.tmp, f.cache})
	for _, w := range given {
		if there(w) {
			args = append(args, "--bind", w, w)
		}
	}
	// Closed places in a folder it was given: an empty folder, or an empty file, stands in for each.
	closed := slices.Concat(shutInside(f.shut, append(slices.Clone(f.reads), f.folder)), f.noRun, f.keys)
	still := stayPut([]string{f.folder, f.cache}, append(slices.Clone(f.keep), closed...))
	slices.SortStableFunc(still, func(a, b string) int { return len(a) - len(b) })
	for _, d := range still { // laid over itself, a folder can't be moved or taken away
		if there(d) && !slices.Contains(given, d) {
			args = append(args, "--bind", d, d)
		}
	}
	for _, k := range f.keep {
		if there(k) {
			args = append(args, "--ro-bind", k, k)
		}
	}
	for _, s := range closed {
		switch st, err := os.Stat(s); {
		case err != nil:
		case st.IsDir():
			args = append(args, "--tmpfs", s)
		default:
			args = append(args, "--ro-bind", "/dev/null", s)
		}
	}
	if f.door != "" { // the way in and out of its network, and Chimera's own program, which keeps it inside
		args = append(args, "--bind", f.door, f.door)
		if self, err := os.Executable(); err == nil {
			args = append(args, "--ro-bind", resolved(self), filepath.Join(f.door, "chimera"))
		}
	}
	return append(args, "--chdir", f.folder, "--")
}

// ---------- where tools live ----------

// toolPlaces are where languages, their packages and their settings are installed in a home folder: a command may
// read them. Only those that are there are given.
func toolPlaces(home string) (out []string) {
	if home == "" {
		return nil
	}
	list := []string{ // never a folder that keeps a sign-in too (.cache/huggingface, .local/share/uv), nor the person's own work (go/src)
		".gitconfig", ".config/git/config", ".config/git/ignore", ".config/git/attributes", ".gitignore", ".gitignore_global", ".gitattributes", ".gitmessage", ".editorconfig",
		"bin", "go/pkg", "go/bin", ".cargo/bin", ".cargo/env", ".cargo/registry", ".cargo/git", ".rustup",
		".nvm", ".volta", ".fnm", ".n", ".npm/_cacache", ".npm-global", ".bun", ".deno", ".yarn", ".pnpm-store", ".local/share/pnpm", ".local/share/fnm", ".asdf", ".tool-versions",
		".pyenv", ".python-version", "miniconda3", "anaconda3", "miniforge3", "mambaforge", ".conda/envs", ".virtualenvs", ".local/bin", ".local/lib", ".local/pipx", ".local/share/pipx",
		".local/share/uv/python", ".local/share/uv/tools", ".local/share/mise", ".cache/huggingface/hub", ".cache/huggingface/datasets", ".cache/torch", ".cache/uv", ".cache/pip",
		".rbenv", ".rvm", ".gem/ruby", ".rubies", ".sdkman/candidates", ".m2/repository", ".gradle/wrapper", ".gradle/caches", ".jenv", ".dotnet", ".nuget/packages",
		".composer/vendor", ".ghcup", ".cabal", ".stack", ".opam", ".elan", ".juliaup", ".julia", ".zvm", ".zig", "flutter", ".pub-cache", ".swiftpm", ".swiftly", ".nix-profile", ".pixi/bin", ".pixi/envs",
	}
	switch commandOS {
	case "windows": // of AppData, which is closed, what holds programs and no sign-in
		list = append(list, "AppData/Local/Programs", "AppData/Local/Microsoft/WindowsApps", "AppData/Local/Microsoft/WinGet", "AppData/Local/Python", "AppData/Roaming/Python", "AppData/Roaming/npm", "AppData/Roaming/nvm",
			"AppData/Local/pnpm", "AppData/Local/Yarn", "AppData/Local/fnm", "AppData/Roaming/fnm", "AppData/Local/fnm_multishells", "AppData/Local/Volta", "AppData/Local/Android/Sdk", "AppData/Roaming/uv/python", "AppData/Roaming/uv/tools")
	case "darwin":
		list = append(list, "Library/Python", "Library/pnpm", "Library/Caches/Homebrew", "Library/Caches/go-build", "Library/Caches/pip", "Library/Caches/deno", "Library/Caches/Yarn", "Library/Caches/pnpm", "Library/Caches/ms-playwright",
			"Library/Application Support/fnm", "Library/Developer/Toolchains", "Library/Developer/CommandLineTools", "Library/Android/sdk", "Library/Java", "Library/Frameworks", "Library/Fonts")
	}
	if more, _ := filepath.Glob(filepath.Join(home, "sdk", "go*")); len(more) > 0 { // Go's other versions
		out = append(out, more...)
	}
	for _, r := range list {
		p := filepath.Join(home, filepath.FromSlash(r))
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// toolPath is the PATH a command gets: what Chimera itself has (little, when it was opened from the Finder or a
// menu), and the places a terminal would add.
func toolPath(home, python string) string {
	var out []string
	add := func(dirs ...string) {
		for _, d := range dirs {
			if d == "" || !filepath.IsAbs(d) || slices.Contains(out, d) || runtime.GOOS != "windows" && inHomes(resolved(d)) != "" && !toolPlace(resolved(d)) {
				continue // one in the home folder that a command can't read would only be in the way
			}
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				out = append(out, d)
			}
		}
	}
	in := func(rels ...string) {
		for _, r := range rels {
			if home != "" {
				add(filepath.Join(home, filepath.FromSlash(r)))
			}
		}
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if runtime.GOOS != "windows" && slices.Contains([]string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}, d) {
			continue // the system's own come last
		}
		add(d)
	}
	add(nodeBin(home))
	in(".local/bin", ".cargo/bin", "go/bin", ".volta/bin", ".bun/bin", ".deno/bin", ".pyenv/shims", ".rbenv/shims", ".asdf/shims", ".local/share/mise/shims", ".local/share/pnpm", "Library/pnpm", ".dotnet", ".juliaup/bin", ".ghcup/bin", ".elan/bin")
	if runtime.GOOS != "windows" {
		add("/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/local/sbin", "/usr/local/go/bin", "/home/linuxbrew/.linuxbrew/bin", "/snap/bin")
		if python != "" { // after the person's own, before the system's old one
			out = append(out, python)
		}
		add("/usr/bin", "/bin", "/usr/sbin", "/sbin")
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// nodeBin is the folder of the Node a terminal would use where nvm keeps several ("": it isn't there).
func nodeBin(home string) string {
	if home == "" {
		return ""
	}
	versions := filepath.Join(home, ".nvm", "versions", "node")
	want := ""
	for name, tries := "default", 0; tries < 4; tries++ { // an alias can name another: lts/* -> lts/jod -> v22.11.0
		b, err := os.ReadFile(filepath.Join(home, ".nvm", "alias", filepath.FromSlash(name)))
		if err != nil {
			break
		}
		name = strings.TrimSpace(string(b))
		want = strings.TrimPrefix(name, "v")
		if strings.ContainsAny(name, "*\\") || strings.Contains(name, "..") {
			break
		}
	}
	entries, _ := os.ReadDir(versions)
	best := ""
	for _, e := range entries {
		v := strings.TrimPrefix(e.Name(), "v")
		if want != "" && want[0] >= '0' && want[0] <= '9' && v != want && !strings.HasPrefix(v, want+".") {
			continue
		}
		if best == "" || versionLess(strings.TrimPrefix(best, "v"), v) {
			best = e.Name()
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(versions, best, "bin")
}
