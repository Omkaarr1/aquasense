// Package hydro implements the physical rainfall-to-runoff, routing and
// inundation model, plus the time-dependent flood probability estimate.
// It is pure computation: all inputs come from the weather/terrain layers.
package hydro

// Inputs bundles everything the engine needs for one location analysis.
type Inputs struct {
	// Hourly precipitation forecast (mm/h), starting at the next clock hour.
	HourlyPrecip []float64
	// Total forecast rainfall over the simulated window (mm).
	RainForecastTotalMM float64
	// Reference evapotranspiration (mm/h), same length if available.
	HourlyET0 []float64
	// Soil saturation index 0..1 (fraction of available capacity already used).
	SoilSaturation float64
	// Soil water holding capacity in mm (root zone, approx).
	SoilCapacityMM float64
	// Impervious fraction 0..1 (urbanization proxy).
	ImperviousFraction float64
	// DrainageCapacityMM: standing water the ground/urban drainage can
	// remove per hour (mm). 0 → default 10 mm/h.
	DrainageCapacityMM float64
	// Terrain.
	Terrain TerrainInfo
	// River state (GloFAS-derived). Optional.
	River RiverInfo
}

type TerrainInfo struct {
	Size          int       `json:"size"`
	CellMeters    float64   `json:"cell_meters"`
	Height        [][]float64 `json:"height"`
	FlowDir       [][]int   `json:"flow_dir"`
	FlowAccum     [][]int   `json:"flow_accum"`
	LowPoint      [][]float64 `json:"low_point"`
	MeanSlope     float64   `json:"mean_slope"`
	CenterElev    float64   `json:"center_elev"`
	MinElev       float64   `json:"min_elev"`
}

type RiverInfo struct {
	Available      bool      `json:"available"`
	CurrentQ       float64   `json:"current_q"`       // m3/s latest reanalysis
	ForecastQ      []float64 `json:"forecast_q"`      // daily mean forecast m3/s
	ForecastQMax   []float64 `json:"forecast_q_max"`  // daily ensemble-max forecast m3/s
	HistQ          []float64 `json:"hist_q"`          // historical daily m3/s
	// Exceedance probability of forecast peak vs historical distribution.
	ExceedanceProb float64   `json:"exceedance_prob"`
	// Utilization: forecast peak / 95th percentile historical discharge.
	Utilization    float64   `json:"utilization"`
}
// HorizonPoint is the prediction at one future time window (plan §8, §27).
type HorizonPoint struct {
	HorizonHours  float64 `json:"horizon_hours"`
	Probability   float64 `json:"probability"`    // cumulative P(flood within horizon), 0..1
	HazardRate    float64 `json:"hazard_rate"`    // P(flood starts in this hour), 0..1
	ExpectedDepth float64 `json:"expected_depth"` // m at center cell
	MaxDepth      float64 `json:"max_depth"`      // m anywhere in grid
	AffectedAreaKm2 float64 `json:"affected_area_km2"`
	AffectedFraction float64 `json:"affected_fraction"`
}

// DepthMap is the per-cell water depth snapshot at a horizon.
type DepthMap struct {
	HorizonHours float64     `json:"horizon_hours"`
	Depth        [][]float64 `json:"depth"` // meters
}

// Factor is one explainable contributing factor (plan §46).
type Factor struct {
	Name    string  `json:"name"`
	Detail  string  `json:"detail"`
	Weight  float64 `json:"weight"` // 0..1 contribution strength
}

// Result is the full hydrological model output.
type Result struct {
	Timeline      []HorizonPoint `json:"timeline"`
	DepthMaps     []DepthMap     `json:"depth_maps"`
	DepthGrid     [][]float64    `json:"depth_grid"` // final state, meters
	PeakRunoff    float64        `json:"peak_runoff_mm_h"`
	TotalRunoffMM float64        `json:"total_runoff_mm"`
	SoilSatFinal  float64        `json:"soil_saturation_final"`
	Mechanism     string         `json:"mechanism"` // pluvial|fluvial|flash|compound|none
	MechanismProb map[string]float64 `json:"mechanism_probabilities"`
	Factors       []Factor       `json:"factors"`
	TimeToThresholdH float64     `json:"time_to_threshold_hours"` // -1 if never
	Rain24hMM     float64        `json:"rain_24h_mm"`
	RainForecastTotalMM float64  `json:"rain_forecast_total_mm"`
	RainMaxIntensityMMH float64  `json:"rain_max_intensity_mm_h"`
}

// dRow/dCol mirror the D8 encoding used by the terrain package.
var dRow = [8]int{0, 1, 1, 1, 0, -1, -1, -1}
var dCol = [8]int{1, 1, 0, -1, -1, -1, 0, 1}
