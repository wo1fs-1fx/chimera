package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A site that shows another of its pages in a frame hears nothing from the stand-in there: a message it doesn't know can break
// what it listens for, and it's called broken though it's fine.
func TestASiteHearsNothingFromAPageInItsFrame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const site = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Arcade</title></head>
<body><h1>Arcade</h1><p id="score">No score yet</p><button id="again">New round</button><iframe id="game" src="game.html" width="340" height="200" title="The game"></iframe>
<script>
addEventListener("message", (e) => { const m = JSON.parse(e.data); if (m.type === "score") document.getElementById("score").textContent = "Score: " + m.value; });
document.getElementById("again").onclick = () => { document.getElementById("score").textContent = "Ready"; document.getElementById("game").contentWindow.postMessage("again", "*"); };
</script></body></html>`
	const game = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Game</title></head><body><button id="hit">Hit</button><b id="best"></b>
<script>
let n = 0, best = Number(localStorage.getItem("best") || 0);
const show = () => { document.getElementById("best").textContent = "Best " + best; localStorage.setItem("best", best); parent.postMessage(JSON.stringify({ type: "score", value: n }), "*"); };
document.getElementById("hit").onclick = () => { n++; best = Math.max(best, n); show(); };
addEventListener("message", (e) => { if (e.data === "again") { n = 0; show(); } });
show();
</script></body></html>`
	folder := t.TempDir()
	for name, text := range map[string]string{"index.html": site, "game.html": game} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("the round", func(t *testing.T) {
		t.Parallel()
		if r := triedAlone(triedPage{html: site, rel: "index.html", folder: folder}); len(r.Faults) > 0 || r.Why != "" {
			t.Errorf("%s", faultsSaid(r))
		}
	})
	t.Run("the play", func(t *testing.T) {
		t.Parallel()
		if pc := playPage(context.Background(), site, folder, false); !pc.OK {
			t.Errorf("%v %s", pc.Problems, pc.Why)
		}
	})
	t.Run("check_page", func(t *testing.T) {
		t.Parallel()
		ts := &toolSet{app: NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1"), folder: folder, set: toolSetVersion}
		if got, _, _ := toolCall(t, ts, "check_page", `{"path":"index.html"}`); !strings.Contains(got, "No script errors") {
			t.Errorf("%.900s", got)
		}
	})
}
