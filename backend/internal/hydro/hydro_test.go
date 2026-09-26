package hydro

import (
	"math"
	"testing"
)

func flatTerrain(n int) TerrainInfo {
	return TerrainInfo{
		Size: n, CellMeters: 50,
		Height: makeGrid(n, func(r, c int) float64 { return 100 }),
		FlowDir: makeIntGrid(n, func(r, c int) int { return -1 }),
		FlowAccum: makeIntGrid(n, func(r, c int) int { return 0 }),
		LowPoint: makeGrid(n, func(r, c int) float64 { return 0.5 }),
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
		Available: true,
		CurrentQ:  500,
		ForecastQ: []float64{800, 1200, 1600},
		HistQ:     hist,
		Utilization: 1.2,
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
		ForecastQ: []float64{5000},
		HistQ:     []float64{100, 150, 200},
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
		{1.5, 0},    // creek: no weight
		{10, 0},     // small stream: still ~0
		{126, 0.5},  // mid river
		{1585, 1},   // major river: full weight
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
	want := []float64{1, 3, 6, 12, 24}
	if len(res.Timeline) != len(want) {
		t.Fatalf("expected %d horizons, got %d", len(want), len(res.Timeline))
	}
	for i, h := range want {
		if res.Timeline[i].HorizonHours != h {
			t.Fatalf("timeline not sorted/complete: index %d is %v", i, res.Timeline[i].HorizonHours)
		}
		if res.Timeline[i].Probability < 0 || res.Timeline[i].Probability > 1 {
			t.Fatalf("probability out of range: %f", res.Timeline[i].Probability)
		}
	}
}
