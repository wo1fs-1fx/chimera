package main

// run_command (tool set 13): a command line, run in a folder the person allowed.

import "context"

// runCommandReady: until it's built, new chats start without it (deskCan).
var runCommandReady = false

func (ts *toolSet) runCommand(ctx context.Context, a toolArgs) (string, string, bool) {
	return notBuilt("run_command")
}
