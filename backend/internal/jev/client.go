// Package jev integrates the typesafe/jev decision model via the Command
// Code Provider API System One endpoint. Jev receives a compact derived
// state (never raw data) and answers typed questions with probabilities.
package jev

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	Endpoint = "https://api.commandcode.ai/provider/v1/systemone"
	Model    = "typesafe/jev"
)

// Question definitions (System One shape).
type Question struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     any               `json:"criteria,omitempty"`
}

// Request is a System One decision request.
type Request struct {
	Model     string              `json:"model"`
	State     string              `json:"state"`
	Questions map[string]Question `json:"questions"`
}

// Answer is one typed answer. The concrete payload depends on the type.
type Answer struct {
	Type          string             `json:"type"`
	Noul          float64            `json:"noul,omitempty"`      // noul
	Choice        string             `json:"choice,omitempty"`    // choice
	Score         float64            `json:"score,omitempty"`     // score
	Confidence    float64            `json:"confidence,omitempty"`
	Legend        map[string]string  `json:"legend,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}

type Response struct {
	Model   string            `json:"model"`
	Answers map[string]Answer `json:"answers"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// Client calls the System One endpoint.
type Client struct {
	APIKey  string
	URL     string
	Client  *http.Client
}

func New(apiKey string) *Client {
	return &Client{
		APIKey: apiKey,
		URL:    Endpoint,
		Client: &http.Client{Timeout: 60 * time.Second},
	}
}

// Decide sends the request and returns the full response.
func (c *Client) Decide(ctx context.Context, req Request) (*Response, error) {
	req.Model = Model
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("jev encode: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.Client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("jev call: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jev: status %d: %s", resp.StatusCode, truncate(respBody, 300))
	}
	var out Response
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("jev decode: %w", err)
	}
	return &out, nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}
