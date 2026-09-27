package hydro

import (
	"math"
	"testing"
)

func flatTerrain(n int) TerrainInfo {
	return TerrainInfo{
		Size: n, CellMeters: 50,
		Height:    makeGrid(n, func(r, c int) float64 { return 100 }),
		FlowDir:   makeIntGrid(n, func(r, c int) int { return -1 }),
		FlowAccum: makeIntGrid(n, func(r, c int) int { return 0 }),
		LowPoint:  makeGrid(n, func(r, c int) float64 { return 0.5 }),
		MeanSlope: 0.01,
	}
}

func makeGrid(n int, f func(r, c int) float64) [][]float64 {
	g := make([][]float64, n)
	for r := range g {
		g[r] = make([]float64, n)
		for c := range g[r] {
			g[r][c] = f(r, c)
		}
	}
	return g
}

func makeIntGrid(n int, f func(r, c int) int) [][]int {
	g := make([][]int, n)
	for r := range g {
		g[r] = make([]int, n)
		for c := range g[r] {
			g[r][c] = f(r, c)
		}
	}
	return g
}

func baseInputs() Inputs {
	return Inputs{
		HourlyPrecip:       make([]float64, 48),
		HourlyET0:          make([]float64, 48),
		SoilSaturation:     0.5,
		SoilCapacityMM:     120,
		ImperviousFraction: 0.2,
		DrainageCapacityMM: 10,
		Terrain:            flatTerrain(16),
	}
}

func maxDepthAt(res *Result, h float64) float64 {
	for _, dm := range res.DepthMaps {
		if dm.HorizonHours == h {
			m := 0.0
			for _, row := range dm.Depth {
				for _, v := range row {
					if v > m {
						m = v
					}
				}
			}
			return m
		}
	}
	return 0
}

func TestNoRainNoFlood(t *testing.T) {
	in := baseInputs()
	res := Run(in)
	if res.TotalRunoffMM > 0.001 {
		t.Fatalf("expected zero runoff, got %f", res.TotalRunoffMM)
	}
	for _, tp := range res.Timeline {
		if tp.Probability > 0.3 {
			t.Fatalf("probability too high with no rain at h=%v: %f", tp.HorizonHours, tp.Probability)
		}
	}
	if res.Mechanism != "none" {
		t.Fatalf("expected mechanism none, got %s", res.Mechanism)
	}
}

func TestHeavyRainFloods(t *testing.T) {
	in := baseInputs()
	// Intense rain: 30 mm/h for 6 hours.
	for i := 0; i < 6; i++ {
		in.HourlyPrecip[i] = 30
	}
	res := Run(in)
	if res.PeakRunoff < 10 {
		t.Fatalf("expected substantial runoff, got %f", res.PeakRunoff)
	}
	if res.Timeline[0].Probability >= res.Timeline[2].Probability {
		t.Fatalf("probability should increase over time: %f vs %f",
			res.Timeline[0].Probability, res.Timeline[2].Probability)
	}
	if res.Timeline[2].Probability < 0.5 {
		t.Fatalf("expected high probability at +3h, got %f", res.Timeline[2].Probability)
	}
	if maxDepthAt(res, 6) < FloodDepthThresholdM {
		t.Fatalf("expected standing water above threshold by +6h, got %f", maxDepthAt(res, 6))
	}
	if res.TimeToThresholdH < 0 || res.TimeToThresholdH > 7 {
		t.Fatalf("unexpected time to threshold: %f", res.TimeToThresholdH)
	}
	if len(res.Factors) == 0 {
		t.Fatalf("expected contributing factors")
	}
	if res.Mechanism == "none" {
		t.Fatalf("expected a flood mechanism under intense rain")
	}
}

func TestDrySoilAbsorbsMore(t *testing.T) {
	wet := baseInputs()
	wet.SoilSaturation = 0.9
	for i := 0; i < 6; i++ {
		wet.HourlyPrecip[i] = 10
	}
	dry := wet
	dry.SoilSaturation = 0.1

	rWet := Run(wet)
	rDry := Run(dry)
	if rDry.TotalRunoffMM >= rWet.TotalRunoffMM {
		t.Fatalf("dry soil should produce less runoff: dry=%f wet=%f",
			rDry.TotalRunoffMM, rWet.TotalRunoffMM)
	}
}

func TestRiverContribution(t *testing.T) {
	noRiver := baseInputs()
	withRiver := baseInputs()
	// 60 days of history on a major river (p95 ~ 200 m3/s)
	hist := make([]float64, 60)
	for i := range hist {
		hist[i] = 150 + 40*math.Sin(float64(i)/3)
	}
	withRiver.River = RiverInfo{
		Available:      true,
		CurrentQ:       500,
		ForecastQ:      []float64{800, 1200, 1600},
		HistQ:          hist,
		Utilization:    1.2,
		ExceedanceProb: 0.9,
	}
	for i := 0; i < 24; i++ {
		noRiver.HourlyPrecip[i] = 1
		withRiver.HourlyPrecip[i] = 1
	}
	r0 := Run(noRiver)
	r1 := Run(withRiver)
	if r1.Timeline[2].Probability <= r0.Timeline[2].Probability {
		t.Fatalf("river risk should raise probability: %f vs %f",
			r1.Timeline[2].Probability, r0.Timeline[2].Probability)
	}
	if r1.MechanismProb["fluvial"] < 0.2 {
		t.Fatalf("expected fluvial signal, got %f", r1.MechanismProb["fluvial"])
	}
}

func TestTinyCreekFluvialSuppressed(t *testing.T) {
	// A swing on a 1.5 m3/s local creek must not drive flood probability.
	in := baseInputs()
	hist := make([]float64, 60)
	for i := range hist {
		hist[i] = 1.2 + 0.4*math.Sin(float64(i)/3)
	}
	in.River = RiverInfo{
		Available: true, CurrentQ: 1.5,
		ForecastQ: []float64{3, 6, 9},
		HistQ:     hist, Utilization: 4.5, ExceedanceProb: 1,
	}
	in.HourlyPrecip[0] = 1
	res := Run(in)
	if res.MechanismProb["fluvial"] > 0.2 {
		t.Fatalf("creek fluvial signal should be suppressed, got %f", res.MechanismProb["fluvial"])
	}
}

func TestShortRiverHistoryGated(t *testing.T) {
	// With < 30 days of history the fluvial signal must be disabled.
	in := baseInputs()
	in.River = RiverInfo{
		Available: true, CurrentQ: 500,
		ForecastQ:   []float64{5000},
		HistQ:       []float64{100, 150, 200},
		Utilization: 25, ExceedanceProb: 1,
	}
	in.HourlyPrecip[0] = 1
	res := Run(in)
	if res.MechanismProb["fluvial"] > 0.05 {
		t.Fatalf("short history should gate fluvial signal, got %f", res.MechanismProb["fluvial"])
	}
}

func TestRiverSignificance(t *testing.T) {
	cases := []struct{ p95, want float64 }{
		{1.5, 0},   // creek: no weight
		{10, 0},    // small stream: still ~0
		{126, 0.5}, // mid river
		{1585, 1},  // major river: full weight
	}
	for _, c := range cases {
		if got := riverSignificance(c.p95); math.Abs(got-c.want) > 0.02 {
			t.Errorf("riverSignificance(%v) = %f, want %f", c.p95, got, c.want)
		}
	}
}

func TestMechanismProbabilitiesSum(t *testing.T) {
	in := baseInputs()
	for i := 0; i < 24; i++ {
		in.HourlyPrecip[i] = 15
	}
	res := Run(in)
	sum := 0.0
	for _, v := range res.MechanismProb {
		sum += v
	}
	if math.Abs(sum-1.0) > 1e-6 {
		t.Fatalf("mechanism probabilities must sum to 1, got %f", sum)
	}
}

func TestDepthMapsAtHorizons(t *testing.T) {
	in := baseInputs()
	for i := 0; i < 8; i++ {
		in.HourlyPrecip[i] = 25
	}
	res := Run(in)
	horizons := map[float64]bool{}
	for _, dm := range res.DepthMaps {
		horizons[dm.HorizonHours] = true
		if len(dm.Depth) != 16 {
			t.Fatalf("depth map grid wrong size: %d", len(dm.Depth))
		}
	}
	for _, h := range []float64{1, 3, 6} {
		if !horizons[h] {
			t.Fatalf("missing depth map for horizon %v", h)
		}
	}
}

func TestTimelineSortedAndComplete(t *testing.T) {
	in := baseInputs()
	for i := 0; i < 30; i++ {
		in.HourlyPrecip[i] = 5
	}
	res := Run(in)
	if len(res.Timeline) != 24 {
		t.Fatalf("expected 24 hourly horizons, got %d", len(res.Timeline))
	}
	for i, tp := range res.Timeline {
		if tp.HorizonHours != float64(i+1) {
			t.Fatalf("timeline not hourly/sorted: index %d is %v", i, tp.HorizonHours)
		}
		if tp.Probability < 0 || tp.Probability > 1 {
			t.Fatalf("probability out of range: %f", res.Timeline[i].Probability)
		}
		if tp.HazardRate < 0 || tp.HazardRate > 1 {
			t.Fatalf("hazard rate out of range: %f", tp.HazardRate)
		}
		if tp.HazardRate > tp.Probability+1e-9 {
			t.Fatalf("hazard rate %f exceeds cumulative probability %f", tp.HazardRate, tp.Probability)
		}
	}
}

func TestCumulativeProbabilityMonotonic(t *testing.T) {
	in := baseInputs()
	// A rain burst that peaks mid-window: hazard rises then falls, but the
	// cumulative probability must never decrease.
	for i := 0; i < 24; i++ {
		switch {
		case i < 6:
			in.HourlyPrecip[i] = 20
		case i < 10:
			in.HourlyPrecip[i] = 8
		}
	}
	res := Run(in)
	for i := 1; i < len(res.Timeline); i++ {
		if res.Timeline[i].Probability < res.Timeline[i-1].Probability-1e-9 {
			t.Fatalf("cumulative probability decreased at h=%v: %f < %f",
				res.Timeline[i].HorizonHours,
				res.Timeline[i].Probability, res.Timeline[i-1].Probability)
		}
	}
}

func TestHazardTracksRainBurst(t *testing.T) {
	// The hazard rate should peak during the rain burst, not afterwards:
	// this is what gives the chart a real rise-and-fall shape.
	in := baseInputs()
	for i := 0; i < 6; i++ {
		in.HourlyPrecip[i] = 25
	}
	res := Run(in)
	peakHazard := 0.0
	peakH := 0.0
	for _, tp := range res.Timeline {
		if tp.HazardRate > peakHazard {
			peakHazard = tp.HazardRate
			peakH = tp.HorizonHours
		}
	}
	if peakH > 8 {
		t.Fatalf("expected hazard peak during/just after rain burst (<= 8h), peaked at %vh (%f)", peakH, peakHazard)
	}
}

func TestDepressionPondsUnderModerateRain(t *testing.T) {
	// Moderate rain (2 mm/h) must NOT flood steep, well-drained cells, but
	// water routed into depressions (low_point ~1) must pond and grow —
	// that is what makes the depth maps move as horizons advance.
	in := baseInputs()
	n := 16
	tt := TerrainInfo{
		Size: n, CellMeters: 50,
		Height:    makeGrid(n, func(r, c int) float64 { return 100 + float64(c) }),
		FlowDir:   makeIntGrid(n, func(r, c int) int { return 0 }), // everything drains east
		FlowAccum: makeIntGrid(n, func(r, c int) int { return 0 }),
		LowPoint:  makeGrid(n, func(r, c int) float64 { return 0 }),
		MeanSlope: 0.02,
	}
	// East-most column: sinks in a depression.
	for r := range tt.Height {
		tt.FlowDir[r][n-1] = -1
		for c := n - 4; c < n; c++ {
			tt.LowPoint[r][c] = 0.9
		}
	}
	in.Terrain = tt
	for i := 0; i < 24; i++ {
		in.HourlyPrecip[i] = 2
	}
	res := Run(in)
	pond := maxDepthAt(res, 24)
	if pond < 0.01 {
		t.Fatalf("expected ponding in depressions under moderate rain, got %f m", pond)
	}
	// Depression cells must hold more water than upland cells.
	var upland float64
	for _, dm := range res.DepthMaps {
		if dm.HorizonHours == 24 {
			upland = dm.Depth[0][0]
		}
	}
	if pond <= upland {
		t.Fatalf("depression (%f) should hold more water than upland (%f)", pond, upland)
	}
}

func TestRiverForecastInterpolatesAcrossDay(t *testing.T) {
	// Regression: the daily river forecast must be interpolated within the
	// first day, not clamped — otherwise the fluvial signal is frozen flat.
	r := RiverInfo{
		Available: true, CurrentQ: 0,
		ForecastQMax: []float64{100, 300, 500},
	}
	if got := forecastQMaxAt(r, 12); math.Abs(got-200) > 1e-9 {
		t.Fatalf("expected 200 at h=12 (halfway day0->day1), got %f", got)
	}
	if got := forecastQMaxAt(r, 36); math.Abs(got-400) > 1e-9 {
		t.Fatalf("expected 400 at h=36 (halfway day1->day2), got %f", got)
	}
	// With an observed discharge, day 0 ramps from the observation into the
	// forecast instead of interpolating between forecast nodes.
	obs := RiverInfo{ForecastQMax: []float64{100, 300, 500}, CurrentQ: 150}
	if got := forecastQMaxAt(obs, 0); got != 150 {
		t.Fatalf("expected hour 0 anchored at observed discharge, got %f", got)
	}
	if got := forecastQMaxAt(obs, 12); math.Abs(got-125) > 1e-9 {
		t.Fatalf("expected 125 at h=12 (halfway observed->day0), got %f", got)
	}
}

func TestFluvialSignalVariesWithinFirstDay(t *testing.T) {
	// A river forecast that ramps up during the first day must produce a
	// growing fluvial contribution across the timeline.
	in := baseInputs()
	hist := make([]float64, 60)
	for i := range hist {
		hist[i] = 150
	}
	in.River = RiverInfo{
		Available: true, CurrentQ: 150,
		ForecastQMax: []float64{150, 1500, 1500},
		HistQ:        hist,
	}
	for i := 0; i < 24; i++ {
		in.HourlyPrecip[i] = 1
	}
	res := Run(in)
	early := res.Timeline[0].Probability // h=1
	late := res.Timeline[23].Probability // h=24
	if late <= early {
		t.Fatalf("fluvial ramp should raise cumulative probability: h1=%f h24=%f", early, late)
	}
}

func TestFluvialInundationReachesGrid(t *testing.T) {
	// A river running above bankfull must put water in the depth grid even
	// with zero local rain — this is what makes the chart and map show
	// river-driven events instead of a flat 0.
	in := baseInputs()
	n := 16
	tt := flatTerrain(n)
	// Varying low points: strongest depressions flood deepest.
	tt.LowPoint = makeGrid(n, func(r, c int) float64 {
		d := math.Hypot(float64(r-n/2), float64(c-n/2))
		return math.Max(0, 1-d/(float64(n)/2))
	})
	in.Terrain = tt
	hist := make([]float64, 60)
	for i := range hist {
		hist[i] = 150
	}
	in.River = RiverInfo{
		Available: true, CurrentQ: 300,
		ForecastQMax: []float64{500, 800, 1000}, // ~3-5x the p95 (~186)
		HistQ:        hist,
	}
	res := Run(in)
	m3 := maxDepthAt(res, 3)
	m24 := maxDepthAt(res, 24)
	if m3 <= 0.05 {
		t.Fatalf("river surge should flood depressions by +3h, got %f m", m3)
	}
	if m24 <= m3 {
		t.Fatalf("fluvial depth should grow with the surge: +3h=%f +24h=%f", m3, m24)
	}
	if m24 > 2.6 {
		t.Fatalf("fluvial depth must stay bounded, got %f m", m24)
	}
}

func TestSaturatedSoilPondsUnderSteadyRain(t *testing.T) {
	// Padrauna case: soil ~95% saturated, ~17 mm over 24 h. Depressions
	// must pond — residual infiltration under a pond is well below the
	// inflow once routing concentrates it.
	in := baseInputs()
	in.SoilSaturation = 0.95
	n := 16
	tt := TerrainInfo{
		Size: n, CellMeters: 50,
		Height:    makeGrid(n, func(r, c int) float64 { return 100 + float64(c) }),
		FlowDir:   makeIntGrid(n, func(r, c int) int { return 0 }),
		FlowAccum: makeIntGrid(n, func(r, c int) int { return 0 }),
		LowPoint:  makeGrid(n, func(r, c int) float64 { return 0 }),
	}
	for r := range tt.FlowDir {
		tt.FlowDir[r][n-1] = -1
		for c := n - 4; c < n; c++ {
			tt.LowPoint[r][c] = 0.9
		}
	}
	in.Terrain = tt
	for i := 0; i < 24; i++ {
		in.HourlyPrecip[i] = 0.7 // ~17 mm over 24 h
	}
	res := Run(in)
	if m := maxDepthAt(res, 24); m < 0.015 {
		t.Fatalf("saturated-soil steady rain should pond in depressions, got %f m", m)
	}
}
