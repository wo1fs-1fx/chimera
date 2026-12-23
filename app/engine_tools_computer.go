package main

// computer (tool set 13): open a file, an app or a link, the clipboard, a screenshot, a message, a reminder, and
// how the disk, memory and battery are.

import "context"

// computerReady: until it's built, new chats start without it (deskCan).
var computerReady = false

func (ts *toolSet) computerTool(ctx context.Context, a toolArgs) (string, string, bool) {
	return notBuilt("computer")
}
