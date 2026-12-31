package orchestra

import (
	"github.com/go-git/go-billy/v5"
	arraysfs "github.com/zirric-lang/zirric/arrays"
	bytesfs "github.com/zirric-lang/zirric/bytes"
	cavefs "github.com/zirric-lang/zirric/cave"
	clockfs "github.com/zirric-lang/zirric/clock"
	cofs "github.com/zirric-lang/zirric/co"
	codingfs "github.com/zirric-lang/zirric/coding"
	dictsfs "github.com/zirric-lang/zirric/dicts"
	errorsfs "github.com/zirric-lang/zirric/errors"
	fmtfs "github.com/zirric-lang/zirric/fmt"
	fsfs "github.com/zirric-lang/zirric/fs"
	funfs "github.com/zirric-lang/zirric/fun"
	futurefs "github.com/zirric-lang/zirric/future"
	iofs "github.com/zirric-lang/zirric/io"
	jsonfs "github.com/zirric-lang/zirric/json"
	mathfs "github.com/zirric-lang/zirric/math"
	optionsfs "github.com/zirric-lang/zirric/options"
	osfs "github.com/zirric-lang/zirric/os"
	pathsfs "github.com/zirric-lang/zirric/paths"
	"github.com/zirric-lang/zirric/pkg/cavefile"
	"github.com/zirric-lang/zirric/pkg/pkgmanager"
	"github.com/zirric-lang/zirric/pkg/registry/embedreg"
	"github.com/zirric-lang/zirric/pkg/version"
	preludefs "github.com/zirric-lang/zirric/prelude"
	randomfs "github.com/zirric-lang/zirric/random"
	rangesfs "github.com/zirric-lang/zirric/ranges"
	reflectfs "github.com/zirric-lang/zirric/reflect"
	resultsfs "github.com/zirric-lang/zirric/results"
	stringsfs "github.com/zirric-lang/zirric/strings"
	tasksfs "github.com/zirric-lang/zirric/tasks"
	terminalfs "github.com/zirric-lang/zirric/terminal"
	testsfs "github.com/zirric-lang/zirric/tests"
	timefs "github.com/zirric-lang/zirric/time"
	tuifs "github.com/zirric-lang/zirric/tui"
	yamlfs "github.com/zirric-lang/zirric/yaml"
)

const (
	defaultStandardLibraryName    = "github.com.zirric_lang.zirric"
	defaultStandardLibraryVersion = "latest"
)

var StandardLibraryDependency = cavefile.Dependency{
	Package: cavefile.Package{
		Name:   defaultStandardLibraryName,
		Source: cavefile.StandardLibrarySource,
	},
	Predicates: []version.Predicate{
		version.Predicate{
			Comparison: version.ComparisonExact,
			Version:    version.Parse(defaultStandardLibraryVersion),
		},
	},
}

func DefaultStdlibProvider() (*embedreg.EmbedRegistry, error) {
	return embedreg.New(
		StandardLibraryDependency.Package,
		version.Parse("latest"),
		embedreg.FSConfig{Name: "prelude", FS: preludefs.FS},
		embedreg.FSConfig{Name: "cave", FS: cavefs.FS},
		embedreg.FSConfig{Name: "future", FS: futurefs.FS},
		embedreg.FSConfig{Name: "tasks", FS: tasksfs.FS},
		embedreg.FSConfig{Name: "io", FS: iofs.FS},
		embedreg.FSConfig{Name: "fmt", FS: fmtfs.FS},
		embedreg.FSConfig{Name: "os", FS: osfs.FS},
		embedreg.FSConfig{Name: "bytes", FS: bytesfs.FS},
		embedreg.FSConfig{Name: "ranges", FS: rangesfs.FS},
		embedreg.FSConfig{Name: "strings", FS: stringsfs.FS},
		embedreg.FSConfig{Name: "arrays", FS: arraysfs.FS},
		embedreg.FSConfig{Name: "dicts", FS: dictsfs.FS},
		embedreg.FSConfig{Name: "fun", FS: funfs.FS},
		embedreg.FSConfig{Name: "options", FS: optionsfs.FS},
		embedreg.FSConfig{Name: "results", FS: resultsfs.FS},
		embedreg.FSConfig{Name: "errors", FS: errorsfs.FS},
		embedreg.FSConfig{Name: "reflect", FS: reflectfs.FS},
		embedreg.FSConfig{Name: "tests", FS: testsfs.FS},
		embedreg.FSConfig{Name: "math", FS: mathfs.FS},
		embedreg.FSConfig{Name: "paths", FS: pathsfs.FS},
		embedreg.FSConfig{Name: "fs", FS: fsfs.FS},
		embedreg.FSConfig{Name: "random", FS: randomfs.FS},
		embedreg.FSConfig{Name: "time", FS: timefs.FS},
		embedreg.FSConfig{Name: "clock", FS: clockfs.FS},
		embedreg.FSConfig{Name: "co", FS: cofs.FS},
		embedreg.FSConfig{Name: "terminal", FS: terminalfs.FS},
		embedreg.FSConfig{Name: "tui", FS: tuifs.FS},
		embedreg.FSConfig{Name: "coding", FS: codingfs.FS},
		embedreg.FSConfig{Name: "json", FS: jsonfs.FS},
		embedreg.FSConfig{Name: "yaml", FS: yamlfs.FS},
	)
}

func withDefaultStdlibRegistry() pkgmanager.Option {
	return func(pm *pkgmanager.PackageManager, fs billy.Filesystem) error {
		stdlib, err := DefaultStdlibProvider()
		if err != nil {
			return err
		}
		return pkgmanager.WithRegistry(stdlib)(pm, fs)
	}
}

func ensureStandardLibraryDependency(cave cavefile.Cavefile) cavefile.Cavefile {
	for _, dep := range cave.Dependencies {
		if dep.Module != "" {
			continue
		}
		if dep.Name == StandardLibraryDependency.Name || dep.Source == StandardLibraryDependency.Source {
			return cave
		}
	}
	cave.Dependencies = append(cave.Dependencies, StandardLibraryDependency)
	return cave
}
