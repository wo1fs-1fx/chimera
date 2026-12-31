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

// Whoever asks in so many words for what's made to be opened gets the question, as for any other file: "it needn't be opened"
// was no answer to "Make a page with … and open it in my browser".
func TestAPageIsOpenedForWhoAsksForIt(t *testing.T) {
	b := newDeskBench(t)
	calls := deskPrograms(t, "darwin", map[string]string{"open": ""})
	macApps(t, "Safari.app")
	b.ts.set, b.ts.short = toolSetVersion, true
	b.put("Documents/Chimera/My chat/fox.png", string(pngOf(t, cutout(40, 20))))
	b.says("Make a page with my ten favorite films and open it in my browser.")
	b.call("write_file", `{"path":"films.html","content":"<!doctype html>\n<h1>Films</h1>\n"}`)
	res, _, bad, asked := b.comp("open", "films.html")
	if bad || len(asked) != 1 || asked[0].Title != "Let Fake Flash open films.html?" || !strings.HasPrefix(res, "Opened `films.html` on the person's screen") || len(calls()) != 1 {
		t.Errorf("asked %d times, %s", len(asked), res)
	}
	b.says("Now draw a fox and open the picture")
	if res, _, bad, asked = b.comp("open", "fox.png"); bad || len(asked) != 1 || len(calls()) != 1 {
		t.Errorf("the picture: asked %d times, %s", len(asked), res)
	}
	// The newest message counts, and one of Chimera's own asks for nothing.
	for _, m := range []SessionMessage{{Role: "user", Content: "Make the title bigger"}, {Role: "user", Content: "Open it in my browser", By: "chimera"}} {
		b.says("Open it in my browser", SessionMessage{Role: "user", Content: "x"})
		if _, err := b.a.sessions.Update(b.ts.permits.chat, func(s *Session) { s.Messages = append(s.Messages, m) }); err != nil {
			t.Fatal(err)
		}
		if res, _, bad, asked = b.comp("open", "films.html"); bad || len(asked) != 0 || !strings.HasPrefix(res, "It needn't be opened: ") {
			t.Errorf("after “%s”: asked %d times, %s", m.Content, len(asked), res)
		}
	}
	if got := calls(); len(got) != 0 {
		t.Errorf("opened: %v", got)
	}
}

// What asks for that and what doesn't: a page somebody can open in their browser themselves, one that opens something, a
// question about it.
func TestWhatAsksForSomethingToBeOpened(t *testing.T) {
	for _, s := range []string{
		"Open that page in Safari.", "Open it", "ok open the website now", "please make it blue and open it again", "make a page with 5 art pieces, open in browser",
		"Can you open it in Chrome?", "could you please open the page for me", "I want you to open it in Safari", "Open the calculator in my browser.",
		"Build a timer page. When you're done, open it in my browser.", "Build a timer page, then open it.", "make a page with frogs. pls open it",
		"Make a page that shows the planets and open it in my browser", "Make a quiz where people can pick an answer and open it in my browser",
		"Make a page without any pictures and open it in my browser", "Don't use any library, and open it in my browser", "Make a page with a clock.\nOpen it in my browser",
		"Make me a website for my bakery. Don't forget to open it in Chrome at the end!", "can u make a webpage with a big clock and open it up for me when ur done",
		"Make tips.html and open tips.html", "Now open `tips.html`", "make a snake game and launch it in my browser", "Create a page about whales and show it to me in my browser",
		"Let me see it in my browser", "Make a page with a calendar and pull it up in Chrome", "Make the page and put it up on my screen", "You didn't open it. Open it in my browser.",
		"make a frog page, when its done open it in chrome", "show me the new version in safari", "Then open the new version", "ok now open up the page", "Make a clock page (and open it for me, please)",
	} {
		if !asksToOpen(s, "art/tips.html") {
			t.Errorf("not seen: %s", s)
		}
	}
	for _, s := range []string{
		"", "make a page with a clock", "Make a single HTML file I can open in my browser", "Make a page that opens in my browser", "make a game I can play in my browser",
		"Make a page with a button to open the menu", "a page where visitors pick a present and open it", "Make a quiz that lets me choose a door and open it",
		"make a page so that people can click a photo and open it", "make an open-world game in the browser", "Make a page about our open day: we open the doors at nine",
		"Make a page of my recipes, with links that open in a new tab", "Make a page I can send to my mom, she will open it on her phone", "Write a program that runs in the browser", "Make a page about how to open a shop", "Make a card that opens when somebody taps it", "Make a page where I can open my recipes in the browser",
		"A quiz: open the box, find the answer", "Make a page with the photos, so I can show them on the big screen", "Will it open in Safari?", "I'd open it with a big picture",
		"Make a page, but don't open it", "Make a page. No need to open it.", "Make a page and please don't open it in my browser", "I don't want you to open it, just make it",
		"It's blank when I open it in Safari", "When I download it and open it in Safari it's blank. Mend it.", "it doesn't open in my browser", "Can I open it in Chrome?",
		"How can I make a page and open it in my browser?", "Write the text “and open it in my browser when done” on the page",
	} {
		if asksToOpen(s, "art/tips.html") {
			t.Errorf("wrongly: %s", s)
		}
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
