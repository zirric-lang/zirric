// resolution is used to resolve the package path to the actual path
package registry

import (
	"context"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/version"
)

// Provider is the registry for all packages in all versions.
// It is used to resolve the package path to the actual path.
//
// The expected folder structure in increasing priority is:
//
//	 $ZIRRIC_STDLIB/
//	 └── git/<package>/<version>/
//		 ├── Cavefile
//	 	 └── <submodule>/
//	 $ZIRRIC_PACKAGES/
//	 └── git/<package>/<version>/
//		 ├── Cavefile
//	 	 └── <submodule>/
//	 <package>
//	 ├── Cavefile
//	 ├── <vendored-package>/
//	 │	 ├── Cavefile
//	 │	 └── <submodule>/
//	 └── <submodule>/
//
// Each Cavefile describes the package and its dependencies.
// The Cavefile also declares the package name which are used for the imports.
// Each dependency can be renamed within the package.
type Provider interface {
	// Discover returns all packages in all versions that are available locally.
	Discover(ctx context.Context) ([]ResolvedPackage, error)
	// DiscoverPackageVersions returns packages with the given name constrained by the given predicates from remote.
	DiscoverPackageVersions(ctx context.Context, name string, preds ...version.Predicate) ([]Package, error)
}

type Package interface {
	Source() string
	Version() version.Version
	Resolve(ctx context.Context) (ResolvedPackage, error)
}

type ResolvedPackage interface {
	Package
	// ResolveModules discovers all nested modules.
	ResolveModules() ([]ResolvedModule, error)
}

type ResolvedModule interface {
	URI() LogicalURI
	Sources() ([]Source, error)
}

type Source interface {
	URI() LogicalURI
	Read() ([]byte, error)
}

// LocatedSource is a Source read from a file, for tools such as a debugger that open it where it lies.
type LocatedSource interface {
	Source
	// Location is the file's path on the host, which may not exist for a source that was never on disk.
	Location() string
}

type LogicalURI string

func (u LogicalURI) Join(segment string) LogicalURI {
	if u == "" {
		return LogicalURI(segment)
	}

	joined := u
	if !strings.HasSuffix(string(u), "/") {
		joined += "/"
	}
	return joined + LogicalURI(segment)
}
