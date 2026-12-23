package main

// download_file (tool set 13): what's at a link, saved into the chat's folder.

import "context"

// downloadFileReady: until it's built, new chats start without it (deskCan).
var downloadFileReady = false

func (ts *toolSet) downloadFile(ctx context.Context, a toolArgs) (string, string, bool) {
	return notBuilt("download_file")
}
