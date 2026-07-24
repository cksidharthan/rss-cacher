// Package config has the logic to get the env vars from the system or .env file and load it in the application.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	env "github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	// HTTP Server configuration
	HTTPServerPort int64  `env:"HTTP_SERVER_PORT" envDefault:"8080"`
	LogLevel       string `env:"LOG_LEVEL" envDefault:"info"`
	Environment    string `env:"ENVIRONMENT" envDefault:"local"`

	// OTEL Config
	OTELEnabled     bool   `env:"OTEL_ENABLED" envDefault:"true"`
	OTELServiceName string `env:"OTEL_SERVICE_NAME" envDefault:"rss-cacher"`
	OTELHost        string `env:"OTEL_HOST" envDefault:"localhost"`
	OTELPort        int64  `env:"OTEL_PORT" envDefault:"4317"`

	// Pocketbase config
	PocketBaseDataDir       string `env:"POCKETBASE_DATA_DIR" envDefault:"./data/pb_data"`
	PocketBaseAdminDisabled bool   `env:"POCKETBASE_ADMIN_DISABLED" envDefault:"true"`
	PocketBaseAdminPort     int64  `env:"POCKETBASE_ADMIN_PORT" envDefault:"8090"`

	// Fetch configuration - controls how often each configured feed is
	// refreshed and how a single fetch attempt behaves.
	FetchInterval        time.Duration `env:"FETCH_INTERVAL" envDefault:"10m"`
	FetchJitter          time.Duration `env:"FETCH_JITTER" envDefault:"2m"`
	FetchTimeout         time.Duration `env:"FETCH_TIMEOUT" envDefault:"30s"`
	FetchMaxRetries      int           `env:"FETCH_MAX_RETRIES" envDefault:"3"`
	FetchRetryBaseDelay  time.Duration `env:"FETCH_RETRY_BASE_DELAY" envDefault:"5s"`
	FetchMaxContentBytes int64         `env:"FETCH_MAX_CONTENT_BYTES" envDefault:"5242880"`
	FetchUserAgent       string        `env:"FETCH_USER_AGENT" envDefault:"Mozilla/5.0 (Windows NT 6.1; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/45.0.2454.85 Safari/537.36"`

	// FetchAllowPrivateNetworks disables the SSRF guard that otherwise rejects
	// feed URLs resolving to loopback/private/link-local addresses. Leave this
	// off unless you deliberately want to cache a feed only reachable on your
	// internal network.
	FetchAllowPrivateNetworks bool `env:"FETCH_ALLOW_PRIVATE_NETWORKS" envDefault:"false"`

	// SchedulerReconcileInterval is how often the scheduler re-scans the
	// database for feeds that were added, removed, or deactivated.
	SchedulerReconcileInterval time.Duration `env:"SCHEDULER_RECONCILE_INTERVAL" envDefault:"30s"`
}

func New() (*Config, error) {
	err := godotenv.Load(".env")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("failed to load .env file: %w", err)
	}

	var config Config
	if err = env.Parse(&config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	return &config, nil
}
