package domain_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/conversation/domain"
)

func TestNewIDs(t *testing.T) {
	t.Run("conversation id has prefix and uuid", func(t *testing.T) {
		id, err := domain.NewConversationID()
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(string(id), "conv_"))
		require.NoError(t, id.Validate())
	})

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

func TestParseIDs(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "empty", value: "", wantErr: true},
		{name: "wrong prefix", value: "msg_0194f4a2-3b2e-7c1e-8f4a-1b2c3d4e5f60", wantErr: true},
		{name: "missing uuid", value: "conv_", wantErr: true},
		{name: "invalid uuid", value: "conv_not-a-uuid", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.ParseConversationID(tc.value)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("valid conversation id parses", func(t *testing.T) {
		original := mustConversationID(t)
		parsed, err := domain.ParseConversationID(string(original))
		require.NoError(t, err)
		require.Equal(t, original, parsed)
	})

	t.Run("valid message id parses", func(t *testing.T) {
		original := mustMessageID(t)
		parsed, err := domain.ParseMessageID(string(original))
		require.NoError(t, err)
		require.Equal(t, original, parsed)
	})
}
