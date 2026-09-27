// Package analysis orchestrates the full pipeline:
// terrain -> weather -> river -> hydrology -> derived state -> Jev.
package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"
	"time"

	"flood-predictor/internal/hydro"
	"flood-predictor/internal/jev"
	"flood-predictor/internal/landcover"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
)

// DataSourceStatus reports quality for one upstream source (plan §43).
type DataSourceStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // fresh|stale|missing|invalid
	Detail string `json:"detail,omitempty"`
}

// Severity mapping (plan §4.3): tied to expected depth thresholds, falling
// back to probability bands when no standing water is simulated (e.g. pure
// fluvial risk from a distant river pixel).
func severityFor(depthM, probability float64) string {
	switch {
	case depthM >= 0.6 || (depthM >= 0.3 && probability >= 0.85), probability >= 0.85:
		return "critical"
	case depthM >= 0.3 && probability >= 0.6, depthM >= 0.6, probability >= 0.65:
		return "high"
	case depthM >= 0.15 && probability >= 0.4, probability >= 0.45:
		return "moderate"
	case probability >= 0.2:
		return "low"
	default:
		return "none"
	}
}

// Result is the complete analysis served to the frontend.
type Result struct {
	ID        string `json:"id"`
	CreatedAt time.Time `json:"created_at"`

	Location LocationInfo `json:"location"`
	Terrain  TerrainOut   `json:"terrain"`
	Weather  WeatherOut   `json:"weather"`
	River    RiverOut     `json:"river"`

	Timeline []hydro.HorizonPoint `json:"timeline"`
	DepthMaps []hydro.DepthMap   `json:"depth_maps"`

	// Ensemble reports the multi-member forecast spread used to derive
	// probabilistic timelines (empty when the ensemble is unavailable).
	Ensemble EnsembleOut `json:"ensemble"`

	FinalProbability float64           `json:"final_probability"`
	Severity         string           `json:"severity"`
	Mechanism        string           `json:"mechanism"`
	MechanismProb    map[string]float64 `json:"mechanism_probabilities"`
	ExpectedOnsetH   float64          `json:"expected_onset_hours"` // -1 = none
	Confidence       string           `json:"confidence"`

	Factors []hydro.Factor `json:"factors"`

	Jev JevOut `json:"jev"`

	DataQuality []DataSourceStatus `json:"data_quality"`
}

type LocationInfo struct {
	Name     string  `json:"name"`
	Country  string  `json:"country,omitempty"`
	Admin1   string  `json:"admin1,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Timezone string  `json:"timezone,omitempty"`
	Population int   `json:"population,omitempty"`
}

type TerrainOut struct {
	Grid        terrain.Grid    `json:"grid"`
	FlowDir     [][]int         `json:"flow_dir"`
	LowPoint    [][]float64     `json:"low_point"`
	MeanSlope   float64         `json:"mean_slope"`
	CenterElev  float64         `json:"center_elev"`
	MinElev     float64         `json:"min_elev"`
	MaxElev     float64         `json:"max_elev"`
	DepressionFrac float64      `json:"depression_fraction"`
}

type WeatherOut struct {
	Rain24hMM           float64 `json:"rain_24h_mm"`
	RainForecastTotalMM float64 `json:"rain_forecast_total_mm"`
	RainMaxIntensityMMH float64 `json:"rain_max_intensity_mm_h"`
	RainNext3hMM        float64 `json:"rain_next_3h_mm"`
	SoilSaturation      float64 `json:"soil_saturation"`
	SoilSaturationSource string `json:"soil_saturation_source"`
	Trend               string  `json:"trend"`
	// ObservedRain24hMM: measured rainfall over the last 24h (nowcast).
	ObservedRain24hMM float64 `json:"observed_rain_24h_mm"`
	// Impervious fraction actually used by the model, and its origin.
	ImperviousFraction float64 `json:"impervious_fraction"`
	BuiltUpFraction    float64 `json:"built_up_fraction,omitempty"`
	BuiltUpSource      string  `json:"built_up_source,omitempty"`
}

type RiverOut struct {
	Available    bool    `json:"available"`
	CurrentQ     float64 `json:"current_q_m3s"`
	PeakForecastQ float64 `json:"peak_forecast_q_m3s"`
	Utilization  float64 `json:"capacity_utilization"`
	ExceedanceProb float64 `json:"exceedance_probability"`
	ReturnPeriodY float64 `json:"return_period_years"`
	HistDays     int     `json:"hist_days"`
	// Scale class of the sampled river pixel: major_river | river | stream | local_drainage.
	Scale        string  `json:"scale"`
	// SpateDays: last 14 days with discharge above 1.3x median.
	SpateDays    int     `json:"spate_days"`
}

// EnsembleOut describes the ensemble forecast contribution.
type EnsembleOut struct {
	Available bool   `json:"available"`
	Members   int    `json:"members,omitempty"`
	Source    string `json:"source,omitempty"`
}

// JevStageCall is one call in the multi-stage decision chain.
type JevStageCall struct {
	Name     string                `json:"name"`
	Request  any                   `json:"request"`
	Response any                   `json:"response,omitempty"`
	Answers  map[string]jev.Answer `json:"answers,omitempty"`
	Error    string                `json:"error,omitempty"`
}

type JevOut struct {
	Available bool            `json:"available"`
	Stages    []JevStageCall  `json:"stages,omitempty"`
	Error     string          `json:"error,omitempty"`
	// Answers holds the FINAL stage's answers for convenience.
	Answers   map[string]jev.Answer `json:"answers,omitempty"`
	Usage     any             `json:"usage,omitempty"`
}

// Calibration is a 2-parameter logistic recalibration of the final
// probability, fitted offline by cmd/eval against historical flood events:
// p̂ = logistic(slope·logit(p) + intercept). A nil/absent file = no-op.
type Calibration struct {
	Slope     float64 `json:"slope"`
	Intercept float64 `json:"intercept"`
}

// LoadCalibration reads a calibration.json (from cmd/eval). Returns nil
// when the file is absent or invalid — a no-op calibration.
func LoadCalibration(path string) *Calibration {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var c Calibration
	if err := json.Unmarshal(b, &c); err != nil || c.Slope <= 0 {
		return nil
	}
	return &c
}

func applyCalibration(c *Calibration, p float64) float64 {
	if c == nil {
		return p
	}
	p = clamp01(p)
	logit := math.Log(p/(1-p)) // p is clamped away from 0/1 extremes
	z := c.Slope*logit + c.Intercept
	return clamp01(1 / (1 + math.Exp(-z)))
}

// Service wires the clients together.
type Service struct {
	Geocoder    *weather.Geocoder
	Forecast    *weather.ForecastClient
	Archive     *weather.ArchiveClient
	Flood       *weather.FloodClient
	Ensemble    *weather.EnsembleClient
	Tiles       *terrain.Fetcher
	Jev         *jev.Client
	// Land is optional; when set, the impervious fraction is measured from
	// OSM built-up density instead of the population proxy.
	Land  *landcover.Client
	Calib *Calibration
	UseJev      bool
	// JevMode selects the decision strategy: "loop" (iterative JEV-driven
	// rounds, final probability is all-JEV) or "chain" (fixed 3-stage
	// chain blended 70/30 with the physical model).
	JevMode string

	mu    sync.Mutex
	cache map[string]*Result
	seq   int
}

func NewService(g *weather.Geocoder, f *weather.ForecastClient, a *weather.ArchiveClient,
	fl *weather.FloodClient, e *weather.EnsembleClient, t *terrain.Fetcher, j *jev.Client, useJev bool) *Service {
	return &Service{
		Geocoder: g, Forecast: f, Archive: a, Flood: fl, Ensemble: e, Tiles: t, Jev: j,
		UseJev: useJev, cache: map[string]*Result{},
	}
}

// Analyze runs the whole pipeline for a location.
func (s *Service) Analyze(ctx context.Context, loc LocationInfo) (*Result, error) {
	lat, lon, name := loc.Lat, loc.Lon, loc.Name
	var (
		wg           sync.WaitGroup
		gridErr      error
		fcErr, hErr  error
		floodErr     error
		ensErr       error
		landErr      error
	)
	var (
		grid *terrain.Grid
		fc   *weather.Forecast
		hist *weather.Historical
		fd   *weather.FloodData
		ens  *weather.Ensemble
		lc   *landcover.Result
	)

	wg.Add(6)
	go func() {
		defer wg.Done()
		grid, gridErr = s.Tiles.FetchGrid(ctx, lat, lon, 13, 96)
	}()
	go func() {
		defer wg.Done()
		fc, fcErr = s.Forecast.GetForecast(ctx, lat, lon)
	}()
	go func() {
		defer wg.Done()
		hist, hErr = s.Archive.GetHistorical(ctx, lat, lon, 90)
	}()
	go func() {
		defer wg.Done()
		fd, floodErr = s.Flood.GetFlood(ctx, lat, lon, 90)
	}()
	go func() {
		defer wg.Done()
		if s.Ensemble == nil {
			return
		}
		ens, ensErr = s.Ensemble.GetEnsemble(ctx, lat, lon)
	}()
	go func() {
		defer wg.Done()
		if s.Land == nil {
			return
		}
		// ~1.2 km bbox around the point, matching the terrain grid scale.
		const halfKm = 0.6
		dLat := halfKm / 111.0
		dLon := halfKm / (111.0 * math.Cos(lat*math.Pi/180))
		var lcErr error
		lc, lcErr = s.Land.BuiltUpFraction(ctx, lat-dLat, lon-dLon, lat+dLat, lon+dLon)
		if lcErr != nil {
			lc = nil
			landErr = lcErr
		}
	}()
	wg.Wait()

	dq := []DataSourceStatus{}
	if gridErr != nil {
		return nil, fmt.Errorf("terrain: %w", gridErr)
	}
	dq = append(dq, status("terrain", gridErr == nil, "elevation grid 96x96"))
	if fcErr != nil {
		return nil, fmt.Errorf("forecast: %w", fcErr)
	}
	dq = append(dq, status("rainfall_forecast", fcErr == nil, fmt.Sprintf("%d hourly points", len(fc.Precipitation))))
	if hErr != nil {
		dq = append(dq, DataSourceStatus{Name: "rainfall_history", Status: "missing", Detail: hErr.Error()})
		hist = &weather.Historical{}
	} else {
		dq = append(dq, status("rainfall_history", true, fmt.Sprintf("%d days", len(hist.Time))))
	}
	if floodErr != nil {
		dq = append(dq, DataSourceStatus{Name: "river_discharge", Status: "missing", Detail: floodErr.Error()})
		fd = &weather.FloodData{}
	} else {
		dq = append(dq, status("river_discharge", true, fmt.Sprintf("%d forecast days", len(fd.RiverDischarge))))
	}
	if ensErr != nil || ens == nil || len(ens.Members) < 2 {
		detail := "not fetched"
		if ensErr != nil {
			detail = ensErr.Error()
		} else if ens != nil {
			detail = fmt.Sprintf("only %d usable members", len(ens.Members))
		}
		dq = append(dq, DataSourceStatus{Name: "ensemble_forecast", Status: "missing", Detail: detail})
		ens = nil
	} else {
		dq = append(dq, status("ensemble_forecast", true, fmt.Sprintf("%d members", len(ens.Members))))
	}
	if s.Land == nil {
		// Land cover client not wired: population proxy in use, not an error.
	} else if landErr != nil {
		dq = append(dq, DataSourceStatus{Name: "land_cover", Status: "missing", Detail: landErr.Error()})
	} else {
		dq = append(dq, status("land_cover", true,
			fmt.Sprintf("impervious %.2f from %d imagery tiles", lc.Fraction, lc.Tiles)))
	}

	tm := terrain.Analyze(grid)

	// ---- weather features ----
	// rain24Observed is what actually fell (nowcast); the forecast series
	// starts at the current hour and feeds the simulation.
	rain24Obs := fc.ObservedRain24h
	rain1hObs := fc.ObservedRain1h
	rainTotal := sumAll(fc.Precipitation)
	rainMax := maxAll(fc.Precipitation)
	rainNext3 := sum(fc.Precipitation, 3)
	meanFirst12 := sum(fc.Precipitation, 12) / 12
	meanNext12 := 0.0
	if len(fc.Precipitation) >= 24 {
		meanNext12 = sum(fc.Precipitation[12:24], 12) / 12
	}
	trend := "steady"
	if meanNext12 > meanFirst12*1.3 {
		trend = "increasing"
	} else if meanNext12 < meanFirst12*0.7 {
		trend = "decreasing"
	}

	// Soil saturation: freshest observed soil moisture (current forecast
	// value or the last 3 archive days), else rain proxy.
	sat, satSource := 0.0, ""
	smNow := 0.0
	if len(fc.SoilMoisture) > 0 {
		smNow = fc.SoilMoisture[0]
	}
	smHist := 0.0
	if len(hist.SoilMoisture) > 0 {
		tail := hist.SoilMoisture
		if len(tail) > 3 {
			tail = tail[len(tail)-3:]
		}
		for _, v := range tail {
			if v > smHist {
				smHist = v
			}
		}
	}
	if sm := math.Max(smNow, smHist); sm > 0 {
		sat = soilSatFromMoisture(sm)
		satSource = "observed_soil_moisture"
	} else if len(hist.PrecipitationSum) >= 7 {
		rain7 := sum(hist.PrecipitationSum[len(hist.PrecipitationSum)-7:], 7)
		sat = clamp01(rain7 / 100)
		satSource = "rain_proxy_7d"
	} else {
		sat = 0.3
		satSource = "default"
	}

	// Impervious cover: measured OSM built-up density when available,
	// population proxy otherwise.
	imp := imperviousFromPopulation(loc.Population)
	builtUpSrc := "population_proxy"
	if lc != nil {
		imp = clamp01(lc.Fraction)
		builtUpSrc = lc.Source
	}

	// ---- river features ----
	river := riverInfo(fd)
	p95Q := percentile(fd.HistDischarge, 0.95)
	p50Q := percentile(fd.HistDischarge, 0.50)
	scale := riverScale(p95Q)
	rpYears := returnPeriodYears(fd.HistDischarge, maxAll(fd.RiverDischarge), len(fd.HistDischarge))
	spateDays := hydro.SpateDays(fd.HistDischarge, p50Q)

	// ---- hydrology ----
	in := hydro.Inputs{
		HourlyPrecip:       fc.Precipitation,
		HourlyET0:          fc.ET0,
		SoilSaturation:     sat,
		SoilCapacityMM:     120,
		ImperviousFraction: imp,
		DrainageCapacityMM: 10,
		Terrain: hydro.TerrainInfo{
			Size: grid.Size, CellMeters: grid.CellMeters,
			Height: grid.Height, FlowDir: tm.FlowDir, FlowAccum: tm.FlowAccum,
			LowPoint: tm.LowPoint, MeanSlope: tm.MeanSlope,
			CenterElev: tm.CenterElev, MinElev: tm.MinElev,
		},
		River: river,
	}
	hr := hydro.Run(in)

	// ---- ensemble probability: mean cumulative probability across members,
	// blended 50/50 with the deterministic run. The member spread IS the
	// uncertainty — no logistic hand-tuning involved.
	ensembleOut := EnsembleOut{}
	if ens != nil {
		hr.Timeline = blendEnsemble(in, hr.Timeline, ens)
		ensembleOut = EnsembleOut{
			Available: true, Members: len(ens.Members),
			Source: "open-meteo " + s.Ensemble.Model,
		}
	}

	// ---- Jev decision layer: 3-stage decision chain ----
	// Stage 1 assesses the situation, stage 2 does the conditional impact
	// deep-dive, stage 3 synthesizes everything (including the physical
	// model's own probability timeline) into the final calibrated output.
	finalP := peakTimelineProb(hr.Timeline)
	maxDepth := maxTimelineDepth(hr.Timeline)
	depth3 := horizonDepth(hr.Timeline, 3)
	factorNames := make([]string, 0, len(hr.Factors))
	for _, f := range hr.Factors {
		factorNames = append(factorNames, f.Name)
	}
	jevState := jev.FloodState{
		Location: name, HorizonHours: 24,
		Rain1hMM: rain1hObs,
		Rain24hMM: rain24Obs, RainMaxIntensity: rainMax, RainForecastTotal: rainTotal,
		ForecastTrend: trend, SoilSaturation: sat,
		PeakRunoffMMH: hr.PeakRunoff, TotalRunoffMM: hr.TotalRunoffMM,
		RiverAvailable: river.Available, RiverUtilization: river.Utilization,
		RiverScale: scale, RiverPeakQ: maxAll(river.ForecastQ), RiverP95Q: p95Q,
		RiverSpateDays: spateDays,
		TerrainRisk: depressionFrac(tm), MeanSlope: tm.MeanSlope,
		ExpectedDepthM: depth3, MaxDepthM: maxDepth,
		AffectedFraction: timelineAffected(hr.Timeline, 3),
		TimeToThresholdH: hr.TimeToThresholdH,
		ModelProbability: finalP,
		DataQuality: overallQuality(dq),
		MissingInputs: missingInputs(dq),
		ObservedRain24h: rain24Obs,
		ImperviousFraction: imp,
		FactorOptions: factorNames,
	}
	if lc != nil {
		jevState.BuiltUpFraction = lc.Fraction
		jevState.BuiltUpSource = lc.Source
	}

	out := JevOut{}
	if s.JevMode == "chain" {
		out = runJevChain(ctx, s, jevState, hr.Timeline)
	} else {
		out = runJevLoop(ctx, s, jevState, hr.Timeline)
	}

	res := &Result{
		ID: s.nextID(), CreatedAt: time.Now().UTC(),
		Location: LocationInfo{Name: name, Lat: lat, Lon: lon,
			Country: loc.Country, Admin1: loc.Admin1, Population: loc.Population},
		Terrain: TerrainOut{
			Grid: *grid, FlowDir: tm.FlowDir, LowPoint: tm.LowPoint,
			MeanSlope: tm.MeanSlope, CenterElev: tm.CenterElev,
			MinElev: tm.MinElev, MaxElev: tm.MaxElev,
			DepressionFrac: depressionFrac(tm),
		},
		Weather: WeatherOut{
			Rain24hMM: rain24Obs, RainForecastTotalMM: rainTotal,
			RainMaxIntensityMMH: rainMax, RainNext3hMM: rainNext3,
			SoilSaturation: sat, SoilSaturationSource: satSource, Trend: trend,
			ObservedRain24hMM: rain24Obs,
			ImperviousFraction: imp, BuiltUpFraction: jevState.BuiltUpFraction,
			BuiltUpSource: builtUpSrc,
		},
		River: RiverOut{
			Available: river.Available, CurrentQ: river.CurrentQ,
			PeakForecastQ: maxAll(river.ForecastQ),
			Utilization: river.Utilization, ExceedanceProb: river.ExceedanceProb,
			ReturnPeriodY: rpYears, HistDays: len(fd.HistDischarge), Scale: scale,
			SpateDays: spateDays,
		},
		Timeline: hr.Timeline, DepthMaps: hr.DepthMaps,
		Ensemble: ensembleOut,
		FinalProbability: finalP,
		Mechanism: hr.Mechanism, MechanismProb: hr.MechanismProb,
		ExpectedOnsetH: expectedOnset(hr.TimeToThresholdH, out, p95Q, fd),
		Factors: hr.Factors,
		Jev: out,
		DataQuality: dq,
	}
	if fc.Timezone != "" {
		res.Location.Timezone = fc.Timezone
	}

	// Blend the final probability, then make JEV's decisions authoritative:
	// severity, mechanism, factor ranking and timing all come from JEV's
	// answers when available, with the physical model as fallback so the
	// ring, the badge and the number always agree.
	if out.Available {
		if a, ok := out.Answers["flood_likely"]; ok && a.Noul > 0 {
			if s.JevMode == "chain" {
				res.FinalProbability = 0.7*finalP + 0.3*a.Noul
			} else {
				res.FinalProbability = a.Noul
			}
		}
	}
	res.FinalProbability = applyCalibration(s.Calib, res.FinalProbability)

	// Timeline/ring agreement: scale the physical timeline's probabilities
	// uniformly so its peak equals the final probability — the chart and the
	// risk ring then tell the same story (shape and depths preserved).
	res.Timeline = scaleTimeline(hr.Timeline, res.FinalProbability)

	// Severity: JEV's answer first (asked in both chain and loop modes),
	// physical thresholds as fallback. Fallback uses the max timeline depth
	// so it is consistent with the peak probability it is paired with.
	res.Severity = severityFor(maxTimelineDepth(res.Timeline), res.FinalProbability)
	if out.Available {
		if a, ok := out.Answers["severity"]; ok && isSeverity(a.Choice) {
			res.Severity = a.Choice
		}
		if a, ok := out.Answers["mechanism"]; ok && isMechanism(a.Choice) {
			res.Mechanism = a.Choice
		}
		res.Factors = applyDominantFactor(hr.Factors, out)
	}
	res.Confidence = confidenceFromJev(out)

	s.Store(res)
	return res, nil
}

// runJevChain executes the 3-stage decision chain. Each stage receives the
// previous stages' answers in its state; the chain degrades gracefully —
// if a stage fails, the next one runs without that context and the error
// is recorded for the UI.
func runJevChain(ctx context.Context, s *Service, state jev.FloodState, tl []hydro.HorizonPoint) JevOut {
	out := JevOut{Available: false}
	if !s.UseJev || s.Jev == nil {
		return out
	}
	out.Stages = []JevStageCall{}
	tokens := struct{ In, Out int }{}

	call := func(name string, req jev.Request, stage *JevStageCall) bool {
		resp, err := s.Jev.Decide(ctx, req)
		stage.Name = name
		stage.Request = req
		if err != nil {
			stage.Error = err.Error()
			out.Error = name + ": " + err.Error()
			out.Stages = append(out.Stages, *stage)
			return false
		}
		stage.Response = resp
		stage.Answers = resp.Answers
		tokens.In += resp.Usage.InputTokens
		tokens.Out += resp.Usage.OutputTokens
		out.Stages = append(out.Stages, *stage)
		return true
	}

	// ---- Stage 1: situation assessment ----
	s1 := JevStageCall{}
	if !call("Situation assessment", jev.BuildStageRequest(state, nil, jev.Stage1Questions()), &s1) {
		out.Usage = map[string]int{"input_tokens": tokens.In, "output_tokens": tokens.Out}
		return out
	}

	// ---- Stage 2: conditional impact deep-dive ----
	s2 := JevStageCall{}
	s2Extras := map[string]any{"stage1_assessment": s1.Answers}
	if !call("Impact analysis", jev.BuildStageRequest(state, s2Extras, jev.Stage2Questions()), &s2) {
		out.Usage = map[string]int{"input_tokens": tokens.In, "output_tokens": tokens.Out}
		return out
	}

	// ---- Stage 3: final synthesis with the physical timeline ----
	s3 := JevStageCall{}
	tlPts := make([]map[string]any, 0, len(tl))
	for _, t := range tl {
		tlPts = append(tlPts, map[string]any{
			"horizon_h": t.HorizonHours, "probability": round2(t.Probability),
			"hazard_rate": round2(t.HazardRate),
			"max_depth_m": round2(t.MaxDepth), "affected_fraction": round2(t.AffectedFraction),
		})
	}
	s3Extras := map[string]any{
		"stage1_assessment": s1.Answers,
		"stage2_impact":     s2.Answers,
		"physical_model":    tlPts,
	}
	ok3 := call("Final synthesis", jev.BuildStageRequest(state, s3Extras, jev.Stage3Questions(state.FactorOptions)), &s3)

	out.Available = ok3
	out.Answers = s3.Answers
	out.Usage = map[string]int{"input_tokens": tokens.In, "output_tokens": tokens.Out}
	return out
}

// expectedOnset prefers the local threshold crossing; otherwise JEV's
// timing answer (scanned across all stages so both chain and loop modes
// work), and only then the river utilization crossing.
func expectedOnset(localH float64, out JevOut, p95Q float64, fd *weather.FloodData) float64 {
	if localH >= 0 {
		return localH
	}
	if out.Available {
		if t, ok := out.Answers["timing"]; ok && t.Type == "choice" {
			if h, ok := timingToHours(t.Choice); ok {
				return h
			}
		}
		for _, st := range out.Stages {
			if t, ok := st.Answers["timing"]; ok && t.Type == "choice" {
				if h, ok := timingToHours(t.Choice); ok {
					return h
				}
			}
		}
	}
	// river crossing: first forecast day ensemble max > p95
	if p95Q > 0 && fd != nil {
		for i, qm := range fd.RiverDischargeMax {
			if qm > p95Q {
				return float64(i)*24 + 12
			}
		}
	}
	return -1
}

func timingToHours(choice string) (float64, bool) {
	switch choice {
	case "already":
		return 0, true
	case "within_6h":
		return 6, true
	case "within_24h":
		return 24, true
	}
	return 0, false
}

// scaleTimeline rescales the physical timeline's cumulative probabilities
// (and the hazard rates, preserving shape) so the peak matches the final
// probability. The chart, the ring and the severity then agree at the peak.
func scaleTimeline(tl []hydro.HorizonPoint, target float64) []hydro.HorizonPoint {
	peak := peakTimelineProb(tl)
	if peak <= 0 || target <= 0 {
		return tl
	}
	f := clamp01(target / peak)
	out := append([]hydro.HorizonPoint(nil), tl...)
	for i := range out {
		out[i].Probability = clamp01(out[i].Probability * f)
		out[i].HazardRate = clamp01(out[i].HazardRate * f)
	}
	return out
}

func isSeverity(s string) bool {
	switch s {
	case "none", "low", "moderate", "high", "critical":
		return true
	}
	return false
}

func isMechanism(s string) bool {
	switch s {
	case "pluvial", "fluvial", "flash", "compound", "none":
		return true
	}
	return false
}

// applyDominantFactor re-ranks the physical model's factors using JEV's
// dominant_factor choice: the chosen factor moves to the top with full
// weight. JEV can only pick among the offered (physically grounded) names.
func applyDominantFactor(factors []hydro.Factor, out JevOut) []hydro.Factor {
	a, ok := out.Answers["dominant_factor"]
	if !ok || a.Type != "choice" || a.Choice == "" {
		return factors
	}
	for i, f := range factors {
		if jev.FactorKey(f.Name) == a.Choice {
			rest := append([]hydro.Factor(nil), factors[:i]...)
			rest = append(rest, factors[i+1:]...)
			f.Weight = 1.0
			return append([]hydro.Factor{f}, rest...)
		}
	}
	return factors
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func riverInfo(fd *weather.FloodData) hydro.RiverInfo {
	if fd == nil || (len(fd.RiverDischarge) == 0 && len(fd.HistDischarge) == 0) {
		return hydro.RiverInfo{Available: false}
	}
	cur := 0.0
	if len(fd.HistDischarge) > 0 {
		cur = fd.HistDischarge[len(fd.HistDischarge)-1]
	} else if len(fd.RiverDischarge) > 0 {
		cur = fd.RiverDischarge[0]
	}
	peakF := maxAll(fd.RiverDischarge)
	// Early-warning utilization uses the ensemble-max series when available.
	peakFMax := maxAll(fd.RiverDischargeMax)
	if peakFMax > 0 {
		peakF = peakFMax
	}
	p95 := percentile(fd.HistDischarge, 0.95)
	util := 0.0
	if p95 > 0 {
		util = peakF / p95
	}
	exceed := exceedanceProb(fd.HistDischarge, peakF)
	return hydro.RiverInfo{
		Available: true, CurrentQ: cur, ForecastQ: fd.RiverDischarge,
		ForecastQMax: fd.RiverDischargeMax,
		HistQ: fd.HistDischarge, ExceedanceProb: exceed, Utilization: util,
	}
}

// returnPeriodYears estimates the recurrence interval of the forecast peak
// from the historical daily record: RP = (N+1)/rank, converted to years.
func returnPeriodYears(hist []float64, peak float64, histDays int) float64 {
	if len(hist) < 30 || peak <= 0 {
		return 0
	}
	rank := 1 // rank of peak when inserted into the record
	for _, h := range hist {
		if h >= peak {
			rank++
		}
	}
	rpDays := float64(len(hist)+1) / float64(rank)
	return rpDays / 365
}

// riverScale classifies the sampled river pixel by absolute size.
func riverScale(p95Q float64) string {
	switch {
	case p95Q >= 1000:
		return "major_river"
	case p95Q >= 100:
		return "river"
	case p95Q >= 10:
		return "stream"
	default:
		return "local_drainage"
	}
}

func exceedanceProb(hist []float64, v float64) float64 {
	if len(hist) == 0 {
		return 0
	}
	n := 0
	for _, h := range hist {
		if v >= h && h > 0 {
			n++
		}
	}
	return float64(n) / float64(len(hist))
}

func percentile(vals []float64, p float64) float64 {
	// exclude zero/missing values so data gaps don't skew the distribution
	clean := make([]float64, 0, len(vals))
	for _, v := range vals {
		if v > 0 {
			clean = append(clean, v)
		}
	}
	if len(clean) == 0 {
		return 0
	}
	sorted := append([]float64(nil), clean...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j-1] > sorted[j]; j-- {
			sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
		}
	}
	idx := int(p * float64(len(sorted)-1))
	return sorted[idx]
}

func soilSatFromMoisture(sm float64) float64 {
	// wilting ~0.10, field capacity ~0.40 m3/m3. Cap at 0.95: field
	// capacity means "no more infiltration capacity", not "flood certain".
	return math.Min(0.95, clamp01((sm-0.10)/0.30))
}

func imperviousFromPopulation(pop int) float64 {
	switch {
	case pop >= 1_000_000:
		return 0.6
	case pop >= 100_000:
		return 0.45
	case pop >= 10_000:
		return 0.3
	default:
		return 0.15
	}
}

// blendEnsemble reruns the hydrological model once per ensemble member with
// that member's precipitation, then averages the members' cumulative
// probabilities per hour and blends them 50/50 with the deterministic run.
// Members that flood more/less often than the control run directly widen or
// narrow the probability — an honest uncertainty estimate.
func blendEnsemble(in hydro.Inputs, tl []hydro.HorizonPoint, ens *weather.Ensemble) []hydro.HorizonPoint {
	if len(tl) == 0 {
		return tl
	}
	mean := make([]float64, len(tl))
	n := 0
	for _, mem := range ens.Members {
		if len(mem) == 0 {
			continue
		}
		mIn := in
		mIn.HourlyPrecip = mem
		mRes := hydro.Run(mIn)
		for i := 0; i < len(tl) && i < len(mRes.Timeline); i++ {
			mean[i] += mRes.Timeline[i].Probability
		}
		n++
	}
	if n == 0 {
		return tl
	}
	for i := range tl {
		ensF := mean[i] / float64(n)
		tl[i].Probability = 0.5*tl[i].Probability + 0.5*ensF
	}
	return tl
}

func peakTimelineProb(tl []hydro.HorizonPoint) float64 {
	m := 0.0
	for _, t := range tl {
		if t.Probability > m {
			m = t.Probability
		}
	}
	return m
}

func horizonDepth(tl []hydro.HorizonPoint, h float64) float64 {
	for _, t := range tl {
		if t.HorizonHours == h {
			return t.MaxDepth
		}
	}
	return 0
}

func maxTimelineDepth(tl []hydro.HorizonPoint) float64 {
	m := 0.0
	for _, t := range tl {
		if t.MaxDepth > m {
			m = t.MaxDepth
		}
	}
	return m
}

func timelineAffected(tl []hydro.HorizonPoint, h float64) float64 {
	for _, t := range tl {
		if t.HorizonHours == h {
			return t.AffectedFraction
		}
	}
	return 0
}

func depressionFrac(tm *terrain.Metrics) float64 {
	n := len(tm.LowPoint)
	if n == 0 {
		return 0
	}
	c := 0
	for r := range tm.LowPoint {
		for col := range tm.LowPoint[r] {
			if tm.LowPoint[r][col] > 0.3 {
				c++
			}
		}
	}
	return float64(c) / float64(n*n)
}

func overallQuality(dq []DataSourceStatus) string {
	bad := 0
	for _, d := range dq {
		if d.Status != "fresh" {
			bad++
		}
	}
	if bad == 0 {
		return "good"
	}
	if bad >= 2 {
		return "poor"
	}
	return "partial"
}

func missingInputs(dq []DataSourceStatus) []string {
	out := []string{}
	for _, d := range dq {
		if d.Status != "fresh" {
			out = append(out, d.Name)
		}
	}
	return out
}

func confidenceFromJev(out JevOut) string {
	if !out.Available {
		return "Moderate"
	}
	if a, ok := out.Answers["confidence"]; ok {
		// score legend: 0 Low, 1 Moderate, 2 High
		switch {
		case a.Score >= 1.5:
			return "High"
		case a.Score >= 0.5:
			return "Moderate"
		default:
			return "Low"
		}
	}
	return "Moderate"
}

func status(name string, ok bool, detail string) DataSourceStatus {
	if ok {
		return DataSourceStatus{Name: name, Status: "fresh", Detail: detail}
	}
	return DataSourceStatus{Name: name, Status: "missing", Detail: detail}
}

func sum(v []float64, n int) float64 {
	if n > len(v) {
		n = len(v)
	}
	s := 0.0
	for _, x := range v[:n] {
		s += math.Max(0, x)
	}
	return s
}

func sumAll(v []float64) float64 { return sum(v, len(v)) }

func maxAll(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	return m
}

func firstNonZero(v []float64) float64 {
	for _, x := range v {
		if x > 0 {
			return x
		}
	}
	return 0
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

// ---- cache ----

func (s *Service) Store(r *Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	s.cache[r.ID] = r
	if len(s.cache) > 128 {
		for id := range s.cache {
			if id != r.ID {
				delete(s.cache, id)
				break
			}
		}
	}
}

func (s *Service) Get(id string) (*Result, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.cache[id]
	return r, ok
}

func (s *Service) nextID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("a%d_%d", time.Now().Unix(), s.seq)
}
