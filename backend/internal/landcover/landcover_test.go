package landcover

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

// tilePNG renders a 256×256 tile: left half vegetation-green, right half
// urban gray → expected impervious fraction ≈ 0.5.
func tilePNG() []byte {
	ts := 256
	img := image.NewRGBA(image.Rect(0, 0, ts, ts))
	for y := 0; y < ts; y++ {
		for x := 0; x < ts; x++ {
			if x < ts/2 {
				img.Set(x, y, color.RGBA{60, 130, 60, 255}) // vegetation
			} else {
				img.Set(x, y, color.RGBA{140, 140, 145, 255}) // urban gray
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestBuiltUpFraction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Path: /17/{y}/{x}
		var z, y, x int
		if _, err := fmt.Sscanf(r.URL.Path, "/%d/%d/%d", &z, &y, &x); err != nil {
			t.Errorf("bad tile path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(tilePNG())
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	// Small bbox spanning 2×2 tiles at z17.
	res, err := c.BuiltUpFraction(context.Background(), 26.759, 83.370, 26.762, 83.374)
	if err != nil {
		t.Fatalf("BuiltUpFraction: %v", err)
	}
	if res.Source != "satellite_imagery" {
		t.Fatalf("unexpected source %q", res.Source)
	}
	if res.Tiles < 1 || res.TotalPixels == 0 {
		t.Fatalf("no pixels sampled: %+v", res)
	}
	if res.Fraction < 0.35 || res.Fraction > 0.65 {
		t.Fatalf("fraction should be ≈0.5 for half-urban tile, got %f", res.Fraction)
	}
}

func TestBuiltUpFractionHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	if _, err := c.BuiltUpFraction(context.Background(), 0, 0, 0.001, 0.001); err == nil {
		t.Fatalf("expected error on 403")
	}
}

func TestBuiltUpFractionBBoxTooLarge(t *testing.T) {
	c := New()
	if _, err := c.BuiltUpFraction(context.Background(), 0, 0, 1, 1); err == nil {
		t.Fatalf("expected error for oversized bbox")
	}
}

func TestCountImpervious(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 6, 1))
	img.Set(0, 0, color.RGBA{60, 130, 60, 255})   // vegetation (hue 120)
	img.Set(1, 0, color.RGBA{140, 140, 145, 255}) // urban gray
	img.Set(2, 0, color.RGBA{40, 80, 160, 255})   // water (hue ~220)
	img.Set(3, 0, color.RGBA{8, 8, 8, 255})       // shadow (skipped)
	img.Set(4, 0, color.RGBA{170, 90, 70, 255})   // red-tile roof (impervious)
	img.Set(5, 0, color.RGBA{90, 120, 60, 255})   // olive vegetation
	imp, tot := countImpervious(img)
	if tot != 5 {
		t.Fatalf("shadow should be excluded from total, got %d", tot)
	}
	if imp != 2 {
		t.Fatalf("expected 2 impervious pixels (gray + red roof), got %d", imp)
	}
}
