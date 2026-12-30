package nativetools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/tools"
)

type fakeClipboard struct {
	readText string
	readErr  error
	reads    int
	writes   []string
	writeErr error
}

func (f *fakeClipboard) ReadText(context.Context) (string, error) {
	f.reads++
	return f.readText, f.readErr
}

func (f *fakeClipboard) WriteText(_ context.Context, text string) error {
	f.writes = append(f.writes, text)
	return f.writeErr
}

type fakeLauncher struct {
	launched []string
	err      error
}

func (f *fakeLauncher) Launch(_ context.Context, app string) error {
	f.launched = append(f.launched, app)
	return f.err
}

type fakeProbe struct {
	info SystemInfo
	err  error
}

func (f fakeProbe) Info(context.Context) (SystemInfo, error) {
	return f.info, f.err
}

func testRegistry(t *testing.T, opts ...Option) tools.Registry[any] {
	t.Helper()
	return tools.NewRegistry(Tools[any](opts...)...)
}

func executeTool(
	t *testing.T,
	registry tools.Registry[any],
	name string,
	args string,
) tools.Result[any] {
	t.Helper()
	return tools.Execute(
		context.Background(),
		registry,
		tools.Call{ID: "call_1", Name: name, Arguments: args},
	)
}

func directExecuteTool(
	t *testing.T,
	registry tools.Registry[any],
	name string,
	args string,
) tools.Result[any] {
	t.Helper()
	tool, ok := registry.Lookup(name)
	require.True(t, ok)
	result, err := tool.Execute(
		context.Background(),
		tools.Call{ID: "call_1", Name: name, Arguments: args},
	)
	require.NoError(t, err)
	return result
}

func decodeJSON[T any](t *testing.T, content string) T {
	t.Helper()
	var value T
	require.NoError(t, json.Unmarshal([]byte(content), &value))
	return value
}

func decodeToolError(t *testing.T, result tools.Result[any]) string {
	t.Helper()
	require.True(t, result.IsError)
	return decodeJSON[struct {
		Error string `json:"error"`
	}](t, result.Content).Error
}

func TestToolsDefinitions(t *testing.T) {
	registry := testRegistry(
		t,
		WithWorkspace(t.TempDir()),
		WithClipboard(&fakeClipboard{}),
		WithLauncher(&fakeLauncher{}),
		WithSystemProbe(fakeProbe{}),
		WithClock(func() time.Time { return time.Unix(0, 0).UTC() }),
	)
	definitions := registry.Definitions()
	names := make([]string, 0, len(definitions))
	for _, definition := range definitions {
		names = append(names, definition.Name)
		require.NotEmpty(t, definition.Description)
		require.True(t, json.Valid(definition.Parameters))
		require.NotNil(t, definition.Metadata)
		require.Equal(t, "native", definition.Metadata.Kind)
		require.NotEmpty(t, definition.Metadata.Label)
		require.Equal(t, "Lily", definition.Metadata.Group)
		require.Empty(t, definition.Binding)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(definition.Parameters, &schema))
		require.Equal(t, "object", schema["type"])
		require.Equal(t, false, schema["additionalProperties"])
	}
	require.Equal(t, []string{
		"datetime",
		"read_file",
		"list_directory",
		"open_application",
		"clipboard",
		"system_info",
	}, names)

	tool, ok := registry.Lookup("open_application")
	require.True(t, ok)
	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	require.NoError(
		t,
		json.Unmarshal(tool.Definition().Parameters, &schema),
	)
	require.Equal(t, supportedApplications, schema.Properties["app"].Enum)
}

func TestDatetimeTool(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*60*60)
	fixed := time.Date(2026, time.December, 30, 14, 5, 6, 0, zone)
	registry := testRegistry(t, WithClock(func() time.Time { return fixed }))

	result := executeTool(t, registry, "datetime", `{}`)
	require.False(t, result.IsError)
	got := decodeJSON[datetimeResult](t, result.Content)
	require.Equal(t, "2026-12-30T14:05:06+03:00", got.Local)
	require.Equal(t, "2026-12-30T11:05:06Z", got.UTC)
	require.Equal(t, "UTC+3", got.Timezone)
	require.Equal(t, "Wednesday", got.Weekday)
	require.Equal(t, fixed.Unix(), got.Unix)
}

func TestToolsRejectMalformedArgumentsDirectly(t *testing.T) {
	registry := testRegistry(
		t,
		WithWorkspace(t.TempDir()),
		WithClipboard(&fakeClipboard{}),
		WithLauncher(&fakeLauncher{}),
		WithSystemProbe(fakeProbe{}),
	)
	tests := []struct {
		name string
		tool string
		args string
	}{
		{name: "datetime array", tool: "datetime", args: `[]`},
		{name: "datetime null", tool: "datetime", args: `null`},
		{name: "datetime unknown field", tool: "datetime", args: `{"zone":"UTC"}`},
		{name: "datetime trailing data", tool: "datetime", args: `{} {}`},
		{name: "datetime oversized", tool: "datetime", args: strings.Repeat(" ", maxArgumentsBytes+1) + `{}`},
		{name: "read_file wrong type", tool: "read_file", args: `{"path":5}`},
		{name: "read_file unknown field", tool: "read_file", args: `{"path":"a.txt","extra":1}`},
		{name: "list_directory wrong type", tool: "list_directory", args: `{"path":false}`},
		{name: "open_application extra field", tool: "open_application", args: `{"app":"notepad","args":"/x"}`},
		{name: "clipboard unknown field", tool: "clipboard", args: `{"action":"read","extra":true}`},
		{name: "system_info unknown field", tool: "system_info", args: `{"hostname":"x"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := directExecuteTool(t, registry, tc.tool, tc.args)
			require.True(t, result.IsError)
			require.Equal(t, errInvalidArguments.Error(), decodeToolError(t, result))
		})
	}
}

func TestToolsHonorCancelledContext(t *testing.T) {
	registry := testRegistry(
		t,
		WithWorkspace(t.TempDir()),
		WithClipboard(&fakeClipboard{}),
		WithLauncher(&fakeLauncher{}),
		WithSystemProbe(fakeProbe{}),
	)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := tools.Execute(
		ctx,
		registry,
		tools.Call{Name: "datetime", Arguments: `{}`},
	)
	require.True(t, result.IsError)
	require.Equal(t, errOperationCancelled.Error(), decodeToolError(t, result))
}

func TestNormalizeWorkspacePath(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{name: "simple file", input: "notes.txt", want: "notes.txt"},
		{name: "nested", input: "folder/notes.txt", want: filepath.Join("folder", "notes.txt")},
		{name: "empty", input: "", wantErr: errInvalidPath},
		{name: "too long", input: strings.Repeat("a", maxPathLength+1), wantErr: errInvalidPath},
		{name: "nul", input: "a\x00b", wantErr: errInvalidPath},
		{name: "newline", input: "a\nb", wantErr: errInvalidPath},
		{name: "colon", input: "a:b", wantErr: errInvalidPath},
		{name: "drive absolute", input: `C:\Windows\win.ini`, wantErr: errInvalidPath},
		{name: "rooted slash", input: "/etc/passwd", wantErr: errPathOutsideWorkspace},
		{name: "rooted backslash", input: `\Windows\win.ini`, wantErr: errPathOutsideWorkspace},
		{name: "parent", input: "../outside.txt", wantErr: errPathOutsideWorkspace},
		{name: "nested parent", input: "a/../../outside.txt", wantErr: errPathOutsideWorkspace},
		{name: "windows parent", input: `..\outside.txt`, wantErr: errPathOutsideWorkspace},
		{name: "env", input: ".env", wantErr: errSecretExcluded},
		{name: "nested secret", input: "folder/credentials.json", wantErr: errSecretExcluded},
		{name: "key", input: "folder/private.KEY", wantErr: errSecretExcluded},
		{name: "sensitive dir", input: ".ssh/id_rsa", wantErr: errSecretExcluded},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeWorkspacePath(tc.input)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestExcludedNames(t *testing.T) {
	tests := []struct {
		name     string
		excluded bool
	}{
		{name: ".env", excluded: true},
		{name: ".ENV.local", excluded: true},
		{name: ".envrc", excluded: true},
		{name: "server.pem", excluded: true},
		{name: "private.key", excluded: true},
		{name: "bundle.p12", excluded: true},
		{name: "cert.pfx", excluded: true},
		{name: "token.secret", excluded: true},
		{name: "my-credentials.json", excluded: true},
		{name: "ID_RSA", excluded: true},
		{name: "id_ed25519.pub", excluded: true},
		{name: "server.pem.", excluded: true},
		{name: ".ssh", excluded: true},
		{name: ".git", excluded: true},
		{name: "notes.txt", excluded: false},
		{name: "environment.txt", excluded: false},
		{name: "keyboard.txt", excluded: false},
		{name: "readme.md", excluded: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.excluded, isExcludedName(tc.name))
		})
	}
}

func TestReadFileTool(t *testing.T) {
	parent := t.TempDir()
	workspace := filepath.Join(parent, "workspace")
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, "sub"), 0o700))
	writeTestFile(t, workspace, "notes.txt", "hello\nworld")
	writeTestFile(t, workspace, "sub/inner.txt", "inner")
	writeTestFile(t, workspace, "binary.dat", "\x00\x01")
	writeTestFile(t, workspace, "invalid.txt", "\xff\xfe")
	writeTestFile(t, workspace, "large.txt", strings.Repeat("a", maxReadFileBytes+10))
	writeTestFile(t, parent, "outside.txt", "outside")
	secretFiles := []string{
		".env",
		".env.local",
		"server.pem",
		"private.key",
		"cert.p12",
		"bundle.pfx",
		"api.secret",
		"credentials.json",
		"id_rsa",
		"id_ed25519",
	}
	for _, name := range secretFiles {
		writeTestFile(t, workspace, name, "secret")
	}
	registry := testRegistry(t, WithWorkspace(workspace))

	t.Run("reads nested text file", func(t *testing.T) {
		result := executeTool(t, registry, "read_file", `{"path":"sub/inner.txt"}`)
		require.False(t, result.IsError)
		got := decodeJSON[readFileResult](t, result.Content)
		require.Equal(t, "sub/inner.txt", got.Path)
		require.Equal(t, "inner", got.Content)
		require.Equal(t, 5, got.Bytes)
		require.False(t, got.Truncated)
	})

	t.Run("truncates large file", func(t *testing.T) {
		result := executeTool(t, registry, "read_file", `{"path":"large.txt"}`)
		require.False(t, result.IsError)
		got := decodeJSON[readFileResult](t, result.Content)
		require.True(t, got.Truncated)
		require.Equal(t, maxReadFileBytes, got.Bytes)
		require.Len(t, got.Content, maxReadFileBytes)
	})

	t.Run("truncates without splitting a UTF-8 rune", func(t *testing.T) {
		// 2-byte runes make the cap fall in the middle of a rune.
		content := strings.Repeat("é", maxReadFileBytes/2+2)
		writeTestFile(t, workspace, "unicode.txt", content)
		result := executeTool(t, registry, "read_file", `{"path":"unicode.txt"}`)
		require.False(t, result.IsError)
		got := decodeJSON[readFileResult](t, result.Content)
		require.True(t, got.Truncated)
		require.True(t, utf8.ValidString(got.Content))
		require.LessOrEqual(t, got.Bytes, maxReadFileBytes)
		require.True(t, strings.HasPrefix(content, got.Content))
	})

	errorTests := []struct {
		name    string
		args    string
		wantErr string
	}{
		{name: "empty path", args: `{"path":""}`, wantErr: errInvalidPath.Error()},
		{name: "dot", args: `{"path":"."}`, wantErr: errPathNotFile.Error()},
		{name: "directory", args: `{"path":"sub"}`, wantErr: errPathNotFile.Error()},
		{name: "missing", args: `{"path":"missing.txt"}`, wantErr: errPathNotFound.Error()},
		{name: "binary", args: `{"path":"binary.dat"}`, wantErr: errNotText.Error()},
		{name: "invalid UTF-8", args: `{"path":"invalid.txt"}`, wantErr: errNotText.Error()},
		{name: "parent", args: `{"path":"../outside.txt"}`, wantErr: errPathOutsideWorkspace.Error()},
		{name: "windows parent", args: `{"path":"..\\outside.txt"}`, wantErr: errPathOutsideWorkspace.Error()},
		{name: "nested parent", args: `{"path":"sub/../../outside.txt"}`, wantErr: errPathOutsideWorkspace.Error()},
		{name: "colon", args: `{"path":"C:/Windows/win.ini"}`, wantErr: errInvalidPath.Error()},
	}
	for _, name := range secretFiles {
		errorTests = append(errorTests, struct {
			name    string
			args    string
			wantErr string
		}{
			name:    "secret " + name,
			args:    `{"path":"` + name + `"}`,
			wantErr: errSecretExcluded.Error(),
		})
	}
	for _, tc := range errorTests {
		t.Run(tc.name, func(t *testing.T) {
			result := executeTool(t, registry, "read_file", tc.args)
			require.True(t, result.IsError)
			require.Equal(t, tc.wantErr, decodeToolError(t, result))
		})
	}

	t.Run("absolute path rejected", func(t *testing.T) {
		result := executeTool(
			t,
			registry,
			"read_file",
			`{"path":"`+strings.ReplaceAll(filepath.Join(parent, "outside.txt"), `\`, `\\`)+`"}`,
		)
		require.True(t, result.IsError)
	})

	t.Run("empty workspace unavailable", func(t *testing.T) {
		disabled := testRegistry(t, WithWorkspace(""))
		result := executeTool(t, disabled, "read_file", `{"path":"notes.txt"}`)
		require.True(t, result.IsError)
		require.Equal(t, errWorkspaceUnavailable.Error(), decodeToolError(t, result))
	})

	t.Run("symlink escape and secret target rejected", func(t *testing.T) {
		outsideLink := filepath.Join(workspace, "link-outside.txt")
		if err := os.Symlink(filepath.Join(parent, "outside.txt"), outsideLink); err != nil {
			t.Skip("symlinks are unavailable in this environment")
		}
		secretLink := filepath.Join(workspace, "link-secret.txt")
		require.NoError(t, os.Symlink(filepath.Join(workspace, ".env"), secretLink))
		for _, path := range []string{"link-outside.txt", "link-secret.txt"} {
			result := executeTool(t, registry, "read_file", `{"path":"`+path+`"}`)
			require.True(t, result.IsError)
		}
	})
}

func TestListDirectoryTool(t *testing.T) {
	workspace := t.TempDir()
	writeTestFile(t, workspace, "beta.txt", "b")
	writeTestFile(t, workspace, "alpha.txt", "alpha")
	writeTestFile(t, workspace, "folder/note.txt", "note")
	writeTestFile(t, workspace, ".env", "secret")
	writeTestFile(t, workspace, "server.pem", "secret")
	writeTestFile(t, workspace, "sub/credentials.json", "secret")
	writeTestFile(t, workspace, "sub/readme.md", "readme")
	writeTestFile(t, workspace, ".git/config", "secret")
	registry := testRegistry(t, WithWorkspace(workspace))

	t.Run("lists root sorted and excludes secrets", func(t *testing.T) {
		result := executeTool(t, registry, "list_directory", `{}`)
		require.False(t, result.IsError)
		got := decodeJSON[listDirectoryResult](t, result.Content)
		require.Equal(t, ".", got.Path)
		require.False(t, got.Truncated)
		require.Equal(t, []listDirectoryEntry{
			{Name: "alpha.txt", Kind: "file", Size: 5},
			{Name: "beta.txt", Kind: "file", Size: 1},
			{Name: "folder", Kind: "directory"},
			{Name: "sub", Kind: "directory"},
		}, got.Entries)
	})

	t.Run("lists subdirectory", func(t *testing.T) {
		result := executeTool(t, registry, "list_directory", `{"path":"sub"}`)
		require.False(t, result.IsError)
		got := decodeJSON[listDirectoryResult](t, result.Content)
		require.Equal(t, "sub", got.Path)
		require.Equal(t, []listDirectoryEntry{
			{Name: "readme.md", Kind: "file", Size: 6},
		}, got.Entries)
	})

	t.Run("rejects file and traversal", func(t *testing.T) {
		result := executeTool(t, registry, "list_directory", `{"path":"alpha.txt"}`)
		require.True(t, result.IsError)
		require.Equal(t, errPathNotDirectory.Error(), decodeToolError(t, result))

		result = executeTool(t, registry, "list_directory", `{"path":"../"}`)
		require.True(t, result.IsError)
		require.Equal(t, errPathOutsideWorkspace.Error(), decodeToolError(t, result))

		result = executeTool(t, registry, "list_directory", `{"path":"missing"}`)
		require.True(t, result.IsError)
		require.Equal(t, errPathNotFound.Error(), decodeToolError(t, result))
	})

	t.Run("caps entry count", func(t *testing.T) {
		many := t.TempDir()
		for i := 0; i < maxListEntries+5; i++ {
			writeTestFile(t, many, "file_"+threeDigits(i)+".txt", "x")
		}
		limited := testRegistry(t, WithWorkspace(many))
		result := executeTool(t, limited, "list_directory", `{"path":"."}`)
		require.False(t, result.IsError)
		got := decodeJSON[listDirectoryResult](t, result.Content)
		require.True(t, got.Truncated)
		require.Len(t, got.Entries, maxListEntries)
		require.Equal(t, "file_000.txt", got.Entries[0].Name)
	})

	t.Run("empty workspace unavailable", func(t *testing.T) {
		disabled := testRegistry(t, WithWorkspace(""))
		result := executeTool(t, disabled, "list_directory", `{}`)
		require.True(t, result.IsError)
		require.Equal(t, errWorkspaceUnavailable.Error(), decodeToolError(t, result))
	})
}

func TestOpenApplicationTool(t *testing.T) {
	t.Run("launches supported applications", func(t *testing.T) {
		for _, app := range supportedApplications {
			t.Run(app, func(t *testing.T) {
				launcher := &fakeLauncher{}
				registry := testRegistry(t, WithLauncher(launcher))
				result := executeTool(t, registry, "open_application", `{"app":"`+app+`"}`)
				require.False(t, result.IsError)
				got := decodeJSON[applicationResult](t, result.Content)
				require.Equal(t, applicationResult{App: app, Launched: true}, got)
				require.Equal(t, []string{app}, launcher.launched)
			})
		}
	})

	t.Run("rejects unknown applications without launching", func(t *testing.T) {
		for _, args := range []string{
			`{"app":"cmd"}`,
			`{"app":"notepad.exe"}`,
			`{"app":""}`,
			`{}`,
		} {
			launcher := &fakeLauncher{}
			registry := testRegistry(t, WithLauncher(launcher))
			result := executeTool(t, registry, "open_application", args)
			require.True(t, result.IsError, args)
			require.Equal(t, errUnsupportedApplication.Error(), decodeToolError(t, result))
			require.Empty(t, launcher.launched)
		}
	})

	t.Run("maps launcher failure", func(t *testing.T) {
		launcher := &fakeLauncher{err: errLaunchFailed}
		registry := testRegistry(t, WithLauncher(launcher))
		result := executeTool(t, registry, "open_application", `{"app":"notepad"}`)
		require.True(t, result.IsError)
		require.Equal(t, errLaunchFailed.Error(), decodeToolError(t, result))
	})

	if runtime.GOOS != "windows" {
		t.Run("default launcher is unavailable off Windows", func(t *testing.T) {
			registry := testRegistry(t)
			result := executeTool(t, registry, "open_application", `{"app":"notepad"}`)
			require.True(t, result.IsError)
		})
	}
}

func TestClipboardTool(t *testing.T) {
	t.Run("reads text", func(t *testing.T) {
		clipboard := &fakeClipboard{readText: "hello"}
		registry := testRegistry(t, WithClipboard(clipboard))
		result := executeTool(t, registry, "clipboard", `{"action":"read"}`)
		require.False(t, result.IsError)
		got := decodeJSON[clipboardReadResult](t, result.Content)
		require.Equal(t, clipboardReadResult{
			Action: "read", Text: "hello", Bytes: 5, Truncated: false,
		}, got)
		require.Equal(t, 1, clipboard.reads)
		require.Empty(t, clipboard.writes)
	})

	t.Run("truncates large read on a rune boundary", func(t *testing.T) {
		text := strings.Repeat("é", maxClipboardReadBytes)
		clipboard := &fakeClipboard{readText: text}
		registry := testRegistry(t, WithClipboard(clipboard))
		result := executeTool(t, registry, "clipboard", `{"action":"read"}`)
		require.False(t, result.IsError)
		got := decodeJSON[clipboardReadResult](t, result.Content)
		require.True(t, got.Truncated)
		require.LessOrEqual(t, got.Bytes, maxClipboardReadBytes)
		require.True(t, utf8.ValidString(got.Text))
		require.True(t, strings.HasPrefix(text, got.Text))
	})

	t.Run("writes text", func(t *testing.T) {
		clipboard := &fakeClipboard{}
		registry := testRegistry(t, WithClipboard(clipboard))
		result := executeTool(t, registry, "clipboard", `{"action":"write","text":"copy\nme"}`)
		require.False(t, result.IsError)
		got := decodeJSON[clipboardWriteResult](t, result.Content)
		require.Equal(t, clipboardWriteResult{
			Action: "write", Bytes: 7, Written: true,
		}, got)
		require.Equal(t, []string{"copy\nme"}, clipboard.writes)
		require.Zero(t, clipboard.reads)
	})

	t.Run("rejects invalid operations without touching clipboard", func(t *testing.T) {
		tests := []struct {
			name    string
			args    string
			wantErr string
		}{
			{name: "read with text", args: `{"action":"read","text":"x"}`, wantErr: errClipboardTextUnexpected.Error()},
			{name: "write missing text", args: `{"action":"write"}`, wantErr: errClipboardTextRequired.Error()},
			{name: "write null text", args: `{"action":"write","text":null}`, wantErr: errClipboardTextRequired.Error()},
			{name: "write empty text", args: `{"action":"write","text":""}`, wantErr: errClipboardTextRequired.Error()},
			{name: "write too large", args: `{"action":"write","text":"` + strings.Repeat("a", maxClipboardWriteBytes+1) + `"}`, wantErr: errClipboardTextTooLarge.Error()},
			{name: "write NUL", args: `{"action":"write","text":"a\u0000b"}`, wantErr: errInvalidArguments.Error()},
			{name: "unknown action", args: `{"action":"clear"}`, wantErr: errClipboardInvalidAction.Error()},
			{name: "missing action", args: `{}`, wantErr: errClipboardInvalidAction.Error()},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				clipboard := &fakeClipboard{}
				registry := testRegistry(t, WithClipboard(clipboard))
				result := executeTool(t, registry, "clipboard", tc.args)
				require.True(t, result.IsError)
				require.Equal(t, tc.wantErr, decodeToolError(t, result))
				require.Zero(t, clipboard.reads)
				require.Empty(t, clipboard.writes)
			})
		}
	})

	t.Run("maps clipboard failures", func(t *testing.T) {
		clipboard := &fakeClipboard{readErr: errClipboardUnavailable}
		registry := testRegistry(t, WithClipboard(clipboard))
		result := executeTool(t, registry, "clipboard", `{"action":"read"}`)
		require.True(t, result.IsError)
		require.Equal(t, errClipboardUnavailable.Error(), decodeToolError(t, result))

		clipboard = &fakeClipboard{writeErr: errClipboardUnavailable}
		registry = testRegistry(t, WithClipboard(clipboard))
		result = executeTool(t, registry, "clipboard", `{"action":"write","text":"x"}`)
		require.True(t, result.IsError)
		require.Equal(t, errClipboardUnavailable.Error(), decodeToolError(t, result))
	})

	if runtime.GOOS != "windows" {
		t.Run("default clipboard is unavailable off Windows", func(t *testing.T) {
			registry := testRegistry(t)
			result := executeTool(t, registry, "clipboard", `{"action":"read"}`)
			require.True(t, result.IsError)
		})
	}
}

func TestSystemInfoTool(t *testing.T) {
	info := SystemInfo{
		OS:               "windows",
		Arch:             "amd64",
		CPUs:             8,
		OSVersion:        "10.0.26100",
		TotalMemoryBytes: 16 * 1024 * 1024 * 1024,
	}
	registry := testRegistry(t, WithSystemProbe(fakeProbe{info: info}))
	result := executeTool(t, registry, "system_info", `{}`)
	require.False(t, result.IsError)
	require.Equal(t, info, decodeJSON[SystemInfo](t, result.Content))

	raw := decodeJSON[map[string]any](t, result.Content)
	require.NotContains(t, raw, "hostname")
	require.NotContains(t, raw, "username")
	require.NotContains(t, raw, "home")

	failing := testRegistry(t, WithSystemProbe(fakeProbe{err: errSystemInfoFailed}))
	result = executeTool(t, failing, "system_info", `{}`)
	require.True(t, result.IsError)
	require.Equal(t, errSystemInfoFailed.Error(), decodeToolError(t, result))
}

func writeTestFile(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func threeDigits(value int) string {
	return string([]byte{
		byte('0' + value/100),
		byte('0' + (value/10)%10),
		byte('0' + value%10),
	})
}
