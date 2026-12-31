package cmds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/analyzer"
	"code.knabel.dev/zirric-lang/zirric/pkg/diag"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	billyutil "github.com/go-git/go-billy/v5/util"
)

func newOrchestra(projectFS billy.Filesystem, packageName string) (*orchestra.Orchestra, error) {
	return newOrchestraWith(projectFS, packageName, false)
}

// newReadingOrchestra opens a project only to report what its Cavefile says, which must work even for a package this Zirric cannot build — that report is how the refusal is explained.
func newReadingOrchestra(projectFS billy.Filesystem, packageName string) (*orchestra.Orchestra, error) {
	return newOrchestraWith(projectFS, packageName, true)
}

func newOrchestraWith(projectFS billy.Filesystem, packageName string, ignoreLanguageVersion bool) (*orchestra.Orchestra, error) {
	registryFS, err := orchestra.DefaultRegistryFS()
	if err != nil {
		return nil, err
	}

	orch, err := orchestra.New(orchestra.Config{
		ProjectFS:             projectFS,
		RegistryFS:            registryFS,
		PackageName:           packageName,
		CavefilePath:          cavefilePath,
		IgnoreLanguageVersion: ignoreLanguageVersion,
	})
	if err != nil {
		return nil, err
	}
	// A warning does not stop a build, but it still has to be seen, so it is written where errors go rather than mixed into a program's own output.
	orch.ReportWarnings = func(warnings analyzer.AnalysisErrors) {
		fmt.Fprintln(os.Stderr, "Warning:", diag.Render(warnings, readSourceForDiagnostic))
	}
	return orch, nil
}

// cwdFS returns a filesystem rooted at the current working directory's absolute path.
// osfs.New(".") would work too, but its Root() stays the literal string ".", which breaks anything deriving a project identity from it (e.g. ParseCavefile's fallback package name).
func cwdFS() (billy.Filesystem, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return osfs.New(wd), nil
}

func currentDirPackageName() string {
	wd, err := os.Getwd()
	if err != nil {
		return "app"
	}
	return filepath.Base(wd)
}

// projectOf is the project a program runs in, and the program's path within it: the package of the nearest Cavefile above the program, else the working directory when the program lies in it, else the program's folder.
func projectOf(absPath string) (billy.Filesystem, string, error) {
	root, ok := orchestra.FindProjectRoot(absPath)
	if !ok {
		wd, err := os.Getwd()
		if err != nil {
			return nil, "", err
		}
		root = wd
		if _, inside := within(wd, absPath); !inside {
			root = orchestra.ProjectRootOf(absPath)
		}
	}
	rel, _ := within(root, absPath)
	return osfs.New(root), rel, nil
}

// within is path relative to dir, if it lies in dir.
func within(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// runPath runs the program at absPath, which the orchestra knows as path.
func runPath(ctx context.Context, orch *orchestra.Orchestra, absPath, path string, args []string) error {
	info, err := os.Stat(absPath)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return orch.RunModulePath(ctx, filepath.ToSlash(path))
	}
	return orch.RunFileWithArgs(ctx, filepath.ToSlash(path), args)
}

func writeProjectFile(projectFS billy.Filesystem, path string, contents []byte) error {
	if path == "" {
		return errors.New("path is required")
	}

	if err := projectFS.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := billyutil.WriteFile(projectFS, path, contents, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
