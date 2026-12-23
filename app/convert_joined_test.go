package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var (
	red   = color.NRGBA{200, 30, 30, 255}
	green = color.NRGBA{30, 160, 60, 255}
)

// shownIn names the pictures of a page made here, in their order, by their colours.
func shownIn(t *testing.T, page string) (out []string) {
	t.Helper()
	for _, m := range regexp.MustCompile(`<img src="data:image/\w+;base64,([^"]+)"`).FindAllStringSubmatch(page, -1) {
		b, err := base64.StdEncoding.DecodeString(m[1])
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		name := "another"
		for n, c := range map[string]color.NRGBA{"red": red, "green": green, "blue": blue} {
			if about(img, img.Bounds().Dx()/2, img.Bounds().Dy()/2, c) {
				name = n
			}
		}
		out = append(out, name)
	}
	return out
}

// Each of the files that are joined keeps its own pictures, links and fences, whatever the others name theirs.
func TestJoinedFilesKeepTheirOwnPictures(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	png := func(c color.NRGBA) string { return string(pngOf(t, block(60, 40, c, c))) }
	b.put(chatHome+"/a/photo.png", png(red))
	b.put(chatHome+"/b/photo.png", png(green))
	b.put(chatHome+"/b/my plan (2).png", png(blue))
	b.put(chatHome+"/a/notes.md", "# One\n\n![A lift](photo.png)\n\nSee [the offer][1].\n\n[1]: https://example.com/one\n\n```\nleft open\n")
	b.put(chatHome+"/b/notes.md", "# Two\n\n![A van](photo.png)\n\n| Shown |\n|---|\n| ![Plan](my%20plan%20%282%29.png) |\n\n![Again][p]\n\nSee [the offer][1].\n\n[1]: https://example.com/two\n[p]: my%20plan%20%282%29.png\n")
	b.put(chatHome+"/c.md", "# Three\n\n![Gone](photo.png)\n")
	res, _, bad, _ := b.convert(`{"path": "a/notes.md", "join": ["b/notes.md", "c.md"], "save_as": "all.html"}`)
	page := b.read(chatHome + "/all.html")
	if got := shownIn(t, page); bad || !slices.Equal(got, []string{"red", "green", "blue", "blue"}) {
		t.Fatalf("%q in it: %s", got, res)
	}
	if !strings.Contains(res, "The picture `photo.png` isn't in it: there's no such file.") {
		t.Errorf("%s", res)
	}
	for _, want := range []string{`<a href="https://example.com/one">`, `<a href="https://example.com/two">`, "<h1>Two</h1>", "<h1>Three</h1>"} {
		if !strings.Contains(page, want) {
			t.Errorf("%s isn't in it", want)
		}
	}
	// Word files number their pictures alike, and a Markdown file may name one as they do.
	b.made(`{"path": "a/notes.md", "save_as": "one.docx"}`, "one.docx")
	b.made(`{"path": "b/notes.md", "save_as": "two.docx"}`, "two.docx")
	b.put(chatHome+"/d.md", "![Not here](picture1.png)\n")
	b.made(`{"path": "one.docx", "join": ["two.docx", "a/notes.md", "d.md"], "save_as": "both.docx"}`, "both.docx")
	b.made(`{"path": "both.docx", "save_as": "both.html"}`, "both.html")
	if got := shownIn(t, b.read(chatHome+"/both.html")); !slices.Equal(got, []string{"red", "green", "blue", "blue", "red"}) {
		t.Errorf("%q in the Word file", got)
	}
	// As Markdown they stay one text, and no mark of ours is in it.
	if md := string(b.made(`{"path": "a/notes.md", "join": ["b/notes.md"], "save_as": "all.md"}`, "all.md")); strings.ContainsRune(md, 0) || !strings.Contains(md, "left open\n\n# Two\n") {
		t.Errorf("%q", md)
	}
	if words := string(b.made(`{"path": "a/notes.md", "join": ["b/notes.md"], "save_as": "all.txt"}`, "all.txt")); strings.ContainsRune(words, 0) || strings.Contains(words, "# Two") || !strings.Contains(words, "Two\n") {
		t.Errorf("%q", words)
	}
}

func TestJoinedPagesKeepTheirOwnPictures(t *testing.T) {
	if runtime.GOOS != "darwin" || chromePath() == "" {
		t.Skip("needs a Mac and a Chrome")
	}
	noFFmpeg(t)
	b := newDeskBench(t)
	b.put(chatHome+"/a/photo.png", string(pngOf(t, block(900, 700, red, red))))
	b.put(chatHome+"/b/photo.png", string(pngOf(t, block(900, 700, green, green))))
	b.put(chatHome+"/a/notes.md", "![A lift](photo.png)\n")
	b.put(chatHome+"/b/notes.md", "![A van](photo.png)\n")
	b.made(`{"path": "a/notes.md", "join": ["b/notes.md"], "save_as": "both.pdf"}`, "both.pdf")
	b.convert(`{"path": "both.pdf", "save_as": "page.png", "width": 400}`)
	for i, want := range []string{"red", "green"} {
		r, g, _, _ := drawnFrom(t, []byte(b.read(chatHome+"/page-"+string(rune('1'+i))+".png"))).At(200, 150).RGBA()
		if got := map[bool]string{true: "red", false: "green"}[r > g]; got != want || r > 0xE000 {
			t.Errorf("page %d shows another picture: %d, %d", i+1, r>>8, g>>8)
		}
	}
}
