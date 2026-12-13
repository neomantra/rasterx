// Copyright 2026 The rasterx Authors. All rights reserved.
package rasterx

import (
	"image"
	"image/draw"
	"math"
	"sort"

	"golang.org/x/image/math/fixed"
)

// parityEdge is a non-horizontal, implicitly closed device-space edge.
type parityEdge struct{ x, y0, y1, slope float64 }

// drawEvenOdd uses scanline parity over the filler's flattened edges. Horizontal
// coverage is analytic; 16 vertical samples preserve subpixel antialiasing.
// An active-edge list avoids visiting the whole path on every scanline. Only a
// single row mask is allocated, so memory is O(path edges + path width).
// Nonzero fills and strokes retain their existing vector rasterizer unchanged.
func (s *ScannerGV) drawEvenOdd() {
	bounds := s.Dest.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || len(s.path) == 0 {
		return
	}
	var edges []parityEdge
	add := func(a, b fixed.Point26_6) {
		if a.Y == b.Y {
			return
		}
		if a.Y > b.Y {
			a, b = b, a
		}
		x, y0, y1 := float64(a.X)/64, float64(a.Y)/64, float64(b.Y)/64
		edges = append(edges, parityEdge{x, y0, y1, (float64(b.X) - float64(a.X)) / 64 / (y1 - y0)})
	}
	var first, prev fixed.Point26_6
	started := false
	for _, op := range s.path {
		if op.move {
			if started {
				add(prev, first)
			}
			first = op.p
			started = true
		} else if started {
			add(prev, op.p)
		}
		prev = op.p
	}
	if started {
		add(prev, first)
	}
	if len(edges) == 0 {
		return
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].y0 < edges[j].y0 })
	top, bottom := int(math.Floor(float64(s.minY)/64)), int(math.Ceil(float64(s.maxY)/64))
	if top < 0 {
		top = 0
	}
	if bottom > height {
		bottom = height
	}
	if bottom <= top {
		return
	}
	// Only the columns the path touches are accumulated and blitted.
	x0, x1 := int(math.Floor(float64(s.minX)/64)), int(math.Ceil(float64(s.maxX)/64))
	if x0 < 0 {
		x0 = 0
	}
	if x1 > width {
		x1 = width
	}
	if x1 <= x0 {
		return
	}
	row := image.NewAlpha(image.Rect(0, 0, x1-x0, 1))
	coverage := make([]float64, x1-x0)
	active := make([]parityEdge, 0, len(edges))
	xs := make([]float64, 0, len(edges))
	next := 0
	const samples = 16
	for y := top; y < bottom; y++ {
		for x := range coverage {
			coverage[x] = 0
		}
		for sample := 0; sample < samples; sample++ {
			sy := float64(y) + (float64(sample)+.5)/samples
			for next < len(edges) && edges[next].y0 <= sy {
				if edges[next].y1 > sy {
					active = append(active, edges[next])
				}
				next++
			}
			alive := active[:0]
			xs = xs[:0]
			for _, e := range active {
				if e.y1 > sy {
					alive = append(alive, e)
					xs = append(xs, e.x+(sy-e.y0)*e.slope)
				}
			}
			active = alive
			sort.Float64s(xs)
			for i := 0; i+1 < len(xs); i += 2 {
				left, right := math.Max(float64(x0), xs[i]), math.Min(float64(x1), xs[i+1])
				if right <= left {
					continue
				}
				for x := int(math.Floor(left)); x < int(math.Ceil(right)); x++ {
					coverage[x-x0] += (math.Min(right, float64(x+1)) - math.Max(left, float64(x))) / samples
				}
			}
		}
		for x, c := range coverage {
			row.Pix[x] = uint8(math.Min(255, math.Max(0, math.Round(c*255))))
		}
		dest := image.Rect(bounds.Min.X+x0, bounds.Min.Y+y, bounds.Min.X+x1, bounds.Min.Y+y+1)
		// Hide promoted Uniform.RGBA64At: ColorFuncImage overrides At only.
		draw.DrawMask(s.Dest, dest, struct{ image.Image }{s.Source}, s.Offset.Add(image.Pt(x0, y)), row, image.Point{}, draw.Over)
	}
}
