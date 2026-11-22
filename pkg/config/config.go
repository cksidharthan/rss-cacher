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
	HTTPServerPort      int64  `env:"HTTP_SERVER_PORT" envDefault:"8080"`
	ShutdownWaitSeconds int    `env:"SHUTDOWN_WAIT_SECONDS" envDefault:"30"`
	LogLevel            string `env:"LOG_LEVEL" envDefault:"info"`
	Environment         string `env:"ENVIRONMENT" envDefault:"local"`
	// PublicURL is the address the feeds are reachable on, like https://rss.example.com. It is shown in the ui as
	// the address to put in the rss reader. When empty it is taken from the request.
	PublicURL string `env:"PUBLIC_URL"`

	// OTEL Config
	OTELEnabled               bool   `env:"OTEL_ENABLED" envDefault:"false" json:"otel_enabled"`
	OTELServiceName           string `env:"OTEL_SERVICE_NAME" envDefault:"rss-cacher" json:"otel_service_name"`
	OTELHost                  string `env:"OTEL_HOST" envDefault:"localhost" json:"otel_host"`
	OTELPort                  int64  `env:"OTEL_PORT" envDefault:"4317" json:"otel_port"`
	MetricsUploadIntervalSecs int    `env:"METRICS_UPLOAD_INTERVAL_SECS" envDefault:"10" json:"metrics_upload_interval_secs"`

	// SecretKey seals the secrets that are saved in the settings, like the reddit client secret. It is 32 bytes in
	// base64 (`openssl rand -base64 32`). Without it a key is made, and kept in the data directory.
	SecretKey string `env:"SECRET_KEY"`

	// Pocketbase config
	PocketBaseDataDir       string `env:"POCKETBASE_DATA_DIR" envDefault:"./data/pb_data"`
	PocketBaseAdminDisabled bool   `env:"POCKETBASE_ADMIN_DISABLED" envDefault:"true"`

	// Polling. Every source is polled on the interval of its category, the workers poll that many sources at once.
	PollWorkers        int           `env:"POLL_WORKERS" envDefault:"4"`
	PollIntervalFeeds  time.Duration `env:"POLL_INTERVAL_FEEDS" envDefault:"30m"`
	PollIntervalReddit time.Duration `env:"POLL_INTERVAL_REDDIT" envDefault:"30s"`
	PollTimeout        time.Duration `env:"POLL_TIMEOUT" envDefault:"20s"`
	FetchUserAgent     string        `env:"FETCH_USER_AGENT" envDefault:"rss-cacher/1.0 (+https://github.com/cksidharthan/rss-cacher)"`
	FetchMaxBodyBytes  int64         `env:"FETCH_MAX_BODY_BYTES" envDefault:"8388608"`

	// Reddit API (an OAuth app of type "script" or "web app" from https://www.reddit.com/prefs/apps). These are the
	// defaults, an admin can save credentials in the settings of the ui, which are used instead.
	RedditClientID     string `env:"REDDIT_CLIENT_ID"`
	RedditClientSecret string `env:"REDDIT_CLIENT_SECRET"`
	// RedditUserAgent has to be unique and descriptive, reddit throttles generic ones.
	RedditUserAgent string `env:"REDDIT_USER_AGENT" envDefault:"rss-cacher/1.0 (by /u/rss-cacher)"`

	// Items. MaxItemsPerSource is how many of the newest items are kept per source, FeedItemLimit how many of those
	// are served in a feed.
	MaxItemsPerSource int `env:"MAX_ITEMS_PER_SOURCE" envDefault:"500"`
	FeedItemLimit     int `env:"FEED_ITEM_LIMIT" envDefault:"100"`

	// FeedAuthDefault is whether a new source needs the secret token on its feed address. It can be changed per
	// source in the ui at any time.
	FeedAuthDefault bool `env:"FEED_AUTH_DEFAULT" envDefault:"true"`
	// RegistrationOpen is the default of whether accounts besides the first can be made. The admin can change it in
	// the settings of the ui.
	RegistrationOpen bool `env:"REGISTRATION_OPEN" envDefault:"false"`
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
