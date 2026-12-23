//go:build windows

package keyring

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/lynvael/Lily/internal/platform/secrets"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

var (
	advapi32        = windows.NewLazySystemDLL("advapi32.dll")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

// credentialW mirrors the Windows CREDENTIALW layout.
type credentialW struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type windowsKeyring struct{}

func newBackend() secrets.Keyring {
	return windowsKeyring{}
}

func (windowsKeyring) Get(ctx context.Context, ref string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := validateRef(ref); err != nil {
		return "", err
	}
	target, err := windows.UTF16PtrFromString(targetName(ref))
	if err != nil {
		return "", fmt.Errorf("%w: target name: %v", secrets.ErrUnavailable, err)
	}
	var credential *credentialW
	result, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&credential)),
	)
	if result == 0 {
		notFound := errors.Is(callErr, windows.ERROR_NOT_FOUND)
		return "", mapReadError(callErr, notFound)
	}
	defer func() {
		_, _, _ = procCredFree.Call(uintptr(unsafe.Pointer(credential)))
	}()

	if credential == nil || credential.CredentialBlob == nil || credential.CredentialBlobSize == 0 {
		return "", fmt.Errorf("%w: %q", secrets.ErrNotFound, ref)
	}
	blob := unsafe.Slice(credential.CredentialBlob, int(credential.CredentialBlobSize))
	return string(blob), nil
}

func (windowsKeyring) Set(ctx context.Context, ref, value string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateRef(ref); err != nil {
		return err
	}
	if err := validateValue(value); err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(targetName(ref))
	if err != nil {
		return fmt.Errorf("%w: target name: %v", secrets.ErrUnavailable, err)
	}
	userName, err := windows.UTF16PtrFromString("Lily")
	if err != nil {
		return fmt.Errorf("%w: user name: %v", secrets.ErrUnavailable, err)
	}
	blob := []byte(value)
	credential := credentialW{
		Type:               credTypeGeneric,
		TargetName:         target,
		UserName:           userName,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
	}
	result, _, callErr := procCredWriteW.Call(uintptr(unsafe.Pointer(&credential)), 0)
	runtime.KeepAlive(blob)
	if result == 0 {
		return fmt.Errorf("%w: write credential %q: %v", secrets.ErrUnavailable, ref, callErr)
	}
	return nil
}

func (windowsKeyring) Delete(ctx context.Context, ref string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateRef(ref); err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(targetName(ref))
	if err != nil {
		return fmt.Errorf("%w: target name: %v", secrets.ErrUnavailable, err)
	}
	result, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
	)
	if result == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil
		}
		return fmt.Errorf("%w: delete credential %q: %v", secrets.ErrUnavailable, ref, callErr)
	}
	return nil
}
