package secrets_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

func TestResolverFromFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("OPENAI_API_KEY=file-secret\nEMPTY=\n"), 0o600))

	t.Setenv("ENV_SECRET", "env-secret")

	r, err := secrets.New(envFile)
	require.NoError(t, err)

	value, err := r.Resolve(context.Background(), "OPENAI_API_KEY")
	require.NoError(t, err)
	require.Equal(t, "file-secret", value)
}

func TestResolverEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("SHARED=from-file\n"), 0o600))

	t.Setenv("SHARED", "from-env")

	r, err := secrets.New(envFile)
	require.NoError(t, err)

	value, err := r.Resolve(context.Background(), "SHARED")
	require.NoError(t, err)
	require.Equal(t, "from-env", value)
}

func TestResolverMissing(t *testing.T) {
	r, err := secrets.New("")
	require.NoError(t, err)

	_, err = r.Resolve(context.Background(), "NOPE")
	require.Error(t, err)

	_, err = r.Resolve(context.Background(), "")
	require.Error(t, err)
}

func TestResolverMissingFile(t *testing.T) {
	r, err := secrets.New(filepath.Join(t.TempDir(), "absent.env"))
	require.NoError(t, err)

	t.Setenv("ONLY_ENV", "ok")
	value, err := r.Resolve(context.Background(), "ONLY_ENV")
	require.NoError(t, err)
	require.Equal(t, "ok", value)
}

func TestResolverEmptyFileValue(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(envFile, []byte("EMPTY=\n"), 0o600))

	r, err := secrets.New(envFile)
	require.NoError(t, err)

	_, err = r.Resolve(context.Background(), "EMPTY")
	require.Error(t, err)
}

func TestLoadDotEnv(t *testing.T) {
	t.Run("empty path yields empty map", func(t *testing.T) {
		got, err := secrets.LoadDotEnv("")
		require.NoError(t, err)
		require.Equal(t, map[string]string{}, got)
	})

	t.Run("missing file yields empty map", func(t *testing.T) {
		got, err := secrets.LoadDotEnv(filepath.Join(t.TempDir(), "absent.env"))
		require.NoError(t, err)
		require.Equal(t, map[string]string{}, got)
	})

	t.Run("values parsed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), ".env")
		require.NoError(t, os.WriteFile(path, []byte("A=1\nB=two\n"), 0o600))
		got, err := secrets.LoadDotEnv(path)
		require.NoError(t, err)
		require.Equal(t, map[string]string{"A": "1", "B": "two"}, got)
	})
}
