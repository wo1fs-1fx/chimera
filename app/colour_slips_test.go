package main

import (
	"slices"
	"strings"
	"testing"
)

func TestColoursWithAWordInThem(t *testing.T) {
	block := func(s string) string { return "Here it is, in `#2b3category`:\n\n```html\n" + s + "\n```\n" }
	for name, c := range map[string]struct {
		in, out string
		said    []string
	}{
		"in three.js":    {`m({ color: "#2b3category" }), new THREE.Color('#4a3venue')`, `m({ color: "#2b3c4d" }), new THREE.Color('#4a3a2a')`, []string{"“#2b3category” is #2b3c4d now", "“#4a3venue” is #4a3a2a now"}},
		"cut by itself":  {`sky({ stars: 0.35, cloudColour: "#3c4considerable".slice(0, 7) })`, `sky({ stars: 0.35, cloudColour: "#3c4c5c".slice(0, 7) })`, []string{"“#3c4considerable” is #3c4c5c now"}},
		"twice the same": {"ctx.fillStyle = `#3c4con`;\ng.addColorStop(0.5, \"#3c4con\")", "ctx.fillStyle = `#3c4c5c`;\ng.addColorStop(0.5, \"#3c4c5c\")", []string{"“#3c4con” is #3c4c5c now"}},
		"a style's":      {`<p style="color:#4a3career">` + "\n" + `.a { background: #553Venue; border: 1px solid #2b3c4deep !important; --ink: #8a1venue }`, `<p style="color:#4a3c2e">` + "\n" + `.a { background: #553a1f; border: 1px solid #2b3c4d !important; --ink: #8a1a00 }`, []string{"“#4a3career” is #4a3c2e now", "“#553Venue” is #553a1f now", "“#2b3c4deep” is #2b3c4d now", "“#8a1venue” is #8a1a00 now"}},
		"in a list":      {`["#0a0group", "#223344", "#f8ffhue"], x ? "#223344" : "#0a0group", "#2b3c11purple"`, `["#0a0a0a", "#223344", "#f8ffff"], x ? "#223344" : "#0a0a0a", "#2b3c11purple"`, []string{"“#0a0group” is #0a0a0a now", "“#f8ffhue” is #f8ffff now"}},
		"nearly whole":   {`color = "#2b3c11purple"`, `color = "#2b3c11"`, []string{"“#2b3c11purple” is #2b3c11 now"}},
		"a number":       {`new THREE.HemisphereLight(0x2c3murky, 0x000000, 0); { color: 0x123murky }, y = 0x4a3venue-1`, `new THREE.HemisphereLight(0x2c3a48, 0x000000, 0); { color: 0x123a62 }, y = 0x4a3a2a-1`, []string{"“0x2c3murky” is 0x2c3a48 now", "“0x123murky” is 0x123a62 now", "“0x4a3venue” is 0x4a3a2a now"}},
		"other numbers":  {`const big = 0x1ffn, sum = 0x1fff_ffff, at = "0x123xyz", c = 0xff8800, h = 0x2c3.toString(16), name0x2c3murky = 1;`, "", nil},
		"proper ones":    {`["#2b3c4d", "#fff", "#14e87840", "#facade", "#1a2"]; .x { color: #abc; }`, "", nil},
		"hashtags":       {`{ tag: "#3dart", color: "#e94560" }, { color: "#e94560", tag: "#b2bmarketing" }, { color: INK, tag: "#b2bsales" }, ["#100daysofcode", "#e2etesting"]` + "\n<p>Follow us: #b2bmarketing!</p>", "", nil},
		"places":         {`<a href="#100days">, $("#a11y"), document.querySelector("#1a2x .b"), fill: url(#bad3glow), <rect fill="url(#bad3glow)">, #100days { top: 0 }`, "", nil},
	} {
		if c.said == nil {
			c.out = c.in
		}
		got, said := mendColours(block(c.in))
		if got != block(c.out) || !slices.Equal(said, c.said) {
			t.Errorf("%s: %q\n%s", name, said, got)
		}
	}
	// Its model has seen it, and says what it meant.
	if got, _ := mendColours("```js\nlet a = 0x2c3murky;\n```\nTwo numbers slipped: `0x2c3murky` should be `0x2c3e50`, `0x4a3venue` `0x4a3524`."); !strings.HasPrefix(got, "```js\nlet a = 0x2c3e50;") {
		t.Errorf("a number it has seen itself: %s", got)
	}
	own := "```js\nconst c = \"#2b3category\", d = \"#4a3career\";\n```\nIf anything looks odd, change `\"#2b3category\"` to `\"#2b3550\"`. I left a typo in one (`\"#4a3career\"`) — change it to `\"#4a3524\"`."
	if got, said := mendColours(own); !strings.HasPrefix(got, "```js\nconst c = \"#2b3550\", d = \"#4a3524\";\n```\n") || len(said) != 2 || !strings.HasSuffix(got, own[strings.Index(own, "If"):]) {
		t.Errorf("one it has seen itself: %q\n%s", said, got)
	}
	for _, s := range []string{"It's \"#2b3category\".", "```css\na { color: #2b3c4d; }\n```\nThen \"#2b3category\" isn't one.", "~~~\n```\n~~~\n\"#2b3category\""} {
		if got, said := mendColours(s); got != s || said != nil {
			t.Errorf("outside code: %q becomes %q", s, got)
		}
	}
	if got, _ := mendColours("````html\n```\ncolor = \"#2b3category\"\n````"); !strings.Contains(got, `"#2b3c4d"`) {
		t.Errorf("in a longer fence: %q", got)
	}
}

// In a chat: the reply's page has the colour that was meant, and the reply says so. A change that brings one in is kept
// as the page it made, since what later turns send must be what's there.
func TestAReplysColoursArePutRight(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	page := "<!doctype html>\n<html>\n<head><title>Night</title></head>\n<body style=\"background:#2b3category\">\n<h1>Night</h1>\n" + strings.Repeat("<p>The harbour is quiet, and the lamp goes round.</p>\n", 20) + "</body>\n</html>"
	o.next(toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": "", "thinking": "A harbour, then."}, "done": false},
		{"message": map[string]any{"role": "assistant", "content": "Here it is.\n\n```html\n" + page + "\n```"}, "done": false}, endLineOf("stop", 100, 40)}})
	sess, m := send(chatReq{Message: "Make a page about our harbour", Model: "eyes:12b", Here: true})
	want := strings.Replace(page, "#2b3category", "#2b3c4d", 1)
	if m.Content != "Here it is.\n\n```html\n"+want+"\n```" || m.Thinking != "A harbour, then." || m.Note != "A colour had a word in it, so Chimera put it right: “#2b3category” is #2b3c4d now." {
		t.Fatalf("%q\n%s", m.Note, m.Content)
	}
	// A clock that's asked twice goes the same way, and both are said (page_clock.go).
	still := strings.Replace(page, "</body>", "<script type=\"module\">\nconst clock = new THREE.Clock();\nfunction loop() {\n  const t = clock.getElapsedTime(), dt = clock.getDelta();\n}\n</script>\n</body>", 1)
	o.next(toolsSay("```html\n" + still + "\n```"))
	_, m = send(chatReq{Message: "Make a page about our harbour that moves", Model: "eyes:12b", Here: true})
	if m.Content != "```html\n"+strings.NewReplacer("#2b3category", "#2b3c4d", "clock.getElapsedTime()", "clock.elapsedTime").Replace(still)+"\n```" ||
		m.Note != "A colour had a word in it, so Chimera put it right: “#2b3category” is #2b3c4d now. The page asked its clock twice for each frame, and what moves by steps stood still. Chimera put that right: `clock.getElapsedTime()` is `clock.elapsedTime` now." {
		t.Errorf("a clock: %q\n%s", m.Note, m.Content)
	}
	alone := strings.Replace(still, "#2b3category", "#2b3c4d", 1)
	o.next(toolsSay("```html\n" + alone + "\n```"))
	_, m = send(chatReq{Message: "And one with a night sky", Model: "eyes:12b", Here: true})
	if m.Content != "```html\n"+strings.Replace(alone, "clock.getElapsedTime()", "clock.elapsedTime", 1)+"\n```" || !strings.HasPrefix(m.Note, "The page asked its clock twice") {
		t.Errorf("a clock alone: %q\n%s", m.Note, m.Content)
	}
	o.next(toolsSay("The title is lighter.\n\n<<<<<<< FIND\n<h1>Night</h1>\n=======\n<h1 style=\"color:#f4e3venue; border-color:#4a3cat\">Night</h1>\n>>>>>>> END"))
	_, m = send(chatReq{SessionID: sess.ID, Message: "Make the title lighter", Model: "eyes:12b", Here: true, Edits: true})
	want = strings.Replace(want, "<h1>", `<h1 style="color:#f4e3d2; border-color:#4a3c2e">`, 1)
	if got, _ := pageInReply(m.Content); got != want || m.Edits != "" || !strings.Contains(m.Note, "Some colours had words in them, so Chimera put them right: “#f4e3venue” is #f4e3d2 now and “#4a3cat” is #4a3c2e now.") {
		t.Errorf("a change: %q\n%q\n%s", m.Note, m.Edits, got)
	}
}
