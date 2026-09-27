// Command eval replays the physical flood model against recorded historical
// flood events (internal/eval/events.csv) and reports probability quality:
//
//	brier     — Brier score of the predicted probability (lower is better)
//	prec/rec  — precision and recall at the 0.5 decision threshold
//	reliab.   — observed flood frequency per predicted-probability bin
//	slope/int — fitted logistic calibration, written with -write-calib
//
// Each case replays the event window using archive reanalysis rainfall
// (what actually fell) — slightly optimistic vs a true hindcast, since the
// operational system only sees forecasts. River coverage is limited to the
// last ~92 days (GloFAS reanalysis window); older events are evaluated
// pluvial-only and marked.
//
// Usage: go run ./cmd/eval [-write-calib calibration.json]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"time"

	"flood-predictor/internal/eval"
	"flood-predictor/internal/hydro"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
)

func main() {
	writeCalib := flag.String("write-calib", "", "path to write calibration.json (e.g. calibration.json)")
	flag.Parse()

	events, err := eval.LoadEvents()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load events:", err)
		os.Exit(1)
	}

	terrainF := terrain.NewFetcher()
	archive := weather.NewArchiveClient()
	flood := weather.NewFloodClient()

	cases := []eval.CaseResult{}
	for _, ev := range events {
		cr := replay(context.Background(), terrainF, archive, flood, ev)
		cases = append(cases, cr)
		if cr.Skipped != "" {
			fmt.Printf("[skip ] %-28s %s (%s)\n", ev.Name, ev.Date, cr.Skipped)
			continue
		}
		riverNote := "pluvial-only"
		if cr.RiverUsed {
			riverNote = "with river"
		}
		fmt.Printf("[%s] %-28s %s  p=%.2f  truth=%d  (%s)\n",
			map[bool]string{true: " FLOOD", false: "noflood"}[ev.Flooded],
			ev.Name, ev.Date, cr.Probability, b2i(ev.Flooded), riverNote)
	}

	m := eval.Score(cases)
	fmt.Printf("\n=============== EVALUATION ===============\n")
	fmt.Printf("cases evaluated : %d\n", m.N)
	fmt.Printf("Brier score     : %.3f  (0 = perfect, 0.25 = always-0.5)\n", m.Brier)
	fmt.Printf("precision@0.5   : %.2f\n", m.Precision)
	fmt.Printf("recall@0.5      : %.2f\n", m.Recall)
	fmt.Println("\nreliability (predicted vs observed):")
	for _, b := range m.Reliability {
		if b.N > 0 {
			fmt.Printf("  [%.0f%%-%.0f%%)  n=%d  mean p=%.2f  observed=%.2f\n",
				b.Lo*100, b.Hi*100, b.N, b.MeanP, b.Observed)
		}
	}

	slope, intercept := eval.FitCalibration(cases)
	m.CalSlope, m.CalIntercept = slope, intercept
	fmt.Printf("\ncalibration fit : slope=%.3f intercept=%.3f\n", slope, intercept)
	if *writeCalib != "" {
		b, _ := json.MarshalIndent(map[string]float64{"slope": slope, "intercept": intercept}, "", "  ")
		if err := os.WriteFile(*writeCalib, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write calibration:", err)
			os.Exit(1)
		}
		fmt.Printf("written to %s — set CALIBRATION_PATH=%s to activate at runtime\n", *writeCalib, *writeCalib)
	}
}

// replay reconstructs the model's probability for one historical event.
func replay(ctx context.Context, tf *terrain.Fetcher, archive *weather.ArchiveClient, flood *weather.FloodClient, ev eval.Event) eval.CaseResult {
	cr := eval.CaseResult{Event: ev}

	day, err := time.Parse("2006-01-02", ev.Date)
	if err != nil {
		cr.Skipped = "bad date"
		return cr
	}

	// Rainfall window: day before through event day (72h max, matching the
	// operational simulation window).
	hourly, err := archive.GetHourlyRange(ctx, ev.Lat, ev.Lon, day.AddDate(0, 0, -1), day)
	if err != nil {
		cr.Skipped = "archive hourly: " + err.Error()
		return cr
	}
	if len(hourly) < 6 {
		cr.Skipped = "no hourly reanalysis"
		return cr
	}

	// Antecedent conditions: 30 days before the event.
	hist, err := archive.GetHistoricalRange(ctx, ev.Lat, ev.Lon, day.AddDate(0, 0, -31), day.AddDate(0, 0, -1))
	if err != nil {
		hist = &weather.Historical{}
	}
	sat := 0.3
	if len(hist.SoilMoisture) > 0 {
		last := hist.SoilMoisture[len(hist.SoilMoisture)-1]
		if last > 0 {
			sat = math.Min(0.95, math.Max(0, (last-0.10)/0.30))
		}
	}

	grid, err := tf.FetchGrid(ctx, ev.Lat, ev.Lon, 13, 48)
	if err != nil {
		cr.Skipped = "terrain: " + err.Error()
		return cr
	}
	tm := terrain.Analyze(grid)

	// River signal only when the GloFAS reanalysis window covers the event.
	river := hydro.RiverInfo{}
	floodDays := int(time.Since(day).Hours()/24) + 30
	if fd, err := flood.GetFlood(ctx, ev.Lat, ev.Lon, floodDays); err == nil {
		end := day.Format("2006-01-02")
		var histQ []float64
		qAtEvent := 0.0
		for i, t := range fd.HistTime {
			if i >= len(fd.HistDischarge) {
				break
			}
			if t <= end {
				histQ = append(histQ, fd.HistDischarge[i])
				if t == end {
					qAtEvent = fd.HistDischarge[i]
				}
			}
		}
		if len(histQ) >= 30 && qAtEvent > 0 {
			p95 := percentile(histQ, 0.95)
			if p95 > 0 {
				river = hydro.RiverInfo{
					Available: true, CurrentQ: qAtEvent, HistQ: histQ,
					Utilization: qAtEvent / p95,
				}
			}
		}
		cr.RiverUsed = river.Available
	}

	hr := hydro.Run(hydro.Inputs{
		HourlyPrecip:       hourly,
		SoilSaturation:     sat,
		SoilCapacityMM:     120,
		ImperviousFraction: 0.3,
		DrainageCapacityMM: 10,
		Terrain: hydro.TerrainInfo{
			Size: grid.Size, CellMeters: grid.CellMeters,
			Height: grid.Height, FlowDir: tm.FlowDir, FlowAccum: tm.FlowAccum,
			LowPoint: tm.LowPoint, MeanSlope: tm.MeanSlope,
			CenterElev: tm.CenterElev, MinElev: tm.MinElev,
		},
		River: river,
	})

	cr.Probability = 0
	for _, t := range hr.Timeline {
		if t.Probability > cr.Probability {
			cr.Probability = t.Probability
		}
	}
	return cr
}

func percentile(vals []float64, p float64) float64 {
	clean := make([]float64, 0, len(vals))
	for _, v := range vals {
		if v > 0 {
			clean = append(clean, v)
		}
	}
	if len(clean) == 0 {
		return 0
	}
	sort.Float64s(clean)
	idx := int(p * float64(len(clean)-1))
	return clean[idx]
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
