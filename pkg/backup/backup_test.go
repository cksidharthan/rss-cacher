package backup_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/cksidharthan/rss-cacher/pkg/backup"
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

func TestExportThenImportRestoresSourcesTokensAndItems(t *testing.T) {
	from := newStore(t)

	src, err := from.AddSource(store.NewSource{Name: "Blog", Category: "rss", Target: "https://example.com/feed", AuthRequired: true})
	require.NoError(t, err)
	_, err = from.SetActive(src.ID, false)
	require.NoError(t, err)
	_, err = from.SaveItems(src.ID, []store.Item{{
		GUID: "1", Title: "One", URL: "https://example.com/1", ContentHTML: "<p>x</p>", PublishedAt: time.Now(),
		Images: []store.Image{{URL: "https://example.com/a.png"}}, Extra: map[string]any{"score": 3},
	}}, 0)
	require.NoError(t, err)

	var withItems, without bytes.Buffer
	require.NoError(t, backup.Export(from, &withItems, true))
	require.NoError(t, backup.Export(from, &without, false))
	require.NotContains(t, without.String(), "content_html")

	to := newStore(t)
	sum, err := backup.Import(to, &withItems, 500)
	require.NoError(t, err)
	require.Equal(t, backup.Summary{Added: 1, Items: 1}, sum)

	got, err := to.FindSourceBySlug("blog")
	require.NoError(t, err)
	require.Equal(t, src.Token, got.Token, "feed addresses in the readers keep working")
	require.True(t, got.AuthRequired)
	require.False(t, got.Active)

	items, err := to.Items(got.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "https://example.com/a.png", items[0].Images[0].URL)

	// importing again changes nothing: the source is followed already, the items are not new
	again := bytes.Buffer{}
	require.NoError(t, backup.Export(from, &again, true))
	sum, err = backup.Import(to, &again, 500)
	require.NoError(t, err)
	require.Equal(t, backup.Summary{Skipped: 1}, sum)
}

func TestImportRefusesWhatIsNotABackup(t *testing.T) {
	s := newStore(t)

	for _, in := range []string{``, `not json`, `{}`, `{"version":99,"sources":[]}`, `{"version":1,"sources":[{"name":"x","category":"nope","target":"t"}]}`} {
		_, err := backup.Import(s, strings.NewReader(in), 10)
		require.Error(t, err, in)
	}
}
