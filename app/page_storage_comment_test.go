package main

import (
	"strings"
	"testing"
)

// What a comment says of <head>, <html> or <script> isn't one: a script of Chimera's goes in after the page's real head, where it
// runs, and not into the comment.
func TestACommentIsntThePagesHead(t *testing.T) {
	const script = "<script>/* Chimera's */</script>"
	for page, before := range map[string]string{
		"<!doctype html>\n<!-- Styles are in the <head>, the script is at the end. -->\n<html lang=\"en\"><head><title>Habits</title></head><body></body></html>": "<title>Habits",
		"<!doctype html>\n<!-- goes into <html> as it is -->\n<title>Habits</title>\n<p>One</p>":                                                                  "\n<!-- goes",
		"<!DOCTYPE html>\n<!-- no <script src> to load -->\n<html><head><title>Habits</title></head></html>":                                                      "<title>Habits",
		"<!--\n<head>\n--><!-- <head> --><!DOCTYPE html><html><head data-x=\"1\"><title>Habits</title>":                                                           "<title>Habits",
	} {
		got := firstInHead(page, script)
		at := strings.Index(got, script)
		if at < 0 || got[:at]+got[at+len(script):] != page || !strings.HasPrefix(got[at+len(script):], before) {
			t.Errorf("%q gets it so: %q", page, got)
		}
	}
	if got := withStorage("<!doctype html>\n<!-- all in the <head> -->\n<html><head><script>localStorage.a = 1;</script></head></html>"); strings.Index(got, pageStorageJS) < strings.Index(got, "<html><head>") {
		t.Error("the page's own script runs without somewhere to keep things")
	}
}
