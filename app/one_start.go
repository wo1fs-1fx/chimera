package main

// One message at a time starts in a chat. Two windows may send in the same chat at the same moment (the
// Mac's and a phone's, say). Each start reads the chat, adds its message and saves it, so both used to be
// told yes: two replies on their way, and one message saved over the other.

import "errors"

// oneStart says whether a message, or a long task, is the only one being started in a chat now, and gives
// what ends its turn, once it's saved. It never waits: the other one is refused (startedMeanwhile) before it
// has done anything, and its window keeps the words.
func (g *GenManager) oneStart(chat string) (done func(), mine bool) {
	if chat == "" { // a new chat, which no other window has yet
		return func() {}, true
	}
	if _, taken := g.starts.LoadOrStore(chat, true); taken {
		return func() {}, false
	}
	return func() { g.starts.Delete(chat) }, true
}

// startedMeanwhile is why the other one is refused, in the chat as it reads now.
func startedMeanwhile(sess *Session) error {
	if briefOn(sess) { // the first may wait a good while for the visual memory
		return errBriefBusy
	}
	return errors.New("a reply is still being written in this chat")
}
