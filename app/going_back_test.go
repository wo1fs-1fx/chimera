package main

// A person can go back to 1.2.0 with everything they did here, and come forward again: what's kept is written so that
// 1.2.0 can go on with it. 1.2.0 leaves out what it doesn't know when it saves a file again.

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// 1.2.0 knows tool sets up to 12 and refuses every call of one it doesn't, so a chat begun on set 13 says 12 in its
// file, and is on set 13 again here, also when 1.2.0 saved it in between.
func TestAChatOnTheNewestToolsGoesOnInTheVersionBefore(t *testing.T) {
	st := NewSessionStore(t.TempDir())
	spec := EngineSpec{ID: "plain-1", Name: "Plain One"}
	card := []ToolCard{{ID: "paint_box", Def: `{"type":"function","function":{"name":"paint_box","description":"Paint <b>& more</b>."}}`}}
	kit := func(set int, short bool) toolKit {
		if set < toolSetDesk {
			return toolKit{set: set}
		}
		return toolKit{set: set, short: short, names: []string{"list_files", "read_file", "search_files"}, cards: card}
	}
	for _, c := range []struct {
		what  string
		k     toolKit
		saved int
	}{{"set 13", kit(toolSetDesk, false), 12}, {"set 13 in the short wording", kit(toolSetDesk, true), 12}, {"set 12", kit(toolSetSite, false), 12}, {"set 1", kit(toolSetRead, false), 1}} {
		sess := st.New()
		sess.Start = &ChatStart{Version: noteVersion, Engine: spec.ID, Note: spec.noteFor(c.k, true, "", nil, ""), Tools: c.k.set, Short: c.k.short, ToolNames: c.k.names, Cards: c.k.cards}
		if err := st.Save(sess); err != nil {
			t.Fatal(err)
		}
		read := func() (map[string]any, map[string]any) {
			var file map[string]any
			b, _ := os.ReadFile(st.path(sess.ID))
			if err := json.Unmarshal(b, &file); err != nil {
				t.Fatal(err)
			}
			return file, file["start"].(map[string]any)
		}
		file, start := read()
		if start["tools"] != float64(c.saved) {
			t.Errorf("%s: 1.2.0 would read set %v", c.what, start["tools"])
		}
		if _, own := start["tool_set"]; own != (c.k.set > toolSetSite) {
			t.Errorf("%s: its own set beside it: %v", c.what, start["tool_set"])
		}
		if got, err := st.Get(sess.ID); err != nil || !reflect.DeepEqual(kitOf(got.Start), c.k) || got.Start.Note != sess.Start.Note {
			t.Errorf("%s: read back as %+v (%v)", c.what, kitOf(got.Start), err)
		}
		// 1.2.0 saves the chat: a rename, a message.
		for _, k := range []string{"tool_set", "short", "tool_names", "cards"} {
			delete(start, k)
		}
		b, _ := json.Marshal(file)
		if err := os.WriteFile(st.path(sess.ID), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := st.Get(sess.ID); err != nil || got.Start.Tools != c.k.set || got.Start.Short != c.k.short {
			t.Errorf("%s: after 1.2.0 saved it, it's on set %d, short %v (%v)", c.what, got.Start.Tools, got.Start.Short, err)
		}
	}
	// An engine whose chats have no note of Chimera's says nothing of the kind.
	var plain ChatStart
	if err := json.Unmarshal([]byte(`{"version":2,"engine":"plain-1","tools":12}`), &plain); err != nil || plain.Tools != toolSetSite {
		t.Errorf("a chat of 1.2.0's with no note: set %d (%v)", plain.Tools, err)
	}
}
