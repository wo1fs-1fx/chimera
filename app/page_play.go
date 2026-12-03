package main

// Playing the page a model wrote from a skill (the user's yes, Nov 28). Chimera tests its
// own templates before a model is given one (skills_check.go), but not what the model
// writes from them: on Nov 28 a game qwen3.5:9b wrote on FX4 from the snake template
// loaded fine and crashed as soon as the train moved (dx is not defined). So when a reply
// whose message went with a skill (skills_pick.go) holds a whole page, Chimera opens it in
// a hidden Chrome the way the chat shows pages (pageRig: sandboxed, the chat's folder
// behind it), plays it for about four seconds (Space, Enter, a tap, the arrow keys, WASD)
// and says under the reply whether it ran or what broke, before the reply is done. A later
// reply in that chat that writes the page again is played too (chatSkills): without it,
// the reply to Ask it to fix that, or to "make it faster", was never checked (Nov 28).
// Other replies' pages aren't played.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// PageCheck is how the play of a reply's page went.
type PageCheck struct {
	OK       bool     `json:"ok"`
	Problems []string `json:"problems,omitempty"`
	Played   string   `json:"played,omitempty"` // what was done to it
	Why      string   `json:"why,omitempty"`    // why it couldn't be played
	Secs     float64  `json:"secs"`
	Chars    int      `json:"chars"`
	Skills   []string `json:"skills,omitempty"` // the skills its message went with
	// Held: played kept to its own folder and code libraries, since the chat had read the web
	// (web_guard.go); Kept are the sites it tried to reach besides.
	Held bool     `json:"held,omitempty"`
	Kept []string `json:"kept,omitempty"`
}

const pagePlayTime = 60 * time.Second

// pagePlayScript is what the play does once the page has loaded (with skillTestKit's T):
// what starts most games and moves most players, harmless to a page that isn't one.
const pagePlayScript = `const press = async (code, ms) => { T.down(code); await T.wait(ms); T.up(code); await T.frames(2); };
await press("Space", 80);
await press("Enter", 80);
let at;
try { at = T.at(0.5, 0.5); } catch (e) { at = [innerWidth / 2, innerHeight / 2]; }
await T.tap(at[0], at[1], 80);
await T.wait(500);
for (const k of ["ArrowRight", "ArrowUp", "ArrowLeft", "ArrowDown", "KeyD", "KeyW", "KeyA", "KeyS", "Space"]) await press(k, 220);
await T.wait(1200);
return "pressed Space and Enter, tapped it, then held the arrow keys, WASD and Space in turn, for about 4 seconds";`

// pageFixAsk begins what Ask it to fix that puts in the message box (fixpage in
// web/app.js; a test keeps the two the same). No skill is picked for such a message
// (asksForFix, skills_pick.go).
const pageFixAsk = "The page you wrote breaks when it runs."

// pageLineRe finds where a problem says it happened in the page itself.
var pageLineRe = regexp.MustCompile(`\(the page, line (\d+)(?:, column (\d+))?\)`)

// quoteLines puts the page's own line after each script error that names one, and for a
// reassigned constant the line that declared it. A model can't count its way to "line
// 414": given only the number, qwen3.8 sent the same page back saying it had fixed
// something else, and given both lines it fixed it (Nov 29). A console error's line is
// only where it was logged (a catch's console.error), so it's left as it is.
func quoteLines(problems []string, page string) []string {
	lines := strings.Split(strings.ReplaceAll(page, "\r\n", "\n"), "\n")
	out := make([]string, len(problems))
	for i, p := range problems {
		out[i] = p
		m := pageLineRe.FindStringSubmatch(p)
		if m == nil || !strings.HasPrefix(p, "script error: ") {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2]) // a console error's place has no column
		if n < 1 || n > len(lines) || strings.TrimSpace(lines[n-1]) == "" {
			continue
		}
		out[i] = fmt.Sprintf("%s. Line %d is %s", p, n, inlineCode(clipLine(lines[n-1], col)))
		if strings.Contains(p, "Assignment to constant variable") {
			if name, at := constBehind(lines, n-1, col); at >= 0 && at != n-1 {
				out[i] += fmt.Sprintf(". %s is a const, declared on line %d: %s", inlineCode(name), at+1, inlineCode(clipLine(lines[at], 0)))
			}
		}
	}
	return out
}

// byteAt is where Chrome's column (counted from 1, in UTF-16 units) falls in a line.
func byteAt(line string, col int) int {
	units := 0
	for i, r := range line {
		if units >= col-1 {
			return i
		}
		units += utf16.RuneLen(r)
	}
	return len(line)
}

// clipLine is a line short enough to quote: trimmed, and when long the part round col.
func clipLine(line string, col int) string {
	const most = 160
	r := []rune(line)
	if len(r) > most {
		at := len([]rune(line[:byteAt(line, col)]))
		from := max(0, min(at-most/2, len(r)-most))
		s := strings.TrimSpace(string(r[from : from+most]))
		if from > 0 {
			s = "…" + s
		}
		if from+most < len(r) {
			s += "…"
		}
		return s
	}
	return strings.TrimSpace(line)
}

// inlineCode is text as Markdown code, whatever backticks it holds.
func inlineCode(s string) string {
	ticks := "`"
	for strings.Contains(s, ticks) {
		ticks += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return ticks + s + ticks
}

var (
	nameAtRe     = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*`)
	nameBeforeRe = regexp.MustCompile(`([\p{L}_$][\p{L}\p{N}_$]*)[ \t]*$`)
	// strings and line comments, whose braces don't count
	notCodeRe = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|//.*$")
)

// constBehind is the constant that line at assigns at col, and the line declaring it
// among those in reach (blocks closed in between are passed over); -1 when it can't
// tell. Chrome's column is at the name for ++x and [a] = …, else at the operator.
func constBehind(lines []string, at, col int) (string, int) {
	b := byteAt(lines[at], col)
	name := nameAtRe.FindString(lines[at][b:])
	if name == "" {
		m := nameBeforeRe.FindStringSubmatch(lines[at][:b])
		if m == nil {
			return "", -1
		}
		name = m[1]
	}
	q := regexp.QuoteMeta(name)
	edge := `(?:[^\p{L}\p{N}_$]|$)`
	decl := regexp.MustCompile(`(?:^|[^\p{L}\p{N}_$.])const\s+(?:` + q + edge +
		`|[\[{][^=;]*?(?:^|[^\p{L}\p{N}_$.])` + q + `(?:[^\p{L}\p{N}_$:]|$)|[^;]*?,\s*` + q + `\s*=)`)
	depth := 0
	closing := func(s string) { // right to left: a } shuts a block off, its { opens it again
		for i := len(s) - 1; i >= 0; i-- {
			switch {
			case s[i] == '}':
				depth++
			case s[i] == '{' && depth > 0:
				depth--
			}
		}
	}
	for i := at; i >= 0; i-- {
		text := notCodeRe.ReplaceAllStringFunc(lines[i], func(s string) string { return strings.Repeat(" ", len(s)) })
		if i == at {
			text = text[:min(b, len(text))]
		}
		end := len(text)
		found := decl.FindAllStringIndex(text, -1)
		for k := len(found) - 1; k >= 0; k-- {
			from := found[k][0] + strings.Index(text[found[k][0]:], "const")
			closing(text[from:end])
			if depth == 0 {
				return name, i
			}
			end = from
		}
		closing(text[:end])
	}
	return "", -1
}

// chatSkills is the skills a chat's messages went with, of those it still sends (a
// compacted chat's summed-up part has lost its lines): a reply in it that holds a whole
// page is played as the first one was.
func chatSkills(sess *Session) []string {
	var names []string
	for _, m := range compactedMessages(sess) {
		if m.Role != "user" {
			continue
		}
		for _, n := range m.Skills {
			if !contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// pageInReply is the biggest whole page in a reply: a closed html code block with
// <html, <!doctype html or <body in it. A block cut off before its fence closes isn't one.
// A reply with no code fence at all may hold a page written out bare (qwen3.5:9b did, 2
// of 35 times, Nov 28): the chat shows that as a page (md() in app.js), so it's played as
// one, from <!doctype html to the first </html> as the chat takes it.
func pageInReply(content string) (string, bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !pageFenceRe.MatchString(content) {
		if m := barePageRe.FindString(content); m != "" {
			return m, true
		}
		return "", false
	}
	lines := strings.Split(content, "\n")
	best := ""
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "```") {
			continue
		}
		fence := l[:len(l)-len(strings.TrimLeft(l, "`"))]
		lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(l, "`")))
		j := i + 1
		for ; j < len(lines); j++ {
			if t := strings.TrimSpace(lines[j]); strings.HasPrefix(t, fence) && strings.Trim(t, "`") == "" {
				break
			}
		}
		if j >= len(lines) {
			break // never closed: the reply was cut off in it
		}
		body := strings.Join(lines[i+1:j], "\n")
		if (lang == "html" || lang == "htm" || strings.HasPrefix(lang, "html ")) && wholePage(body) && len(body) > len(best) {
			best = body
		}
		i = j
	}
	return best, best != ""
}

var (
	pageFenceRe = regexp.MustCompile("(?m)^\\s{0,3}(```|~~~)")
	barePageRe  = regexp.MustCompile(`(?is)<!doctype html.*?</html>`)
)

// fenceInPage says whether a reply's page was cut short by a line of backticks inside it:
// its ```html block has no </html>, and the reply has one after the block. The chat shows
// the page only to that line too (md() in app.js). qwen3.5:9b did it in 2 of 8 docs sites
// (Nov 28), fencing code inside them with three backticks; its play then said only that
// the docs never ran.
func fenceInPage(content, page string) bool {
	low := strings.ToLower(page)
	if strings.Contains(low, "</html>") || !(strings.Contains(low, "<html") || strings.Contains(low, "<!doctype html")) {
		return false
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	i := strings.Index(content, page)
	return i >= 0 && strings.Contains(strings.ToLower(content[i+len(page):]), "</html>")
}

// fenceInPageProblem is how the play words it, first among what broke.
func fenceInPageProblem(page string) string {
	return fmt.Sprintf("the page stops after its line %d: a line of three backticks inside it ended its ```html block there, so the chat shows it cut short too. Inside the page, fence code with ~~~ instead",
		strings.Count(page, "\n")+1)
}

func wholePage(s string) bool {
	low := strings.ToLower(s)
	return strings.Contains(low, "<html") || strings.Contains(low, "<!doctype html") || strings.Contains(low, "<body")
}

// runPlayPageCLI is chimera --play-page <file.html>: the play a reply's page gets, from a
// terminal, with the page's own folder behind it.
func runPlayPageCLI(file string) int {
	b, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	html, cut := string(b), false
	if pageFenceRe.MatchString(html) { // a reply saved as Markdown: its page
		if p, ok := pageInReply(html); ok {
			html, cut = p, fenceInPage(html, p)
		}
	}
	dir, err := filepath.Abs(filepath.Dir(file)) // the page's own folder, as a chat's is
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	pc := playPage(context.Background(), html, dir, false)
	if cut && pc.Why == "" {
		pc.OK, pc.Problems = false, append([]string{fenceInPageProblem(html)}, pc.Problems...)
	}
	switch {
	case pc.Why != "":
		fmt.Printf("couldn't play it: %s\n", pc.Why)
		return 2
	case pc.OK:
		fmt.Printf("ran with no errors in %.1f s (%s)\n", pc.Secs, pc.Played)
		return 0
	}
	fmt.Printf("broke in %.1f s (%s):\n", pc.Secs, pc.Played)
	for _, p := range pc.Problems {
		fmt.Println("  - " + p)
	}
	return 1
}

// playPage plays a page, with folder (the chat's, or "") behind it.
func playPage(ctx context.Context, html, folder string, held bool) (pc PageCheck) {
	t0 := time.Now()
	pc.Chars, pc.Held = len(html), held
	defer func() { pc.Secs = time.Since(t0).Seconds() }()
	cctx, cancel := context.WithTimeout(ctx, pagePlayTime)
	defer cancel()
	rig, why := startPageRig(cctx, held)
	if rig == nil {
		pc.Why = why
		return pc
	}
	defer rig.stop()
	run := rig.run(cctx, html, folder, folder, pagePlayScript, "the play")
	if ctx.Err() != nil {
		return PageCheck{Why: "stopped", Chars: len(html)}
	}
	pc.Played, pc.Kept = run.Said, run.Kept
	if run.Offline {
		pc.Why = "something it loads from the internet couldn't be reached, so it couldn't be played now"
		return pc
	}
	for _, p := range quoteLines(run.Problems, html) {
		pc.Problems = append(pc.Problems, strings.Replace(p, "its test failed: ", "the play stopped: ", 1))
	}
	pc.OK = len(pc.Problems) == 0
	return pc
}
