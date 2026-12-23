package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// sayRuns is runs in few marks: *b* bold, /i/ italic, ~s~ struck, `c` code, {words|link}, <words|picture>, ¶.
func sayRuns(runs []mdRun) string {
	var b strings.Builder
	for _, r := range runs {
		s := r.text
		switch {
		case r.brk:
			s = "¶"
		case r.pic != "":
			s = "<" + r.text + "|" + r.pic + ">"
		}
		if r.code {
			s = "`" + s + "`"
		}
		if r.struck {
			s = "~" + s + "~"
		}
		if r.italic {
			s = "/" + s + "/"
		}
		if r.bold {
			s = "*" + s + "*"
		}
		if r.link != "" {
			s = "{" + s + "|" + r.link + "}"
		}
		b.WriteString(s)
	}
	return b.String()
}

func sayBlocks(blocks []mdPiece) string {
	var out []string
	for _, b := range blocks {
		s := strings.Repeat("> ", b.quote)
		if b.more {
			s += fmt.Sprintf("(%d) ", b.level)
		}
		switch b.kind {
		case mdPara:
			s += sayRuns(b.runs)
		case mdHeading:
			s += fmt.Sprintf("h%d %s", b.level, sayRuns(b.runs))
		case mdItem:
			mark := "-"
			if b.order > 0 {
				mark = fmt.Sprintf("%d.", b.order)
			}
			if b.fresh {
				mark = "+" + mark
			}
			if b.task != 0 {
				mark += "[" + string(b.task) + "]"
			}
			s += strings.Repeat("  ", b.level) + mark + " " + sayRuns(b.runs)
		case mdCode:
			s += "code " + strings.Join(b.code, "⏎")
		case mdRule:
			s += "rule"
		case mdPageBreak:
			s += "page"
		case mdTable:
			var rows []string
			for _, r := range b.rows {
				var cells []string
				for _, c := range r {
					cells = append(cells, sayRuns(c))
				}
				rows = append(rows, strings.Join(cells, " ; "))
			}
			s += fmt.Sprintf("table %q %s", b.align, strings.Join(rows, " / "))
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestMarkdownIsReadAsItsMeant(t *testing.T) {
	for _, c := range []struct{ md, want string }{
		{"# One\n\nTwo\n===\n\nThree\n---\n\n## Four ##\n#no", "h1 One\nh1 Two\nh2 Three\nh2 Four\n#no"},
		{"A **bold** and *italic* and ***both*** and ~~gone~~ `a *b*` word.", "A *bold* and /italic/ and */both/* and ~gone~ `a *b*` word."},
		{"**bold *in* bold** and __one__ _two_ snake_case_name 5 * 3 * 2 = 30", "*bold **/in/** bold* and *one* /two/ snake_case_name 5 * 3 * 2 = 30"},
		{"**Note:** text, **“quoted”** and **a**b", "*Note:* text, *“quoted”* and *a*b"},
		{"a \\*star\\* &amp; &copy; \\&amp; <b>bold</b> <i>it</i><br>next <span style=\"x\">s</span>", "a *star* & © &amp; *bold* /it/¶next s"},
		{"[a link](https://example.com/a_(b) \"title\") and <https://example.com> and https://example.com/x. And [ref][1], [2] [x]\n\n[1]: https://example.com/r", "{a link|https://example.com/a_(b)} and {https://example.com|https://example.com} and {https://example.com/x|https://example.com/x}. And {ref|https://example.com/r}, [2] [x]"},
		{"![A lift](pics/lift 1.png) ![](<a b.jpg> \"x\") <img src=\"c.png\" alt=\"C\">", "<A lift|pics/lift 1.png> <|a b.jpg> <C|c.png>"},
		{"- one\n- two\n  - in\n    - deep\n  - in2\n- three\n\n1. a\n2. b\n   1. c\n3) d", "+- one\n- two\n  +- in\n    +- deep\n  - in2\n- three\n+1. a\n2. b\n  +1. c\n3. d"},
		{"* one\n    * four spaces\n* two", "+- one\n  +- four spaces\n- two"},
		{"1. a\n    - b\n    - c\n2. d", "+1. a\n  +- b\n  - c\n2. d"},
		{"- [ ] open\n- [x] done\n- [link](u)", "+-[ ] open\n-[x] done\n- {link|u}"},
		{"- one\n  goes on\n\n  a second paragraph\n\n  ```py\n  x = 1\n    y\n  ```\n- two\n\nafter", "+- one¶goes on\n(0) a second paragraph\n(0) code x = 1⏎  y\n- two\nafter"},
		{"Items:\n- a\n- b\nafter it", "Items:\n+- a\n- b¶after it"},
		{"5. five\n6. six\n\ntext\n\n1. one", "+5. five\n6. six\ntext\n+1. one"},
		{"> quoted\n> more\nlazy\n>\n> - a\n>> deep\n\nout", "> quoted¶more¶lazy\n> +- a\n> > deep\nout"},
		{"| Month | Sold | c |\n|:--|--:|:-:|\n| Jan | 3 |\n| a\\|b | `x|y` | **z** | extra |\nafter", "table \"lrc\" Month ; Sold ; c / Jan ; 3 ;  / a|b ; `x|y` ; *z*\nafter"},
		{"|a|b|c|\n|-|-|-|\n| O`Brien | 5 | D`Angelo |\n| 5` | 3 | 6` |\n| a\\` | 1 | \\`b |\n| `a|b`, `c|d` | (`|`) | x |", "table \"\\x00\\x00\\x00\" a ; b ; c / O`Brien ; 5 ; D`Angelo / 5` ; 3 ; 6` / a` ; 1 ; `b / `a|b`, `c|d` ; (`|`) ; x"},
		{"a | b\n--- | ---\n1 | 2", "table \"\\x00\\x00\" a ; b / 1 ; 2"},
		{"not a | table\n---", "h2 not a | table"},
		{"```\n# no\n- no\n```\n~~~sh\nls | wc\n~~~", "code # no⏎- no\ncode ls | wc"},
		{"text\n\n    code\n\n      more\n\nafter", "text\ncode code⏎⏎  more\nafter"},
		{"***\n- - -\n___\n<!-- pagebreak -->\n\\newpage", "rule\nrule\nrule\npage\npage"},
		{"Alex Smith\n12 Main Street\nOmaha, NE 68102\n\nDear Sam,", "Alex Smith¶12 Main Street¶Omaha, NE 68102\nDear Sam,"},
		{"This paragraph was wrapped by hand at about seventy letters, so its\nlines go on into each other as one, and nobody meant them to end\nwhere they do.", "This paragraph was wrapped by hand at about seventy letters, so its lines go on into each other as one, and nobody meant them to end where they do."},
		{"one  \ntwo\\\nthree", "one¶two¶three"},
		{"**bold over\ntwo lines** end", "*bold over two lines* end"},
		{"---\ntitle: x\ntags:\n  - a\n---\n# Hi", "h1 Hi"},
		{"---\n\nnot settings\n\n---", "rule\nnot settings\nrule"},
		{"* * *\n**\n[broken](\n![x\n`open\n<b", "rule\n** [broken]( ![x `open <b"},
		{"", ""},
		{"Привет **мир**，日本語**太字**です", "Привет *мир*，日本語*太字*です"},
	} {
		if got := sayBlocks(parseMarkdown(c.md)); got != c.want {
			t.Errorf("%q\n  is read as\n%s\n  not\n%s", c.md, got, c.want)
		}
	}
}

// What would take a slow reader minutes is read at once.
func TestMarkdownMadeToBeSlowIsRead(t *testing.T) {
	for _, s := range []string{strings.Repeat("*a", 60_000), strings.Repeat("[", 50_000), strings.Repeat("> ", 20_000) + "x", strings.Repeat("`", 40_000) + "a", strings.Repeat("- ", 20_000), strings.Repeat("**a _b ", 20_000), strings.Repeat("|", 30_000) + "\n" + strings.Repeat("|-", 15_000),
		"[x]: y\n\n" + strings.Repeat("[a ", 60_000) + strings.Repeat("]", 60_000), "[x]: y\n\n" + strings.Repeat("[a ", 60_000) + strings.Repeat("][]", 60_000), strings.Repeat("[a ", 60_000) + strings.Repeat("]", 60_000)} {
		t0 := time.Now()
		parseMarkdown(s)
		if d := time.Since(t0); d > 2*time.Second {
			t.Errorf("%d characters starting %q took %v", len(s), s[:6], d)
		}
	}
}
