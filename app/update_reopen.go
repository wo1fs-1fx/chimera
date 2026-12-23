package main

// Chimera opened again in the middle of an update. Its window has just closed by itself, say, or the new build
// is slow to come up, and its person clicks the icon: that starts whichever build is in place at that moment.
// If it took the data folder, what swaps the two (update_swap.go) couldn't go on: the update would fail, or a new
// build that's no good would stay. So it waits for the Chimera that comes up in the end, and shows that one.

// swapHere says how an update stands that's being put in place on a data folder just now, for a Chimera that would
// start there: whether it waits for another build that comes up in a moment, and whether this is the build that's
// being taken back.
func swapHere(dir string) (waits, takenBack bool) {
	data := realDir(dir)
	p, err := readSwapPlan(planPath(data))
	if err != nil || p.Step == stepDone || finisherGone(data, 0) {
		return false, false
	}
	switch p.Step {
	case stepReady: // until the Chimera that runs says that it quits
		waits = fileExists(p.in("go"))
	case stepStart, stepProve: // the new one is coming up, or may be down for a moment
		waits = buildStamp == p.From
	case stepReturn:
		waits = buildStamp == p.To
	default:
		waits = true
	}
	return waits, buildStamp == p.To && (p.Step == stepBack || p.Step == stepReturn)
}
