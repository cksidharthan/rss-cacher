package pocketbase_test

import (
	"log/slog"
	"testing"

	rssPocketbase "github.com/cksidharthan/rss-cacher/pkg/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

func TestEnsureAdminPromotesTheEarliestAccountOnlyWhenThereIsNoAdmin(t *testing.T) {
	app, err := tests.NewTestApp()
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	require.NoError(t, app.RunAppMigrations())
	require.NoError(t, app.ReloadCachedCollections())

	logger := slog.New(slog.DiscardHandler)

	users, err := app.FindAllRecords("users")
	require.NoError(t, err)

	for _, u := range users {
		require.NoError(t, app.Delete(u))
	}

	// no accounts: nothing to do, the first one to register becomes the admin
	require.NoError(t, rssPocketbase.EnsureAdmin(app, logger))

	collection, err := app.FindCollectionByNameOrId("users")
	require.NoError(t, err)

	add := func(email string) *core.Record {
		u := core.NewRecord(collection)
		u.SetEmail(email)
		u.SetPassword("password123")
		require.NoError(t, app.Save(u))

		return u
	}

	first, second := add("first@example.com"), add("second@example.com")

	require.NoError(t, rssPocketbase.EnsureAdmin(app, logger))

	first, err = app.FindRecordById("users", first.Id)
	require.NoError(t, err)
	second, err = app.FindRecordById("users", second.Id)
	require.NoError(t, err)
	require.True(t, first.GetBool("is_admin"), "the earliest account is promoted")
	require.False(t, second.GetBool("is_admin"))

	// an admin exists: it is left alone, also when it is not the earliest
	first.Set("is_admin", false)
	second.Set("is_admin", true)
	require.NoError(t, app.Save(first))
	require.NoError(t, app.Save(second))
	require.NoError(t, rssPocketbase.EnsureAdmin(app, logger))

	first, err = app.FindRecordById("users", first.Id)
	require.NoError(t, err)
	require.False(t, first.GetBool("is_admin"))
}
