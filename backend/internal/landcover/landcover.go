// Package landcover measures the built-up (impervious) fraction of a small
// bounding box from high-resolution satellite imagery tiles (Esri World
// Imagery, free access, no key). Pixels are classified into vegetation,
// water and impervious (rooftops, roads, bare/gray surfaces); the
// impervious share replaces the population-based proxy as model input.
package landcover

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"time"
)

// Zoom 17 ≈ 1.2 m/pixel at mid-latitudes — enough to resolve rooftops.
const zoom = 17

// Result reports the measured built-up signal for one bbox.
type Result struct {
	Fraction        float64 `json:"fraction"`          // impervious fraction 0..1
	ImperviousPixels int    `json:"impervious_pixels"`
	TotalPixels     int     `json:"total_pixels"`
	Tiles           int     `json:"tiles"`
	Source          string  `json:"source"` // "satellite_imagery"
}

// Client fetches imagery tiles.
type Client struct {
	BaseURL string
	Client  *http.Client
}

func New() *Client {
	return &Client{
		BaseURL: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile",
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// BuiltUpFraction measures the impervious fraction inside the bbox
// (south, west, north, east; decimal degrees).
func (c *Client) BuiltUpFraction(ctx context.Context, south, west, north, east float64) (*Result, error) {
	xMin, yNorth := latLonToTile(north, west)
	xMax, ySouth := latLonToTile(south, east)
	if xMax < xMin {
		xMin, xMax = xMax, xMin
	}
	yMin, yMax := yNorth, ySouth // tile y grows southward: north has the smaller y
	// Cap the request size: the analysis bbox (~1.2 km) spans up to 6×6
	// tiles at z17 depending on latitude.
	if (xMax-xMin+1)*(yMax-yMin+1) > 36 {
		return nil, fmt.Errorf("bbox too large for imagery sampling (max 36 tiles)")
	}

	impervious, total, tiles := 0, 0, 0
	for ty := yMin; ty <= yMax; ty++ {
		for tx := xMin; tx <= xMax; tx++ {
			img, err := c.fetchTile(ctx, zoom, tx, ty)
			if err != nil {
				return nil, err
			}
			tiles++
			pi, pt := countImpervious(img)
			impervious += pi
			total += pt
		}
	}
	if total == 0 {
		return nil, fmt.Errorf("no image pixels sampled")
	}
	// Bounded so pure-asphalt or pure-forest tiles stay usable as model input.
	raw := float64(impervious) / float64(total)
	frac := math.Min(0.85, math.Max(0.05, raw))
	return &Result{
		Fraction:         math.Round(frac*1000) / 1000,
		ImperviousPixels: impervious,
		TotalPixels:      total,
		Tiles:            tiles,
		Source:           "satellite_imagery",
	}, nil
}

func (c *Client) fetchTile(ctx context.Context, z, x, y int) (image.Image, error) {
	u := fmt.Sprintf("%s/%d/%d/%d", c.BaseURL, z, x, y)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tile %d/%d/%d: status %d", z, x, y, resp.StatusCode)
	}
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("tile %d/%d/%d decode: %w", z, x, y, err)
	}
	return img, nil
}

// countImpervious classifies pixels in HSV space: green/yellow-green
// (vegetation) and blue (water) are pervious; very dark pixels are skipped;
// everything else — gray rooftops, asphalt, red-tile roofs, bare soil —
// counts as impervious. Hue/saturation thresholds calibrated against
// known urban (Mumbai core ≈ 75%) and rural tiles.
func countImpervious(img image.Image) (impervious, total int) {
	b := img.Bounds()
	for py := b.Min.Y; py < b.Max.Y; py++ {
		for px := b.Min.X; px < b.Max.X; px++ {
			r, g, bl, _ := img.At(px, py).RGBA()
			h, s, v := hsv(float64(r>>8), float64(g>>8), float64(bl>>8))
			if v < 20 {
				continue // shadow / missing data — excluded from total
			}
			total++
			if (h >= 60 && h < 180 && s >= 0.12) || (h >= 45 && h < 60 && s >= 0.25) {
				continue // vegetation
			}
			if h >= 180 && h < 260 && s >= 0.15 {
				continue // water
			}
			impervious++
		}
	}
	return impervious, total
}

func hsv(r, g, b float64) (h, s, v float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v = mx
	if mx == 0 {
		return 0, 0, 0
	}
	s = (mx - mn) / mx
	if s == 0 {
		return 0, 0, v
	}
	d := mx - mn
	switch mx {
	case r:
		h = 60 * math.Mod((g-b)/d, 6)
	case g:
		h = 60 * ((b-r)/d + 2)
	default:
		h = 60 * ((r-g)/d + 4)
	}
	if h < 0 {
		h += 360
	}
	return h, s, v
}

// latLonToTile converts lat/lon to slippy tile coordinates.
func latLonToTile(lat, lon float64) (x, y int) {
	n := math.Pow(2, float64(zoom))
	xt := (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180
	yt := (1.0 - math.Log(math.Tan(latRad)+1/math.Cos(latRad))/math.Pi) / 2.0 * n
	return int(math.Floor(xt)), int(math.Floor(yt))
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
