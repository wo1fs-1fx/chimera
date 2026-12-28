package main

// A material's large, slow changes of tone, apart from its fine ones. A coat takes its picture from six sides, and where a
// rounded shoulder goes from one to the next, the picture breaks off. In fine grain nobody sees that. In what's as large as
// a hand, a stain, a patina, a cloud in marble, it shows as torn patches. So those are taken out of the picture that
// repeats, and put into the colours of the model's corners instead, each a mixture of what the three sides it looks to
// have there: they go over the whole thing without a break. They're drawn half as large again as in the picture, so that a
// high column doesn't show the same stain at every turn of it either.

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"slices"
)

const (
	toneSide  = 128 // the slow part is worked out on a picture this small
	toneSlow  = 21  // what's smaller than a fifteenth of the picture or so stays in it
	toneLarge = 1.5 // how much larger the slow part lies on a thing
	// toneFine is how much of a model may be faces too large to show it, a tenth of a picture's repeat or more across: a
	// crate of twelve faces keeps the picture whole, whose edges are its own.
	toneFine = 0.5
)

// tones is a material in two: its picture without its slow changes, and those, for any place on it.
type tones struct {
	fine []byte // the picture, as JPEG
	slow [3]*layer
}

// parted takes a material's picture apart; multiplied, the two give it again. ok is false when it can't be read.
func (c coat) parted() (p tones, ok bool) {
	src, _, err := image.Decode(bytes.NewReader(c.Colour))
	if err != nil {
		return p, false
	}
	img := shrink(src, surfaceSide)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var light [3]*layer // as much light as it gives back, 0 to 1: that's what is multiplied
	for k := range light {
		light[k] = newLayer(w, h, 1)
	}
	for y := range h {
		for x := range w {
			q := img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			for k, v := range [3]uint8{q.R, q.G, q.B} {
				light[k].v[y*w+x] = float32(litBy[v])
			}
		}
	}
	var much [3]float64
	for k := range light {
		p.slow[k] = light[k].boxed(min(toneSide, w), min(toneSide, h)).blurred(toneSide / toneSlow)
		some := make([]float64, 0, w*h/16+1)
		for i := 0; i < w*h; i += 16 {
			some = append(some, float64(light[k].v[i])/max(p.slow[k].round(float64(i%w)/float64(w), float64(i/w)/float64(h)), 1e-3))
		}
		slices.Sort(some)
		much[k] = max(some[len(some)*199/200], 1e-3) // the picture's lightest places stay below white
		most := 0.0
		for _, v := range p.slow[k].v {
			most = max(most, float64(v))
		}
		if most*much[k] > 1 { // a corner's colour can only take light away
			much[k] = 1 / most
		}
	}
	out := image.NewNRGBA(b.Sub(b.Min))
	for y := range h {
		for x := range w {
			var q [3]uint8
			for k := range q {
				q[k] = toneFor(float64(light[k].v[y*w+x]) / max(p.slow[k].round(float64(x)/float64(w), float64(y)/float64(h)), 1e-3) / much[k])
			}
			out.SetNRGBA(x, y, color.NRGBA{q[0], q[1], q[2], 255})
		}
	}
	for k := range p.slow {
		for i := range p.slow[k].v {
			p.slow[k].v[i] *= float32(much[k])
		}
	}
	var j bytes.Buffer
	if jpeg.Encode(&j, out, &jpeg.Options{Quality: 90}) != nil {
		return p, false
	}
	p.fine = j.Bytes()
	return p, true
}

// litBy is how much light each tone of a picture stands for, and toneFor the tone for some light.
var litBy = func() (t [256]float64) {
	for i := range t {
		if v := float64(i) / 255; v <= 0.04045 {
			t[i] = v / 12.92
		} else {
			t[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return t
}()

func toneFor(light float64) uint8 {
	if light = min(max(light, 0), 1); light <= 0.0031308 {
		return unit8(light * 12.92)
	}
	return unit8(1.055*math.Pow(light, 1/2.4) - 0.055)
}

// round is a layer of one number at any place, in shares of its width and height; its edges meet.
func (l *layer) round(u, v float64) float64 {
	x, y := (u-math.Floor(u))*float64(l.w)-0.5, (v-math.Floor(v))*float64(l.h)-0.5
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	kx, ky := x-float64(x0), y-float64(y0)
	at := func(i, j int) float64 { return float64(l.v[((j+l.h)%l.h)*l.w+(i+l.w)%l.w]) }
	return (at(x0, y0)*(1-kx)+at(x0+1, y0)*kx)*(1-ky) + (at(x0, y0+1)*(1-kx)+at(x0+1, y0+1)*kx)*ky
}

// showsTones says whether a model has corners enough for its material's slow tones to lie in their colours.
func (m *coatMesh) showsTones(every float64) bool {
	large, all := 0.0, 0.0
	for t := range m.tris {
		a, b, c := m.at[m.order[3*t]], m.at[m.order[3*t+1]], m.at[m.order[3*t+2]]
		long := 0.0
		for _, e := range [3]vec3{sub3(a, b), sub3(b, c), sub3(c, a)} {
			long = max(long, dot3(e, e))
		}
		if all += m.area[t]; math.Sqrt(long) > every/10 {
			large += m.area[t]
		}
	}
	return large <= toneFine*all
}

// colours are what each place of a model multiplies its material with: the light that reaches it, and the material's slow
// tones there (nil: they're in its picture).
func (m *coatMesh) colours(shade []uint8, p *tones, every float64) [][3]uint8 {
	out := make([][3]uint8, len(m.places))
	looks := make([]vec3, len(m.places))
	if p != nil {
		for t := range m.tris {
			for k := range 3 {
				q := m.one[m.order[3*t+k]]
				for a := range 3 {
					looks[q][a] += m.normal[t][a] * m.area[t]
				}
			}
		}
	}
	for i, at := range m.places {
		out[i] = [3]uint8{shade[i], shade[i], shade[i]}
		if p == nil {
			continue
		}
		n := looks[i]
		l := math.Sqrt(dot3(n, n))
		if l == 0 {
			n, l = vec3{0, 1, 0}, 1
		}
		var w [3]float64
		all := 0.0
		for a := range w {
			w[a] = math.Pow(max(math.Abs(n[a])/l-0.2, 0), 2)
			all += w[a]
		}
		big := every * toneLarge
		x, y, z := (at[0]-m.lo[0])/big, (m.hi[1]-at[1])/big, (m.hi[2]-at[2])/big
		for k := range 3 {
			v := (w[0]*p.slow[k].round(z+0.37, y) + w[1]*p.slow[k].round(x, z+0.61) + w[2]*p.slow[k].round(x, y)) / all
			out[i][k] = unit8(v * float64(shade[i]) / 255)
		}
	}
	return out
}
