package main

// Reading what a tool call asks for (tool set 13, Dec 22 2026; the older sets' calls are read so too). Small
// models slip in the same few ways: the whole of the arguments written as one string, file_path for path, text
// for content, a number as words, a field they don't need filled with "" or 0. What they mean is plain, so it's
// read that way. What can't be read is answered in plain words with how to give it: Go's own errors ("cannot
// unmarshal string into Go value of type main.toolArgs") told a model nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"unicode"
)

// argKinds is each argument's name and what it takes: text, number, yes, words (a list of them) or any.
var argKinds = func() map[string]string {
	out := map[string]string{}
	t := reflect.TypeOf(toolArgs{})
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft {
		case reflect.TypeOf(""), reflect.TypeOf(flexText("")):
			out[name] = "text"
		case reflect.TypeOf(flexInt(0)), reflect.TypeOf(flexFloat(0)):
			out[name] = "number"
		case reflect.TypeOf(flexBool(false)):
			out[name] = "yes"
		case reflect.TypeOf(flexStrings{}), reflect.TypeOf(flexNames{}):
			out[name] = "words"
		default:
			out[name] = "any"
		}
	}
	return out
}()

// mainArg is the argument a tool can't do without, or is mostly called with: arguments that are bare words are
// that one, and it's the example when they can't be read.
var mainArg = map[string]string{"list_files": "path", "read_file": "path", "search_files": "text", "look_at": "path", "write_file": "path", "edit_file": "path",
	"check_page": "path", "run_script": "code", "run_command": "command", "computer": "do", "download_file": "url", "web_search": "query", "read_url": "url",
	"read_skill": "name", "ask_computer": "task", "convert_file": "path", "look_up": "names", "find_pictures": "pictures"}

// argNames are other names models give an argument, for each tool.
var argNames = map[string]map[string]string{
	"list_files":   {"directory": "path", "dir": "path", "folder": "path", "folder_path": "path", "pattern": "name", "filter": "name", "glob": "name", "query": "name", "search": "name", "text": "name"},
	"read_file":    {"file": "path", "offset": "start_line", "start": "start_line", "line": "start_line", "limit": "max_lines", "lines": "max_lines"},
	"search_files": {"query": "text", "pattern": "text", "search": "text", "keyword": "text", "directory": "path", "dir": "path", "folder": "path", "file": "path"},
	"look_at": {"file": "path", "image": "path", "image_path": "path", "picture": "path", "prompt": "question", "query": "question", "text": "question",
		"region": "part", "area": "part", "crop": "part", "box": "part", "bbox": "part", "bbox_2d": "part", "rect": "part"},
	"write_file":     {"file": "path", "name": "path", "text": "content", "contents": "content", "body": "content", "file_text": "content", "data": "content"},
	"edit_file":      {"file": "path", "old_str": "old_string", "old_text": "old_string", "old": "old_string", "find": "old_string", "new_str": "new_string", "new_text": "new_string", "new": "new_string", "replace": "new_string", "replacement": "new_string", "changes": "edits"},
	"organize_files": {"operations": "changes", "actions": "changes", "moves": "changes", "files": "changes"},
	"convert_file":   {"file": "path", "input": "path", "source": "path", "from": "path", "output": "save_as", "output_path": "save_as", "to": "save_as", "destination": "save_as", "target": "save_as", "files": "join", "start": "keep_from", "start_time": "keep_from", "first_page": "keep_from", "end": "keep_to", "end_time": "keep_to", "last_page": "keep_to", "max_width": "width"},
	"check_page":     {"url": "path", "page": "path", "file": "path"},
	"run_script":     {"script": "code", "python": "code", "source": "code", "file": "path", "arguments": "args"},
	"run_command":    {"cmd": "command", "command_line": "command", "code": "command", "path": "folder", "cwd": "folder", "dir": "folder", "directory": "folder", "working_directory": "folder"},
	"computer":       {"action": "do", "operation": "do", "text": "what", "content": "what", "message": "what", "app": "what", "target": "what", "path": "what", "url": "what", "name": "what", "time": "at", "when": "at"},
	"download_file":  {"link": "url", "href": "url", "path": "save_as", "name": "save_as", "file_name": "save_as", "output": "save_as"},
	"web_search":     {"q": "query", "text": "query", "search": "query"},
	"read_url":       {"link": "url", "href": "url"},
	"read_skill":     {"skill": "name", "skill_name": "name"},
	"change_surface": {"file": "path", "model": "path", "name": "path", "object": "path", "surface": "material", "texture": "material", "to": "material", "stuff": "material"},
	"look_up":        {"titles": "names", "things": "names", "articles": "names", "topics": "names", "title": "names", "name": "names", "query": "names"},
	"find_pictures":  {"images": "pictures", "items": "pictures", "things": "pictures", "names": "pictures", "queries": "pictures", "query": "pictures", "of": "pictures"},
}

// argName is the name a tool has for an argument a model gave as k.
func argName(tool, k string) string {
	var b strings.Builder
	low := false
	for _, r := range strings.TrimSpace(k) { // startLine is start_line
		if unicode.IsUpper(r) && low {
			b.WriteByte('_')
		}
		low = unicode.IsLower(r)
		b.WriteRune(unicode.ToLower(r))
	}
	n := strings.ReplaceAll(b.String(), "-", "_")
	if to := argNames[tool][n]; to != "" {
		return to
	}
	switch n {
	case "file_path", "filepath", "filename", "file_name", "path_name", "pathname":
		return "path"
	}
	return n
}

// readArgs reads a call's arguments. The words are the model's answer when they can't be read, "" when they can.
func readArgs(tool string, raw json.RawMessage) (a toolArgs, words string) {
	s := strings.TrimSpace(string(raw))
	for range 2 { // all of them written as one string
		var in string
		if !strings.HasPrefix(s, `"`) || json.Unmarshal([]byte(s), &in) != nil {
			break
		}
		s = strings.TrimSpace(in)
	}
	if s == "" || s == "null" || s == "{}" {
		return a, ""
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		var one []map[string]json.RawMessage
		switch main := mainArg[tool]; {
		case json.Unmarshal([]byte(s), &one) == nil && len(one) == 1:
			m = one[0]
		case main != "" && !strings.ContainsAny(s[:1], "{["): // bare words: the one thing the tool needs
			m[main] = jsonString(s)
		default:
			return a, "Not run: its arguments couldn't be read: " + brokenJSON(s, err) + " Give them as " + argsExample(tool) + "."
		}
	}
	// By the tool's own names; one given under its own name counts before one under another.
	args := map[string]json.RawMessage{}
	for _, own := range []bool{true, false} {
		for _, k := range argKeys(m) {
			if n := argName(tool, k); (n == k) == own && (args[n] == nil || blankArg(n, args[n])) {
				args[n] = m[k]
			}
		}
	}
	a.gave = map[string]bool{}
	for _, k := range argKeys(args) {
		v := args[k]
		a.gave[k] = true
		if argKinds[k] == "" || blankArg(k, v) {
			continue // no such argument, or one filled in with nothing
		}
		v = meantFields(v, listFields()[k])
		if k == "content" && strings.HasSuffix(strings.ToLower(strings.TrimRight(string(args["path"]), "\" ")), ".json") {
			v = jsonFile(v)
		}
		if why := setArg(&a, k, v); why != "" {
			return a, fmt.Sprintf("Not run: its arguments couldn't be read: %s %s. Give them as %s.", k, why, argsExample(tool))
		}
	}
	return a, ""
}

// listFields are the fields of what each argument that's a list of things holds, as the tools' own definitions
// give them: check_page's steps, edit_file's edits, organize_files' changes, make_assets' assets, start_jobs' jobs.
var listFields = sync.OnceValue(func() map[string][]string {
	var defs []struct {
		Function struct {
			Parameters struct {
				Properties map[string]struct {
					Items struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"parameters"`
		} `json:"function"`
	}
	_ = json.Unmarshal(toolDefsOf(toolSetVersion, true), &defs)
	out := map[string][]string{}
	for _, d := range defs {
		for arg, p := range d.Function.Parameters.Properties {
			if len(p.Items.Properties) > 0 {
				out[arg] = argKeys(p.Items.Properties)
			}
		}
	}
	return out
})

// meantFields gives the things in a list their fields' own names back. llama.cpp's servers hold a model to the
// order the fields are declared in: one it writes out of turn can't have its own name any more and comes as on_,
// text2 or "to " (measured with Qwen4 on Chimera's own cable pair, Dec 2026). They were dropped without a word.
func meantFields(v json.RawMessage, fields []string) json.RawMessage {
	var list []map[string]json.RawMessage
	if len(fields) == 0 || json.Unmarshal(v, &list) != nil {
		return v
	}
	mended := false
	for _, it := range list {
		for _, k := range argKeys(it) {
			n := strings.TrimRight(strings.ToLower(strings.TrimSpace(k)), "_ 0123456789")
			if !slices.Contains(fields, k) && slices.Contains(fields, n) && it[n] == nil {
				it[n] = it[k]
				delete(it, k)
				mended = true
			}
		}
	}
	if !mended {
		return v
	}
	b, err := json.Marshal(list)
	if err != nil {
		return v
	}
	return b
}

// blankArg says whether an argument was filled in with nothing: "", null, or 0 for a number. A 0 is something
// where it's what a file should say.
func blankArg(k string, v json.RawMessage) bool {
	switch s := strings.TrimSpace(string(v)); s {
	case "", "null", `""`:
		return true
	case "0", `"0"`:
		return argKinds[k] == "number" || s == "0" && !slices.Contains([]string{"content", "old_string", "new_string"}, k)
	}
	return false
}

// jsonFile is the words of a .json file a model gave as a list: the list itself, unless it's the file's lines.
func jsonFile(v json.RawMessage) json.RawMessage {
	var list []any
	if json.Unmarshal(v, &list) != nil || len(list) == 0 {
		return v
	}
	var lines []string
	if json.Unmarshal(v, &lines) == nil && json.Valid([]byte(strings.Join(lines, "\n"))) {
		return v
	}
	return jsonString(indentJSON(v))
}

// setArg puts one argument in a, read as it was meant. It gives what's wrong with it when it can't be.
func setArg(a *toolArgs, k string, v json.RawMessage) string {
	put := func(v json.RawMessage) bool {
		b := append(append([]byte(`{"`+k+`":`), v...), '}')
		return json.Unmarshal(b, a) == nil
	}
	if put(v) {
		return ""
	}
	switch argKinds[k] {
	case "text":
		var list []string
		words := json.Unmarshal(v, &list) == nil // (a list of anything else leaves blank words in it)
		var other any
		_ = json.Unmarshal(v, &other)
		switch x := other.(type) {
		case float64, bool:
			put(jsonString(strings.TrimSpace(string(v))))
			return ""
		case []any:
			switch {
			case words && len(list) == 1:
				put(jsonString(list[0]))
				return ""
			case words && len(list) > 1 && (k == "content" || k == "code"): // a file's lines as a list
				put(jsonString(strings.Join(list, "\n")))
				return ""
			case k == "content": // a JSON file's own list
				put(jsonString(indentJSON(v)))
				return ""
			}
			return fmt.Sprintf("takes one, not a list of %d", len(x))
		case map[string]any:
			if k == "content" { // a JSON file, as it is
				put(jsonString(indentJSON(v)))
				return ""
			}
		}
		return "has to be words in quotes"
	case "number":
		return "has to be a number, like 40, not " + shortLine(string(v), 60)
	case "yes":
		return "has to be true or false"
	case "words":
		return `has to be a list of words, like ["one", "two"]`
	}
	return "couldn't be read"
}

func jsonString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func indentJSON(v json.RawMessage) string {
	var x any
	if json.Unmarshal(v, &x) != nil {
		return string(v)
	}
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return string(v)
	}
	return string(b) + "\n"
}

func argKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// brokenJSON says where arguments that aren't whole JSON go wrong.
func brokenJSON(s string, err error) string {
	var se *json.SyntaxError
	if errors.As(err, &se) {
		if at := int(se.Offset); at < len(s) && !strings.Contains(se.Error(), "unexpected end") {
			from := max(0, at-20)
			return fmt.Sprintf("the JSON goes wrong at character %d, near `%s`.", at, strings.ToValidUTF8(s[from:min(len(s), at+10)], ""))
		}
		return "the JSON stops before its end."
	}
	return "they aren't one JSON object."
}

// argsExample is how a call to a tool is given.
func argsExample(tool string) string {
	switch k := mainArg[tool]; {
	case tool == "organize_files":
		return `one JSON object: {"changes": [{"do": "move", "path": "...", "to": "..."}]}`
	case k != "":
		return `one JSON object: {"` + k + `": "..."}`
	}
	return "one JSON object"
}

// ---------- the arguments' kinds ----------

// flexText is words, or a number as words.
type flexText string

func (t *flexText) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*t = flexText(s)
		return nil
	}
	var n json.Number
	if json.Unmarshal(b, &n) == nil {
		*t = flexText(n.String())
		return nil
	}
	return errors.New("not words")
}

// flexNames is a list of files, or one (whose name may have spaces, unlike flexStrings' words).
type flexNames []string

func (v *flexNames) UnmarshalJSON(b []byte) error {
	var list []string
	if json.Unmarshal(b, &list) == nil {
		*v = list
		return nil
	}
	var one string
	if json.Unmarshal(b, &one) != nil {
		return errors.New("not a list of names")
	}
	if json.Unmarshal([]byte(one), &list) != nil { // the list written as a string
		list = []string{one}
	}
	*v = list
	return nil
}

// ---------- what this computer wouldn't do ----------

// osWords is why this computer wouldn't read or write a file, in words. Go's own errors name calls and paths.
func osWords(err error) string {
	switch {
	case err == nil:
		return "it can't be used"
	case errors.Is(err, fs.ErrNotExist):
		return "it isn't there any more"
	case errors.Is(err, syscall.EPERM):
		return "this computer doesn't allow it (it may be locked)"
	case errors.Is(err, fs.ErrPermission):
		return "its permissions don't let Chimera at it"
	case errors.Is(err, fs.ErrExist):
		return "something by that name is there already"
	case errors.Is(err, syscall.ENOSPC):
		return "the disk is full"
	case errors.Is(err, syscall.EROFS):
		return "the disk can only be read"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return "its name is too long"
	case errors.Is(err, syscall.ENOTDIR):
		return "a part of its path is a file, not a folder"
	case errors.Is(err, syscall.EISDIR):
		return "it's a folder"
	case errors.Is(err, syscall.ELOOP):
		return "its links lead round in a circle"
	case errors.Is(err, syscall.EBUSY), errors.Is(err, syscall.ETXTBSY):
		return "something is using it"
	case errors.Is(err, syscall.EIO):
		return "the disk couldn't read or write it"
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT):
		return "it took too long to answer"
	}
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return pe.Err.Error()
	case errors.As(err, &le):
		return le.Err.Error()
	}
	return strings.TrimSuffix(err.Error(), ".")
}
