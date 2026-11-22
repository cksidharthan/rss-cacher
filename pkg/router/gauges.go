package router

import (
	"log/slog"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/buildinfo"
	appLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	appOTEL "github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/store"
)

// registerGauges registers the gauges that are read when the metrics are exported. A failure is logged, the application
// runs without them.
func registerGauges(logger *slog.Logger, st *store.Store) {
	log := logger.With(slog.String(appLogger.ModuleKey, "metrics"))

	if err := appOTEL.RegisterRuntimeGauges(time.Now()); err != nil {
		log.Error("error registering the runtime gauges", slog.Any(appLogger.ErrorKey, err))
	}

	if err := appOTEL.RegisterBuildInfo(buildinfo.Version, buildinfo.Revision(), buildinfo.GoVersion()); err != nil {
		log.Error("error registering the build info gauge", slog.Any(appLogger.ErrorKey, err))
	}

	err := appOTEL.RegisterSourceGauges(func() (appOTEL.SourceStates, error) {
		sources, err := st.Sources()
		if err != nil {
			return appOTEL.SourceStates{}, err
		}

		states := appOTEL.SourceStates{Total: int64(len(sources))}

		for _, s := range sources {
			if !s.Active {
				states.Paused++
			}

			if s.LastError != "" {
				states.Failing++
			}

			if !s.AuthRequired {
				states.Public++
			}
		}

		return states, nil
	})
	if err != nil {
		log.Error("error registering the source gauges", slog.Any(appLogger.ErrorKey, err))
	}
}
