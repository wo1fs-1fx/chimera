package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What one page of a site keeps is there on its next: whoever signs in gets in, the cart holds what was put in, and a game
// begun again knows its best. Reload in the chat begins with nothing. A page from elsewhere that a link leads to can't read it,
// and a page that uses the name of its window finds that as it left it.
func TestASiteKeepsWhatItsPagesSave(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	out := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>Elsewhere</title><script>parent.postMessage({ say: "elsewhere: " + name }, "*"); addEventListener("message", (e) => { if (e.data === "back") history.back(); });</script>`))
	}))
	t.Cleanup(out.Close)
	elsewhere := strings.Replace(out.URL, "127.0.0.1", "localhost", 1)
	a, srv, sess, folder := chatServer(t)
	const head, act = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Mugs</title>`, `addEventListener("message", (e) => { const b = document.getElementById(e.data); if (b) b.click(); });`
	for name, text := range map[string]string{
		"index.html": head + `<script>if (!localStorage.getItem("user")) location.href = "login.html";</script></head><body><button id="add">Add to cart</button><a id="cart" href="cart.html">Cart</a>
<script>var name = "Alex"; const cart = JSON.parse(localStorage.getItem("cart") || "[]");
document.getElementById("add").onclick = () => { cart.push("Blue mug"); localStorage.setItem("cart", JSON.stringify(cart)); say(); };
const say = () => parent.postMessage({ say: name + "'s shop, " + cart.length + " in the cart" }, "*"); ` + act + ` say();</script></body></html>`,
		"login.html": head + `</head><body><button id="in">Sign in</button><script>document.getElementById("in").onclick = () => { localStorage.setItem("user", "Alex"); location.href = "index.html"; }; ` + act + ` parent.postMessage({ say: "sign in" }, "*");</script></body></html>`,
		"cart.html": head + `</head><body><p id="p"></p><a id="out" href="` + elsewhere + `/">Our maker</a><button id="again">Again</button>
<script>const cart = JSON.parse(localStorage.getItem("cart") || "[]"); document.getElementById("p").textContent = cart.length ? cart.join(", ") : "Your cart is empty.";
document.getElementById("again").onclick = () => location.reload(); ` + act + ` parent.postMessage({ say: "cart: " + document.getElementById("p").textContent }, "*");</script></body></html>`,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Folder = folder
		s.Messages = []SessionMessage{{Role: "user", Content: "a shop"}, {Role: "assistant", Content: "It's there.", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "index.html", Sum: "x", Result: "Saved."}}}}}}
	}); err != nil {
		t.Fatal(err)
	}
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true; window.told = []; addEventListener("message", (e) => { if (e.data && e.data.say) told.push(e.data.say); }); 1`)
	p.press(`.modes [data-view="chat"]`)
	p.eval(`openSession("` + sess.ID + `").then(() => { for (const b of document.querySelectorAll('#messages [data-code-act="preview"]')) if (!b.closest(".previewing")) b.click(); return 1; })`)
	n := 0
	next := func(press, want string) string {
		t.Helper()
		if press != "" {
			p.eval(`document.querySelector("#messages .preview iframe").contentWindow.postMessage("` + press + `", "*"); 1`)
		}
		p.untilTrue(`told.length > `+jsArg(n), "answering to "+press)
		got := p.eval(`told[` + jsArg(n) + `]`)
		if n++; !strings.HasPrefix(got, want) {
			t.Fatalf("after %q: %q, want %q; all it told: %s", press, got, want, p.eval(`told.join(" > ")`))
		}
		return got
	}
	next("", "sign in")
	next("in", "Alex's shop, 0 in the cart")
	next("add", "Alex's shop, 1 in the cart")
	next("cart", "cart: Blue mug")
	next("again", "cart: Blue mug")
	key := strings.Split(p.eval(`document.querySelector("#messages .preview-bar a.btn").pathname`), "/")[2]
	if got := next("out", "elsewhere: "); strings.Contains(got, "mug") || strings.Contains(got, "user") || strings.Contains(got, key) {
		t.Errorf("a page from elsewhere reads what was kept, or where: %.300s", got)
	}
	next("back", "cart: Blue mug")
	p.eval(`document.querySelector('#messages [data-code-act="reload"]').click(); 1`)
	next("", "sign in")
	if errs := p.errors(); errs != "" {
		t.Errorf("the page's own errors: %s", errs)
	}
	// And its model isn't told of an empty cart.
	got, _, _ := toolCall(t, &toolSet{app: a, folder: folder, set: toolSetVersion}, "check_page", `{"path":"index.html","steps":[{"click":"Sign in"},{"click":"Add to cart"},{"click":"Cart"}]}`)
	if !strings.Contains(got, "Blue mug") || strings.Contains(got, "Your cart is empty") {
		t.Errorf("check_page: %.900s", got)
	}
}
