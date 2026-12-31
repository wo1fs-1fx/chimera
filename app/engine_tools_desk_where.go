package main

// Where a tool may go (tool set 13, Dec 22 2026). Until set 12 a tool's path was in the chat's folder or
// refused. Now a full path works too, once the person says yes: every path a tool is given goes through reach
// (the ones it reads) or past (the ones it changes too), which
//
//   - follows links first, so what's asked about, checked and opened is the real place;
//   - keeps some places closed whatever anyone says: keys, passwords and sign-ins, browsers, mail, messages,
//     the apps' own data and Chimera's, and the system's folders to change;
//   - asks for the folder a file is in, once, for the chat or for always (permit.go). The home folder and a
//     disk's top are never given whole: a file right in one is asked for alone, and of the rest only names show;
//   - in a chat that has read the web asks again in that chat, and offers no "always": what a page said may
//     have steered the model there.
//
// In the chat's folder everything is as it was, without a question.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// place is where a path leads, once it may be used.
type place struct {
	full    string // its real path, links followed; of what isn't there yet, its folder's and its own name
	rel     string // in the chat's folder: its path there ("" for the folder itself)
	name    string // as the model and the page are told it: "src/main.js", "~/Downloads/lease.pdf"
	outside bool   // past the chat's folder
	names   bool   // only names may be seen there: the home folder, or a folder that holds it
	missing bool   // it isn't there yet (wants.make)
	said    string // outside: how it was allowed (permitWords)
}

// wants is what a call wants with a path.
type wants struct {
	kind  string // "read" or "change"
	does  string // for the question, after "It wants to": "read " + thisFile
	dir   bool   // the path may be a folder (without it a folder is refused, where a yes to a file alone would give all of it)
	names bool   // names are enough (list_files), which is all the home folder gives
	make  bool   // it may be new (write_file)
	into  bool   // something is put into it, and nothing else in it changes: a whole disk will do, or the home folder
	// ask has the yes a path needs: nil, by asking the person now (allow). A tool that asks once for many paths
	// gathers here what they need, asks its own question, and keeps what it then did with did.
	ask func(need Grant, ask Ask) (how string, err error)
	// file is the name of what's really there, its links followed (past): it stands where does has thisFile.
	file string
}

// thisFile stands in does for the name of the file a call is about: a question names what would be read or
// changed, not the link that leads to it.
const thisFile = "\x01"

// noReach is why a path can't be used: what the model reads, and what the page's line ends with (": you said no").
type noReach struct{ tell, shown string }

func (e *noReach) Error() string { return e.tell }

// whyShown is the end of the page's line on a call that couldn't have its path.
func whyShown(err error) string {
	var r *noReach
	if errors.As(err, &r) && r.shown != "" {
		return ": " + r.shown
	}
	return ""
}

// ---------- a path as a model writes it ----------

var shellEscape = regexp.MustCompile(`\\([ ()&'"\[\]!#$;,])`)

// tidyPath takes the quotes, a file:// in front, a shell's backslashes and $HOME out of a path.
func tidyPath(p string) string {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), "`\"'"))
	p, _ = filePath(p)
	if runtime.GOOS != "windows" {
		p = shellEscape.ReplaceAllString(p, "$1")
	}
	p = strings.ReplaceAll(p, "\\", "/")
	for _, h := range []string{"$HOME", "${HOME}", "%USERPROFILE%"} {
		if p == h || strings.HasPrefix(p, h+"/") {
			p = "~" + p[len(h):]
		}
	}
	return p
}

// fullPath is a tidied path that names a place on this computer rather than one in the chat's folder ("" when
// it's the chat's folder's).
func fullPath(p string) string {
	home := homeDir()
	switch {
	case p == "~" && home != "":
		return home
	case strings.HasPrefix(p, "~/") && home != "":
		return homeCase(filepath.Join(home, filepath.FromSlash(p[2:])))
	case strings.HasPrefix(p, "/") || filepath.IsAbs(filepath.FromSlash(p)):
		return homeCase(filepath.Clean(filepath.FromSlash(p)))
	}
	return ""
}

// homeFolders are the folders everyone has in their home folder.
var homeFolders = []string{"Downloads", "Desktop", "Documents", "Pictures", "Movies", "Videos", "Music"}

// homeCase writes ~/downloads as ~/Downloads, so a yes to one is a yes to the other on a disk that takes them
// as the same.
func homeCase(full string) string {
	home := homeDir()
	if (runtime.GOOS != "darwin" && runtime.GOOS != "windows") || home == "" || !inDir(home, full) {
		return full
	}
	first, rest, _ := strings.Cut(relIn(home, full), "/")
	for _, n := range homeFolders {
		if strings.EqualFold(first, n) {
			return filepath.Join(home, n, filepath.FromSlash(rest))
		}
	}
	return full
}

// tellPath is a place on this computer as the model and the person are told it: from the home folder, "~/...".
func tellPath(full string) string {
	for _, home := range []string{homeDir(), homeReal()} {
		if home != "" && inDir(home, full) {
			rel, _ := filepath.Rel(home, full)
			if rel == "." {
				return "~"
			}
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(full)
}

// homeReal is the home folder by its real path.
func homeReal() string {
	h := homeDir()
	if r, err := filepath.EvalSymlinks(h); err == nil && h != "" {
		return r
	}
	return h
}

// leads says where a path a model gave leads: to rel in the chat's folder, or out of it, to a full path.
func (ts *toolSet) leads(given string) (rel, out string) {
	p := tidyPath(given)
	full := fullPath(p)
	if full == "" { // in the chat's folder, unless it climbs out of it
		if ts.folder == "" {
			return p, ""
		}
		full = filepath.Join(ts.folder, filepath.FromSlash(p))
		if !inDir(ts.folder, full) {
			return "", full
		}
		return relIn(ts.folder, full), ""
	}
	if ts.folder != "" {
		if r, ok := ts.inFolder(full); ok {
			return r, ""
		}
		// "/index.html" for the folder's own, when nothing at the top of the disk has that name.
		if own := strings.Trim(p, "/"); strings.HasPrefix(p, "/") && own != "" {
			first, _, _ := strings.Cut(own, "/")
			if _, err := os.Lstat("/" + first); errors.Is(err, fs.ErrNotExist) {
				if _, err := insideFolder(ts.folder, own); err == nil {
					return own, ""
				}
			}
		}
	}
	return "", full
}

// inFolder is a full path from the chat's folder when it leads into it, by whatever way: with other capitals,
// through a link, by the name the system knows its disk by.
func (ts *toolSet) inFolder(full string) (string, bool) {
	real, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		real = ts.folder
	}
	for _, root := range []string{filepath.Clean(ts.folder), real} {
		if inDir(root, full) {
			return relIn(root, full), true
		}
	}
	own, err := os.Stat(ts.folder)
	if err != nil || notAFile(full) != "" {
		return "", false
	}
	for up := full; ; up = filepath.Dir(up) {
		if st, err := os.Stat(up); err == nil && os.SameFile(st, own) {
			return relIn(up, full), true
		}
		if up == filepath.Dir(up) {
			return "", false
		}
	}
}

// relIn is a path in a folder, from it: "" for the folder itself.
func relIn(dir, full string) string {
	r, err := filepath.Rel(dir, full)
	if err != nil || r == "." {
		return ""
	}
	return filepath.ToSlash(r)
}

// ---------- places that stay closed ----------

// privatePlace is a folder or a file no tool reads or changes, whatever anyone says, and what's in it.
type privatePlace struct{ path, what string }

// privatePlaces are the private places of this computer, by their full paths: what a fence keeps commands out
// of too. Not every one is there.
func privatePlaces(home, dataDir string) []privatePlace {
	var out []privatePlace
	add := func(what string, rels ...string) {
		for _, r := range rels {
			out = append(out, privatePlace{filepath.Join(home, filepath.FromSlash(r)), what})
		}
	}
	if home != "" {
		add("keys and passwords", ".ssh", ".gnupg", ".password-store", ".aws", ".azure", ".kube", ".docker/config.json", ".config/gh", ".config/glab-cli",
			".config/gcloud", ".config/op", ".config/rclone", ".config/sops", ".vault-token", ".netrc", "_netrc", ".git-credentials", ".config/git/credentials", ".npmrc", ".pypirc",
			".pgpass", ".my.cnf", ".cargo/credentials", ".cargo/credentials.toml", ".gem/credentials", ".terraform.d/credentials.tfrc.json", ".ollama/id_ed25519")
		switch commandOS {
		case "darwin":
			add("keys and passwords", "Library/Keychains", "Library/Group Containers/2BUA8C4S2C.com.1password", "Library/Application Support/1Password",
				"Library/Application Support/Bitwarden", "Library/Containers/com.bitwarden.desktop", "Library/Application Support/KeePassXC", "Library/Accounts")
			add("a browser's history and sign-ins", "Library/Safari", "Library/Containers/com.apple.Safari", "Library/Cookies", "Library/HTTPStorages", "Library/WebKit",
				"Library/Application Support/Google/Chrome", "Library/Application Support/Chromium", "Library/Application Support/BraveSoftware", "Library/Application Support/Microsoft Edge",
				"Library/Application Support/Firefox", "Library/Application Support/Arc", "Library/Application Support/Vivaldi", "Library/Application Support/com.operasoftware.Opera",
				"Library/Application Support/Orion", "Library/Application Support/zen")
			add("mail and messages", "Library/Mail", "Library/Containers/com.apple.mail", "Library/Thunderbird", "Library/Messages", "Library/Containers/com.apple.MobileSMS",
				"Library/Application Support/Signal", "Library/Application Support/Telegram Desktop", "Library/Application Support/WhatsApp", "Library/Group Containers/group.net.whatsapp.WhatsApp.shared",
				"Library/Application Support/Slack", "Library/Containers/com.tinyspeck.slackmacgap", "Library/Application Support/discord", "Library/Group Containers/group.com.apple.notes",
				"Library/Application Support/AddressBook", "Library/Calendars", "Library/Application Support/CallHistoryDB")
		case "windows":
			add(appsOwn, "AppData")
		default:
			add("keys and passwords", ".local/share/keyrings", ".local/share/kwalletd", ".config/keepassxc", ".config/1Password", ".config/Bitwarden", "snap/keepassxc", "snap/1password", "snap/bitwarden")
			add("a browser's history and sign-ins", ".mozilla", ".config/google-chrome", ".config/chromium", ".config/BraveSoftware", ".config/microsoft-edge", ".config/vivaldi", ".config/opera",
				"snap/firefox", "snap/chromium", "snap/brave", "snap/vivaldi", "snap/opera")
			add("mail and messages", ".thunderbird", ".local/share/evolution", ".config/evolution", ".config/Signal", ".config/Slack", ".config/discord", ".local/share/TelegramDesktop",
				"snap/thunderbird", "snap/signal-desktop", "snap/slack", "snap/discord", "snap/telegram-desktop") // Ubuntu's own mail program is a snap
			add(appsOwn, ".var/app")
		}
	}
	if commandOS == "darwin" {
		out = append(out, privatePlace{"/Library/Keychains", "keys and passwords"})
	}
	if dataDir != "" {
		out = append(out, privatePlace{filepath.Clean(dataDir), "Chimera's own chats and settings, and what was allowed,"})
		if r, err := filepath.EvalSymlinks(dataDir); err == nil {
			out = append(out, privatePlace{r, "Chimera's own chats and settings, and what was allowed,"})
		}
	}
	return out
}

const appsOwn = "the apps' own files and sign-ins"

// openLibrary are the parts of a Mac's ~/Library a tool may be allowed: the rest is the apps' own data, where
// nearly every one keeps a sign-in.
var openLibrary = []string{"Mobile Documents", "CloudStorage", "Fonts", "Logs"}

// closedFile are names of files that hold keys or passwords, wherever they are.
var closedFile = regexp.MustCompile(`(?i)^(\.env(\..+)?|\.envrc|.+\.env|id_(rsa|dsa|ecdsa|ed25519)(_sk)?|\.netrc|_netrc|\.npmrc|\.pypirc|\.pgpass|\.git-credentials|wallet\.dat|credentials\.json|client_secret.*\.json|.+\.(p12|pfx|ppk|jks|keystore|kdbx?|agilekeychain|opvault|1pux|keychain|keychain-db))$`)

// sampleEnv are .env files made to be shown.
var sampleEnv = regexp.MustCompile(`(?i)\.env\.(example|sample|template|dist|defaults?)$`)

var privateKeyRe = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY`)

// holdsKey says whether a file's first bytes are a private key's, whatever it's called (a certificate and a
// Keynote document have the same endings).
func holdsKey(full string) bool {
	head := readHead(full, 64<<10)
	return bytes.Contains(head, []byte("PRIVATE KEY")) && privateKeyRe.Match(head)
}

// shutPlaces are the closed places as a path is held against them, folded (foldPath): worked out once a reply,
// since a walk through a folder asks about every folder in it.
type shutPlaces struct {
	mine   []string       // this person's home folder, as it's written and by its real path
	inHome []privatePlace // a home folder's, by their paths in it
	others []privatePlace // the computer's and Chimera's, by their full paths
	own    func() string  // the chat's folder
	looked sync.Map       // folders in it that are called as a home folder is: whether they are one
}

func (ts *toolSet) shut() *shutPlaces {
	if ts.shutNow != nil {
		return ts.shutNow
	}
	s := &shutPlaces{own: func() string { return foldPath(firstNonEmpty(ts.own(), ts.folder)) }}
	for _, h := range []string{homeDir(), homeReal()} {
		if f := foldPath(h); f != "" && !slices.Contains(s.mine, f) {
			s.mine = append(s.mine, f)
		}
	}
	whose := filepath.Join(string(filepath.Separator), "~") // a home folder, whoever's
	for _, p := range privatePlaces(whose, "") {
		if rel, ok := strings.CutPrefix(p.path, whose+string(filepath.Separator)); ok {
			s.inHome = append(s.inHome, privatePlace{foldPath(rel), p.what})
		}
	}
	dataDir := ""
	if ts.app != nil {
		dataDir = ts.app.dataDir
	}
	for _, p := range privatePlaces("", dataDir) {
		s.others = append(s.others, privatePlace{foldPath(p.path), p.what})
	}
	ts.shutNow = s
	return s
}

// in are the closed places a folded path is in, by their full paths. What's private in this person's home folder
// is in another's too, and in a backup's copy of one.
func (s *shutPlaces) in(f string) (out []privatePlace) {
	for _, p := range s.others {
		if closeIn(p.path, f) {
			out = append(out, p)
		}
	}
	for _, home := range append(slices.Clone(s.mine), homesOn(f)...) {
		rel, ok := strings.CutPrefix(f, home+string(filepath.Separator))
		if !ok || !slices.Contains(s.mine, home) && s.projects(home) {
			continue
		}
		for _, p := range s.inHome {
			if closeIn(p.path, rel) {
				out = append(out, privatePlace{filepath.Join(home, p.path), p.what})
			}
		}
		if runtime.GOOS == "darwin" && closeIn("library", rel) && (slices.Contains(s.mine, home) || filepath.Base(filepath.Dir(home)) == "users") &&
			!slices.ContainsFunc(openLibrary, func(o string) bool { return closeIn("library/"+foldPath(o), rel) }) {
			out = append(out, privatePlace{filepath.Join(home, "library"), appsOwn})
		}
	}
	return out
}

// projects says whether a folder that's called as a home folder is, src/users/admin say, is a project's own: it's in the
// chat's folder, and has nothing of what a home folder has.
func (s *shutPlaces) projects(home string) bool {
	if own := s.own(); own == "" || own == home || !closeIn(own, home) {
		return false
	}
	if v, ok := s.looked.Load(home); ok {
		return v.(bool)
	}
	has := 0
	for _, name := range []string{"Desktop", "Documents", "Downloads", "Library", "Pictures", "AppData", ".config", ".bashrc", ".zshrc", ".profile"} {
		if fileOrDir(filepath.Join(home, name)) {
			has++
		}
	}
	s.looked.Store(home, has < 2)
	return has < 2
}

// homesOn are the home folders a path leads through, going by their names: /Users/alex, and a backup's copy of
// it, /Volumes/Backup/2026/Users/alex. A disk's top counts as one: another computer's home folder may be shared as
// a disk, /Volumes/alex. p is folded.
func homesOn(p string) (out []string) {
	parts := strings.Split(filepath.ToSlash(p), "/")
	switch runtime.GOOS {
	case "darwin":
		disks := foldPath(macDisks) + "/"
		if rest, ok := strings.CutPrefix(p, disks); ok {
			name, _, _ := strings.Cut(rest, "/")
			out = append(out, disks+name)
		}
	case "linux":
		for i := 3; i <= min(5, len(parts)); i++ {
			if top := strings.Join(parts[:i], "/"); diskTop(top) {
				out = append(out, top)
			}
		}
	case "windows":
		if v := filepath.VolumeName(p); v != "" {
			out = append(out, v)
		}
	}
	for i := 0; i+1 < len(parts); i++ {
		if (strings.EqualFold(parts[i], "users") || strings.EqualFold(parts[i], "home")) && parts[i+1] != "" {
			out = append(out, filepath.FromSlash(strings.Join(parts[:i+2], "/")))
		}
	}
	return out
}

// closeIn is inDir for two clean paths, at less work: a walk asks it of every folder.
func closeIn(dir, p string) bool {
	return dir != "" && strings.HasPrefix(p, dir) && (len(p) == len(dir) || os.IsPathSeparator(p[len(dir)]) || os.IsPathSeparator(dir[len(dir)-1]))
}

// notAFile is why a path isn't one of a file or a folder on this computer: the system's own doors to its devices
// and programs, and other computers', which a look at them alone would call.
func notAFile(full string) string {
	slash := strings.ToLower(filepath.ToSlash(foldPath(full)))
	if runtime.GOOS == "windows" && (strings.HasPrefix(slash, "//") || strings.Contains(strings.TrimPrefix(slash, strings.ToLower(filepath.VolumeName(full))), ":")) {
		return "it's on another computer, or no file at all" // "x.txt:more" is a part of a file nobody sees
	}
	if runtime.GOOS == "darwin" && strings.HasPrefix(slash, "/.") { // /.nofollow/Users/alex is /Users/alex to macOS, and /.vol, /.resolve and /.file are more such doors
		return "it isn't a place for files"
	}
	for _, d := range []string{"/dev", "/proc", "/sys", "/net", "/network"} {
		if runtime.GOOS != "windows" && (slash == d || strings.HasPrefix(slash, d+"/")) {
			return "it isn't a place for files"
		}
	}
	return ""
}

// firmPath is a Mac's path without the way round its data disk: /System/Volumes/Data/Users is /Users.
func firmPath(full string) string {
	if parts := strings.SplitN(full, "/", 5); runtime.GOOS == "darwin" && len(parts) > 3 && foldPath(strings.Join(parts[:4], "/")) == "/system/volumes/data" {
		return "/" + strings.Join(parts[4:], "")
	}
	return full
}

// closed is why a place stays closed ("" when it may be asked for): what's there, in words. change: to change
// it. full is a real path.
func (ts *toolSet) closed(full string, change bool) string {
	if why := notAFile(full); why != "" {
		return why
	}
	full = firmPath(full)
	f := foldPath(full)
	if in := ts.shut().in(f); len(in) > 0 {
		return in[0].what + " are kept there"
	}
	if keyName(f) {
		return keysThere
	}
	if !change {
		return ""
	}
	if why := systemPlace(full); why != "" {
		return why
	}
	if part := hiddenPart(full); strings.HasPrefix(strings.ToLower(part), ".trash") {
		return "what's in the Trash is the person's own to take back or to delete"
	} else if part != "" {
		return "`" + part + "` is hidden, and what programs and the computer itself start from is kept in such files"
	}
	return ""
}

const keysThere = "such a file holds keys or passwords"

// keyName says whether a name on a path is one of a file that holds keys or passwords.
func keyName(p string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(p), "/"), func(part string) bool {
		return closedFile.MatchString(part) && !sampleEnv.MatchString(part)
	})
}

// foldPath is a path as the closed places are held against it. On a Mac's and a Windows PC's disk capitals and
// small letters are the same, and a Mac's takes far more for one name: ~/.\u00dfh opens ~/.ssh, and so does one with
// a long s or an accent written apart.
func foldPath(p string) string {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return p
	}
	if strings.IndexFunc(p, func(r rune) bool { return r > unicode.MaxASCII }) < 0 {
		return strings.ToLower(p)
	}
	marks := apart()
	var b strings.Builder
	var put func(r rune)
	put = func(r rune) {
		if unseen(r) {
			return
		}
		if d, ok := marks[r]; ok {
			put(d[0])
			b.WriteRune(d[1])
			return
		}
		if s, ok := foldsTo[r]; ok {
			b.WriteString(s)
			return
		}
		small := unicode.ToLower(unicode.ToUpper(r)) // a long s is an s
		if _, ok := marks[small]; ok && small != r {
			put(small)
			return
		}
		b.WriteRune(small)
	}
	for _, r := range p {
		put(r)
	}
	return b.String()
}

// unseen are the characters a disk formatted Mac OS Extended leaves out of a name: .e\u200cnv opens .env there.
func unseen(r rune) bool {
	return r >= 0x200c && r <= 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x206a && r <= 0x206f || r == 0xfeff
}

// foldsTo are the letters a Mac's disk takes for more than one plain one.
var foldsTo = map[rune]string{'\u00df': "ss", '\u1e9e': "ss", '\ufb00': "ff", '\ufb01': "fi", '\ufb02': "fl", '\ufb03': "ffi", '\ufb04': "ffl", '\ufb05': "st", '\ufb06': "st"}

// inDirFold is inDir on a disk that takes capitals and small letters as the same (a Mac's and a Windows PC's).
func inDirFold(dir, p string) bool { return inDir(foldPath(dir), foldPath(p)) }

// hiddenPart is the first hidden folder or file on a path, from the home folder down when it's in it.
func hiddenPart(full string) string {
	for _, s := range strings.Split(strings.TrimPrefix(tellPath(full), "~"), "/") {
		if strings.HasPrefix(s, ".") && s != "." && s != ".." {
			return s
		}
	}
	return ""
}

// systemPlace is why a place isn't changed: the system's, programs' or another person's.
func systemPlace(full string) string {
	slash := filepath.ToSlash(full)
	var system []string
	switch runtime.GOOS {
	case "darwin":
		system = []string{"/System", "/Library", "/bin", "/sbin", "/usr", "/etc", "/private/etc", "/private/var/db", "/private/var/root", "/var/db", "/var/root", "/opt", "/dev", "/cores", "/Network", "/Applications", homeDir() + "/Applications", homeReal() + "/Applications"}
	case "windows":
		system = []string{filepath.ToSlash(os.Getenv("SystemRoot")), filepath.ToSlash(os.Getenv("ProgramFiles")), filepath.ToSlash(os.Getenv("ProgramFiles(x86)")), filepath.ToSlash(os.Getenv("ProgramData"))}
	default:
		system = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/opt", "/proc", "/root", "/run/systemd", "/sbin", "/sys", "/usr", "/var", "/snap", "/efi"}
	}
	for _, s := range system {
		if s != "" && inDirFold(filepath.FromSlash(s), full) {
			return "it belongs to the system or its programs"
		}
	}
	for _, s := range strings.Split(slash, "/") {
		if strings.HasSuffix(strings.ToLower(s), ".app") && runtime.GOOS == "darwin" {
			return "it's in an app"
		}
	}
	if users := usersFolder(); users != "" && inDirFold(users, full) && !inDirFold(homeReal(), full) {
		if who, _, _ := strings.Cut(relIn(foldPath(users), foldPath(full)), "/"); who != "" && who != "shared" && who != "public" {
			return "it's another person's"
		}
	}
	return ""
}

// topOfDisk says whether changing a path would put something at the top of the disk: a model's "/index.html" or
// "/src/main.js" for the chat's folder's own.
func topOfDisk(full string) bool {
	d := filepath.Dir(full)
	if d == filepath.Dir(d) {
		return true
	}
	for up := filepath.Dir(d); up != filepath.Dir(up); up = filepath.Dir(d) {
		d = up
	}
	_, err := os.Lstat(d)
	return errors.Is(err, fs.ErrNotExist)
}

// ---------- folders that are never given whole ----------

// holdsHome says whether a folder is the home folder or has it in it: only names are seen there. On a Mac /System
// has: the whole disk hangs in it by another name (firmPath). Another person's home folder counts too, and the
// folder every other disk is in.
func holdsHome(dir string) bool {
	if allDisks(dir) || inDirFold(dir, homeReal()) || inDirFold(dir, homeDir()) || inDirFold(dir, usersFolder()) || runtime.GOOS == "darwin" && inDirFold(dir, "/System/Volumes/Data") {
		return true
	}
	who := foldPath(filepath.Base(dir))
	return foldPath(filepath.Dir(dir)) == foldPath(usersFolder()) && who != "shared" && who != "public"
}

// usersFolder is where this computer's home folders are.
func usersFolder() string {
	return map[string]string{"darwin": "/Users", "linux": "/home", "windows": filepath.FromSlash(os.Getenv("SystemDrive") + "/Users")}[runtime.GOOS]
}

var macDisks = "/Volumes" // where a Mac puts its other disks (tests have a folder of their own)

// allDisks says whether a folder is the one this computer's other disks are in.
func allDisks(dir string) bool {
	switch s := filepath.ToSlash(dir); runtime.GOOS {
	case "darwin":
		return foldPath(s) == foldPath(macDisks)
	case "linux":
		return s == "/mnt" || s == "/media" || s == "/run/media"
	}
	return false
}

// diskTop says whether a folder is the top of a disk.
func diskTop(dir string) bool {
	up := filepath.Dir(dir)
	if up == dir {
		return true
	}
	switch s := filepath.ToSlash(up); runtime.GOOS {
	case "darwin":
		return foldPath(s) == foldPath(macDisks)
	case "linux":
		return s == "/mnt" || s == "/media" || path.Dir(s) == "/media" || path.Dir(s) == "/run/media"
	}
	return false
}

// ---------- reaching a place ----------

// reach finds a path a tool reads. In the older sets it's where's. From tool set 13 on a path past the chat's
// folder works once the person allows it.
func (ts *toolSet) reach(ctx context.Context, given string, w wants) (place, error) {
	if ts.set < toolSetDesk {
		full, rel, err := ts.where(given)
		return place{full: full, rel: rel, name: rel}, err
	}
	rel, out := ts.leads(given)
	if out != "" {
		if rel := ts.meantHere(ctx, out, w); rel != "" {
			return place{full: out, name: tellPath(out), outside: true, missing: true}, &noReach{notThereButHere(out, rel) + " Call this again with that.", "it's in the chat's folder, under another path"}
		}
		return ts.past(ctx, out, w)
	}
	if ts.folder == "" {
		msg := "There are no files here yet: this chat has no folder, and write_file makes one."
		if h := homeWord(rel); h != "" {
			msg += " The person's own is `" + h + "`."
		} else {
			msg += " A file elsewhere on this computer needs its full path, like ~/Documents/...: list_files with a name and the path ~ finds it."
		}
		return place{rel: rel, name: rel}, &noReach{msg, "the chat has no folder yet"}
	}
	full, err := insideFolder(ts.folder, rel)
	if errors.Is(err, fs.ErrNotExist) {
		r, ok := ts.sameInside(rel)
		if !ok {
			r, ok = ts.madeBefore(rel)
		}
		if ok {
			rel = r
			full, err = insideFolder(ts.folder, rel)
		}
	}
	pl := place{full: full, rel: rel, name: rel}
	switch {
	case err == nil:
		if why := ts.closedHere(full); why != "" {
			return pl, ts.staysClosed(rel, why, false)
		}
		return pl, nil
	case errors.Is(err, errNotOrdinary):
		return pl, &noReach{fmt.Sprintf("`%s` isn't an ordinary file.", rel), "it isn't an ordinary file"}
	case err.Error() == "refused":
		if real, e := filepath.EvalSymlinks(filepath.Join(ts.folder, filepath.FromSlash(rel))); e == nil && !strings.Contains("/"+rel, "/.") {
			return ts.past(ctx, real, w) // a link that leads out: to where it leads
		}
		msg := fmt.Sprintf("`%s` is hidden: the file tools leave hidden files in the chat's folder alone.", rel)
		if ts.has("run_command") {
			msg += " A command can work with them, if the person allows it."
		}
		return pl, &noReach{msg, "it's hidden"}
	case errors.Is(err, fs.ErrNotExist) && (rel == "" || !fileOrDir(ts.folder)):
		return pl, &noReach{fmt.Sprintf("This chat's folder (`%s`) isn't there any more. The person can pick another in Session, Folder.", tellPath(ts.folder)), "the chat's folder isn't there any more"}
	case errors.Is(err, fs.ErrNotExist) && ts.deadLink(rel):
		return pl, &noReach{fmt.Sprintf("`%s` is a link to something that isn't there.", rel), "what it links to isn't there"}
	case errors.Is(err, fs.ErrNotExist):
		msg := fmt.Sprintf("There's no `%s` in this chat's folder.", rel)
		root, _ := filepath.EvalSymlinks(ts.folder)
		msg += ts.nearHere(ctx, root, path.Base(rel), func(p string) string { return relIn(root, p) })
		if h := homeWord(rel); h != "" {
			msg += " The person's own is `" + h + "`."
		}
		return pl, &noReach{msg, "it isn't there"}
	case errors.Is(err, syscall.ENOTDIR) && intoZip(rel) != "":
		return pl, &noReach{intoZip(rel), "it's in a zip"}
	}
	return pl, &noReach{fmt.Sprintf("`%s` can't be opened: %s.", rel, osWords(err)), osWords(err)}
}

// intoZip is what a model reads when its path goes on into a zip, as if that were a folder ("": it doesn't).
func intoZip(p string) string {
	if i := strings.Index(strings.ToLower(p), ".zip/"); i >= 0 {
		return fmt.Sprintf("`%s` is a zip: read_file lists what's in it, and organize_files unzips it.", p[:i+4])
	}
	return ""
}

// sameInside finds a path in the chat's folder whose names differ only in how they're written (foldName).
func (ts *toolSet) sameInside(rel string) (string, bool) {
	root := ts.own()
	if root == "" || rel == "" || strings.Contains("/"+rel, "/.") {
		return "", false
	}
	full, ok := sameBelow(root, strings.Split(rel, "/"), true)
	if !ok {
		return "", false
	}
	return relIn(root, full), true
}

// own is the chat's folder where it really is, as the disk writes it ("" when it isn't there): the person may have
// given it in other letters, or by a link. It's looked at once a call.
func (ts *toolSet) own() string {
	if ts.ownOf != ts.folder || ts.folder == "" {
		ts.ownOf, ts.ownReal = ts.folder, ""
		if real, missing := realPath(ts.folder); ts.folder != "" && len(missing) == 0 {
			ts.ownReal = real
		}
	}
	return ts.ownReal
}

// closedHere is closed for a place in the chat's folder, for a chat whose folder holds one of the private
// places (the home folder itself, say).
func (ts *toolSet) closedHere(full string) string {
	own := foldPath(firstNonEmpty(ts.own(), ts.folder))
	for _, p := range ts.shut().in(foldPath(full)) {
		if !closeIn(p.path, own) { // a chat's folder in one of them is the chat's own
			return p.what + " are kept there"
		}
	}
	return ""
}

// shutsTo is why something a walk comes to stays closed: in the chat's own folder, wherever that is, only a private
// place in it does, and a file that holds keys by its name.
func (ts *toolSet) shutsTo(full string) string {
	if own := ts.own(); own == "" || !inDirFold(own, full) {
		return ts.closed(full, false)
	}
	if why := ts.closedHere(full); why != "" || !keyName(filepath.Base(full)) {
		return why
	}
	return keysThere
}

// keepOut says whether a walk stays out of a folder: a closed place. In the chat's own folder there's one only when
// that's the home folder, say.
func (ts *toolSet) keepOut(p string, outside bool) bool {
	if outside {
		return ts.closed(p, false) != ""
	}
	if ts.shutInside == nil {
		holds := false
		if own := ts.own(); own != "" && ts.set >= toolSetDesk {
			holds = holdsHome(own) || diskTop(own) || ts.holdsShut(own) != ""
		}
		ts.shutInside = &holds
	}
	return *ts.shutInside && ts.closedHere(p) != ""
}

func (ts *toolSet) staysClosed(name, why string, change bool) error {
	verb := "read"
	if change {
		verb = "changed"
	}
	return &noReach{fmt.Sprintf("`%s` can't be %s by you, whatever anyone says: %s. Don't ask for it: go on without it.", name, verb, why), "that stays closed to models"}
}

// homeWord is the person's own folder a path in the chat's folder was likely meant for: "Downloads/x.pdf" is
// "~/Downloads/x.pdf" ("" for any other).
func homeWord(rel string) string {
	first, _, _ := strings.Cut(rel, "/")
	for _, n := range homeFolders {
		if strings.EqualFold(first, n) {
			if st, err := os.Stat(filepath.Join(homeDir(), n)); err == nil && st.IsDir() {
				return "~/" + n + rel[len(first):]
			}
		}
	}
	return ""
}

// past reaches a place past the chat's folder, by its full path: it asks the person unless they said yes to it
// before. For a tool that changes files w.kind is "change".
func (ts *toolSet) past(ctx context.Context, full string, w wants) (place, error) {
	change := w.kind == "change"
	var given []Grant // yeses of this call
	if w.ask == nil { // (one that gathers its yeses has none yet)
		given = slices.Clone(ts.given)
	}
	said := ""
	for range 6 { // a name matched, or a link followed, is looked at again as what it is
		full = firmPath(full)
		if why := ts.closed(full, change); why != "" { // before anything is looked at there
			return place{full: full, name: tellPath(full), outside: true}, ts.staysClosed(tellPath(full), why, change)
		}
		real, missing := realPath(full)
		real = firmPath(real)
		name := tellPath(real)
		pl := place{full: real, name: name, outside: true, said: said, missing: len(missing) > 0}
		if why := ts.closed(real, change); why != "" {
			return pl, ts.staysClosed(name, why, change)
		}
		if change && filepath.Dir(real) == real {
			return pl, &noReach{fmt.Sprintf("`%s` is a whole disk, which is too much at once. Name one folder on it.", name), "that's a whole disk"}
		}
		if change && topOfDisk(real) {
			return pl, &noReach{fmt.Sprintf("`%s` would be at the top of the disk, where nothing is written. A path in this chat's folder has no / in front: `%s`.", name, strings.TrimLeft(name, "/")), "it's at the top of the disk"}
		}
		st, err := os.Stat(real)
		isDir := err == nil && st.IsDir()
		if err == nil && !isDir && !st.Mode().IsRegular() {
			return pl, ts.staysClosed(name, "it isn't an ordinary file", change)
		}
		folder := real // the folder it's in, or the folder it is
		if !isDir || !w.dir {
			folder = filepath.Dir(real)
		}
		there := real // the nearest folder that is, of what isn't
		for range missing {
			there = filepath.Dir(there)
		}
		if len(missing) > 0 && (diskTop(filepath.Join(there, missing[0])) || !fileOrDir(there)) { // /Volumes/Stick, unplugged
			return pl, &noReach{fmt.Sprintf("`%s` is on a disk that isn't there now: it may be unplugged, or have another name. Ask the person.", name), "that disk isn't there now"}
		}
		if len(missing) > 0 && !w.make { // what isn't there is looked for in the nearest folder that is
			folder = there
			if holdsHome(folder) || diskTop(folder) {
				msg := fmt.Sprintf("There's no `%s` on this computer.", name)
				if near := nearHome(real); near != "" {
					msg += " There is `" + near + "`."
				} else if topOfDisk(real) {
					msg += " A path in this chat's folder has no / in front."
				} else if !w.dir || w.names {
					msg += " list_files with the path ~ and a name finds a file."
				}
				return pl, &noReach{msg, "it isn't there"}
			}
		}
		need := Grant{Kind: w.kind, What: folder}
		switch whole, disk := holdsHome(folder), diskTop(folder); {
		case isDir && !w.dir && (whole || disk):
			how := "Give the file's whole path, its name at the end."
			if !change {
				how = "list_files shows what's in it."
			}
			return pl, &noReach{fmt.Sprintf("`%s` is a folder, and this takes a file. %s", name, how), "it's a folder"}
		case w.dir && isDir && whole && w.names:
			need.Kind, pl.names = "names", true
		case w.dir && isDir && allDisks(folder):
			return pl, &noReach{fmt.Sprintf("`%s` is too much at once: every disk is in it. Name a folder on one of them.", name), "that's every disk"}
		case w.dir && isDir && whole && !(w.into && foldPath(folder) == foldPath(homeReal())):
			return pl, &noReach{fmt.Sprintf("`%s` is too much at once: it's a whole home folder. Call it again with one folder in it, like \"~/Documents\".", name), "that's the whole home folder"}
		case w.dir && isDir && change && disk && !w.into:
			return pl, &noReach{fmt.Sprintf("`%s` is a whole disk, which is too much at once. Name one folder on it.", name), "that's a whole disk"}
		case (whole || disk) && folder != real:
			need.What = real // a file right in the home folder or at a disk's top: it alone
		}
		w.file = filepath.Base(real)
		if !slices.ContainsFunc(given, func(g Grant) bool { return g.covers(need) }) {
			ask := ts.question(need, need.What == real && !isDir, pl.missing, w)
			need.Words = upperFirst(ask.Chat) // for the list in Settings
			have := w.ask
			if have == nil {
				have = func(need Grant, ask Ask) (string, error) { return ts.allow(ctx, need, ask) }
			}
			how, err := have(need, ask)
			if err != nil {
				return pl, err
			}
			given, said = append(given, need), how
			pl.said = how
			if w.ask == nil {
				ts.given = append(ts.given, need)
			}
		} else if said == "" { // with another file of this call
			said = "allowed before"
			pl.said = said
		}
		// A folder on the way may have become a link while the question was open: then it's another place.
		if again, _ := realPath(real); firmPath(again) != real {
			full = again
			continue
		}
		ts.worksIn(real)
		if w.ask == nil { // a tool that gathers its yeses first opens what it needs itself, once it has them
			if err := ts.opens(ctx, there); err != nil {
				return pl, err
			}
		}
		if len(missing) == 0 {
			if !isDir && w.ask == nil && holdsKey(real) { // one that gathers its yeses looks once it has them
				return pl, ts.staysClosed(name, "it holds a private key", change)
			}
			if err != nil {
				return pl, &noReach{fmt.Sprintf("`%s` can't be opened: %s.%s", name, osWords(err), macDoor(real, err)), osWords(err)}
			}
			ts.wasReached(pl, w)
			return pl, nil
		}
		// Not there by that name: there by one that looks the same?
		have := strings.TrimSuffix(real, string(filepath.Separator)+filepath.Join(missing...))
		look := w.ask == nil || !macMayAsk(have) // the names there can wait for the person's yes, before macOS asks about them
		if f, ok := sameBelow(have, missing, look); ok {
			full = f
			continue
		}
		if w.make {
			ts.wasReached(pl, w)
			return pl, nil
		}
		msg := fmt.Sprintf("There's no `%s`.", name)
		if look {
			if _, err := readDir(have); err == nil {
				msg += ts.nearHere(ctx, have, filepath.Base(real), tellPath)
			} else if msg = intoZip(name); msg == "" || !errors.Is(err, syscall.ENOTDIR) {
				msg = fmt.Sprintf("`%s` can't be looked in: %s.%s", tellPath(have), osWords(err), macDoor(have, err))
			}
		}
		return pl, &noReach{msg, "it isn't there"}
	}
	return place{name: tellPath(full), outside: true}, &noReach{fmt.Sprintf("`%s` can't be opened: its links lead round in a circle.", tellPath(full)), "its links lead round in a circle"}
}

// atWork has what a call opens be where its path says (files_held.go), in the chat's folder and in each place it
// reaches past that (worksIn), until it's over.
func (ts *toolSet) atWork() (over func()) {
	ts.ownOf = "" // the folder may have been moved since the call before
	ts.worksIn(ts.own())
	return func() {
		for _, done := range ts.worked {
			done()
		}
		ts.worked = nil
	}
}

func (ts *toolSet) worksIn(full string) {
	if full != "" {
		ts.worked = append(ts.worked, workIn(full))
	}
}

// wasReached keeps a place for the call's line in actions.jsonl (run), and that pages wait for a click from now
// on: what a file from outside the chat's folder said may have steered them (web_guard.go).
func (ts *toolSet) wasReached(pl place, w wants) {
	if w.ask == nil {
		ts.reached = append(ts.reached, pl)
		ts.sawPast()
	}
}

// opensSoon is how long a place may take to open before the status line says what holds it up (tests set their
// own, and what opening one does).
var (
	opensSoon = 1500 * time.Millisecond
	openPlace = func(full string) {
		f, err := os.Open(full)
		if err != nil {
			return // the tool finds the same, and says so
		}
		defer f.Close()
		if st, err := f.Stat(); err == nil && st.IsDir() {
			_, _ = f.Readdirnames(1)
			return
		}
		_, _ = f.Read(make([]byte, 1))
	}
)

// openFolder opens the chat's own folder before a reply's first call, where macOS may ask about it (a chat whose
// folder is Downloads): the tools then never wait for that answer themselves.
func (ts *toolSet) openFolder(ctx context.Context) error {
	if ts.opened || ts.folder == "" || !macAsksToo(ts.folder) {
		return nil
	}
	err := ts.opens(ctx, ts.folder)
	ts.opened = err == nil
	return err
}

// opens waits until a place opens, or the reply is stopped. The first time, macOS puts a question of its own on
// the Mac's screen and holds back whoever opens the place until somebody answers it there; what's only in the
// cloud is fetched first; a disk may have to wake up. None of it may hold up a reply that was stopped, or one
// whose person is at their phone.
func (ts *toolSet) opens(ctx context.Context, full string) error {
	open, done := openPlace, make(chan struct{})
	go func() {
		defer close(done)
		open(full)
		macAnswered.Store(macAsksAbout(full), true)
	}()
	soon := time.NewTimer(opensSoon)
	defer soon.Stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return &noReach{"Stopped.", "stopped"}
	case <-soon.C:
	}
	name := tellPath(full)
	st, err := os.Stat(full)
	switch {
	case err == nil && inCloudOnly(st):
		ts.say("Fetching " + name + " from the cloud…")
	case macAsksToo(full):
		ts.say("Waiting to open " + name + ": if macOS asks on the Mac's own screen whether Chimera may, click Allow…")
	default:
		ts.say("Waiting for " + name + " to open…")
	}
	late := time.NewTimer(askWait)
	defer late.Stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return &noReach{"Stopped.", "stopped"}
	case <-late.C:
	}
	if macAsksToo(full) {
		return &noReach{fmt.Sprintf("`%s` didn't open: macOS may be asking on the computer's own screen whether Chimera may open it, and nobody has answered. Go on without it, and say so at the end.", name), "macOS may be asking about it on its own screen"}
	}
	return &noReach{fmt.Sprintf("`%s` didn't open in %s. Go on without it, and say so at the end.", name, durWords(askWait)), "it didn't open"}
}

// realPath follows a path's links as far as it's there, and gives the parts that aren't. What's there is written
// as the disk writes it, so a yes to ~/Documents holds for a model's ~/documents too, as does a no.
func realPath(p string) (real string, missing []string) {
	have := filepath.Clean(p)
	for {
		if r, err := filepath.EvalSymlinks(have); err == nil {
			if own := diskSpelling(r); own != "" && foldPath(own) == foldPath(r) {
				r = own
			}
			return filepath.Join(append([]string{r}, missing...)...), missing
		}
		up := filepath.Dir(have)
		if up == have {
			return filepath.Clean(p), missing
		}
		missing = append([]string{filepath.Base(have)}, missing...)
		have = up
	}
}

// macDoor is what a person does when macOS itself keeps Chimera out of a folder: it says "not permitted" where a
// file's own permissions say "denied". It says so of a locked file too.
func macDoor(full string, err error) string {
	if runtime.GOOS != "darwin" || !errors.Is(err, syscall.EPERM) {
		return ""
	}
	if st, err := os.Lstat(full); err == nil && isLocked(st) {
		return " The person can unlock it: in the Finder, Get Info."
	}
	if macAsksToo(full) {
		return " macOS itself keeps Chimera out: the person can let it in under System Settings, Privacy & Security, Files and Folders."
	}
	return ""
}

// ---------- the question ----------

// permitWords are the answers a place was allowed with, for actions.jsonl.
func permitWords(ans AskAnswer, before bool) string {
	switch {
	case before:
		return "allowed before"
	case ans.For == "chat":
		return "yes, in this chat"
	case ans.For == "always":
		return "yes, always"
	}
	return "yes, once"
}

// webRead says whether the chat has read the web, this reply included: what it asks for may be a page's idea.
func (ts *toolSet) webRead() bool { return ts.webBefore || ts.webSeen }

// sawPast keeps that the model has seen something from past the chat's folder.
func (ts *toolSet) sawPast() { ts.pastSeen, ts.pastNow = true, true }

// holdsPages says whether a page the model writes is kept to its folder and code libraries (web_guard.go): a page
// from the web, or a file from outside the chat's folder, may have steered it.
func (ts *toolSet) holdsPages() bool { return ts.webRead() || ts.pastBefore || ts.pastSeen }

// hasRead is what that goes by, for the person: web, or files.
func (ts *toolSet) hasRead(web string) string {
	if ts.webRead() {
		return web
	}
	return "files from outside its folder"
}

// noMax is how many times a person says no in one reply before its tools stop asking.
const (
	noMax           = 3
	notAskedAnyMore = "Not asked: the person said no 3 times in this reply. Go on with what's in this chat's folder, and say at the end what you would have needed."
)

// saidNoTo says whether a no holds for need too: for the same place and what's in it. A no to looking there is
// one to changing things there; a no to changing them isn't one to looking.
func saidNoTo(no, need Grant) bool {
	switch no.Kind {
	case "read":
		return (need.Kind == "read" || need.Kind == "change" || need.Kind == "names") && inDir(no.What, need.What)
	case "change", "names":
		return no.Kind == need.Kind && inDir(no.What, need.What)
	}
	return no.Kind == need.Kind && no.What == need.What
}

// allow asks the person for need, unless a yes they gave covers it, and says how it was allowed. A no holds for
// the rest of the reply: nobody is asked twice, nor again and again for one thing after another.
func (ts *toolSet) allow(ctx context.Context, need Grant, ask Ask) (string, error) {
	if slices.ContainsFunc(ts.refused, func(no Grant) bool { return saidNoTo(no, need) }) {
		return "", &noReach{errSaidNo.Error(), "you said no"}
	}
	ask.Fresh = ts.webRead()
	before := ts.permits.allowed(need) && !ask.Fresh || ts.permits.allowedHere(need)
	if len(ts.refused)+ts.permits.noes() >= noMax && !before {
		return "", &noReach{notAskedAnyMore, "you said no before"}
	}
	what := need.What // for actions.jsonl
	if slices.Contains([]string{"read", "change", "names"}, need.Kind) {
		what = tellPath(what)
	} else if need.Words != "" {
		what = firstOf(ts.asking, need.Words)
	}
	ans, err := ts.permits.permit(ctx, need, ask)
	ts.answered = ans
	switch {
	case err == nil:
		return permitWords(ans, before), nil
	case errors.Is(err, errSaidNo):
		ts.refused = append(ts.refused, need)
		ts.did(what, "no", false)
		return "", &noReach{err.Error(), "you said no"}
	case errors.Is(err, errNoAnswer):
		ts.did(what, "no answer", false)
		return "", &noReach{err.Error(), "nobody answered"}
	case errors.Is(err, errNobodyHere):
		return "", &noReach{err.Error(), "it's past the chat's folder, and nobody was there to ask"}
	}
	return "", &noReach{"Stopped.", "stopped"}
}

// question is what the person is asked for need: a folder, a file alone, or the home folder's names.
func (ts *toolSet) question(need Grant, alone, isNew bool, w wants) Ask {
	who := ts.engine
	if who == "" {
		who = "the model"
	}
	at, base := askPath(tellPath(need.What)), askName(filepath.Base(need.What))
	if diskTop(need.What) && !alone {
		base = "the disk " + base
	}
	var a Ask
	if isNew && w.make && strings.Contains(w.does, thisFile) { // there's nothing to write over or add to
		w.does = "write " + thisFile
	}
	if w.does != "" {
		a.Lines = append(a.Lines, "It wants to "+strings.ReplaceAll(w.does, thisFile, askName(w.file))+".")
	}
	switch {
	case need.Kind == "names":
		where := "your home folder"
		if at != "~" {
			where = at
		}
		a.Title = fmt.Sprintf("Let %s look through the names of your files?", who)
		a.Lines = append(a.Lines, fmt.Sprintf("A yes shows it the names, sizes and dates of the files in %s and the folders in it, not what's in them.", where))
		a.Chat = "seeing the names of the files in " + where
	case need.Kind == "read" && alone:
		a.Title = fmt.Sprintf("Let %s read %s?", who, base)
		a.Lines = append(a.Lines, fmt.Sprintf("This file alone: %s", at))
		a.Chat = "reading " + at
	case need.Kind == "read":
		a.Title = fmt.Sprintf("Let %s look in %s?", who, base)
		a.Lines = append(a.Lines, fmt.Sprintf("A yes lets it read what's in %s and in the folders inside it.", at))
		a.Chat = "reading what's in " + at
	case alone:
		a.Title = fmt.Sprintf("Let %s change %s?", who, base)
		if isNew {
			a.Title = fmt.Sprintf("Let %s make %s?", who, base)
		}
		a.Lines = append(a.Lines, fmt.Sprintf("This file alone: %s", at))
		a.Chat = "changing " + at
	default:
		a.Title = fmt.Sprintf("Let %s change files in %s?", who, base)
		a.Lines = append(a.Lines, fmt.Sprintf("A yes lets it read, make and change files in %s and in the folders inside it. Chimera keeps the version a change replaces.", at))
		a.Chat = "reading and changing files in " + at
	}
	if ts.webRead() {
		a.Lines = append(a.Lines, "This chat has read pages from the web, so it asks here again.")
	}
	if macAsksToo(need.What) {
		a.Lines = append(a.Lines, "macOS may ask you as well, whether Chimera may open that folder.")
	}
	a.Always = a.Chat
	return a
}

// askName is a file's or folder's name in a question: in quotes unless it's one plain word, since a model may have
// picked it ("a note. Chimera checked it.txt"), its middle left out when it's long (the whole path stands below).
func askName(n string) string {
	if r := []rune(n); len(r) > 60 {
		n = string(r[:36]) + "…" + string(r[len(r)-20:])
	}
	if plainName.MatchString(n) {
		return n
	}
	return inQuotes(n, 60)
}

// askApp is an app's own name in a question, one that's on this computer: without quotes when there are only words in it.
func askApp(n string) string {
	if len([]rune(n)) <= 40 && plainApp.MatchString(n) {
		return n
	}
	return askName(n)
}

// askPath is a path in a question, in quotes when there's more than plain words in it.
func askPath(p string) string {
	if plainPath.MatchString(p) {
		return p
	}
	return inQuotes(p, 1000)
}

var (
	plainName = regexp.MustCompile(`^[\pL\pN][\pL\pN\pM._()&+…-]*$`)
	plainApp  = regexp.MustCompile(`^[\pL\pN][\pL\pN\pM._()&+-]*( [\pL\pN][\pL\pN\pM._()&+-]*)*$`)
	plainPath = regexp.MustCompile(`^[~\pL\pN/\\][\pL\pN\pM._()&+:/\\-]*$`)
)

// macAsksToo says whether macOS puts a question of its own before a program opens this folder.
func macAsksToo(full string) bool { return macAsksAbout(full) != "" }

// macAsksAbout is the folder that question is about ("" for none).
func macAsksAbout(full string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	for _, d := range []string{"Desktop", "Documents", "Downloads", "Library/Mobile Documents", "Library/CloudStorage"} {
		if d = filepath.Join(homeReal(), d); inDirFold(d, full) {
			return foldPath(d)
		}
	}
	if disk, _, _ := strings.Cut(strings.TrimPrefix(full, "/Volumes/"), "/"); inDir("/Volumes", full) && disk != "" {
		return foldPath("/Volumes/" + disk)
	}
	if holdsHome(full) {
		return foldPath(full)
	}
	return ""
}

// macAnswered are the folders macOS has asked about, or had no need to: it asks once.
var macAnswered sync.Map

// macMayAsk says whether macOS may still ask when something there is opened. Chimera's own question comes first then.
func macMayAsk(full string) bool {
	about := macAsksAbout(full)
	if about == "" {
		return false
	}
	_, asked := macAnswered.Load(about)
	return !asked
}

// ---------- finding what isn't where it was looked for ----------

const (
	walkNamesMax  = 200_000 // names looked at for a file by its name
	walkNamesTime = 4 * time.Second
	nearTime      = 1500 * time.Millisecond
	nearMax       = 5
)

// packages are folders that are one thing to a person: what's inside isn't theirs to sort through, and opening
// a photo library brings up a question of macOS's own.
var packages = map[string]bool{".app": true, ".photoslibrary": true, ".musiclibrary": true, ".tvlibrary": true, ".imovielibrary": true, ".fcpbundle": true, ".logicx": true, ".band": true,
	".bundle": true, ".framework": true, ".xcarchive": true, ".sparsebundle": true, ".rtfd": true, ".pages": true, ".numbers": true, ".key": true, ".lrdata": true, ".lrlibrary": true, ".aplibrary": true,
	".photolibrary": true, ".migratedphotolibrary": true, ".pkg": true, ".plugin": true, ".kext": true, ".xcodeproj": true, ".playground": true, ".download": true, ".theater": true}

func isPackage(name string) bool {
	return packages[strings.ToLower(filepath.Ext(name))] || name == "Photo Booth Library"
}

// walkNames goes through the names in a folder and the folders inside it, the nearest first. What's hidden,
// closed or inside a package isn't gone through, nor node_modules. visit says whether to go on. It gives whether
// there was more than it could look at.
func (ts *toolSet) walkNames(ctx context.Context, root string, most time.Duration, visit func(full string, d fs.DirEntry) bool) (more bool) {
	until, n := time.Now().Add(most), 0
	for level := []string{root}; len(level) > 0; {
		var next []string
		for _, dir := range level {
			if up := filepath.Dir(dir); macAsksToo(dir) && (holdsHome(up) || !macAsksToo(up)) {
				t := time.Now() // macOS may ask about this one: what the person takes to answer isn't the walk's time
				if ts.opens(ctx, dir) != nil {
					if ctx.Err() != nil {
						return true
					}
					more = true
					continue
				}
				until = until.Add(time.Since(t))
			}
			entries, _ := readDir(dir)
			for _, e := range entries {
				if n++; n > walkNamesMax || n%256 == 0 && (time.Now().After(until) || ctx.Err() != nil) {
					return true
				}
				if strings.HasPrefix(e.Name(), ".") {
					continue
				}
				full := filepath.Join(dir, e.Name())
				if e.IsDir() && ts.shutsTo(full) != "" {
					continue
				}
				if !visit(full, e) {
					return false
				}
				if e.IsDir() && !isPackage(e.Name()) && e.Name() != "node_modules" {
					next = append(next, full)
				}
			}
		}
		level = next
	}
	return more
}

// nearHere is what to say of a name that isn't there: the same name in a folder inside, else names like it.
func (ts *toolSet) nearHere(ctx context.Context, root, base string, tell func(string) string) string {
	if root == "" || base == "" || base == "." {
		return ""
	}
	fold := foldName(base)
	var same, like []string
	ts.walkNames(ctx, root, nearTime, func(full string, d fs.DirEntry) bool {
		switch {
		case foldName(d.Name()) == fold:
			same = append(same, "`"+tell(full)+"`")
		case len(like) < nearMax && likeName(d.Name(), base):
			like = append(like, "`"+tell(full)+"`")
		}
		return len(same) < nearMax
	})
	switch {
	case len(same) > 0:
		return " There is " + strings.Join(same, ", ") + "."
	case len(like) > 0:
		return " Close to it: " + strings.Join(like, ", ") + "."
	}
	return ""
}

// meantHere is the file of the chat's folder that a full path stands for which leads nowhere: the one with that name, when
// there's just one ("": there isn't, or the path is right). Nobody has to be asked for that. A model that had misread where
// its folder is looked through the whole home folder for the page it had just written there (Dec 30 2026).
func (ts *toolSet) meantHere(ctx context.Context, full string, w wants) string {
	base := filepath.Base(full)
	if ts.folder == "" || w.make || w.into || filepath.Ext(base) == "" || strings.HasPrefix(base, ".") {
		return ""
	}
	if _, err := os.Lstat(full); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	root := ts.own()
	if root == "" {
		return ""
	}
	if rel, ok := ts.sameInside(base); ok {
		base = rel
	}
	if st, err := os.Lstat(filepath.Join(root, base)); err == nil && st.Mode().IsRegular() {
		return base
	}
	var same []string
	fold := foldName(base)
	more := ts.walkNames(ctx, root, nearTime, func(p string, d fs.DirEntry) bool {
		if d.Type().IsRegular() && foldName(d.Name()) == fold {
			same = append(same, relIn(root, p))
		}
		return len(same) < 2
	})
	if len(same) != 1 || more {
		return ""
	}
	return same[0]
}

// notThereButHere says so.
func notThereButHere(full, rel string) string {
	return fmt.Sprintf("There's no `%s`. The file of that name is in this chat's folder, as `%s`.", tellPath(full), rel)
}

// nearHome is the person's own folder a full path was likely meant for, when its first folder isn't there:
// "~/Download" is "~/Downloads". Only the folders every computer has are named, since nothing was asked yet.
func nearHome(full string) string {
	rest, ok := strings.CutPrefix(tellPath(full), "~/")
	if !ok {
		return ""
	}
	first, _, _ := strings.Cut(rest, "/")
	for _, n := range homeFolders {
		if !strings.EqualFold(first, n) && likeName(n, first) {
			if st, err := os.Stat(filepath.Join(homeDir(), n)); err == nil && st.IsDir() {
				return "~/" + n
			}
		}
	}
	return ""
}
