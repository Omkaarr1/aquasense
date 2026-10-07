package terrain

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"time"
)

// Grid is an elevation grid covering a small bounding box, rows top→bottom
// (north→south), columns west→east.
type Grid struct {
	Size   int       `json:"size"`              // cells per side
	Height [][]float64 `json:"heights"`         // meters
	LatMin float64 `json:"lat_min"`
	LatMax float64 `json:"lat_max"`
	LonMin float64 `json:"lon_min"`
	LonMax float64 `json:"lon_max"`
	CellMeters float64 `json:"cell_meters"` // approx cell size in meters
}

// Fetcher retrieves terrain elevation from AWS Terrarium tiles.
type Fetcher struct {
	BaseURL string
	Client  *http.Client
}

func NewFetcher() *Fetcher {
	return &Fetcher{
		BaseURL: "https://s3.amazonaws.com/elevation-tiles-prod/terrarium",
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// slippy tile coordinates for lat/lon at zoom.
func tileFor(lat, lon float64, zoom int) (x, y int) {
	n := math.Pow(2, float64(zoom))
	xt := (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180
	yt := (1.0 - math.Log(math.Tan(latRad)+1/math.Cos(latRad))/math.Pi) / 2.0 * n
	return int(math.Floor(xt)), int(math.Floor(yt))
}

// FetchGrid builds a Size x Size elevation grid centered on (lat, lon) using
// Terrarium tiles at the given zoom. The grid spans roughly `spanKm` kilometers.
func (f *Fetcher) FetchGrid(ctx context.Context, lat, lon float64, zoom, size int) (*Grid, error) {
	if size < 8 || size > 256 {
		return nil, fmt.Errorf("unsupported grid size %d", size)
	}
	// Determine tiles needed: enough tiles to cover spanKm around the point.
	// Choose tiles so that the point sits inside a 3x3 tile neighborhood at z13.
	cx, cy := tileFor(lat, lon, zoom)
	tiles := make(map[[2]int]image.Image)
	for dx := -1; dx <= 1; dx++ {
		for dy := -1; dy <= 1; dy++ {
			tx, ty := cx+dx, cy+dy
			if ty < 0 || ty >= (1<<zoom) {
				continue
			}
			if tx < 0 {
				tx += 1 << zoom
			}
			if tx >= 1<<zoom {
				tx -= 1 << zoom
			}
			img, err := f.fetchTile(ctx, zoom, tx, ty)
			if err != nil {
				return nil, err
			}
			tiles[[2]int{tx, ty}] = img
		}
	}

	// Compose 768x768 mosaic starting at tile (cx-1, cy-1).
	const ts = 256
	mosaic := image.NewRGBA(image.Rect(0, 0, 3*ts, 3*ts))
	baseX, baseY := cx-1, cy-1
	for tx := baseX; tx <= baseX+2; tx++ {
		for ty := baseY; ty <= baseY+2; ty++ {
			img, ok := tiles[[2]int{tx, ty}]
			if !ok {
				continue
			}
			ox := (tx - baseX) * ts
			oy := (ty - baseY) * ts
			drawTile(mosaic, img, ox, oy)
		}
	}

	// Pixel coordinate of (lat,lon) within the mosaic.
	px, py := pixelFor(lat, lon, zoom, baseX, baseY, ts)

	// Sample window: take a window of ~1 tile (256px) centered on the point,
	// resampled to size x size.
	half := ts / 2
	x0, y0 := px-half, py-half
	grid := &Grid{Size: size, Height: make([][]float64, size)}
	for r := 0; r < size; r++ {
		grid.Height[r] = make([]float64, size)
		for c := 0; c < size; c++ {
			sx := x0 + c*ts/size
			sy := y0 + r*ts/size
			latR, lonR := coordFor(sx, sy, zoom, baseX, baseY, ts)
			if r == 0 && c == 0 {
				grid.LatMax, grid.LonMin = latR, lonR
			}
			if r == size-1 && c == size-1 {
				grid.LatMin, grid.LonMax = latR, lonR
			}
			grid.Height[r][c] = sampleHeight(mosaic, sx, sy)
		}
	}
	midLat := (grid.LatMin + grid.LatMax) / 2
	grid.CellMeters = 111320.0 * math.Cos(midLat*math.Pi/180) * math.Abs(grid.LonMax-grid.LonMin) / float64(size-1)
	return grid, nil
}

func (f *Fetcher) fetchTile(ctx context.Context, zoom, x, y int) (image.Image, error) {
	u := fmt.Sprintf("%s/%d/%d/%d.png", f.BaseURL, zoom, x, y)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tile fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tile fetch: status %d for %s", resp.StatusCode, u)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytesReader(body))
	if err != nil {
		return nil, fmt.Errorf("tile decode: %w", err)
	}
	return img, nil
}

func drawTile(dst *image.RGBA, src image.Image, ox, oy int) {
	b := src.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(ox+x, oy+y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
}

// terrariumHeight decodes a terrarium pixel to elevation meters.
func terrariumHeight(r, g, b uint8) float64 {
	return float64(int(r)<<16|int(g)<<8|int(b))/256.0 - 32768.0
}

func sampleHeight(img *image.RGBA, x, y int) float64 {
	b := img.Bounds()
	px := clamp(x, b.Min.X, b.Max.X-1)
	py := clamp(y, b.Min.Y, b.Max.Y-1)
	c := img.RGBAAt(px, py)
	return terrariumHeight(c.R, c.G, c.B)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func pixelFor(lat, lon float64, zoom, baseX, baseY, ts int) (int, int) {
	n := math.Pow(2, float64(zoom))
	xf := (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180
	yf := (1.0 - math.Log(math.Tan(latRad)+1/math.Cos(latRad))/math.Pi) / 2.0 * n
	gx := int(xf*float64(ts)) - baseX*ts
	gy := int(yf*float64(ts)) - baseY*ts
	return gx, gy
}

func coordFor(px, py int, zoom, baseX, baseY, ts int) (float64, float64) {
	n := math.Pow(2, float64(zoom))
	gx := float64(px+baseX*ts) / float64(ts)
	gy := float64(py+baseY*ts) / float64(ts)
	lon := gx/n*360.0 - 180.0
	lat := math.Atan(math.Sinh(math.Pi*(1-2*gy/n))) * 180 / math.Pi
	return lat, lon
}

type byteReader struct{ b []byte }

func bytesReader(b []byte) io.Reader { return &byteReader{b} }
func (r *byteReader) Read(p []byte) (int, error) {
	if len(r.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.b)
	r.b = r.b[n:]
	return n, nil
}
