//go:build windows

package nativetools

import (
	"testing"

	"github.com/stretchr/testify/require"

	"golang.org/x/sys/windows"
)

func TestGlobalUTF16MemoryTransfer(t *testing.T) {
	texts := []string{
		"",
		"Lily clipboard text",
		"Привет, Lily \x01\n\t ✓ 🚀",
	}
	for _, text := range texts {
		handle, err := allocateGlobalUTF16(text)
		require.NoError(t, err)
		require.NotZero(t, handle)
		got, err := readGlobalUTF16(handle)
		_, _, _ = procGlobalFree.Call(handle)
		require.NoError(t, err)
		require.Equal(t, text, got)
	}
}

func TestClipboardOpenOwnerIsDesktopWindow(t *testing.T) {
	owner, err := openClipboardOwner()
	require.NoError(t, err)
	require.NotZero(t, owner)
	require.Equal(t, uintptr(windows.GetDesktopWindow()), owner)
}
