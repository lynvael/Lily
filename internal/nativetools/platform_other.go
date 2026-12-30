//go:build !windows

package nativetools

import (
	"context"
	"runtime"
)

type unavailableClipboard struct{}

func platformClipboard() Clipboard {
	return unavailableClipboard{}
}

func (unavailableClipboard) ReadText(context.Context) (string, error) {
	return "", errClipboardUnavailable
}

func (unavailableClipboard) WriteText(context.Context, string) error {
	return errClipboardUnavailable
}

type unavailableLauncher struct{}

func platformLauncher() ApplicationLauncher {
	return unavailableLauncher{}
}

func (unavailableLauncher) Launch(context.Context, string) error {
	return errLaunchFailed
}

type fallbackProbe struct{}

func platformProbe() SystemProbe {
	return fallbackProbe{}
}

func (fallbackProbe) Info(ctx context.Context) (SystemInfo, error) {
	if err := ctx.Err(); err != nil {
		return SystemInfo{}, err
	}
	return SystemInfo{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(),
	}, nil
}
