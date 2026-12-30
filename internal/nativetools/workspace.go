package nativetools

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const maxPathLength = 512

func openWorkspaceRoot(workspace string) (*os.Root, error) {
	if strings.TrimSpace(workspace) == "" {
		return nil, errWorkspaceUnavailable
	}
	absolute, err := filepath.Abs(workspace)
	if err != nil {
		return nil, errWorkspaceUnavailable
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, errWorkspaceUnavailable
	}
	return root, nil
}

// normalizeWorkspacePath rejects absolute paths, traversal, alternate data
// streams and secret-like names before the path reaches os.Root containment.
func normalizeWorkspacePath(raw string) (string, error) {
	if raw == "" || len(raw) > maxPathLength {
		return "", errInvalidPath
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", errInvalidPath
		}
	}
	if strings.ContainsRune(raw, ':') {
		return "", errInvalidPath
	}
	slashed := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(slashed, "/") {
		return "", errPathOutsideWorkspace
	}
	for _, segment := range strings.Split(slashed, "/") {
		if segment == ".." {
			return "", errPathOutsideWorkspace
		}
		if isExcludedName(segment) {
			return "", errSecretExcluded
		}
	}
	cleaned := filepath.Clean(raw)
	if cleaned == ".." ||
		strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) ||
		filepath.IsAbs(cleaned) ||
		filepath.VolumeName(cleaned) != "" {
		return "", errPathOutsideWorkspace
	}
	return cleaned, nil
}

func isExcludedName(name string) bool {
	lower := strings.ToLower(strings.TrimRight(name, " ."))
	if lower == "" || lower == "." {
		return false
	}
	switch lower {
	case ".ssh", ".gnupg", ".aws", ".azure", ".kube", ".git":
		return true
	}
	if strings.HasPrefix(lower, ".env") {
		return true
	}
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".secret"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	for _, needle := range []string{"credential", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func mapReadError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errPathNotFound
	}
	if errors.Is(err, os.ErrPermission) {
		return errAccessDenied
	}
	return errReadFailed
}

func mapListError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errPathNotFound
	}
	if errors.Is(err, os.ErrPermission) {
		return errAccessDenied
	}
	return errListFailed
}
