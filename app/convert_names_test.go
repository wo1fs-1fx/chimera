package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// "All the Word files here as text": whatever they're called each gets its new one, and one that can't be made
// doesn't keep the others from it.
func TestOddNamesDontStopTheOthers(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	doc := string(madeOf(t, ".docx", "# Hello\n", "").data)
	long, wide := strings.TrimSpace(strings.Repeat("long ", 47))+"x", strings.Repeat("📄", 58)
	inChat := map[string]string{ // each file's name, and its new one's in the chat's folder
		"Offer": "Offer", "50% off": "50- off", "Invoice #12": "Invoice -12", "Why?": "Why-", `Say "hi"`: "Say -hi-", "a<b|c": "a-b-c", "back\\slash": "back-slash", "due 12:30": "due 12-30",
		" leading": "leading", "trailing ": "trailing", "~draft": "draft", "--help": "--help", "\u200eWhatsApp": "WhatsApp", "tab\there": "tab here", "[1] {a,b}": "[1] {a,b}", "$HOME": "$HOME",
		"Müller 名前 📄": "Müller 名前 📄", "a.b.docx": "a.b.docx", long: strings.TrimSpace(long[:96]), wide: wide,
	}
	past := map[string]string{ // and past it, where more is allowed
		"Offer": "Offer", "50% off": "50% off", "Invoice #12": "Invoice #12", "Why?": "Why?", `Say "hi"`: `Say "hi"`, "a<b|c": "a<b|c", "back\\slash": "back-slash", "due 12:30": "due 12-30",
		" leading": "leading", "trailing ": "trailing", "~draft": "~draft", "--help": "--help", "\u200eWhatsApp": "WhatsApp", "tab\there": "tab here", "[1] {a,b}": "[1] {a,b}", "$HOME": "$HOME",
		"Müller 名前 📄": "Müller 名前 📄", "a.b.docx": "a.b.docx", long: long, wide: wide,
	}
	for name := range inChat {
		for _, dir := range []string{chatHome + "/in", "Documents/Offers"} {
			p := filepath.Join(b.home, dir, name+".docx")
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(doc), 0o644); err != nil {
				t.Skipf("this disk takes no %q", name) // Windows
			}
		}
	}
	names := func(m map[string]string, ext string) (out []string) {
		for _, n := range m {
			out = append(out, n+ext)
		}
		slices.Sort(out)
		return out
	}
	there := func(dir string) (out []string) {
		es, _ := os.ReadDir(filepath.Join(b.home, dir))
		for _, e := range es {
			out = append(out, e.Name())
		}
		slices.Sort(out)
		return out
	}
	// What a program keeps for itself among them isn't the person's, and is passed over without a word.
	for _, n := range []string{"~$Offer.docx", "Icon\r", "Thumbs.db", ".hidden.docx"} {
		b.put(chatHome+"/in/"+n, "x")
	}
	res, _, bad, _ := b.convert(`{"path": "in/*.docx", "save_as": "out/*.txt"}`)
	if want, got := names(inChat, ".txt"), there(chatHome+"/out"); bad || !slices.Equal(got, want) || strings.Contains(res, "Not made") {
		t.Errorf("%q, not %q: %s", got, want, res)
	}
	b.answer = "once"
	res, _, bad, asked := b.convert(`{"path": "~/Documents/Offers/*.docx", "save_as": "~/Documents/Words/*.txt"}`)
	if want, got := names(past, ".txt"), there("Documents/Words"); bad || len(asked) != 1 || !slices.Equal(got, want) {
		t.Errorf("%q, not %q, asked %d times: %s", got, want, len(asked), res)
	}
	// One that can't be made is told with the others, whether its name says so, its kind or what's in it.
	b.put(chatHome+"/in/broken.docx", "PK\x03\x04 and no more")
	b.put(chatHome+"/in/things.zip", "PK\x03\x04")
	b.put(chatHome+"/in/plan.pages", "x")
	b.put(chatHome+"/in/CLAUDE.docx", doc)
	res, line, bad, _ := b.convert(`{"path": "in/*", "save_as": "all/*.md"}`)
	if got := there(chatHome + "/all"); bad || len(got) != len(inChat) || !strings.HasSuffix(line, " (4 couldn't be made)") {
		t.Errorf("%d made: %s | %s", len(got), res, line)
	}
	for _, want := range []string{" Not made, 4: ", "`in/things.zip` isn't a picture, a sound, a video or a document", "`in/plan.pages` is a Pages file, which only Pages reads", "`CLAUDE.docx`: `all/CLAUDE.md` wasn't made: ", "`in/broken.docx` can't be read"} {
		if !strings.Contains(res, want) {
			t.Errorf("no %q in %s", want, res)
		}
	}
	if strings.Contains(res, "`things.zip`: ") {
		t.Errorf("a file is named twice: %s", res)
	}
	// None of them at all is the first one's reason.
	if res, _, bad, _ := b.convert(`{"path": "in/*.pages", "save_as": "x/*.txt"}`); !bad || !strings.HasPrefix(res, "`in/plan.pages` is a Pages file") {
		t.Errorf("%s", res)
	}
	// One file, with only the format said, or a name with a question mark in it beside one like it.
	b.put(chatHome+"/Why?.docx", doc)
	b.put(chatHome+"/Whys.docx", doc)
	if res, _, bad, _ := b.convert(`{"path": "Why?.docx", "save_as": "txt"}`); bad || !strings.HasPrefix(res, "Made `Why-.txt` in this chat's folder: text, 1 line") {
		t.Errorf("%s", res)
	}
	if res, _, bad, _ := b.convert(`{"path": "Offer*.docx", "join": ["Whys.docx"], "save_as": "x.txt"}`); !bad || !strings.Contains(res, "Nothing matches") {
		t.Errorf("%s", res)
	}
	if res, _, bad, _ := b.convert(`{"path": "Whys*.docx", "save_as": "one of/*.txt"}`); bad || !strings.HasPrefix(res, "Made `one of/Whys.txt`") {
		t.Errorf("%s", res)
	}
	if res, _, bad, _ := b.convert(`{"path": "in/50% off.docx", "join": ["Whys.docx"], "save_as": "*.txt"}`); bad || !strings.HasPrefix(res, "Made `50- off.txt`") {
		t.Errorf("%s", res)
	}
	// A name gets no longer than one can be, with what stands around the star.
	ts := b.ts
	if got := ts.namedAfter("scans/copy of *, small.jpg", long+".png"); utf8.RuneCountInString(filepath.Base(got)) != 100 || !strings.HasPrefix(got, "scans/copy of long") || !strings.HasSuffix(got, ", small.jpg") {
		t.Errorf("%q", got)
	}
	if got := filepath.Base(ts.namedAfter("~/Documents/Words/a copy of *, made small.jpg", wide+".png")); newName(got) != "" || !utf8.ValidString(got) || !strings.HasSuffix(got, "📄, made small.jpg") {
		t.Errorf("%q", got)
	}
	if got := ts.namedAfter("*.jpg", "~~.png"); got != "file.jpg" {
		t.Errorf("%q", got)
	}
}
