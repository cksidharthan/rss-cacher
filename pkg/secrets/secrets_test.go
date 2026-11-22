package secrets_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cksidharthan/rss-cacher/pkg/secrets"
	"github.com/stretchr/testify/require"
)

func TestKeyIsMadeOnceAndSealsSecrets(t *testing.T) {
	dir := t.TempDir()

	key, err := secrets.LoadKey("", dir)
	require.NoError(t, err)

	again, err := secrets.LoadKey("", dir)
	require.NoError(t, err)
	require.Equal(t, key, again, "the key in the data dir is kept")

	info, err := os.Stat(filepath.Join(dir, secrets.KeyFileName))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	sealed, err := key.Seal("hunter2")
	require.NoError(t, err)
	require.NotContains(t, sealed, "hunter2")

	plain, err := key.Open(sealed)
	require.NoError(t, err)
	require.Equal(t, "hunter2", plain)

	other, err := secrets.LoadKey("", t.TempDir())
	require.NoError(t, err)
	_, err = other.Open(sealed)
	require.Error(t, err)

	_, err = secrets.LoadKey("not-base64-32-bytes", dir)
	require.Error(t, err)
}
