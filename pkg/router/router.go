// Package router has the necessary logic on the http router and other stuff that come under it.
package router

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/cksidharthan/rss-cacher/frontend"
	"github.com/cksidharthan/rss-cacher/pkg/api/auth"
	"github.com/cksidharthan/rss-cacher/pkg/api/healthz"
	"github.com/cksidharthan/rss-cacher/pkg/api/rss"
	"github.com/cksidharthan/rss-cacher/pkg/api/v1/feeds"
	"github.com/cksidharthan/rss-cacher/pkg/authctx"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/cksidharthan/rss-cacher/pkg/ui"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	pb "github.com/pocketbase/pocketbase"
	"github.com/riandyrn/otelchi"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.uber.org/fx"
)

// RunHTTPServer wires up and starts the HTTP server. The scheduler parameter
// is otherwise unused here, but pulling it into the dependency graph is what
// makes fx construct it (and therefore register its background-fetch
// lifecycle hooks) - fx only builds providers that something resolves.
func RunHTTPServer(lc fx.Lifecycle, envCfg *config.Config, logger *slog.Logger, healthzHandler *healthz.Controller, authHandler *auth.Controller, feedsHandler *feeds.Controller, rssHandler *rss.Controller, _ *scheduler.Scheduler, app *pb.PocketBase, traceProvider *sdktrace.TracerProvider) {
	humaConfig := huma.DefaultConfig("RSS Cacher API", "v0.0.1")
	humaConfig.DocsRenderer = huma.DocsRendererScalar

	// Advertise the bearer security scheme so protected operations render an
	// "Authorize" affordance in the docs and a 401 when the token is missing.
	humaConfig.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		authctx.BearerAuthScheme: {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
		},
	}

	chiRouter := chi.NewRouter()
	chiRouter.Use(otelchi.Middleware(
		"rss-cacher-api",
		otelchi.WithTracerProvider(traceProvider),
		otelchi.WithChiRoutes(chiRouter), // Capture route patterns in span names
		otelchi.WithFilter(func(r *http.Request) bool {
			// Skip health check endpoints from tracing
			return r.URL.Path != "/healthz" && r.URL.Path != "/metrics"
		}),
	))

	api := humachi.New(chiRouter, humaConfig)
	api.UseMiddleware(newAuthMiddleware(api, app, logger))

	healthzHandler.Register(api)
	authHandler.Register(api)
	feedsHandler.Register(api)
	rssHandler.Register(api)

	uiHandler, err := ui.NewHandler(frontend.FS)
	if err != nil {
		logger.Error("failed to create ui handler", "error", err)
	} else {
		chiRouter.NotFound(uiHandler.ServeHTTP)
	}

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", envCfg.HTTPServerPort),
		Handler: chiRouter,
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			go func() {
				logger.Info("Starting HTTP server", "port", envCfg.HTTPServerPort)
				if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
					logger.Error("HTTP server error", "error", err)
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			logger.Info("Shutting down HTTP server")
			if err := httpServer.Shutdown(ctx); err != nil {
				logger.Error("HTTP server shutdown error", "error", err)
			}

			return nil
		},
	})
}
