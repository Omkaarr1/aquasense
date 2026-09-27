package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"time"
)

// Ensemble holds hourly precipitation from the Open-Meteo ensemble API:
// one precipitation series per forecast member. The spread across members
// is what turns the deterministic single-run model into a real probability
// (fraction of members that produce flooding).
type Ensemble struct {
	Time      []string    `json:"-"`
	Members   [][]float64 `json:"-"` // hourly precipitation (mm/h) per member
	FetchedAt time.Time   `json:"-"`
}

type ensembleResponse struct {
	Hourly map[string]json.RawMessage `json:"hourly"`
}

var ensembleMemberRe = regexp.MustCompile(`^precipitation_member\d+$`)

// EnsembleClient fetches multi-member ensemble precipitation forecasts.
type EnsembleClient struct {
	BaseURL string
	Client  *http.Client
	// Model selects the ensemble model (default icon_seamless, 40 members).
	Model string
}

func NewEnsembleClient() *EnsembleClient {
	return &EnsembleClient{
		BaseURL: "https://ensemble-api.open-meteo.com/v1/ensemble",
		Client:  http.DefaultClient,
		Model:   "icon_seamless",
	}
}

// GetEnsemble fetches 3 forecast days of hourly ensemble precipitation.
// The control run ("precipitation") is member 0; the rest are the
// perturbed members in name order. At least 2 usable members are required.
func (e *EnsembleClient) GetEnsemble(ctx context.Context, lat, lon float64) (*Ensemble, error) {
	u, _ := url.Parse(e.BaseURL)
	q := u.Query()
	q.Set("latitude", fmtFloat(lat))
	q.Set("longitude", fmtFloat(lon))
	q.Set("hourly", "precipitation")
	q.Set("forecast_days", "3")
	q.Set("models", e.Model)
	q.Set("timezone", "UTC")
	u.RawQuery = q.Encode()

	var raw ensembleResponse
	if err := getJSON(e.Client, ctx, u.String(), &raw); err != nil {
		return nil, fmt.Errorf("ensemble: %w", err)
	}

	var times []string
	if v, ok := raw.Hourly["time"]; ok {
		if err := json.Unmarshal(v, &times); err != nil {
			return nil, fmt.Errorf("ensemble: decode time: %w", err)
		}
	}

	type member struct {
		name string
		vals []float64
	}
	var members []member
	for k, v := range raw.Hourly {
		if k != "precipitation" && !ensembleMemberRe.MatchString(k) {
			continue
		}
		var vals []float64
		if err := json.Unmarshal(v, &vals); err != nil {
			continue
		}
		members = append(members, member{k, vals})
	}
	sort.Slice(members, func(i, j int) bool {
		a, b := members[i].name, members[j].name
		if a == "precipitation" {
			return true
		}
		if b == "precipitation" {
			return false
		}
		return a < b
	})

	out := &Ensemble{Time: times, FetchedAt: time.Now().UTC()}
	for _, m := range members {
		if len(times) > 0 && len(m.vals) < len(times) {
			continue // truncated series: unusable
		}
		out.Members = append(out.Members, m.vals)
	}
	if len(out.Members) < 2 {
		return nil, fmt.Errorf("ensemble: only %d usable members", len(out.Members))
	}
	return out, nil
}
