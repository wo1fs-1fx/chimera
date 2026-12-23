package main

import (
	"strings"
	"testing"
	"time"
)

// A few letters take more bytes or fewer in lower case (Ⱥ two and then three, İ two and then one), so a place found
// in a text's lower-case copy isn't the place in the text.

func TestSearchingChatsWithLettersOfAnotherLengthInLowerCase(t *testing.T) {
	st := NewSessionStore(t.TempDir())
	for id, content := range map[string]string{"grows00001": strings.Repeat("Ⱥ", 60) + " okapi", "shrinks001": strings.Repeat("İ", 200) + " zebra, and then some more"} {
		if err := st.Save(&Session{ID: id, Title: "Letters", Updated: time.Now(), Messages: []SessionMessage{{Role: "user", Content: "x"}, {Role: "assistant", Content: content}}}); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]string{"okapi": "Ⱥ okapi", "ZEBRA": "İ zebra, and then some more", "ⱥ okapi": "Ⱥ okapi"} {
		if r := st.Search(q); len(r) != 1 || !strings.HasSuffix(r[0].Snippet, want) {
			t.Errorf("%s: %+v", q, r)
		}
	}
}

// A page like this one stopped Chimera itself: it's read in a goroutine of its own.
func TestAPagesHiddenLettersOfAnotherLengthInLowerCase(t *testing.T) {
	for _, l := range []string{"Ⱥ", "İ", "K", "x"} {
		if got := strings.Join(strings.Fields(dropHidden(`<p>Before <SPAN style="font-size:0">`+strings.Repeat(l, 40)+`</SPAN> after</p>`)), " "); got != "<p>Before after</p>" {
			t.Errorf("%s: %s", l, got)
		}
	}
}
