package main

// Code a model gives run_script to run (tool set 13), taken as it was meant. Small models write it as they would in a
// notebook: a value on the last line and no print, the folder's files by their full path, and now and then escaped
// once too often. In the trials of Dec 22 2026 most of Qwen3 4B's scripts came to nothing for one of these, and the
// sum it then told the person was made up.

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// runCodeBoot starts the code: its own folder and the chat's first on the path, its name and arguments as a script's.
// A last line that's only a value is printed, and a path in the code that names the chat's folder (chatNames) means the
// copy it runs in. What it imports for that stays out of the code's way.
const runCodeBoot = `def _chimera_show(v):
    if v is not None:
        print(v)
def _chimera_code():
    import ast, os, re, sys
    p = sys.argv[1]
    sys.argv = sys.argv[1:]
    here = os.getcwd()
    sys.path[:0] = [os.path.dirname(os.path.abspath(p)), here]
    globals()['__file__'] = p
    with open(p, 'rb') as f:
        t = ast.parse(f.read(), p)
    def moved(s):
        for f in {NAMES}:
            for x in (s, re.sub('^/(?:Users|home)/[^/]+/', '~/', s)):
                if x == f or x.startswith(f + '/'):
                    return here + x[len(f):]
        return s
    for n in ast.walk(t):
        if isinstance(n, ast.Constant) and isinstance(n.value, str) and len(n.value) < 4096:
            n.value = moved(n.value)
    e = t.body[-1] if t.body else None
    if isinstance(e, ast.Expr) and not isinstance(e.value, ast.Constant):
        v = e.value
        if not (isinstance(v, ast.Call) and getattr(v.func, 'attr', '') in ('write', 'writelines', 'writerow', 'writerows')):
            e.value = ast.copy_location(ast.Call(ast.copy_location(ast.Name('_chimera_show', ast.Load()), v), [v], []), v)
    return compile(t, p, 'exec')
exec(_chimera_code())
`

// codeBoot is runCodeBoot for a chat's folder, which code may name by its real path or as models are told it (~/…).
func codeBoot(folder string) string {
	names := []string{tellPath(folder), folder}
	if real, err := filepath.EvalSymlinks(folder); err == nil && !slices.Contains(names, real) {
		names = append(names, real)
	}
	b, _ := json.Marshal(names) // a list of JSON's strings reads the same in Python
	return strings.Replace(runCodeBoot, "{NAMES}", string(b), 1)
}

// mendCode is code as it was meant: without the fence it came in, and, when it can't be read as Python, with what was
// escaped once too often put back ("x = 1\ny = 2" on one line, "\&" for &), if that makes it Python.
func mendCode(code string) string {
	if m := runFence.FindStringSubmatch(code); m != nil {
		code = m[1] + "\n"
	}
	if _, bad := pyParse(code); bad == nil {
		return code
	}
	if mended := unescapeCode(code); mended != code {
		if _, bad := pyParse(mended); bad == nil {
			return mended
		}
	}
	return code
}

var runFence = regexp.MustCompile("(?s)^\\s*```(?:python3?|py)?[ \\t]*\\n(.*?)\\n?```\\s*$")

// unescapeCode takes the backslash off what's escaped between a script's strings, and in a string whose own quotes are
// escaped too.
func unescapeCode(code string) string {
	var b strings.Builder
	quote, escaped := "", false // the string it's in, and whether its quotes had a backslash
	take := func(i int) int {   // what's escaped at i, put back; how many bytes it took
		if i+1 >= len(code) {
			b.WriteByte('\\')
			return 1
		}
		switch c := code[i+1]; c {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
		case 'u':
			if i+6 <= len(code) {
				if r, err := strconv.ParseUint(code[i+2:i+6], 16, 32); err == nil {
					b.WriteRune(rune(r))
					return 6
				}
			}
			b.WriteString(`\u`)
		case '\n', '\r': // a line that goes on in the next
			b.WriteString(code[i : i+2])
		default:
			b.WriteByte(c)
		}
		return 2
	}
	for i := 0; i < len(code); {
		switch {
		case quote == "" && code[i] == '#': // a comment, to the end of its line
			n := strings.IndexByte(code[i:], '\n')
			if m := strings.Index(code[i:], `\n`); m >= 0 && (n < 0 || m < n) {
				n = m
			}
			if n < 0 {
				n = len(code) - i
			}
			b.WriteString(code[i : i+n])
			i += n
		case quote != "" && code[i] == '\n' && !strings.HasSuffix(quote, strings.Repeat(quote[len(quote)-1:], 3)): // a string ends with its line
			quote = ""
			b.WriteByte('\n')
			i++
		case quote == "" && (code[i] == '"' || code[i] == '\'' || code[i] == '\\' && i+1 < len(code) && (code[i+1] == '"' || code[i+1] == '\'')):
			escaped = code[i] == '\\'
			if escaped {
				quote = code[i : i+2]
				i += 2
			} else if quote = code[i : i+1]; strings.HasPrefix(code[i:], strings.Repeat(quote, 3)) {
				quote = strings.Repeat(quote, 3)
				i += 3
			} else {
				i++
			}
			b.WriteString(strings.TrimPrefix(quote, `\`))
		case quote != "" && strings.HasPrefix(code[i:], quote):
			b.WriteString(strings.TrimPrefix(quote, `\`))
			i += len(quote)
			quote = ""
		case code[i] == '\\' && quote != "" && !escaped && i+1 < len(code): // the string's own
			b.WriteString(code[i : i+2])
			i += 2
		case code[i] == '\\' && escaped && quote != "" && i+1 < len(code) && code[i+1] == '\\': // "\\n" in it is its own \n
			b.WriteByte('\\')
			i += 2
		case code[i] == '\\' && (quote == "" || !escaped):
			i += take(i)
		default:
			b.WriteByte(code[i])
			i++
		}
	}
	return b.String()
}

var quotedName = regexp.MustCompile(`['"]([^'"]+)['"]`)

// codeHint is how to put a script's error right, for what models meet most: a file by a path that isn't there where
// scripts run, and a module nobody installed. files are those in the copy the script ran in.
func codeHint(e pyError, files map[string]runStamp) string {
	m := quotedName.FindStringSubmatch(e.Msg)
	if m == nil {
		return ""
	}
	switch e.Type {
	case "FileNotFoundError":
		var here []string
		for f := range files {
			if strings.EqualFold(path.Base(f), path.Base(strings.ReplaceAll(m[1], `\`, "/"))) {
				here = append(here, strconv.Quote(f))
			}
		}
		slices.Sort(here)
		if len(here) > 0 {
			return "A script runs in this chat's folder, so open it as " + strings.Join(here[:min(len(here), 3)], " or ") + "."
		}
		return "A script only sees this chat's folder, and no file there has that name. Read a file from elsewhere with read_file, and put what you need of it in the code."
	case "ModuleNotFoundError":
		with := "Python's own modules"
		if strings.HasPrefix(m[1], "pandas") || strings.HasPrefix(m[1], "numpy") {
			with += ", like csv for a table"
		}
		return fmt.Sprintf("%s isn't installed here and can't be added: use %s.", m[1], with)
	}
	return ""
}
