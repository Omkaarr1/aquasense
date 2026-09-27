package eval

import "testing"

func TestLoadEvents(t *testing.T) {
	events, err := LoadEvents()
	if err != nil {
		t.Fatalf("LoadEvents: %v", err)
	}
	if len(events) < 5 {
		t.Fatalf("expected at least 5 events, got %d", len(events))
	}
	floods, controls := 0, 0
	for _, e := range events {
		if e.Flooded {
			floods++
		} else {
			controls++
		}
		if e.Lat == 0 || e.Lon == 0 {
			t.Fatalf("event %q has zero coords", e.Name)
		}
	}
	if floods == 0 || controls == 0 {
		t.Fatalf("expected both floods and controls, got %d/%d", floods, controls)
	}
}

func TestScore(t *testing.T) {
	cases := []CaseResult{
		{Event: Event{Name: "a", Flooded: true}, Probability: 0.9},
		{Event: Event{Name: "b", Flooded: true}, Probability: 0.4},
		{Event: Event{Name: "c", Flooded: false}, Probability: 0.1},
		{Event: Event{Name: "d", Flooded: false}, Probability: 0.7},
		{Event: Event{Name: "skipped", Flooded: true}, Skipped: "old"},
	}
	m := Score(cases)
	if m.N != 4 {
		t.Fatalf("expected 4 evaluated cases, got %d", m.N)
	}
	// (0.9,1) (0.4,1) (0.1,0) (0.7,0): brier = (0.01+0.36+0.01+0.49)/4
	if m.Brier < 0.21 || m.Brier > 0.22 {
		t.Fatalf("unexpected brier: %f", m.Brier)
	}
	if m.Precision != 0.5 || m.Recall != 0.5 {
		t.Fatalf("unexpected precision/recall: %v %v", m.Precision, m.Recall)
	}
}

func TestScoreEmpty(t *testing.T) {
	if m := Score(nil); m.N != 0 || m.Brier != 0 {
		t.Fatalf("expected zero metrics for empty cases")
	}
}

func TestFitCalibration(t *testing.T) {
	// Perfectly sorted cases should fit near identity; a degenerate inverted
	// set must fall back to identity.
	good := []CaseResult{
		{Event: Event{Flooded: true}, Probability: 0.9},
		{Event: Event{Flooded: true}, Probability: 0.8},
		{Event: Event{Flooded: false}, Probability: 0.2},
		{Event: Event{Flooded: false}, Probability: 0.1},
		{Event: Event{Flooded: true}, Probability: 0.85},
		{Event: Event{Flooded: false}, Probability: 0.15},
	}
	slope, intercept := FitCalibration(good)
	if slope <= 0 {
		t.Fatalf("slope must be positive, got %f", slope)
	}
	if slope > 20 || intercept > 20 || intercept < -20 {
		t.Fatalf("degenerate calibration fit: %f %f", slope, intercept)
	}
	// Fewer than 5 cases: identity.
	if s, i := FitCalibration(good[:3]); s != 1 || i != 0 {
		t.Fatalf("expected identity calibration for tiny sample, got %f %f", s, i)
	}
}
