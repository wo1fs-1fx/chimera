package main

// The person's other apps as tools (tool set 13): each app found here with a card is one tool, named by its id.
// apps_card.go reads the cards, apps.go finds the apps, apps_run.go runs a call.

import (
	"context"
	"encoding/json"
)

// deskCards are the cards a chat that starts now gets, each with its definition as it's sent: kept with the chat
// (ChatStart.Cards), so an app that goes or changes later never changes what the chat sends.
func (a *App) deskCards() []ToolCard {
	if a == nil {
		return nil
	}
	return a.apps.tools()
}

// appTool runs a call to one of the chat's cards, with its arguments as the model gave them.
func (ts *toolSet) appTool(ctx context.Context, card ToolCard, args json.RawMessage) (string, string, bool) {
	var s *AppStore
	if ts.app != nil {
		s = ts.app.apps
	}
	h, off, ok := s.get(card.ID)
	switch {
	case !ok:
		return card.ID + " isn't on this computer any more, so nothing was done. Go on without it, and tell the person.", card.ID + " isn't on this computer any more", true
	case off:
		return "The person switched " + h.card.Name + " off for models, so nothing was done. Go on without it: they can switch it on again in Settings, Apps your models may use.",
			h.card.Name + " is switched off for models", true
	case len(h.works) == 0:
		return h.card.Name + " can't work here now, so nothing was done: " + h.why + " Go on without it, and tell the person.", h.card.Name + " can't work here now", true
	}
	c := &appCall{ts: ts, h: h, card: h.card, vals: map[string]appVal{}}
	return c.call(ctx, args)
}
