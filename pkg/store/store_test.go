package store_test

import (
	"testing"
	"time"

	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()

	app, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	require.NoError(t, app.RunAppMigrations())
	require.NoError(t, app.ReloadCachedCollections())

	return store.New(app)
}

func TestSourcesGetUniqueSlugsAndTokens(t *testing.T) {
	s := newStore(t)

	a, err := s.AddSource(store.NewSource{Name: "Go Blog!", Category: "rss", Target: "https://go.dev/blog/feed.atom", AuthRequired: true})
	require.NoError(t, err)
	b, err := s.AddSource(store.NewSource{Name: "Go Blog!", Category: "rss", Target: "https://example.com/other", AuthRequired: false})
	require.NoError(t, err)

	require.Equal(t, "go-blog", a.Slug)
	require.Equal(t, "go-blog-2", b.Slug)
	require.NotEmpty(t, a.Token)
	require.NotEqual(t, a.Token, b.Token)
	require.True(t, a.AuthRequired)
	require.False(t, b.AuthRequired)
	require.True(t, a.Active)

	found, err := s.FindSourceBySlug("go-blog-2")
	require.NoError(t, err)
	require.Equal(t, b.ID, found.ID)

	_, err = s.FindSourceBySlug("nope")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestAuthToggleAndTokenRotation(t *testing.T) {
	s := newStore(t)

	src, err := s.AddSource(store.NewSource{Name: "x", Category: "reddit", Target: "golang", AuthRequired: true})
	require.NoError(t, err)

	open, err := s.SetAuthRequired(src.ID, false)
	require.NoError(t, err)
	require.False(t, open.AuthRequired)

	rotated, err := s.RotateToken(src.ID)
	require.NoError(t, err)
	require.NotEqual(t, src.Token, rotated.Token)
}

func TestSaveItemsDedupesUpdatesAndPrunes(t *testing.T) {
	s := newStore(t)

	src, err := s.AddSource(store.NewSource{Name: "x", Category: "rss", Target: "https://example.com/feed"})
	require.NoError(t, err)

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	item := func(guid string, age time.Duration) store.Item {
		return store.Item{
			GUID: guid, Title: "title " + guid, URL: "https://example.com/" + guid, Summary: "text", ContentHTML: "<p>hi</p>",
			Images: []store.Image{{URL: "https://example.com/a.png"}}, Links: []store.Link{{URL: "https://example.com", Title: "home"}},
			Media: []store.Media{{URL: "https://example.com/a.mp3", Type: "audio/mpeg", Length: 5}}, PublishedAt: base.Add(-age),
		}
	}

	added, err := s.SaveItems(src.ID, []store.Item{item("a", 0), item("b", time.Hour), item("c", 2*time.Hour)}, 0)
	require.NoError(t, err)
	require.Equal(t, 3, added)

	// the same items again are not new, a changed one is updated in place
	changed := item("a", 0)
	changed.Title = "new title"
	added, err = s.SaveItems(src.ID, []store.Item{changed, item("b", time.Hour), item("d", -time.Hour)}, 0)
	require.NoError(t, err)
	require.Equal(t, 1, added)

	items, err := s.Items(src.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, items, 4)
	require.Equal(t, "d", items[0].GUID, "newest first")
	require.Equal(t, "new title", items[1].Title)
	require.Equal(t, "https://example.com/a.png", items[1].Images[0].URL)
	require.Equal(t, "audio/mpeg", items[1].Media[0].Type)
	require.Equal(t, "home", items[1].Links[0].Title)

	// only the newest are kept
	_, err = s.SaveItems(src.ID, nil, 2)
	require.NoError(t, err)

	n, err := s.ItemCount(src.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)

	// the items go with their source
	require.NoError(t, s.DeleteSource(src.ID))
	n, err = s.ItemCount(src.ID)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestFailuresCountUpAndSuccessResets(t *testing.T) {
	s := newStore(t)

	src, err := s.AddSource(store.NewSource{Name: "x", Category: "rss", Target: "https://example.com/feed"})
	require.NoError(t, err)

	n, err := s.RecordFailure(src.ID, "boom")
	require.NoError(t, err)
	require.Equal(t, 1, n)

	n, err = s.RecordFailure(src.ID, "boom")
	require.NoError(t, err)
	require.Equal(t, 2, n)

	require.NoError(t, s.RecordSuccess(src.ID, store.Meta{Title: "t", SiteURL: "https://example.com", ETag: `"1"`}, time.Now()))

	got, err := s.FindSource(src.ID)
	require.NoError(t, err)
	require.Zero(t, got.Failures)
	require.Empty(t, got.LastError)
	require.Equal(t, `"1"`, got.ETag)
	require.Equal(t, "https://example.com", got.SiteURL)
}
