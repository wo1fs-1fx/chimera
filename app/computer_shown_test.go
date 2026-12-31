package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A page the model wrote and a picture in the chat's folder are in the chat already, so opening one is answered at once and
// nobody is asked: a finished reply had waited minutes for a click that nobody had seen was wanted. A page somebody put
// there, a document, and everything past the folder are asked about as before.
func TestWhatTheChatShowsIsntOpened(t *testing.T) {
	b := newDeskBench(t)
	calls := deskPrograms(t, "darwin", map[string]string{"open": ""})
	macApps(t, "Safari.app")
	b.answer = "no"
	b.ts.set, b.ts.short = toolSetVersion, true
	const in = "Documents/Chimera/My chat/"
	for p, words := range map[string]string{"theirs.html": "<!doctype html>\n<p>x</p>\n", "plan.txt": "x\n", "fox.png": string(pngOf(t, cutout(40, 20))), "fake.png": "no picture\n"} {
		b.put(in+p, words)
	}
	if res, _, bad, _ := b.call("write_file", `{"path":"art/five pages.html","content":"<!doctype html>\n<h1>Five</h1>\n"}`); bad {
		t.Fatal(res)
	}
	const says = "It needn't be opened: the person has `%s` in the chat, which shows it by itself, and one click there opens it. Go on, or finish your answer."
	for what, name := range map[string]string{"art/five pages.html": "art/five pages.html", b.folder + "/art/five pages.html": "art/five pages.html", "file://" + filepath.ToSlash(b.folder) + "/art/five%20pages.html": "art/five pages.html", "fox.png": "fox.png"} {
		res, shown, bad, asked := b.comp("open", what)
		if bad || len(asked) != 0 || res != strings.Replace(says, "%s", name, 1) || shown != "Didn't open `"+name+"`: the chat shows it" {
			t.Errorf("%s: asked %d times, %s (%s)", what, len(asked), res, shown)
		}
	}
	if want := filepath.Join(b.folder, "fox.png"); !slices.Contains(b.ts.made, want) || len(b.ts.made) != 1 {
		t.Errorf("the picture isn't put on the reply: %v", b.ts.made)
	}
	for _, what := range []string{"theirs.html", "plan.txt", "fake.png", "~/Downloads/photo.png", "~/Documents/plan.txt"} {
		b.ts.refused = nil
		if res, _, bad, asked := b.comp("open", what); !bad || len(asked) != 1 {
			t.Errorf("%s: asked %d times, %s", what, len(asked), res)
		}
	}
	if got := calls(); len(got) != 0 {
		t.Errorf("opened: %v", got)
	}
	// Somebody who has said yes for the whole chat isn't asked, so it opens.
	b.ts.refused, b.answer = nil, "chat"
	if _, _, bad, asked := b.comp("open", "plan.txt"); bad || len(asked) != 1 {
		t.Fatalf("a yes for the chat: asked %d times", len(asked))
	}
	calls()
	if res, _, bad, asked := b.comp("open", "art/five pages.html"); bad || len(asked) != 0 || !strings.HasPrefix(res, "Opened `art/five pages.html`") || len(calls()) != 1 {
		t.Errorf("after a yes for the chat: asked %d times, %s", len(asked), res)
	}
}

// A full path that leads nowhere, to a file that's in the chat's folder, is answered with the right one, without a question
// about the folder that isn't there: "…/make a page, where its pages run from/tips.html" had the whole home folder searched.
func TestAWrongPathToTheChatsOwnFile(t *testing.T) {
	b := newDeskBench(t)
	deskPrograms(t, "darwin", map[string]string{"open": ""})
	b.answer = "no"
	b.ts.set, b.ts.short = toolSetVersion, true
	const in = "Documents/Chimera/My chat/"
	b.call("write_file", `{"path":"tips.html","content":"<!doctype html>\n<h1>Tips</h1>\n"}`)
	b.put(in+"data/prices.csv", "a,b\n1,2\n")
	b.put(in+"one/same.txt", "1\n")
	b.put(in+"two/same.txt", "2\n")
	wrong := b.folder + ", where its pages run from/"
	res, _, bad, asked := b.comp("open", wrong+"tips.html")
	if bad || len(asked) != 0 || !strings.HasPrefix(res, "There's no `~/Documents/Chimera/My chat, where its pages run from/tips.html`. The file of that name is in this chat's folder, as `tips.html`. It needn't be opened: ") {
		t.Errorf("the page: asked %d times, %s", len(asked), res)
	}
	const there = "The file of that name is in this chat's folder, as `data/prices.csv`. Call this again with that."
	for name, args := range map[string]string{"computer": `{"do":"open","what":"` + wrong + `prices.csv"}`, "read_file": `{"path":"` + wrong + `prices.csv"}`, "look_at": `{"path":"` + wrong + `prices.csv"}`,
		"edit_file": `{"path":"` + wrong + `prices.csv","old_string":"1","new_string":"3"}`, "check_page": `{"path":"` + wrong + `prices.csv"}`} {
		if res, _, bad, asked := b.call(name, args); !bad || len(asked) != 0 || !strings.HasSuffix(res, there) {
			t.Errorf("%s: asked %d times, %s", name, len(asked), res)
		}
	}
	// Two of that name, one that isn't here, and a new file past the folder: as before.
	for _, args := range []string{wrong + "same.txt", wrong + "nowhere.txt"} {
		if res, _, bad, _ := b.call("read_file", `{"path":"`+args+`"}`); !bad || strings.Contains(res, "The file of that name is in this chat's folder") {
			t.Errorf("%s: %s", args, res)
		}
	}
	if _, _, _, asked := b.call("write_file", `{"path":"~/Desktop/tips.html","content":"x"}`); len(asked) != 1 {
		t.Errorf("a new file elsewhere: asked %d times", len(asked))
	}
	if d, _ := os.ReadFile(filepath.Join(b.folder, "data", "prices.csv")); string(d) != "a,b\n1,2\n" {
		t.Errorf("it was changed: %s", d)
	}
}
