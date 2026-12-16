package main

import (
	"os/exec"
	"regexp"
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
	js, css := read("app.js"), read("app.css")
	from, to := strings.Index(js, "// ---------- the visual memory (vmc_chat.go)"), strings.Index(js, "// ---------- a message's files (Save files) ----------")
	if from < 0 || to < from {
		t.Fatal("app.js has no visual memory section where this check looks")
	}
	section := js[from:to]
	named := map[string]bool{}
	for _, m := range regexp.MustCompile(`icons/(chimera-[A-Za-z0-9${}-]+\.svg)`).FindAllStringSubmatch(section+css, -1) {
		name := m[1]
		if strings.Contains(name, "${icon}") { // the round dialog's arrows: one name for both
			named[strings.Replace(name, "${icon}", "left", 1)] = true
			named[strings.Replace(name, "${icon}", "right", 1)] = true
			continue
		}
		named[name] = true
	}
	if len(named) < 4 {
		t.Fatalf("the visual memory names %d icons, want at least 4: %v", len(named), named)
	}
	for name := range named {
		if _, err := webFS.ReadFile("web/icons/" + name); err != nil {
			t.Errorf("icons/%s isn't built in: %v", name, err)
		}
	}
}
