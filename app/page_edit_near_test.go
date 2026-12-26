package main

import (
	"strings"
	"testing"
)

// Markers that can mean only one thing are read as it, and kept as they're asked for; the rest of a reply stays as it is.
func TestMarkersThatCanMeanOnlyOneThing(t *testing.T) {
	asked := "Mended.\n\n<<<<<<< FIND\na = 1;\n=======\na = 2;\n>>>>>>> END\n\n<<<<<<< FIND\nb = 1;\n=======\nb = 2;\n>>>>>>> END"
	for name, reply := range map[string]string{
		"======= END":               strings.Replace(asked, ">>>>>>> END", "======= END", 1),
		"both so, and small":        strings.ReplaceAll(asked, ">>>>>>> END", "======= end"),
		"SEARCH and REPLACE":        strings.NewReplacer("FIND", "SEARCH", "END", "REPLACE").Replace(asked),
		"SEARCH, ended by END":      strings.Replace(asked, "FIND", "search", 1),
		"FIND, ended by REPLACE":    strings.Replace(asked, "END", "REPLACE", 1),
		"======= REPLACE":           strings.Replace(asked, ">>>>>>> END", "======= REPLACE", 1),
		"one ======= too many":      strings.Replace(asked, "a = 2;\n", "a = 2;\n=======\n", 1),
		"more, and a blank line":    strings.Replace(asked, "a = 2;\n", "a = 2;\n=======\n=======\n\n", 1),
		"Windows' line ends in one": strings.ReplaceAll(strings.Replace(asked, ">>>>>>> END", "======= END", 1), "\n", "\r\n"),
		">>>>>>> FIND at the end":   strings.ReplaceAll(asked, ">>>>>>> END", ">>>>>>> FIND"),
		"too few marks":             strings.NewReplacer("<<<<<<< FIND", "<<< FIND", ">>>>>>> END", ">>> END").Replace(asked),
		"FIND without its marks":    strings.Replace(asked, "<<<<<<< FIND\nb", "FIND\nb", 1),
		"FIND: in both":             strings.ReplaceAll(asked, "<<<<<<< FIND", "Find:"),
	} {
		got := evenMarks(reply)
		if want := strings.Replace(asked, "a = 2;\n", "a = 2;\n\n", 1); got != asked && !(name == "more, and a blank line" && got == want) {
			t.Errorf("%s:\n%s", name, got)
		}
		edits, bad := parsePageEdits(reply)
		if bad != "" || len(edits) != 2 || edits[0].Find != "a = 1;" || strings.TrimSpace(edits[0].Replace) != "a = 2;" || edits[1].Replace != "b = 2;" {
			t.Errorf("%s: %q %#v", name, bad, edits)
		}
	}
	for name, reply := range map[string]string{
		"as asked":                     asked,
		"no edits":                     "a ======= END\n=======\n>>>>>>> REPLACE",
		"a ======= in the new lines":   strings.Replace(asked, "a = 2;\n", "a = 2;\n=======\na = 3;\n", 1),
		"SEARCH in what it finds":      strings.Replace(asked, "a = 1;", "SEARCH = 1;", 1),
		"an end before the =======":    "<<<<<<< FIND\na\n======= END\n<<<<<<< FIND\nb\n=======\nc\n>>>>>>> END",
		"words after such an end":      strings.Replace(asked, ">>>>>>> END", "======= END of the edit", 1),
		"a whole page beside an edit":  strings.NewReplacer("FIND", "SEARCH", "END", "REPLACE").Replace(asked) + "\n\n```html\n" + editTestPage + "\n```",
		"someone else's conflict":      "<<<<<<< HEAD\na\n=======\nb\n======= END\n>>>>>>> main",
		"an end after the last one":    asked + "\n=======\n======= END",
		"a marker after an end":        asked + " <<<<<<< FIND\nc = 1;",
		"FIND: with no edit after it":  "Find:\n" + asked + "\nFIND:\nthe line, and change it",
		"a bare FIND without an end":   asked + "\nFIND\nc = 1;\n=======\nc = 2;",
		"a bare FIND without a split":  asked + "\nFIND\nc = 1;\n>>>>>>> END",
		"find in what an edit holds":   strings.NewReplacer("a = 1;", "a = 1;\nfind\nb;", "a = 2;", "a = 2;\nfind\nb;").Replace(asked),
		"find in what it finds alone":  strings.Replace(asked, "a = 1;", "a = 1;\nfind\nb;", 1),
		"FIND with its line beside it": asked + "\nFIND c = 1;\n=======\nc = 2;\n>>>>>>> END",
		"three marks in a sentence":    strings.Replace(asked, "a = 2;", "a = 2;\n>>> find more", 1),
	} {
		if got := evenMarks(reply); got != reply {
			t.Errorf("%s was changed:\n%s", name, got)
		}
	}
}

// A page with a train, of which one line of the thirteen was left out by the edit that changed its lamp (Dec 25).
const trainPage = `<!DOCTYPE html>
<html><body><script type="module">
const train = new THREE.Group();
{
  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;
  const holder = new THREE.Group();
  holder.position.set(headX + 0.15, 2.35, 0);
  train.add(holder);
  holder.add(beam({ length: 40, width: 5.6 }));

  holder.children[0].rotation.x = 0.15;
  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));
}
const headLamp = train.children.find(o => o.userData.isLamp) || null;
let speed = 3;

function animate(t) {
  if (on) {
    train.position.x = -50 + t * speed;
    headLamp.intensity = 3.2;
  }
  renderer.render(scene, camera);
}
function reset() {
  if (on) {
    train.position.x = 0;
  }
}
</script></body></html>`

func TestAnEditGoesInAroundALineItLeftOutOrHasWrong(t *testing.T) {
	const block = "  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  const holder = new THREE.Group();\n  holder.position.set(headX + 0.15, 2.35, 0);\n  train.add(holder);\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));\n}\n"
	lampWas, lampIs := "const headLamp = train.children.find(o => o.userData.isLamp) || null;", "let headLamp = null;\ntrain.traverse(o => { if (o.isPointLight) headLamp = o; });"
	move := func(from, to string) string { return strings.Replace(trainPage, from, to, 1) }
	for _, c := range []struct{ name, find, repl, want string }{
		{"a line left out, and what follows it changed", block + lampWas, block + lampIs, move(lampWas, lampIs)},
		{"the line before it changed", block, strings.Replace(block, "rotation.x = 0.15", "rotation.x = 0.2", 1), move("rotation.x = 0.15", "rotation.x = 0.2")},
		{"new lines after one it finds", block, strings.Replace(block, "  train.add(holder);\n", "  train.add(holder);\n  holder.name = 'head';\n", 1), move("  train.add(holder);\n", "  train.add(holder);\n  holder.name = 'head';\n")},
		{"new lines at its start", block, "  // the head of the train\n" + block, move("  const headX", "  // the head of the train\n  const headX")},
		{"a bracket after a line it knows", block, block + "speed *= 2;\n", move("strength: 3.2 }));\n}\n", "strength: 3.2 }));\n}\nspeed *= 2;\n")},
		{"a line taken out", block, strings.Replace(block, "  holder.position.set(headX + 0.15, 2.35, 0);\n", "", 1), move("  holder.position.set(headX + 0.15, 2.35, 0);\n", "")},
		{"a line wrong that it doesn't change", strings.Replace(block, "+ CAR / 2", "+ CAR", 1), strings.NewReplacer("+ CAR / 2", "+ CAR", "strength: 3.2", "strength: 5").Replace(block), move("strength: 3.2", "strength: 5")},
		{"at another indent", "const holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nholder.children[0].rotation.x = 0.15;", "const holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nif (dim) {\n  holder.visible = false;\n}\nholder.children[0].rotation.x = 0.15;",
			move("  train.add(holder);\n", "  train.add(holder);\n  if (dim) {\n    holder.visible = false;\n  }\n")},
		{"its first line wrong, with new ones after its last", strings.Replace(block, "+ CAR / 2", "+ CAR", 1), strings.Replace(block, "+ CAR / 2", "+ CAR", 1) + "speed *= 2;\n", move("strength: 3.2 }));\n}\n", "strength: 3.2 }));\n}\nspeed *= 2;\n")},
		{"three lines left out", "  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  const holder = new THREE.Group();\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));\n}", "  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  const holder = new THREE.Group();\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));\n}\nspeed *= 2;", move("strength: 3.2 }));\n}\n", "strength: 3.2 }));\n}\nspeed *= 2;\n")},
		{"a bracket before a line it knows", "{\n" + block, "if (CARS) {\n  let n = 0;\n" + block, move("Group();\n{\n", "Group();\nif (CARS) {\n  let n = 0;\n")},
		{"lines changed at another indent", "const holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nholder.children[0].rotation.x = 0.15;", "const holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nif (dim) {\n  holder.visible = false;\n}",
			move("  holder.children[0].rotation.x = 0.15;\n", "  if (dim) {\n    holder.visible = false;\n  }\n")},
		{"new lines at its start, at another indent", "const holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nholder.children[0].rotation.x = 0.15;", "let n = 0;\nconst holder = new THREE.Group();\nholder.position.set(headX + 0.15, 2.35, 0);\ntrain.add(holder);\nholder.children[0].rotation.x = 0.15;",
			move("  const holder", "  let n = 0;\n  const holder")},
		{"two places of it", block + lampWas, "  const dim = 1;\n" + strings.Replace(block, "strength: 3.2", "strength: 3.2 * dim", 1) + lampIs, strings.NewReplacer("  const headX", "  const dim = 1;\n  const headX", "strength: 3.2", "strength: 3.2 * dim", lampWas, lampIs).Replace(trainPage)},
	} {
		got, how, miss := placeEdit(trainPage, pageEdit{Find: strings.TrimSuffix(c.find, "\n"), Replace: strings.TrimSuffix(c.repl, "\n")})
		if miss != "" || got != c.want || how != "around it" && (how != "line by line" || strings.Count(c.find, "\n") != strings.Count(c.repl, "\n")) {
			t.Errorf("%s: %q, %q\n%s", c.name, how, miss, got)
		}
	}
	after := pageEdit{Find: strings.TrimSuffix(block, "\n"), Replace: "speed *= 2;", After: true}
	if r := editPage(trainPage, []pageEdit{after}); r.Page != move("strength: 3.2 }));\n}\n", "strength: 3.2 }));\n}\nspeed *= 2;\n") {
		t.Errorf("AFTER: %q\n%s", r.Misses, r.Page)
	}
	for _, c := range []struct{ name, find, repl string }{
		{"the line it left out is among those it changes", "  train.add(holder);\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));", "  addHead(holder);\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));"},
		{"the line it changes is wrong", strings.Replace(block, "strength: 3.2", "strength: 2", 1), strings.Replace(block, "strength: 3.2", "strength: 4", 1)},
		{"new lines beside a wrong one, on both sides", "  const holder = new THREE.Group();\n  holder.position.set(0, 0, 0);\n  holder.add(ray());\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));\n  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;", "  const holder = new THREE.Group();\n  holder.position.set(0, 0, 0);\n  holder.name = 'x';\n  holder.add(ray());\n  holder.children[0].rotation.x = 0.15;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));\n  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;"},
		{"too little of it is there", "  const holder = new THREE.Group();\n  holder.scale.set(2, 2, 2);\n  scene.add(holder);", "  const holder = new THREE.Group();\n  holder.scale.set(3, 3, 3);\n  scene.add(holder);"},
		{"four lines left out", "  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));", "  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  let n = 0;\n  train.add(lamp({ at: [headX + 0.4, 2.35, 0], strength: 3.2 }));"},
		{"one line tells, and a bracket", "let speed = 3;\n}", "let speed = 3;\nlet dir = 1;\n}"},
		{"two of five there", "  const holder = new THREE.Group();\n  holder.scale.set(2, 2, 2);\n  scene.add(holder);\n  scene.add(ground);\n  train.add(holder);", "  const holder = new THREE.Group();\n  holder.name = 'x';\n  holder.scale.set(2, 2, 2);\n  scene.add(holder);\n  scene.add(ground);\n  train.add(holder);"},
		{"a bracket that isn't there, changed", "[\n" + strings.TrimSuffix(block, "\n"), "if (CARS) {\n  let n = 0;\n" + strings.TrimSuffix(block, "\n")},
		{"a bracket after it that isn't there, changed", strings.TrimSuffix(block, "}\n") + "]", strings.TrimSuffix(block, "}\n") + "];\nspeed = 1;"},
	} {
		if r := editPage(trainPage, []pageEdit{{Find: c.find, Replace: c.repl}}); len(r.Misses) != 1 || r.Page != trainPage {
			t.Errorf("%s went in:\n%s", c.name, r.Page)
		}
	}
	// In two places alike, nobody can say which it means.
	twice := strings.Replace(trainPage, "</script>", "function second() {\n"+block+"  holder.add(beam({ length: 9 }));\n}\n</script>", 1)
	twice = strings.Replace(twice, "function second() {\n  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n", "function second() {\n  const headX = ((CARS - 1) / 2) * STEP + CAR / 2;\n  let u = 0;\n", 1)
	if r := editPage(twice, []pageEdit{{Find: strings.TrimSuffix(block, "\n"), Replace: strings.TrimSuffix(strings.Replace(block, "0.15;", "0.2;", 1), "\n")}}); len(r.Misses) != 1 {
		t.Errorf("one of two places alike was taken:\n%s", r.Page)
	}
}

func TestAnEditWhoseChangeIsThereAlreadyIsPassedOver(t *testing.T) {
	done := pageEdit{Find: "let speed = 2;\nlet dir = 1;", Replace: "let speed = 3;\n\nfunction animate(t) {"}
	title := pageEdit{Find: "    train.position.x = 0;", Replace: "    train.position.x = -50;"}
	if r := editPage(trainPage, []pageEdit{done, title}); len(r.Misses) > 0 || r.Applied != 1 || r.There != 1 || r.Page != strings.Replace(trainPage, title.Find, title.Replace, 1) {
		t.Errorf("beside one that goes in: %+v", r.Misses)
	}
	if r := editPage(trainPage, []pageEdit{done}); len(r.Misses) > 0 || r.Applied != 0 || r.There != 1 || r.Page != trainPage {
		t.Errorf("alone: %+v", r)
	}
	for name, e := range map[string]pageEdit{
		"one short line that's there":  {Find: "let speed = 2;", Replace: "let speed = 3;"},
		"only brackets":                {Find: "  y();\n}", Replace: "  }\n}"},
		"new lines there, but apart":   {Find: "let speed = 2;", Replace: "let speed = 3;\nfunction reset() {"},
		"lines to take out, not there": {Find: "let speed = 2;\nlet dir = 1;", Replace: ""},
	} {
		if r := editPage(trainPage, []pageEdit{e}); len(r.Misses) != 1 || r.There != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if r := editPage(trainPage, []pageEdit{{Find: "const headLamp = null;", Replace: "const headLamp = train.children.find(o => o.userData.isLamp) || null;"}}); r.There != 1 {
		t.Errorf("one long line: %+v", r)
	}
}

// End to end: what a reply's edits ask for is there, in part or all of it.
func TestARepairThatWasMadeAlready(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	c := newEditChat(t)
	c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
	c.ask(chatReq{Message: "make a little game"})
	there := "<<<<<<< FIND\n      ctx.fillStyle = COLORS.danger; // red\n=======\n      ctx.fillStyle = COLOURS.hazard;\n======= END"
	c.o.answer("Two things.\n\n" + there + "\n\n<<<<<<< SEARCH\n<title>Star Dodger</title>\n=======\n<title>Comet Catcher</title>\n>>>>>>> REPLACE")
	_, reply := c.ask(chatReq{Message: "Rename it Comet Catcher", Edits: true})
	renamed := strings.Replace(editTestPage, "Star Dodger", "Comet Catcher", 1)
	if p, _ := pageInReply(reply.Content); p != renamed || !strings.Contains(reply.Note, "Chimera put its 1 edit into the page (what 1 more asked for was there already), shown whole below") || strings.Contains(reply.Edits, "SEARCH") || strings.Contains(reply.Edits, "======= END") {
		t.Fatalf("%q\n%s\n%s", reply.Note, reply.Edits, reply.Content)
	}
	// All of it, for a page that still breaks: its model hears that the cause is another.
	mended := strings.Replace(editTestPage, "COLOURS.hazard", "COLORS.hazard", 1)
	for _, msg := range []string{pageFixAsk + " Chimera played it in a hidden Chrome and found:\n- script error: COLOURS is not defined", "Make the hazards red"} {
		c := newEditChat(t)
		c.o.answer("Here it is.\n\n```html\n" + editTestPage + "\n```")
		c.ask(chatReq{Message: "make a little game"})
		c.o.answer("Found it.\n\n"+there, "Mended.\n\n```html\n"+mended+"\n```")
		before := c.o.count()
		_, reply := c.ask(chatReq{Message: msg, Edits: true})
		if p, _ := pageInReply(reply.Content); p != mended || c.o.count() != before+2 || !strings.Contains(reply.Note, "Its edits didn't fit the page (what they ask for is on the page already)") {
			t.Fatalf("%s: %d requests, %q", msg, c.o.count()-before, reply.Note)
		}
		sent, _ := c.o.requests(1)
		if last := sent[0][len(sent[0])-1].Content; strings.Contains(last, pageHasIt+"\n\n"+pageWholeAsk) != asksForFix(msg) || !strings.Contains(last, pageWholeAsk) {
			t.Errorf("%s: the second request ends %q", msg, last[max(0, len(last)-400):])
		}
	}
}

// Edits that would end the page's script in its middle don't go in (Dec 26 2026: the rest of the code stood on the page as
// words, and nothing told of it), unless the reply puts it right itself, further down.
func TestAnEditNeverEndsAScriptInItsMiddle(t *testing.T) {
	const page = "<!DOCTYPE html>\n<html><body>\n<canvas></canvas>\n<script>\nfunction animate() {\n  requestAnimationFrame(animate);\n}\n\nanimate();\n\n// resize\naddEventListener('resize', fit);\n</script>\n</body>\n</html>"
	const lines = "<script src=\"looks.js\"></script>\n<script src=\"fx.js\"></script>\n<script>fx({ look: \"Film\" });</script>"
	early := pageEdit{Find: "animate();\n", Replace: "animate();\n</script>\n" + lines}
	right := pageEdit{Find: "</body>\n</html>", Replace: lines + "\n</body>\n</html>"}
	if r := editPage(page, []pageEdit{early}); len(r.Misses) != 1 || !strings.Contains(r.Misses[0], "end in its middle") || r.Page != page {
		t.Errorf("the script ends in its middle: %q\n%s", r.Misses, r.Page)
	}
	want := strings.Replace(page, "</body>", lines+"\n</body>", 1)
	for name, edits := range map[string][]pageEdit{
		"the right one alone":     {right},
		"put right by the reply":  {pageEdit{Find: "animate();\n", Replace: "animate();\n" + lines + "\n</script>"}, right},
		"the last end stays last": {pageEdit{Find: "</script>\n</body>", Replace: "</script>\n" + lines + "\n</body>"}},
	} {
		if r := editPage(page, edits); len(r.Misses) > 0 || r.Page != want {
			t.Errorf("%s: %q\n%s", name, r.Misses, r.Page)
		}
	}
	// a page that had one too many before, or writes tags in its words, is changed as ever
	odd := strings.Replace(page, "</body>", "</script>\n</body>", 1)
	says := strings.Replace(page, "// resize", "const tag = '<script>';", 1)
	for _, p := range []string{odd, says} {
		if r := editPage(p, []pageEdit{{Find: "addEventListener('resize', fit);", Replace: "addEventListener('resize', again);"}}); len(r.Misses) > 0 || !strings.Contains(r.Page, "again);") {
			t.Errorf("%q\n%s", r.Misses, r.Page)
		}
	}
}

// New lines go where the two lines around them stand together, though another line of the edit is quoted wrong (Dec 26 2026).
func TestNewLinesGoBetweenTheTwoTheyBelongBetween(t *testing.T) {
	const page = "<script>\nfunction gameLoop() {\n  if (over) {\n    requestAnimationFrame(gameLoop);\n    return;\n  }\n  draw();\n  requestAnimationFrame(gameLoop);\n}\n\nfunction startGame() {\n  lives = 3;\n}\n\ngameLoop();\n</script>\n</body>\n</html>"
	edit := func(find, repl string) pageEdited { return editPage(page, []pageEdit{{Find: find, Replace: repl}}) }
	const lines = "<script src=\"fx.js\"></script>\n<script>fx({ look: \"VHS\" });</script>"
	r := edit("requestAnimationFrame(gameLoop);\n</script>\n</body>", "requestAnimationFrame(gameLoop);\n</script>\n"+lines+"\n</body>")
	if want := strings.Replace(page, "</script>\n</body>", "</script>\n"+lines+"\n</body>", 1); len(r.Misses) > 0 || r.Page != want || r.Eased != 1 {
		t.Errorf("before </body>: %q\n%s", r.Misses, r.Page)
	}
	r = edit("  lives = 5;\n}\n\ngameLoop();", "  lives = 5;\n}\n\nlet best = 0;\n\ngameLoop();")
	if want := strings.Replace(page, "}\n\ngameLoop();", "}\nlet best = 0;\n\ngameLoop();", 1); len(r.Misses) > 0 || r.Page != want {
		t.Errorf("between two parts: %q\n%s", r.Misses, r.Page)
	}
	for name, e := range map[string][2]string{
		"the two stand together in two places":     {"over();\nrequestAnimationFrame(gameLoop);\nreturn;", "over();\nrequestAnimationFrame(gameLoop);\nscore++;\nreturn;"},
		"the two never stand together":             {"stopEverything();\nfunction startGame() {\n</script>", "stopEverything();\nfunction startGame() {\nscore = 0;\n</script>"},
		"neither says enough":                      {"stop();\n}\n}", "stop();\n}\nscore = 0;\n}"},
		"it takes something out, too":              {"stop();\n</script>\n</body>", "</script>\n" + lines + "\n</body>"},
		"it changes the line it has wrong as well": {"stop();\n</script>\n</body>", "start();\n</script>\n" + lines + "\n</body>"},
	} {
		where := page
		if strings.HasPrefix(name, "the two stand") {
			where = strings.Replace(page, "  draw();\n  requestAnimationFrame(gameLoop);\n}", "  draw();\n  requestAnimationFrame(gameLoop);\n  return;\n}", 1)
		}
		if r := editPage(where, []pageEdit{{Find: e[0], Replace: e[1]}}); len(r.Misses) != 1 || r.Page != where {
			t.Errorf("%s: it went in\n%s", name, r.Page)
		}
	}
}
