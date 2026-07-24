// Package scheduler runs the background jobs that keep every configured
// feed's cached content fresh.
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/cksidharthan/rss-cacher/db"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/feedfetch"
	"github.com/cksidharthan/rss-cacher/pkg/otel"
	pb "github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/tools/types"
	"go.uber.org/fx"
)

// Scheduler keeps one goroutine running per active feed, each refetching its
// feed on its own jittered ~FetchInterval cadence so that feeds don't all
// hit their upstream servers at the same moment and risk rate limiting.
type Scheduler struct {
	logger *slog.Logger
	cfg    *config.Config
	pb     *pb.PocketBase

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func New(lc fx.Lifecycle, logger *slog.Logger, cfg *config.Config, pbApp *pb.PocketBase) *Scheduler {
	s := &Scheduler{
		logger:  logger,
		cfg:     cfg,
		pb:      pbApp,
		cancels: make(map[string]context.CancelFunc),
	}

	ctx, cancel := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go s.run(ctx)
			return nil
		},
		OnStop: func(context.Context) error {
			cancel()
			return nil
		},
	})

	return s
}

// run reconciles the set of running per-feed goroutines against the feeds
// collection immediately, then on every SchedulerReconcileInterval tick -
// picking up feeds added, removed, or (de)activated since the last pass.
func (s *Scheduler) run(ctx context.Context) {
	s.reconcile(ctx)

	ticker := time.NewTicker(s.cfg.SchedulerReconcileInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reconcile(ctx)
		}
	}
}

func (s *Scheduler) reconcile(ctx context.Context) {
	records, err := s.pb.FindRecordsByFilter(db.FeedsCollection, "is_active = true", "", 0, 0)
	if err != nil {
		s.logger.ErrorContext(ctx, "scheduler: failed to list active feeds", slog.Any("error", err))
		return
	}

	active := make(map[string]struct{}, len(records))

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, record := range records {
		active[record.Id] = struct{}{}

		if _, tracked := s.cancels[record.Id]; tracked {
			continue
		}

		feedCtx, feedCancel := context.WithCancel(ctx)
		s.cancels[record.Id] = feedCancel

		go s.runFeed(feedCtx, record.Id)

		s.logger.InfoContext(ctx, "scheduler: started tracking feed", slog.String("feed", record.Id), slog.String("name", record.GetString("name")))
	}

	for feedID, feedCancel := range s.cancels {
		if _, ok := active[feedID]; ok {
			continue
		}

		feedCancel()
		delete(s.cancels, feedID)

		s.logger.InfoContext(ctx, "scheduler: stopped tracking feed", slog.String("feed", feedID))
	}
}

// runFeed refetches feedID on a loop, roughly every FetchInterval but
// randomized by up to +/-FetchJitter each cycle so that many feeds fetching
// on the same nominal interval don't converge on the same wall-clock moment.
//
// The very first fetch only waits out a short jittered delay (bounded by
// FetchJitter, not the full interval) rather than a whole FetchInterval -
// otherwise a feed added with validate=false would sit unvalidated for up to
// ~FetchInterval before the scheduler ever looked at it. Bulk-adding many
// such feeds (e.g. an OPML import) still avoids a thundering herd, since
// that initial delay is randomized across the jitter window per feed.
func (s *Scheduler) runFeed(ctx context.Context, feedID string) {
	if !s.sleep(ctx, randomJitter(min(s.cfg.FetchJitter, s.cfg.FetchInterval))) {
		return
	}

	for {
		s.fetchOnce(ctx, feedID)

		if !s.sleep(ctx, jitteredInterval(s.cfg.FetchInterval, s.cfg.FetchJitter)) {
			return
		}
	}
}

// fetchOnce fetches feedID with retries and persists the outcome. On
// success, the cached content, content type, and success timestamp are
// updated. On exhausting every retry, the previously cached content is left
// untouched - callers of GET /rss/{name} keep getting the last good copy -
// and only the failure bookkeeping (status, error, failure count, and,
// if the failure was a validation error, is_valid) advances.
func (s *Scheduler) fetchOnce(ctx context.Context, feedID string) {
	otelCtx, span := otel.StartNewSpan(ctx)
	defer span.End()

	record, err := s.pb.FindRecordById(db.FeedsCollection, feedID)
	if err != nil {
		s.logger.WarnContext(otelCtx, "scheduler: feed record no longer exists, skipping", slog.String("feed", feedID), slog.Any("error", err))
		return
	}

	name := record.GetString("name")
	feedURL := record.GetString("feed_url")

	otel.SetTag(otelCtx, "feed.id", feedID)
	otel.SetTag(otelCtx, "feed.name", name)
	otel.SetTag(otelCtx, "feed.url", feedURL)

	var (
		result  *feedfetch.Result
		lastErr error
	)

	for attempt := 0; attempt <= s.cfg.FetchMaxRetries; attempt++ {
		if attempt > 0 {
			backoff := s.cfg.FetchRetryBaseDelay * time.Duration(int64(1)<<uint(attempt-1))
			backoff += randomJitter(backoff / 2)

			if !s.sleep(ctx, backoff) {
				return
			}
		}

		attemptCtx, attemptCancel := context.WithTimeout(otelCtx, s.cfg.FetchTimeout)
		result, lastErr = feedfetch.Fetch(attemptCtx, s.cfg, feedURL)
		attemptCancel()

		if lastErr == nil {
			break
		}

		s.logger.WarnContext(otelCtx, "scheduler: feed fetch attempt failed",
			slog.String("feed", feedID),
			slog.String("name", name),
			slog.Int("attempt", attempt+1),
			slog.Int("max_attempts", s.cfg.FetchMaxRetries+1),
			slog.Any("error", lastErr),
		)
	}

	record.Set("last_fetched_at", types.NowDateTime())

	if lastErr != nil {
		otel.RecordError(otelCtx, lastErr)

		record.Set("last_status", db.FetchStatusError)
		record.Set("last_error", lastErr.Error())
		record.Set("consecutive_failures", record.GetInt("consecutive_failures")+1)

		// A validation failure is a definitive statement about the feed's
		// format - update is_valid. A network-level failure (timeout, DNS,
		// non-2xx, SSRF guard) says nothing about the format, so is_valid is
		// left at whatever it was last confirmed to be.
		if _, ok := errors.AsType[*feedfetch.ValidationError](lastErr); ok {
			record.Set("is_valid", false)
			record.Set("validated_at", types.NowDateTime())
		}

		if err := s.pb.Save(record); err != nil {
			s.logger.ErrorContext(otelCtx, "scheduler: failed to persist fetch failure", slog.String("feed", feedID), slog.String("name", name), slog.Any("error", err))
		}

		s.logger.ErrorContext(otelCtx, "scheduler: feed fetch failed after retries", slog.String("feed", feedID), slog.String("name", name), slog.Any("error", lastErr))
		return
	}

	record.Set("last_status", db.FetchStatusSuccess)
	record.Set("last_error", "")
	record.Set("consecutive_failures", 0)
	record.Set("last_success_at", types.NowDateTime())
	record.Set("is_valid", true)
	record.Set("validated_at", types.NowDateTime())
	record.Set("content", string(result.Content))
	record.Set("content_type", result.ContentType)

	if err := s.pb.Save(record); err != nil {
		s.logger.ErrorContext(otelCtx, "scheduler: failed to persist fetch success", slog.String("feed", feedID), slog.String("name", name), slog.Any("error", err))
		return
	}

	s.logger.InfoContext(otelCtx, "scheduler: feed fetched successfully", slog.String("feed", feedID), slog.String("name", name), slog.Int("bytes", len(result.Content)))
}

// sleep waits for d, returning false early (without waiting) if ctx is
// cancelled first.
func (s *Scheduler) sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// jitteredInterval returns a duration uniformly distributed in
// [base-jitter, base+jitter], floored at one second.
func jitteredInterval(base, jitter time.Duration) time.Duration {
	if jitter <= 0 {
		return base
	}

	offset := time.Duration(rand.Int64N(int64(2*jitter)+1)) - jitter

	return max(base+offset, time.Second)
}

// randomJitter returns a duration uniformly distributed in [0, max).
func randomJitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}

	return time.Duration(rand.Int64N(int64(max)))
}
