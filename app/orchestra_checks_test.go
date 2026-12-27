package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// orchFolder is a chat's folder with these files.
func orchFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := t.TempDir()
	for name, words := range files {
		p := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// orchWAV is a sound of so many seconds.
func orchWAV(secs int) string {
	const rate = 8000
	var b bytes.Buffer
	n := uint32(rate * secs * 2)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, 36+n)
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, n)
	b.Write(make([]byte, n))
	return b.String()
}

func orchPNG(t *testing.T, w, h int) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{200, 80, 40, 255}), image.Point{}, draw.Src)
	return string(pngOf(t, img))
}

// Every check of a file finds what it's for: right, wrong with a reason one can act on, or that it can't be told here.
func TestChecksReadWhatWasMade(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	folder := orchFolder(t, map[string]string{
		"notes.md":     "# Otter Bay\n\nThe pier – built in 1952 – has “two” lamps.\nSee https://example.org/pier/ and https://www.example.org/pier, or (https://example.org/lamps?x=1).\n",
		"page.html":    "<title>x</title><style>p{color:red}</style><h1>Otter &amp; Oar</h1><!-- not here --><p>Four words are here</p><script>let a=1</script>",
		"empty.md":     "",
		"data.json":    `{"boats": [{"Name": "Tern", "length m": 7}]}`,
		"broken.json":  `{"boats": [`,
		"boats.csv":    "name;length\nTern;7\nGull;9\n",
		"ragged.csv":   "name,length\nTern,7,8\n",
		"wide.png":     orchPNG(t, 900, 20),
		"half.png":     orchPNG(t, 900, 20)[:200],
		"box.glb":      string(boxGLB(t, 8, false)),
		"cut.glb":      string(boxGLB(t, 8, false)[:90]),
		"tune.wav":     orchWAV(3),
		"sub/deep.txt": "deep",
	})
	ts := &toolSet{app: a, engine: "Lead", folder: folder, set: toolSetVersion}
	asked := ""
	see := ts.tester(func(_ context.Context, file, ask string) (string, string) {
		asked = file + ": " + ask
		return map[string][2]string{"wide.png": {"**Yes**, it's orange.", ""}, "box.glb": {"No. It's a sphere.", ""}, "page.html": {"It shows a heading.", ""}, "half.png": {"", "it's busy"}}[file][0],
			map[string]string{"half.png": "it's busy"}[file]
	})
	see.answer = "Seven words are in this short answer."
	for _, c := range []struct {
		k     orchCheck
		state string
		why   string
	}{
		{orchCheck{Kind: "has", File: "notes.md", Words: orchList{"otter bay", "the pier - built", `"two" lamps`}}, checkRight, ""},
		{orchCheck{Kind: "has", File: "notes.md", Words: orchList{"1952", "three lamps"}}, checkWrong, `it doesn't have "three lamps"`},
		{orchCheck{Kind: "has", File: "page.html", Words: orchList{"Otter & Oar", "<h1"}}, checkRight, ""},
		{orchCheck{Kind: "lacks", File: "notes.md", Words: orchList{"seagull"}}, checkRight, ""},
		{orchCheck{Kind: "lacks", File: "notes.md", Words: orchList{"seagull", "PIER"}}, checkWrong, `it has "PIER"`},
		{orchCheck{Kind: "length", File: "page.html", Min: 8, Max: 8}, checkRight, ""}, // title, heading and paragraph, without the code
		{orchCheck{Kind: "length", File: "notes.md", Min: 50}, checkWrong, "was to have 50 or more"},
		{orchCheck{Kind: "length", File: "notes.md", Max: 5}, checkWrong, "was to have 5 at most"},
		{orchCheck{Kind: "length", Min: 7, Max: 7}, checkRight, ""}, // the answer's
		{orchCheck{Kind: "links", File: "notes.md", Min: 2}, checkRight, ""},
		{orchCheck{Kind: "links", File: "notes.md", Min: 3}, checkWrong, "it has 2 different links"},
		{orchCheck{Kind: "has", File: "gone.md", Words: orchList{"x"}}, checkWrong, "there's no such file"},
		{orchCheck{Kind: "has", File: "../out.md", Words: orchList{"x"}}, checkWrong, "there's no such file"},
		{orchCheck{Kind: "has", File: "sub/deep.txt", Words: orchList{"Deep"}}, checkRight, ""},
		{orchCheck{Kind: "json", File: "data.json", Words: orchList{"name", "Length M"}}, checkRight, ""},
		{orchCheck{Kind: "json", File: "data.json", Words: orchList{"Tern"}}, checkWrong, `it has no key "Tern"`},
		{orchCheck{Kind: "json", File: "broken.json"}, checkWrong, "it isn't whole JSON"},
		{orchCheck{Kind: "rows", File: "boats.csv", Words: orchList{"Length"}, Min: 2, Max: 2}, checkRight, ""},
		{orchCheck{Kind: "rows", File: "boats.csv", Words: orchList{"crew"}}, checkWrong, `it has no column "crew"`},
		{orchCheck{Kind: "rows", File: "boats.csv", Min: 3}, checkWrong, "it has 2 rows, and was to have 3 or more"},
		{orchCheck{Kind: "rows", File: "ragged.csv"}, checkWrong, "it isn't a whole table"},
		{orchCheck{Kind: "picture", File: "wide.png", Min: 800}, checkRight, ""},
		{orchCheck{Kind: "picture", File: "wide.png", Min: 1000}, checkWrong, "it's 900 pixels wide"},
		{orchCheck{Kind: "picture", File: "half.png"}, checkWrong, "can't be opened as a picture"},
		{orchCheck{Kind: "picture", File: "notes.md"}, checkWrong, "it isn't a picture"},
		{orchCheck{Kind: "model", File: "box.glb"}, checkRight, ""},
		{orchCheck{Kind: "model", File: "cut.glb"}, checkWrong, ""},
		{orchCheck{Kind: "sound", File: "tune.wav", Min: 2, Max: 4}, checkRight, ""},
		{orchCheck{Kind: "sound", File: "tune.wav", Min: 10}, checkWrong, "it has 3 seconds, and was to have 10 or more"},
		{orchCheck{Kind: "sound", File: "wide.png"}, checkWrong, "it isn't a sound"},
		{orchCheck{Kind: "look", File: "wide.png", Ask: "Is it orange?"}, checkRight, ""},
		{orchCheck{Kind: "look", File: "box.glb", Ask: "Is it a box?"}, checkWrong, "It's a sphere."},
		{orchCheck{Kind: "look", File: "page.html", Ask: "Is it red?"}, checkUnknown, "neither yes nor no"},
		{orchCheck{Kind: "look", File: "half.png", Ask: "Is it whole?"}, checkUnknown, "it's busy"},
		{orchCheck{Kind: "smells", File: "wide.png"}, checkUnknown, "knows no check"},
	} {
		got := see.check(context.Background(), []orchCheck{c.k})
		if len(got) != 1 || got[0].State != c.state || !strings.Contains(got[0].Why, c.why) || c.state == checkRight && got[0].Why != "" {
			t.Errorf("%+v: %+v", c.k, got)
		}
	}
	if !strings.HasPrefix(asked, "half.png: Is it whole? Begin your answer with yes or no") {
		t.Errorf("asked %q", asked)
	}
	see.look = nil
	if got := see.check(context.Background(), []orchCheck{{Kind: "look", File: "wide.png", Ask: "Is it?"}}); got[0].State != checkUnknown {
		t.Errorf("with nobody to look: %+v", got)
	}
	if got := see.there([]string{"notes.md", "empty.md", "gone.glb"}); len(got) != 2 || got[0].words() != "`empty.md` (there): it's empty" || got[1].words() != "`gone.glb` (there): there's no such file" {
		t.Errorf("there: %+v", got)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if got := see.check(stopped, []orchCheck{{Kind: "json", File: "broken.json"}}); got[0].State != checkUnknown {
		t.Errorf("stopped: %+v", got)
	}
	list := orchVerdictList([]orchVerdict{{Check: orchCheck{Kind: "json", File: "a.json"}, State: checkRight}, {Check: orchCheck{Kind: "length"}, State: checkUnknown, Why: "no idea"}})
	if list != "\n- `a.json` (json): right\n- length couldn't be checked: no idea" {
		t.Errorf("in words: %q", list)
	}
}

// A page is opened and used, and its errors come with the verdict.
func TestAPageIsCheckedByUsingIt(t *testing.T) {
	folder := stepsFolder(t, map[string]string{
		"sum.html":    `<!doctype html><title>Sum</title><input id="n"><button id="go">Go</button><p id="out">nothing yet</p><script>go.onclick=()=>{out.textContent="It's "+n.value*12+" eggs"}</script>`,
		"broken.html": `<!doctype html><title>Broken</title><p>Hello</p><script>missing.thing()</script>`,
	})
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	c := (&toolSet{app: a, engine: "Lead", folder: folder, set: toolSetVersion}).tester(nil)
	for _, x := range []struct {
		k     orchCheck
		state string
		why   string
	}{
		{orchCheck{Kind: "page", File: "sum.html"}, checkRight, ""},
		{orchCheck{Kind: "page", File: "sum.html", Steps: orchList{"type 12 into #n", "click #go", "read document.querySelector('#out').textContent"}, Words: orchList{"144 eggs"}}, checkRight, ""},
		{orchCheck{Kind: "page", File: "sum.html", Steps: orchList{"type 11 into #n", "click #go"}, Words: orchList{"132 eggs"}}, checkRight, ""}, // what stands on it at the end
		{orchCheck{Kind: "page", File: "sum.html", Steps: orchList{"type 11 into #n", "click #go", "read out.textContent"}, Words: orchList{"144"}}, checkWrong, `after its steps it doesn't show "144"`},
		{orchCheck{Kind: "page", File: "sum.html", Steps: orchList{"click #nowhere"}}, checkWrong, "no errors, but step 1 of 1 couldn't be done"},
		{orchCheck{Kind: "page", File: "sum.html", Steps: orchList{"read nope.value"}}, checkWrong, "step 1, "},
		{orchCheck{Kind: "page", File: "broken.html"}, checkWrong, "missing is not defined"},
	} {
		got := c.check(context.Background(), []orchCheck{x.k})[0]
		if got.State != x.state || !strings.Contains(got.Why, x.why) || x.state == checkRight && got.Why != "" {
			t.Errorf("%+v: %+v", x.k, got)
		}
	}
}

// A script is run to its end, and has to print what it was to.
func TestAScriptIsCheckedByRunningIt(t *testing.T) {
	if !checkSandboxOK() {
		t.Skip("no sandbox here")
	}
	folder := orchFolder(t, map[string]string{
		"tide.py":  "import sys\nprint('Tide on', sys.argv[1])\nprint('```')\nprint('high at 6:10')\n",
		"wrong.py": "print('so far')\nraise ValueError('no such day')\n",
		"quiet.py": "x = 1\n",
	})
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.tools.refreshPython()
	c := (&toolSet{app: a, engine: "Lead", folder: folder, set: toolSetVersion}).tester(nil)
	if got := c.check(context.Background(), []orchCheck{{Kind: "runs", File: "quiet.py"}})[0]; got.State == checkUnknown {
		t.Skip("no Python here: " + got.Why)
	}
	for _, x := range []struct {
		k     orchCheck
		state string
		why   string
	}{
		{orchCheck{Kind: "runs", File: "tide.py", Args: orchList{"Friday"}, Words: orchList{"tide on friday", "6:10"}}, checkRight, ""},
		{orchCheck{Kind: "runs", File: "tide.py", Args: orchList{"Friday"}, Words: orchList{"7:15"}}, checkWrong, `didn't print "7:15"`},
		{orchCheck{Kind: "runs", File: "tide.py"}, checkWrong, "IndexError"},
		{orchCheck{Kind: "runs", File: "wrong.py"}, checkWrong, "no such day"},
		{orchCheck{Kind: "runs", File: "quiet.py", Words: orchList{"anything"}}, checkWrong, `didn't print "anything"`},
	} {
		got := c.check(context.Background(), []orchCheck{x.k})[0]
		if got.State != x.state || !strings.Contains(got.Why, x.why) || x.state == checkRight && got.Why != "" {
			t.Errorf("%+v: %+v", x.k, got)
		}
	}
}
