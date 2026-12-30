// Package nativetools implements Lily's built-in desktop tools: local time,
// bounded workspace file access, allowlisted application launching, plain-text
// clipboard access and safe system information. Platform-specific behavior is
// isolated in build-tagged files.
package nativetools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/tools"
)

const maxArgumentsBytes = 128 * 1024

var (
	errInvalidArguments        = errors.New("invalid arguments")
	errInvalidPath             = errors.New("invalid path")
	errPathOutsideWorkspace    = errors.New("path is outside the workspace")
	errSecretExcluded          = errors.New("path is not accessible")
	errWorkspaceUnavailable    = errors.New("workspace is unavailable")
	errPathNotFound            = errors.New("path not found")
	errAccessDenied            = errors.New("access denied")
	errPathNotFile             = errors.New("path is not a regular file")
	errPathNotDirectory        = errors.New("path is not a directory")
	errNotText                 = errors.New("file is not UTF-8 text")
	errReadFailed              = errors.New("could not read file")
	errListFailed              = errors.New("could not list directory")
	errClipboardUnavailable    = errors.New("clipboard is unavailable")
	errClipboardTextTooLarge   = errors.New("text is too large")
	errClipboardTextRequired   = errors.New("text is required")
	errClipboardTextUnexpected = errors.New("text is only valid for write")
	errClipboardInvalidAction  = errors.New("action must be read or write")
	errUnsupportedApplication  = errors.New("unsupported application")
	errToolUnavailable         = errors.New("tool is not available")
	errLaunchFailed            = errors.New("could not open application")
	errSystemInfoFailed        = errors.New("could not read system information")
	errOperationCancelled      = errors.New("operation cancelled")
)

// Clipboard reads and writes plain text in the system clipboard.
type Clipboard interface {
	ReadText(ctx context.Context) (string, error)
	WriteText(ctx context.Context, text string) error
}

// ApplicationLauncher opens an allowlisted application by its fixed id.
type ApplicationLauncher interface {
	Launch(ctx context.Context, app string) error
}

// SystemProbe reports non-sensitive system facts.
type SystemProbe interface {
	Info(ctx context.Context) (SystemInfo, error)
}

// SystemInfo is the safe subset of system facts exposed to the model.
type SystemInfo struct {
	OS               string `json:"os"`
	Arch             string `json:"arch"`
	CPUs             int    `json:"cpus"`
	OSVersion        string `json:"os_version,omitempty"`
	TotalMemoryBytes uint64 `json:"total_memory_bytes,omitempty"`
}

type options struct {
	clock     func() time.Time
	workspace string
	clipboard Clipboard
	launcher  ApplicationLauncher
	probe     SystemProbe
}

// Option configures the built-in tools. Production callers normally only set
// WithWorkspace; tests replace platform side effects with fakes.
type Option func(*options)

// WithClock overrides the clock used by the datetime tool.
func WithClock(clock func() time.Time) Option {
	return func(o *options) {
		if clock != nil {
			o.clock = clock
		}
	}
}

// WithWorkspace sets the only directory that read_file and list_directory may
// access. An empty root leaves those tools unavailable.
func WithWorkspace(root string) Option {
	return func(o *options) {
		o.workspace = root
	}
}

// WithClipboard replaces the platform clipboard implementation.
func WithClipboard(clipboard Clipboard) Option {
	return func(o *options) {
		if clipboard != nil {
			o.clipboard = clipboard
		}
	}
}

// WithLauncher replaces the platform application launcher.
func WithLauncher(launcher ApplicationLauncher) Option {
	return func(o *options) {
		if launcher != nil {
			o.launcher = launcher
		}
	}
}

// WithSystemProbe replaces the platform system information probe.
func WithSystemProbe(probe SystemProbe) Option {
	return func(o *options) {
		if probe != nil {
			o.probe = probe
		}
	}
}

func newOptions(opts ...Option) options {
	o := options{
		clock:     time.Now,
		clipboard: platformClipboard(),
		launcher:  platformLauncher(),
		probe:     platformProbe(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}

// Tools returns the native Lily tool set bound to one registry.
func Tools[Event any](opts ...Option) []tools.Tool[Event] {
	o := newOptions(opts...)
	return []tools.Tool[Event]{
		newNativeTool[Event](newDatetimeTool(o.clock)),
		newNativeTool[Event](newReadFileTool(o.workspace)),
		newNativeTool[Event](newListDirectoryTool(o.workspace)),
		newNativeTool[Event](newOpenApplicationTool(o.launcher)),
		newNativeTool[Event](newClipboardTool(o.clipboard)),
		newNativeTool[Event](newSystemInfoTool(o.probe)),
	}
}

type nativeHandler interface {
	definition() tools.Definition
	execute(ctx context.Context, arguments string) (any, error)
}

type nativeTool[Event any] struct {
	handler nativeHandler
}

var _ tools.Tool[any] = (*nativeTool[any])(nil)

func newNativeTool[Event any](handler nativeHandler) *nativeTool[Event] {
	return &nativeTool[Event]{handler: handler}
}

func (t *nativeTool[Event]) Definition() tools.Definition {
	return t.handler.definition()
}

func (t *nativeTool[Event]) Execute(
	ctx context.Context,
	call tools.Call,
) (tools.Result[Event], error) {
	if call.Name != t.handler.definition().Name {
		return errorResult[Event](errToolUnavailable.Error()), nil
	}
	select {
	case <-ctx.Done():
		return errorResult[Event](errOperationCancelled.Error()), nil
	default:
	}
	output, handleErr := t.handler.execute(ctx, call.Arguments)
	if handleErr == nil {
		content, isError := encodeOutput(output)
		return tools.Result[Event]{Content: content, IsError: isError}, nil
	}
	return errorResult[Event](handleErr.Error()), nil
}

func encodeOutput(output any) (string, bool) {
	payload, err := json.Marshal(output)
	if err != nil {
		return `{"error":"operation failed"}`, true
	}
	return string(payload), false
}

func errorResult[Event any](message string) tools.Result[Event] {
	payload, err := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	if err != nil {
		return tools.Result[Event]{Content: `{"error":"operation failed"}`, IsError: true}
	}
	return tools.Result[Event]{Content: string(payload), IsError: true}
}

func decodeArguments(raw string, dest any) error {
	if len(raw) > maxArgumentsBytes {
		return errInvalidArguments
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed[0] != '{' {
		return errInvalidArguments
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return errInvalidArguments
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errInvalidArguments
	}
	return nil
}

func cancelled(ctx context.Context, err error) bool {
	return ctx.Err() != nil ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded)
}

func nativeMetadata(label, icon string) *tools.SemanticMetadata {
	return &tools.SemanticMetadata{
		Kind:  "native",
		Label: label,
		Icon:  icon,
		Group: "Lily",
	}
}

func trimPartialUTF8Tail(data []byte) []byte {
	for cut := 0; cut < utf8.UTFMax && cut < len(data); cut++ {
		candidate := data[:len(data)-cut]
		if utf8.Valid(candidate) {
			return candidate
		}
	}
	return data
}
