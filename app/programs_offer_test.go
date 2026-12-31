package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Which messages have the page offer to work in Blender: what's to be made there, and no question about it.
func TestWorkingInBlenderIsOffered(t *testing.T) {
	a, _ := engineApp(t, nil)
	mux := http.NewServeMux()
	a.ollamaToolRoutes(mux)
	for text, want := range map[string]string{"Build a harbor in blender with sail boats and a crowd": "blender", "add a chair to my Blender scene": "blender", "Baue einen Hafen in Blender": "blender",
		"how do I add a material in blender": "", "write a blender script that scatters rocks": "", "a low-poly tractor as a GLB for Blender": "", "a picture of fruit in a blender": "", "model a house in unreal": "", "a harbor": ""} {
		w := httptest.NewRecorder()
		b, _ := json.Marshal(map[string]any{"text": text})
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/tools/suggest", bytes.NewReader(b)))
		var got struct{ Program string }
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Program != want {
			t.Errorf("%q: %s", text, w.Body)
		}
	}
}

// The chip itself: when it's there, what it switches on, and that a no is one.
func TestThePageOffersToWorkInBlender(t *testing.T) { pageAgrees(t, "web_programs_offer_test.js", nil) }
