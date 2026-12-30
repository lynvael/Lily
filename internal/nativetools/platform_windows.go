//go:build windows

package nativetools

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText           = 13
	gmemMoveable            = 0x0002
	clipboardOpenAttempts   = 5
	clipboardOpenRetryDelay = 20 * time.Millisecond
	maxClipboardReadUnits   = maxClipboardReadBytes + 1
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
	procGlobalMemoryStatusEx       = kernel32.NewProc("GlobalMemoryStatusEx")
	procRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")
)

type systemClipboard struct{}

func platformClipboard() Clipboard {
	return systemClipboard{}
}

func (systemClipboard) ReadText(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(ctx); err != nil {
		return "", err
	}
	defer closeClipboard()

	available, _, _ := procIsClipboardFormatAvailable.Call(uintptr(cfUnicodeText))
	if available == 0 {
		return "", nil
	}
	handle, _, _ := procGetClipboardData.Call(uintptr(cfUnicodeText))
	if handle == 0 {
		return "", nil
	}
	return readGlobalUTF16(handle)
}

func (systemClipboard) WriteText(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	handle, err := allocateGlobalUTF16(text)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(ctx); err != nil {
		_, _, _ = procGlobalFree.Call(handle)
		return err
	}
	defer closeClipboard()

	if result, _, _ := procEmptyClipboard.Call(); result == 0 {
		_, _, _ = procGlobalFree.Call(handle)
		return errClipboardUnavailable
	}
	if result, _, _ := procSetClipboardData.Call(uintptr(cfUnicodeText), handle); result == 0 {
		_, _, _ = procGlobalFree.Call(handle)
		return errClipboardUnavailable
	}
	return nil
}

func allocateGlobalUTF16(text string) (uintptr, error) {
	units, err := windows.UTF16FromString(text)
	if err != nil {
		return 0, errInvalidArguments
	}
	handle, _, _ := procGlobalAlloc.Call(
		gmemMoveable,
		uintptr(len(units))*unsafe.Sizeof(units[0]),
	)
	if handle == 0 {
		return 0, errClipboardUnavailable
	}
	if err := writeGlobalUTF16(handle, units); err != nil {
		_, _, _ = procGlobalFree.Call(handle)
		return 0, err
	}
	return handle, nil
}

func writeGlobalUTF16(handle uintptr, units []uint16) error {
	if len(units) == 0 {
		return errInvalidArguments
	}
	locked, _, _ := procGlobalLock.Call(handle)
	if locked == 0 {
		return errClipboardUnavailable
	}
	copyGoToWin32(locked, units)
	_, _, _ = procGlobalUnlock.Call(handle)
	return nil
}

func readGlobalUTF16(handle uintptr) (string, error) {
	size, _, _ := procGlobalSize.Call(handle)
	if size < 2 {
		return "", nil
	}
	units := int(size / 2)
	if units > maxClipboardReadUnits {
		units = maxClipboardReadUnits
	}
	locked, _, _ := procGlobalLock.Call(handle)
	if locked == 0 {
		return "", errClipboardUnavailable
	}
	buffer := make([]uint16, units)
	copyWin32ToGo(buffer, locked)
	_, _, _ = procGlobalUnlock.Call(handle)
	length := len(buffer)
	for i, unit := range buffer {
		if unit == 0 {
			length = i
			break
		}
	}
	return windows.UTF16ToString(buffer[:length]), nil
}

func copyGoToWin32(destination uintptr, source []uint16) {
	_, _, _ = procRtlMoveMemory.Call(
		destination,
		uintptr(unsafe.Pointer(&source[0])),
		uintptr(len(source))*unsafe.Sizeof(source[0]),
	)
	runtime.KeepAlive(source)
}

func copyWin32ToGo(destination []uint16, source uintptr) {
	_, _, _ = procRtlMoveMemory.Call(
		uintptr(unsafe.Pointer(&destination[0])),
		source,
		uintptr(len(destination))*unsafe.Sizeof(destination[0]),
	)
	runtime.KeepAlive(destination)
}

func openClipboard(ctx context.Context) error {
	owner, err := openClipboardOwner()
	if err != nil {
		return err
	}
	for attempt := 0; attempt < clipboardOpenAttempts; attempt++ {
		if result, _, _ := procOpenClipboard.Call(owner); result != 0 {
			return nil
		}
		if attempt == clipboardOpenAttempts-1 {
			break
		}
		if err := waitContext(ctx, clipboardOpenRetryDelay); err != nil {
			return err
		}
	}
	return errClipboardUnavailable
}

func openClipboardOwner() (uintptr, error) {
	owner := uintptr(windows.GetDesktopWindow())
	if owner == 0 {
		return 0, errClipboardUnavailable
	}
	return owner, nil
}

func closeClipboard() {
	_, _, _ = procCloseClipboard.Call()
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type systemLauncher struct{}

func platformLauncher() ApplicationLauncher {
	return systemLauncher{}
}

func (systemLauncher) Launch(ctx context.Context, app string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if app == "settings" {
		return shellOpen(ctx, "ms-settings:")
	}
	path, err := applicationExecutable(app)
	if err != nil {
		return err
	}
	command := exec.CommandContext(context.WithoutCancel(ctx), path)
	if err := command.Start(); err != nil {
		return errLaunchFailed
	}
	_ = command.Process.Release()
	return nil
}

func applicationExecutable(app string) (string, error) {
	switch app {
	case "notepad", "calculator", "paint":
		directory, err := windows.GetSystemDirectory()
		if err != nil {
			return "", errLaunchFailed
		}
		var name string
		switch app {
		case "notepad":
			name = "notepad.exe"
		case "calculator":
			name = "calc.exe"
		case "paint":
			name = "mspaint.exe"
		}
		return filepath.Join(directory, name), nil
	case "explorer":
		directory, err := windows.GetWindowsDirectory()
		if err != nil {
			return "", errLaunchFailed
		}
		return filepath.Join(directory, "explorer.exe"), nil
	default:
		return "", errUnsupportedApplication
	}
}

func shellOpen(ctx context.Context, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return errLaunchFailed
	}
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return errLaunchFailed
	}
	if err := windows.ShellExecute(
		0,
		verb,
		file,
		nil,
		nil,
		windows.SW_SHOWNORMAL,
	); err != nil {
		return errLaunchFailed
	}
	return nil
}

type systemProbe struct{}

func platformProbe() SystemProbe {
	return systemProbe{}
}

func (systemProbe) Info(ctx context.Context) (SystemInfo, error) {
	if err := ctx.Err(); err != nil {
		return SystemInfo{}, err
	}
	info := SystemInfo{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(),
	}
	if version := windows.RtlGetVersion(); version != nil {
		info.OSVersion = fmt.Sprintf(
			"%d.%d.%d",
			version.MajorVersion,
			version.MinorVersion,
			version.BuildNumber,
		)
	}
	if total := totalPhysicalMemory(); total > 0 {
		info.TotalMemoryBytes = total
	}
	return info, nil
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func totalPhysicalMemory() uint64 {
	var status memoryStatusEx
	status.Length = uint32(unsafe.Sizeof(status))
	result, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	if result == 0 {
		return 0
	}
	return status.TotalPhys
}
