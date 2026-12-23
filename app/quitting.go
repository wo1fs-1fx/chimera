package main

// Quitting waits for what this computer still owes to others, and for no longer than that.

import "time"

// freeSoon lets go of the models that lending used, if the person wants that, and goes on meanwhile.
func (n *Node) freeSoon() {
	n.mu.Lock()
	n.freeing++
	n.mu.Unlock()
	go func() {
		n.freeMemory()
		n.mu.Lock()
		n.freeing--
		n.mu.Unlock()
	}()
}

// waitGivenBack waits until the steps that ran here for the network have been handed back to it and the
// models they used are let go of, at most this long: with nothing under way, not at all.
func (n *Node) waitGivenBack(most time.Duration) {
	for end := time.Now().Add(most); ; time.Sleep(20 * time.Millisecond) {
		n.mu.Lock()
		left := len(n.running) + n.freeing
		n.mu.Unlock()
		if left == 0 || time.Now().After(end) {
			return
		}
	}
}
