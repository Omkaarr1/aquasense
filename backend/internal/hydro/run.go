package hydro

import (
	"fmt"
	"math"
	"sort"
)

const (
	// FloodDepthThresholdM is the event definition (plan §28): water depth
	// above this counts as flooding.
	FloodDepthThresholdM = 0.15
	// reference infiltration capacity of unsaturated soil, mm/h.
	refInfiltration = 25.0
)

// Run executes the hourly time-stepped model over the forecast horizon.
func Run(in Inputs) *Result {
	sat := clamp01(in.SoilSaturation)
	capMM := in.SoilCapacityMM
	if capMM <= 0 {
		capMM = 120
	}
	drainCapMM := in.DrainageCapacityMM
	if drainCapMM <= 0 {
		drainCapMM = 10
	}

	steps := len(in.HourlyPrecip)
	if steps > 72 {
		steps = 72
	}
	if in.RainForecastTotalMM == 0 {
		in.RainForecastTotalMM = sumFirst(in.HourlyPrecip, steps)
	}
	return simulate(in, sat, capMM, drainCapMM, steps)
}

func sumFirst(v []float64, n int) float64 {
	if n > len(v) {
		n = len(v)
	}
	s := 0.0
	for _, x := range v[:n] {
		if x > 0 {
			s += x
		}
	}
	return s
}

func simulate(in Inputs, sat, capMM, drainCapMM float64, steps int) *Result {
	n := in.Terrain.Size
	cellArea := in.Terrain.CellMeters * in.Terrain.CellMeters // m2
	drainCapM := drainCapMM / 1000.0                          // standing water removable per hour

	depth := make([][]float64, n)
	for i := range depth {
		depth[i] = make([]float64, n)
	}

	res := &Result{Mechanism: "none"}
	peakRunoff := 0.0
	totalRunoff := 0.0
	rainMax := 0.0
	rainTotal := 0.0
	rain24 := 0.0
	thresholdHour := -1.0

	horizons := map[int]bool{1: true, 3: true, 6: true, 12: true, 24: true}

	// ---- time-stepped simulation ----
	for t := 0; t < steps; t++ {
		rain := 0.0
		if t < len(in.HourlyPrecip) {
			rain = math.Max(0, in.HourlyPrecip[t])
		}
		et0 := 0.0
		if t < len(in.HourlyET0) {
			et0 = math.Max(0, in.HourlyET0[t])
		}
		rainTotal += rain
		if t < 24 {
			rain24 += rain
		}
		if rain > rainMax {
			rainMax = rain
		}

		// Soil moisture accounting: saturation rises with rain, falls with ET0.
		sat = clamp01(sat + (rain-et0)/capMM)

		// Rainfall-to-runoff (plan §14): infiltration shrinks as soil saturates.
		infilCap := refInfiltration * (1 - sat) * (1 - in.ImperviousFraction)
		runoffMM := math.Max(0, rain-infilCap) + in.ImperviousFraction*rain
		if runoffMM > peakRunoff {
			peakRunoff = runoffMM
		}
		totalRunoff += runoffMM

		// Add runoff uniformly as a water layer. mm -> m: /1000.
		layerM := runoffMM / 1000.0
		for r := 0; r < n; r++ {
			for c := 0; c < n; c++ {
				depth[r][c] += layerM
			}
		}

		// Routing (plan §16, §19): each cell passes a fraction of its water
		// downhill along D8. Sinks keep water. Drainage removes water.
		flowFrac := 0.6 // fraction of surplus water moved downhill per hour
		newDepth := make([][]float64, n)
		for i := range newDepth {
			newDepth[i] = make([]float64, n)
			copy(newDepth[i], depth[i])
		}
		for r := 0; r < n; r++ {
			for c := 0; c < n; c++ {
				d := in.Terrain.FlowDir[r][c]
				// drainage (soil/urban drainage) removes up to drainCapM
				drainLoss := math.Min(depth[r][c], drainCapM)
				newDepth[r][c] -= drainLoss
				movable := (depth[r][c] - drainLoss) * flowFrac
				if d < 0 {
					continue // depression: water accumulates
				}
				nr, nc := r+dRow[d], c+dCol[d]
				if nr < 0 || nr >= n || nc < 0 || nc >= n {
					continue
				}
				newDepth[r][c] -= movable
				newDepth[nr][nc] += movable
			}
		}
		depth = newDepth
		// numerical safety: clamp tiny negatives
		for r := 0; r < n; r++ {
			for c := 0; c < n; c++ {
				if depth[r][c] < 0 {
					depth[r][c] = 0
				}
			}
		}

		if h := float64(t + 1); horizons[int(h)] {
			snap := snapshot(h, depth, cellArea)
			res.DepthMaps = append(res.DepthMaps, snapshotMap(h, depth))
			snap.Probability = horizonProbability(in, depth, h, sat, rain)
			res.Timeline = append(res.Timeline, snap)
			if thresholdHour < 0 && snap.MaxDepth >= FloodDepthThresholdM {
				thresholdHour = h - 1 + 0.5
			}
		}
	}

	// Ensure all horizons exist even for short forecasts.
	for _, h := range []float64{1, 3, 6, 12, 24} {
		if h > float64(steps) {
			res.Timeline = append(res.Timeline, HorizonPoint{
				HorizonHours: h,
				Probability:  horizonProbability(in, depth, h, sat, 0),
			})
		}
	}
	sort.Slice(res.Timeline, func(i, j int) bool {
		return res.Timeline[i].HorizonHours < res.Timeline[j].HorizonHours
	})

	res.PeakRunoff = peakRunoff
	res.TotalRunoffMM = totalRunoff
	res.SoilSatFinal = sat
	res.Rain24hMM = rain24
	res.RainForecastTotalMM = rainTotal
	res.RainMaxIntensityMMH = rainMax
	res.DepthGrid = depth
	res.TimeToThresholdH = thresholdHour
	res.MechanismProb = classifyMechanism(in, peakRunoff, rainMax)
	res.Mechanism = argmaxMechanism(res.MechanismProb)
	res.Factors = rankFactors(in, res, rainMax, peakRunoff)
	return res
}

func snapshot(h float64, depth [][]float64, cellArea float64) HorizonPoint {
	n := len(depth)
	mid := n / 2
	affected := 0
	maxD := 0.0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if depth[r][c] > maxD {
				maxD = depth[r][c]
			}
			if depth[r][c] >= FloodDepthThresholdM {
				affected++
			}
		}
	}
	frac := float64(affected) / float64(n*n)
	return HorizonPoint{
		HorizonHours:     h,
		ExpectedDepth:    depth[mid][mid],
		MaxDepth:         maxD,
		AffectedFraction: frac,
		AffectedAreaKm2:  frac * float64(n) * float64(n) * cellArea / 1e6,
	}
}

func snapshotMap(h float64, depth [][]float64) DepthMap {
	n := len(depth)
	d := make([][]float64, n)
	for i := range d {
		d[i] = make([]float64, n)
		copy(d[i], depth[i])
	}
	return DepthMap{HorizonHours: h, Depth: d}
}

// horizonProbability blends the pluvial (standing water + rainfall intensity)
// and fluvial (river) signals into a time-dependent flood probability
// (plan §26-27).
func horizonProbability(in Inputs, depth [][]float64, h float64, sat, rainAtH float64) float64 {
	n := len(depth)
	mid := n / 2

	// Pluvial signal.
	affected := 0
	maxD := 0.0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if depth[r][c] > maxD {
				maxD = depth[r][c]
			}
			if depth[r][c] >= FloodDepthThresholdM {
				affected++
			}
		}
	}
	frac := float64(affected) / float64(n*n)
	centerDepth := depth[mid][mid]
	pluvial := logistic(
		4.0*(maxD/FloodDepthThresholdM-1) +
			6.0*(frac-0.05) +
			4.0*(centerDepth/FloodDepthThresholdM-0.5) +
			4.0*(rainAtH/20-0.5))

	// Fluvial signal: GloFAS ensemble-max discharge (the early-warning
	// series) vs the historical distribution at this horizon, gated by
	// three reality checks:
	//   1. enough history for the percentile to be meaningful (>= 30 days),
	//   2. river significance — a swing on a 1 m3/s creek is noise, while the
	//      same relative swing on a major river matters (log-size weight),
	//   3. wetness — a river above its normal level with no rain in the
	//      catchment is a weak flood signal.
	// A sustained-spate bonus captures slow fluvial floods: when a river has
	// been running persistently high (as during danger-mark events), risk
	// stays elevated even below its monsoon record.
	fluvial := 0.0
	if in.River.Available && len(in.River.HistQ) >= 30 {
		q := forecastQMaxAt(in.River, h)
		p95 := percentileAt(in.River.HistQ, 0.95)
		p50 := percentileAt(in.River.HistQ, 0.50)
		if q > 0 && p95 > 0 {
			utilH := q / p95
			sig := riverSignificance(p95)
			// The wetness gate uses LOCAL rain; but a major river's discharge
			// already integrates upstream catchment rain. Trust the gauge more
			// as the river gets larger.
			wet := clamp01(0.15 + in.RainForecastTotalMM/60 + rainAtH/15)
			wetEff := wet + (1-wet)*sig
			spate := sustainedSpate(in.River.HistQ, p50)
			fluvial = clamp01(logistic(3.0*(utilH-1.0))+0.25*spate) * sig * wetEff
		}
	}

	// Saturation raises susceptibility.
	satBoost := 0.15 * sat

	p := 1 - (1-clamp01(pluvial))*(1-clamp01(fluvial))
	p = clamp01(p + satBoost*(1-p))
	return p
}

func forecastQAt(r RiverInfo, h float64) float64 {
	if len(r.ForecastQ) == 0 {
		return r.CurrentQ
	}
	idx := int(h / 24.0)
	if idx >= len(r.ForecastQ) {
		idx = len(r.ForecastQ) - 1
	}
	return r.ForecastQ[idx]
}

// forecastQMaxAt returns the ensemble-max discharge at the horizon, falling
// back to the ensemble mean when max is unavailable.
func forecastQMaxAt(r RiverInfo, h float64) float64 {
	if len(r.ForecastQMax) == 0 {
		return forecastQAt(r, h)
	}
	idx := int(h / 24.0)
	if idx >= len(r.ForecastQMax) {
		idx = len(r.ForecastQMax) - 1
	}
	return r.ForecastQMax[idx]
}

// sustainedSpate returns 1 when the river has been running persistently high
// over the last two weeks (>= 1.3x its median discharge on most days) — the
// signature of slow fluvial floods where water stays above bankfull.
func sustainedSpate(hist []float64, median float64) float64 {
	return clamp01(float64(SpateDays(hist, median)) / 9.0)
}

// SpateDays counts how many of the last 14 days the discharge exceeded
// 1.3x the median — an exported, human-readable persistence indicator.
func SpateDays(hist []float64, median float64) int {
	if len(hist) == 0 || median <= 0 {
		return 0
	}
	n := 14
	if len(hist) < n {
		n = len(hist)
	}
	high := 0
	for _, v := range hist[len(hist)-n:] {
		if v > 1.3*median {
			high++
		}
	}
	return high
}

func maxHist(q []float64) float64 {
	m := 0.0
	for _, v := range q {
		if v > m {
			m = v
		}
	}
	if m == 0 {
		return 1
	}
	return m
}

// percentileAt returns the p-quantile of the values (0<p<=1).
func percentileAt(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	idx := int(p * float64(len(sorted)-1))
	return sorted[idx]
}

func logistic(x float64) float64 {
	return 1 / (1 + math.Exp(-x))
}

// riverSignificance weights the fluvial signal by absolute river size.
// GloFAS relative swings on tiny creeks (< ~10 m3/s) are noise; the same
// relative swing on a major river is exactly what floods a basin.
// 0 for creeks, ~1 for rivers with p95 discharge in the thousands.
func riverSignificance(p95Q float64) float64 {
	if p95Q <= 0 {
		return 0
	}
	return clamp01((math.Log10(p95Q) - 1.0) / 2.2)
}

// classifyMechanism assigns probabilities over flood mechanisms (plan §21).
func classifyMechanism(in Inputs, peakRunoff, rainMax float64) map[string]float64 {
	pluvial := logistic(0.8*(rainMax-8) + 2.0*(satOf(in)-0.6))
	flash := logistic(1.0*(rainMax-20) + 1.5*(in.Terrain.MeanSlope-0.05))
	fluvial := 0.0
	if in.River.Available && len(in.River.HistQ) >= 30 && in.River.Utilization > 0.8 {
		p95 := percentileAt(in.River.HistQ, 0.95)
		sig := riverSignificance(p95)
		wet := clamp01(0.15 + in.RainForecastTotalMM/60)
		wetEff := wet + (1-wet)*sig
		fluvial = logistic(4.0*(in.River.Utilization-0.8)) * sig * wetEff
	}
	compound := math.Min(pluvial, fluvial) * 1.4
	none := 1 - math.Max(pluvial, math.Max(flash, fluvial))

	m := map[string]float64{
		"pluvial": math.Max(0, pluvial),
		"flash":   math.Max(0, flash),
		"fluvial": math.Max(0, fluvial),
		"compound": math.Max(0, compound),
		"none":    math.Max(0, none),
	}
	normalize(m)
	return m
}

func satOf(in Inputs) float64 { return clamp01(in.SoilSaturation) }

func argmaxMechanism(m map[string]float64) string {
	best, bestV := "none", -1.0
	bestNonNone, bestNonNoneV := "", 0.0
	for k, v := range m {
		if v > bestV {
			best, bestV = k, v
		}
		if k != "none" && v > bestNonNoneV {
			bestNonNone, bestNonNoneV = k, v
		}
	}
	// Prefer naming a real mechanism when it carries meaningful weight —
	// an "Elevated" urgency with mechanism "none" is inconsistent messaging.
	if best == "none" && bestNonNoneV >= 0.25 {
		return bestNonNone
	}
	return best
}

func normalize(m map[string]float64) {
	sum := 0.0
	for _, v := range m {
		sum += v
	}
	if sum <= 0 {
		m["none"] = 1
		return
	}
	for k := range m {
		m[k] /= sum
	}
}

// rankFactors builds the explainable factor list (plan §46).
func rankFactors(in Inputs, res *Result, rainMax, peakRunoff float64) []Factor {
	f := []Factor{}
	if rainMax >= 2 {
		f = append(f, Factor{
			Name: "Rainfall intensity",
			Detail: fmt.Sprintf("Peak forecast intensity %.1f mm/h", rainMax),
			Weight: clamp01(rainMax / 30),
		})
	}
	if res.Rain24hMM >= 10 {
		f = append(f, Factor{
			Name: "Rainfall accumulation",
			Detail: fmt.Sprintf("%.1f mm expected within 24 h", res.Rain24hMM),
			Weight: clamp01(res.Rain24hMM / 100),
		})
	}
	if satOf(in) >= 0.4 {
		f = append(f, Factor{
			Name: "Soil saturation",
			Detail: fmt.Sprintf("Soil saturation at %.0f%%", satOf(in)*100),
			Weight: clamp01((satOf(in) - 0.3) / 0.7),
		})
	}
	if peakRunoff >= 1 {
		f = append(f, Factor{
			Name: "Surface runoff",
			Detail: fmt.Sprintf("Peak runoff %.1f mm/h", peakRunoff),
			Weight: clamp01(peakRunoff / 20),
		})
	}
	if in.River.Available && in.River.Utilization >= 0.5 {
		f = append(f, Factor{
			Name: "River capacity utilization",
			Detail: fmt.Sprintf("Forecast discharge is %.0f%% of the 1-in-2-year reference level", in.River.Utilization*100),
			Weight: clamp01(in.River.Utilization),
		})
	}
	if in.Terrain.LowPoint != nil {
		lp := lowPointScore(in.Terrain)
		if lp >= 0.2 {
			f = append(f, Factor{
				Name: "Low-lying terrain",
				Detail: fmt.Sprintf("%.0f%% of the area is a local depression", lp*100),
				Weight: clamp01(lp),
			})
		}
	}
	if res.TotalRunoffMM > 0 && in.ImperviousFraction >= 0.3 {
		f = append(f, Factor{
			Name: "Limited infiltration",
			Detail: fmt.Sprintf("Impervious surface fraction ~%.0f%%", in.ImperviousFraction*100),
			Weight: in.ImperviousFraction,
		})
	}
	sort.Slice(f, func(i, j int) bool { return f[i].Weight > f[j].Weight })
	return f
}

func lowPointScore(t TerrainInfo) float64 {
	n := t.Size
	sum := 0
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if t.LowPoint[r][c] > 0.3 {
				sum++
			}
		}
	}
	return float64(sum) / float64(n*n)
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
