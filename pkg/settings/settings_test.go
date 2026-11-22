package settings_test

import (
	"testing"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	_ "github.com/cksidharthan/rss-cacher/pkg/pocketbase/migrations"
	"github.com/cksidharthan/rss-cacher/pkg/secrets"
	"github.com/cksidharthan/rss-cacher/pkg/settings"
	"github.com/cksidharthan/rss-cacher/pkg/store"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T, cfg *config.Config) (*settings.Service, *store.Store) {
	t.Helper()

	app, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	require.NoError(t, app.RunAppMigrations())
	require.NoError(t, app.ReloadCachedCollections())

	key, err := secrets.LoadKey("", t.TempDir())
	require.NoError(t, err)

	st := store.New(app)

	return settings.New(st, key, cfg), st
}

func TestRedditCredsFallBackToTheEnvironmentAndTheUIWins(t *testing.T) {
	s, st := setup(t, &config.Config{RedditClientID: "env-id", RedditClientSecret: "env-secret", RedditUserAgent: "env-agent"})

	status, err := s.RedditStatus()
	require.NoError(t, err)
	require.True(t, status.Configured)
	require.Equal(t, "environment", status.Source)

	require.NoError(t, s.SaveReddit("ui-id", "ui-secret", ""))

	id, secret, agent := s.Creds()
	require.Equal(t, []string{"ui-id", "ui-secret", "env-agent"}, []string{id, secret, agent})

	status, err = s.RedditStatus()
	require.NoError(t, err)
	require.Equal(t, "ui", status.Source)
	require.Equal(t, "ui-id", status.ClientID)

	// the secret is sealed in the database
	raw, ok, err := st.Setting("reddit_client_secret")
	require.NoError(t, err)
	require.True(t, ok)
	require.NotContains(t, raw, "ui-secret")

	// an empty secret keeps the saved one, so the id and the agent can change alone
	require.NoError(t, s.SaveReddit("other-id", "", "my-agent"))
	id, secret, agent = s.Creds()
	require.Equal(t, []string{"other-id", "ui-secret", "my-agent"}, []string{id, secret, agent})

	require.NoError(t, s.ClearReddit())
	id, secret, _ = s.Creds()
	require.Equal(t, []string{"env-id", "env-secret"}, []string{id, secret})
}

func TestSaveRedditNeedsIDAndSecret(t *testing.T) {
	s, _ := setup(t, &config.Config{})

	require.ErrorIs(t, s.SaveReddit("", "secret", ""), settings.ErrIncomplete)
	require.ErrorIs(t, s.SaveReddit("id", "", ""), settings.ErrIncomplete, "no secret saved yet to keep")

	status, err := s.RedditStatus()
	require.NoError(t, err)
	require.False(t, status.Configured)
	require.Empty(t, status.Source)
}

func TestRegistrationSettingWinsOverTheEnvironmentDefault(t *testing.T) {
	s, _ := setup(t, &config.Config{RegistrationOpen: true})

	open, err := s.RegistrationOpen()
	require.NoError(t, err)
	require.True(t, open, "the env is the default")

	require.NoError(t, s.SetRegistrationOpen(false))
	open, err = s.RegistrationOpen()
	require.NoError(t, err)
	require.False(t, open)

	require.NoError(t, s.SetRegistrationOpen(true))
	open, err = s.RegistrationOpen()
	require.NoError(t, err)
	require.True(t, open)
}
