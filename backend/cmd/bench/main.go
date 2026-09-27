// Command bench compares the two JEV decision modes ("chain" = fixed
// 3-stage chain blended 70/30 with the physics model, "loop" = iterative
// JEV-driven rounds, all-JEV probability) for accuracy and stability.
//
// Without ground-truth flood records, stability is the accuracy proxy:
// a trustworthy predictor repeats the same verdict for the same conditions.
// For each location and mode it reports:
//
//	mean   — mean final probability across repeats
//	std    — standard deviation across repeats (lower = more stable)
//	dev    — mean |final − physics| (how far JEV strays from the physical model)
//	conf   — mean self-reported JEV confidence (0-2)
//	tokens — mean total JEV tokens per analysis (cost)
//
// Usage: go run ./cmd/bench -repeats 3 -locations "Mumbai:19.076:72.8777,..."
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"flood-predictor/internal/analysis"
	"flood-predictor/internal/config"
	"flood-predictor/internal/jev"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
)

type loc struct {
	Name string
	Lat  float64
	Lon  float64
}

func main() {
	locsFlag := flag.String("locations",
		"Mumbai:19.0760:72.8777,Patna:25.5941:85.1376,Chennai:13.0827:80.2707",
		"comma-separated name:lat:lon")
	repeats := flag.Int("repeats", 3, "analyses per location per mode")
	modes := flag.String("modes", "chain,loop", "comma-separated modes to compare")
	flag.Parse()

	var locs []loc
	for _, part := range strings.Split(*locsFlag, ",") {
		f := strings.Split(strings.TrimSpace(part), ":")
		if len(f) != 3 {
			fmt.Fprintf(os.Stderr, "bad location %q (want name:lat:lon)\n", part)
			os.Exit(1)
		}
		var la, lo float64
		fmt.Sscanf(f[1], "%f", &la)
		fmt.Sscanf(f[2], "%f", &lo)
		locs = append(locs, loc{f[0], la, lo})
	}

	cfg := config.Load()
	if cfg.CmdAPIKey == "" {
		fmt.Fprintln(os.Stderr, "CMD_API_KEY not set; JEV unavailable")
		os.Exit(1)
	}

	type cell struct {
		mean, std, dev, conf float64
		glofas               float64 // mean |final − GloFAS exceedance prob|
		tokens               float64
		ok, jevOK            int
	}
	results := map[string]map[string]*cell{} // mode -> location -> cell

	for _, mode := range strings.Split(*modes, ",") {
		mode = strings.TrimSpace(mode)
		results[mode] = map[string]*cell{}
		for _, l := range locs {
			c := &cell{}
			results[mode][l.Name] = c
			probs := []float64{}
			devs := []float64{}
			glofasDevs := []float64{}
			confs := []float64{}
			toks := []float64{}
			for i := 0; i < *repeats; i++ {
				svc := analysis.NewService(
					weather.NewGeocoder(), weather.NewForecastClient(),
					weather.NewArchiveClient(), weather.NewFloodClient(),
					weather.NewEnsembleClient(),
					terrain.NewFetcher(), jev.New(cfg.CmdAPIKey), true,
				)
				svc.JevMode = mode
				res, err := svc.Analyze(context.Background(), analysis.LocationInfo{
					Name: l.Name, Lat: l.Lat, Lon: l.Lon,
				})
				if err != nil {
					fmt.Fprintf(os.Stderr, "[%s/%s] run %d failed: %v\n", mode, l.Name, i+1, err)
					continue
				}
				c.ok++
				probs = append(probs, res.FinalProbability)
				physics := 0.0
				for _, t := range res.Timeline {
					if t.Probability > physics {
						physics = t.Probability
					}
				}
				devs = append(devs, math.Abs(res.FinalProbability-physics))
				// External reference: agreement with the GloFAS exceedance
				// probability of the forecast river peak.
				if res.River.Available && res.River.ExceedanceProb > 0 {
					glofasDevs = append(glofasDevs,
						math.Abs(res.FinalProbability-res.River.ExceedanceProb))
				}
				if res.Confidence == "High" {
					confs = append(confs, 2)
				} else if res.Confidence == "Moderate" {
					confs = append(confs, 1)
				} else {
					confs = append(confs, 0)
				}
				if res.Jev.Available {
					c.jevOK++
					if u, ok := res.Jev.Usage.(map[string]int); ok {
						toks = append(toks, float64(u["input_tokens"]+u["output_tokens"]))
					}
				}
				if res.Jev.Error != "" {
					fmt.Fprintf(os.Stderr, "[%s/%s] run %d jev error: %s\n", mode, l.Name, i+1, res.Jev.Error)
				}
				time.Sleep(1500 * time.Millisecond)
			}
			c.mean = mean(probs)
			c.std = stdev(probs)
			c.dev = mean(devs)
			c.glofas = mean(glofasDevs)
			c.conf = mean(confs)
			c.tokens = mean(toks)
			fmt.Printf("[%s/%s] ok=%d jevOK=%d mean=%.3f std=%.3f dev=%.3f glofas=%.3f conf=%.2f tokens=%.0f\n",
				mode, l.Name, c.ok, c.jevOK, c.mean, c.std, c.dev, c.glofas, c.conf, c.tokens)
		}
	}

	fmt.Println("\n================ SUMMARY ================")
	fmt.Printf("%-8s %-10s %7s %7s %7s %7s %6s %8s\n", "mode", "location", "mean", "std", "dev", "glofas", "conf", "tokens")
	for _, mode := range strings.Split(*modes, ",") {
		mode = strings.TrimSpace(mode)
		var sStd, sDev, sGlofas, sConf, sTok float64
		n := 0
		for _, l := range locs {
			c := results[mode][l.Name]
			fmt.Printf("%-8s %-10s %7.3f %7.3f %7.3f %7.3f %6.2f %8.0f\n",
				mode, l.Name, c.mean, c.std, c.dev, c.glofas, c.conf, c.tokens)
			sStd += c.std
			sDev += c.dev
			sGlofas += c.glofas
			sConf += c.conf
			sTok += c.tokens
			n++
		}
		if n > 0 {
			fmt.Printf("%-8s %-10s %7s %7.3f %7.3f %7.3f %6.2f %8.0f  (averages)\n",
				mode, "ALL", "-", sStd/float64(n), sDev/float64(n), sGlofas/float64(n), sConf/float64(n), sTok/float64(n))
		}
	}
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

func stdev(v []float64) float64 {
	if len(v) < 2 {
		return 0
	}
	m := mean(v)
	s := 0.0
	for _, x := range v {
		s += (x - m) * (x - m)
	}
	return math.Sqrt(s / float64(len(v)-1))
}
