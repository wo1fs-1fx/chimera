package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// The start of an entry that the library's list shows doesn't end in half a letter.
func TestALibraryPreviewEndsAtAWholeLetter(t *testing.T) {
	h := helperTestHub(t)
	h.lib.Entries["one"] = &LibEntry{ID: "one", Kind: "snippet", Title: "Dots", Status: "verified", Content: strings.Repeat("a", 399) + "ééé"}
	rr := httptest.NewRecorder()
	h.handleLibList(rr, httptest.NewRequest("GET", "/v1/library", nil), lender("x", "Laptop", "Sam", midM))
	var got struct{ Entries []LibEntry }
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || len(got.Entries) != 1 {
		t.Fatalf("%v: %s", err, rr.Body)
	}
	if want := strings.Repeat("a", 399) + "…"; got.Entries[0].Content != want {
		t.Errorf("it ends in %q", strings.TrimLeft(got.Entries[0].Content, "a"))
	}
}
