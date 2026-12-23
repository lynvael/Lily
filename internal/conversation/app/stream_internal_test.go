package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEventBufferSize(t *testing.T) {
	// streamBuffer in stream_test.go mirrors this unexported constant.
	require.Equal(t, 8, eventBufferSize)
}
