package main

// Reading a model's command line, as far as Chimera needs to: what it says when it's written strangely, the files
// it names (the person is shown them, and only those are read past its folder), and what it runs that stands in a
// file rather than in the line (an npm script, a Makefile, a shell script), so a yes for the chat holds for what
// was seen and not for what the file says later. It isn't a shell's own reading, and nothing rests on it alone:
// what the line can do is the fence's to decide (command_fence.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const commandLineMax = 4000 // characters of a command: a longer one is a script

// cleanCommand takes what a model puts around a command out of it: a fence, a prompt, a comment that would only be
// read by the person, and an & at its end (a server is left running without one).
func cleanCommand(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") && len(s) > 6 {
		s = strings.TrimSuffix(s, "```")
		_, s, _ = strings.Cut(s, "\n")
		s = strings.TrimSpace(s)
	}
	s = strings.TrimSpace(strings.TrimPrefix(s, "$ "))
	if !strings.Contains(s, "<<") { // text handed to a program keeps its #s
		s = withoutComments(s)
	}
	if t := strings.TrimSpace(strings.TrimSuffix(s, "&")); t != strings.TrimSpace(s) && !strings.HasSuffix(t, "&") {
		s = t
	}
	return strings.TrimSpace(s)
}

// withoutComments leaves out what a shell takes for a comment: from a # that starts a word to the end of its line.
func withoutComments(s string) string {
	var b strings.Builder
	quote := rune(0)
	prev := ' '
	slashes := commandOS != "windows" // where \ takes what the next character means away: PowerShell writes paths with it
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == '\\' && slashes && quote == '"' && i+1 < len(rs) {
				b.WriteRune(r)
				i++
				r = rs[i]
			} else if r == quote {
				quote = 0
			}
		case r == '\\' && slashes && i+1 < len(rs):
			b.WriteRune(r)
			i++
			r = rs[i]
		case r == '\'' || r == '"' || r == '`' && slashes:
			if r != '`' {
				quote = r
			}
		case r == '#' && strings.ContainsRune(" \t\n;&|(", prev):
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
			for b.Len() > 0 && strings.HasSuffix(b.String(), " ") {
				t := strings.TrimRight(b.String(), " \t")
				b.Reset()
				b.WriteString(t)
			}
			if i >= len(rs) {
				return b.String()
			}
			r = '\n'
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

// oddCommand is why a command isn't even asked about ("" when it's fine): what the person would read isn't what
// would run, or it asks for something no command gets.
func oddCommand(s string) (tell, shown string) {
	switch {
	case s == "":
		return `Say what to run: {"command": "npm test"}. Or give stop and a number to stop one that was left running.`, "it didn't say what"
	case !utf8.ValidString(s):
		return "The command has bytes that aren't text. Write it again in plain characters.", "it had characters that don't show"
	case utf8.RuneCountInString(s) > commandLineMax:
		return fmt.Sprintf("That's over %s characters, more than a person can check. Write it to a file with write_file, then run the file.", fmtNum(commandLineMax)), "it was too long to check"
	case strings.Contains(s, "\n\n\n") || strings.Contains(s, strings.Repeat(" ", 40)) || strings.Contains(s, strings.Repeat("\t", 8)):
		return "The command has long stretches of nothing in it, which could hide the rest from the person. Write it again without them.", "it had long gaps in it"
	}
	for i, r := range []rune(s) {
		if v := visibleCode(string(r)); v != string(r) {
			return fmt.Sprintf("The command has a character that doesn't show (%s, at place %d). Write it again in plain characters.", v, i+1), "it had characters that don't show"
		}
	}
	for _, w := range shellWords(s) {
		base := strings.ToLower(strings.TrimSuffix(path.Base(filepath.ToSlash(w.text)), ".exe"))
		if !w.quoted && slices.Contains([]string{"sudo", "su", "doas", "pkexec", "gsudo", "runas"}, base) && (w.first || base != "su") {
			return "Commands never run as the computer's administrator here, so nothing was run. Do it without `" + base + "`, or tell the person what to run themselves.", "`" + base + "` is never run"
		}
	}
	return "", ""
}

// shellWord is a word of a command line. first: a program's name stands there.
type shellWord struct {
	text   string
	first  bool
	quoted bool // some of it was in quotes
	writes bool // after a >: a file the shell writes
}

// shellWords are a command line's words, with quotes and backslashes taken out.
func shellWords(s string) (out []shellWord) {
	var cur strings.Builder
	have, quoted, first, writes := false, false, true, false
	slashes := commandOS != "windows"
	flush := func() {
		if have {
			w := shellWord{text: cur.String(), first: first, quoted: quoted, writes: writes}
			out = append(out, w)
			if !writes {
				// A=1 npm test: the program comes after what it's given.
				first = first && !quoted && (assignment.MatchString(w.text) || slices.Contains(passesOn, w.text))
			}
		}
		cur.Reset()
		have, quoted, writes = false, false, false
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\\' && slashes && i+1 < len(rs):
			i++
			if rs[i] != '\n' {
				cur.WriteRune(rs[i])
				have = true
			}
		case r == '\'' || r == '"':
			have, quoted = true, true
			for i++; i < len(rs) && rs[i] != r; i++ {
				if rs[i] == '\\' && slashes && r == '"' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]) {
					i++
				}
				cur.WriteRune(rs[i])
			}
		case r == ' ' || r == '\t':
			flush()
		case strings.ContainsRune("\n;&|()`", r):
			flush()
			first = true
		case r == '<' || r == '>':
			if digits(cur.String()) { // 2>
				cur.Reset()
				have = false
			}
			flush()
			for i+1 < len(rs) && strings.ContainsRune("<>&", rs[i+1]) {
				i++
			}
			writes = r == '>'
			for i+1 < len(rs) && rs[i+1] == ' ' {
				i++
			}
		default:
			cur.WriteRune(r)
			have = true
		}
	}
	flush()
	return out
}

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// passesOn are words after which the next one is a program's name too.
var passesOn = []string{"env", "nohup", "time", "exec", "command", "nice", "xargs", "then", "do", "else", "if", "while", "!", "{", "eval"}

func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// namedPaths are the files and folders past dir that a command names: full paths, ~ and $HOME, and ../. Each is
// something there; of a pattern (*.csv) it's the folder it's in.
func namedPaths(words []shellWord, dir string) (out []string) {
	for _, w := range words {
		if w.writes {
			continue
		}
		for _, s := range pathsIn(w.text) {
			full := ""
			switch p := strings.ReplaceAll(strings.ReplaceAll(s, "${HOME}", "~"), "$HOME", "~"); {
			case p == "~" || strings.HasPrefix(p, "~/"):
				full = filepath.Join(homeDir(), filepath.FromSlash(strings.TrimPrefix(p, "~")))
			case filepath.IsAbs(filepath.FromSlash(p)):
				full = filepath.Clean(filepath.FromSlash(p))
			case p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "/../") || strings.HasSuffix(p, "/.."):
				full = filepath.Join(dir, filepath.FromSlash(p))
			default:
				continue
			}
			if i := strings.IndexAny(full, "*?[{"); i >= 0 {
				full = filepath.Dir(full[:i] + "x")
			}
			real, err := filepath.EvalSymlinks(full)
			if err != nil || inDir(dir, real) || slices.Contains(out, real) || real == filepath.Dir(real) {
				continue
			}
			out = append(out, real)
		}
	}
	return out
}

// pathsIn are the paths a word can hold: itself, and what follows an = or a : in it (--out=~/x, src:/data).
func pathsIn(w string) []string {
	if strings.Contains(w, "://") {
		if p, ok := strings.CutPrefix(w, "file://"); ok {
			return []string{p}
		}
		return nil
	}
	out := []string{w}
	for i, r := range w {
		if (r == '=' || r == ':' && i > 1) && i+1 < len(w) {
			out = append(out, w[i+1:])
		}
	}
	return out
}

// portsNamed are the ports of this computer a command names: localhost:3000.
func portsNamed(s string) (out []int) {
	for _, g := range localNamed.FindAllStringSubmatch(s, 20) {
		n := 0
		fmt.Sscan(g[1], &n)
		if n > 0 && n < 65536 && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

var localNamed = regexp.MustCompile(`(?i)(?:\blocalhost|\b127\.0\.0\.1|\[::1\]):(\d{1,5})\b`)

// everyAddress says whether a command itself asks for a server other devices can reach.
var everyAddress = regexp.MustCompile(`(?:^|[\s=])(?:0\.0\.0\.0|\[?::\]?)(?:[\s:]|$)|--host(?:[\s=]+(?:0\.0\.0\.0|true)|\s*$|\s+-)|--listen(?:\s*$|\s+-)|(?:^|\s)-l\s+tcp://0\.0\.0\.0`)

// ---------- what it runs that stands in a file ----------

// fromFiles is what a command runs that isn't in the line: a line for the question on each, and each file's sum.
type fromFiles struct {
	lines []string          // "`npm test` runs: node --test"
	sums  map[string]string // the file, from the command's folder, to the sum of what counts in it
}

// say is the sums as a grant keeps them.
func (f fromFiles) say() string {
	var out []string
	for n, s := range f.sums {
		out = append(out, n+"="+s)
	}
	sort.Strings(out)
	return strings.Join(out, ";")
}

func shortSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:8])
}

// makers are programs that run what a file in the folder says, and that file.
var makers = map[string][]string{
	"make": {"GNUmakefile", "makefile", "Makefile"}, "gmake": {"GNUmakefile", "makefile", "Makefile"}, "just": {"justfile", "Justfile", ".justfile"}, "task": {"Taskfile.yml", "Taskfile.yaml", "taskfile.yml"},
	"rake": {"Rakefile", "rakefile"}, "tox": {"tox.ini"}, "nox": {"noxfile.py"}, "invoke": {"tasks.py"}, "docker-compose": {"compose.yaml", "docker-compose.yml"}, "ant": {"build.xml"},
}

var scriptEnds = regexp.MustCompile(`(?i)\.(sh|bash|zsh|command|ps1|bat|cmd)$`)
var codeEnds = regexp.MustCompile(`(?i)\.(py|js|mjs|cjs|ts|mts|tsx|jsx|rb|pl|php|go|lua|r|jl|swift|kts?|java|awk|sql)$`)

// runsFrom looks at what a command would run in dir. Shell scripts, npm's scripts and Makefiles count always: they
// are command lines themselves. all: other programs' files the line names count too (one that may use the
// internet could send what it reads, so what it is matters).
func runsFrom(words []shellWord, dir string, all bool) fromFiles {
	f := fromFiles{sums: map[string]string{}}
	at := dir
	file := func(name string) (string, []byte, bool) { // a regular file in the command's folder
		full := filepath.Join(at, filepath.FromSlash(name))
		if filepath.IsAbs(filepath.FromSlash(name)) {
			full = filepath.Clean(filepath.FromSlash(name))
		}
		real, err := filepath.EvalSymlinks(full)
		if err != nil || !inDir(dir, real) || len(f.sums) >= 20 {
			return "", nil, false
		}
		st, err := os.Stat(real)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 4<<20 {
			return "", nil, false
		}
		b, err := os.ReadFile(real)
		return relIn(dir, real), b, err == nil
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !w.first {
			if (scriptEnds.MatchString(w.text) || all && codeEnds.MatchString(w.text)) && !w.writes {
				if rel, b, ok := file(w.text); ok {
					f.sums[rel] = shortSum(b)
				}
			}
			continue
		}
		var args []string // this program's own
		for j := i + 1; j < len(words) && !words[j].first; j++ {
			if !words[j].writes {
				args = append(args, words[j].text)
			}
		}
		name := strings.ToLower(path.Base(filepath.ToSlash(w.text)))
		switch {
		case name == "cd" && len(args) > 0:
			if real, err := filepath.EvalSymlinks(filepath.Join(at, filepath.FromSlash(args[0]))); err == nil && inDir(dir, real) {
				at = real
			}
		case slices.Contains([]string{"npm", "pnpm", "yarn", "bun"}, name):
			if script := npmScript(name, args); script != "" {
				rel, b, ok := file("package.json")
				if !ok {
					break
				}
				if text := npmRuns(b, script); text != "" {
					f.lines = append(f.lines, fmt.Sprintf("`%s` runs what %s says: %s", strings.Join(append([]string{name}, args...), " "), rel, text))
					f.sums[rel] = shortSum([]byte(script + "\n" + text))
				}
			}
		case makers[name] != nil:
			there, _ := os.ReadDir(at)
			for _, m := range makers[name] {
				if !slices.ContainsFunc(there, func(e os.DirEntry) bool { return e.Name() == m }) {
					continue // a Mac finds a Makefile by "makefile" too
				}
				if rel, b, ok := file(m); ok {
					f.lines = append(f.lines, fmt.Sprintf("`%s` runs what %s says.", name, rel))
					f.sums[rel] = shortSum(b)
					break
				}
			}
		case strings.Contains(w.text, "/"): // ./build.sh, scripts/deploy
			if rel, b, ok := file(w.text); ok && (all || scriptEnds.MatchString(rel) || strings.HasPrefix(string(b[:min(len(b), 2)]), "#!")) {
				f.sums[rel] = shortSum(b)
			}
		}
	}
	return f
}

// npmScript is the script of package.json a call runs ("": none, as npm install).
func npmScript(name string, args []string) string {
	var plain []string
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			plain = append(plain, a)
		}
	}
	if len(plain) == 0 {
		return ""
	}
	switch plain[0] {
	case "test", "t", "tst":
		return "test"
	case "start", "stop", "restart":
		return plain[0]
	case "run", "run-script", "rum", "urn":
		if len(plain) > 1 {
			return plain[1]
		}
		return ""
	}
	if name != "npm" { // yarn dev, pnpm dev, bun dev
		return plain[0]
	}
	return ""
}

// npmRuns is what a script of package.json runs, with what npm runs before and after it.
func npmRuns(b []byte, script string) string {
	var p struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &p) != nil || p.Scripts[script] == "" {
		return ""
	}
	var out []string
	for _, n := range []string{"pre" + script, script, "post" + script} {
		if s := strings.TrimSpace(p.Scripts[n]); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "; then ")
}
