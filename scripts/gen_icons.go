//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

type vec2 struct {
	x, y float64
}

type rgbaF struct {
	r, g, b, a float64
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func lerpColor(c1, c2 rgbaF, t float64) rgbaF {
	t = clamp01(t)
	return rgbaF{
		r: lerp(c1.r, c2.r, t),
		g: lerp(c1.g, c2.g, t),
		b: lerp(c1.b, c2.b, t),
		a: lerp(c1.a, c2.a, t),
	}
}

func blendOver(dst, src rgbaF) rgbaF {
	outA := src.a + dst.a*(1-src.a)
	if outA <= 1e-6 {
		return rgbaF{}
	}
	return rgbaF{
		r: (src.r*src.a + dst.r*dst.a*(1-src.a)) / outA,
		g: (src.g*src.a + dst.g*dst.a*(1-src.a)) / outA,
		b: (src.b*src.a + dst.b*dst.a*(1-src.a)) / outA,
		a: outA,
	}
}

func hexColor(hex uint32, alpha float64) rgbaF {
	return rgbaF{
		r: float64((hex>>16)&0xFF) / 255.0,
		g: float64((hex>>8)&0xFF) / 255.0,
		b: float64(hex&0xFF) / 255.0,
		a: alpha,
	}
}

// sdRoundedBox returns signed distance to a rounded rectangle centered at origin
// with half-extents (bx, by) and corner radius r.
func sdRoundedBox(p vec2, bx, by, r float64) float64 {
	qx := math.Abs(p.x) - bx + r
	qy := math.Abs(p.y) - by + r
	mx := math.Max(qx, 0)
	my := math.Max(qy, 0)
	outside := math.Hypot(mx, my)
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

// sdSegment returns unsigned distance from point p to line segment a-b.
func sdSegment(p, a, b vec2) float64 {
	pax, pay := p.x-a.x, p.y-a.y
	bax, bay := b.x-a.x, b.y-a.y
	denom := bax*bax + bay*bay
	h := 0.0
	if denom > 0 {
		h = clamp01((pax*bax + pay*bay) / denom)
	}
	dx := pax - bax*h
	dy := pay - bay*h
	return math.Hypot(dx, dy)
}

// sdArc returns unsigned distance from point p to a circular arc centered at c,
// radius rad, symmetric around top (-Y axis) with half-aperture angle halfAngle (radians).
// Note: screen coordinates have +Y downward, so top is (0, -1).
func sdArcTop(p, c vec2, rad, halfAngle float64) float64 {
	q := vec2{x: math.Abs(p.x - c.x), y: -(p.y - c.y)} // flip Y so +Y is up
	scX := math.Sin(halfAngle)
	scY := math.Cos(halfAngle)
	if scY*q.x > scX*q.y {
		return math.Hypot(q.x-rad*scX, q.y-rad*scY)
	}
	return math.Abs(math.Hypot(q.x, q.y) - rad)
}

func renderIcon(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	// Slightly thicker strokes at small sizes (16-32px) for crisp tray/titlebar legibility.
	smallBoost := 1.0
	if size <= 24 {
		smallBoost = 1.32
	} else if size <= 32 {
		smallBoost = 1.18
	} else if size <= 48 {
		smallBoost = 1.08
	}

	samples := 4
	if size >= 512 {
		samples = 3
	}
	invSamples := 1.0 / float64(samples)
	invTotal := 1.0 / float64(samples*samples)
	aa := 1.35 / float64(size)

	// Palette (matches SB Tunnel GUI Tailwind slate-950 / sky-400 / emerald-400)
	bgTop := hexColor(0x16243D, 1.0)
	bgBottom := hexColor(0x060B17, 1.0)
	skyBright := hexColor(0x38BDF8, 1.0)     // sky-400
	cyanMid := hexColor(0x22D3EE, 1.0)       // cyan-400
	emeraldBright := hexColor(0x34D399, 1.0) // emerald-400
	whiteTint := hexColor(0xE0F2FE, 1.0)     // sky-100

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var acc rgbaF
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					// Normalized coordinates in [-1, 1]
					nx := ((float64(x)+(float64(sx)+0.5)*invSamples)/float64(size))*2.0 - 1.0
					ny := ((float64(y)+(float64(sy)+0.5)*invSamples)/float64(size))*2.0 - 1.0
					p := vec2{x: nx, y: ny}

					// 1. Rounded square base (squircle feel)
					boxHalf := 0.90
					boxRadius := 0.24
					dBox := sdRoundedBox(p, boxHalf, boxHalf, boxRadius)

					var col rgbaF

					// Soft outer drop shadow (only on larger sizes)
					if size >= 48 && dBox > 0 {
						dShadow := sdRoundedBox(vec2{x: p.x, y: p.y - 0.03}, boxHalf, boxHalf, boxRadius)
						if dShadow < 0.08 {
							shA := (1.0 - smoothstep(0.0, 0.08, math.Max(dShadow, 0))) * 0.35
							col = blendOver(col, rgbaF{0, 0, 0, shA})
						}
					}

					// Inside rounded card
					boxMask := 1.0 - smoothstep(-aa, aa, dBox)
					if boxMask > 0.0001 {
						// Background vertical + diagonal subtle gradient
						gradT := clamp01((ny+1.0)*0.5*0.8 + (nx+1.0)*0.5*0.2)
						bg := lerpColor(bgTop, bgBottom, gradT)

						// Ambient radial glow behind tunnel center
						glowDist := math.Hypot(p.x, p.y+0.02)
						glow := math.Exp(-glowDist * glowDist * 3.2)
						bg = blendOver(bg, lerpColor(skyBright, emeraldBright, clamp01((nx+0.8)/1.6)).withAlpha(glow*0.22))

						// Subtle top glass sheen
						sheenDist := math.Hypot(p.x*0.75, (p.y+0.92)*1.35)
						if sheenDist < 0.85 {
							sheen := (1.0 - smoothstep(0.0, 0.85, sheenDist)) * 0.09
							bg = blendOver(bg, rgbaF{1, 1, 1, sheen})
						}

						// Gradient accent border stroke
						borderWidth := 0.032 * smallBoost
						borderDist := math.Abs(dBox + borderWidth*0.5)
						borderMask := 1.0 - smoothstep(borderWidth*0.5-aa, borderWidth*0.5+aa, borderDist)
						if borderMask > 0 {
							diagT := clamp01((nx + ny + 1.8) / 3.6)
							borderCol := lerpColor(skyBright, emeraldBright, diagT).withAlpha(0.75 * borderMask)
							bg = blendOver(bg, borderCol)
						}

						// 2. Outer tunnel portal arc (soft translucent)
						arcCenter := vec2{x: 0, y: 0.06}
						outerRad := 0.56
						outerHalfW := 0.032 * smallBoost
						dOuter := sdArcTop(p, arcCenter, outerRad, 2.08) // ~119 deg each side (238 deg total)
						outerMask := 1.0 - smoothstep(outerHalfW-aa, outerHalfW+aa, dOuter)
						if outerMask > 0 {
							t := clamp01((p.x + 0.6) / 1.2)
							c := lerpColor(skyBright, emeraldBright, t).withAlpha(0.32 * outerMask)
							bg = blendOver(bg, c)
						}

						// 3. Main inner tunnel arch (bright gradient)
						innerRad := 0.40
						innerHalfW := 0.056 * smallBoost
						dInner := sdArcTop(p, arcCenter, innerRad, 2.02)
						// Subtle bloom around main arch
						if dInner < 0.16 {
							bloom := math.Exp(-dInner * dInner * 95.0) * 0.25
							t := clamp01((p.x + 0.5) / 1.0)
							bg = blendOver(bg, lerpColor(skyBright, emeraldBright, t).withAlpha(bloom))
						}
						innerMask := 1.0 - smoothstep(innerHalfW-aa, innerHalfW+aa, dInner)
						if innerMask > 0 {
							t := clamp01((p.x + 0.45) / 0.9)
							c := lerpColor(skyBright, emeraldBright, t).withAlpha(innerMask)
							bg = blendOver(bg, c)
						}

						// 4. Central upward tunnel beam / arrow
						strokeW := 0.064 * smallBoost
						shaftStart := vec2{x: 0, y: 0.44}
						shaftTip := vec2{x: 0, y: -0.34}
						wingLeft := vec2{x: -0.22, y: -0.10}
						wingRight := vec2{x: 0.22, y: -0.10}

						dShaft := sdSegment(p, shaftStart, shaftTip)
						dLeft := sdSegment(p, shaftTip, wingLeft)
						dRight := sdSegment(p, shaftTip, wingRight)
						dArrow := math.Min(dShaft, math.Min(dLeft, dRight))

						// Soft glow under arrow
						if dArrow < 0.18 {
							arrowGlow := math.Exp(-dArrow * dArrow * 80.0) * 0.30
							bg = blendOver(bg, cyanMid.withAlpha(arrowGlow))
						}
						arrowMask := 1.0 - smoothstep(strokeW-aa, strokeW+aa, dArrow)
						if arrowMask > 0 {
							arrowT := clamp01((0.46 - p.y) / 0.85)
							arrowCol := lerpColor(emeraldBright, whiteTint, arrowT*0.72)
							bg = blendOver(bg, arrowCol.withAlpha(arrowMask))
						}

						// 5. Local origin node dot at bottom center (127.0.0.1 node)
						dotCenter := vec2{x: 0, y: 0.57}
						dotRad := 0.068 * smallBoost
						dDot := math.Hypot(p.x-dotCenter.x, p.y-dotCenter.y) - dotRad
						if dDot < 0.14 {
							dotGlow := math.Exp(-math.Max(dDot, 0) * math.Max(dDot, 0) * 90.0) * 0.35
							bg = blendOver(bg, emeraldBright.withAlpha(dotGlow))
						}
						dotMask := 1.0 - smoothstep(-aa, aa, dDot)
						if dotMask > 0 {
							bg = blendOver(bg, emeraldBright.withAlpha(dotMask))
						}

						bg.a *= boxMask
						col = blendOver(col, bg)
					}

					acc.r += col.r * col.a * invTotal
					acc.g += col.g * col.a * invTotal
					acc.b += col.b * col.a * invTotal
					acc.a += col.a * invTotal
				}
			}

			var outR, outG, outB, outA uint8
			if acc.a > 1e-6 {
				outR = uint8(clamp01(acc.r/acc.a)*255 + 0.5)
				outG = uint8(clamp01(acc.g/acc.a)*255 + 0.5)
				outB = uint8(clamp01(acc.b/acc.a)*255 + 0.5)
				outA = uint8(clamp01(acc.a)*255 + 0.5)
			}
			img.SetNRGBA(x, y, color.NRGBA{R: outR, G: outG, B: outB, A: outA})
		}
	}
	return img
}

func (c rgbaF) withAlpha(a float64) rgbaF {
	c.a = clamp01(a)
	return c
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeICO(path string, sizes []int) error {
	type frame struct {
		size int
		data []byte
	}
	frames := make([]frame, 0, len(sizes))
	for _, s := range sizes {
		img := renderIcon(s)
		b, err := encodePNG(img)
		if err != nil {
			return err
		}
		frames = append(frames, frame{size: s, data: b})
	}

	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))            // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // type = 1 (ICO)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames)))  // count

	offset := uint32(6 + len(frames)*16)
	for _, f := range frames {
		dim := byte(f.size)
		if f.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)                                           // width
		buf.WriteByte(dim)                                           // height
		buf.WriteByte(0)                                             // color count
		buf.WriteByte(0)                                             // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))       // color planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))      // bits per pixel
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(f.data)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(f.data))
	}
	for _, f := range frames {
		buf.Write(f.data)
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" fill="none">
  <defs>
    <linearGradient id="bg" x1="16" y1="8" x2="112" y2="120" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#16243D"/>
      <stop offset="100%" stop-color="#060B17"/>
    </linearGradient>
    <linearGradient id="accent" x1="16" y1="16" x2="112" y2="112" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#38BDF8"/>
      <stop offset="50%" stop-color="#22D3EE"/>
      <stop offset="100%" stop-color="#34D399"/>
    </linearGradient>
    <linearGradient id="arrow" x1="64" y1="92" x2="64" y2="38" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#34D399"/>
      <stop offset="100%" stop-color="#E0F2FE"/>
    </linearGradient>
    <radialGradient id="glow" cx="50%" cy="48%" r="48%">
      <stop offset="0%" stop-color="#38BDF8" stop-opacity="0.28"/>
      <stop offset="100%" stop-color="#38BDF8" stop-opacity="0"/>
    </radialGradient>
  </defs>
  <rect x="6" y="6" width="116" height="116" rx="26" fill="url(#bg)" stroke="url(#accent)" stroke-width="3" stroke-opacity="0.78"/>
  <circle cx="64" cy="62" r="46" fill="url(#glow)"/>
  <path d="M33.2 84.5A35.8 35.8 0 1 1 94.8 84.5" stroke="url(#accent)" stroke-width="4" stroke-linecap="round" stroke-opacity="0.34"/>
  <path d="M41.2 80.8A25.6 25.6 0 1 1 86.8 80.8" stroke="url(#accent)" stroke-width="7.2" stroke-linecap="round"/>
  <path d="M64 92V42M64 42L50 57.5M64 42L78 57.5" stroke="url(#arrow)" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/>
  <circle cx="64" cy="100.5" r="4.6" fill="#34D399"/>
</svg>
`

func main() {
	root, err := os.Getwd()
	if err != nil {
		panic(err)
	}

	// 1. build/appicon.png (1024x1024 for Wails)
	fmt.Println("Rendering build/appicon.png (1024x1024)...")
	png1024, err := encodePNG(renderIcon(1024))
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "build", "windows"), 0755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(root, "build", "appicon.png"), png1024, 0644); err != nil {
		panic(err)
	}

	// 2. build/windows/icon.ico (multi-resolution)
	fmt.Println("Rendering build/windows/icon.ico (16..256)...")
	if err := writeICO(filepath.Join(root, "build", "windows", "icon.ico"), []int{16, 24, 32, 48, 64, 128, 256}); err != nil {
		panic(err)
	}

	// 3. frontend/public/favicon.svg & appicon.png (256x256)
	publicDir := filepath.Join(root, "frontend", "public")
	if err := os.MkdirAll(publicDir, 0755); err != nil {
		panic(err)
	}
	fmt.Println("Writing frontend/public/favicon.svg and appicon.png...")
	if err := os.WriteFile(filepath.Join(publicDir, "favicon.svg"), []byte(faviconSVG), 0644); err != nil {
		panic(err)
	}
	png256, err := encodePNG(renderIcon(256))
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(publicDir, "appicon.png"), png256, 0644); err != nil {
		panic(err)
	}

	fmt.Println("All icons generated successfully.")
}
