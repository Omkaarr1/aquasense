// Command smoke runs one live analysis against the real public APIs and
// prints a summary. Usage: go run ./cmd/smoke -name "Mumbai" -lat 19.076 -lon 72.877
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"flood-predictor/internal/analysis"
	"flood-predictor/internal/config"
	"flood-predictor/internal/jev"
	"flood-predictor/internal/landcover"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
)

func main() {
	name := flag.String("name", "Selected location", "place name")
	lat := flag.Float64("lat", 19.0760, "latitude")
	lon := flag.Float64("lon", 72.8777, "longitude")
	mode := flag.String("mode", "loop", "jev decision mode: loop | chain")
	flag.Parse()

	cfg := config.Load()
	svc := analysis.NewService(
		weather.NewGeocoder(),
		weather.NewForecastClient(),
		weather.NewArchiveClient(),
		weather.NewFloodClient(),
		weather.NewEnsembleClient(),
		terrain.NewFetcher(),
		jev.New(cfg.CmdAPIKey),
		cfg.CmdAPIKey != "",
	)
	svc.JevMode = *mode
	svc.Land = landcover.New()
	svc.Calib = analysis.LoadCalibration(cfg.CalibrationPath)
	res, err := svc.Analyze(context.Background(), analysis.LocationInfo{
		Name: *name, Lat: *lat, Lon: *lon,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "smoke failed:", err)
		os.Exit(1)
	}
	out := map[string]any{
		"location":          res.Location,
		"terrain_center_m":  res.Terrain.CenterElev,
		"rain24_mm":         res.Weather.Rain24hMM,
		"soil_saturation":   res.Weather.SoilSaturation,
		"river":             res.River,
		"final_probability": res.FinalProbability,
		"severity":          res.Severity,
		"mechanism":         res.Mechanism,
		"onset_h":           res.ExpectedOnsetH,
		"confidence":        res.Confidence,
		"jev_available":     res.Jev.Available,
		"jev_error":         res.Jev.Error,
		"jev_answers":       res.Jev.Answers,
		"timeline":          res.Timeline,
		"data_quality":      res.DataQuality,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(out)
}
