package secrets_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

type fakeKeyring struct {
	values      map[string]string
	unavailable bool
	getErr      error
	setErr      error
	deleteErr   error
	setCalls    int
	deleteCalls int
}

func (f *fakeKeyring) Get(_ context.Context, ref string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	if f.unavailable {
		return "", secrets.ErrUnavailable
	}
	value, ok := f.values[ref]
	if !ok {
		return "", secrets.ErrNotFound
	}
	return value, nil
}

func (f *fakeKeyring) Set(_ context.Context, ref, value string) error {
	f.setCalls++
	if f.setErr != nil {
		return f.setErr
	}
	if f.unavailable {
		return secrets.ErrUnavailable
	}
	if f.values == nil {
		f.values = map[string]string{}
	}
	f.values[ref] = value
	return nil
}

func (f *fakeKeyring) Delete(_ context.Context, ref string) error {
	f.deleteCalls++
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if f.unavailable {
		return secrets.ErrUnavailable
	}
	if _, ok := f.values[ref]; !ok {
		return nil
	}
	delete(f.values, ref)
	return nil
}

func newTestStore(
	t *testing.T,
	dotenv map[string]string,
	keyring secrets.Keyring,
	env map[string]string,
) *secrets.Store {
	t.Helper()
	envFile := ""
	if dotenv != nil {
		path := filepath.Join(t.TempDir(), ".env")
		var content strings.Builder
		for key, value := range dotenv {
			content.WriteString(key + "=" + value + "\n")
		}
		require.NoError(t, os.WriteFile(path, []byte(content.String()), 0o600))
		envFile = path
	}
	lookup := func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
	store, err := secrets.NewStore(envFile, keyring, lookup)
	require.NoError(t, err)
	return store
}

func keyringOrNil(kr *fakeKeyring) secrets.Keyring {
	if kr == nil {
		return nil
	}
	return kr
}

func TestStoreResolve(t *testing.T) {
	boom := errors.New("keyring backend failure")
	tests := []struct {
		name      string
		dotenv    map[string]string
		keyring   *fakeKeyring
		env       map[string]string
		ref       string
		want      string
		wantErr   error
		wantExact error
	}{
		{
			name:    "env wins over keyring and dotenv",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{values: map[string]string{"KEY": "from-keyring"}},
			env:     map[string]string{"KEY": "from-env"},
			ref:     "KEY",
			want:    "from-env",
		},
		{
			name:    "keyring wins over dotenv",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{values: map[string]string{"KEY": "from-keyring"}},
			ref:     "KEY",
			want:    "from-keyring",
		},
		{
			name:   "dotenv used when env and keyring miss",
			dotenv: map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{
				values: map[string]string{},
			},
			ref:  "KEY",
			want: "from-dotenv",
		},
		{
			name:   "empty env value ignored",
			dotenv: map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{
				values: map[string]string{"KEY": "from-keyring"},
			},
			env:  map[string]string{"KEY": ""},
			ref:  "KEY",
			want: "from-keyring",
		},
		{
			name:   "empty keyring value ignored",
			dotenv: map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{
				values: map[string]string{"KEY": ""},
			},
			ref:  "KEY",
			want: "from-dotenv",
		},
		{
			name:    "missing everywhere",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "KEY",
			wantErr: secrets.ErrNotFound,
		},
		{
			name:    "keyring unavailable falls back to dotenv",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{unavailable: true},
			ref:     "KEY",
			want:    "from-dotenv",
		},
		{
			name:   "nil keyring uses dotenv",
			dotenv: map[string]string{"KEY": "from-dotenv"},
			ref:    "KEY",
			want:   "from-dotenv",
		},
		{
			name:      "unexpected keyring error is returned",
			keyring:   &fakeKeyring{getErr: boom},
			ref:       "KEY",
			wantExact: boom,
		},
		{
			name:    "empty ref rejected",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "",
			wantErr: secrets.ErrInvalidSecretID,
		},
		{
			name:    "invalid ref rejected",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "BAD-REF",
			wantErr: secrets.ErrInvalidSecretID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, tc.dotenv, keyringOrNil(tc.keyring), tc.env)
			got, err := store.Resolve(context.Background(), tc.ref)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			if tc.wantExact != nil {
				require.ErrorIs(t, err, tc.wantExact)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("canceled context returns context error", func(t *testing.T) {
		store := newTestStore(t, nil, &fakeKeyring{values: map[string]string{"KEY": "v"}}, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := store.Resolve(ctx, "KEY")
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestStoreStatus(t *testing.T) {
	boom := errors.New("keyring backend failure")
	tests := []struct {
		name         string
		dotenv       map[string]string
		keyring      *fakeKeyring
		env          map[string]string
		ref          string
		want         secrets.SecretStatus
		wantErr      error
		wantExactErr error
	}{
		{
			name:    "no secret anywhere",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: false, Source: "none",
				KeyringStored: false, KeyringAvailable: true,
			},
		},
		{
			name:    "dotenv effective",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "dotenv",
				KeyringStored: false, KeyringAvailable: true,
			},
		},
		{
			name:    "dotenv ignored when keyring stored",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{values: map[string]string{"KEY": "from-keyring"}},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "keyring",
				KeyringStored: true, KeyringAvailable: true,
			},
		},
		{
			name:    "env effective and keyring stored reported",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{values: map[string]string{"KEY": "from-keyring"}},
			env:     map[string]string{"KEY": "from-env"},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "env",
				KeyringStored: true, KeyringAvailable: true,
			},
		},
		{
			name:    "empty env ignored for source",
			keyring: &fakeKeyring{values: map[string]string{"KEY": "from-keyring"}},
			env:     map[string]string{"KEY": ""},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "keyring",
				KeyringStored: true, KeyringAvailable: true,
			},
		},
		{
			name:    "keyring unavailable with dotenv is not an error",
			dotenv:  map[string]string{"KEY": "from-dotenv"},
			keyring: &fakeKeyring{unavailable: true},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "dotenv",
				KeyringStored: false, KeyringAvailable: false,
			},
		},
		{
			name:    "keyring unavailable and no secret",
			keyring: &fakeKeyring{unavailable: true},
			ref:     "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: false, Source: "none",
				KeyringStored: false, KeyringAvailable: false,
			},
		},
		{
			name: "nil keyring reported unavailable",
			env:  map[string]string{"KEY": "from-env"},
			ref:  "KEY",
			want: secrets.SecretStatus{
				Ref: "KEY", HasSecret: true, Source: "env",
				KeyringStored: false, KeyringAvailable: false,
			},
		},
		{
			name:         "unexpected keyring error returned",
			keyring:      &fakeKeyring{getErr: boom},
			ref:          "KEY",
			wantExactErr: boom,
		},
		{
			name:    "empty ref reports none",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "",
			want:    secrets.SecretStatus{Ref: "", HasSecret: false, Source: "none"},
		},
		{
			name:    "invalid ref rejected",
			keyring: &fakeKeyring{values: map[string]string{}},
			ref:     "1BAD",
			wantErr: secrets.ErrInvalidSecretID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, tc.dotenv, keyringOrNil(tc.keyring), tc.env)
			got, err := store.Status(context.Background(), tc.ref)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			if tc.wantExactErr != nil {
				require.ErrorIs(t, err, tc.wantExactErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("canceled context returns context error", func(t *testing.T) {
		store := newTestStore(t, nil, &fakeKeyring{values: map[string]string{}}, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := store.Status(ctx, "KEY")
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestStoreSet(t *testing.T) {
	boom := errors.New("keyring write failure")
	secretValue := "super-secret-value-123"
	tests := []struct {
		name       string
		ref        string
		value      string
		keyring    *fakeKeyring
		wantErr    error
		wantExact  error
		wantStored bool
	}{
		{
			name:       "stores value in keyring",
			ref:        "OPENAI_API_KEY",
			value:      secretValue,
			keyring:    &fakeKeyring{values: map[string]string{}},
			wantStored: true,
		},
		{
			name:       "2048 bytes accepted",
			ref:        "BIG_KEY",
			value:      strings.Repeat("a", 2048),
			keyring:    &fakeKeyring{values: map[string]string{}},
			wantStored: true,
		},
		{
			name:       "2048 multibyte bytes accepted",
			ref:        "BIG_KEY",
			value:      strings.Repeat("я", 1024),
			keyring:    &fakeKeyring{values: map[string]string{}},
			wantStored: true,
		},
		{
			name:       "surrounding spaces preserved",
			ref:        "PADDED",
			value:      " secret ",
			keyring:    &fakeKeyring{values: map[string]string{}},
			wantStored: true,
		},
		{
			name:    "empty ref rejected",
			ref:     "",
			value:   secretValue,
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrInvalidSecretID,
		},
		{
			name:    "invalid ref rejected",
			ref:     "1BAD",
			value:   secretValue,
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrInvalidSecretID,
		},
		{
			name:    "ref too long rejected",
			ref:     "A" + strings.Repeat("b", 128),
			value:   secretValue,
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrInvalidSecretID,
		},
		{
			name:    "empty value rejected",
			ref:     "KEY",
			value:   "",
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrEmptySecret,
		},
		{
			name:    "whitespace value rejected",
			ref:     "KEY",
			value:   "  \n\t ",
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrEmptySecret,
		},
		{
			name:    "2049 bytes rejected",
			ref:     "KEY",
			value:   strings.Repeat("a", 2049),
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrSecretTooLarge,
		},
		{
			name:    "2050 multibyte bytes rejected",
			ref:     "KEY",
			value:   strings.Repeat("я", 1025),
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrSecretTooLarge,
		},
		{
			name:    "nil keyring unavailable",
			ref:     "KEY",
			value:   secretValue,
			keyring: nil,
			wantErr: secrets.ErrUnavailable,
		},
		{
			name:    "keyring unavailable",
			ref:     "KEY",
			value:   secretValue,
			keyring: &fakeKeyring{unavailable: true},
			wantErr: secrets.ErrUnavailable,
		},
		{
			name:      "keyring failure is wrapped without value",
			ref:       "KEY",
			value:     secretValue,
			keyring:   &fakeKeyring{setErr: boom},
			wantExact: boom,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, map[string]string{"KEY": "dotenv"}, keyringOrNil(tc.keyring), nil)
			err := store.Set(context.Background(), tc.ref, tc.value)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				if tc.value != "" {
					require.NotContains(t, err.Error(), tc.value)
				}
				return
			}
			if tc.wantExact != nil {
				require.ErrorIs(t, err, tc.wantExact)
				require.NotContains(t, err.Error(), secretValue)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, tc.keyring.setCalls)
			require.Equal(t, tc.value, tc.keyring.values[tc.ref])
			// The .env fallback is never modified.
			resolved, resolveErr := store.Resolve(context.Background(), "KEY")
			require.NoError(t, resolveErr)
			require.Equal(t, "dotenv", resolved)
		})
	}
}

func TestStoreDelete(t *testing.T) {
	boom := errors.New("keyring delete failure")
	tests := []struct {
		name      string
		ref       string
		keyring   *fakeKeyring
		wantErr   error
		wantExact error
		wantCalls int
	}{
		{
			name:      "deletes stored value",
			ref:       "KEY",
			keyring:   &fakeKeyring{values: map[string]string{"KEY": "v"}},
			wantCalls: 1,
		},
		{
			name:      "missing key is not an error",
			ref:       "KEY",
			keyring:   &fakeKeyring{values: map[string]string{}},
			wantCalls: 1,
		},
		{
			name:      "keyring not found treated as missing",
			ref:       "KEY",
			keyring:   &fakeKeyring{deleteErr: secrets.ErrNotFound},
			wantCalls: 1,
		},
		{
			name:    "nil keyring unavailable",
			ref:     "KEY",
			keyring: nil,
			wantErr: secrets.ErrUnavailable,
		},
		{
			name:      "keyring unavailable",
			ref:       "KEY",
			keyring:   &fakeKeyring{unavailable: true},
			wantErr:   secrets.ErrUnavailable,
			wantCalls: 1,
		},
		{
			name:      "unexpected keyring error wrapped",
			ref:       "KEY",
			keyring:   &fakeKeyring{deleteErr: boom},
			wantExact: boom,
			wantCalls: 1,
		},
		{
			name:    "invalid ref rejected",
			ref:     "BAD-REF",
			keyring: &fakeKeyring{values: map[string]string{}},
			wantErr: secrets.ErrInvalidSecretID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, nil, keyringOrNil(tc.keyring), nil)
			err := store.Delete(context.Background(), tc.ref)
			switch {
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
			case tc.wantExact != nil:
				require.ErrorIs(t, err, tc.wantExact)
			default:
				require.NoError(t, err)
			}
			if tc.keyring != nil {
				require.Equal(t, tc.wantCalls, tc.keyring.deleteCalls)
				_, stillThere := tc.keyring.values[tc.ref]
				require.False(t, stillThere)
			}
		})
	}
}

func TestStoreKeyringAvailable(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		keyring func() secrets.Keyring
		want    bool
	}{
		{
			name: "reachable keyring without entries",
			keyring: func() secrets.Keyring {
				return &fakeKeyring{values: map[string]string{}}
			},
			want: true,
		},
		{
			name: "unavailable keyring",
			keyring: func() secrets.Keyring {
				return &fakeKeyring{unavailable: true}
			},
			want: false,
		},
		{
			name: "backend error",
			keyring: func() secrets.Keyring {
				return &fakeKeyring{getErr: errors.New("boom")}
			},
			want: false,
		},
		{
			name:    "nil keyring",
			keyring: func() secrets.Keyring { return nil },
			want:    false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, err := secrets.NewStore("", tc.keyring(), func(string) (string, bool) {
				return "", false
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, store.KeyringAvailable(ctx))
		})
	}

	var nilStore *secrets.Store
	require.False(t, nilStore.KeyringAvailable(ctx))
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
