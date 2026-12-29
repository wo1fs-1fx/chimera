package main

import "context"

// Hydra's way with the same job for many things that are there: a pile (hydra_pile.go), shown as a run.

// alike is the way for a message that's a pile, nil for any other.
func (l *hydraLead) alike(ctx context.Context, gen *generation) (*hydraWay, string) { return nil, "" }
