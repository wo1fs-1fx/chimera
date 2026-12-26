package main

// A game's sky, in all directions. A picture tool draws a strip of sky, wide and low, and games hung it on a ring round the
// map: whoever looked up saw the ring's upper edge with a plain colour over it, and in one whose model had made the map
// wider the ring reached further than the camera sees, which left a hole in the sky behind the lighthouse (Dec 26 2026). So
// Chimera makes one picture of all directions of the strip, 360° across and 180° from top to bottom. three.js takes that as
// a scene's background as it is: no ring, no edge, and no size a model could get wrong.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
)

const (
	skyW, skyH = 4096, 2048
	skyFoot    = -6.0 // degrees: where the strip's lower edge lies, so that the land at its foot stands on the horizon
	skyMost    = 45.0 // degrees: how high it may reach; of a picture that isn't wide (one from the shelf) the lower part is taken
	skyTimes   = 4    // how often it goes round: an even number, every other one mirrored, so that its ends meet
	skyWords   = "a picture of all directions, 360° by 180°. Show it with `sky.mapping = THREE.EquirectangularReflectionMapping; scene.background = sky;` and nothing else: no dome, ring or cylinder of your own, it has no edge and lies behind everything however far the camera sees. scene.backgroundIntensity makes it darker or brighter, scene.backgroundRotation.y turns it."
)

// skyAround makes a strip of sky into a picture of all directions, a JPEG. Over the strip its clouds go on, mirrored, and
// fade into the colour of its upper edge, which is the sky overhead; under it lies the colour of its foot.
func skyAround(strip []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(strip))
	if err != nil {
		return nil, fmt.Errorf("the sky can't be read: %w", err)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w < 16 || h < 16 {
		return nil, errors.New("the sky's picture is too small")
	}
	const tw = skyW / skyTimes
	high := 360.0 / skyTimes * float64(h) / float64(w) // in degrees, as it is across
	tile := enlarge(shrink(src, 2*max(tw, tw*h/w)), tw, max(1, int(high/180*skyH+0.5)))
	if most := int(skyMost / 180 * skyH); tile.Rect.Dy() > most {
		tile = tile.SubImage(image.Rect(0, tile.Rect.Dy()-most, tw, tile.Rect.Dy())).(*image.NRGBA)
		high = skyMost
	}
	th := tile.Rect.Dy()
	mean := func(from, to int) (m [3]float64) { // the colour of some of its rows
		for i := from * tile.Stride; i < to*tile.Stride; i++ {
			if i%4 < 3 {
				m[i%4] += float64(tile.Pix[i]) / float64((to-from)*tw)
			}
		}
		return m
	}
	edge := max(1, th/64)
	top, foot := mean(0, edge), mean(th-edge, th)
	out := image.NewRGBA(image.Rect(0, 0, skyW, skyH))
	from := make([]int, skyW) // which of the strip's columns each column shows
	for x := range from {
		at := (float64(x) + 0.5) * skyTimes / skyW
		n := int(at)
		if at -= float64(n); n%2 == 1 {
			at = 1 - at
		}
		from[x] = 4 * min(int(at*tw), tw-1)
	}
	for y := range skyH {
		v := (90 - (float64(y)+0.5)*180/skyH - skyFoot) / high // 0 at the strip's foot, 1 at its upper edge
		plain, k := top, smooth(0.9, 1.15, v)
		if v < 0.5 {
			plain, k = foot, smooth(0, -0.12, v)
		}
		row := out.Pix[y*out.Stride : (y+1)*out.Stride]
		if k == 1 {
			for x := range skyW {
				row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = uint8(plain[0]+0.5), uint8(plain[1]+0.5), uint8(plain[2]+0.5), 255
			}
			continue
		}
		if v > 1 {
			v = 2 - v
		}
		line := tile.Pix[min(max(int((1-v)*float64(th)), 0), th-1)*tile.Stride:]
		for x, at := range from {
			for c := range 3 {
				s := float64(line[at+c])
				row[4*x+c] = uint8(s + (plain[c]-s)*k + 0.5)
			}
			row[4*x+3] = 255
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, out, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// smooth goes from 0 at a to 1 at b, gently at both ends; b may be the smaller one.
func smooth(a, b, x float64) float64 {
	t := min(max((x-a)/(b-a), 0), 1)
	return t * t * (3 - 2*t)
}
