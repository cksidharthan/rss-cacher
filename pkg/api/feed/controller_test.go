package feed_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/api/feed"
	"github.com/cksidharthan/rss-cacher/pkg/config"
	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/go-chi/chi/v5"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T) (*store.Store, http.Handler) {
	t.Helper()

	app, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	require.NoError(t, app.RunAppMigrations())
	require.NoError(t, app.ReloadCachedCollections())

	st := store.New(app)
	r := chi.NewRouter()
	feed.New(r, slog.New(slog.DiscardHandler), st, &config.Config{FeedItemLimit: 100}, func(string) time.Duration { return 30 * time.Minute }).RegisterRoutes()

	return st, r
}

func get(h http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func TestFeedAuthFollowsTheSourceSetting(t *testing.T) {
	st, h := setup(t)

	src, err := st.AddSource(store.NewSource{Name: "Private", Category: "rss", Target: "https://example.com/feed", AuthRequired: true})
	require.NoError(t, err)

	_, err = st.SaveItems(src.ID, []store.Item{{
		GUID: "1", Title: "Hello & <world>", URL: "https://example.com/1", Author: "me", Summary: "sum",
		ContentHTML: "<p>body <img src=\"https://example.com/a.png\"></p>", Images: []store.Image{{URL: "https://example.com/a.png"}},
		Media: []store.Media{{URL: "https://example.com/a.mp3", Type: "audio/mpeg", Length: 1}}, PublishedAt: time.Now(),
	}}, 0)
	require.NoError(t, err)

	// no token, wrong token: the same answer as a feed that does not exist
	require.Equal(t, http.StatusNotFound, get(h, "/feed/private", nil).Code)
	require.Equal(t, http.StatusNotFound, get(h, "/feed/private?token=nope", nil).Code)
	require.Equal(t, http.StatusNotFound, get(h, "/feed/missing", nil).Code)

	rec := get(h, "/feed/private?token="+src.Token, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/rss+xml; charset=utf-8", rec.Header().Get("Content-Type"))

	body, _ := io.ReadAll(rec.Body)
	require.Contains(t, string(body), "<title>Private</title>")
	require.Contains(t, string(body), "Hello &amp; &lt;world&gt;")
	require.Contains(t, string(body), "<![CDATA[<p>body")
	require.Contains(t, string(body), `<enclosure url="https://example.com/a.mp3"`)
	require.Contains(t, string(body), `<media:thumbnail url="https://example.com/a.png">`)
	require.Contains(t, rec.Header().Get("Cache-Control"), "private")

	// the bearer header works for the readers that can send one, and the .xml suffix is optional
	require.Equal(t, http.StatusOK, get(h, "/feed/private.xml", map[string]string{"Authorization": "Bearer " + src.Token}).Code)

	// the conditional get
	etag := rec.Header().Get("ETag")
	require.Equal(t, http.StatusNotModified, get(h, "/feed/private?token="+src.Token, map[string]string{"If-None-Match": etag}).Code)

	// switching the auth off in the app opens the feed, no restart
	_, err = st.SetAuthRequired(src.ID, false)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, get(h, "/feed/private", nil).Code)

	// and back on, with a rotated token the old address is dead
	_, err = st.SetAuthRequired(src.ID, true)
	require.NoError(t, err)
	rotated, err := st.RotateToken(src.ID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, get(h, "/feed/private?token="+src.Token, nil).Code)
	require.Equal(t, http.StatusOK, get(h, "/feed/private?token="+rotated.Token, nil).Code)

	// a paused source is not served
	_, err = st.SetActive(src.ID, false)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, get(h, "/feed/private?token="+rotated.Token, nil).Code)
}
