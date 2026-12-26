package main

// A camera that stands in something (Dec 26 2026). A model built a ruined cathedral in 80 seconds, with a stone knight on a
// tomb and light through broken windows. All one saw of it was the edge of two slabs: its camera was wedged between them.
// The page ran, nothing was dark, and no error came, so nobody told the model.
//
// Measured on 180 scenes by local models (page_wedged.js): in three of them something that's no floor, and more than twenty
// times nearer than the scene's things usually are, hides a third of the picture and most of its middle. All three are so by
// mistake. The next one, a narrow lane between houses, has a fifth of it hidden and a free middle. In one more the flat side
// of a wall, a few steps away, goes right across the picture and takes up most of its middle, and that's a mistake too. Told
// of it, the two models that had built these cathedrals put their cameras right six times out of six, in one to two minutes.
//
// In a game one may well end up with one's nose at a wall, so the play looks twice, before it presses a key and after, and
// says so when it's so both times. Like what floats, it only looks off: somebody may want it that way.

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
)

//go:embed page_wedged.js
var wedgedJS string

// wedged is what stands right before the camera: how much of the picture it hides, how far away the scene's things usually
// are, where the camera is, and the things, the one that hides most first.
type wedged struct {
	Share  float64    `json:"share"`
	Usual  float64    `json:"usual"`
	Eye    [3]float64 `json:"eye"`
	Things []struct {
		What string     `json:"what"`
		Size [3]float64 `json:"size"`
		At   [3]float64 `json:"at"`
		Away float64    `json:"away"`
	} `json:"things"`
}

func cameraWedged(ctx context.Context, cc *cdpConn) (w wedged) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": wedgedJS, "returnByValue": true, "timeout": 5000})
	if err != nil {
		return w
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) == nil {
		_ = json.Unmarshal([]byte(r.Result.Value), &w)
	}
	return w
}

// words says so, "" when nothing does. where says which scene it's about, for whoever isn't told.
func (w wedged) words(where string) string {
	if len(w.Things) == 0 {
		return ""
	}
	var s []string
	for _, x := range w.Things {
		s = append(s, fmt.Sprintf("%s, %v × %v × %v units around %v, %v, %v, begins %v before it", x.What, x.Size[0], x.Size[1], x.Size[2], x.At[0], x.At[1], x.At[2], x.Away))
	}
	return fmt.Sprintf("Something hides %.0f%% of the picture%s from close before the camera, which stands at %v, %v, %v: %s. Most things in the scene are about %v units away. The camera seems to stand in something or behind it. If that isn't meant so, move the camera to where it sees what the scene is about, or take out what's in its way.",
		math.Round(100*w.Share), where, w.Eye[0], w.Eye[1], w.Eye[2], andList(s), w.Usual)
}
