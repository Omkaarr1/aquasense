package terrain

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func terrariumPNG(h func(x, y int) float64, size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			elev := h(x, y)
			v := int(math.Round((elev + 32768.0) * 256.0))
			r := uint8((v >> 16) & 0xFF)
			g := uint8((v >> 8) & 0xFF)
			b := uint8(v & 0xFF)
			img.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestTerrariumHeightDecode(t *testing.T) {
	// Round-trip: encode elevation → terrarium bytes → decode.
	for _, elev := range []float64{-200, 0, 100, 4321.5, 8000} {
		v := int(math.Round((elev + 32768.0) * 256.0))
		r := uint8((v >> 16) & 0xFF)
		g := uint8((v >> 8) & 0xFF)
		b := uint8(v & 0xFF)
		got := terrariumHeight(r, g, b)
		if math.Abs(got-elev) > 1.0/256.0+1e-9 {
			t.Fatalf("elev %f: got %f", elev, got)
		}
	}
	// elevation 0: v = 32768*256 = 8388608 = 0x800000
	got := terrariumHeight(0x80, 0x00, 0x00)
	if math.Abs(got-0.0) > 0.01 {
		t.Fatalf("expected ~0, got %f", got)
	}
}

func TestFetchGridAndAnalyze(t *testing.T) {
	// Synthetic tile: a cone-shaped hill (rises to NW, falls to SE)
	// centered so that flow directions point SE downhill.
	ts := 256
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// any tile returns same synthetic heightmap
		pngBytes := terrariumPNG(func(x, y int) float64 {
			dx := float64(x-ts/2) / 100
			dy := float64(y-ts/2) / 100
			return 500.0 + 50.0*(dx+dy) + 10.0*math.Sin(float64(x)/10)
		}, ts)
		w.Write(pngBytes)
	}))
	defer srv.Close()

	f := NewFetcher()
	f.BaseURL = srv.URL
	grid, err := f.FetchGrid(context.Background(), 19.07, 72.87, 13, 32)
	if err != nil {
		t.Fatalf("FetchGrid: %v", err)
	}
	if grid.Size != 32 || len(grid.Height) != 32 || len(grid.Height[0]) != 32 {
		t.Fatalf("bad grid dims: %d", grid.Size)
	}
	if grid.LatMin == 0 && grid.LatMax == 0 {
		t.Fatalf("bbox not populated")
	}
	if grid.CellMeters <= 0 || grid.CellMeters > 500 {
		t.Fatalf("implausible cell size: %f", grid.CellMeters)
	}

	m := Analyze(grid)
	if m.MinElev > m.MaxElev {
		t.Fatalf("min > max elevation")
	}
	if m.MeanSlope <= 0 {
		t.Fatalf("expected positive mean slope, got %f", m.MeanSlope)
	}
	// Flow accumulation at some cell should be >= 0; sinks may exist but many
	// cells must have a flow direction.
	negative := 0
	for r := range m.FlowDir {
		for c := range m.FlowDir[r] {
			if m.FlowDir[r][c] < 0 {
				negative++
			}
		}
	}
	if negative == 32*32 {
		t.Fatalf("all cells are sinks; D8 failed")
	}
	if m.LowPoint == nil {
		t.Fatalf("low point missing")
	}
}

func TestFlowAccumulationValley(t *testing.T) {
	// A tiny synthetic grid: flat plateau with a V-valley so all flow
	// converges to the middle bottom cell.
	g := &Grid{Size: 5, CellMeters: 10}
	g.Height = [][]float64{
		{10, 10, 9, 10, 10},
		{10, 9, 8, 9, 10},
		{9, 8, 7, 8, 9},
		{10, 9, 8, 9, 10},
		{10, 10, 9, 10, 10},
	}
	m := Analyze(g)
	// Center (2,2) is the sink; all 24 other cells should eventually drain there.
	if m.FlowAccum[2][2] < 20 {
		t.Fatalf("expected high accumulation at valley bottom, got %d", m.FlowAccum[2][2])
	}
	if m.FlowDir[2][2] != -1 {
		t.Fatalf("valley bottom should be a sink, got dir %d", m.FlowDir[2][2])
	}
}

func TestTileFor(t *testing.T) {
	x, y := tileFor(19.0760, 72.8777, 13)
	// Known: Mumbai z13 tile
	if x <= 0 || y <= 0 {
		t.Fatalf("bad tile coords: %d,%d", x, y)
	}
}
