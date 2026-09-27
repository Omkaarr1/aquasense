package jev

import (
	"encoding/json"
)

// FloodState is the compact derived physical state sent to Jev (plan §22-24).
// Only decision-relevant features — never raw data.
type FloodState struct {
	Location          string  `json:"location"`
	HorizonHours      float64 `json:"horizon_hours"`
	Rain1hMM          float64 `json:"rain_1h_mm"`
	Rain24hMM         float64 `json:"rain_24h_mm"`
	RainMaxIntensity  float64 `json:"rain_max_intensity_mm_h"`
	RainForecastTotal float64 `json:"rain_forecast_total_mm"`
	ForecastTrend     string  `json:"forecast_trend"` // increasing|steady|decreasing
	SoilSaturation    float64 `json:"soil_saturation"`
	PeakRunoffMMH     float64 `json:"peak_runoff_mm_h"`
	TotalRunoffMM     float64 `json:"total_runoff_mm"`
	RiverAvailable    bool    `json:"river_available"`
	RiverUtilization  float64 `json:"river_capacity_utilization"`
	RiverScale        string  `json:"river_scale"` // major_river|river|stream|local_drainage
	RiverPeakQ        float64 `json:"river_peak_forecast_q_m3s"`
	RiverP95Q         float64 `json:"river_p95_discharge_m3s"`
	RiverSpateDays    int     `json:"river_spate_days"` // last 14 days above 1.3x median
	TerrainRisk       float64 `json:"terrain_low_point_score"`
	MeanSlope         float64 `json:"mean_slope"`
	ExpectedDepthM    float64 `json:"expected_depth_m"`
	MaxDepthM         float64 `json:"max_depth_m"`
	AffectedFraction  float64 `json:"affected_area_fraction"`
	TimeToThresholdH  float64 `json:"time_to_threshold_h"`
	ModelProbability  float64 `json:"physical_model_probability"`
	DataQuality       string  `json:"data_quality"` // good|partial|poor
	MissingInputs     []string `json:"missing_inputs,omitempty"`

	// Observed (not forecast) rainfall over the last 24h.
	ObservedRain24h float64 `json:"observed_rain_24h_mm"`
	// ImperviousFraction: modelled impervious cover used by the physical
	// engine (built-up estimate or population proxy).
	ImperviousFraction float64 `json:"impervious_fraction"`
	// BuiltUpFraction: measured built-up density from satellite imagery
	// when available.
	BuiltUpFraction float64  `json:"built_up_fraction,omitempty"`
	BuiltUpSource   string   `json:"built_up_source,omitempty"`
	// FactorOptions: the physical model's contributing-factor names, offered
	// to JEV for the dominant_factor choice in the synthesis stage.
	FactorOptions []string `json:"factor_options,omitempty"`
}

// FloodQuestions returns the standard decision questions for flood risk.
func FloodQuestions() map[string]Question {
	return map[string]Question{
		"flood_likely": {
			Type: "noul",
			Instructions: "Will this location experience flooding above the defined threshold (water depth > 15 cm) within the stated horizon? " +
				"Weigh the river signal strongly: for a major river, a forecast discharge far above its 95th-percentile level (river_capacity_utilization > 1.5) " +
				"means overbank flow and inundation of nearby low-lying areas is likely, even when the local grid shows no standing water.",
			Criteria: map[string]string{
				"true":  "river overbank flow likely to inundate the area, or local runoff/drainage exceeds capacity",
				"false": "river stays within banks and local drainage handles the rainfall",
			},
		},
		"severity": {
			Type:         "choice",
			Instructions: "What is the flood severity class for this location?",
			Criteria: map[string]string{
				"none":     "no significant risk",
				"low":      "minor water accumulation, below ~15 cm",
				"moderate": "nuisance flooding 15-30 cm, drainage overwhelmed",
				"high":     "significant flooding 30-60 cm, roads impassable",
				"critical": "severe flooding > 60 cm, danger to life and property",
			},
		},
		"mechanism": {
			Type:         "choice",
			Instructions: "What is the dominant flood mechanism?",
			Criteria: map[string]string{
				"pluvial": "rainfall exceeds local drainage/infiltration capacity",
				"fluvial": "river or stream exceeds channel capacity",
				"flash":   "intense rainfall and rapid runoff on steep terrain",
				"compound": "multiple mechanisms simultaneously",
				"none":    "no flooding expected",
			},
		},
		"alert_urgency": {
			Type:         "score",
			Instructions: "What operational alert urgency does this state warrant?",
			Criteria:     []string{"Normal", "Watch", "Elevated", "High", "Critical"},
		},
		"confidence": {
			Type:         "score",
			Instructions: "How reliable is the prediction given the data quality and coverage?",
			Criteria:     []string{"Low", "Moderate", "High"},
		},
	}
}

// BuildRequest assembles the single-shot System One request (kept for
// compatibility and tests).
func BuildRequest(state FloodState) Request {
	return Request{
		Model:     Model,
		State:     marshalState(state),
		Questions: FloodQuestions(),
	}
}

// mergeState serializes the base state plus stage-specific context
// (previous stages' answers, the physical timeline, etc.) into one JSON state.
func mergeState(base FloodState, extras map[string]any) string {
	root := map[string]any{}
	if b, err := json.Marshal(base); err == nil {
		_ = json.Unmarshal(b, &root)
	}
	for k, v := range extras {
		root[k] = v
	}
	b, err := json.Marshal(root)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// BuildStageRequest assembles a System One request for one stage of the
// decision chain, embedding prior-stage context into the state.
func BuildStageRequest(base FloodState, extras map[string]any, questions map[string]Question) Request {
	return Request{
		Model:     Model,
		State:     mergeState(base, extras),
		Questions: questions,
	}
}

// Stage1Questions — situation assessment: what is driving the risk?
func Stage1Questions() map[string]Question {
	return map[string]Question{
		"rain_threat": {
			Type:         "noul",
			Instructions: "Does the rainfall alone (accumulation, intensity, trend, soil saturation) threaten to exceed local drainage and infiltration capacity?",
		},
		"river_threat": {
			Type: "noul",
			Instructions: "Does the river signal indicate likely overbank flow near this location? " +
				"Consider river_capacity_utilization (forecast ensemble-max vs 95th-percentile discharge), river_scale, and river_spate_days (persistence).",
		},
		"terrain_vulnerability": {
			Type:         "score",
			Instructions: "How vulnerable is the terrain to flooding (low-lying depressions, flatness, drainage)?",
			Criteria:     []string{"Robust", "Moderate", "Vulnerable", "Highly vulnerable"},
		},
		"dominant_situation": {
			Type:         "choice",
			Instructions: "What is the dominant driver of the current flood risk?",
			Criteria: map[string]string{
				"rain_driven":  "local rainfall overwhelming drainage/infiltration",
				"river_driven": "upstream river discharge and overbank flow",
				"both":         "rainfall and river signals compound each other",
				"neither":      "no significant driver present",
			},
		},
	}
}

// Stage2Questions — conditional deep-dive on impact and timing.
func Stage2Questions() map[string]Question {
	return map[string]Question{
		"inundation_likelihood": {
			Type: "noul",
			Instructions: "Given the stage-1 situation assessment (in stage1_assessment), what is the probability that water depth exceeds 15 cm at this location within the horizon? " +
				"For river-driven situations on major rivers, overbank flow typically inundates low-lying connected areas even when the local grid shows no standing water yet.",
		},
		"severity": {
			Type:         "choice",
			Instructions: "What flood severity should the public be warned about?",
			Criteria: map[string]string{
				"none":     "no significant risk",
				"low":      "minor accumulation below ~15 cm",
				"moderate": "15-30 cm, drainage overwhelmed",
				"high":     "30-60 cm, roads impassable",
				"critical": "> 60 cm, danger to life and property",
			},
		},
		"mechanism": {
			Type: "choice",
			Instructions: "What is the dominant flood mechanism for this situation? " +
				"Consider the drivers identified in the stage-1 assessment, the terrain, and the river signal.",
			Criteria: map[string]string{
				"pluvial":  "rainfall exceeds local drainage/infiltration capacity",
				"fluvial":  "river or stream exceeds channel capacity",
				"flash":    "intense rainfall and rapid runoff on steep terrain",
				"compound": "multiple mechanisms simultaneously",
				"none":     "no flooding expected",
			},
		},
		"timing": {
			Type:         "choice",
			Instructions: "When is the risk expected to materialize?",
			Criteria: map[string]string{
				"already":     "flooding is occurring now",
				"within_6h":   "expected within 6 hours",
				"within_24h":  "expected within 24 hours",
				"beyond_24h":  "later than 24 hours",
				"not_expected": "no flooding expected in this horizon",
			},
		},
		"exposure": {
			Type:         "score",
			Instructions: "How exposed is this area to the identified driver (hydraulically connected to the river, in the rainfall footprint)?",
			Criteria:     []string{"Sheltered", "Partly exposed", "Exposed", "Directly in the impact path"},
		},
	}
}

// DeepDiveQuestions — iterative loop round 2: impact questions plus a
// meta-question in which JEV itself chooses which factor deserves a
// dedicated follow-up round.
func DeepDiveQuestions() map[string]Question {
	return map[string]Question{
		"inundation_likelihood": {
			Type: "noul",
			Instructions: "Given the situation assessment (prior_answers), what is the probability that water depth exceeds 15 cm at this location within the horizon? " +
				"For river-driven situations on major rivers, overbank flow typically inundates low-lying connected areas even when the local grid shows no standing water yet.",
		},
		"severity": {
			Type:         "choice",
			Instructions: "What flood severity should the public be warned about?",
			Criteria: map[string]string{
				"none":     "no significant risk",
				"low":      "minor accumulation below ~15 cm",
				"moderate": "15-30 cm, drainage overwhelmed",
				"high":     "30-60 cm, roads impassable",
				"critical": "> 60 cm, danger to life and property",
			},
		},
		"mechanism": {
			Type: "choice",
			Instructions: "What is the dominant flood mechanism for this situation? " +
				"Consider the drivers identified in the situation assessment, the terrain, and the river signal.",
			Criteria: map[string]string{
				"pluvial":  "rainfall exceeds local drainage/infiltration capacity",
				"fluvial":  "river or stream exceeds channel capacity",
				"flash":    "intense rainfall and rapid runoff on steep terrain",
				"compound": "multiple mechanisms simultaneously",
				"none":     "no flooding expected",
			},
		},
		"timing": {
			Type:         "choice",
			Instructions: "When is the risk expected to materialize?",
			Criteria: map[string]string{
				"already":      "flooding is occurring now",
				"within_6h":    "expected within 6 hours",
				"within_24h":   "expected within 24 hours",
				"beyond_24h":   "later than 24 hours",
				"not_expected": "no flooding expected in this horizon",
			},
		},
		"exposure": {
			Type:         "score",
			Instructions: "How exposed is this area to the identified driver (hydraulically connected to the river, in the rainfall footprint)?",
			Criteria:     []string{"Sheltered", "Partly exposed", "Exposed", "Directly in the impact path"},
		},
		"examine_next": {
			Type: "choice",
			Instructions: "META: which single factor is most uncertain or most likely to change your final answer? " +
				"The next round will ask focused questions about the factor you pick.",
			Criteria: map[string]string{
				"rain_runoff":      "rainfall accumulation/intensity vs runoff generation is unclear",
				"river_discharge":  "river capacity utilization and overbank likelihood is unclear",
				"terrain_drainage": "terrain trapping and drainage capacity is unclear",
				"timing_onset":     "when the risk materializes is unclear",
				"none":             "evidence is sufficient, no follow-up needed",
			},
		},
	}
}

// FocusQuestions returns the focused follow-up batch for the factor JEV
// selected in the examine_next meta-question. Returns nil when nothing
// needs a follow-up.
func FocusQuestions(focus string) map[string]Question {
	switch focus {
	case "rain_runoff":
		return map[string]Question{
			"runoff_exceeds_drainage": {
				Type:         "noul",
				Instructions: "Will the generated runoff (peak_runoff_mm_h, total_runoff_mm) exceed the local drainage capacity within the horizon?",
			},
			"intensity_spike_threat": {
				Type:         "noul",
				Instructions: "Does the forecast contain an intensity spike (rain_max_intensity_mm_h) capable of overwhelming drainage even briefly?",
			},
		}
	case "river_discharge":
		return map[string]Question{
			"bank_overflow_likely": {
				Type: "noul",
				Instructions: "Will the river exceed its banks near this location? Weigh river_capacity_utilization (ensemble-max vs 95th-percentile), " +
					"river_scale, and river_spate_days (persistence of above-median discharge).",
			},
			"inundation_connectivity": {
				Type:         "noul",
				Instructions: "If the river overflows, is this location hydraulically connected to the flooded channel (low-lying, near floodplain)?",
			},
		}
	case "terrain_drainage":
		return map[string]Question{
			"terrain_trap_likely": {
				Type:         "noul",
				Instructions: "Given terrain_low_point_score, depression_fraction and mean_slope, will water accumulate and persist at this location rather than drain away?",
			},
			"drainage_sufficient": {
				Type:         "noul",
				Instructions: "Is the implied drainage capacity sufficient for the expected water input (rain + river) at this location?",
			},
		}
	case "timing_onset":
		return map[string]Question{
			"onset_within_6h": {
				Type:         "noul",
				Instructions: "Given the timeline and current rain/river state, is flooding above 15 cm likely to begin within 6 hours?",
			},
			"onset_within_24h": {
				Type:         "noul",
				Instructions: "Is flooding above 15 cm likely to begin within 24 hours (but after 6)?",
			},
		}
	default:
		return nil
	}
}

// ProbabilityQuestion is the single re-sampleable final probability. It is
// asked several times in the loop's synthesis round and averaged to tame
// sampling variance.
func ProbabilityQuestion() map[string]Question {
	return map[string]Question{
		"flood_likely": {
			Type: "noul",
			Instructions: "FINAL CALIBRATED PROBABILITY: considering the situation assessment, the impact analysis, any focused follow-up, and the physical model's " +
				"own probability timeline (physical_model), what is the overall probability of flooding above 15 cm within the horizon? " +
				"Reconcile the evidence: when signals disagree, trust the driver with the strongest, most persistent evidence.",
		},
	}
}

// FactorKey slugs a factor name into a choice-criteria key.
func FactorKey(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			out = append(out, r+('a'-'A'))
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	return string(out)
}

// Stage3Questions — final synthesis: the calibrated decision. When
// factorOptions is non-empty, a dominant_factor question lets JEV pick the
// single most contributing factor among the physical model's candidates.
func Stage3Questions(factorOptions []string) map[string]Question {
	qs := map[string]Question{
		"flood_likely": {
			Type: "noul",
			Instructions: "FINAL CALIBRATED PROBABILITY: considering the stage-1 situation assessment, the stage-2 impact analysis, and the physical model's own " +
				"probability timeline (physical_model), what is the overall probability of flooding above 15 cm within the horizon? " +
				"Reconcile the stages: when they disagree, trust the driver with the strongest, most persistent evidence.",
		},
		"alert_urgency": {
			Type:         "score",
			Instructions: "What operational alert urgency should be issued right now?",
			Criteria:     []string{"Normal", "Watch", "Elevated", "High", "Critical"},
		},
		"recommended_action": {
			Type:         "choice",
			Instructions: "What should operators do?",
			Criteria: map[string]string{
				"monitor": "keep watching, no action needed",
				"prepare": "pre-position resources, brief teams",
				"act_now": "issue public warnings, close risky roads",
				"escalate": "activate emergency response and evacuation",
			},
		},
		"confidence": {
			Type:         "score",
			Instructions: "How reliable is this final assessment given data quality and stage agreement?",
			Criteria:     []string{"Low", "Moderate", "High"},
		},
	}
	if len(factorOptions) > 0 {
		criteria := map[string]string{}
		for _, f := range factorOptions {
			criteria[FactorKey(f)] = f
		}
		qs["dominant_factor"] = Question{
			Type: "choice",
			Instructions: "Which SINGLE factor contributes most to the current flood risk at this location? " +
				"Choose exactly one from the factor_options offered in the state.",
			Criteria: criteria,
		}
	}
	return qs
}
