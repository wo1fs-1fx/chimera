package main

// convert_file (tool set 13): a new file from a picture, sound, video or document, in another format, size or
// length, or several joined.

import "context"

// convertFileReady: until it's built, new chats start without it (deskCan).
var convertFileReady = false

func (ts *toolSet) convertFile(ctx context.Context, a toolArgs) (string, string, bool) {
	return notBuilt("convert_file")
}
