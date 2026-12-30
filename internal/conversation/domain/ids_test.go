package domain_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func TestNewMessageIDs(t *testing.T) {
	t.Run("message id has prefix and uuid", func(t *testing.T) {
		id, err := domain.NewMessageID()
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(string(id), "msg_"))
		require.NoError(t, id.Validate())
	})

	t.Run("ids are unique", func(t *testing.T) {
		a, err := domain.NewMessageID()
		require.NoError(t, err)
		b, err := domain.NewMessageID()
		require.NoError(t, err)
		require.NotEqual(t, a, b)
	})
}

func TestParseMessageID(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "empty", value: "", wantErr: true},
		{name: "wrong prefix", value: "conv_0194f4a2-3b2e-7c1e-8f4a-1b2c3d4e5f60", wantErr: true},
		{name: "missing uuid", value: "msg_", wantErr: true},
		{name: "invalid uuid", value: "msg_not-a-uuid", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.ParseMessageID(tc.value)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("valid message id parses", func(t *testing.T) {
		original := mustMessageID(t)
		parsed, err := domain.ParseMessageID(string(original))
		require.NoError(t, err)
		require.Equal(t, original, parsed)
	})
}
