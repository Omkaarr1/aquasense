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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("hourly") == "" || !strings.Contains(q.Get("hourly"), "precipitation") {
			t.Errorf("missing hourly params: %v", q)
		}
		w.Write([]byte(`{
			"latitude": 19.07, "longitude": 72.87, "timezone": "Asia/Kolkata",
			"hourly": {
				"time": ["2026-09-26T00:00","2026-09-26T01:00","2026-09-26T02:00"],
				"precipitation": [0, 4.5, 12.0],
				"rain": [0, 4.5, 12.0],
				"showers": [0, 0.2, 0.5],
				"soil_moisture_0_to_7cm": [0.25, 0.26, 0.31],
				"soil_moisture_7_to_28cm": [0.28, 0.28, 0.29],
				"et0_fao_evapotranspiration": [0.1, 0.1, 0.05],
				"weather_code": [0, 61, 65]
			}
		}`))
	}))
	defer srv.Close()

	fc := NewForecastClient()
	fc.BaseURL = srv.URL
	fc2, err := fc.GetForecast(context.Background(), 19.07, 72.87)
	if err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	if len(fc2.Precipitation) != 3 || fc2.Precipitation[2] != 12.0 {
		t.Fatalf("unexpected precipitation: %+v", fc2.Precipitation)
	}
	if fc2.SoilMoisture[2] != 0.31 {
		t.Fatalf("unexpected soil moisture: %+v", fc2.SoilMoisture)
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
