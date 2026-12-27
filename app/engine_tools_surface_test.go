package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Set 16 is set 15 with a word for a thing's material in make_assets, and change_surface. Chats begin with these very bytes
// from the version on that has it.
func TestToolSetSixteen(t *testing.T) {
	if toolSetVersion != toolSetSurface || newChatSet != toolSetSurface {
		t.Fatal("new chats don't get set 16")
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for which, k := range map[string]toolKit{"full": {}, "seeing": {sees: true}, "short": {short: true}} {
		was, is := k, k
		was.set, is.set = toolSetHands, toolSetSurface
		a, b := lines(was.defs()), lines(is.defs())
		if len(b) != len(a)+1 || !slices.Equal(is.list(), append(slices.Clone(was.list()), "change_surface")) {
			t.Fatalf("%s: %d tools, and set 15 has %d", which, len(b), len(a))
		}
		for i := range a {
			x, y := strings.TrimRight(a[i], ",]"), strings.TrimRight(b[i], ",]")
			if name := toolOfDef(a[i]); name != "" && (x != y) != (name == "make_assets" && which != "short") {
				t.Errorf("%s: %s changed: %v", which, name, x != y)
			}
		}
		var defs []deskDef
		if err := json.Unmarshal(is.defs(), &defs); err != nil {
			t.Errorf("%s: %v", which, err)
		}
	}
	region := paperRegion
	defer func() { paperRegion = region }()
	paperRegion = func() string { return "US" }
	s := EngineSpec{Name: "Fake Flash"}
	note := func(set int, sees, short bool) string {
		return s.noteFor(toolKit{set: set, sees: sees, short: short}, true, "FACTS", []string{"- platformer: a game"}, "NOTES")
	}
	for name, c := range map[string][2]string{
		"full definitions":                 {sha(string(engineToolDefsSurface)), "FULL"},
		"seeing definitions":               {sha(string(engineToolDefsSeesSurface)), "SEES"},
		"short definitions":                {sha(string(deskShortDefsSurface)), "SHORT"},
		"full note, 15's and a sentence":   {strings.Replace(strings.Replace(note(toolSetSurface, false, false), surfaceNote, "", 1), toolsSentenceSurface, toolsSentenceHands, 1), note(toolSetHands, false, false)},
		"seeing note, 15's and a sentence": {strings.Replace(strings.Replace(note(toolSetSurface, true, false), surfaceNote, "", 1), toolsSentenceSurface, toolsSentenceHands, 1), note(toolSetHands, true, false)},
		"short note, 15's":                 {note(toolSetSurface, false, true), note(toolSetHands, false, true)},
		// a chat whose computers could make nothing when it began: no word of it
		"a kit without it": {strings.Replace(s.noteFor(toolKit{set: toolSetSurface, names: []string{"list_files"}}, true, "", nil, ""), toolsSentenceSurface, toolsSentenceHands, 1), s.noteFor(toolKit{set: toolSetHands, names: []string{"list_files"}}, true, "", nil, "")},
	} {
		if c[0] != c[1] {
			t.Errorf("set 16's %s changed: %s", name, c[0])
		}
	}
	for _, sees := range []bool{false, true} {
		n := note(toolSetSurface, sees, false)
		if toolSetOfNote(n) != toolSetSurface || noteSees(n) != sees || toolSetOfNote(note(toolSetHands, sees, false)) != toolSetHands {
			t.Errorf("seeing %v: its note reads as set %d", sees, toolSetOfNote(n))
		}
		// Chimera 1.2.0 has saved the chat since, and dropped what it doesn't know.
		var st ChatStart
		b, _ := json.Marshal(map[string]any{"note": n, "tools": toolSetSite})
		if err := json.Unmarshal(b, &st); err != nil || st.Tools != toolSetSurface || st.Short {
			t.Errorf("saved by 1.2.0: set %d, short %v, %v", st.Tools, st.Short, err)
		}
	}
}
