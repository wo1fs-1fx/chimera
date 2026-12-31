package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// barsPDF is a page with a made-up bar chart as a program draws one: the bars, a figure over each at its own height, the
// names under them, and the scale.
func barsPDF() []byte {
	var b strings.Builder
	b.WriteString("0.2 0.4 0.8 rg\n")
	cells := []pdfCell{{x: 60, y: 730, text: "Rides a day at Acme Park"}}
	for i, bar := range []struct {
		name string
		n    int
	}{{"Swing", 310}, {"Wheel", 845}, {"Slide", 120}, {"Boat", 560}, {"Train", 705}} {
		x, h := 90+90*i, bar.n/2
		fmt.Fprintf(&b, "%d 200 50 %d re f\n", x, h)
		cells = append(cells, pdfCell{x: float64(x + 10), y: float64(206 + h), text: fmt.Sprint(bar.n)}, pdfCell{x: float64(x + 8), y: 180, text: bar.name})
	}
	for i := 0; i <= 4; i++ {
		cells = append(cells, pdfCell{x: 50, y: float64(215 + 87*i), text: fmt.Sprint(i * 200)})
	}
	return pdfOf(b.String() + "0 g\n" + drawnCells(false, cells...))
}

// A chart's page comes as a heap of figures and names. read_file says so where the page begins and at its end, and sends the
// model to look at the page before it gives one of them. A page of writing, and a table whose rows are whole, come as ever.
func TestAPDFsChartIsLookedAt(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	pdfHelperIn(t, data)
	words := pdfOf(drawnCells(false, append(linesAt(60, 730, 16, "The park opened in 1987 and had 41,200 visitors in its first summer.", "Since 2004 it's run by Acme, which put 3 million into new rides."),
		linesAt(60, 640, 16, "Swing 310 rides", "Wheel 845 rides", "Slide 120 rides", "Boat 560 rides", "Train 705 rides")...)...))
	for name, b := range map[string][]byte{"chart.pdf": barsPDF(), "words.pdf": words} {
		if err := os.WriteFile(filepath.Join(folder, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &App{dataDir: data}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, sees: true}
	res, _, bad := toolCall(t, ts, "read_file", `{"path":"chart.pdf"}`)
	if bad || !strings.Contains(res, "\n--- page 1 of 1, laid out like a chart: its figures stand apart from what they mean ---\n") || !strings.Contains(res, "845") || !strings.Contains(res, "Wheel") ||
		!strings.HasSuffix(res, "\n[Chimera: Page 1 is laid out like a chart: here its figures stand apart from what they mean, so these words don't tell which figure belongs to what. "+
			"Before you give a figure from it, look at it: call look_at with this path and its page.]") {
		t.Errorf("a chart:\n%s", res)
	}
	for _, ts := range []*toolSet{{app: a, folder: folder, set: toolSetVersion, short: true, names: []string{"read_file"}}, {app: a, folder: folder, set: toolSetVersion, noLook: noLookWhy}} {
		if res, _, _ := toolCall(t, ts, "read_file", `{"path":"chart.pdf"}`); strings.Contains(res, "look_at") || !strings.HasSuffix(res, "and say that you couldn't look at the page.]") {
			t.Errorf("with nothing to look with:\n%s", res)
		}
	}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path":"words.pdf"}`); bad || strings.Contains(res, "chart") || strings.Contains(res, "[Chimera") || !strings.Contains(res, "\n--- page 1 of 1 ---\n") || !strings.Contains(res, "Wheel 845 rides") {
		t.Errorf("writing and a list:\n%s", res)
	}
}

func TestWhichPagesAreLikeAChart(t *testing.T) {
	long := strings.Repeat("The park is open from May to October, and on fine days in the winter as well.\n", 12)
	for name, c := range map[string]struct {
		text string
		like bool
	}{
		"bars":                         {"Rides a day\n845\n705\n560\n310\n120\nSwing\nWheel\nSlide\nBoat\nTrain", true},
		"figures with their units":     {"Memory\n25 GB\n61 GB\n113 GB\n4 bits\n8 bits\n+80%\n21 to 47 min\nWhat each one takes", true},
		"rows of grades":               {"Round one\nA\n4.1 5 5 4 4\nB\n3.9 5 4 4 3\nC\n3.8 5 4 3 3\nD\n2.0 3 2 1 1", true},
		"words in pieces":              {"Th\nis\non\ne i\ns f\nas\nter: 4 a\nt o\nnc\ne, not 1\nin\na r\now, 160 to\ngeth\ner\nfo\nr a\nll", true},
		"a chart beside much writing":  {long + "845\n705\n560\n310\n120\n95\n60\n400\n210", true},
		"writing":                      {long, false},
		"writing with its page number": {long + "12", false},
		"lines that are counted":       {strings.Join([]string{"1", "The court finds that the park was closed on that day in winter.", "2", "Nobody had said so to the visitors who came by train.", "3", "They are given back what they paid.", "4", "So ordered.", "5", "6", "7", "8", "9"}, "\n"), false},
		"a list that's counted":        {"1.\nOpen the gate\n2.\nTurn on the lights\n3.\nStart the wheel\n4.\nCall the first guests\n5.\nWave", false},
		"a table by its rows":          {"Ride Day Week\nSwing 310 2,170\nWheel 845 5,915\nSlide 120 840\nBoat 560 3,920\nTrain 705 4,935", false},
		"what goes into a cake":        {"3 eggs\n200 g flour\n2 lemons\n1 pinch of salt\n120 g sugar\n1 cup milk", false},
		"names alone":                  {"Swing\nWheel\nSlide\nBoat\nTrain\nTower\nCarousel", false},
		"a letter's head":              {"Acme Park\n12 Mill Road\nMaple Hill\nMay 3, 2026\nDear Alex,\nthank you for your letter of last week, which we were glad to read.\nYours,\nSam", false},
		"nothing":                      {"", false},
	} {
		if got := chartLike(c.text); got != c.like {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := (&toolSet{set: toolSetVersion, sees: true}).chartWords([]int{3, 9, 10}); !strings.HasPrefix(got, "\n[Chimera: Pages 3, 9 and 10 are laid out like a chart: here their figures stand apart from what they mean, ") ||
		!strings.HasSuffix(got, "Before you give a figure from one of them, look at that page: call look_at with this path and its page.]") {
		t.Errorf("several: %s", got)
	}
}
