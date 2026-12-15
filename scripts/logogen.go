//go:build ignore

// Renders Lumina's glass-prism app icon (app-512.png and multi-size app.ico).
// The math mirrors web/logo.svg so the window icon, favicon and installers all
// share one visual language: a refracted glass play prism on an obsidian tile.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const S = 1024.0

type rgb [3]float64

func hexRGB(v uint32) rgb {
	return rgb{float64((v>>16)&0xff) / 255, float64((v>>8)&0xff) / 255, float64(v&0xff) / 255}
}

func clamp01(t float64) float64 {
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

func smoothstep(e0, e1, x float64) float64 {
	t := clamp01((x - e0) / (e1 - e0))
	return t * t * (3 - 2*t)
}

type cstop struct {
	t float64
	c rgb
	a float64
}

func sc(t float64, hex uint32, a float64) cstop { return cstop{t, hexRGB(hex), a} }

func evalStops(stops []cstop, t float64) (rgb, float64) {
	if t <= stops[0].t {
		return stops[0].c, stops[0].a
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].t {
			a, b := stops[i-1], stops[i]
			u := (t - a.t) / (b.t - a.t)
			return rgb{
				a.c[0] + (b.c[0]-a.c[0])*u,
				a.c[1] + (b.c[1]-a.c[1])*u,
				a.c[2] + (b.c[2]-a.c[2])*u,
			}, a.a + (b.a-a.a)*u
		}
	}
	last := stops[len(stops)-1]
	return last.c, last.a
}

func linT(x, y, x0, y0, x1, y1 float64) float64 {
	dx, dy := x1-x0, y1-y0
	return clamp01(((x-x0)*dx + (y-y0)*dy) / (dx*dx + dy*dy))
}

func over(dst *rgb, c rgb, a float64) {
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	for i := 0; i < 3; i++ {
		dst[i] = dst[i]*(1-a) + c[i]*a
	}
}

func screenAlpha(dst *rgb, c rgb, a float64) {
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	for i := 0; i < 3; i++ {
		dst[i] = dst[i] + a*c[i]*(1-dst[i])
	}
}

func overlayBlend(dst *rgb, c rgb, a float64) {
	if a <= 0 {
		return
	}
	for i := 0; i < 3; i++ {
		b := dst[i]
		var ov float64
		if b < 0.5 {
			ov = 2 * b * c[i]
		} else {
			ov = 1 - 2*(1-b)*(1-c[i])
		}
		dst[i] = b*(1-a) + ov*a
	}
}

// roundedRectSDF is negative inside the rounded rectangle.
func roundedRectSDF(x, y, c, h, r float64) float64 {
	qx := math.Abs(x-c) - h + r
	qy := math.Abs(y-c) - h + r
	return math.Min(math.Max(qx, qy), 0) + math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) - r
}

// gaussCov approximates the coverage of a Gaussian-blurred edge at signed
// distance sd (negative inside) with blur radius sigma.
func gaussCov(sd, sigma float64) float64 {
	if sd > sigma*5 {
		return 0
	}
	if sd < -sigma*5 {
		return 1
	}
	return 1 / (1 + math.Exp(1.595*sd/sigma))
}

// softEllipse approximates a Gaussian-blurred filled ellipse.
func softEllipse(x, y, cx, cy, rx, ry, sigma float64) float64 {
	d := math.Hypot((x-cx)/rx, (y-cy)/ry)
	hw := sigma / math.Min(rx, ry)
	return 1 - smoothstep(1-hw, 1+hw, d)
}

func pointDistSeg(x, y float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(x-a[0], y-a[1])
	}
	t := ((x-a[0])*dx + (y-a[1])*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(x-(a[0]+dx*t), y-(a[1]+dy*t))
}

func polygonSDF(x, y float64, pts [][2]float64) float64 {
	d := math.Inf(1)
	inside := false
	n := len(pts)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		if dd := pointDistSeg(x, y, pts[j], pts[i]); dd < d {
			d = dd
		}
		ay, by := pts[j][1], pts[i][1]
		if (ay > y) != (by > y) {
			xi := (pts[i][0]-pts[j][0])*(y-ay)/(by-ay) + pts[j][0]
			if x < xi {
				inside = !inside
			}
		}
	}
	if inside {
		return -d
	}
	return d
}

func inPolygon(x, y float64, pts [][2]float64) bool {
	inside := false
	n := len(pts)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		ay, by := pts[j][1], pts[i][1]
		if (ay > y) != (by > y) {
			xi := (pts[i][0]-pts[j][0])*(y-ay)/(by-ay) + pts[j][0]
			if x < xi {
				inside = !inside
			}
		}
	}
	return inside
}

// ---------- rounded prism geometry ----------

type pt struct{ x, y float64 }

const prismR = 28.0

var innerTri [3]pt

func lineIntersect(p, d, q, e pt) pt {
	den := d.x*e.y - d.y*e.x
	if den == 0 {
		return p
	}
	t := ((q.x-p.x)*e.y - (q.y-p.y)*e.x) / den
	return pt{p.x + t*d.x, p.y + t*d.y}
}

func init() {
	A := pt{354, 248}
	B := pt{354, 776}
	C := pt{800, 512}
	cen := pt{(A.x + B.x + C.x) / 3, (A.y + B.y + C.y) / 3}
	offsetLine := func(p, q pt) (pt, pt) {
		dx, dy := q.x-p.x, q.y-p.y
		l := math.Hypot(dx, dy)
		nx, ny := -dy/l, dx/l
		if nx*(cen.x-p.x)+ny*(cen.y-p.y) < 0 {
			nx, ny = -nx, -ny
		}
		return pt{p.x + nx*prismR, p.y + ny*prismR}, pt{dx / l, dy / l}
	}
	l0p, l0d := offsetLine(A, B)
	l1p, l1d := offsetLine(B, C)
	l2p, l2d := offsetLine(C, A)
	innerTri[0] = lineIntersect(l2p, l2d, l0p, l0d)
	innerTri[1] = lineIntersect(l0p, l0d, l1p, l1d)
	innerTri[2] = lineIntersect(l1p, l1d, l2p, l2d)
}

func cross(a, b pt, x, y float64) float64 {
	return (b.x-a.x)*(y-a.y) - (b.y-a.y)*(x-a.x)
}

// prismSDF returns the signed distance to the rounded play-prism (negative inside).
func prismSDF(x, y float64) float64 {
	d := pointDistSeg(x, y, [2]float64{innerTri[0].x, innerTri[0].y}, [2]float64{innerTri[1].x, innerTri[1].y})
	if d2 := pointDistSeg(x, y, [2]float64{innerTri[1].x, innerTri[1].y}, [2]float64{innerTri[2].x, innerTri[2].y}); d2 < d {
		d = d2
	}
	if d2 := pointDistSeg(x, y, [2]float64{innerTri[2].x, innerTri[2].y}, [2]float64{innerTri[0].x, innerTri[0].y}); d2 < d {
		d = d2
	}
	c0 := cross(innerTri[0], innerTri[1], x, y)
	c1 := cross(innerTri[1], innerTri[2], x, y)
	c2 := cross(innerTri[2], innerTri[0], x, y)
	inside := (c0 >= 0 && c1 >= 0 && c2 >= 0) || (c0 <= 0 && c1 <= 0 && c2 <= 0)
	if inside {
		return -d - prismR
	}
	return d - prismR
}

// ---------- noise ----------

func hash2(ix, iy int) float64 {
	h := uint32(ix)*374761393 + uint32(iy)*668265263
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float64(h&0xffff) / 65535.0
}

func valueNoise(x, y float64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0
	ux, uy := fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	ix, iy := int(x0), int(y0)
	a := hash2(ix, iy)
	b := hash2(ix+1, iy)
	c := hash2(ix, iy+1)
	d := hash2(ix+1, iy+1)
	return (a*(1-ux)+b*ux)*(1-uy) + (c*(1-ux)+d*ux)*uy
}

// ---------- gradients ----------

var (
	bgStops      = []cstop{sc(0, 0x0a0f24, 1), sc(0.46, 0x111033, 1), sc(0.78, 0x1d0f42, 1), sc(1, 0x2e1257, 1)}
	auroraStops  = []cstop{sc(0, 0x7460ff, 0.5), sc(0.52, 0x6a55f5, 0.14), sc(1, 0x6a55f5, 0)}
	cyanPool     = []cstop{sc(0, 0x38e0ff, 0.9), sc(0.42, 0x1fb4ff, 0.36), sc(1, 0x1fb4ff, 0)}
	pinkPool     = []cstop{sc(0, 0xff5cc0, 0.9), sc(0.42, 0xee3f9f, 0.36), sc(1, 0xee3f9f, 0)}
	amberPool    = []cstop{sc(0, 0xffc93d, 0.92), sc(0.42, 0xff9f1c, 0.34), sc(1, 0xff9f1c, 0)}
	vignetteStop = []cstop{sc(0, 0x03040c, 0), sc(0.55, 0x03040c, 0), sc(1, 0x03040c, 0.58)}
	ringStops    = []cstop{sc(0, 0x8bf0ff, 0.9), sc(0.36, 0xa78bfa, 0.65), sc(0.68, 0xff8ad4, 0.85), sc(1, 0xffd36a, 0.85)}
	edgeStops    = []cstop{sc(0, 0x7ff0ff, 0.85), sc(0.5, 0xa78bfa, 0.75), sc(1, 0xff7ac8, 0.85)}
	prismStops   = []cstop{sc(0, 0xffffff, 1), sc(0.3, 0xf4f8ff, 1), sc(0.55, 0xdfe6ff, 1), sc(0.78, 0xf6d9ff, 1), sc(1, 0xffd7bd, 1)}
	bevelStops   = []cstop{sc(0, 0xffffff, 0.95), sc(0.45, 0xffffff, 0.28), sc(0.75, 0xffd9f2, 0.5), sc(1, 0xffe2b8, 0.72)}
	rimStops     = []cstop{sc(0, 0xffffff, 0.55), sc(0.32, 0xcab9ff, 0.16), sc(0.72, 0xb07bff, 0.06), sc(1, 0xff9ad5, 0.24)}
	sheenStops   = []cstop{sc(0, 0xffffff, 0.42), sc(0.55, 0xffffff, 0.1), sc(1, 0xffffff, 0)}

	facetPoly = [][2]float64{{340, 552}, {790, 512}, {430, 820}, {300, 820}}
	sheenPoly = [][2]float64{{250, 420}, {620, 170}, {770, 205}, {310, 520}}
	lowerPoly = [][2]float64{{430, 800}, {806, 566}, {806, 512}, {354, 512}}
)

func radialAlpha(x, y, cx, cy, r float64, stops []cstop) (rgb, float64) {
	return evalStops(stops, clamp01(math.Hypot(x-cx, y-cy)/r))
}

// ---------- shading ----------

func shade(x, y float64) (rgb, float64) {
	if roundedRectSDF(x, y, 512, 512, 232) > 0 {
		return rgb{}, 0
	}

	// Base gradient.
	c, a := evalStops(bgStops, linT(x, y, 0.12*S, 0, 0.88*S, S))
	col := c
	_ = a

	// Aurora wash.
	ac, aa := radialAlpha(x, y, 512, 0.48*S, 0.62*S, auroraStops)
	over(&col, ac, aa)

	// Refracted color pools (screen).
	pc, pa := radialAlpha(x, y, 478, 256, 305, cyanPool)
	screenAlpha(&col, pc, pa)
	pc, pa = radialAlpha(x, y, 708, 690, 305, pinkPool)
	screenAlpha(&col, pc, pa)
	pc, pa = radialAlpha(x, y, 318, 690, 305, amberPool)
	screenAlpha(&col, pc, pa)

	// Aperture ring arcs.
	dx, dy := x-512, y-512
	rr := math.Hypot(dx, dy)
	if math.Abs(rr-372) <= 3 {
		ang := math.Atan2(dy, dx) * 180 / math.Pi
		if ang < 0 {
			ang += 360
		}
		m := math.Mod(ang-19+360, 120)
		if m < 0 {
			m += 120
		}
		if m < 82 {
			rc, ra := evalStops(ringStops, linT(x, y, 229.28, 214.4, 794.72, 824.48))
			over(&col, rc, ra*0.7)
		}
	}

	// Vignette.
	vc, va := radialAlpha(x, y, 512, 0.48*S, 0.72*S, vignetteStop)
	over(&col, vc, va)

	// Refracted halo (blurred prism silhouette); the SVG edge gradient is
	// relative to the prism's own bounding box in its local coordinate space.
	sdHalo := prismSDF(x-24, y-32)
	if sdHalo < 14*5 {
		ec, ea := evalStops(edgeStops, linT(x-24, y-32, 354, 269, 775, 755))
		over(&col, ec, ea*gaussCov(sdHalo, 14)*0.75)
	}

	// Glass slab depth.
	sdSlab := prismSDF(x-16, y-22)
	if sdSlab <= 0 {
		over(&col, hexRGB(0x3b1d78), 0.72)
	}
	if math.Abs(sdSlab) <= 2.5 {
		over(&col, hexRGB(0xffb7e6), 0.5)
	}

	// Diffuse bloom behind the prism (scaled 1.04, shifted -10,-12).
	sdBloom := prismSDF((x+10)/1.04, (y+12)/1.04) * 1.04
	if sdBloom < 32*5 {
		over(&col, hexRGB(0xc4b5fd), 0.42*gaussCov(sdBloom, 32))
	}

	// Main glass prism (gradient spans the prism's bounding box, like SVG).
	sd := prismSDF(x, y)
	if sd <= 0 {
		fc, _ := evalStops(prismStops, linT(x, y, 421.36, 317.6, 707.64, 716.12))
		over(&col, fc, 1)

		// Chromatic edge pooling.
		over(&col, hexRGB(0x7fe6ff), 0.58*softEllipse(x, y, 344, 372, 185, 245, 32))
		over(&col, hexRGB(0xffc66d), 0.6*softEllipse(x, y, 388, 756, 190, 150, 32))
		over(&col, hexRGB(0xff8fd4), 0.6*softEllipse(x, y, 796, 512, 185, 225, 32))

		// Lower facet.
		if inPolygon(x, y, facetPoly) {
			over(&col, hexRGB(0xb4c4ff), 0.17)
		}

		// Diagonal sheen streak (blurred polygon with gradient).
		sdSheen := polygonSDF(x, y, sheenPoly)
		if sdSheen < 14*5 {
			sc2, sa := evalStops(sheenStops, linT(x, y, 250, 170, 770, 520))
			over(&col, sc2, sa*gaussCov(sdSheen, 14))
		}

		// Warm refraction near the lower edge.
		sdLow := polygonSDF(x, y, lowerPoly)
		if sdLow < 14*5 {
			over(&col, hexRGB(0xff9bd8), 0.12*gaussCov(sdLow, 14))
		}
	}

	// Beveled glass edge (gradient across the prism bounding box).
	if math.Abs(sd) <= 6 {
		bc, ba := evalStops(bevelStops, linT(x, y, 396.1, 269, 732.9, 755))
		over(&col, bc, ba)
	}

	// Specular glint (capsule) and tip sparkle.
	if pointDistSeg(x, y, [2]float64{392, 292}, [2]float64{456, 300}) <= 4.5 {
		over(&col, rgb{1, 1, 1}, 0.85)
	}
	if math.Hypot(x-746, y-512) <= 7 {
		over(&col, rgb{1, 1, 1}, 0.92)
	}

	// Top-left glass reflection on the tile.
	over(&col, rgb{1, 1, 1}, 0.055*softEllipse(x, y, 252, 120, 430, 180, 32))

	// Film grain (overlay).
	n := valueNoise(x*0.75, y*0.75)
	overlayBlend(&col, rgb{n, n, n}, 0.06)

	// Inner edge shadow for depth.
	if math.Abs(roundedRectSDF(x, y, 512, 508, 230)) <= 9 {
		over(&col, hexRGB(0x04050c), 0.55)
	}

	// Outer glass rim.
	if math.Abs(roundedRectSDF(x, y, 512, 505, 228)) <= 5 {
		rc, ra := evalStops(rimStops, linT(x, y, 7, 7, 663.5, 1017))
		over(&col, rc, ra)
	}

	// Clamp final channels.
	for i := 0; i < 3; i++ {
		col[i] = clamp01(col[i])
	}
	return col, 1
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func render(size int) *image.NRGBA {
	const ss = 4
	w := size * ss
	inv := S / float64(w)
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sr, sg, sb, sa float64
			for sy := 0; sy < ss; sy++ {
				Y := (float64(y*ss+sy) + 0.5) * inv
				for sx := 0; sx < ss; sx++ {
					X := (float64(x*ss+sx) + 0.5) * inv
					c, a := shade(X, Y)
					if a > 0 {
						sr += c[0] * a
						sg += c[1] * a
						sb += c[2] * a
						sa += a
					}
				}
			}
			if sa > 0 {
				n := float64(ss * ss)
				out.SetNRGBA(x, y, color.NRGBA{
					clamp8(sr / sa * 255), clamp8(sg / sa * 255), clamp8(sb / sa * 255), clamp8(sa / n * 255),
				})
			}
		}
	}
	return out
}

func pngBytes(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func main() {
	os.MkdirAll("web", 0o755)
	os.WriteFile("app-512.png", pngBytes(render(512)), 0o644)

	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	var pngs [][]byte
	for _, s := range sizes {
		pngs = append(pngs, pngBytes(render(s)))
	}
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(len(sizes)))
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		var wb, hb byte = byte(s), byte(s)
		if s >= 256 {
			wb, hb = 0, 0
		}
		ico.WriteByte(wb)
		ico.WriteByte(hb)
		ico.WriteByte(0)
		ico.WriteByte(0)
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(offset))
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		ico.Write(p)
	}
	os.WriteFile("app.ico", ico.Bytes(), 0o644)
	println("generated app-512.png and app.ico")
}
