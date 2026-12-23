package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// savedPageOf is a page as a browser saves it: code around its words.
func savedPageOf(mark string) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n" + mark + "<html><head><title>Diggers</title><script>var told = \"only code says this\";</script><style>" + strings.Repeat(".menu a { color: #123; }\n", 900) + "</style></head><body><nav><a href=\"/\">Home</a></nav><h1>Diggers</h1>\n")
	for i := range 12 {
		fmt.Fprintf(&b, "<p>Digger %d lifts <b>%d kg</b>, says <a href=\"https://example.com/%d\">its maker</a>.</p>\n", i, i*100, i)
	}
	b.WriteString("<table><tr><th>Name</th><th>Price</th></tr><tr><td>D1</td><td>$250</td></tr></table><ol><li>Start it</li><li>Lift<ul><li>slowly</li></ul></li></ol><img src=\"a.png\" alt=\"A digger\"><script>more()</script></body></html>\n")
	return b.String()
}

// Browsers don't mind a table nobody closed.
func TestATableNobodyClosed(t *testing.T) {
	lines, all := wordsOfPage("<h1>Lifts</h1><table><tr><th>What<th>Cost<tr><td>Fuel<td>45<tr><td>Parts<td>130")
	if want := []string{"# Lifts", "| What | Cost |", "| Fuel | 45 |", "| Parts | 130 |"}; !all || !slices.Equal(lines, want) {
		t.Fatalf("%q", lines)
	}
	if lines, _ := wordsOfPage("<table><tr><td><h1>Lifts</h1><table><tr><td>a<td>1<tr><td>b<td>2"); !slices.Equal(lines, []string{"# Lifts", "| a | 1 |", "| b | 2 |"}) {
		t.Fatalf("one in another: %q", lines)
	}
}

// Asked what a page saved from a browser says, a model gets what it says, and its code when it asks for that.
func TestASavedPageIsReadAsItsWords(t *testing.T) {
	b := newDeskBench(t)
	page := savedPageOf("")
	b.put("Downloads/diggers.html", page)
	res, shown, bad, asked := b.call("read_file", `{"path": "~/Downloads/diggers.html"}`)
	if bad || len(asked) != 1 || !strings.HasPrefix(res, "`~/Downloads/diggers.html` (a web page's words, 20 lines, all of it):\n") || shown != "Read `~/Downloads/diggers.html` (20 lines)" ||
		strings.Contains(res, ".menu") || strings.Contains(res, "only code") || strings.Contains(res, "example.com") {
		t.Fatalf("%s | %s", res, shown)
	}
	for _, want := range []string{"\nHome\n", "\n# Diggers\n", "\nDigger 3 lifts 300 kg, says its maker.\n", "\n| Name | Price |\n| D1 | $250 |\n", "\n1. Start it\n2. Lift\n  - slowly\n[picture: A digger]\n",
		"\n[Chimera: this is what the page says. Its code is `view-source:~/Downloads/diggers.html`, for read_file too.]"} {
		if !strings.Contains(res, want) {
			t.Errorf("no %q in:\n%s", want, res)
		}
	}
	// Further on is further on in its words; its code comes the way browsers have it, and can be changed from there.
	b.answer = "chat"
	if res, _, _, _ = b.call("read_file", `{"path": "~/Downloads/diggers.html", "start_line": 17, "max_lines": 1}`); !strings.Contains(res, "lines 17 to 17:\n1. Start it\n") {
		t.Errorf("read on: %s", res)
	}
	if res, _, bad, _ = b.call("read_file", `{"path": "view-source:~/Downloads/diggers.html"}`); bad || !strings.Contains(res, "(HTML, ") || !strings.Contains(res, "only code says this") || strings.Contains(res, "what the page says") {
		t.Errorf("its code: %s", res)
	}
	if res, _, bad, _ = b.call("edit_file", `{"path": "view-source:~/Downloads/diggers.html", "old_string": "<td>$250</td>", "new_string": "<td>$260</td>"}`); bad || !strings.Contains(b.read("Downloads/diggers.html"), "<td>$260</td>") {
		t.Errorf("changed: %s", res)
	}
	// In the chat's folder a page is one that's being made, unless a browser saved it.
	for name, c := range map[string][2]string{"mine.html": {page, "only code says this"}, "kept.html": {savedPageOf("<!-- saved from url=(0024)https://example.com/dig -->\n"), "# Diggers"}} {
		b.put(chatHome+"/"+name, c[0])
		if res, _, _, _ = b.call("read_file", `{"path": "`+name+`"}`); !strings.Contains(res, c[1]) {
			t.Errorf("%s: %s", name, res)
		}
	}
	// As they are: a small page, one that says next to nothing, and any for a chat from before.
	b.put("Downloads/small.html", "<script>x()</script><h1>Small</h1><p>"+strings.Repeat("words ", 120)+"</p><script>"+strings.Repeat("y();\n", 600)+"</script>")
	b.put("Downloads/app.html", "<h1>App</h1><script>"+strings.Repeat("run();\n", 5000)+"</script>")
	for name, want := range map[string]string{"small.html": "<script>x()</script>", "app.html": "<h1>App</h1><script>run();"} {
		if res, _, _, _ = b.call("read_file", `{"path": "~/Downloads/`+name+`"}`); !strings.Contains(res, want) {
			t.Errorf("%s: %s", name, res)
		}
	}
	old := &toolSet{engine: "Fake Flash", folder: b.folder, set: toolSetDesk - 1}
	if res, _, _ = old.run(t.Context(), "read_file", []byte(`{"path": "kept.html"}`)); !strings.Contains(res, "only code says this") {
		t.Errorf("an older chat: %s", res)
	}
}

// A folder of photos from a phone is listed without a line of advice on each.
func TestPhotosAreListedShortly(t *testing.T) {
	b := newDeskBench(t)
	heic := func(rel string) {
		b.put(rel, "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic")
	}
	heic("Downloads/IMG_1.HEIC")
	heic(chatHome + "/IMG_1.HEIC")
	if res, _, _, _ := b.call("list_files", `{"path": "~/Downloads"}`); !strings.Contains(res, "- `~/Downloads/IMG_1.HEIC`: picture, HEIC, 24 bytes, ") || strings.Contains(res, "Safari") {
		t.Errorf("%s", res)
	}
	if res, _, _, _ := b.call("list_files", `{}`); !strings.Contains(res, "Only Safari shows HEIC") { // there pages are made of them
		t.Errorf("%s", res)
	}
	big := b.put("Downloads/big.txt", "x")
	if err := os.Truncate(big, textMax+1); err != nil {
		t.Fatal(err)
	}
	b.answer = "chat"
	if res, _, _, _ := b.call("search_files", `{"path": "~/Downloads", "text": "rent"}`); !strings.Contains(res, "[Chimera: 1 file over 8 MB wasn't searched.]") {
		t.Errorf("%s", res)
	}
}
