package main

// What a command line names, however it's written: for the places that stay closed whatever the person answers
// (privatePlaces). A shell has many spellings for one path: ~ and $HOME, $env:APPDATA and %APPDATA%, slashes either way
// round, quotes and escapes in the middle of a name, .. out of the chat's folder, a cd first, a pattern. A line that
// names such a place isn't even asked about. Where commands run in a fence it holds in any case. Where there's none
// (Windows, a Linux without bubblewrap) only the words stand between a yes and a private key, so there a line is also
// held to what it may mean: a path that two of its words make together, or one after something that isn't known.
//
// It's a reading of what's written. A program can make a path in ways no line shows, which is one reason why the
// question says that nothing holds a command back there. Windows' short names (SSH~1) are left aside.

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// commandOS is whose shell a command line is written for (tests read the other systems' too).
var commandOS = runtime.GOOS

// linePlace is where a line would run and what its shell knows there. Paths have / only, on Windows as well.
type linePlace struct {
	home, dir string
	env       map[string]string // on Windows by their names in small letters
	own       []string          // the command's own folders: its temporary one, and the tools' caches
}

// namedPath is a place a line names.
type namedPath struct {
	path  string // in full; with * ? [ in it a pattern, with unknownPart in it something that isn't known
	maybe bool   // the line may mean it, but doesn't say so by itself
	there bool   // it counts only when it's there: a sentence in quotes may look like a path
	write bool   // the shell writes it (after a >)
	whole bool   // a word of its own, not a part of one
}

const unknownPart = "\x00" // stands in a word for what a variable or another command puts there

// In sh a pattern's characters are plain ones in quotes: those are kept apart until the word is read.
var (
	quotedPattern = strings.NewReplacer("*", "\x01", "?", "\x02", "[", "\x03", "{", "\x04")
	plainPattern  = strings.NewReplacer("\x01", "*", "\x02", "?", "\x03", "[", "\x04", "{")
)

const namesDeep = 3 // how far a line in a line is read: sh -c "sh -c '...'"

// names are the places a line names; loose, those it may mean too.
func (at linePlace) names(line string, loose bool) (out []namedPath) {
	r := &lineReader{linePlace: at, win: commandOS == "windows", vars: map[string]string{}, cwd: at.dir, have: map[namedPath]bool{}}
	r.read(line, 0)
	if loose {
		for _, dir := range r.folders[:min(len(r.folders), 40)] {
			for _, w := range r.parts[:min(len(r.parts), 400)] {
				w.path, w.maybe, w.there = path.Join(dir.path, w.path), true, w.there || dir.there
				r.keep(w)
			}
		}
		return r.out
	}
	return slices.DeleteFunc(r.out, func(n namedPath) bool { return n.maybe })
}

type lineReader struct {
	linePlace
	win     bool
	vars    map[string]string // what the line itself sets
	cwd     string            // where a cd in it has gone
	folders []namedPath       // what it names in full, or goes to
	parts   []namedPath       // words that are the rest of a path if they follow one: .ssh/id_rsa
	out     []namedPath
	have    map[namedPath]bool
}

func (r *lineReader) keep(n namedPath) {
	own := func(dir string) bool {
		p := n.path
		if r.win {
			dir, p = strings.ToLower(dir), strings.ToLower(p)
		}
		return dir != "" && (p == dir || strings.HasPrefix(p, dir+"/"))
	}
	if n.path != "" && !r.have[n] && !slices.ContainsFunc(r.own, own) {
		r.out, r.have[n] = append(r.out, n), true
	}
}

var (
	takesCode = regexp.MustCompile(`(?i)^(?:(?:ba|z|da|k|fi)?sh|python[\d.]*|py|node|deno|bun|perl|ruby|php|lua|powershell|pwsh|cmd|wsl|osascript)(?:\.exe)?$`)
	codeFlag  = regexp.MustCompile(`(?i)^(?:-[a-z]{0,3}[cep]|--(?:eval|print|command)|-com[a-z]*|/[ck])$`)
	runsText  = []string{"eval", "iex", "invoke-expression"}
	goesTo    = []string{"cd", "chdir", "pushd", "sl", "set-location", "push-location"}
	goesBack  = []string{"popd", "pop-location"}
)

// read goes through a line word by word.
func (r *lineReader) read(line string, deep int) {
	var last, before lineWord
	code, going := false, false // this command takes a line of its own (sh -c); a cd waits for its folder
	r.scan(line, deep, func(w lineWord) {
		name := strings.ToLower(path.Base(strings.ReplaceAll(w.text, `\`, "/")))
		if w.first {
			if going && !r.win { // a cd alone goes home
				r.goTo(r.home)
			}
			if code, going = false, slices.Contains(goesTo, name); slices.Contains(goesBack, name) {
				r.cwd = r.dir
			}
		}
		set := assignment.FindString(w.text)
		switch {
		case len(w.text) > 1000: // no path (and A=$A$A, again and again, would grow without end)
		case set != "" && !r.win: // DIR=~/x
			r.vars[strings.TrimSuffix(set, "=")] = w.text[len(set):]
		case set != "" && strings.EqualFold(last.text, "set"): // cmd's
			r.vars["env:"+strings.ToLower(strings.TrimSuffix(set, "="))] = w.text[len(set):]
		case last.text == "=" && before.name != "" && r.win: // $dir = "..."
			r.vars[strings.ToLower(before.name)] = w.text
		}
		switch arg := strings.ToLower(last.text); {
		case !w.quoted && takesCode.MatchString(name):
			code = true
		case w.quoted && deep < namesDeep && (code && codeFlag.MatchString(arg) || slices.Contains(runsText, arg)):
			r.read(w.line, deep+1)
		}
		if going && !w.first {
			switch full := r.full(w.text); {
			case w.text == "-":
				going, r.cwd = false, r.dir
			case strings.HasPrefix(w.text, "-"), strings.EqualFold(w.text, "/d"):
			case full != "":
				going = false
				r.goTo(full)
			default:
				if going = false; !strings.Contains(w.text, unknownPart) {
					r.goTo(path.Join(r.cwd, r.slashes(w.text)))
				}
			}
		}
		r.name(w)
		before, last = last, w
	})
	if going && !r.win {
		r.goTo(r.home)
	}
}

func (r *lineReader) goTo(dir string) {
	r.cwd = dir
	r.folders = append(r.folders, namedPath{path: dir})
}

// ---------- a line's words ----------

// lineWord is a word with its quotes and escapes taken out and its variables put in.
type lineWord struct {
	text                 string
	line                 string // as another shell would get it: its variables as they're written
	name                 string // the variable's, when it's nothing but one
	first, quoted, write bool   // as a shellWord's
}

// scan gives the words of a line one after the other, so what one sets counts for those after it.
func (r *lineReader) scan(line string, deep int, word func(lineWord)) {
	var b, whole strings.Builder
	var w lineWord
	have, first := false, true
	put := func(s string) {
		whole.WriteString(s)
		if have = true; !r.win {
			s = quotedPattern.Replace(s)
		}
		b.WriteString(s)
	}
	stands := func(rs []rune) int {
		s, n, name := r.stands(rs, deep)
		if w.name = name; have || n < len(rs) && !strings.ContainsRune(" \t\n;=", rs[n]) {
			w.name = ""
		}
		b.WriteString(s)
		whole.WriteString(string(rs[:n]))
		have = true
		return n - 1
	}
	end := func() {
		if have {
			w.text, w.line, w.first = b.String(), whole.String(), first
			word(w)
			if !w.write { // A=1 npm test: the program comes after what it's given
				first = first && !w.quoted && (assignment.MatchString(w.text) || slices.Contains(passesOn, w.text))
			}
		}
		b.Reset()
		whole.Reset()
		have, w = false, lineWord{}
	}
	rs := []rune(line)
	variable := func(i int) bool { // a $ or cmd's %, but in a file's address %2e is a dot
		if rs[i] != '%' || !r.win {
			return rs[i] == '$'
		}
		next := string(rs[i:min(len(rs), i+80)])
		_, file := filePath(b.String())
		return !file || !byteFirst.MatchString(next) || cmdWord.MatchString(next)
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch q := r.quote(c); {
		case i+1 < len(rs) && (c == '\\' && !r.win || (c == '`' || c == '^') && r.win): // the next one as it is
			if i++; rs[i] != '\n' {
				put(string(rs[i]))
			}
		case q != 0:
			have, w.quoted = true, true
			for i++; i < len(rs) && r.quote(rs[i]) != q; i++ {
				switch c := rs[i]; {
				case q == '"' && i+1 < len(rs) && (c == '`' && r.win || c == '\\' && !r.win && strings.ContainsRune("\"\\$`", rs[i+1])):
					i++
					put(string(rs[i]))
				case variable(i), c == '`' && q == '"':
					i += stands(rs[i:])
				default:
					put(string(c))
				}
			}
		case variable(i), c == '`':
			i += stands(rs[i:])
		case c == '=' && r.win && w.name != "": // $dir="..."
			end()
			put("=")
			end()
		case c == ' ' || c == '\t' || c == ',' && (r.win || deep > 0):
			end()
		case strings.ContainsRune("\n;&|()", c), (c == '{' || c == '}') && r.win:
			end()
			first = true
		case c == '<' || c == '>':
			if digits(b.String()) { // 2>
				b.Reset()
				whole.Reset()
				have = false
			}
			end()
			for i+1 < len(rs) && strings.ContainsRune("<>& ", rs[i+1]) {
				i++
			}
			w.write = c == '>'
		default:
			b.WriteRune(c)
			whole.WriteRune(c)
			have = true
		}
	}
	end()
}

// quote is which kind of quote a character is, ' or " (0: none). PowerShell takes the curly ones for the same.
func (r *lineReader) quote(c rune) rune {
	switch {
	case c == '\'' || r.win && strings.ContainsRune("\u2018\u2019\u201a\u201b", c):
		return '\''
	case c == '"' || r.win && strings.ContainsRune("\u201c\u201d\u201e", c):
		return '"'
	}
	return 0
}

var (
	shName    = regexp.MustCompile(`^\$(?:([A-Za-z_]\w*)|\{([A-Za-z_]\w*)\})`)
	winName   = regexp.MustCompile(`(?i)^\$(?:(env:\w+|[A-Za-z_]\w*)|\{(env:[^}]+|\w+)\})`)
	cmdName   = regexp.MustCompile(`^%(?:([^%\s:~*]+)()%|[^%\s]+:[^%]*%|~[a-z]*\d|\d)`)
	cmdWord   = regexp.MustCompile(`^%[A-Za-z_]\w*%`)
	byteFirst = regexp.MustCompile(`^%[0-9A-Fa-f]{2}`)
	ansiText  = regexp.MustCompile(`\\(?:x([0-9A-Fa-f]{1,2})|u([0-9A-Fa-f]{1,4})|([0-7]{1,3})|(.))`)
	saysPath  = []string{"echo", "printf", "realpath", "readlink", "cygpath", "write-output", "resolve-path", "convert-path"}
)

// stands is what a variable, or another command's output, puts where rs begins: that text (unknownPart where it isn't
// known), how much of rs it takes the place of, and the variable's name.
func (r *lineReader) stands(rs []rune, deep int) (text string, n int, name string) {
	s := string(rs)
	re := shName
	if r.win {
		if re = winName; s[0] == '%' {
			re = cmdName
		}
	}
	switch g := re.FindStringSubmatch(s); {
	case g != nil:
		name = g[1] + g[2]
		return r.value(name, s[0] == '%'), len([]rune(g[0])), name
	case strings.HasPrefix(s, "$("), s[0] == '`':
		inner, n := bracketed(rs)
		if deep >= namesDeep {
			return unknownPart, n, ""
		}
		at := r.cwd
		r.read(inner, deep+1)
		at, r.cwd = r.cwd, at // $(cd ..; pwd): it's back where it was after that
		return r.prints(inner, at), n, ""
	case strings.HasPrefix(s, "${"):
		inner, n := bracketed(rs)
		if _, other, ok := strings.Cut(inner, "-"); ok && deep < namesDeep { // ${DIR:-~/.ssh}
			r.read(other, deep+1)
		}
		return unknownPart, n, ""
	case strings.HasPrefix(s, "$'") && !r.win: // $'\x2e' is a dot
		if end := strings.Index(s[2:], "'"); end >= 0 {
			return quotedPattern.Replace(ansiText.ReplaceAllStringFunc(s[2:2+end], func(c string) string {
				g := ansiText.FindStringSubmatch(c)
				for i, base := range []int{16, 16, 8} {
					if v, err := strconv.ParseUint(g[i+1], base, 32); err == nil && v > 0 {
						return string(rune(v))
					}
				}
				return g[4]
			})), len([]rune(s[:3+end])), ""
		}
	case strings.HasPrefix(s, `$"`) && !r.win: // as "..." alone
		return "", 1, ""
	case s[0] == '$' && len(rs) > 1 && !strings.ContainsRune(" \t\n\"'/\\", rs[1]): // $1, $@, $_
		return unknownPart, 2, ""
	}
	return s[:1], 1, "" // a plain $ or %
}

// bracketed is what stands in the brackets after a $, or in backticks, where rs begins, and how long it is with them.
func bracketed(rs []rune) (string, int) {
	open, shut, from := rs[0], rs[0], 1
	if rs[0] == '$' {
		open, shut, from = rs[1], map[rune]rune{'(': ')', '{': '}'}[rs[1]], 2
	}
	for i, deep := from, 1; i < len(rs); i++ {
		switch rs[i] {
		case shut:
			if deep--; deep == 0 {
				return string(rs[from:i]), i + 1
			}
		case open:
			deep++
		}
	}
	return string(rs[from:]), len(rs)
}

// prints is what a command in a line gives back, for the few that only say a path again. at is where it ends up.
func (r *lineReader) prints(line, at string) string {
	var words []lineWord
	r.scan(line, namesDeep, func(w lineWord) { words = append(words, w) })
	switch {
	case len(words) > 0 && slices.Contains([]string{"pwd", "gl", "get-location"}, strings.ToLower(words[len(words)-1].text)):
		return at
	case len(words) == 1 && (words[0].quoted || words[0].name != ""):
		return words[0].text
	case len(words) == 2 && slices.Contains(saysPath, strings.ToLower(words[0].text)):
		if full := r.full(words[1].text); full != "" {
			return full
		}
		return words[1].text
	}
	return unknownPart
}

// value is what a variable holds: unknownPart when that isn't known, or when it's no single path (PATH is a list).
func (r *lineReader) value(name string, cmd bool) string {
	own := r.vars[name]
	v, ok := r.env[name]
	if r.win {
		if name = strings.ToLower(name); cmd {
			name = "env:" + name
		}
		env, isEnv := strings.CutPrefix(name, "env:")
		if v, ok = r.env[env]; !isEnv && name != "home" {
			ok = false
		}
		own = r.vars[name]
	}
	switch low := strings.ToLower(name); {
	case own != "":
		return own
	case low == "home" && !ok:
		return r.home
	case low == "pwd", low == "env:cd":
		return r.cwd
	case !ok || strings.Contains(v, ";") || strings.LastIndexByte(v, ':') > 1:
		return unknownPart
	}
	return v
}

// ---------- the paths in a word ----------

// name keeps the places a word may name: itself, and what follows an = or a : in it (--out=~/x, src:/data), or a + or
// a comma in another program's own line.
func (r *lineReader) name(w lineWord) {
	for _, text := range r.braces(w.text) {
		n := namedPath{write: w.write, there: w.quoted && r.sentence(text)}
		n.whole = true
		r.place(text, n)
		if n.whole = false; strings.Contains(text, "://") {
			continue
		}
		cuts := []int{-1}
		for i, c := range text {
			if strings.ContainsRune("=:,+;@", c) && !(c == ':' && i < 2) {
				cuts = append(cuts, i)
			}
		}
		for k, i := range cuts[:min(len(cuts), 50)] {
			if i >= 0 {
				r.place(text[i+1:], n)
			}
			if k+1 < len(cuts) {
				r.place(text[i+1:cuts[k+1]], n)
			}
		}
	}
}

// sentence says whether a word in quotes may be one: there are spaces in it, and not only in the home folder's own path.
func (r *lineReader) sentence(text string) bool {
	if text = r.slashes(text); len(text) >= len(r.home) && strings.EqualFold(text[:len(r.home)], r.home) {
		text = text[len(r.home):]
	}
	return strings.ContainsAny(text, " \t\n")
}

// braces are what bash makes of a word with braces in it: ~/{.ssh,.aws}/config is two.
func (r *lineReader) braces(s string) []string {
	todo := []string{s}
	var out []string
	for len(todo) > 0 && len(out)+len(todo) < 100 && !r.win {
		s, todo = todo[0], todo[1:]
		shut := strings.IndexByte(s, '}')
		open := strings.LastIndexByte(s[:max(shut, 0)], '{')
		if open < 0 || !strings.Contains(s[open:shut], ",") {
			out = append(out, s)
			continue
		}
		for _, e := range strings.Split(s[open+1:shut], ",") {
			todo = append(todo, s[:open]+e+s[shut+1:])
		}
	}
	return append(out, todo...)
}

var (
	otherScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]+://`)
	provider    = regexp.MustCompile(`(?i)^(?:microsoft\.powershell\.core/)?filesystem::`)
	longPath    = regexp.MustCompile(`(?i)^/[/?][?.]/(unc/)?`)                                                                          // \\?\C:\x, \??\C:\x, \\.\C:\x
	ownShare    = regexp.MustCompile(`(?i)^//[^/]+/([a-z])\$(?:/|$)`)                                                                   // \\localhost\c$\x
	unixDrive   = regexp.MustCompile(`(?i)^/(?:mnt/|cygdrive/)?([a-z])/`)                                                               // C: as WSL and Git's bash write it
	folderNames = map[string]string{"applicationdata": "appdata", "localapplicationdata": "localappdata", "userprofile": "userprofile"} // [Environment]::GetFolderPath's
)

// slashes is a word as a path with / only.
func (r *lineReader) slashes(p string) string {
	if r.win {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return p
}

// place keeps the place that p names, when it's a path. n says what else is known of it.
func (r *lineReader) place(p string, n namedPath) {
	p = r.slashes(p)
	if f, ok := filePath(p); ok {
		if p = r.slashes(f); r.win {
			p = strings.TrimPrefix(p, "/")
		}
	} else if otherScheme.MatchString(p) {
		return
	}
	part := func(p string) {
		n := n
		n.path = p
		r.parts = append(r.parts, n)
	}
	if head, _, unknown := strings.Cut(p, unknownPart); unknown {
		dir := head[:strings.LastIndex(head, "/")+1]
		if full := r.full(dir); full != "" {
			r.folders = append(r.folders, namedPath{path: full, there: n.there})
			n := n
			n.path, n.maybe = path.Join(full, p[len(dir):]), true
			r.keep(n)
		}
		if rest := p[strings.LastIndex(p, unknownPart)+1:]; strings.Trim(rest, "/.") != "" { // it may follow the home folder
			part(strings.TrimLeft(rest, "/"))
			n.path, n.maybe = path.Join(r.home, rest), true
			r.keep(n)
		}
		return
	}
	if at, ok := r.env[folderNames[strings.ToLower(p)]]; ok && r.win {
		p = at
	}
	full := r.full(p)
	if full == "" {
		if strings.Trim(p, "./") == "" && !strings.Contains(p, "..") {
			return
		}
		part(p)
		n.path = path.Join(r.cwd, r.trimmed(p))
		if r.keep(n); strings.Contains(p, "..") {
			r.folders = append(r.folders, n)
		}
		return
	}
	n.path = full
	r.folders = append(r.folders, n)
	r.keep(n)
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !atTop(p) { // (Get-Item ~).FullName + "\.ssh"
		part(strings.TrimLeft(p, "/"))
		n.path, n.maybe = path.Join(r.home, p), true
		r.keep(n)
	}
}

// atTop says whether a path's first folder is there at the disk's top: then it's no rest of another path.
var atTop = func(p string) bool {
	first, _, _ := strings.Cut(strings.TrimLeft(p, "/"), "/")
	_, err := os.Lstat(filepath.FromSlash("/" + first))
	return first == "" || err == nil
}

// full is the place a word names in full ("": it's a path from somewhere else, or none).
func (r *lineReader) full(p string) string {
	drive := func(p string) bool {
		return r.win && len(p) > 1 && p[1] == ':' && (p[0]|0x20) >= 'a' && (p[0]|0x20) <= 'z'
	}
	if p = r.slashes(p); r.win {
		p = provider.ReplaceAllString(p, "")
		if g := longPath.FindStringSubmatch(p); g != nil {
			p = p[len(g[0]):]
			if g[1] != "" {
				p = "//" + p
			}
		}
		if g := ownShare.FindStringSubmatch(p); g != nil {
			p = g[1] + ":/" + p[len(g[0]):]
		} else if g := unixDrive.FindStringSubmatch(p); g != nil && drive(r.dir) {
			p = g[1] + ":/" + p[len(g[0]):]
		}
		p = r.trimmed(p)
	}
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		return path.Join(r.home, p[1:])
	case strings.HasPrefix(p, "~"): // ~alex
		name, rest, _ := strings.Cut(p[1:], "/")
		if strings.Trim(name, "+-0123456789") == "" || r.home == "" {
			return ""
		}
		return path.Join(path.Dir(r.home), name, rest)
	case r.win && strings.HasPrefix(p, "//"):
		return "/" + path.Clean(p[1:])
	case drive(p) && len(p) > 2 && p[2] == '/':
		return p[:2] + path.Clean(p[2:])
	case drive(p): // C:x is in the folder the line is in on that disk
		if drive(r.cwd) && strings.EqualFold(r.cwd[:1], p[:1]) {
			return path.Join(r.cwd, p[2:])
		}
		return p[:2] + path.Join("/", p[2:])
	case strings.HasPrefix(p, "/") && drive(r.dir):
		return r.dir[:2] + path.Clean(p)
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	}
	return ""
}

// trimmed is a path without what Windows leaves out of its names: dots and spaces at a name's end, and the parts of a
// file that nobody sees (x.txt::$DATA).
func (r *lineReader) trimmed(p string) string {
	if !r.win {
		return p
	}
	disk := ""
	if len(p) > 1 && p[1] == ':' {
		disk, p = p[:2], p[2:]
	}
	parts := strings.Split(p, "/")
	for i, s := range parts {
		if s, _, _ = strings.Cut(s, ":"); strings.Trim(s, ". ") != "" {
			s = strings.TrimRight(s, ". ")
		}
		parts[i] = s
	}
	return disk + strings.Join(parts, "/")
}

// ---------- what stays closed ----------

func isPattern(p string) bool { return strings.ContainsAny(p, "*?["+unknownPart) }

// patternIn says whether a pattern may lead to a place, or into it, and what of the pattern is left then. A bare * is
// a folder's whole content, no name for one thing in it. sh: its * leaves hidden files out.
func patternIn(pattern, place string, sh bool) (rest string, ok bool) {
	of, parts := strings.Split(place, "/"), strings.Split(pattern, "/")
	if len(parts) < len(of) {
		return "", false
	}
	for i, name := range of {
		if !partIs(parts[i], name, sh) || i == len(parts)-1 && parts[i] != name && strings.Trim(parts[i], "*."+unknownPart) == "" {
			return "", false
		}
	}
	return strings.Join(parts[len(of):], "/"), true
}

// partIs says whether a part of a pattern may stand for a name.
func partIs(pattern, name string, sh bool) bool {
	if sh && strings.HasPrefix(name, ".") && !strings.HasPrefix(pattern, ".") && !strings.HasPrefix(pattern, unknownPart) {
		return false
	}
	ok, err := path.Match(goPattern(pattern), name)
	return pattern == name || ok && err == nil
}

// goPattern is a shell's pattern as Go writes one.
func goPattern(p string) string {
	return strings.NewReplacer("[!", "[^", unknownPart, "*").Replace(p)
}

// linePlace is where a command of this chat would run.
func (ts *toolSet) linePlace(line, dir string) linePlace {
	cache, tmp := filepath.Join(ts.app.dataDir, "command-cache"), filepath.Join(os.TempDir(), "chi-cmd-own") // (it gets one of its own as it starts)
	at := linePlace{home: filepath.ToSlash(homeDir()), dir: filepath.ToSlash(dir), env: map[string]string{}, own: []string{filepath.ToSlash(tmp), filepath.ToSlash(cache)}}
	for _, kv := range commandEnv("", line, cmdFence{folder: dir, cache: cache}, nil, false) {
		k, v, _ := strings.Cut(kv, "=")
		if slices.Contains([]string{"TMPDIR", "TMP", "TEMP"}, strings.ToUpper(k)) {
			v = tmp
		}
		if commandOS == "windows" {
			k = strings.ToLower(k)
		}
		at.env[k] = filepath.ToSlash(v)
	}
	return at
}

// thereOf are the places past dir that a line plainly names and that are there, by their real paths.
func thereOf(names []namedPath, dir string) (out []string) {
	for _, n := range names {
		full := filepath.FromSlash(plainPattern.Replace(n.path))
		if n.maybe || n.write || isPattern(n.path) || otherComputer(full) {
			continue
		}
		if real, err := filepath.EvalSymlinks(full); err == nil && !inDir(dir, real) && real != filepath.Dir(real) {
			out = append(out, real)
		}
	}
	return out
}

func otherComputer(full string) bool { return strings.HasPrefix(filepath.ToSlash(full), "//") }

// namesClosed is why a command isn't even asked about: it names something that stays closed, in whatever way.
func (ts *toolSet) namesClosed(names []namedPath, dir string) error {
	own := foldPath(resolved(dir))
	shut := func(full string) string {
		for _, p := range ts.shut().in(foldPath(firmPath(full))) {
			if !closeIn(p.path, own) && !(p.what == appsOwn && toolPlace(full)) { // a chat's folder in one of them is the chat's own
				return p.what + " are kept there"
			}
		}
		return ""
	}
	const keyFile = "such a file holds keys or passwords"
	for _, n := range names {
		full := filepath.FromSlash(plainPattern.Replace(n.path))
		if isPattern(n.path) {
			if at, why := ts.patternClosed(n, own); why != "" {
				return ts.staysClosed(tellPath(at), why, n.write)
			}
			continue
		}
		there := false
		if !otherComputer(full) { // which isn't called for this
			_, err := os.Lstat(full)
			there = err == nil
		}
		if why := shut(full); why != "" && (there || !n.there) {
			return ts.staysClosed(tellPath(full), why, n.write)
		}
		name, keys := filepath.Base(full), n.whole && !n.write && keysName(filepath.Base(full))
		if keys && (there || n.maybe && holdsHome(filepath.Dir(full))) { // cat .env (a program of the folder reads its own, a model doesn't); find ~ -name id_rsa
			if !inDir(dir, full) && there {
				name = tellPath(full)
			}
			return ts.staysClosed(name, keyFile, false)
		}
		if !there {
			continue
		}
		real, err := filepath.EvalSymlinks(full)
		if err != nil || inDir(dir, real) {
			continue
		}
		if why := shut(real); why != "" {
			return ts.staysClosed(tellPath(real), why, n.write)
		}
	}
	return nil
}

func keysName(name string) bool { return closedFile.MatchString(name) && !sampleEnv.MatchString(name) }

// patternClosed is namesClosed for a pattern: it counts when it leads to something that's there.
func (ts *toolSet) patternClosed(n namedPath, own string) (at, why string) {
	s, sh, f := ts.shut(), commandOS != "windows", foldPath(filepath.FromSlash(n.path))
	places := slices.Clone(s.others)
	for _, home := range append(slices.Clone(s.mine), homesOn(f)...) {
		for _, p := range s.inHome {
			places = append(places, privatePlace{filepath.Join(home, p.path), p.what})
		}
	}
	for _, p := range places {
		rest, ok := patternIn(filepath.ToSlash(f), filepath.ToSlash(p.path), sh)
		if !ok || closeIn(p.path, own) || rest != "" && runtime.GOOS == "darwin" && strings.Contains(p.path, "/library/") {
			continue // (macOS may ask when an app's own folder is opened, and there the fence keeps it shut)
		}
		if found, _ := filepath.Glob(filepath.Join(p.path, filepath.FromSlash(goPattern(rest)))); len(found) > 0 {
			return found[0], p.what + " are kept there"
		}
	}
	dir, name := path.Split(n.path)
	in := filepath.FromSlash(path.Clean(dir))
	if n.write || !n.whole || strings.Trim(name, "*?."+unknownPart) == "" || strings.Contains(dir, unknownPart) || macAsksToo(in) && !closeIn(own, foldPath(in)) {
		return "", ""
	}
	found, _ := filepath.Glob(filepath.FromSlash(goPattern(n.path))) // cat .env*
	for _, p := range found {
		if base := filepath.Base(p); keysName(base) && partIs(name, base, sh) {
			return p, "such a file holds keys or passwords"
		}
	}
	return "", ""
}
