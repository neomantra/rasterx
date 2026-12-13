package rasterx

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand"
	"sort"
	"testing"

	"golang.org/x/image/math/fixed"
)

// windingCoverage is a slow reference rasterizer for the nonzero winding rule.
// It returns the coverage, 0 to 1, of every pixel of a w by h canvas by the
// closed contours given, sampling 64 scanlines a pixel with exact horizontal
// coverage on each.
func windingCoverage(w, h int, contours [][]fixed.Point26_6) []float64 {
	type edge struct {
		x0, y0, x1, y1 float64
		dir            int
	}
	var edges []edge
	for _, c := range contours {
		for i := range c {
			a, b := c[i], c[(i+1)%len(c)]
			if a.Y == b.Y {
				continue
			}
			e := edge{float64(a.X) / 64, float64(a.Y) / 64, float64(b.X) / 64, float64(b.Y) / 64, 1}
			if e.y0 > e.y1 {
				e = edge{e.x1, e.y1, e.x0, e.y0, -1}
			}
			edges = append(edges, e)
		}
	}
	type crossing struct {
		x   float64
		dir int
	}
	const samples = 64
	cover := make([]float64, w*h)
	var xs []crossing
	for y := 0; y < h; y++ {
		for s := 0; s < samples; s++ {
			sy := float64(y) + (float64(s)+0.5)/samples
			xs = xs[:0]
			for _, e := range edges {
				if e.y0 <= sy && sy < e.y1 {
					xs = append(xs, crossing{e.x0 + (sy-e.y0)*(e.x1-e.x0)/(e.y1-e.y0), e.dir})
				}
			}
			sort.Slice(xs, func(i, j int) bool { return xs[i].x < xs[j].x })
			winding := 0
			for i := 0; i+1 < len(xs); i++ {
				winding += xs[i].dir
				if winding == 0 {
					continue
				}
				left, right := math.Max(0, xs[i].x), math.Min(float64(w), xs[i+1].x)
				for x := int(left); float64(x) < right; x++ {
					cover[y*w+x] += (math.Min(right, float64(x+1)) - math.Max(left, float64(x))) / samples
				}
			}
		}
	}
	return cover
}

// TestScannerGVCoverage fills random simple polygons and compares the alpha
// the scanner writes with a reference rasterizer. The polygons include small
// shapes, canvas-sized shapes and shapes that cross every canvas edge, on
// destinations whose bounds do and do not start at the origin.
//
// Every canvas is larger than 512 pixels on a side. At that size and below
// the vector rasterizer uses fixed point arithmetic for the whole canvas,
// which misplaces long edges by more than any useful tolerance.
func TestScannerGVCoverage(t *testing.T) {
	// The reference samples 64 scanlines a pixel, so allow for its error and
	// for the rasterizer's own rounding. A misplaced edge is off by far more.
	const tolerance = 8
	for _, size := range []image.Point{{640, 480}, {300, 900}, {513, 200}, {1320, 798}} {
		for _, origin := range []image.Point{{}, {17, 23}} {
			size, origin := size, origin
			t.Run(fmt.Sprintf("%dx%d/%v", size.X, size.Y, origin), func(t *testing.T) {
				t.Parallel()
				rect := image.Rectangle{Min: origin, Max: origin.Add(size)}
				random := rand.New(rand.NewSource(42))
				for shape := 0; shape < 24; shape++ {
					img := image.NewAlpha(rect)
					sc := NewScannerGV(size.X, size.Y, img, rect)
					sc.SetColor(color.Opaque)
					extent := 12
					switch shape % 3 {
					case 1:
						extent = size.X / 3
					case 2:
						extent = size.X
					}
					// A star-shaped polygon about (cx, cy): simple, so the winding
					// rule is unambiguous in every pixel.
					cx := float64(random.Intn(size.X+100) - 50)
					cy := float64(random.Intn(size.Y+100) - 50)
					var contour []fixed.Point26_6
					for i := 0; i < 9; i++ {
						angle := (float64(i) + random.Float64()*0.8) * 2 * math.Pi / 9
						radius := float64(extent) * (0.2 + 0.8*random.Float64()) / 2
						contour = append(contour, fixed.Point26_6{
							X: fixed.Int26_6((cx + radius*math.Cos(angle)) * 64),
							Y: fixed.Int26_6((cy + radius*math.Sin(angle)) * 64),
						})
					}
					sc.Start(contour[0])
					for _, p := range contour[1:] {
						sc.Line(p)
					}
					sc.Line(contour[0])
					contours := [][]fixed.Point26_6{contour}
					sc.Draw()
					want := windingCoverage(size.X, size.Y, contours)
					for i, got := range img.Pix {
						if d := float64(got) - 255*want[i]; d < -tolerance || d > tolerance {
							t.Fatalf("shape %d pixel %d,%d: alpha %d, reference %.1f",
								shape, i%size.X, i/size.X, got, 255*want[i])
						}
					}
				}
			})
		}
	}
}

// TestScannerGVOrigin checks that path coordinates are relative to the
// destination's min corner, and that the source is sampled at the path
// coordinate plus Offset, wherever the destination's bounds start.
func TestScannerGVOrigin(t *testing.T) {
	for _, origin := range []image.Point{{}, {17, 23}, {-40, 9}} {
		img := image.NewRGBA(image.Rectangle{Min: origin, Max: origin.Add(image.Pt(100, 80))})
		sc := NewScannerGV(100, 80, img, img.Bounds())
		sc.SetColor(ColorFunc(func(x, y int) color.Color {
			return color.RGBA{R: uint8(x), G: uint8(y), A: 255}
		}))
		sc.Offset = image.Pt(7, 100)
		sc.Start(fixed.P(30, 20))
		sc.Line(fixed.P(60, 20))
		sc.Line(fixed.P(60, 50))
		sc.Line(fixed.P(30, 50))
		sc.Line(fixed.P(30, 20))
		sc.Draw()
		// Path pixel (40,30) is inside the square; (10,10) is outside.
		if got, want := img.RGBAAt(origin.X+40, origin.Y+30), (color.RGBA{R: 47, G: 130, A: 255}); got != want {
			t.Errorf("origin %v: inside pixel is %v, want %v", origin, got, want)
		}
		if got := img.RGBAAt(origin.X+10, origin.Y+10); got != (color.RGBA{}) {
			t.Errorf("origin %v: outside pixel is %v, want transparent", origin, got)
		}
	}
}
