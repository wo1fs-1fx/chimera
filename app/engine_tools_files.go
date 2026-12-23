package main

// organize_files (tool set 13): move, copy or rename files and folders, make folders, zip and unzip, and put
// things in the Trash, every change of a call asked for at once.

import "context"

// organizeFilesReady: until it's built, new chats start without it (deskCan).
var organizeFilesReady = false

func (ts *toolSet) organizeFiles(ctx context.Context, a toolArgs) (string, string, bool) {
	return notBuilt("organize_files")
}
