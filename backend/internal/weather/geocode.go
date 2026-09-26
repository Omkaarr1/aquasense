package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// GeocodeResult is a place returned by the geocoding search.
type GeocodeResult struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Latitude    float64  `json:"latitude"`
	Longitude   float64  `json:"longitude"`
	Country     string   `json:"country,omitempty"`
	CountryCode string   `json:"country_code,omitempty"`
	Admin1      string   `json:"admin1,omitempty"`
	Admin2      string   `json:"admin2,omitempty"`
	Timezone    string   `json:"timezone,omitempty"`
	Population  int      `json:"population,omitempty"`
	Elevation   float64  `json:"elevation,omitempty"`
	FeatureCode string   `json:"feature_code,omitempty"`
}

type geocodeResponse struct {
	Results []GeocodeResult `json:"results"`
}

// Geocoder searches places via Open-Meteo geocoding.
type Geocoder struct {
	BaseURL string
	Client  *http.Client
}

func NewGeocoder() *Geocoder {
	return &Geocoder{BaseURL: "https://geocoding-api.open-meteo.com/v1/search", Client: http.DefaultClient}
}

func (g *Geocoder) Search(ctx context.Context, query string, count int) ([]GeocodeResult, error) {
	if count <= 0 || count > 10 {
		count = 6
	}
	u, _ := url.Parse(g.BaseURL)
	q := u.Query()
	q.Set("name", query)
	q.Set("count", strconv.Itoa(count))
	q.Set("language", "en")
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("geocode: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocode: status %d: %s", resp.StatusCode, truncate(body, 200))
	}
	var gr geocodeResponse
	if err := json.Unmarshal(body, &gr); err != nil {
		return nil, fmt.Errorf("geocode: %w", err)
	}
	return gr.Results, nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}
