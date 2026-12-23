package main

// pictures_again.go: a message written again, or changed, goes with its pictures as it would if it were sent now. They're
// readied when a message is sent: copies for a model that sees, a vision model's words for one that doesn't
// (attach_prep.go). So a model that sees, picked once one that doesn't had answered, only heard of them, and after a Stop
// while they were looked at no model did. Nothing said so.

// picturesLeft says whether a message has pictures that a model which sees them would have been shown (or one that doesn't,
// told of) had it been sent to it, and none was. Not when they were switched off for it.
func picturesLeft(m SessionMessage, sees bool) bool {
	left := false
	for _, f := range m.Attached {
		if f.Seen.Sum != "" || !sees && f.Shows != "" {
			return false
		}
		left = left || pictureFile(f.Path)
	}
	return left && !m.NoPics
}

// picturesAgain is how such a message's pictures are readied; nil when nothing is left of them. For a model in Ollama
// whether it sees is known only as its reply starts (run): ask for one that does.
func picturesAgain(m SessionMessage, sees bool) *attachPrep {
	if !picturesLeft(m, sees) {
		return nil
	}
	return &attachPrep{text: m.Content, show: sees, describe: !sees, loads: !sees, again: true, told: !picturesLeft(m, false),
		notesLine: sentNotes(m), skillLine: m.SkillLine, editLine: m.EditLine, was: m.FilesNote}
}

// picturesGained says whether readying a message's files again gave any of them something it hadn't.
func picturesGained(now, before []AttachedFile) bool {
	for i, f := range now {
		if i >= len(before) || f.Seen.Sum != before[i].Seen.Sum || f.Shows != before[i].Shows {
			return true
		}
	}
	return false
}
