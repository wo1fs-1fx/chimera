package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A page that goes on to another beside it, or loads itself again, as it opens: an intro shown once, a sign-in, a place in the
// page. The play and the round follow it there, check_site says so, and none of them waits for its end in vain.
func TestAPageThatGoesOnAsItOpensIsFollowed(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(first, words string) string {
		return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Bakery</title>
<script>` + first + `</script></head>
<body><h1>` + words + `</h1><p id="p">Open 7 to 5</p><button id="b">Order</button>
<script>document.getElementById("b").onclick = () => { document.getElementById("p").textContent = "Ordered"; };</script></body></html>`
	}
	folder := t.TempDir()
	pages := map[string]string{
		"index.html": page(`try { if (!sessionStorage.getItem("seen")) location.replace("intro.html"); } catch (e) {}`, "Bakery"),
		"intro.html": page(``, "Fresh every morning"),
		"place.html": page(`if (!location.hash) { location.hash = "home"; location.reload(); }`, "Our place"),
	}
	for name, text := range pages {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"index.html", "place.html"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if pc := playPage(context.Background(), pages[name], folder, false); !pc.OK {
				t.Errorf("the play: %v %s", pc.Problems, pc.Why)
			}
			if r := triedAlone(triedPage{html: pages[name], rel: name, folder: folder}); r.Why != "" || len(r.Faults) > 0 || r.used() == 0 {
				t.Errorf("the round, %d used: %s", r.used(), faultsSaid(r))
			}
		})
	}
	t.Run("check_site", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
		defer cancel()
		s := walkSite(ctx, folder, []string{"index.html", "intro.html", "place.html"}, false, nil)
		if want := []string{"`index.html`: it goes on to `intro.html` by itself as it opens"}; s.Why != "" || !slices.Equal(s.Short, want) {
			t.Errorf("%q %q, want %q", s.Why, s.Short, want)
		}
		for _, f := range s.Faults {
			if f.Page == "index.html" && strings.Contains(f.Say, "loading") {
				t.Errorf("%s: %s", f.Page, f.Say)
			}
		}
	})
}
