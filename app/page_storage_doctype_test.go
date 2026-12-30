package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// A page whose doctype comes after a comment or a byte order mark is laid out by the same rules with Chimera's script in it as
// without: the script goes in after the doctype.
func TestAPageKeepsTheRulesOfItsDoctype(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const body = "<title>Prices</title>\n<p>All in dollars</p><table><tr><td id=\"cell\">12</td></tr></table>\n"
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	p := openPage(t, srv.URL)
	for what, page := range map[string]string{
		"the doctype first":                    "<!DOCTYPE html>\n" + body,
		"a comment first":                      "<!-- prices.html -->\n<!DOCTYPE html>\n" + body,
		"a byte order mark first":              "\ufeff<!DOCTYPE html>\n" + body,
		"a comment first that names <script>":  "<!-- No <script src> to load -->\n<!DOCTYPE html>\n<html><head>" + body + "</html>",
		"a mark, a comment and then a doctype": "\ufeff<!-- prices.html -->\n<!DOCTYPE html>\n" + body,
	} {
		if got := withStorage(page); strings.Replace(got, "<script>"+pageStorageJS+"</script>", "", 1) != page || strings.HasPrefix(page, "\ufeff") != strings.HasPrefix(got, "\ufeff") {
			t.Errorf("%s: more of it has changed: %.80q", what, got)
		}
		u := srv.URL + "/preview/" + a.previews.add(page, "") + "/"
		p.call("Page.navigate", map[string]any{"url": u})
		p.untilTrue(`location.href === `+jsArg(u)+` && document.readyState === "complete" && !!document.getElementById("cell")`, "open: "+what)
		if got := p.eval(`document.compatMode + " " + (localStorage.length === 0)`); got != "CSS1Compat true" {
			t.Errorf("%s: %s", what, got)
		}
	}
}
