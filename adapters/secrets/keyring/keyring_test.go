package keyring

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

func TestValidateRef(t *testing.T) {
	tests := []struct {
		name    string
		ref     string
		wantErr bool
	}{
		{name: "simple", ref: "OPENAI_API_KEY"},
		{name: "underscore prefix", ref: "_KEY"},
		{name: "digits after first char", ref: "KEY_123"},
		{name: "128 chars", ref: "A" + strings.Repeat("b", 127)},
		{name: "empty", ref: "", wantErr: true},
		{name: "starts with digit", ref: "1KEY", wantErr: true},
		{name: "dash", ref: "OPENAI-KEY", wantErr: true},
		{name: "space", ref: "OPENAI KEY", wantErr: true},
		{name: "129 chars", ref: "A" + strings.Repeat("b", 128), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateRef(tc.ref)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errInvalidRef)
		})
	}
}

func TestValidateValue(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr error
	}{
		{name: "regular", value: "secret"},
		{name: "2048 bytes", value: strings.Repeat("a", 2048)},
		{name: "2048 multibyte bytes", value: strings.Repeat("я", 1024)},
		{name: "empty", value: "", wantErr: errEmptyValue},
		{name: "whitespace only", value: " \t\n", wantErr: errEmptyValue},
		{name: "2049 bytes", value: strings.Repeat("a", 2049), wantErr: errTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateValue(tc.value)
			if tc.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestTargetName(t *testing.T) {
	require.Equal(t, "Lily/OPENAI_API_KEY", targetName("OPENAI_API_KEY"))
}

func TestMapReadError(t *testing.T) {
	cause := errors.New("win error")
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		err := mapReadError(cause, true)
		require.ErrorIs(t, err, secrets.ErrNotFound)
		require.NotErrorIs(t, err, secrets.ErrUnavailable)
		require.Contains(t, err.Error(), "win error")
	})
	t.Run("other error maps to ErrUnavailable", func(t *testing.T) {
		err := mapReadError(cause, false)
		require.ErrorIs(t, err, secrets.ErrUnavailable)
		require.NotErrorIs(t, err, secrets.ErrNotFound)
	})
}
