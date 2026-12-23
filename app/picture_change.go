package main

import (
	"strings"
	"unicode/utf8"
)

// picture_change.go: the picture above when picture-edit changes it (the Head of the "Changing a picture" row).

const (
	changedThen  = ". Then it was changed: "
	changedWords = 2000 // characters of a picture's words and its changes that are kept
)

// pictureChange is what picture-edit is asked when somebody wants the picture above changed (text), whose own words are
// known (earlier). Those stay on the reply with the change beside them, so that whatever comes next knows what the picture
// shows: a Head that can only draw draws a new one from them, and a child they name stays dressed through every change,
// also through one that doesn't mention a child (one that does is seen to in childSafeInput, whatever Head it goes to).
func pictureChange(gen *generation, text, earlier string) string {
	words := strings.TrimRight(earlier, " .") + changedThen + text
	if utf8.RuneCountInString(words) > changedWords {
		words = earlier
	}
	gen.mu.Lock()
	gen.drawn = words
	gen.mu.Unlock()
	if namesChild(earlier) && !namesChild(text) {
		return strings.TrimRight(text, " .;,") + ". Every child in it is " + childDressed
	}
	return text
}
