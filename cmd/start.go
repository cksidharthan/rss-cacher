package cmd

import (
	"log/slog"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/api/auth"
	"github.com/cksidharthan/rss-cacher/pkg/api/healthz"
	"github.com/cksidharthan/rss-cacher/pkg/api/rss"
	"github.com/cksidharthan/rss-cacher/pkg/api/v1/feeds"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	rsscacherLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase"
	"github.com/cksidharthan/rss-cacher/pkg/router"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

func getApp() *fx.App {
	return fx.New(
		fx.Provide(
			config.New,
			rsscacherLogger.New,
			otel.New,
			pocketbase.New,
			scheduler.New,
			healthz.New,
			auth.New,
			feeds.New,
			rss.New,

			// prometheus registerer that will be used in the project to expose metrics
			func() prometheus.Registerer {
				return prometheus.DefaultRegisterer
			},
		),
		fx.Invoke(
			router.RunHTTPServer,
		),
		fx.RecoverFromPanics(),
		fx.WithLogger(func(logger *slog.Logger) fxevent.Logger {
			return &fxevent.SlogLogger{
				Logger: logger.With(slog.String(rsscacherLogger.ModuleKey, "uber-fx")),
			}
		}),
		fx.StartTimeout(time.Minute),
		fx.StopTimeout(time.Minute),
	)
}

func Start() {
	app := getApp()
	app.Run()
}
