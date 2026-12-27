package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// assets_finish.go: runs asset_finish.py in Blender, in the script sandbox, to turn a 3D
// Head's raw mesh into a game prop (facing, thinned, painted from its picture unless it came with good textures of
// its own, sized, pivoted).

//go:embed asset_finish.py
var assetFinishScript string

const (
	assetFinishTime = 10 * time.Minute
	assetGLBMax     = 60 << 20
	assetMarker     = "chimera-asset: "
)

// assetTriangles is the most triangles each kind of prop keeps.
var assetTriangles = map[string]int{kindWeapon: 8000, kindVehicle: 15000, kindObject: 8000}

// ownTriangles is the same for one that keeps the textures it came with: they follow finer shapes, and thinning such a
// mesh afterwards would pull them out of place, so its Head is asked for no more than this.
var ownTriangles = map[string]int{kindWeapon: 20000, kindVehicle: 30000, kindObject: 20000, kindCharacter: 40000}

type finishJob struct {
	Mesh      string      `json:"mesh"`
	Photo     string      `json:"photo"`
	Kind      string      `json:"kind"`
	Size      float64     `json:"size"`
	Facing    string      `json:"facing"`
	Grip      *[2]float64 `json:"grip"`
	Triangles int         `json:"triangles"`
	Texture   int         `json:"texture"`
	Own       int         `json:"own"`   // the most triangles it keeps with the textures it came with (0: it's painted from its picture)
	Bare      bool        `json:"bare"`  // only its shape: a material is laid on it after (assets_covered.go)
	Front     bool        `json:"front"` // its shape came as its picture shows it, facing the camera
	Out       string      `json:"out"`
	FactsPath string      `json:"facts"`
}

type finishFacts struct {
	Size      [3]float64 `json:"size"`
	Triangles int        `json:"triangles"`
	Grip      bool       `json:"grip"`
	Turned    int        `json:"turned"`
	Outline   float64    `json:"outline"` // how well its outline matched the picture's, 0..1
	Painted   float64    `json:"painted"` // the share of it the picture painted
	Own       bool       `json:"own"`     // it kept the textures it came with
	Hues      float64    `json:"hues"`    // by how many degrees one of its hues was turned to be the drawing's, at most
}

// finishProp runs the finisher on a mesh and its cut-out picture.
func finishProp(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
	var facts finishFacts
	run, err := os.MkdirTemp("", "chimera-asset-*")
	if err != nil {
		return nil, facts, err
	}
	defer os.RemoveAll(run)
	if real, err := filepath.EvalSymlinks(run); err == nil {
		run = real
	}
	job.Mesh, job.Photo = filepath.Join(run, "mesh.glb"), filepath.Join(run, "photo.png")
	job.Out, job.FactsPath = filepath.Join(run, "asset.glb"), filepath.Join(run, "facts.json")
	if job.Triangles <= 0 {
		job.Triangles = 8000
	}
	if job.Texture <= 0 {
		job.Texture = 1024
	}
	b, _ := json.Marshal(job)
	script, jobFile := filepath.Join(run, "asset_finish.py"), filepath.Join(run, "job.json")
	for path, data := range map[string][]byte{job.Mesh: mesh, job.Photo: photo, script: []byte(assetFinishScript), jobFile: b} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return nil, facts, err
		}
	}
	args := []string{"-b", "--factory-startup", "--python-exit-code", "1", "--python", script, "--", jobFile}
	argv, _, ok := sandboxedWith(blender, args, run)
	if !ok {
		return nil, facts, errors.New("this computer can't run Blender in a sandbox")
	}
	alive, keep, err := os.Pipe()
	if err != nil {
		return nil, facts, err
	}
	defer alive.Close()
	defer keep.Close()
	cctx, cancel := context.WithTimeout(ctx, assetFinishTime)
	defer cancel()
	cmd := watchedCommand(cctx, append([]string{"/bin/sh", "-c", watchdog, "chimera-asset"}, argv...), run, alive, keep)
	tail := &tailBuffer{max: 6000}
	cmd.Stdout = io.MultiWriter(tail, &lineWriter{fn: func(l string) {
		if rest, ok := strings.CutPrefix(l, assetMarker); ok && line != nil {
			line(rest)
		}
	}})
	cmd.Stderr = tail
	err = runWatched(cmd)
	killGroup(cmd)
	switch {
	case ctx.Err() != nil:
		return nil, facts, ctx.Err()
	case cctx.Err() == context.DeadlineExceeded:
		return nil, facts, fmt.Errorf("it wasn't finished after %s", assetFinishTime)
	case err == errTooBig:
		return nil, facts, err
	case err != nil:
		out := hidePaths(tail.String(), run)
		if sandboxDidNotStart(out) {
			return nil, facts, errors.New("the sandbox couldn't start Blender")
		}
		if e, ok := lastPyError(out); ok {
			return nil, facts, fmt.Errorf("Blender stopped on %s", errLine(e))
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return nil, facts, fmt.Errorf("Blender stopped: %s", lines[len(lines)-1])
	}
	glb, err := readPlainFile(job.Out, assetGLBMax)
	if err != nil {
		return nil, facts, fmt.Errorf("Blender saved no model: %w", err)
	}
	if len(glb) < 20 || string(glb[:4]) != "glTF" {
		return nil, facts, errors.New("what Blender saved isn't a GLB")
	}
	fb, err := readPlainFile(job.FactsPath, 64<<10)
	if err != nil || json.Unmarshal(fb, &facts) != nil {
		return nil, facts, errors.New("Blender didn't say what it saved")
	}
	return glb, facts, nil
}

// readPlainFile reads a file a sandboxed script made: a plain file of a sane size, never
// a link.
func readPlainFile(path string, most int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > most {
		return nil, errors.New("not a plain file of a sane size")
	}
	return os.ReadFile(path)
}
