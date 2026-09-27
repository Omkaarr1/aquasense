package config

import (
	"bufio"
	"os"
	"strings"
)

type Config struct {
	CmdAPIKey   string
	Port        string
	FrontendURL string
	JevMode     string // loop | chain
	// CalibrationPath points to a calibration.json produced by cmd/eval.
	// Empty/absent file = uncalibrated (raw model probabilities).
	CalibrationPath string
}

func Load() Config {
	loadDotEnv(".env")
	cfg := Config{
		CmdAPIKey:   os.Getenv("CMD_API_KEY"),
		Port:        envOr("PORT", "8080"),
		FrontendURL: envOr("FRONTEND_URL", "http://localhost:5173"),
		JevMode:     envOr("JEV_MODE", "loop"),
		CalibrationPath: os.Getenv("CALIBRATION_PATH"),
	}
	if cfg.JevMode != "chain" {
		cfg.JevMode = "loop"
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}
