package main

import "context"

// InferSSD inside Chimera: the program that runs models bigger than a computer's memory, reading what
// each word needs from the drive. The program itself is in inferssd_runtime.go (packed into the Mac app,
// unpacked once, started as an engine's server); the models people get for it with a click are in
// bigmodels.go. This file is what the two know of each other.

// ssdFacts is what InferSSD says of a model's first file, without loading the model.
type ssdFacts struct {
	Kind         string   // the kind of model, as its file has it: "qwen4exp"
	Name         string   // what it calls itself
	Licence      string   // as its file has it, if it does
	Context      int      // the longest window it was made for, in tokens
	Always       int64    // bytes that stay in memory all the time
	Experts      int64    // bytes read from the drive as they're needed
	Tables       int64    // bytes of tables on the drive, read a little at a time
	PerToken     int64    // bytes of experts one token uses
	ChatToken    int64    // bytes of memory a token of a chat takes (0: its file doesn't say)
	Draft        bool     // a draft head is inside, which writes ahead
	Thinking     []string // the levels its template knows, "off" first where it can stop (none: it doesn't say)
	DefaultLevel string
	ThinkingOff  string // the reasoning_effort that means none, where the model's template has a word for that
}

// ssdModel is a model as the program is started for it.
type ssdModel struct {
	ID, Name        string
	First           string // its first file, with the others beside it
	Vision          string // its projector's file ("": it doesn't see)
	Port            int
	Context         int // the window it starts with
	MaxContext      int // the longest its chats may grow to here (0: that one)
	MaxTokens       int // the longest answer
	Thinking        []string
	DefaultThinking string
	ThinkingOff     string
	ChatToken       int64 // bytes of memory a token of a chat takes (0: nobody knows)
}

// ssdProgram is what the big models need of InferSSD. Tests have a stand-in.
type ssdProgram interface {
	// WhyNot says why this computer can't run it ("" when it can): "Needs macOS 15 or newer".
	WhyNot() string
	// Ready puts the program in its place when it isn't there yet, and checks it. Quick when it is.
	Ready(ctx context.Context, say func(string)) error
	// Facts reads a model's file. An error is in words for the person: "InferSSD doesn't know this kind of model yet (x)."
	Facts(ctx context.Context, first string) (ssdFacts, error)
	// Measure has it learn how fast this computer and that drive are, once: a few minutes, with nothing else at work.
	Measure(ctx context.Context, first string, say func(string)) error
	// DriveSpeed is what it measured there, in GB a second (0: it hasn't).
	DriveSpeed(first string) float64
	// Spec is the engine Chimera runs for a model.
	Spec(m ssdModel) EngineSpec
	// Forget removes what it keeps of a model that's gone: the chats it had read.
	Forget(first string)
}
