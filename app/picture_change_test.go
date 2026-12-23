package main

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// A change to the picture above by picture-edit: the Head gets the picture and the person's words, and the reply keeps the
// picture's own words with every change, so that a Head that can only draw could go on from there. A child they name stays
// dressed through a change that doesn't mention one, and being undressed is refused before the Head runs.
func TestAChangedPictureKeepsItsWordsAndAChildItsClothes(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	truck := sunsetShot(t, 480, 300)
	o := newPictureAboveOllama(t, true)
	a, _ := pictureApp(t, o.srv.URL)
	seeingHead(t, a.dataDir, editSpec.Head, []string{"image-edit"}, "", false, toyShot(t, 64, 64))
	a.tools.scan()
	chat := func(words string) string {
		s := a.sessions.New()
		sf, err := a.sessions.SaveFile(s.ID, "drawn.png", "image/png", truck)
		if err != nil {
			t.Fatal(err)
		}
		s.Messages = []SessionMessage{{Role: "user", Content: words}, {Role: "assistant", Plugin: "draws", Files: []SessionFile{sf}}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	send := func(id, text string) (asked string, reply SessionMessage) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: id, Message: text})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(id)
		reply = s.Messages[len(s.Messages)-1]
		var sum struct{ Request string }
		json.Unmarshal([]byte(reply.Content), &sum)
		return sum.Request, reply
	}
	const colour, night = "make it look like a watercolour painting", "a watercolour at night, please"
	id := chat("generate a picture of a red pickup truck on a dirt road at sunset")
	asked, reply := send(id, colour)
	if reply.Plugin != editSpec.Head || asked != colour || reply.Drawn != "a red pickup truck on a dirt road at sunset"+changedThen+colour || !strings.Contains(reply.Note, "Changing the picture above.") {
		t.Fatalf("it got %q (%q, note %q), drawn %q", asked, reply.Plugin, reply.Note, reply.Drawn)
	}
	if asked, reply = send(id, night); asked != night || reply.Drawn != "a red pickup truck on a dirt road at sunset"+changedThen+colour+changedThen+night {
		t.Errorf("then it got %q, drawn %q", asked, reply.Drawn)
	}

	id = chat("generate a picture of a boy fishing at a pond")
	dressed := ". Every child in it is " + childDressed
	if asked, _ = send(id, colour); asked != colour+dressed {
		t.Errorf("a picture of a child: %q", asked)
	}
	if asked, _ = send(id, night); asked != night+dressed {
		t.Errorf("and after another change: %q", asked)
	}
	if asked, _ = send(id, "a watercolour with a girl beside him"); asked != "a watercolour with a girl beside him"+dressed {
		t.Errorf("a change that names one: %q", asked)
	}
	if asked, reply = send(id, "a watercolour, shirtless"); asked != "" || reply.Error != childRefusal {
		t.Errorf("undressed: it got %q, %q", asked, reply.Error)
	}

	// Very long chains keep the words they began with.
	gen := &generation{}
	long := strings.Repeat("a long description ", 104)
	if got := pictureChange(gen, colour, long); got != colour || gen.drawn != long {
		t.Errorf("%q, kept %d characters", got, len(gen.drawn))
	}
}
