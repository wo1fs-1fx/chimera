package main

import (
	"fmt"
	"log"
	"runtime/debug"
)

// What holds a slip in the code of a run of Hydra's, so that it costs a step, or the run, and not Chimera with every other reply
// in it. A run reads what models write, what people have changed by hand and what the web says, and any of these may hold what
// nobody thought of: on Dec 29 2026 a reviewer had a monster taken out of a game's plan while it was being made, and Chimera
// ended. Go ends the whole program when one of its threads breaks off, so each that a run begins has this net under it.

// hydraNet is for a defer: what broke off is an error then, and the log says where.
func hydraNet(what string, err *error) {
	x := recover()
	if x == nil {
		return
	}
	log.Printf("hydra: %s broke off: %v\n%s", what, x, debug.Stack())
	if err != nil {
		*err = fmt.Errorf("%s broke off", what)
	}
}

// hydraGuarded does something with the net under it.
func hydraGuarded(what string, do func()) (err error) {
	defer hydraNet(what, &err)
	do()
	return nil
}

const hydraBroke = "Something in it broke off, and Chimera's log says where. Send the message again to begin anew."
