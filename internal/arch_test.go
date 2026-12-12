package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const internalImportPrefix = "github.com/unkmonster/tmd/internal/"

var forbiddenInternalImports = map[string][]string{
	"internal/database": {
		"internal/api", "internal/cli", "internal/service",
		"internal/downloading", "internal/entity", "internal/twitter",
		"internal/bot", "internal/scheduler",
	},
	"internal/entity": {
		"internal/api", "internal/cli", "internal/service",
		"internal/downloading", "internal/twitter", "internal/bot",
		"internal/scheduler",
	},
	"internal/twitter": {
		"internal/api", "internal/cli", "internal/service",
		"internal/database", "internal/downloading", "internal/entity",
		"internal/bot", "internal/scheduler",
	},
	"internal/downloader": {
		"internal/api", "internal/cli", "internal/service",
		"internal/database", "internal/downloading", "internal/entity",
		"internal/bot", "internal/scheduler",
	},
	"internal/downloading": {
		"internal/api", "internal/cli", "internal/service",
		"internal/bot", "internal/scheduler",
	},
	"internal/service": {
		"internal/api", "internal/cli", "internal/bot", "internal/scheduler",
	},
	"internal/cli": {
		"internal/api", "internal/bot", "internal/scheduler",
	},
}

var botForbiddenImports = []string{
	"internal/api", "internal/consolelog", "internal/service",
	"internal/database", "internal/downloading", "internal/twitter",
	"internal/scheduler",
}

var leafPackages = map[string]bool{
	"internal/path":        true,
	"internal/logging":     true,
	"internal/utils":       true,
	"internal/database/tx": true,
}

func TestArchitecturePackageBoundaries(t *testing.T) {
	if _, err := os.Stat(filepath.Join("database", "test")); !os.IsNotExist(err) {
		t.Fatalf("internal/database/test must not exist (database tests live alongside package code)")
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		pkgDir := packageDirForFile(path)
		for _, impSpec := range file.Imports {
			impPath, err := strconv.Unquote(impSpec.Path.Value)
			if err != nil {
				return err
			}
			if impPath == "testing" {
				t.Errorf("%s imports \"testing\" in non-test code", filepath.ToSlash(path))
			}
			if !strings.HasPrefix(impPath, internalImportPrefix) {
				continue
			}
			target := "internal/" + strings.TrimPrefix(impPath, internalImportPrefix)
			checkForbiddenImport(t, filepath.ToSlash(path), pkgDir, target)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal packages: %v", err)
	}
}

func TestNoRawSQLOutsideDatabase(t *testing.T) {
	targetRoots := []string{"api", "entity", "downloading", "service", "cli", "bot"}
	sqlMethods := map[string]bool{
		"Query":     true,
		"QueryRow":  true,
		"Exec":      true,
		"Get":       true,
		"Select":    true,
		"NamedExec": true,
	}

	fset := token.NewFileSet()
	for _, root := range targetRoots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !sqlMethods[sel.Sel.Name] {
					return true
				}
				if receiverIsSQLHandle(sel.X) {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d executes raw SQL via .%s(); move query into internal/database", filepath.ToSlash(path), pos.Line, sel.Sel.Name)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}

func packageDirForFile(path string) string {
	dir := filepath.ToSlash(filepath.Dir(path))
	if dir == "." {
		return "internal"
	}
	return "internal/" + dir
}

func checkForbiddenImport(t *testing.T, file, pkgDir, target string) {
	t.Helper()

	if leafPackages[pkgDir] {
		t.Errorf("%s (%s) must not import internal package %s", file, pkgDir, target)
		return
	}
	if pkgDir == "internal/naming" && target != "internal/utils" {
		t.Errorf("%s (internal/naming) may only import internal/utils, got %s", file, target)
		return
	}
	if pkgDir == "internal/bot" || strings.HasPrefix(pkgDir, "internal/bot/") {
		if targetMatchesAny(target, botForbiddenImports) {
			t.Errorf("%s (%s) imports forbidden internal package %s", file, pkgDir, target)
		}
		return
	}
	for prefix, forbidden := range forbiddenInternalImports {
		if pkgDir == prefix || strings.HasPrefix(pkgDir, prefix+"/") {
			if targetMatchesAny(target, forbidden) {
				t.Errorf("%s (%s) imports forbidden internal package %s", file, pkgDir, target)
			}
		}
	}
}

func targetMatchesAny(target string, prefixes []string) bool {
	if slices.Contains(prefixes, target) {
		return true
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(target, prefix+"/") {
			return true
		}
	}
	return false
}

func receiverIsSQLHandle(expr ast.Expr) bool {
	switch x := expr.(type) {
	case *ast.Ident:
		return x.Name == "db" || x.Name == "tx"
	case *ast.SelectorExpr:
		return x.Sel.Name == "db" || x.Sel.Name == "tx"
	default:
		return false
	}
}
