package pocketbase

import (
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/pocketbase/dbx"
	pb "github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
)

func InitializePocketbase(appConfig *config.Config, logger *slog.Logger) (*pb.PocketBase, error) {
	app := pb.NewWithConfig(pb.Config{
		DefaultDataDir:  appConfig.PocketBaseDataDir,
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

	if err := EnsureAdmin(app, logger); err != nil {
		return nil, fmt.Errorf("error making sure there is an admin: %w", err)
	}

	logger.Info("pocketbase initialized", slog.String("data_dir", appConfig.PocketBaseDataDir))

	return app, nil
}

// EnsureAdmin makes sure an installation with accounts has an admin: when none of the accounts is one, the earliest
// account becomes it. The settings are only for the admin, so without one nobody could reach them. With no accounts
// the first one to register becomes the admin, see the registration.
func EnsureAdmin(app core.App, logger *slog.Logger) error {
	admins, err := app.CountRecords(db.UsersCollection, dbx.HashExp{"is_admin": true})
	if err != nil {
		return err
	}

	if admins > 0 {
		return nil
	}

	first, err := app.FindRecordsByFilter(db.UsersCollection, "id != ''", "+created", 1, 0)
	if err != nil {
		return err
	}

	if len(first) == 0 {
		return nil
	}

	first[0].Set("is_admin", true)

	if err := app.Save(first[0]); err != nil {
		return err
	}

	logger.Warn("there was no admin, the earliest account was made the admin", slog.String("user_id", first[0].Id))

	return nil
}
