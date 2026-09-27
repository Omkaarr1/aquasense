package analysis

import (
	"context"
	"fmt"
	"math"

	"flood-predictor/internal/hydro"
	"flood-predictor/internal/jev"
)

// runJevLoop executes the fully JEV-driven iterative decision loop. Instead
// of a fixed 3-stage chain, a policy decides the next question batch from
// the answers accumulated so far:
//
//	R1  Situation assessment  — opening batch (who/what is driving risk).
//	R2  Impact analysis       — impact questions + meta-question; JEV itself
//	                            picks which factor to examine next.
//	R3  Focused deep-dive     — follow-up batch for JEV's chosen focus
//	                            (skipped when JEV answers "none" or the
//	                            situation is clearly benign).
//	R4  Synthesis             — the final probability is re-sampled 3x and
//	                            averaged to tame sampling variance, then the
//	                            operational questions (urgency, action,
//	                            confidence) are asked once with the average
//	                            in context.
//
// Every round receives the accumulated prior answers and the physical
// model's probability timeline as context, so the conversation builds on
// itself. Each round degrades gracefully: a failed round is recorded and
// the loop continues with whatever evidence it has.
func runJevLoop(ctx context.Context, s *Service, state jev.FloodState, tl []hydro.HorizonPoint) JevOut {
	out := JevOut{Available: false}
	if !s.UseJev || s.Jev == nil {
		return out
	}
	out.Stages = []JevStageCall{}
	tokens := struct{ In, Out int }{}

	tlPts := make([]map[string]any, 0, len(tl))
	for _, t := range tl {
		tlPts = append(tlPts, map[string]any{
			"horizon_h": t.HorizonHours, "probability": round2(t.Probability),
			"max_depth_m": round2(t.MaxDepth), "affected_fraction": round2(t.AffectedFraction),
		})
	}

	accum := map[string]jev.Answer{}
	call := func(name string, qs map[string]jev.Question) (map[string]jev.Answer, bool) {
		st := JevStageCall{}
		extras := map[string]any{
			"prior_answers":  accum,
			"physical_model": tlPts,
		}
		req := jev.BuildStageRequest(state, extras, qs)
		resp, err := s.Jev.Decide(ctx, req)
		st.Name = name
		st.Request = req
		if err != nil {
			st.Error = err.Error()
			out.Error = name + ": " + err.Error()
			out.Stages = append(out.Stages, st)
			return nil, false
		}
		st.Response = resp
		st.Answers = resp.Answers
		tokens.In += resp.Usage.InputTokens
		tokens.Out += resp.Usage.OutputTokens
		out.Stages = append(out.Stages, st)
		for k, v := range resp.Answers {
			accum[k] = v
		}
		return resp.Answers, true
	}

	// ---- R1: situation assessment ----
	a1, ok := call("Situation assessment", jev.Stage1Questions())
	if !ok {
		out.Usage = map[string]int{"input_tokens": tokens.In, "output_tokens": tokens.Out}
		return out
	}

	// Policy gate: a clearly benign situation (no driver, both threat
	// probabilities low) skips the deep-dive rounds and goes straight to
	// synthesis — fewer calls for certain no-flood cases.
	benign := false
	if d, ok := a1["dominant_situation"]; ok && d.Choice == "neither" {
		rt := answerNoul(a1, "river_threat")
		nt := answerNoul(a1, "rain_threat")
		benign = rt < 0.3 && nt < 0.3
	}

	// ---- R2: impact deep-dive + meta-question ----
	focus := ""
	if !benign {
		a2, ok2 := call("Impact analysis", jev.DeepDiveQuestions())
		if ok2 {
			if m, ok := a2["examine_next"]; ok && m.Type == "choice" {
				focus = m.Choice
			}
		}
	}

	// ---- R3: focused follow-up on JEV's chosen factor ----
	if qs := jev.FocusQuestions(focus); qs != nil {
		call("Focused deep-dive: "+focus, qs)
	}

	// ---- R4: synthesis with re-sample aggregation ----
	samples := []float64{}
	var lastConf float64
	const resamples = 3
	for i := 0; i < resamples; i++ {
		ans, ok := call(fmt.Sprintf("Probability re-sample %d/%d", i+1, resamples), jev.ProbabilityQuestion())
		if !ok {
			break
		}
		if a, ok := ans["flood_likely"]; ok {
			samples = append(samples, a.Noul)
			lastConf = a.Confidence
		}
	}

	okSyn := false
	if len(samples) > 0 {
		// Feed the averaged probability back as context for the final
		// operational questions, then restore it: the synthesis answer
		// must not overwrite the aggregated probability.
		// Round to 4 decimals: averaging introduces float noise (e.g.
		// 0.6999999999999998 for 3x0.7) that has no real meaning.
		avg := jev.Answer{Type: "noul", Noul: round4(mean(samples)), Confidence: lastConf}
		accum["flood_likely"] = avg
		_, okSyn = call("Final synthesis", jev.Stage3Questions(state.FactorOptions))
		accum["flood_likely"] = avg
	}

	out.Available = okSyn
	out.Answers = accum
	out.Usage = map[string]int{"input_tokens": tokens.In, "output_tokens": tokens.Out}
	return out
}

func answerNoul(answers map[string]jev.Answer, key string) float64 {
	if a, ok := answers[key]; ok {
		return a.Noul
	}
	return 0
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
