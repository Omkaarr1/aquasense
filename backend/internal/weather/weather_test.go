package weather

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGeocoderSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "mumbai" {
			t.Errorf("unexpected query name: %s", r.URL.Query().Get("name"))
		}
		w.Write([]byte(`{"results":[{"id":1,"name":"Mumbai","latitude":19.07,"longitude":72.87,"country":"India","admin1":"Maharashtra"}]}`))
	}))
	defer srv.Close()

	g := NewGeocoder()
	g.BaseURL = srv.URL
	res, err := g.Search(context.Background(), "mumbai", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 1 || res[0].Name != "Mumbai" || res[0].Latitude != 19.07 {
		t.Fatalf("unexpected results: %+v", res)
	}
}

func TestGeocoderEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	g := NewGeocoder()
	g.BaseURL = srv.URL
	res, err := g.Search(context.Background(), "nowhere-xyz", 5)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res != nil && len(res) != 0 {
		t.Fatalf("expected no results, got %+v", res)
	}
}

func TestForecastClient(t *testing.T) {
	// Build a deterministic hourly series: 24 past hours + 4 future hours,
	// with the split at the current hour. Offsets are 0 so wall clock == UTC.
	now := time.Now().UTC().Truncate(time.Hour)
	var times []string
	var precip []float64
	for i := -25; i < 5; i++ {
		times = append(times, now.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
		if i <= 0 {
			precip = append(precip, 1.0) // observed: last 24h sum = 24 mm
		} else {
			precip = append(precip, 0.5) // future
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("hourly") == "" || !strings.Contains(q.Get("hourly"), "precipitation") {
			t.Errorf("missing hourly params: %v", q)
		}
		if q.Get("past_days") != "1" {
			t.Errorf("missing past_days param: %v", q)
		}
		if q.Get("minutely_15") == "" {
			t.Errorf("missing minutely_15 param: %v", q)
		}
		var codes []int
		for i := -24; i < 4; i++ {
			codes = append(codes, 61)
		}
		b, _ := json.Marshal(map[string]any{
			"latitude": 19.07, "longitude": 72.87, "timezone": "UTC", "utc_offset_seconds": 0,
			"hourly": map[string]any{
				"time": times, "precipitation": precip, "rain": precip, "showers": precip,
				"soil_moisture_0_to_7cm": precip, "soil_moisture_7_to_28cm": precip,
				"et0_fao_evapotranspiration": precip, "weather_code": codes,
			},
			"minutely_15": map[string]any{
				"time":          []string{"2026-09-27T10:00", "2026-09-27T10:15", "2026-09-27T10:30", "2026-09-27T10:45"},
				"precipitation": []float64{0.2, 0.3, 0.4, 0.5},
			},
		})
		w.Write(b)
	}))
	defer srv.Close()

	fc := NewForecastClient()
	fc.BaseURL = srv.URL
	fc2, err := fc.GetForecast(context.Background(), 19.07, 72.87)
	if err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	if len(fc2.Precipitation) != 4 || fc2.Precipitation[0] != 0.5 {
		t.Fatalf("unexpected future precipitation: %+v", fc2.Precipitation)
	}
	if len(fc2.ObservedPrecipitation) != 24 || fc2.ObservedRain24h != 24.0 {
		t.Fatalf("unexpected observed: %+v (24h=%f)", fc2.ObservedPrecipitation, fc2.ObservedRain24h)
	}
	// minutely_15 preferred over the hourly value for the last-hour intensity.
	if fc2.ObservedRain1h != 1.4 {
		t.Fatalf("expected observed rain 1h 1.4 from minutely_15, got %f", fc2.ObservedRain1h)
	}
}

func TestForecastClientError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":true,"reason":"invalid"}`))
	}))
	defer srv.Close()

	fc := NewForecastClient()
	fc.BaseURL = srv.URL
	_, err := fc.GetForecast(context.Background(), 0, 0)
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected status error, got %v", err)
	}
}

func TestArchiveClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("start_date") == "" || q.Get("end_date") == "" {
			t.Errorf("missing date range: %v", q)
		}
		w.Write([]byte(`{
			"daily": {
				"time": ["2026-09-24","2026-09-25"],
				"precipitation_sum": [10.2, 0.0],
				"soil_moisture_0_to_7cm_mean": [0.4, 0.38],
				"soil_moisture_7_to_28cm_mean": [0.35, 0.35]
			}
		}`))
	}))
	defer srv.Close()

	ac := NewArchiveClient()
	ac.BaseURL = srv.URL
	h, err := ac.GetHistorical(context.Background(), 19.07, 72.87, 2)
	if err != nil {
		t.Fatalf("GetHistorical: %v", err)
	}
	if len(h.PrecipitationSum) != 2 || h.PrecipitationSum[0] != 10.2 {
		t.Fatalf("unexpected history: %+v", h)
	}
}

func TestEnsembleClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("models") == "" {
			t.Errorf("missing ensemble model param: %v", q)
		}
		w.Write([]byte(`{
			"latitude": 19.07, "longitude": 72.87,
			"hourly": {
				"time": ["2026-09-26T00:00","2026-09-26T01:00","2026-09-26T02:00"],
				"precipitation": [0, 2.0, 8.0],
				"precipitation_member01": [0, 1.0, 3.0],
				"precipitation_member02": [0, 0.5, 12.0],
				"precipitation_member03": [0, 0.0, 1.0]
			}
		}`))
	}))
	defer srv.Close()

	ec := NewEnsembleClient()
	ec.BaseURL = srv.URL
	ens, err := ec.GetEnsemble(context.Background(), 19.07, 72.87)
	if err != nil {
		t.Fatalf("GetEnsemble: %v", err)
	}
	if len(ens.Members) != 4 {
		t.Fatalf("expected 4 members (control + 3), got %d", len(ens.Members))
	}
	if ens.Members[0][2] != 8.0 || ens.Members[2][2] != 12.0 {
		t.Fatalf("unexpected member series: %+v", ens.Members)
	}
	if ens.Members[0][0] != 0 {
		t.Fatalf("expected control run as member 0, got %+v", ens.Members[0])
	}
}

func TestEnsembleClientTooFewMembers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"hourly": {"time": ["2026-09-26T00:00"], "precipitation": [0.0]}}`))
	}))
	defer srv.Close()

	ec := NewEnsembleClient()
	ec.BaseURL = srv.URL
	if _, err := ec.GetEnsemble(context.Background(), 0, 0); err == nil {
		t.Fatalf("expected error when fewer than 2 members are usable")
	}
}

func TestFloodClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 60 historical days ending yesterday + 2 forecast days
		end := time.Now().UTC().AddDate(0, 0, -1)
		start := end.AddDate(0, 0, -59)
		var times []string
		var discharge []float64
		for d := 0; d < 62; d++ {
			times = append(times, start.AddDate(0, 0, d).Format("2006-01-02"))
			if d < 60 {
				discharge = append(discharge, 100+10*math.Sin(float64(d)))
			} else {
				discharge = append(discharge, 240.0)
			}
		}
		b, _ := json.Marshal(map[string]any{
			"daily": map[string]any{"time": times, "river_discharge_mean": discharge, "river_discharge_max": discharge},
		})
		w.Write(b)
	}))
	defer srv.Close()

	fc := NewFloodClient()
	fc.BaseURL = srv.URL
	fd, err := fc.GetFlood(context.Background(), 19.07, 72.87, 60)
	if err != nil {
		t.Fatalf("GetFlood: %v", err)
	}
	if len(fd.HistDischarge) != 60 {
		t.Fatalf("expected 60 hist days, got %d", len(fd.HistDischarge))
	}
	if len(fd.RiverDischarge) != 2 || fd.RiverDischarge[0] != 240.0 {
		t.Fatalf("unexpected forecast: %+v", fd.RiverDischarge)
	}
}
