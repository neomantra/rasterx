// Package rasterx implements a rasterizer in go.
// By default rasterx uses ScannerGV to render images
// which uses the rasterizer in the golang.org/x/image/vector package.
// The freetype rasterizer under the GNU license can also be used, by
// downloading the scanFT package.
//
// Copyright 2018 All rights reserved.
// Created: 5/12/2018 by S.R.Wiley
package rasterx

import (
	"image"
	"math"

	"image/color"
	"image/draw"

	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// At returns the color at the point x,y
func (c *ColorFuncImage) At(x, y int) color.Color {
	return c.colorFunc(x, y)
}

type (
	// ColorFuncImage implements and image
	// using the provided colorFunc
	ColorFuncImage struct {
		image.Uniform
		colorFunc ColorFunc
	}

	// ScannerGV uses the google vector rasterizer
	ScannerGV struct {
		r vector.Rasterizer
		//a, first fixed.Point26_6
		Dest                   draw.Image
		Targ                   image.Rectangle
		clipImage              *ClipImage
		Source                 image.Image
		Offset                 image.Point
		minX, minY, maxX, maxY fixed.Int26_6 // keep track of bounds
		path                   []pathOp      // buffered path, replayed at Draw
	}

	// pathOp is one buffered path command. ScannerGV receives only move and
	// line commands, because the Filler flattens curves before passing them on.
	pathOp struct {
		p    fixed.Point26_6
		move bool
	}
)

// ClipImage is a clipable ColorFuncImage
type ClipImage struct {
	ColorFuncImage
	clip image.Rectangle
}

var noApha = color.RGBA{0, 0, 0, 0}

// GetPathExtent returns the extent of the path
func (s *ScannerGV) GetPathExtent() fixed.Rectangle26_6 {
	return fixed.Rectangle26_6{Min: fixed.Point26_6{X: s.minX, Y: s.minY}, Max: fixed.Point26_6{X: s.maxX, Y: s.maxY}}
}

// At returns the color of the ClipImage at the point x,y
func (c *ClipImage) At(x, y int) color.Color {
	p := image.Point{x, y}
	if p.In(c.clip) {
		return c.ColorFuncImage.At(x, y)
	}
	return noApha
}

// SetWinding set the winding rule for the scanner
func (s *ScannerGV) SetWinding(useNonZeroWinding bool) {
	// no-op as scanner gv does not support even-odd winding
}

// SetColor set the color type for the scanner
func (s *ScannerGV) SetColor(clr interface{}) {
	switch c := clr.(type) {
	case color.Color:
		s.clipImage.ColorFuncImage.Uniform.C = c
		if s.clipImage.clip == (image.Rectangle{}) {
			s.Source = &s.clipImage.ColorFuncImage.Uniform
		} else {
			s.clipImage.ColorFuncImage.colorFunc = func(x, y int) color.Color {
				return c
			}
			s.Source = s.clipImage
		}
	case ColorFunc:
		s.clipImage.ColorFuncImage.colorFunc = c
		if s.clipImage.clip == (image.Rectangle{}) {
			s.Source = &s.clipImage.ColorFuncImage
		} else {
			s.Source = s.clipImage
		}
	}
}

// SetClip sets an optional clipping rectangle to restrict rendering only to
// that region -- if size is 0 then ignored (set to image.Rectangle{} to clear)
func (s *ScannerGV) SetClip(rect image.Rectangle) {
	s.clipImage.clip = rect
	if s.Source == &s.clipImage.ColorFuncImage.Uniform {
		s.SetColor(s.clipImage.ColorFuncImage.Uniform.C)
	} else {
		s.SetColor(s.clipImage.ColorFuncImage.colorFunc)
	}
}

func (s *ScannerGV) set(a fixed.Point26_6) {
	if s.maxX < a.X {
		s.maxX = a.X
	}
	if s.maxY < a.Y {
		s.maxY = a.Y
	}
	if s.minX > a.X {
		s.minX = a.X
	}
	if s.minY > a.Y {
		s.minY = a.Y
	}
}

// Start starts a new path at the given point.
func (s *ScannerGV) Start(a fixed.Point26_6) {
	s.set(a)
	s.path = append(s.path, pathOp{p: a, move: true})
}

// Line adds a linear segment to the current curve.
func (s *ScannerGV) Line(b fixed.Point26_6) {
	s.set(b)
	s.path = append(s.path, pathOp{p: b})
}

// floatThreshold is the largest side for which the vector rasterizer uses
// fixed point arithmetic.
const floatThreshold = 512

// Draw renders the accumulated scan to the desination
func (s *ScannerGV) Draw() {
	if len(s.path) == 0 {
		return
	}

	// The vector rasterizer indexes its alpha mask relative to the target
	// rectangle, so the path has to be replayed into a rasterizer sized to
	// the path extent and translated by the extent's min corner. Drawing the
	// whole destination bounds instead would be correct but costs a full
	// canvas blit for every shape.
	//
	// Path coordinates are relative to the destination's min corner, which
	// need not be the origin, so r is kept in path space and only moved to
	// destination space for the blit.
	b := s.Dest.Bounds()
	r := image.Rect(int(s.minX>>6), int(s.minY>>6), int(s.maxX>>6)+1, int(s.maxY>>6)+1)
	r = r.Intersect(image.Rect(0, 0, b.Dx(), b.Dy()))
	if r.Empty() {
		return
	}

	// The vector rasterizer uses fixed point arithmetic up to 512 pixels a
	// side and floating point above that. Its fixed point arithmetic places
	// long edges, and edges that leave the rasterizer, noticeably less
	// accurately. A destination larger than 512 pixels was always rasterized
	// in floating point before the draw was cropped to the path extent, so
	// keep it that way by padding the cheaper side of a small extent.
	w, h := r.Dx(), r.Dy()
	if (b.Dx() > floatThreshold || b.Dy() > floatThreshold) && w <= floatThreshold && h <= floatThreshold {
		if h <= w {
			w = floatThreshold + 1
		} else {
			h = floatThreshold + 1
		}
	}
	s.r.Reset(w, h)
	ox, oy := float32(r.Min.X), float32(r.Min.Y)
	for _, op := range s.path {
		x, y := float32(op.p.X)/64-ox, float32(op.p.Y)/64-oy
		if op.move {
			s.r.MoveTo(x, y)
		} else {
			s.r.LineTo(x, y)
		}
	}
	// The source point is advanced by the target origin so that the source
	// image is still sampled in path coordinates.
	s.r.Draw(s.Dest, r.Add(b.Min), s.Source, s.Offset.Add(r.Min))
}

// Clear cancels any previous accumulated scans
func (s *ScannerGV) Clear() {
	s.path = s.path[:0]
	const mxfi = fixed.Int26_6(math.MaxInt32)
	s.minX, s.minY, s.maxX, s.maxY = mxfi, mxfi, -mxfi, -mxfi
}

// SetBounds sets the maximum width and height of the rasterized image and
// calls Clear. The width and height are in pixels, not fixed.Int26_6 units.
func (s *ScannerGV) SetBounds(width, height int) {
	s.r.Reset(width, height)
}

// NewScannerGV creates a new Scanner with the given bounds.
func NewScannerGV(width, height int, dest draw.Image,
	targ image.Rectangle) *ScannerGV {
	s := new(ScannerGV)
	s.SetBounds(width, height)
	s.Dest = dest
	s.Targ = targ
	s.clipImage = &ClipImage{}
	s.clipImage.ColorFuncImage.Uniform.C = &color.RGBA{255, 0, 0, 255}
	s.Source = &s.clipImage.ColorFuncImage.Uniform
	s.Offset = image.Point{0, 0}
	return s
}
