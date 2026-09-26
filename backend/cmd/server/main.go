package main

import (
	"log"
	"net/http"

	"flood-predictor/internal/analysis"
	"flood-predictor/internal/api"
	"flood-predictor/internal/config"
	"flood-predictor/internal/jev"
	"flood-predictor/internal/terrain"
	"flood-predictor/internal/weather"
	"flood-predictor/web"
)

func main() {
	cfg := config.Load()

	svc := analysis.NewService(
		weather.NewGeocoder(),
		weather.NewForecastClient(),
		weather.NewArchiveClient(),
		weather.NewFloodClient(),
		terrain.NewFetcher(),
		jev.New(cfg.CmdAPIKey),
		cfg.CmdAPIKey != "",
	)
	svc.JevMode = cfg.JevMode

	srv := api.New(svc, weather.NewGeocoder())
	addr := ":" + cfg.Port
	log.Printf("flood predictor serving on %s (jev: %v, mode: %s, embedded frontend: yes)", addr, cfg.CmdAPIKey != "", cfg.JevMode)
	if err := http.ListenAndServe(addr, srv.Router(cfg.FrontendURL, web.Dist())); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
