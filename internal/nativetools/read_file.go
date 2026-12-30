package nativetools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/lynvael/Lily/internal/tools"
)

const maxReadFileBytes = 64 * 1024

type readFileTool struct {
	workspace string
}

func newReadFileTool(workspace string) *readFileTool {
	return &readFileTool{workspace: workspace}
}

func (t *readFileTool) definition() tools.Definition {
	return tools.Definition{
		Name: "read_file",
		Description: "Read a UTF-8 text file inside Lily's workspace. Paths are relative to the " +
			"workspace root; secret-like files are excluded and content is limited to 64 KiB.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string",` +
			`"minLength":1,"maxLength":512,"description":"Workspace-relative file path"}},` +
			`"required":["path"],"additionalProperties":false}`),
		Metadata: nativeMetadata("Read file", "file-text"),
	}
}

type readFileArguments struct {
	Path string `json:"path"`
}

type readFileResult struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
}

func (t *readFileTool) execute(ctx context.Context, raw string) (any, error) {
	var args readFileArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	clean, err := normalizeWorkspacePath(args.Path)
	if err != nil {
		return nil, err
	}
	if clean == "." {
		return nil, errPathNotFile
	}
	root, err := openWorkspaceRoot(t.workspace)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	info, err := root.Lstat(clean)
	if err != nil {
		return nil, mapReadError(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errPathNotFile
	}
	file, err := root.Open(clean)
	if err != nil {
		return nil, mapReadError(err)
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxReadFileBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, errOperationCancelled
		}
		return nil, errReadFailed
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, errNotText
	}
	truncated := false
	if len(data) > maxReadFileBytes {
		data = data[:maxReadFileBytes]
		truncated = true
	}
	if truncated {
		data = trimPartialUTF8Tail(data)
	}
	if !utf8.Valid(data) {
		return nil, errNotText
	}
	return readFileResult{
		Path:      filepath.ToSlash(clean),
		Content:   string(data),
		Bytes:     len(data),
		Truncated: truncated,
	}, nil
}
