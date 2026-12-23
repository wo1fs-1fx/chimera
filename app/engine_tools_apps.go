package main

// The person's other apps as tools (tool set 13): each app found here with a card is one tool, named by its id.

import (
	"context"
	"encoding/json"
)

// deskCards are the cards a chat that starts now gets, each with its definition as it's sent: kept with the chat
// (ChatStart.Cards), so an app that goes or changes later never changes what the chat sends.
func (a *App) deskCards() []ToolCard { return nil }

// appTool runs a call to one of the chat's cards, with its arguments as the model gave them.
func (ts *toolSet) appTool(ctx context.Context, card ToolCard, args json.RawMessage) (string, string, bool) {
	return notBuilt(card.ID)
}
