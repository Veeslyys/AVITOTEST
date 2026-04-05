package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port              string
	DatabaseURL       string
	JWTSecret         string
	JWTTTL            time.Duration
	ConferenceBaseURL string
}

func Load() Config {
	return Config{
		Port:              getEnv("APP_PORT", "8080"),
		DatabaseURL:       getEnv("DATABASE_URL", "postgres://postgres:postgres@db:5432/meeting_booking?sslmode=disable"),
		JWTSecret:         getEnv("JWT_SECRET", "dev-secret"),
		JWTTTL:            getEnvDuration("JWT_TTL", 24*time.Hour),
		ConferenceBaseURL: getEnv("CONFERENCE_BASE_URL", "https://conference.local/rooms"),
	}
}

func getEnv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	parsed, err := time.ParseDuration(value)
	if err == nil {
		return parsed
	}

	if hours, err := strconv.Atoi(value); err == nil {
		return time.Duration(hours) * time.Hour
	}

	return fallback
}
