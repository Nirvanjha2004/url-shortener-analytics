package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration for the redirect-api service.
type Config struct {
	Port        string
	BaseURL     string
	NodeID      int64
	DatabaseURL string
}

// Load reads configuration from environment variables with sensible local defaults.
func Load() (Config, error) {
	nodeID, err := getEnvInt64("NODE_ID", 1)
	if err != nil {
		return Config{}, fmt.Errorf("invalid NODE_ID: %w", err)
	}

	cfg := Config{
		Port:        getEnv("PORT", "8080"),
		BaseURL:     strings.TrimRight(getEnv("BASE_URL", "http://localhost:8080"), "/"),
		NodeID:      nodeID,
		DatabaseURL: getEnv("DATABASE_URL", "postgres://urlshortener:urlshortener_secret@localhost:5433/urlshortener?sslmode=disable"),
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	return strconv.ParseInt(v, 10, 64)
}
