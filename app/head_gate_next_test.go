package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// gateMeshes installs Heads named Mesh A, Mesh B, … here. Each makes a 3D game asset from a
// picture or from words, and all have the same words, so they rank by id (a-mesh first).
func gateMeshes(a *App, n int) {
	for i := range n {
		id := fmt.Sprintf("%c-mesh", 'a'+i)
		a.tools.plugins[id] = &installedPlugin{Manifest: PluginManifest{ID: id, Name: fmt.Sprintf("Mesh %c", 'A'+i),
			Summary:   "A 3D model of the thing in a picture, or of something described, ready for a game.",
			WhenToUse: "Someone asks for a 3D model or a game asset of what a picture shows, or of something they describe.",
			Tags:      []string{"3d", "game asset", "mesh"}, Accepts: []string{"image/png", "image/jpeg"}, OptionalInput: true,
			Produces: []string{"model/gltf-binary"}}, Probe: pluginProbe{Have: true}}
	}
}

var gateTool = regexp.MustCompile(`Tool: ([^:]+):`)

// askedAbout is the Heads the gate was asked about so far, in order, by name.
func (o *picOllama) askedAbout() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []string
	for _, g := range o.gates {
		msgs, _ := g["messages"].([]any)
		last, _ := msgs[len(msgs)-1].(map[string]any)
		if m := gateTool.FindStringSubmatch(fmt.Sprint(last["content"])); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// On a no, the gate is asked about the next Head, in the order they rank, and the first yes
// takes the request, with a picture and with words alone. ("make this car a game asset" with a
// photo was a no for comfyui-3d and a yes for hunyuan3d-mac from Hydra 1.0 on FX4.) The reply's
// note names the Head that does it.
func TestOnANoTheGateAsksAboutTheNextHead(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 3)
	o.gate = func(shown string) (bool, bool) { return strings.Contains(shown, "Tool: Mesh B:"), true }
	ctx := context.Background()
	c := a.headForPicture(ctx, "make this car a game asset", "image/png", pluginScope{})
	if c == nil || c.ID != "b-mesh" || c.why != "3 Heads could do this; Mesh B fits it best." {
		t.Fatalf("with a picture: %+v", c)
	}
	if got := o.askedAbout(); !slices.Equal(got, []string{"Mesh A", "Mesh B"}) {
		t.Fatalf("the gate was asked about %v", got)
	}
	if c := a.headForText(ctx, "make a game asset of a red car", pluginScope{}); c == nil || c.ID != "b-mesh" {
		t.Fatalf("words alone: %+v", c)
	}
	if got := o.askedAbout(); !slices.Equal(got, []string{"Mesh A", "Mesh B", "Mesh A", "Mesh B"}) {
		t.Fatalf("the gate was asked about %v", got)
	}
}

// A request every Head turns down, such as a question, asks the gate about three Heads at most;
// then a model answers.
func TestTheGateIsAskedAboutThreeHeadsAtMost(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 4)
	o.gate = func(string) (bool, bool) { return false, true }
	if c := a.headForPicture(context.Background(), "is this game asset good enough for a 3d game?", "image/png", pluginScope{}); c != nil {
		t.Fatalf("a question went to %+v", c)
	}
	if got := o.askedAbout(); !slices.Equal(got, []string{"Mesh A", "Mesh B", "Mesh C"}) {
		t.Fatalf("the gate was asked about %v", got)
	}
}

// When the gate can't answer, a later Head is never picked. With no model to answer at all,
// only the first Head counts, and only by a plain match of its words (0.75 or more), as
// before. Once the gate has said no and then can't answer, a model takes the request.
func TestWhenTheGateCantAnswerNoOtherHeadIsTried(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 3)
	ctx := context.Background()

	o.gate = func(string) (bool, bool) { return false, false }
	if c := a.headForPicture(ctx, "make this car a game asset", "image/png", pluginScope{}); c == nil || c.ID != "a-mesh" || c.Relevance < 0.75 {
		t.Fatalf("a plain match with no model: %+v", c)
	}
	if c := a.headForPicture(ctx, "a game for my car", "image/png", pluginScope{}); c != nil {
		t.Fatalf("a weak match with no model: %+v", c)
	}
	if got := o.askedAbout(); !slices.Equal(got, []string{"Mesh A", "Mesh A"}) {
		t.Fatalf("with no model, the gate was asked about %v", got)
	}

	o.gate = func(shown string) (bool, bool) { return false, strings.Contains(shown, "Tool: Mesh A:") }
	if c := a.headForPicture(ctx, "make this car a game asset", "image/png", pluginScope{}); c != nil {
		t.Fatalf("a no, then no answer: %+v", c)
	}
	if got := o.askedAbout(); !slices.Equal(got, []string{"Mesh A", "Mesh A", "Mesh A", "Mesh B"}) {
		t.Fatalf("the gate was asked about %v", got)
	}
}
