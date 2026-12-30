package nativetools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/lynvael/Lily/internal/tools"
)

const (
	maxListEntries = 200
	maxListScan    = 1000
)

type listDirectoryTool struct {
	workspace string
}

func newListDirectoryTool(workspace string) *listDirectoryTool {
	return &listDirectoryTool{workspace: workspace}
}

func (t *listDirectoryTool) definition() tools.Definition {
	return tools.Definition{
		Name: "list_directory",
		Description: "List files and folders inside Lily's workspace without recursion. Paths are " +
			"relative to the workspace root; secret-like entries are excluded and results are " +
			"limited to 200 entries.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string",` +
			`"minLength":1,"maxLength":512,"description":"Workspace-relative directory path; defaults to the root"}},` +
			`"additionalProperties":false}`),
		Metadata: nativeMetadata("List directory", "folder"),
	}
}

type listDirectoryArguments struct {
	Path *string `json:"path"`
}

type listDirectoryEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Size int64  `json:"size,omitempty"`
}

type listDirectoryResult struct {
	Path      string               `json:"path"`
	Entries   []listDirectoryEntry `json:"entries"`
	Truncated bool                 `json:"truncated"`
}

func (t *listDirectoryTool) execute(ctx context.Context, raw string) (any, error) {
	var args listDirectoryArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	requested := "."
	if args.Path != nil {
		requested = *args.Path
	}
	clean, err := normalizeWorkspacePath(requested)
	if err != nil {
		return nil, err
	}
	root, err := openWorkspaceRoot(t.workspace)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	info, err := root.Lstat(clean)
	if err != nil {
		return nil, mapListError(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, errPathNotDirectory
	}
	dir, err := root.Open(clean)
	if err != nil {
		return nil, mapListError(err)
	}
	defer func() { _ = dir.Close() }()

	rawEntries, err := dir.ReadDir(maxListScan)
	if err != nil && !errors.Is(err, io.EOF) {
		if ctx.Err() != nil {
			return nil, errOperationCancelled
		}
		return nil, mapListError(err)
	}
	truncated := len(rawEntries) == maxListScan && err == nil
	sort.Slice(rawEntries, func(i, j int) bool {
		return rawEntries[i].Name() < rawEntries[j].Name()
	})
	entries := make([]listDirectoryEntry, 0, min(len(rawEntries), maxListEntries))
	for _, entry := range rawEntries {
		if isExcludedName(entry.Name()) {
			continue
		}
		if len(entries) == maxListEntries {
			truncated = true
			break
		}
		kind, size, ok := describeDirectoryEntry(entry)
		if !ok {
			continue
		}
		entries = append(entries, listDirectoryEntry{
			Name: entry.Name(),
			Kind: kind,
			Size: size,
		})
	}
	return listDirectoryResult{
		Path:      filepath.ToSlash(clean),
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

func describeDirectoryEntry(entry fs.DirEntry) (string, int64, bool) {
	if entry.Type()&os.ModeSymlink != 0 {
		return "symlink", 0, true
	}
	if entry.IsDir() {
		return "directory", 0, true
	}
	info, err := entry.Info()
	if err != nil {
		return "", 0, false
	}
	switch {
	case info.IsDir():
		return "directory", 0, true
	case info.Mode().IsRegular():
		return "file", info.Size(), true
	default:
		return "other", 0, true
	}
}
