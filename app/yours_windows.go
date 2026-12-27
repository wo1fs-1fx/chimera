package main

// Windows has no signal that stops a program and lets it go on: a computer with it only gets no new work while its person's
// programs need it (yours.go).

func standStill([]int) []int { return nil }

func runnersNow() []int { return nil }

func goOn([]int) {}

type stillGuard struct{}

func guardStill([]int) *stillGuard { return nil }

func (g *stillGuard) covers([]int) bool { return false }

func (g *stillGuard) stop() {}
