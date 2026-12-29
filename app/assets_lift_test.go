package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scenePicture is a red ball in a busy place, which gets lighter from top to bottom and has things standing about in it.
func scenePicture(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for y := range 480 {
		for x := range 640 {
			v := 30 + y/4 + int(20*math.Sin(float64(x)/9)*math.Cos(float64(y)/7))
			c := color.NRGBA{uint8(v), uint8(v + 14), uint8(v + 30), 255}
			if dx, dy := float64(x-330), float64(y-250); dx*dx+dy*dy < 130*130 {
				l := 0.35 + 0.65*max(0, (0.5*-dx/130+0.6*-dy/130+0.62*math.Sqrt(1-(dx*dx+dy*dy)/130/130)))
				c = color.NRGBA{uint8(225 * l), uint8(60 * l), uint8(45 * l), 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	b, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// macOS lifts a thing out of a picture through its own scripting, inside of Chimera's fence: nothing is installed for it.
func TestMacOSLiftsAThingOutOfItsPicture(t *testing.T) {
	if runtime.GOOS != "darwin" {
		if _, err := liftThing(context.Background(), scenePicture(t)); !errors.Is(err, errNoLift) || canLift() {
			t.Errorf("not on a Mac: %v", err)
		}
		return
	}
	l, err := liftThing(context.Background(), scenePicture(t))
	if errors.Is(err, errUnsure) || errors.Is(err, errNoThing) || err != nil && strings.Contains(err.Error(), "macOS couldn't") {
		t.Skipf("this macOS doesn't see the ball (%.2f): %v", l.sure, err) // before macOS 14 it can't; a later one may see otherwise
	}
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := image.Decode(bytes.NewReader(l.plain))
	if err != nil {
		t.Fatal(err)
	}
	b := plain.Bounds()
	if b.Dx() != b.Dy() || b.Dx() < 280 || b.Dx() > 340 || l.clear.Rect.Dx() < 240 || l.clear.Rect.Dx() > 280 {
		t.Errorf("a ball 260 across came as %v, and %v with room round it", l.clear.Rect, b)
	}
	if r, g, _, _ := plain.At(b.Dx()/2, b.Dy()/2).RGBA(); r>>8 < 100 || g>>8 > 80 {
		t.Errorf("its middle isn't red: %d %d", r>>8, g>>8)
	}
	if r, g, bl, _ := plain.At(3, 3).RGBA(); r>>8 != 214 || g>>8 != 217 || bl>>8 != 219 {
		t.Errorf("what's round it isn't plain: %d %d %d", r>>8, g>>8, bl>>8)
	}
	if !evenBackdrop(l.plain) {
		t.Error("and isn't even")
	}
	if _, err := liftThing(context.Background(), []byte("no picture")); err == nil || errors.Is(err, errUnsure) {
		t.Errorf("no picture at all: %v", err)
	}
}

// What the masks show is put on a backdrop it stands out from, with a rim in its own colour; what's far smaller than the
// largest piece is something else.
func TestAThingLiesOnAPlainBackdrop(t *testing.T) {
	for _, light := range []uint8{60, 250} {
		img, mask, speck := image.NewNRGBA(image.Rect(0, 0, 300, 200)), image.NewGray(image.Rect(0, 0, 150, 100)), image.NewGray(image.Rect(0, 0, 150, 100))
		for y := range 200 {
			for x := range 300 {
				img.SetNRGBA(x, y, color.NRGBA{0, 200, 0, 255})
				if x >= 100 && x < 200 && y >= 40 && y < 160 {
					img.SetNRGBA(x, y, color.NRGBA{light, light, light, 255})
				}
			}
		}
		for y := 20; y < 80; y++ {
			for x := 50; x < 100; x++ {
				mask.SetGray(x, y, color.Gray{255})
			}
		}
		speck.SetGray(5, 5, color.Gray{255})
		plain, clear, err := lifted(img, []image.Image{mask, speck})
		if err != nil {
			t.Fatal(err)
		}
		p, _ := png.Decode(bytes.NewReader(plain))
		if p.Bounds().Dx() != 139 || clear.Rect.Dx() != 100 || clear.Rect.Dy() != 120 {
			t.Errorf("%v and %v", p.Bounds(), clear.Rect)
		}
		back, _, _, _ := p.At(2, 2).RGBA()
		if dark := back>>8 < 150; dark != (light == 250) {
			t.Errorf("a thing of tone %d lies on %d", light, back>>8)
		}
	}
	none := image.NewGray(image.Rect(0, 0, 100, 100))
	if _, _, err := lifted(image.NewNRGBA(image.Rect(0, 0, 100, 100)), []image.Image{none}); !errors.Is(err, errTooSmall) {
		t.Errorf("an empty mask: %v", err)
	}
}

// Which pictures are cut out before a 3D tool gets them, and which tools want the thing alone.
func TestWhichPicturesAreCutOut(t *testing.T) {
	for name, c := range map[string]struct {
		pic  []byte
		even bool
	}{"a drawing on white": {propPicture(t), true}, "a scene": {scenePicture(t), false}, "no picture": {[]byte("x"), false}} {
		if evenBackdrop(c.pic) != c.even {
			t.Errorf("%s: even %v", name, !c.even)
		}
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := 0; i < 4*100*60; i++ {
		clear.Pix[i] = 200
	}
	cut, _ := encodePNG(clear)
	if !seeThrough(cut) || seeThrough(scenePicture(t)) {
		t.Error("what's see-through isn't told")
	}
	if b, note := thingAlone(context.Background(), cut); b != nil || note != "" {
		t.Errorf("one that was cut out before is cut again: %q", note)
	}
	if b, note := thingAlone(context.Background(), propPicture(t)); b != nil || note != "" {
		t.Errorf("one on a plain backdrop is cut here: %q", note)
	}
	for _, c := range []struct {
		id   string
		caps []string
		want bool
	}{{"comfyui-3d", []string{"image-to-3d", "textured-3d", "text-to-3d"}, true}, {"hunyuan3d-mac", []string{"mesh-gen", "image-to-3d"}, true}, {"dust-3d", []string{"text-to-3d", "picture-to-3d"}, true},
		{"room-3d", nil, false}, {"splat-gen", []string{"point-cloud", "gaussian-splat"}, false}, {"rig-transfer", []string{"character-rigging", "image-to-rigged-3d"}, false}} {
		if got := shapesOneThing(PluginCandidate{ID: c.id, Caps: c.caps, Produces: []string{"model/gltf-binary"}}); got != c.want {
			t.Errorf("%s gets the thing alone: %v", c.id, got)
		}
	}
	if shapesOneThing(PluginCandidate{ID: "comfyui-image", Caps: []string{"image-to-3d"}, Produces: []string{"image/png"}}) {
		t.Error("a tool that makes pictures")
	}
}

// A picture attached for a 3D model goes to the tool cut out where macOS is sure of it, and the reply says so; where it
// isn't, the tool gets the picture as it is, and the person hears how to have a better one.
func TestAnAttachedPictureIsCutOut(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in macOS's sandbox")
	}
	a, _ := engineApp(t, nil)
	glb := testMesh(t, []testPart{{tris: slab(vec3{}, vec3{1, 1, 1})}}, false)
	standInHead(t, a.dataDir, "shapes", `{"chimera_plugin":1,"id":"shapes","name":"Shapes","version":"1","summary":"x","task_kinds":["mesh-generation"],"accepts":["image/png","image/jpeg"],"produces":["model/gltf-binary"],"options":{"type":"object","properties":{"remove_background":{"type":"boolean"}}},"entry":"run.py","interpreter":"python3"}`, "model.glb", glb)
	a.tools.scan()
	sess := a.sessions.New()
	sess.Messages = []SessionMessage{{Role: "user", Content: "make a 3D model of the ball"}, {Role: "assistant", GenID: "g1", Status: "pending"}}
	a.sessions.Save(sess)
	pic := scenePicture(t)
	if _, err := liftThing(context.Background(), pic); err != nil {
		t.Skipf("this macOS doesn't see the ball: %v", err)
	}
	for _, c := range []struct {
		pic  []byte
		note string
	}{{pic, liftedNote}, {propPicture(t), ""}} {
		gen := &generation{id: randomID(6), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
		cands := a.localPluginCandidates("", "image/png")
		if len(cands) != 1 {
			t.Fatalf("%d tools", len(cands))
		}
		final := a.runPluginChat(context.Background(), gen, chatReq{SessionID: sess.ID, Offline: true}, "make a 3D model of the ball", &SessionFile{Name: "ball.jpg", MIME: "image/png"}, c.pic, &pluginChoice{PluginCandidate: cands[0], local: true})
		if final.Type != "done" || len(gen.files) != 1 || !strings.Contains(gen.note, c.note) || c.note == "" && strings.Contains(gen.note, "cut") {
			t.Errorf("%+v, %d files, note %q", final, len(gen.files), gen.note)
		}
	}
}

// Under a model that's asked for in a chat stands what's wrong with it, a board through it or paint in patches, and that
// what's to be all of one stuff can have the real one.
func TestAChatIsToldOfABoardOrAPatchwork(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in macOS's sandbox")
	}
	board := testMesh(t, []testPart{{tris: ball(vec3{0.02, -0.7, 0}, 0.3, 20)}, {tris: fineSheet(0, 0, 0.012, [2]float64{-1, 1}, [2]float64{-0.9, 0.9})}}, false)
	good := testMesh(t, []testPart{{tris: ball(vec3{}, 1, 20)}}, false)
	real := "Its surface is the 3D tool's paint. Say “make it white marble” and it gets the real material."
	for _, c := range []struct {
		glb   []byte
		words string
		pic   bool
		says  string
	}{{board, "make a 3D model of the tree", true, boardSaid}, {good, "make a 3D model of the tree", true, ""}, {good, "a statue of white marble", false, real}, {good, "a knight in shining armour", false, ""},
		{good, "a statue of white marble", true, ""}, // what's in the picture is what's wanted
	} {
		a, _ := engineApp(t, nil)
		standInHead(t, a.dataDir, "shapes", `{"chimera_plugin":1,"id":"shapes","name":"Shapes","version":"1","summary":"x","task_kinds":["mesh-generation"],"accepts":["image/png","image/jpeg"],"produces":["model/gltf-binary"],"entry":"run.py","interpreter":"python3"}`, "model.glb", c.glb)
		a.tools.scan()
		sess := a.sessions.New()
		sess.Messages = []SessionMessage{{Role: "user", Content: c.words}, {Role: "assistant", GenID: "g1", Status: "pending"}}
		a.sessions.Save(sess)
		gen := &generation{id: randomID(6), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
		cands := a.localPluginCandidates("", "image/png")
		if len(cands) != 1 {
			t.Fatalf("%d tools", len(cands))
		}
		var img *SessionFile
		var data []byte
		if c.pic {
			img, data = &SessionFile{Name: "tree.png", MIME: "image/png"}, propPicture(t)
		}
		a.runPluginChat(context.Background(), gen, chatReq{SessionID: sess.ID, Offline: true}, c.words, img, data, &pluginChoice{PluginCandidate: cands[0], local: true})
		if len(gen.files) != 1 || gen.files[0].Note != c.says {
			t.Errorf("%q: %d files, %+v", c.words, len(gen.files), gen.files)
		}
	}
}

// What macOS isn't sure of isn't cut out: of twelve pieces of real pictures the only bad cut had 0.56.
func TestACutThatMacOSIsntSureOfIsLeft(t *testing.T) {
	for _, c := range []struct {
		said string
		n    int
		sure float64
		err  error
	}{{"ok 2 0.91\n", 2, 0.91, nil}, {"ok 1 0.65", 1, 0.65, nil}, {"ok 1 0.557", 1, 0.557, errUnsure}, {"nothing", 0, 0, errNoThing}, {"ok 0 0.9", 0, 0, errNoThing}, {"ok", 0, 0, errNoThing}} {
		if n, sure, err := liftSaid(c.said); n != c.n || sure != c.sure || !errors.Is(err, c.err) || (err == nil) != (c.err == nil) {
			t.Errorf("%q: %d things, %.2f, %v", c.said, n, sure, err)
		}
	}
	for _, said := range []string{"", "failed The request was cancelled", "unread"} {
		if _, _, err := liftSaid(said); err == nil || !strings.Contains(err.Error(), "macOS couldn't") {
			t.Errorf("%q: %v", said, err)
		}
	}
}

// All that stands out in a picture, as macOS says it. What it isn't sure of is there as well, with its word against it, since a 3D
// tool doesn't get that.
func TestWhatStandsOutInAPicture(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"picture.png", "mask0.png"} {
		if err := os.WriteFile(filepath.Join(dir, f), propPicture(t), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if p, masks, sure, err := masksIn(dir, "ok 1 0.29"); p == nil || len(masks) != 1 || sure != 0.29 || !errors.Is(err, errUnsure) {
		t.Errorf("a thing that macOS isn't sure of: %d masks, %.2f, %v", len(masks), sure, err)
	}
	if _, masks, _, err := masksIn(dir, "nothing"); len(masks) != 0 || !errors.Is(err, errNoThing) {
		t.Errorf("no thing at all: %d masks, %v", len(masks), err)
	}
	pic, _, _ := image.Decode(bytes.NewReader(scenePicture(t)))
	things, err := whatStandsOut(context.Background(), toNRGBA(pic))
	if runtime.GOOS != "darwin" {
		if !errors.Is(err, errNoLift) {
			t.Errorf("not on a Mac: %v", err)
		}
		return
	}
	if err != nil || len(things) == 0 {
		t.Skipf("this macOS doesn't see the ball: %v", err)
	}
	ball, corner := 0.0, 0.0
	for _, m := range things {
		ball, corner = max(ball, m[250*640+330]), max(corner, m[20*640+20])
	}
	if ball < 0.9 || corner > 0.1 {
		t.Errorf("the ball is %.2f there, and what's far from it %.2f", ball, corner)
	}
	flat := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(flat, flat.Rect, image.NewUniform(color.NRGBA{90, 90, 90, 255}), image.Point{}, draw.Src)
	if things, err := whatStandsOut(context.Background(), flat); err != nil || len(things) != 0 {
		t.Errorf("in a grey picture %d things stand out, %v", len(things), err)
	}
}
