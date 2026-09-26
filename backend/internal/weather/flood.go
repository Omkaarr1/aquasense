package weather

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

// FloodData holds GloFAS river discharge forecast + recent historical reanalysis.
type FloodData struct {
	// Forecast
	ForecastTime        []string  `json:"forecast_time,omitempty"`
	RiverDischarge      []float64 `json:"river_discharge,omitempty"`       // m3/s forecast (mean over ensemble)
	RiverDischargeMax   []float64 `json:"river_discharge_max,omitempty"`   // ensemble max
	// Historical reanalysis (last ~90 days)
	HistTime       []string  `json:"hist_time,omitempty"`
	HistDischarge  []float64 `json:"hist_discharge,omitempty"` // m3/s
	RiverID        int       `json:"river_id,omitempty"`
	FetchedAt      time.Time `json:"fetched_at"`
}

type floodDaily struct {
	Time             []string  `json:"time"`
	RiverDischarge   []float64 `json:"river_discharge_mean"`
	RiverDischargeMax []float64 `json:"river_discharge_max"`
}

type floodResponse struct {
	Hourly floodDaily `json:"hourly"`
	Daily  floodDaily `json:"daily"`
}

type floodHistResponse struct {
	Daily struct {
		Time           []string  `json:"time"`
		RiverDischarge []float64 `json:"river_discharge_mean"`
	} `json:"daily"`
}

type FloodClient struct {
	BaseURL string
	Client  *http.Client
}

func NewFloodClient() *FloodClient {
	return &FloodClient{BaseURL: "https://flood-api.open-meteo.com/v1/flood", Client: http.DefaultClient}
}

// GetFlood fetches GloFAS river discharge for the most hydrologically
// significant river pixel near (lat, lon). GloFAS grid pixels can fall on
// tiny local drainage even in major basins, so we sample the center plus 4
// nearby pixels and pick the one with the highest median historical
// discharge — that finds the major river a fraction of a degree away.
func (f *FloodClient) GetFlood(ctx context.Context, lat, lon float64, histDays int) (*FloodData, error) {
	if histDays <= 0 || histDays > 365 {
		histDays = 90
	}
	offsets := [][2]float64{
		{0, 0},
		{0.15, 0}, {-0.15, 0},
		{0, 0.15}, {0, -0.15},
	}
	type candidate struct {
		fd     *FloodData
		median float64
	}
	results := make([]candidate, len(offsets))
	var wg sync.WaitGroup
	for i, off := range offsets {
		wg.Add(1)
		go func(i int, off [2]float64) {
			defer wg.Done()
			fd, err := f.getSinglePixel(ctx, lat+off[0], lon+off[1], histDays)
			if err != nil {
				return
			}
			results[i] = candidate{fd: fd, median: median(fd.HistDischarge)}
		}(i, off)
	}
	wg.Wait()

	best := candidate{}
	for _, r := range results {
		if r.fd != nil && r.median > best.median {
			best = r
		}
	}
	if best.fd == nil {
		return nil, fmt.Errorf("flood: no usable river pixel near %.3f,%.3f", lat, lon)
	}
	return best.fd, nil
}

// median of non-zero values.
func median(v []float64) float64 {
	vals := make([]float64, 0, len(v))
	for _, x := range v {
		if x > 0 {
			vals = append(vals, x)
		}
	}
	if len(vals) == 0 {
		return 0
	}
	sort.Float64s(vals)
	return vals[len(vals)/2]
}

func (f *FloodClient) getSinglePixel(ctx context.Context, lat, lon float64, histDays int) (*FloodData, error) {
	end := time.Now().UTC().AddDate(0, 0, -1)

	// The flood API ignores start_historical/end_historical date params;
	// past_days is the supported way to get the historical reanalysis.
	// Max past_days is 92 for the GloFAS dataset.
	past := histDays
	if past > 92 {
		past = 92
	}

	// One response returns historical reanalysis followed by the forecast in
	// daily.time; we split on the historical end date.
	u, _ := url.Parse(f.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("daily", "river_discharge_mean,river_discharge_max")
	q.Set("forecast_days", "30")
	q.Set("past_days", fmtFloat(float64(past)))
	u.RawQuery = q.Encode()

	var raw floodResponse
	if err := f.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("flood forecast: %w", err)
	}

	fd := &FloodData{FetchedAt: time.Now().UTC()}
	for i, t := range raw.Daily.Time {
		if i >= len(raw.Daily.RiverDischarge) {
			break
		}
		if t <= end.Format("2006-01-02") {
			fd.HistTime = append(fd.HistTime, t)
			fd.HistDischarge = append(fd.HistDischarge, raw.Daily.RiverDischarge[i])
		} else {
			fd.ForecastTime = append(fd.ForecastTime, t)
			fd.RiverDischarge = append(fd.RiverDischarge, raw.Daily.RiverDischarge[i])
			if i < len(raw.Daily.RiverDischargeMax) {
				fd.RiverDischargeMax = append(fd.RiverDischargeMax, raw.Daily.RiverDischargeMax[i])
			}
		}
	}
	return fd, nil
}

func (f *FloodClient) getJSON(ctx context.Context, u string, v any) error { return getJSON(f.Client, ctx, u, v) }
