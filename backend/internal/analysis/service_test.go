package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"flood-predictor/internal/jev"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
)

func tilePNG() []byte {
	ts := 256
	img := image.NewRGBA(image.Rect(0, 0, ts, ts))
	for y := 0; y < ts; y++ {
		for x := 0; x < ts; x++ {
			elev := 50.0 + 20.0*math.Sin(float64(x)/30) + 10.0*math.Cos(float64(y)/25)
			v := int(math.Round((elev + 32768.0) * 256.0))
			img.SetRGBA(x, y, color.RGBA{
				uint8((v >> 16) & 0xFF), uint8((v >> 8) & 0xFF), uint8(v & 0xFF), 255,
			})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

type roundTripper func(r *http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockClient(handler func(path string, r *http.Request) (int, string)) *http.Client {
	return &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		code, body := handler(r.URL.Path, r)
		resp := &http.Response{
			StatusCode: code,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     http.Header{"Content-Type": []string{"application/json"}},
		}
		if strings.HasSuffix(r.URL.Path, ".png") {
			resp.Header.Set("Content-Type", "image/png")
		}
		return resp, nil
	})}
}

// ensembleJSON builds an Open-Meteo-style ensemble response: a control
// series plus n-1 member series of `hours` hourly precipitation values.
func ensembleJSON(n, hours int) string {
	hourly := map[string]any{
		"time": make([]string, hours),
	}
	for i := 0; i < hours; i++ {
		hourly["time"].([]string)[i] = fmt.Sprintf("2026-09-26T%02d:00", i)
	}
	for m := 0; m < n; m++ {
		key := "precipitation"
		if m > 0 {
			key = fmt.Sprintf("precipitation_member%02d", m)
		}
		vals := make([]float64, hours)
		for i := range vals {
			vals[i] = float64((m+i)%3) * 5
		}
		hourly[key] = vals
	}
	b, _ := json.Marshal(map[string]any{"latitude": 1, "longitude": 2, "hourly": hourly})
	return string(b)
}

func TestFullPipeline(t *testing.T) {
	// Forecast hours relative to now so the observed/forecast split in
	// GetForecast yields a non-empty future series: 3 observed hours
	// (2, 18, 25 mm) + 3 future hours (30, 35, 40 mm).
	now := time.Now().UTC().Truncate(time.Hour)
	fcTimes := []string{}
	fcPrecip := []float64{}
	for i := -2; i <= 3; i++ {
		fcTimes = append(fcTimes, now.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
		if i <= 0 {
			fcPrecip = append(fcPrecip, float64(25+i*10)) // 5, 15, 25
		} else {
			fcPrecip = append(fcPrecip, 25+float64(i)*5) // 30, 35, 40
		}
	}
	httpClient := newMockClient(func(path string, r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(path, ".png"):
			return 200, string(tilePNG())
		case strings.Contains(path, "/forecast"):
			tStr, _ := json.Marshal(fcTimes)
			pStr, _ := json.Marshal(fcPrecip)
			return 200, fmt.Sprintf(`{"latitude":1,"longitude":2,"timezone":"UTC","utc_offset_seconds":0,"hourly":{
				"time":%s,
				"precipitation":%s,
				"soil_moisture_0_to_7cm":[0.33],
				"et0_fao_evapotranspiration":[0.1,0.1,0.1,0.1,0.1,0.1],
				"weather_code":[61,65,65,65,65,65]}}`,
				tStr, pStr)
		case strings.Contains(path, "/archive"):
			return 200, `{"daily":{"time":["2026-09-25"],"precipitation_sum":[12.0],
				"soil_moisture_0_to_7cm_mean":[0.3],"soil_moisture_7_to_28cm_mean":[0.28]}}`
		case strings.Contains(path, "/flood"):
			end := time.Now().UTC().AddDate(0, 0, -1)
			start := end.AddDate(0, 0, -59)
			var times []string
			var discharge []float64
			for d := 0; d < 63; d++ {
				times = append(times, start.AddDate(0, 0, d).Format("2006-01-02"))
				if d < 60 {
					discharge = append(discharge, 300.0)
				} else {
					discharge = append(discharge, 900.0)
				}
			}
			b, _ := json.Marshal(map[string]any{
				"daily": map[string]any{"time": times, "river_discharge_mean": discharge, "river_discharge_max": discharge},
			})
			return 200, string(b)
		case strings.Contains(path, "/ensemble"):
			return 200, ensembleJSON(4, 3)
		case strings.Contains(path, "/systemone"):
			return 200, `{"model":"typesafe/jev","answers":{
				"flood_likely":{"type":"noul","noul":0.7},
				"severity":{"type":"choice","choice":"moderate","confidence":0.7,"probabilities":{"moderate":0.6}},
				"mechanism":{"type":"choice","choice":"pluvial","confidence":0.6},
				"alert_urgency":{"type":"score","score":2.2,"confidence":0.6,"legend":{"0":"Normal"}},
				"confidence":{"type":"score","score":1.6,"confidence":0.6,"legend":{"0":"Low"}}},
				"usage":{"input_tokens":400,"output_tokens":25}}`
		case strings.Contains(path, "/search"):
			return 200, `{"results":[{"id":1,"name":"TestCity","latitude":1.0,"longitude":2.0,"country":"India","population":500000}]}`
		}
		return 404, `{}`
	})

	svc := NewService(
		&weather.Geocoder{BaseURL: "http://mock/search", Client: httpClient},
		&weather.ForecastClient{BaseURL: "http://mock/forecast", Client: httpClient},
		&weather.ArchiveClient{BaseURL: "http://mock/archive", Client: httpClient},
		&weather.FloodClient{BaseURL: "http://mock/flood", Client: httpClient},
		&weather.EnsembleClient{BaseURL: "http://mock/ensemble", Client: httpClient, Model: "icon_seamless"},
		&terrain.Fetcher{BaseURL: "http://mock/tiles", Client: httpClient},
		&jev.Client{APIKey: "k", URL: "http://mock/systemone", Client: httpClient},
		true,
	)

	res, err := svc.Analyze(context.Background(), LocationInfo{
		Name: "TestCity", Lat: 19.07, Lon: 72.87, Population: 500000,
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if res.Terrain.Grid.Size != 96 {
		t.Fatalf("expected 96x96 grid, got %d", res.Terrain.Grid.Size)
	}
	if len(res.Timeline) != 3 {
		t.Fatalf("expected 3 hourly timeline points, got %d", len(res.Timeline))
	}
	if !res.Ensemble.Available || res.Ensemble.Members != 4 {
		t.Fatalf("ensemble should be available with 4 members, got %+v", res.Ensemble)
	}
	if !res.River.Available {
		t.Fatalf("river should be available")
	}
	if res.River.Utilization <= 0 {
		t.Fatalf("river utilization should be positive")
	}
	if !res.Jev.Available {
		t.Fatalf("jev should be available: %s", res.Jev.Error)
	}
	if res.Jev.Answers["flood_likely"].Noul != 0.7 {
		t.Fatalf("missing jev answer")
	}
	if res.Confidence != "High" {
		t.Fatalf("expected High confidence from jev score 1.6, got %s", res.Confidence)
	}
	if res.Severity == "" || res.Mechanism == "" {
		t.Fatalf("severity/mechanism missing")
	}
	if len(res.DataQuality) < 3 {
		t.Fatalf("data quality incomplete")
	}

	// cached?
	if _, ok := svc.Get(res.ID); !ok {
		t.Fatalf("result should be cached")
	}
}

func TestPipelineJevFailureFallback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	httpClient := newMockClient(func(path string, r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(path, ".png"):
			return 200, string(tilePNG())
		case strings.Contains(path, "/forecast"):
			return 200, fmt.Sprintf(`{"latitude":1,"longitude":2,"timezone":"UTC","utc_offset_seconds":0,"hourly":{
				"time":["%s"],"precipitation":[0.5],"et0_fao_evapotranspiration":[0.1]}}`,
				now.Add(time.Hour).Format("2006-01-02T15:04"))
		case strings.Contains(path, "/archive"):
			return 200, `{"daily":{"time":[],"precipitation_sum":[]}}`
		case strings.Contains(path, "/flood"):
			return 500, `{"error":"upstream"}`
		case strings.Contains(path, "/ensemble"):
			return 500, `{"error":"upstream"}`
		case strings.Contains(path, "/systemone"):
			return 401, `{"error":{"message":"bad key"}}`
		}
		return 404, `{}`
	})

	svc := NewService(
		&weather.Geocoder{BaseURL: "http://mock/search", Client: httpClient},
		&weather.ForecastClient{BaseURL: "http://mock/forecast", Client: httpClient},
		&weather.ArchiveClient{BaseURL: "http://mock/archive", Client: httpClient},
		&weather.FloodClient{BaseURL: "http://mock/flood", Client: httpClient},
		&weather.EnsembleClient{BaseURL: "http://mock/ensemble", Client: httpClient, Model: "icon_seamless"},
		&terrain.Fetcher{BaseURL: "http://mock/tiles", Client: httpClient},
		&jev.Client{APIKey: "k", URL: "http://mock/systemone", Client: httpClient},
		true,
	)

	res, err := svc.Analyze(context.Background(), LocationInfo{Name: "X", Lat: 10, Lon: 10})
	if err != nil {
		t.Fatalf("Analyze should still succeed: %v", err)
	}
	if res.Jev.Available {
		t.Fatalf("jev should be unavailable on 401")
	}
	if res.Jev.Error == "" || !strings.Contains(res.Jev.Error, "401") {
		t.Fatalf("jev error not recorded: %s", res.Jev.Error)
	}
	if res.FinalProbability <= 0 {
		t.Fatalf("physical model probability should still exist: %f", res.FinalProbability)
	}
	if res.River.Available {
		t.Fatalf("river should be marked unavailable after 500")
	}
}

func TestSeverityMapping(t *testing.T) {
	cases := []struct {
		depth float64
		prob  float64
		want  string
	}{
		{0.0, 0.05, "none"},
		{0.0, 0.25, "low"},
		{0.2, 0.5, "moderate"},
		{0.4, 0.7, "high"},
		{0.7, 0.5, "critical"},
	}
	for _, c := range cases {
		if got := severityFor(c.depth, c.prob); got != c.want {
			t.Errorf("severityFor(%v,%v) = %s, want %s", c.depth, c.prob, got, c.want)
		}
	}
}
