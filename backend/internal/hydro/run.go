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
	prevCum := 0.0

	// Depth map snapshots are kept at the 5 reportable horizons only;
	// the timeline itself is hourly.
	mapHorizons := map[int]bool{1: true, 3: true, 6: true, 12: true, 24: true}
	reportHours := 24
	if steps < reportHours {
		reportHours = steps
	}

	// Fluvial inundation layer: GloFAS discharge above the bankfull
	// reference (p95 of history) spreads floodwater into the terrain's
	// depressions. Depth scales with the surge; the water recedes slowly
	// when the stage falls. This is what makes river-driven events — where
	// local rain may be zero — show up in the depth grid, chart and map.
	riverP95 := 0.0
	riverOK := in.River.Available && len(in.River.HistQ) >= 30
	if riverOK {
		riverP95 = percentileAt(in.River.HistQ, 0.95)
	}
	fluvialDepth := make([][]float64, n)
	for i := range fluvialDepth {
		fluvialDepth[i] = make([]float64, n)
	}
	fluvialTarget := func(h float64) float64 {
		if !riverOK || riverP95 <= 0 {
			return 0
		}
		excess := forecastQMaxAt(in.River, h)/riverP95 - 1.0
		return math.Min(2.5, 1.2*math.Max(0, excess))
	}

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
				// Overland flow routes first: 60% of whatever is here
				// moves downhill this hour.
				movable := depth[r][c] * flowFrac
				// drainage (soil/urban drainage) then removes up to
				// drainCapM of what stays — but depressions have no
				// gravity outlet, so water ponds there and persists
				// (up to 95% less drainage at the strongest low points,
				// ~0.5 mm/h residual infiltration under a pond).
				drainLoss := math.Min(depth[r][c]-movable, drainCapM)
				if lp := in.Terrain.LowPoint; lp != nil && len(lp) == n && len(lp[r]) == n {
					drainLoss *= 1 - 0.95*clamp01(lp[r][c])
				}
				newDepth[r][c] -= drainLoss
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
		// Numerical safety: clamp tiny negatives, then apply depression
		// storage. A cell can only hold so much water before the excess
		// either spills downhill (flow cells) or spreads across the wider
		// depression footprint / infiltrates (terminal sinks). Without this
		// cap, repeated routing funnels a whole day's runoff into a handful
		// of cells and produces absurd multi-meter depths.
		for r := 0; r < n; r++ {
			for c := 0; c < n; c++ {
				if newDepth[r][c] < 0 {
					newDepth[r][c] = 0
					continue
				}
				lp := 0.0
				if in.Terrain.LowPoint != nil && len(in.Terrain.LowPoint) == n && len(in.Terrain.LowPoint[r]) == n {
					lp = clamp01(in.Terrain.LowPoint[r][c])
				}
				storage := 0.05 + 0.30*lp // m: ground roughness + depression depth
				if newDepth[r][c] <= storage {
					continue
				}
				excess := newDepth[r][c] - storage
				newDepth[r][c] = storage
				d := in.Terrain.FlowDir[r][c]
				if d < 0 {
					continue // terminal sink: excess dissipates
				}
				nr, nc := r+dRow[d], c+dCol[d]
				if nr < 0 || nr >= n || nc < 0 || nc >= n {
					continue
				}
				newDepth[nr][nc] += excess
			}
		}
		depth = newDepth

		// Fluvial layer update: surge fills depressions quickly (the stage
		// rises with the forecast), recedes slowly once it falls.
		target := fluvialTarget(float64(t + 1))
		if riverOK {
			for r := 0; r < n; r++ {
				for c := 0; c < n; c++ {
					lp := 0.0
					if in.Terrain.LowPoint != nil && len(in.Terrain.LowPoint) == n && len(in.Terrain.LowPoint[r]) == n {
						lp = clamp01(in.Terrain.LowPoint[r][c])
					}
					f := target * lp * lp
					if f > fluvialDepth[r][c] {
						fluvialDepth[r][c] = f // stage rise: fast filling
					} else if target < fluvialTarget(float64(t)) {
						fluvialDepth[r][c] *= 0.85 // stage fall: slow recession
					}
				}
			}
		}

		// Hourly timeline: each hour gets an instantaneous hazard rate
		// (P flood starts this hour) and a cumulative probability built
		// as the no-event-so-far product 1 - Π(1 - p_t), which is
		// monotone by construction (plan §27).
		if t < reportHours {
			h := float64(t + 1)
			hazard := horizonProbability(in, depth, h, sat, rain)
			cum := 1 - (1-prevCum)*(1-hazard)
			prevCum = cum
			total := depth
			if riverOK {
				total = addGrids(depth, fluvialDepth)
			}
			snap := snapshot(h, total, cellArea)
			snap.HazardRate = hazard
			snap.Probability = cum
			res.Timeline = append(res.Timeline, snap)
			if mapHorizons[t+1] {
				res.DepthMaps = append(res.DepthMaps, snapshotMap(h, total))
			}
			if thresholdHour < 0 && snap.MaxDepth >= FloodDepthThresholdM {
				thresholdHour = h - 0.5
			}
		}
	}

	res.PeakRunoff = peakRunoff
	res.TotalRunoffMM = totalRunoff
	res.SoilSatFinal = sat
	res.Rain24hMM = rain24
	res.RainForecastTotalMM = rainTotal
	res.RainMaxIntensityMMH = rainMax
	if riverOK {
		res.DepthGrid = addGrids(depth, fluvialDepth)
	} else {
		res.DepthGrid = depth
	}
	res.TimeToThresholdH = thresholdHour
	res.MechanismProb = classifyMechanism(in, peakRunoff, rainMax)
	res.Mechanism = argmaxMechanism(res.MechanismProb)
	res.Factors = rankFactors(in, res, rainMax, peakRunoff)
	return res
}

// addGrids returns a new grid with the element-wise sum a+b (used to
// overlay the fluvial inundation layer on the pluvial depth grid).
func addGrids(a, b [][]float64) [][]float64 {
	n := len(a)
	out := make([][]float64, n)
	for r := range out {
		out[r] = make([]float64, n)
		for c := range out[r] {
			out[r][c] = a[r][c]
			if c < len(b[r]) {
				out[r][c] += b[r][c]
			}
		}
	}
	return out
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

	// Saturation raises susceptibility multiplicatively: wet soil converts
	// the same rain into more runoff. (An additive boost would act as a
	// constant per-hour baseline hazard and accumulate over the cumulative
	// timeline even with no rain at all.)
	susc := 1 + 0.5*sat

	p := 1 - (1-clamp01(pluvial))*(1-clamp01(fluvial))
	return clamp01(p * susc)
}

func forecastQAt(r RiverInfo, h float64) float64 {
	return interpDaily(r.CurrentQ, r.ForecastQ, h)
}

// forecastQMaxAt returns the ensemble-max discharge at the horizon, falling
// back to the ensemble mean when max is unavailable.
func forecastQMaxAt(r RiverInfo, h float64) float64 {
	if len(r.ForecastQMax) == 0 {
		return forecastQAt(r, h)
	}
	return interpDaily(r.CurrentQ, r.ForecastQMax, h)
}

// interpDaily linearly interpolates the daily forecast series at the
// fractional day index h/24. Daily values are treated as day-start nodes:
// within day 0 the series ramps from the latest observed discharge into the
// forecast (day 0 itself interpolates toward day 1 when no observation is
// available). Previously int(h/24) clamped every horizon within the first
// day to the same value, freezing the fluvial signal across the timeline.
func interpDaily(current float64, daily []float64, h float64) float64 {
	if len(daily) == 0 {
		return current
	}
	x := h / 24.0
	if x >= float64(len(daily)) {
		return daily[len(daily)-1]
	}
	i := int(x)
	frac := x - float64(i)
	if i == 0 && current > 0 {
		return current + (daily[0]-current)*frac
	}
	if i >= len(daily)-1 {
		return daily[len(daily)-1]
	}
	return daily[i] + (daily[i+1]-daily[i])*frac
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
