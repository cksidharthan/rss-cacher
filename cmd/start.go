package cmd

import (
	"fmt"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/logger"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase"
	"github.com/cksidharthan/rss-cacher/pkg/router"
)

func Start() error {
	appConfig, err := config.New()
	if err != nil {
		return fmt.Errorf("error loading application config :%v", err)
	}

	appLogger := logger.New(appConfig)

	appOTEL, err := otel.New(appLogger, appConfig)
	if err != nil {
		return fmt.Errorf("error configuring otel :%v", err)
	}

	pocketbaseApp, err := pocketbase.InitializePocketbase(appConfig, appLogger)
	if err != nil {
		return fmt.Errorf("error initializing pocketbase: %w", err)
	}

	err = router.RunHTTPServer(appLogger, appConfig, appOTEL, pocketbaseApp)
	if err != nil {
		return fmt.Errorf("error running app server :%v", err)
	}

	return nil
}
