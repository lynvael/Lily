package logging_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNoReservedSlogAttrKeys guards the JSON Lines log format: slog's
// JSONHandler writes built-in time, level and msg fields, and readers rely on
// source as metadata; an attribute with one of those keys would shadow the
// real field when parsed last-wins.
func TestNoReservedSlogAttrKeys(t *testing.T) {
	reserved := map[string]bool{
		"time":   true,
		"level":  true,
		"msg":    true,
		"source": true,
	}

	root := filepath.Join("..", "..", "..")
	var violations []string
	for _, dir := range []string{"internal", "adapters", "cmd"} {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			found, err := reservedKeyViolations(path, reserved)
			if err != nil {
				return err
			}
			violations = append(violations, found...)
			return nil
		})
		require.NoError(t, err, "walk %s", base)
	}

	sort.Strings(violations)
	require.Empty(t, violations, "reserved slog attribute keys:\n%s", strings.Join(violations, "\n"))
}

func reservedKeyViolations(path string, reserved map[string]bool) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	slogNames := slogImportNames(file)

	var violations []string
	report := func(node ast.Node, name string) {
		pos := fset.Position(node.Pos())
		violations = append(violations, fmt.Sprintf("%s: reserved slog attribute key %q", pos, name))
	}
	checkKey := func(node ast.Node, expr ast.Expr) {
		literal, ok := expr.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			return
		}
		if reserved[value] {
			report(node, value)
		}
	}

	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		name := selector.Sel.Name
		receiverIdent, receiverIsIdent := selector.X.(*ast.Ident)
		fromSlog := receiverIsIdent && slogNames[receiverIdent.Name]

		if fromSlog && isSlogAttrConstructor(name) {
			if len(call.Args) > 0 {
				checkKey(call, call.Args[0])
			}
			return true
		}
		if fromSlog && name == "WithGroup" {
			if len(call.Args) > 0 {
				checkKey(call, call.Args[0])
			}
			return true
		}

		var pairStart int
		switch name {
		case "Debug", "Info", "Warn", "Error":
			pairStart = 1
		case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
			pairStart = 2
		case "Log":
			pairStart = 3
		case "With":
			pairStart = 0
		case "WithGroup":
			if len(call.Args) > 0 {
				checkKey(call, call.Args[0])
			}
			return true
		default:
			return true
		}
		for i := pairStart; i+1 < len(call.Args); i += 2 {
			checkKey(call, call.Args[i])
		}
		return true
	})
	return violations, nil
}

func slogImportNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || importPath != "log/slog" {
			continue
		}
		if spec.Name == nil {
			names["slog"] = true
			continue
		}
		if spec.Name.Name == "_" || spec.Name.Name == "." {
			continue
		}
		names[spec.Name.Name] = true
	}
	return names
}

func isSlogAttrConstructor(name string) bool {
	switch name {
	case "String", "Int", "Int64", "Uint64", "Float64", "Bool", "Time",
		"Duration", "Any", "Group":
		return true
	default:
		return false
	}
}
