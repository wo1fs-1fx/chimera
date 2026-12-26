package main

import (
	"fmt"
	"strings"
	"testing"
)

// A script error that comes of an element the page doesn't have says which one it is.
func TestAnElementThePageLacksIsNamed(t *testing.T) {
	null := func(prop, set string, line, col int) string {
		if set != "" {
			return fmt.Sprintf("script error: Uncaught TypeError: Cannot set properties of null (setting '%s') (the page, line %d, column %d)", prop, line, col)
		}
		return fmt.Sprintf("script error: Uncaught TypeError: Cannot read properties of null (reading '%s') (the page, line %d, column %d)", prop, line, col)
	}
	page := func(body string) string { return "<!doctype html>\n<body>\n" + body + "\n</body></html>" }
	for _, c := range []struct{ name, body, problem, want string }{
		{"a game without its canvas", "<script>\nconst canvas = document.getElementById(\"game\");\nconst ctx = canvas.getContext(\"2d\");\n</script>",
			null("getContext", "", 5, 20), ". Line 5 is `const ctx = canvas.getContext(\"2d\");`. Nothing on the page has the id `game`, which `canvas` is to be (line 4)"},
		{"looked up on the spot", "<script>\ndocument.querySelector('#start').onclick = go;\n</script>", null("onclick", "set", 4, 41), ". Nothing on the page has the id `start`"},
		{"by a short name of its own", "<script>\nconst $ = (id) => document.getElementById(id);\nlet a = 1, score = $('score'), b = 2;\nscore.textContent = 0;\n</script>",
			null("textContent", "set", 6, 19), ". Nothing on the page has the id `score`, which `score` is to be (line 5)"},
		{"the second on its line", "<b id=one></b><script>\nconst q = s => document.querySelector(s);\nq('#one').hidden = q('#two').hidden;\n</script>", null("hidden", "", 5, 30), ". Nothing on the page has the id `two`"},
		{"it comes after the script", "<script>\ndocument.getElementById('game').focus();\n</script>\n<canvas id=\"game\"></canvas>", null("focus", "", 4, 33),
			". What has the id `game` comes only after this script, on line 6, so it isn't there yet when the script runs"},
		{"it's there", "<canvas id='game'></canvas><script>\ndocument.getElementById('game').focus();\n</script>", null("focus", "", 4, 33), ""},
		{"the script puts it there", "<script>\nbox.innerHTML = '<i id=\"tip\"></i>';\ndocument.getElementById('tip').focus();\n</script>", null("focus", "", 5, 32), ""},
		{"the script puts it there too late", "<script>\ndocument.getElementById('tip').focus();\nbox.innerHTML = '<i id=\"tip\"></i>';\n</script>", null("focus", "", 4, 32), ""},
		{"a game without its canvas, by its tag", "<script>\nconst ctx = document.querySelector('canvas').getContext('2d');\n</script>", null("getContext", "", 4, 46), ". Nothing on the page is a `<canvas>`"},
		{"a tag whose name another begins with", "<script>\ndocument.querySelector('b').hidden = true;\n</script>", null("hidden", "set", 4, 36), ". Nothing on the page is a `<b>`"},
		{"a tag that's there", "<canvas></canvas><script>\nconst ctx = document.querySelector('canvas').getContext('2d');\n</script>", null("getContext", "", 4, 46), ""},
		{"a tag the script makes", "<script>\nconst c = document.createElement('canvas');\ndocument.querySelector('canvas').getContext('2d');\n</script>", null("getContext", "", 5, 34), ""},
		{"a short name for ids, given a tag's", "<script>\nfunction get(id) { return document.getElementById(id); }\nget('main').hidden = true;\n</script><main></main>", null("hidden", "set", 5, 20), ". Nothing on the page has the id `main`"},
		{"another id that only begins like it", "<canvas id=\"game-over\"></canvas><script>\ndocument.getElementById('game').focus();\n</script>", null("focus", "", 4, 33), ". Nothing on the page has the id `game`"},
		{"no element at all", "<script>\nlet hero = null;\nhero.pos.x = 1;\n</script>", null("pos", "", 5, 6), ""},
		{"a name that got something else since", "<script>\nlet a = document.getElementById('x');\na = best();\na.pos = 1;\n</script>", null("pos", "set", 6, 7), ""},
		{"a selector that says more than an id", "<script>\ndocument.querySelector('#cats input').onchange = f;\n</script>", null("onchange", "set", 4, 47), ""},
		{"an id with a mark that means none", "<script>\ndocument.getElementById('#game').focus();\n</script>", null("focus", "", 4, 34), ". Nothing on the page has the id `#game`"},
		{"a short name that looks for something else", "<script>\nconst $ = (k) => shelf.get(k);\n$('game').focus();\n</script>", null("focus", "", 5, 11), ""},
	} {
		got := quoteLines([]string{c.problem}, page(c.body))[0]
		if c.want != "" && !strings.HasSuffix(got, c.want) || c.want == "" && (strings.Contains(got, "Nothing on the page") || strings.Contains(got, "comes only after") || !strings.Contains(got, ". Line ")) {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}
