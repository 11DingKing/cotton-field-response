package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr             string
	DatabasePath         string
	SessionTTL           time.Duration
	WorkerInterval       time.Duration
	ExpertSlotLimit      int
	ConsultationCapacity int
	ShutdownTimeout      time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:             value("HTTP_ADDR", ":8080"),
		DatabasePath:         value("DATABASE_PATH", "./data/cotton.db"),
		SessionTTL:           12 * time.Hour,
		WorkerInterval:       5 * time.Second,
		ExpertSlotLimit:      1,
		ConsultationCapacity: 3,
		ShutdownTimeout:      15 * time.Second,
	}
	var err error
	if cfg.SessionTTL, err = duration("SESSION_TTL", cfg.SessionTTL); err != nil {
		return Config{}, err
	}
	if cfg.WorkerInterval, err = duration("WORKER_INTERVAL", cfg.WorkerInterval); err != nil {
		return Config{}, err
	}
	if cfg.ExpertSlotLimit, err = integer("EXPERT_SLOT_LIMIT", cfg.ExpertSlotLimit, 1, 20); err != nil {
		return Config{}, err
	}
	if cfg.ConsultationCapacity, err = integer("CONSULTATION_CAPACITY", cfg.ConsultationCapacity, 1, 20); err != nil {
		return Config{}, err
	}
	if cfg.HTTPAddr == "" {
		return Config{}, fmt.Errorf("HTTP_ADDR is empty")
	}
	if cfg.DatabasePath == "" {
		return Config{}, fmt.Errorf("DATABASE_PATH is empty")
	}
	return cfg, nil
}

func value(name, fallback string) string {
	if current, ok := os.LookupEnv(name); ok {
		return current
	}
	return fallback
}

func duration(name string, fallback time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return parsed, nil
}

func integer(name string, fallback, minValue, maxValue int) (int, error) {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < minValue || parsed > maxValue {
		return 0, fmt.Errorf("%s must be between %d and %d", name, minValue, maxValue)
	}
	return parsed, nil
}
