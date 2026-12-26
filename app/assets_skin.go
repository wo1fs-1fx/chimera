package main

// From which sides a model is drawn. The 3D tools mark all of theirs to be drawn from both. But theirs are closed skins, a
// coat with its lining a few millimetres under the cloth, and once they're thinned for a game the two cut through each
// other: on a yellow oilskin the dark lining showed in patches (Dec 26 2026). three.js also has a thing that's drawn from
// both sides throw its shadow onto itself, in stripes, as on that game's white lighthouse. Of a skin that's closed all
// round nobody ever sees the inside, so it's marked to be drawn from outside, and both are gone.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
)

// skinOpen is the share of a skin's edges that may lack their other side: a skin thinned by Blender may lose a triangle.
const skinOpen = 0.001

// skinDoc is what of a glTF document tells its surfaces.
type skinDoc struct {
	Meshes []struct {
		Primitives []struct {
			Attributes map[string]int `json:"attributes"`
			Indices    *int           `json:"indices"`
			Mode       *int           `json:"mode"`
			Material   *int           `json:"material"`
			Extensions map[string]any `json:"extensions"`
		} `json:"primitives"`
	} `json:"meshes"`
	Accessors []struct {
		BufferView    *int   `json:"bufferView"`
		ByteOffset    int    `json:"byteOffset"`
		Count         int    `json:"count"`
		ComponentType int    `json:"componentType"`
		Type          string `json:"type"`
		Sparse        any    `json:"sparse"`
	} `json:"accessors"`
	BufferViews []struct {
		Buffer     int            `json:"buffer"`
		ByteOffset int            `json:"byteOffset"`
		ByteLength int            `json:"byteLength"`
		ByteStride int            `json:"byteStride"`
		Extensions map[string]any `json:"extensions"`
	} `json:"bufferViews"`
	Materials []struct {
		DoubleSided bool   `json:"doubleSided"`
		AlphaMode   string `json:"alphaMode"`
	} `json:"materials"`
}

// oneSided is a GLB whose solid materials are drawn from outside alone, where everything they're on is closed all round.
// One that can't be read here, or that has nothing to change, comes back as it is.
func oneSided(glb []byte) []byte {
	if len(glb) < 28 || string(glb[:4]) != "glTF" || string(glb[16:20]) != "JSON" || int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		return glb
	}
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	if n <= 0 || 20+n+8 > len(glb) || string(glb[20+n+4:20+n+7]) != "BIN" {
		return glb
	}
	var d skinDoc
	if json.Unmarshal(glb[20:20+n], &d) != nil {
		return glb
	}
	can, worn := make([]bool, len(d.Materials)), make([]bool, len(d.Materials))
	for i, m := range d.Materials {
		can[i] = m.DoubleSided && (m.AlphaMode == "" || m.AlphaMode == "OPAQUE")
	}
	for i := range d.Meshes {
		closed := d.closed(i, glb[20+n+8:])
		for _, p := range d.Meshes[i].Primitives {
			if p.Material != nil && *p.Material >= 0 && *p.Material < len(can) {
				can[*p.Material] = can[*p.Material] && closed
				worn[*p.Material] = true
			}
		}
	}
	var doc map[string]json.RawMessage
	var materials []map[string]json.RawMessage
	if json.Unmarshal(glb[20:20+n], &doc) != nil || json.Unmarshal(doc["materials"], &materials) != nil {
		return glb
	}
	changed := false
	for i, m := range materials {
		if can[i] && worn[i] {
			delete(m, "doubleSided")
			changed = true
		}
	}
	if !changed {
		return glb
	}
	var err error
	if doc["materials"], err = json.Marshal(materials); err != nil {
		return glb
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return glb
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	out.Write(glb[:8])
	binary.Write(&out, binary.LittleEndian, []uint32{uint32(20 + len(js) + len(glb) - 20 - n), uint32(len(js))})
	out.Write(glb[16:20])
	out.Write(js)
	out.Write(glb[20+n:])
	return out.Bytes()
}

// closed says whether a mesh is a skin without an edge, its outside out: each side of each triangle belongs to one other
// triangle, which runs along it the other way.
func (d *skinDoc) closed(mesh int, bin []byte) bool {
	at := map[[3]float32]uint32{} // corners in the same place are one, whatever their texture
	sides := map[uint64]int32{}
	tris, volume := 0, 0.0
	var first [3]float64
	for _, p := range d.Meshes[mesh].Primitives {
		pos, has := p.Attributes["POSITION"]
		if !has || p.Mode != nil && *p.Mode != 4 || len(p.Extensions) > 0 {
			return false
		}
		points, ok := d.points(pos, bin)
		if !ok {
			return false
		}
		order := make([]uint32, len(points))
		if p.Indices == nil {
			for i := range order {
				order[i] = uint32(i)
			}
		} else if order, ok = d.indices(*p.Indices, bin); !ok {
			return false
		}
		one := make([]uint32, len(points))
		for i, q := range points {
			id, known := at[q]
			if !known {
				id = uint32(len(at))
				at[q] = id
			}
			one[i] = id
		}
		for i := 0; i+2 < len(order); i += 3 {
			var c [3]uint32
			var v [3][3]float64
			for k := range 3 {
				j := order[i+k]
				if int(j) >= len(points) {
					return false
				}
				c[k] = one[j]
				for a := range 3 {
					v[k][a] = float64(points[j][a])
				}
			}
			if c[0] == c[1] || c[1] == c[2] || c[2] == c[0] {
				continue
			}
			if tris == 0 {
				first = v[0]
			}
			tris++
			for k := range 3 {
				a, b, way := c[k], c[(k+1)%3], int32(1)
				if a > b {
					a, b, way = b, a, -1
				}
				sides[uint64(a)<<32|uint64(b)] += way
				for x := range 3 {
					v[k][x] -= first[x]
				}
			}
			volume += v[0][0]*(v[1][1]*v[2][2]-v[1][2]*v[2][1]) + v[0][1]*(v[1][2]*v[2][0]-v[1][0]*v[2][2]) + v[0][2]*(v[1][0]*v[2][1]-v[1][1]*v[2][0])
		}
	}
	open := 0
	for _, n := range sides {
		open += int(max(n, -n))
	}
	return tris > 3 && volume > 0 && float64(open) <= skinOpen*float64(3*tris)
}

// points and indices read a mesh's corners and their order, when they're stored plainly.
func (d *skinDoc) points(accessor int, bin []byte) ([][3]float32, bool) {
	b, stride, count, ok := d.stored(accessor, "VEC3", 5126, 12, bin)
	if !ok {
		return nil, false
	}
	out := make([][3]float32, count)
	for i := range out {
		for a := range 3 {
			out[i][a] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*stride+4*a:]))
		}
	}
	return out, true
}

func (d *skinDoc) indices(accessor int, bin []byte) ([]uint32, bool) {
	if accessor < 0 || accessor >= len(d.Accessors) {
		return nil, false
	}
	kind := d.Accessors[accessor].ComponentType
	size := map[int]int{5121: 1, 5123: 2, 5125: 4}[kind]
	b, stride, count, ok := d.stored(accessor, "SCALAR", kind, size, bin)
	if !ok || size == 0 {
		return nil, false
	}
	out := make([]uint32, count)
	for i := range out {
		switch size {
		case 1:
			out[i] = uint32(b[i*stride])
		case 2:
			out[i] = uint32(binary.LittleEndian.Uint16(b[i*stride:]))
		case 4:
			out[i] = binary.LittleEndian.Uint32(b[i*stride:])
		}
	}
	return out, true
}

// stored is where an accessor's values lie, how far they're apart and how many there are.
func (d *skinDoc) stored(accessor int, kind string, component, size int, bin []byte) (b []byte, stride, count int, ok bool) {
	if accessor < 0 || accessor >= len(d.Accessors) {
		return nil, 0, 0, false
	}
	a := d.Accessors[accessor]
	if a.BufferView == nil || *a.BufferView < 0 || *a.BufferView >= len(d.BufferViews) || a.Type != kind || a.ComponentType != component || a.Sparse != nil || a.Count <= 0 {
		return nil, 0, 0, false
	}
	v := d.BufferViews[*a.BufferView]
	if stride = v.ByteStride; stride == 0 {
		stride = size
	}
	from := v.ByteOffset + a.ByteOffset
	if v.Buffer != 0 || len(v.Extensions) > 0 || from < 0 || stride < size || a.Count > len(bin) || from+(a.Count-1)*stride+size > len(bin) {
		return nil, 0, 0, false
	}
	return bin[from:], stride, a.Count, true
}
