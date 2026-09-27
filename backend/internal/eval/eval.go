// Package eval replays the physical flood model against recorded historical
// flood events and measures probability quality (plan §29-31): Brier score,
// reliability bins, precision/recall at the 0.5 decision threshold, and a
// 2-parameter logistic calibration fit consumed by the analysis service.
//
// Ground truth lives in events.csv (embedded; # lines are comments):
//   name,date,lat,lon,flooded
//
// The dates in the seed file are documented monsoon events; verify and
// extend them for your regions of interest. Events older than the data
// window lose the river signal (GloFAS reanalysis covers ~92 days) and are
// evaluated pluvial-only, which is recorded per case.
//
// Known caveat (plan §32): the replay uses reanalysis of what actually
// fell, not the forecast that was available at the time, so scores are
// slightly optimistic. Treat them as an upper bound.
package eval

import (
	_ "embed"
	"encoding/csv"
	"fmt"
	"math"
	"strconv"
	"strings"
)

//go:embed events.csv
var eventsCSV string

// Event is one ground-truth record.
type Event struct {
	Name    string
	Date    string // YYYY-MM-DD
	Lat     float64
	Lon     float64
	Flooded bool
}

// LoadEvents parses the embedded events.csv.
func LoadEvents() ([]Event, error) {
	rd := csv.NewReader(strings.NewReader(eventsCSV))
	rd.Comment = '#'
	rows, err := rd.ReadAll()
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for i, row := range rows {
		if len(row) < 5 {
			continue
		}
		if i == 0 && strings.HasPrefix(row[0], "name") {
			continue
		}
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(row[2]), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
		flooded := strings.TrimSpace(row[4]) == "1"
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("event %q: bad lat/lon", row[0])
		}
		out = append(out, Event{Name: strings.TrimSpace(row[0]), Date: strings.TrimSpace(row[1]),
			Lat: lat, Lon: lon, Flooded: flooded})
	}
	return out, nil
}

// CaseResult is one replayed event.
type CaseResult struct {
	Event       Event
	Probability float64 // peak physical-model probability; valid only if Skipped == ""
	RiverUsed   bool
	Skipped     string // non-empty = not evaluated, reason
}

// Metrics summarizes probability quality.
type Metrics struct {
	N            int
	Brier        float64
	Precision    float64
	Recall       float64
	Reliability  []ReliabilityBin
	CalSlope     float64
	CalIntercept float64
}

// ReliabilityBin groups cases by predicted probability.
type ReliabilityBin struct {
	Lo, Hi   float64
	N        int
	MeanP    float64 // mean predicted
	Observed float64 // observed flood frequency
}

// Score computes Brier, precision/recall at 0.5 and reliability bins.
func Score(cases []CaseResult) Metrics {
	m := Metrics{}
	type scored struct {
		p    float64
		y    bool
	}
	var sc []scored
	for _, c := range cases {
		if c.Skipped != "" {
			continue
		}
		sc = append(sc, scored{c.Probability, c.Event.Flooded})
	}
	if len(sc) == 0 {
		return m
	}
	m.N = len(sc)

	sum := 0.0
	tp, fp, fn := 0, 0, 0
	for _, s := range sc {
		sum += (s.p - b2f(s.y)) * (s.p - b2f(s.y))
		if s.p >= 0.5 && s.y {
			tp++
		} else if s.p >= 0.5 && !s.y {
			fp++
		} else if s.p < 0.5 && s.y {
			fn++
		}
	}
	m.Brier = sum / float64(len(sc))
	if tp+fp > 0 {
		m.Precision = float64(tp) / float64(tp+fp)
	}
	if tp+fn > 0 {
		m.Recall = float64(tp) / float64(tp+fn)
	}

	bins := [][2]float64{{0, 0.2}, {0.2, 0.4}, {0.4, 0.6}, {0.6, 0.8}, {0.8, 1.01}}
	for _, b := range bins {
		bin := ReliabilityBin{Lo: b[0], Hi: b[1]}
		for _, s := range sc {
			if s.p >= b[0] && s.p < b[1] {
				bin.N++
				bin.MeanP += s.p
				bin.Observed += b2f(s.y)
			}
		}
		if bin.N > 0 {
			bin.MeanP /= float64(bin.N)
			bin.Observed /= float64(bin.N)
		}
		m.Reliability = append(m.Reliability, bin)
	}
	return m
}

// FitCalibration fits p̂ = logistic(slope·logit(p) + intercept) by gradient
// descent minimizing the Brier score. Returns slope, intercept.
func FitCalibration(cases []CaseResult) (float64, float64) {
	type scored struct {
		z float64 // logit(p)
		y bool
	}
	var sc []scored
	for _, c := range cases {
		if c.Skipped != "" {
			continue
		}
		p := math.Min(0.999, math.Max(0.001, c.Probability))
		sc = append(sc, scored{math.Log(p / (1 - p)), c.Event.Flooded})
	}
	if len(sc) < 5 {
		return 1, 0 // not enough data: identity calibration
	}
	slope, intercept := 1.0, 0.0
	lr := 0.05
	for iter := 0; iter < 3000; iter++ {
		gs, gi := 0.0, 0.0
		for _, s := range sc {
			ph := 1 / (1 + math.Exp(-(slope*s.z + intercept)))
			g := (ph - b2f(s.y)) * ph * (1 - ph)
			gs += g * s.z
			gi += g
		}
		gs /= float64(len(sc))
		gi /= float64(len(sc))
		slope -= lr * gs
		intercept -= lr * gi
	}
	// Guard against degenerate fits.
	if math.IsNaN(slope) || math.IsNaN(intercept) || slope <= 0 {
		return 1, 0
	}
	return math.Round(slope*1000) / 1000, math.Round(intercept*1000) / 1000
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
