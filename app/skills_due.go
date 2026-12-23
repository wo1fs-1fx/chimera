package main

// Which skills Chimera tests by itself, a little after it starts (checkLoop, skills.go).

// queueDue queues the skills not tested as they are now. One that couldn't be tested is tried again,
// but only where it may go otherwise than last time: not with no Chrome here, and, since what most of
// them lacked is the internet, one of them first (tried): the others when that one could be.
func (s *SkillStore) queueDue() {
	var first, again []string
	for _, sk := range s.List() {
		switch c := sk.Check; {
		case sk.Problem != "":
		case c == nil || c.Hash != sk.Hash:
			first = append(first, sk.Name)
		case c.Status == "untested":
			again = append(again, sk.Name)
		}
	}
	if chromePath() == "" {
		s.noteUntestable(first)
		return
	}
	for _, name := range first {
		s.QueueCheck(name)
	}
	if len(again) > 0 {
		s.mu.Lock()
		s.tried, s.waiting = again[0], again[1:]
		s.mu.Unlock()
		s.QueueCheck(again[0])
	}
}

// noteUntestable keeps, for skills that can't be tested here for want of a Chrome, that it's so: all of
// them at once, since it takes no time.
func (s *SkillStore) noteUntestable(names []string) {
	checks := map[string]*SkillCheck{}
	for _, name := range names {
		if sk, ok := s.Get(name); ok {
			c := s.testDir(sk.Dir)
			checks[name] = &c
		}
	}
	if len(checks) == 0 {
		return
	}
	s.mu.Lock()
	if s.st.Checks == nil {
		s.st.Checks = map[string]*SkillCheck{}
	}
	for name, c := range checks {
		s.st.Checks[name] = c
	}
	s.saveLocked()
	s.cache = nil
	s.mu.Unlock()
	if s.app != nil {
		s.app.notify()
	}
}

// testDir tests a skill's folder (tests of the store stand in for it).
func (s *SkillStore) testDir(dir string) SkillCheck {
	if s.test != nil {
		return s.test(dir)
	}
	return checkSkillDir(nil, dir)
}

// wentThrough is told how a skill's test went (nil: it's gone): once the one tried first could be
// tested, the others that couldn't be are too.
func (s *SkillStore) wentThrough(name string, c *SkillCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name != s.tried {
		return
	}
	rest := s.waiting
	s.tried, s.waiting = "", nil
	switch {
	case c == nil && len(rest) > 0:
		s.tried, s.waiting = rest[0], rest[1:]
		s.queueLocked(rest[0])
	case c != nil && c.Status != "untested":
		for _, n := range rest {
			s.queueLocked(n)
		}
	}
}
