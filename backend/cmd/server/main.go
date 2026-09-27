package main

import (
	"log"
	"net/http"

	"flood-predictor/internal/analysis"
	"flood-predictor/internal/api"
	"flood-predictor/internal/config"
	"flood-predictor/internal/jev"
	"flood-predictor/internal/landcover"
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
		weather.NewEnsembleClient(),
		terrain.NewFetcher(),
		jev.New(cfg.CmdAPIKey),
		cfg.CmdAPIKey != "",
	)
	svc.JevMode = cfg.JevMode
	svc.Land = landcover.New()
	svc.Calib = analysis.LoadCalibration(cfg.CalibrationPath)

	srv := api.New(svc, weather.NewGeocoder())
	addr := ":" + cfg.Port
	log.Printf("flood predictor serving on %s (jev: %v, mode: %s, landcover: yes, calibrated: %v, embedded frontend: yes)",
		addr, cfg.CmdAPIKey != "", cfg.JevMode, svc.Calib != nil)
	if err := http.ListenAndServe(addr, srv.Router(cfg.FrontendURL, web.Dist())); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
