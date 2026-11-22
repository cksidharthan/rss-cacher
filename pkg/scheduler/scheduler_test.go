package scheduler_test

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/fetcher"
	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

type fakeFetcher struct {
	calls atomic.Int32
	err   error
}

func (f *fakeFetcher) Prepare(context.Context, string) (fetcher.Prepared, error) {
	return fetcher.Prepared{}, nil
}

func (f *fakeFetcher) Fetch(context.Context, store.Source) (*fetcher.Result, error) {
	f.calls.Add(1)

	if f.err != nil {
		return nil, f.err
	}

	return &fetcher.Result{
		Meta:  store.Meta{Title: "t"},
		Items: []store.Item{{GUID: "1", Title: "one", PublishedAt: time.Now()}},
	}, nil
}

func setup(t *testing.T, f fetcher.Fetcher) (*store.Store, *scheduler.Scheduler) {
	t.Helper()

	app, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	require.NoError(t, app.RunAppMigrations())
	require.NoError(t, app.ReloadCachedCollections())

	cfg := &config.Config{
		PollWorkers: 2, PollIntervalFeeds: 30 * time.Minute, PollIntervalReddit: 30 * time.Second,
		PollTimeout: time.Second, MaxItemsPerSource: 10,
	}
	st := store.New(app)

	return st, scheduler.New(st, fetcher.Set{"rss": f, "reddit": f}, cfg, slog.New(slog.DiscardHandler))
}

func TestIntervalsPerCategory(t *testing.T) {
	_, s := setup(t, &fakeFetcher{})

	require.Equal(t, 30*time.Minute, s.Interval("rss"))
	require.Equal(t, 30*time.Minute, s.Interval("youtube"))
	require.Equal(t, 30*time.Second, s.Interval("reddit"))
}

func TestSourcesArePolledOnceAndStored(t *testing.T) {
	f := &fakeFetcher{}
	st, s := setup(t, f)

	src, err := st.AddSource(store.NewSource{Name: "a", Category: "rss", Target: "https://example.com"})
	require.NoError(t, err)

	paused, err := st.AddSource(store.NewSource{Name: "b", Category: "rss", Target: "https://example.com/2"})
	require.NoError(t, err)
	_, err = st.SetActive(paused.ID, false)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx)

	require.Eventually(t, func() bool {
		n, _ := st.ItemCount(src.ID)

		return n == 1
	}, 3*time.Second, 20*time.Millisecond)

	cancel()
	s.Wait()

	require.EqualValues(t, 1, f.calls.Load(), "polled once, the next one is 30 minutes away, and the paused one never")

	got, err := st.FindSource(src.ID)
	require.NoError(t, err)
	require.False(t, got.LastSuccessAt.IsZero())
	require.Empty(t, got.LastError)
}

func TestFailureIsRecordedAndBacksOff(t *testing.T) {
	f := &fakeFetcher{err: errors.New("boom")}
	st, s := setup(t, f)

	src, err := st.AddSource(store.NewSource{Name: "a", Category: "reddit", Target: "golang"})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx)

	require.Eventually(t, func() bool {
		got, _ := st.FindSource(src.ID)

		return got.LastError == "boom" && got.Failures == 1
	}, 3*time.Second, 20*time.Millisecond)

	cancel()
	s.Wait()

	require.EqualValues(t, 1, f.calls.Load(), "not hammered after a failure")
}

func TestRefreshNowPollsRightAway(t *testing.T) {
	f := &fakeFetcher{}
	st, s := setup(t, f)

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx)

	src, err := st.AddSource(store.NewSource{Name: "late", Category: "rss", Target: "https://example.com"})
	require.NoError(t, err)

	// a source added after a tick is polled by the next tick or by an explicit refresh, whichever is first
	s.RefreshNow(src)

	require.Eventually(t, func() bool {
		n, _ := st.ItemCount(src.ID)

		return n == 1
	}, 3*time.Second, 20*time.Millisecond)

	cancel()
	s.Wait()
}
