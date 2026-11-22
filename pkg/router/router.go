package router

import (
	"context"
	"fmt"
	"log/slog"
	"os/signal"
	"sync/atomic"
	"syscall"

	feedController "github.com/cksidharthan/rss-cacher/pkg/api/feed"
	healthzController "github.com/cksidharthan/rss-cacher/pkg/api/v1/health/controller"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/fetcher"
	"github.com/cksidharthan/rss-cacher/pkg/middlewares"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	rssPocketbase "github.com/cksidharthan/rss-cacher/pkg/pocketbase"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/cksidharthan/rss-cacher/pkg/secrets"
	"github.com/cksidharthan/rss-cacher/pkg/settings"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	uiHandlers "github.com/cksidharthan/rss-cacher/pkg/ui/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	pb "github.com/pocketbase/pocketbase"
)

func RunHTTPServer(logger *slog.Logger, appConfig *config.Config, appOTEL *otel.AppOTEL, pbApp *pb.PocketBase) error {
	var isShuttingDown atomic.Bool

	mainAppServerContext, mainAppServerStop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer mainAppServerStop()

	mainChiRouter := chi.NewRouter()
	// tracing goes first, so the request logs sent through the otel log handler are correlated to the trace. The health checks are not traced.
	mainChiRouter.Use(middlewares.Tracing(appOTEL.TraceProvider, "/api/v1/healthz"))
	// the metrics of the requests, the health checks are not recorded as they would drown the real requests.
	mainChiRouter.Use(middlewares.Metrics("/api/v1/healthz"))
	// the request logger is outermost after that, so it also logs the 500s written by the recoverer.
	mainChiRouter.Use(middlewares.RequestLogger(logger))
	mainChiRouter.Use(middlewares.Recoverer(logger))
	mainChiRouter.Use(cors.Handler(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{"GET", "HEAD"},
		AllowedHeaders: []string{"Accept", "Authorization", "If-None-Match"},
		MaxAge:         300, // Maximum value not ignored by any of major browsers
	}))

	apiRouterGroup := chi.NewRouter()
	v1RouterGroup := chi.NewRouter()

	// the pocketbase OnServe hook always has to run, as it starts the pocketbase cron jobs
	// (log cleanup, auto backups), even when the admin ui is disabled.
	pbHandler, err := rssPocketbase.NewHandler(pbApp)
	if err != nil {
		return fmt.Errorf("error initializing pocketbase handler: %w", err)
	}

	// pocketbase (REST API, realtime, admin dashboard) is only exposed when the admin ui is enabled,
	// as the fallback for every path the application routes do not handle. This has to be set before
	// any Mount call so that the sub routers inherit it.
	if !appConfig.PocketBaseAdminDisabled {
		mainChiRouter.NotFound(pbHandler.ServeHTTP)
	}

	appStore := store.New(pbApp)

	secretKey, err := secrets.LoadKey(appConfig.SecretKey, appConfig.PocketBaseDataDir)
	if err != nil {
		return fmt.Errorf("error loading the secret key: %w", err)
	}

	appSettings := settings.New(appStore, secretKey, appConfig)
	fetchers := fetcher.NewSet(appConfig, appSettings.Creds)

	// the scheduler polls the sources, it stops with the server.
	pollScheduler := scheduler.New(appStore, fetchers, appConfig, logger)
	workersContext, stopWorkers := context.WithCancel(mainAppServerContext)
	pollScheduler.Start(workersContext)

	defer func() {
		stopWorkers()
		pollScheduler.Wait()
	}()

	otel.InitCounters(mainAppServerContext)
	registerGauges(logger, appStore)

	// healthz Controller
	healthzCtrl, err := healthzController.New(v1RouterGroup, logger, &isShuttingDown, appOTEL.MetricsProvider.Meter("rsscacher_healthz_metrics"))
	if err != nil {
		return fmt.Errorf("error initializing healthz controller: %w", err)
	}
	healthzCtrl.RegisterRoutes()

	// the feeds that are read by the rss readers
	feedController.New(mainChiRouter, logger, appStore, appConfig, pollScheduler.Interval).RegisterRoutes()

	// ui (templ + htmx) pages
	uiHandlers.New(mainChiRouter, logger, pbApp, appConfig, fetchers, pollScheduler, appSettings).RegisterRoutes()

	// mounts all v1 router groups onto /api routergroup
	apiRouterGroup.Mount("/v1", v1RouterGroup)
	// mount all the subRoutes to the main chi router.
	mainChiRouter.Mount("/api", apiRouterGroup)

	appServer := NewServer(appConfig, mainChiRouter, logger, &isShuttingDown, appOTEL, pbApp)

	err = appServer.Run(mainAppServerContext)
	if err != nil {
		return fmt.Errorf("error running server :%v", err)
	}

	err = appServer.shutdown()
	if err != nil {
		return fmt.Errorf("error shutting down http server :%v", err)
	}

	return nil
}
