package main

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// What the chat page draws of a chat's visual memory (testdata/web_vmc_test.js, with Node): the strip
// under a reply (a quiet round, an asked change, many changes cut to a line or two, a broken settlement
// and the words Ask it to put it back writes, a round the ratchet didn't keep, the score), Session's part
// (the switch, the subject, the round and its counts, the filmstrip and its marks, the settled list, the
// targets, the ratchet), a round opened and stepped through or compared, the brief under a message of
// yours, the context's Visual memory part, hostile part names and requests escaped, and nothing for a
// chat with the switch off.
func TestThePageDrawsTheVisualMemory(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_vmc_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// Session has a part for the visual memory to draw into, and every icon the page's visual memory names
// is built into Chimera (web/icons, from the user's design kit), so none shows as a broken picture.
func TestTheVisualMemorysPartsOfThePageAreBuiltIn(t *testing.T) {
	read := func(name string) string {
		b, err := webFS.ReadFile("web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	page := read("index.html")
	for _, id := range []string{`id="rs-vmc"`, `id="rail-vmc"`, `id="rail-vmc-count"`} {
		if !strings.Contains(page, id) {
			t.Errorf("index.html has no %s", id)
		}
	}
	js, icons := read("app.js"), read("icons.js")
	from, to := strings.Index(js, "// ---------- the visual memory (vmc_chat.go)"), strings.Index(js, "// ---------- a message's files (Save files) ----------")
	if from < 0 || to < from {
		t.Fatal("app.js has no visual memory section where this check looks")
	}
	// The icons it draws (web/icons.js): the round dialog's arrows and cross, and the picture a target lacks.
	section := js[from:to]
	for name, asks := range map[string]string{"arrow-left": `chi("arrow-" + icon)`, "arrow-right": `chi("arrow-" + icon)`, "close": "CHI_CLOSE", "image": `chi("image"`} {
		if !strings.Contains(section, asks) {
			t.Errorf("the visual memory doesn't draw %s", asks)
		}
		if !strings.Contains(icons, "\n  "+strconv.Quote(name)+": ") {
			t.Errorf("icons.js has no %s", name)
		}
	}
}
