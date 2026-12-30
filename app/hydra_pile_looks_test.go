package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Answers that stand with another mail than their own are named for whoever reads them. A model sees some of them from the first to
// the last, and what it doubts is looked at once more.
func TestAnswersWithTheWrongThingAreTold(t *testing.T) {
	for _, c := range []struct{ first, second, note string }{
		{"1: YES\n2: YES\n3: ?", "", ""},
		{"I can't say.", "", ""},
		{"1: YES\n4: NO", "1: YES", ""}, // the second look clears it
		{"1: YES\n**14**: NO", "1: NO", "The answer to Mail 30 seems to be about another mail: look at it first, and at those around it."},
		{"3: NO\n4: NO\n5: NO\n99: NO", "1: NO\n2: NO\n3: ?", "Answers may stand with the wrong mails: 5 and 7 seem to be about others. Look at these first, and at those around them."},
	} {
		_, a, by := pileNet(t, "Studio", "Laptop")
		var mu sync.Mutex
		var asked []string
		for _, o := range by {
			o.says = func(q pileAsked) string {
				if q.kind != "look" {
					return ""
				}
				mu.Lock()
				defer mu.Unlock()
				asked = append(asked, q.msgs[0].Content)
				return map[bool]string{true: c.first, false: c.second}[len(asked) == 1]
			}
		}
		gen := alikeSends(t, a, chatReq{Message: pileMails(30)})
		s, r := hydraDone(t, a, gen.sessionID)
		if m := s.Messages[1]; r.State != "done" || m.Note != c.note || c.note != "" && !strings.Contains(r.Says, c.note) {
			t.Errorf("%q, %q: %s, the note is %q, not %q, and the block says %q", c.first, c.second, r.State, m.Note, c.note, r.Says)
		}
		if want := map[bool]int{true: 1, false: 2}[c.second == ""]; len(asked) != want {
			t.Fatalf("%q: %d looks, not %d", c.first, len(asked), want)
		}
		if !strings.Contains(asked[0], "Somebody had the same job done for 30 mails.") || strings.Count(asked[0], "\nANSWER: ") != 14 || !strings.Contains(asked[0], "1.\nMAIL: ") || strings.Index(asked[0], fmt.Sprint("14.\nMAIL: ")) < 0 {
			t.Errorf("it was asked: %s", asked[0])
		}
	}
}
