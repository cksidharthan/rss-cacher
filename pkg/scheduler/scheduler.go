// Package scheduler polls the sources on the interval of their category.
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/fetcher"
	appLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	appOTEL "github.com/cksidharthan/rss-cacher/pkg/otel"
	"github.com/cksidharthan/rss-cacher/pkg/pocketbase/db"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"go.opentelemetry.io/otel/attribute"
)

const (
	// tick is how often the scheduler looks for sources that are due. It bounds how late the 30 second reddit poll can be.
	tick = 5 * time.Second
	// maxBackoffFactor caps how many intervals a failing source is left alone for.
	maxBackoffFactor = 16
	maxBackoff       = time.Hour
)

type Scheduler struct {
	store    *store.Store
	fetchers fetcher.Set
	cfg      *config.Config
	logger   *slog.Logger

	slots chan struct{}
	wg    sync.WaitGroup
	// baseCtx is the context of Start, the polls that are asked for outlive the request that asked for them
	baseCtx context.Context

	mu       sync.Mutex
	nextPoll map[string]time.Time // by source id, when the source is polled again
	running  map[string]bool      // sources with a poll under way
}

func New(st *store.Store, fetchers fetcher.Set, cfg *config.Config, logger *slog.Logger) *Scheduler {
	return &Scheduler{
		store:    st,
		fetchers: fetchers,
		cfg:      cfg,
		logger:   logger.With(slog.String(appLogger.ModuleKey, "scheduler")),
		slots:    make(chan struct{}, max(cfg.PollWorkers, 1)),
		nextPoll: map[string]time.Time{},
		running:  map[string]bool{},
	}
}

// Interval is how often the sources of a category are polled.
func (s *Scheduler) Interval(category string) time.Duration {
	if category == db.CategoryReddit {
		return s.cfg.PollIntervalReddit
	}

	return s.cfg.PollIntervalFeeds
}

// Start polls the sources until the context is done. Wait waits for the polls under way.
func (s *Scheduler) Start(ctx context.Context) {
	s.baseCtx = ctx

	s.wg.Go(func() {
		s.runDue(ctx)

		ticker := time.NewTicker(tick)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runDue(ctx)
			}
		}
	})
}

// Wait blocks until the polls under way are done.
func (s *Scheduler) Wait() {
	s.wg.Wait()
}

func (s *Scheduler) runDue(ctx context.Context) {
	sources, err := s.store.Sources()
	if err != nil {
		s.logger.ErrorContext(ctx, "error finding the sources to poll", slog.Any(appLogger.ErrorKey, err))

		return
	}

	now := time.Now()
	alive := make(map[string]bool, len(sources))

	for _, src := range sources {
		alive[src.ID] = true

		if !src.Active || !s.due(src.ID, now) {
			continue
		}

		if !s.claim(src.ID) {
			continue
		}

		// a poll waits for a free worker, so a slow source does not hold up the others of the tick
		select {
		case s.slots <- struct{}{}:
		case <-ctx.Done():
			s.release(src.ID)

			return
		}

		s.wg.Go(func() {
			defer func() { <-s.slots }()
			defer s.release(src.ID)

			s.poll(ctx, src)
		})
	}

	s.forget(alive)
}

func (s *Scheduler) due(id string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	next, ok := s.nextPoll[id]

	return !ok || !now.Before(next)
}

// claim marks a source as being polled, false when it already is.
func (s *Scheduler) claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running[id] {
		return false
	}

	s.running[id] = true

	return true
}

func (s *Scheduler) release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.running, id)
}

// forget drops the schedule of the sources that were deleted.
func (s *Scheduler) forget(alive map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id := range s.nextPoll {
		if !alive[id] {
			delete(s.nextPoll, id)
		}
	}
}

func (s *Scheduler) schedule(id string, after time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.nextPoll[id] = time.Now().Add(after)
}

// RefreshNow polls a source right away, in the background, when it is not being polled already.
func (s *Scheduler) RefreshNow(src store.Source) bool {
	if s.baseCtx == nil || !s.claim(src.ID) {
		return false
	}

	ctx := s.baseCtx

	s.wg.Go(func() {
		defer s.release(src.ID)

		s.slots <- struct{}{}
		defer func() { <-s.slots }()

		s.poll(ctx, src)
	})

	return true
}

// backoff is how long a source that failed is left alone: the interval doubled for every failure in a row, or
// what the source asked for when that is longer.
func (s *Scheduler) backoff(category string, failures int, err error) time.Duration {
	interval := s.Interval(category)
	wait := interval << min(failures, 4)
	wait = min(wait, interval*maxBackoffFactor, maxBackoff)

	var limited *fetcher.RateLimitedError
	if errors.As(err, &limited) {
		wait = max(wait, limited.RetryAfter)
	}

	return max(wait, interval)
}

func (s *Scheduler) poll(ctx context.Context, src store.Source) {
	ctx, span := appOTEL.StartNewSpanWithName(ctx, "scheduler.poll")
	defer span.End()

	span.SetAttributes(attribute.String("source.category", src.Category), attribute.String("source.slug", src.Slug))

	done := appOTEL.PollStarted(ctx)
	defer done()

	started := time.Now()
	record := appOTEL.Poll{Category: src.Category, Host: hostOf(src)}
	log := s.logger.With(slog.String("source", src.Slug), slog.String("category", src.Category))

	f, ok := s.fetchers[src.Category]
	if !ok {
		s.fail(ctx, log, src, record, started, errors.New("unknown category "+src.Category), "fetch_error")

		return
	}

	pollCtx, cancel := context.WithTimeout(ctx, s.cfg.PollTimeout*2)
	defer cancel()

	res, err := f.Fetch(pollCtx, src)
	if err != nil {
		if ctx.Err() != nil {
			record.Result, record.Duration = "cancelled", time.Since(started)
			appOTEL.RecordPoll(context.WithoutCancel(ctx), record)

			return
		}

		s.fail(ctx, log, src, record, started, err, "fetch_error")

		return
	}

	if res.NotModified {
		record.Result = "not_modified"
	} else {
		record.Result = appOTEL.ResultSuccess
		record.Fetched = len(res.Items)
		record.BytesRead = res.Bytes
	}

	added := 0

	if !res.NotModified {
		added, err = s.store.SaveItems(src.ID, res.Items, s.cfg.MaxItemsPerSource)
		if err != nil {
			s.fail(ctx, log, src, record, started, err, "store_error")

			return
		}
	}

	if err := s.store.RecordSuccess(src.ID, res.Meta, time.Now()); err != nil {
		log.ErrorContext(ctx, "error saving the state of the source", slog.Any(appLogger.ErrorKey, err))
	}

	s.schedule(src.ID, s.Interval(src.Category))

	record.NewItems = added
	record.Duration = time.Since(started)
	appOTEL.RecordPoll(ctx, record)

	log.InfoContext(ctx, "source polled",
		slog.Int("items", len(res.Items)), slog.Int("new", added), slog.Bool("not_modified", res.NotModified),
		slog.Duration("duration", record.Duration))
}

func (s *Scheduler) fail(ctx context.Context, log *slog.Logger, src store.Source, record appOTEL.Poll, started time.Time, err error, result string) {
	appOTEL.RecordError(ctx, err)

	failures, storeErr := s.store.RecordFailure(src.ID, err.Error())
	if storeErr != nil {
		log.ErrorContext(ctx, "error saving the failure of the source", slog.Any(appLogger.ErrorKey, storeErr))
	}

	wait := s.backoff(src.Category, failures, err)
	s.schedule(src.ID, wait)

	record.Result = result
	record.Duration = time.Since(started)
	appOTEL.RecordPoll(ctx, record)

	log.WarnContext(ctx, "error polling the source", slog.Any(appLogger.ErrorKey, err),
		slog.Int("failures", failures), slog.Duration("retry_in", wait))
}

// hostOf is the site of the source, for the label of the metrics.
func hostOf(src store.Source) string {
	if src.Category == db.CategoryReddit {
		return "reddit.com"
	}

	if src.Category == db.CategoryYoutube {
		return "youtube.com"
	}

	u, err := url.Parse(src.ResolvedURL)
	if err != nil {
		return ""
	}

	return u.Hostname()
}
