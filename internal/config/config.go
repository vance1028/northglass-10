package config

import (
	"os"
	"time"
)

// Config holds all runtime configuration for the patrol station service.
type Config struct {
	Port               string
	DataFile           string
	EscalationInterval time.Duration
	SyncInterval       time.Duration
	FirePoachingSLA    time.Duration
	NormalReviewSLA    time.Duration
	SMSAlertEnabled    bool
}

// Default returns a Config populated from environment variables with sensible defaults.
func Default() Config {
	return Config{
		Port:               getenv("PORT", "58986"),
		DataFile:           getenv("DATA_FILE", ""),
		EscalationInterval: duration("ESCALATION_INTERVAL", 30*time.Second),
		SyncInterval:       duration("SYNC_INTERVAL", 10*time.Second),
		FirePoachingSLA:    duration("FIRE_POACHING_SLA", 5*time.Minute),
		NormalReviewSLA:    duration("NORMAL_REVIEW_SLA", 4*time.Hour),
		SMSAlertEnabled:    getenv("SMS_ALERT_ENABLED", "true") == "true",
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func duration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}
