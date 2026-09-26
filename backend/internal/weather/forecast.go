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
	Precipitation []float64 `json:"-"` // mm per hour
	Rain          []float64 `json:"-"`
	Showers       []float64 `json:"-"`
	SoilMoisture  []float64 `json:"-"` // 0-7 cm, m3/m3
	SoilMoisture28 []float64 `json:"-"` // 7-28 cm
	ET0           []float64 `json:"-"` // reference evapotranspiration mm/h
	WeatherCode   []int     `json:"-"`
	FetchedAt     time.Time `json:"-"`
}

type omResponse struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
	Hourly    struct {
		Time          []string   `json:"time"`
		Precipitation []float64  `json:"precipitation"`
		Rain          []float64  `json:"rain"`
		Showers       []float64  `json:"showers"`
		SoilMoisture  []float64  `json:"soil_moisture_0_to_7cm"`
		SoilMoisture28 []float64 `json:"soil_moisture_7_to_28cm"`
		ET0           []float64  `json:"et0_fao_evapotranspiration"`
		WeatherCode   []int      `json:"weather_code"`
	} `json:"hourly"`
}

// ForecastClient fetches hourly forecast data from Open-Meteo.
type ForecastClient struct {
	BaseURL string
	Client  *http.Client
}

func NewForecastClient() *ForecastClient {
	return &ForecastClient{BaseURL: "https://api.open-meteo.com/v1/forecast", Client: http.DefaultClient}
}

// GetForecast returns 3 forecast days (72h horizon window) of hourly data.
func (f *ForecastClient) GetForecast(ctx context.Context, lat, lon float64) (*Forecast, error) {
	u, _ := url.Parse(f.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("hourly", "precipitation,rain,showers,soil_moisture_0_to_7cm,soil_moisture_7_to_28cm,et0_fao_evapotranspiration,weather_code")
	q.Set("forecast_days", "4")
	q.Set("timezone", "auto")
	u.RawQuery = q.Encode()

	var raw omResponse
	if err := f.getJSON(ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("forecast: %w", err)
	}
	return &Forecast{
		Latitude: raw.Latitude, Longitude: raw.Longitude, Timezone: raw.Timezone,
		HourlyTime: raw.Hourly.Time, Precipitation: raw.Hourly.Precipitation,
		Rain: raw.Hourly.Rain, Showers: raw.Hourly.Showers,
		SoilMoisture: raw.Hourly.SoilMoisture, SoilMoisture28: raw.Hourly.SoilMoisture28,
		ET0: raw.Hourly.ET0, WeatherCode: raw.Hourly.WeatherCode,
		FetchedAt: time.Now().UTC(),
	}, nil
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
	return &ArchiveClient{BaseURL: "https://archive-api.open-meteo.com/v1/archive", Client: http.DefaultClient}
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
