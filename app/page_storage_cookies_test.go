package main

import (
	"encoding/json"
	"testing"
)

// A page that looks for a cookie as it opens doesn't end there in a chat: it has cookies as it has a storage, and they do what a
// browser's own do.
func TestAPageInAChatHasCookies(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const page = `<!doctype html><html><head><title>Bakery</title></head><body><p id="said"></p><script>
const consent = document.cookie.split("; ").includes("consent=yes");
document.getElementById("said").textContent = consent ? "Welcome back." : "We use cookies.";
document.cookie = "consent=yes; path=/; max-age=31536000; SameSite=Lax";
window.ran = true;
</script></body></html>`
	const deeds = `(() => {
  const said = [], c = (v) => { document.cookie = v; said.push(document.cookie.split("; ").sort().join("; ")); };
  c("theme=dark; path=/"); c("theme=light; path=/"); c("a=1; path=/; expires=" + new Date(Date.now() + 864e5).toUTCString()); c(" spaced = b c ;path=/"); c("eq=x=y=z;path=/"); c("alone; path=/");
  c("a=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/"); c("theme=; Max-Age=0; path=/"); c("eq=1; max-age=60; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/"); c("never=; max-age=-1; path=/");
  return JSON.stringify(said);
})()`
	var got [2][]string
	for i, sandboxed := range []bool{false, true} {
		ask, again := storageRig(t, sandboxed, page)
		if s := ask(`[window.ran, document.getElementById("said").textContent, document.cookie].join("|")`); s != "true|We use cookies.|consent=yes" {
			t.Fatalf("sandboxed %v, opened: %s", sandboxed, s)
		}
		again()
		if s := ask(`[window.ran, document.getElementById("said").textContent].join("|")`); s != "true|Welcome back." {
			t.Errorf("sandboxed %v, loaded again: %s", sandboxed, s)
		}
		if err := json.Unmarshal([]byte(ask(deeds)), &got[i]); err != nil {
			t.Fatal(err)
		}
	}
	for i := range got[0] {
		if got[0][i] != got[1][i] {
			t.Errorf("after deed %d a browser has %q, the stand-in %q", i, got[0][i], got[1][i])
		}
	}
}
