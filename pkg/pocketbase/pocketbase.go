// Package pocketbase - has the necessary logic to bootstrap the pocketbase db, run migrations and also the other necessary logic required during application startup.
package pocketbase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	pb "github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/apis"
	"go.uber.org/fx"

	// Register app migrations via their init() functions.
	_ "github.com/cksidharthan/rss-cacher/db/migrations"
)

func New(lc fx.Lifecycle, appLogger *slog.Logger, cfg *config.Config) (*pb.PocketBase, error) {
	app := pb.NewWithConfig(pb.Config{
		DefaultDataDir:  cfg.PocketBaseDataDir,
		HideStartBanner: true,
	})

	if err := app.Bootstrap(); err != nil {
		return nil, fmt.Errorf("failed to bootstrap pocketbase: %w", err)
	}

	if err := app.RunAppMigrations(); err != nil {
		return nil, fmt.Errorf("error running pocketbase app migrations: %w", err)
	}

	if err := app.ReloadCachedCollections(); err != nil {
		return nil, fmt.Errorf("failed to reload pocketbase collections: %w", err)
	}

	appLogger.Info("pocketbase initialized", slog.String("data_dir", cfg.PocketBaseDataDir))

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if cfg.PocketBaseAdminDisabled {
				appLogger.InfoContext(ctx, "pocketbase admin UI disabled, skipping")
				return nil
			}

			addr := fmt.Sprintf("127.0.0.1:%d", cfg.PocketBaseAdminPort)
			appLogger.InfoContext(ctx, "starting pocketbase admin UI", slog.String("address", addr))

			go func() {
				if err := apis.Serve(app, apis.ServeConfig{
					HttpAddr:        addr,
					ShowStartBanner: false,
				}); err != nil && !errors.Is(err, http.ErrServerClosed) {
					appLogger.Error("pocketbase admin UI error", slog.String("error", err.Error()))
				}
			}()

			return nil
		},

		OnStop: func(ctx context.Context) error {
			return app.ResetBootstrapState()
		},
	})

	return app, nil
}
