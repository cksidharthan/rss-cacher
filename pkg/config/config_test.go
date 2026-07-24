package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
)

func TestConfig(t *testing.T) {
	t.Run("Config New - Happy Path", func(t *testing.T) {
		cfg, err := config.New()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}

		if cfg == nil {
			t.Fatal("Expected config to be initialized, got nil")
		}

		if cfg.FetchInterval != 10*time.Minute {
			t.Fatalf("Expected default FetchInterval to be 10m, got %v", cfg.FetchInterval)
		}
	})

	t.Run("Config New - Get from Real Env", func(t *testing.T) {
		err := os.Setenv("OTEL_PORT", "1234")
		if err != nil {
			t.Fatalf("Expected no error setting environment variable, got %v", err)
		}

		cfg, err := config.New()
		if err != nil {
			t.Fatalf("Expected no error, got %v", err)
		}

		if cfg.OTELPort != 1234 {
			t.Fatalf("Expected OTELPort to be '1234', got %v", cfg.OTELPort)
		}
	})

	t.Run("Config New - Invalid OTEL_PORT", func(t *testing.T) {
		err := os.Setenv("OTEL_PORT", "invalid_port")
		if err != nil {
			t.Fatalf("Expected no error setting environment variable, got %v", err)
		}

		_, err = config.New()
		if err == nil {
			t.Fatal("Expected error due to invalid OTEL_PORT, got nil")
		}
	})
}
