package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	"github.com/cksidharthan/rss-cacher/pkg/fetcher"
	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/cksidharthan/rss-cacher/pkg/scheduler"
	"github.com/cksidharthan/rss-cacher/pkg/secrets"
	"github.com/cksidharthan/rss-cacher/pkg/settings"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/cksidharthan/rss-cacher/pkg/ui/handlers"
	"github.com/go-chi/chi/v5"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

type app struct {
	h        http.Handler
	settings *settings.Service
	store    *store.Store
}

func setup(t *testing.T) *app {
	t.Helper()

	pb, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(pb.Cleanup)
	require.NoError(t, pb.RunAppMigrations())
	require.NoError(t, pb.ReloadCachedCollections())

	// the test app comes with accounts of its own
	users, err := pb.FindAllRecords("users")
	require.NoError(t, err)

	for _, u := range users {
		require.NoError(t, pb.Delete(u))
	}

	cfg := &config.Config{PollWorkers: 1, FeedAuthDefault: true}
	st := store.New(pb)

	key, err := secrets.LoadKey("", t.TempDir())
	require.NoError(t, err)

	svc := settings.New(st, key, cfg)
	logger := slog.New(slog.DiscardHandler)
	fetchers := fetcher.NewSet(cfg, svc.Creds)

	r := chi.NewRouter()
	handlers.New(r, logger, pb, cfg, fetchers, scheduler.New(st, fetchers, cfg, logger), svc).RegisterRoutes()

	return &app{h: r, settings: svc, store: st}
}

type client struct {
	a       *app
	cookies []*http.Cookie
}

func (c *client) do(method, target string, form url.Values) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}

	req := httptest.NewRequest(method, target, body)
	req.Header.Set("HX-Request", "true")

	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}

	rec := httptest.NewRecorder()
	c.a.h.ServeHTTP(rec, req)

	if set := rec.Result().Cookies(); len(set) > 0 {
		c.cookies = set
	}

	return rec
}

func (c *client) register(t *testing.T, email string) *httptest.ResponseRecorder {
	t.Helper()

	return c.do(http.MethodPost, "/register", url.Values{"name": {email}, "email": {email}, "password": {"password123"}})
}

func TestFirstUserIsAdminAndRegistrationFollowsTheAdminsSetting(t *testing.T) {
	a := setup(t)
	admin, other := &client{a: a}, &client{a: a}

	// the first account is the admin, whatever the setting says
	require.Equal(t, "/", admin.register(t, "admin@example.com").Header().Get("HX-Redirect"))

	n, err := a.store.UserCount()
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	// registration is closed by default after that
	rec := other.register(t, "second@example.com")
	require.Contains(t, rec.Body.String(), "Registration is closed")
	require.Equal(t, http.StatusSeeOther, other.do(http.MethodGet, "/register", nil).Code)

	// the admin opens it
	rec = admin.do(http.MethodPost, "/settings/registration", url.Values{"open": {"1"}})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "Registration is open")

	require.Equal(t, "/", other.register(t, "second@example.com").Header().Get("HX-Redirect"))

	// the second account is not an admin: no settings, not even the toggle or the reddit credentials
	for _, tc := range []struct {
		method, path string
		form         url.Values
	}{
		{http.MethodGet, "/settings", nil},
		{http.MethodGet, "/settings/export", nil},
		{http.MethodPost, "/settings/registration", url.Values{"open": {"0"}}},
		{http.MethodPost, "/settings/reddit", url.Values{"client_id": {"a"}, "client_secret": {"b"}}},
	} {
		rec := other.do(tc.method, tc.path, tc.form)
		require.Contains(t, rec.Body.String(), "Only the admin", tc.path)
	}

	open, err := a.settings.RegistrationOpen()
	require.NoError(t, err)
	require.True(t, open, "the second account could not close it")

	_, _, ok := credsOf(a)
	require.False(t, ok)

	// the admin closes it again
	admin.do(http.MethodPost, "/settings/registration", url.Values{"open": {"0"}})
	require.Contains(t, (&client{a: a}).register(t, "third@example.com").Body.String(), "Registration is closed")
}

func credsOf(a *app) (string, string, bool) {
	id, secret, _ := a.settings.Creds()

	return id, secret, id != ""
}

func TestAdminSavesAndRemovesRedditCredentials(t *testing.T) {
	a := setup(t)
	admin := &client{a: a}
	admin.register(t, "admin@example.com")

	page := admin.do(http.MethodGet, "/settings", nil)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), "Not set up")
	require.Contains(t, page.Body.String(), "Allow new registrations")

	// incomplete: refused, nothing saved
	rec := admin.do(http.MethodPost, "/settings/reddit", url.Values{"client_id": {"abc"}})
	require.Contains(t, rec.Body.String(), "enter both")
	_, _, ok := credsOf(a)
	require.False(t, ok)

	// saved: the page part shows where they come from, never the secret. The test with reddit itself fails (no
	// network access to it is needed, the token request is refused or unreachable), the credentials are kept either way
	rec = admin.do(http.MethodPost, "/settings/reddit", url.Values{"client_id": {"abc"}, "client_secret": {"s3cret-value"}, "user_agent": {"test/1.0"}})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `id="reddit-section"`)
	require.Contains(t, rec.Body.String(), "Saved in settings")
	require.NotContains(t, rec.Body.String(), "s3cret-value")

	id, secret, _ := a.settings.Creds()
	require.Equal(t, "abc", id)
	require.Equal(t, "s3cret-value", secret)

	page = admin.do(http.MethodGet, "/settings", nil)
	require.NotContains(t, page.Body.String(), "s3cret-value")
	require.Contains(t, page.Body.String(), "Saved, leave empty to keep it")

	rec = admin.do(http.MethodPost, "/settings/reddit/clear", nil)
	require.Contains(t, rec.Body.String(), "Not set up")
	_, _, ok = credsOf(a)
	require.False(t, ok)
}
