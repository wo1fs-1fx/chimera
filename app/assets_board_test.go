package main

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

// fineSheet is a flat sheet of many triangles with a front and a back, thick apart, that looks along an axis: at is where its
// front is, and one and two are from where to where it goes along the next axis and the one after (x, y, z, x …).
func fineSheet(axis int, at, thick float64, one, two [2]float64) (out [][3]vec3) {
	const n = 30
	p := func(side, i, j int) (v vec3) {
		v[axis] = at - float64(side)*thick
		v[(axis+1)%3] = one[0] + (one[1]-one[0])*float64(i)/n
		v[(axis+2)%3] = two[0] + (two[1]-two[0])*float64(j)/n
		return v
	}
	for i := range n {
		for j := range n {
			out = append(out, [3]vec3{p(0, i, j), p(0, i+1, j), p(0, i+1, j+1)}, [3]vec3{p(0, i, j), p(0, i+1, j+1), p(0, i, j+1)},
				[3]vec3{p(1, i, j), p(1, i+1, j+1), p(1, i+1, j)}, [3]vec3{p(1, i, j), p(1, i, j+1), p(1, i+1, j+1)})
		}
	}
	return out
}

// A 3D tool that can't hold on to thin twigs puts a flat board through the model. Nothing real is taken for one.
func TestABoardThroughAModelIsSeen(t *testing.T) {
	stump := ball(vec3{0.02, -0.7, 0}, 0.3, 20)
	leaning := func(tris [][3]vec3, by float64) (out [][3]vec3) {
		sin, cos := math.Sincos(by * math.Pi / 180)
		for _, tri := range tris {
			for k, p := range tri {
				tri[k] = vec3{p[0]*cos - p[1]*sin, p[0]*sin + p[1]*cos, p[2]}
			}
			out = append(out, tri)
		}
		return out
	}
	board := fineSheet(0, 0, 0.012, [2]float64{-1, 1}, [2]float64{-0.9, 0.9}) // two metres high, a centimetre thick, edge on
	for _, c := range []struct {
		what  string
		parts []testPart
		yes   bool
	}{
		{"a stump with a board through it", []testPart{{tris: stump}, {tris: board}}, true},
		{"one with a smaller board above it", []testPart{{tris: stump}, {tris: fineSheet(0, 0, 0.012, [2]float64{0, 1}, [2]float64{-0.45, 0.45})}}, true},
		{"two boards crossed", []testPart{{tris: board}, {tris: fineSheet(2, 0, 0.012, [2]float64{-1, 1}, [2]float64{-1, 1})}}, true},
		{"the stump alone", []testPart{{tris: stump}}, false},
		{"a sign on a post, facing whoever looks", []testPart{{tris: stump}, {tris: fineSheet(2, 0, 0.012, [2]float64{-0.6, 0.6}, [2]float64{0, 1})}}, false},
		{"a wall to one side", []testPart{{tris: stump}, {tris: fineSheet(0, 0.4, 0.012, [2]float64{-1, 1}, [2]float64{-0.9, 0.9})}}, false},
		{"a thick plank", []testPart{{tris: stump}, {tris: fineSheet(0, 0.04, 0.08, [2]float64{-1, 1}, [2]float64{-0.9, 0.9})}}, false},
		{"a leaning one, as a real thing's is", []testPart{{tris: stump}, {tris: leaning(board, 4)}}, false},
		{"a cupboard with a wall down its middle", []testPart{{tris: board}, {tris: fineSheet(2, 0.9, 0.012, [2]float64{-0.6, 0.6}, [2]float64{-1, 1})}, {tris: fineSheet(2, -0.9, 0.012, [2]float64{-0.6, 0.6}, [2]float64{-1, 1})}}, false},
		{"a card by itself", []testPart{{tris: board}}, false},
		{"a crate", []testPart{{tris: fineSheet(0, 0.5, 1, [2]float64{-0.5, 0.5}, [2]float64{-0.5, 0.5})}, {tris: fineSheet(2, 0.5, 1, [2]float64{-0.5, 0.5}, [2]float64{-0.5, 0.5})}}, false},
		{"a plant of Chimera's, two cards of few triangles", []testPart{{tris: slab(vec3{-0.003, -1, -1}, vec3{0.003, 1, 1})}, {tris: slab(vec3{-1, -1, -0.003}, vec3{1, 1, 0.003})}}, false},
	} {
		if got := boarded(testMesh(t, c.parts, false)); got != c.yes {
			t.Errorf("%s: %v", c.what, got)
		}
	}
	if boarded([]byte("no model")) || boarded(nil) {
		t.Error("what's no model has a board")
	}
}

// Such a shape isn't taken: another computer's tool gets the picture. Where there's no other, the thing isn't made, and
// whoever asked hears why and what would do.
func TestAShapeWithABoardIsMadeElsewhere(t *testing.T) {
	bad := testMesh(t, []testPart{{tris: ball(vec3{0.02, -0.7, 0}, 0.3, 20)}, {tris: fineSheet(0, 0, 0.012, [2]float64{-1, 1}, [2]float64{-0.9, 0.9})}}, false)
	r := newRound(t)
	with := func(makers ...assetMaker) *assetRun {
		run := r.start()
		run.makers = append(run.makers[:1], makers...)
		good := run.run
		run.run = func(ctx context.Context, m assetMaker, head string, input []byte, p func(string, float64)) ([]StepFile, string, error) {
			if head == "boards" {
				return []StepFile{{Name: "m.glb", Data: bad}}, "", nil
			}
			if head == "shapes" { // the other one is asked first
				time.Sleep(50 * time.Millisecond)
			}
			return good(ctx, m, head, input, p)
		}
		return run
	}
	tree := assetAsk{Name: "tree", Kind: kindObject, Look: "a bare old tree", Size: 5}
	boards, shapes := assetMaker{Device: "mac", Name: "MacBook", Mesh: "boards", Paints: true}, assetMaker{Device: "pc", Name: "Laptop", Mesh: "shapes", Paints: true}
	if j := r.make(with(boards, shapes), tree)["tree"]; j.err != nil || boarded(j.made.Data) || strings.Contains(strings.Join(j.where, " "), "MacBook") || !strings.Contains(strings.Join(j.where, " "), "Laptop") {
		t.Errorf("with another tool: %v, made on %v", j.err, j.where)
	}
	if j := r.make(with(boards), tree)["tree"]; j.err == nil || !strings.Contains(j.err.Error(), "flat board through it") || !strings.Contains(j.err.Error(), "thicker branches") {
		t.Errorf("with none: %v", j.err)
	}
}
