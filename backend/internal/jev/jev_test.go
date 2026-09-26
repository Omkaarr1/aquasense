package jev

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientDecide(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing auth header")
		}
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("bad request body: %v", err)
		}
		if req.Model != Model {
			t.Errorf("expected model %s, got %s", Model, req.Model)
		}
		if _, ok := req.Questions["flood_likely"]; !ok {
			t.Errorf("missing flood_likely question")
		}
		w.Write([]byte(`{
			"model": "typesafe/jev",
			"answers": {
				"flood_likely": {"type": "noul", "noul": 0.78},
				"severity": {"type": "choice", "choice": "high", "confidence": 0.8, "probabilities": {"none": 0.02, "low": 0.08, "moderate": 0.2, "high": 0.6, "critical": 0.1}},
				"alert_urgency": {"type": "score", "score": 3.1, "confidence": 0.7, "legend": {"0": "Normal", "1": "Watch", "2": "Elevated", "3": "High", "4": "Critical"}}
			},
			"usage": {"input_tokens": 500, "output_tokens": 30}
		}`))
	}))
	defer srv.Close()

	c := New("test-key")
	c.URL = srv.URL
	resp, err := c.Decide(context.Background(), BuildRequest(FloodState{Location: "Test"}))
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if resp.Answers["flood_likely"].Noul != 0.78 {
		t.Fatalf("unexpected noul: %+v", resp.Answers["flood_likely"])
	}
	if resp.Answers["severity"].Choice != "high" {
		t.Fatalf("unexpected choice: %+v", resp.Answers["severity"])
	}
	if resp.Usage.InputTokens != 500 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestClientError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"message":"bad key","type":"authentication_error"}}`))
	}))
	defer srv.Close()

	c := New("bad")
	c.URL = srv.URL
	_, err := c.Decide(context.Background(), Request{Model: Model, State: "{}"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
}

func TestFloodQuestionsShape(t *testing.T) {
	qs := FloodQuestions()
	for name, q := range qs {
		if q.Instructions == "" {
			t.Fatalf("question %s has no instructions", name)
		}
		switch q.Type {
		case "noul":
		case "choice":
			if q.Criteria == nil {
				t.Fatalf("choice %s has no criteria", name)
			}
		case "score":
			if q.Criteria == nil {
				t.Fatalf("score %s has no criteria", name)
			}
		default:
			t.Fatalf("unknown type %s", q.Type)
		}
	}
	req := BuildRequest(FloodState{Location: "X", Rain24hMM: 42})
	if req.State == "" || !strings.Contains(req.State, "42") {
		t.Fatalf("state not serialized: %s", req.State)
	}
}
