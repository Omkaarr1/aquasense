package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Forecast holds hourly rainfall forecast plus derived accumulation windows.
type Forecast struct {
	Latitude      float64   `json:"latitude"`
	Longitude     float64   `json:"longitude"`
	Timezone      string    `json:"timezone"`
	HourlyTime    []string  `json:"-"`
	Precipitation []float64 `json:"-"` // mm per hour, FUTURE hours only (starts at current hour)
	Rain          []float64 `json:"-"`
	Showers       []float64 `json:"-"`
	SoilMoisture  []float64 `json:"-"` // 0-7 cm, m3/m3
	SoilMoisture28 []float64 `json:"-"` // 7-28 cm
	ET0           []float64 `json:"-"` // reference evapotranspiration mm/h
	WeatherCode   []int     `json:"-"`
	// Observed (past) rainfall, oldest→newest, ending at the current hour.
	ObservedPrecipitation []float64 `json:"-"`
	ObservedRain24h       float64   `json:"-"` // sum of last 24 observed hours
	ObservedRain1h        float64   `json:"-"` // last completed hour (15-min data preferred)
	FetchedAt             time.Time `json:"-"`
}

type omResponse struct {
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	Timezone         string  `json:"timezone"`
	UtcOffsetSeconds int     `json:"utc_offset_seconds"`
	Hourly           struct {
		Time          []string   `json:"time"`
		Precipitation []float64  `json:"precipitation"`
		Rain          []float64  `json:"rain"`
		Showers       []float64  `json:"showers"`
		SoilMoisture  []float64  `json:"soil_moisture_0_to_7cm"`
		SoilMoisture28 []float64 `json:"soil_moisture_7_to_28cm"`
		ET0           []float64  `json:"et0_fao_evapotranspiration"`
		WeatherCode   []int      `json:"weather_code"`
	} `json:"hourly"`
	Minutely15 struct {
		Time          []string  `json:"time"`
		Precipitation []float64 `json:"precipitation"`
	} `json:"minutely_15"`
}

// sharedHTTPClient bounds every Open-Meteo request so a stalled upstream
// cannot hang the analyze pipeline indefinitely.
var sharedHTTPClient = &http.Client{Timeout: 30 * time.Second}

// ForecastClient fetches hourly forecast data from Open-Meteo.
type ForecastClient struct {
	BaseURL string
	Client  *http.Client
}

func NewForecastClient() *ForecastClient {
	return &ForecastClient{BaseURL: "https://api.open-meteo.com/v1/forecast", Client: sharedHTTPClient}
}

// GetForecast returns the last 24h of observed rainfall plus 4 forecast days
// of hourly data, split into observed (past) and future series.
func (f *ForecastClient) GetForecast(ctx context.Context, lat, lon float64) (*Forecast, error) {
	u, _ := url.Parse(f.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("hourly", "precipitation,rain,showers,soil_moisture_0_to_7cm,soil_moisture_7_to_28cm,et0_fao_evapotranspiration,weather_code")
	q.Set("minutely_15", "precipitation")
	q.Set("past_days", "1")
	q.Set("forecast_days", "4")
	q.Set("timezone", "auto")
	u.RawQuery = q.Encode()

	var raw omResponse
	if err := f.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("forecast: %w", err)
	}

	// Split the hourly series at the current local hour: entries at or before
	// now are observed, later ones are forecast. Times are local wall clock;
	// offset them to UTC internally for comparison.
	off := time.Duration(raw.UtcOffsetSeconds) * time.Second
	nowLocal := time.Now().UTC().Add(off).Truncate(time.Hour)

	obs := []float64{}
	splitIdx := len(raw.Hourly.Time) // default: everything is future
	for i, ts := range raw.Hourly.Time {
		t, err := time.ParseInLocation("2006-01-02T15:04", ts, time.UTC)
		if err != nil {
			continue
		}
		if t.After(nowLocal) {
			splitIdx = i
			break
		}
	}
	if splitIdx > 0 {
		start := 0
		if splitIdx > 24 {
			start = splitIdx - 24
		}
		obs = append(obs, raw.Hourly.Precipitation[start:splitIdx]...)
	}
	rain1h := 0.0
	if len(obs) > 0 {
		rain1h = obs[len(obs)-1]
	}
	if len(raw.Minutely15.Precipitation) >= 4 {
		// Prefer the freshest completed 15-min block: sum the last full hour.
		m := raw.Minutely15.Precipitation
		rain1h = m[len(m)-4] + m[len(m)-3] + m[len(m)-2] + m[len(m)-1]
	}
	obs24 := 0.0
	for _, v := range obs {
		obs24 += v
	}
	// splitIdx is derived from the time array; value arrays can be shorter
	// (API quirks / test stubs), so clamp every slice independently.
	tail := func(v []float64) []float64 {
		if splitIdx >= len(v) {
			return nil
		}
		return v[splitIdx:]
	}

	return &Forecast{
		Latitude: raw.Latitude, Longitude: raw.Longitude, Timezone: raw.Timezone,
		HourlyTime: raw.Hourly.Time, Precipitation: tail(raw.Hourly.Precipitation),
		Rain: tail(raw.Hourly.Rain), Showers: tail(raw.Hourly.Showers),
		SoilMoisture: tail(raw.Hourly.SoilMoisture), SoilMoisture28: tail(raw.Hourly.SoilMoisture28),
		ET0: tail(raw.Hourly.ET0), WeatherCode: tailInt(raw.Hourly.WeatherCode, splitIdx),
		ObservedPrecipitation: obs, ObservedRain24h: obs24, ObservedRain1h: rain1h,
		FetchedAt: time.Now().UTC(),
	}, nil
}

func tailInt(v []int, splitIdx int) []int {
	if splitIdx >= len(v) {
		return nil
	}
	return v[splitIdx:]
}

// Historical holds 90-day historical daily precipitation and soil moisture.
type Historical struct {
	Time              []string  `json:"-"`
	PrecipitationSum  []float64 `json:"-"` // mm/day
	SoilMoisture      []float64 `json:"-"` // 0-7cm daily mean
	SoilMoisture28    []float64 `json:"-"`
	FetchedAt         time.Time `json:"-"`
}

type archiveResponse struct {
	Daily struct {
		Time         []string  `json:"time"`
		Precipitation []float64 `json:"precipitation_sum"`
		SoilMoisture  []float64 `json:"soil_moisture_0_to_7cm_mean"`
		SoilMoisture28 []float64 `json:"soil_moisture_7_to_28cm_mean"`
	} `json:"daily"`
}

type ArchiveClient struct {
	BaseURL string
	Client  *http.Client
}

func NewArchiveClient() *ArchiveClient {
	return &ArchiveClient{BaseURL: "https://archive-api.open-meteo.com/v1/archive", Client: sharedHTTPClient}
}

// GetHistorical fetches the last `days` days of daily data ending yesterday.
func (a *ArchiveClient) GetHistorical(ctx context.Context, lat, lon float64, days int) (*Historical, error) {
	if days <= 0 || days > 365 {
		days = 90
	}
	end := time.Now().UTC().AddDate(0, 0, -1)
	start := end.AddDate(0, 0, -(days - 1))

	u, _ := url.Parse(a.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("start_date", start.Format("2006-01-02"))
	q.Set("end_date", end.Format("2006-01-02"))
	q.Set("daily", "precipitation_sum,soil_moisture_0_to_7cm_mean,soil_moisture_7_to_28cm_mean")
	q.Set("timezone", "UTC")
	u.RawQuery = q.Encode()

	var raw archiveResponse
	if err := a.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("archive: %w", err)
	}
	return &Historical{
		Time: raw.Daily.Time, PrecipitationSum: raw.Daily.Precipitation,
		SoilMoisture: raw.Daily.SoilMoisture, SoilMoisture28: raw.Daily.SoilMoisture28,
		FetchedAt: time.Now().UTC(),
	}, nil
}

// GetHistoricalRange fetches daily data for an explicit date range
// (inclusive), used by the historical evaluation replay.
func (a *ArchiveClient) GetHistoricalRange(ctx context.Context, lat, lon float64, start, end time.Time) (*Historical, error) {
	u, _ := url.Parse(a.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("start_date", start.Format("2006-01-02"))
	q.Set("end_date", end.Format("2006-01-02"))
	q.Set("daily", "precipitation_sum,soil_moisture_0_to_7cm_mean,soil_moisture_7_to_28cm_mean")
	q.Set("timezone", "UTC")
	u.RawQuery = q.Encode()

	var raw archiveResponse
	if err := a.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("archive: %w", err)
	}
	return &Historical{
		Time: raw.Daily.Time, PrecipitationSum: raw.Daily.Precipitation,
		SoilMoisture: raw.Daily.SoilMoisture, SoilMoisture28: raw.Daily.SoilMoisture28,
		FetchedAt: time.Now().UTC(),
	}, nil
}

// GetHourlyRange fetches hourly reanalysis precipitation for an explicit
// date range (inclusive), used to reconstruct event-day rainfall.
func (a *ArchiveClient) GetHourlyRange(ctx context.Context, lat, lon float64, start, end time.Time) ([]float64, error) {
	u, _ := url.Parse(a.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("start_date", start.Format("2006-01-02"))
	q.Set("end_date", end.Format("2006-01-02"))
	q.Set("hourly", "precipitation")
	q.Set("timezone", "UTC")
	u.RawQuery = q.Encode()

	var raw struct {
		Hourly struct {
			Precipitation []float64 `json:"precipitation"`
		} `json:"hourly"`
	}
	if err := a.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("archive hourly: %w", err)
	}
	return raw.Hourly.Precipitation, nil
}

func (c *ForecastClient) getJSON(ctx context.Context, u string, v any) error { return getJSON(c.Client, ctx, u, v) }
func (a *ArchiveClient) getJSON(ctx context.Context, u string, v any) error { return getJSON(a.Client, ctx, u, v) }

func getJSON(client *http.Client, ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d: %s", resp.StatusCode, truncate(body, 200))
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

func fmtFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
