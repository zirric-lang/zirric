package pkgmanager

import (
	"context"
	"fmt"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/cavefile"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"code.knabel.dev/zirric-lang/zirric/pkg/version"
)

// InstallEvent reports a dependency having finished installing. More granular phases (e.g. discovered/installing) may be added here in the future.
type InstallEvent struct {
	Dependency cavefile.Dependency
	Package    registry.ResolvedPackage
}

type InstallProgress func(InstallEvent)

// DependencyNotInstalledError is produced only in read-only mode, letting callers distinguish "not installed yet" from an unresolvable dependency.
type DependencyNotInstalledError struct {
	Names []string
}

func (e *DependencyNotInstalledError) Error() string {
	return fmt.Sprintf("dependencies not installed locally: %s; run 'zirric install'", strings.Join(e.Names, ", "))
}

type InstallationTask struct {
	cave        cavefile.Cavefile
	pkgmanager  *PackageManager
	ReadOnly    bool
	OnInstalled InstallProgress

	// Toolchain is held against every @cave.LanguageVersion; nil passes everything.
	Toolchain version.Version

	queue []cavefile.Dependency
}

// TODO: Recursively install dependencies!
func (t *InstallationTask) Run(ctx context.Context) ([]registry.ResolvedPackage, error) {
	if err := t.checkLanguageVersions(); err != nil {
		return nil, err
	}
	if t.queue == nil {
		t.queue = t.cave.Dependencies
		if t.cave.Name != "" || t.cave.Source != "" {
			t.queue = append(t.queue, cavefile.Dependency{
				Package: cavefile.Package{
					Name:   t.cave.Name,
					Source: t.cave.Source,
				},
				Predicates: nil,
			})
		}
	}
	availables := make(map[string][]registry.ResolvedPackage, 0)

	for _, reg := range t.pkgmanager.registries {
		available, err := reg.Discover(ctx)
		if err != nil {
			return nil, err
		}
		for _, pkg := range available {
			availables[pkg.Source()] = append(availables[pkg.Source()], pkg)
		}
	}

	var completed []registry.ResolvedPackage
	var missing []string

	for _, dependency := range t.queue {
		pkg, ok := t.tryResolveAvailable(dependency, availables)
		if ok {
			aliased := aliasDependency(pkg, dependency)
			completed = append(completed, aliased)
			t.notify(dependency, aliased)
			continue
		}

		if t.ReadOnly {
			if pkg, err := t.tryResolveOffline(ctx, dependency); err != nil {
				return nil, err
			} else if pkg != nil {
				aliased := aliasDependency(pkg, dependency)
				completed = append(completed, aliased)
				t.notify(dependency, aliased)
				continue
			}
			name := dependency.Source
			if name == "" {
				name = dependency.Name
			}
			missing = append(missing, name)
			continue
		}

		localPkg, err := t.tryResolveRemote(ctx, dependency)
		if err != nil {
			return nil, err
		}
		if localPkg == nil {
			return nil, fmt.Errorf("no registry can provide package %s", dependency.Source)
		}
		aliased := aliasDependency(localPkg, dependency)
		completed = append(completed, aliased)
		t.notify(dependency, aliased)
	}
	if len(missing) > 0 {
		return completed, &DependencyNotInstalledError{Names: missing}
	}
	return completed, nil
}

// checkLanguageVersions refuses before any registry is consulted, since nothing that cannot be built is worth fetching.
func (t *InstallationTask) checkLanguageVersions() error {
	if err := cavefile.CheckLanguageVersion(t.cave.Package, t.Toolchain); err != nil {
		return err
	}
	for _, dep := range t.cave.Dependencies {
		if err := cavefile.CheckDependencyLanguageVersion(dep, t.Toolchain); err != nil {
			return err
		}
	}
	return nil
}

func (t *InstallationTask) notify(dep cavefile.Dependency, pkg registry.ResolvedPackage) {
	if t.OnInstalled == nil {
		return
	}
	t.OnInstalled(InstallEvent{Dependency: dep, Package: pkg})
}

func (t *InstallationTask) tryResolveAvailable(dep cavefile.Dependency, availables map[string][]registry.ResolvedPackage) (registry.ResolvedPackage, bool) {
	for _, key := range dependencyKeys(dep) {
		if available, ok := availables[key]; ok {
			for _, pkg := range available {
				if version.MatchesAll(pkg.Version(), dep.Predicates...) {
					return pkg, true
				}
			}
		}
	}
	return nil, false
}

func (t *InstallationTask) tryResolveRemote(ctx context.Context, dep cavefile.Dependency) (registry.ResolvedPackage, error) {
	for _, key := range dependencyKeys(dep) {
		for _, reg := range t.pkgmanager.registries {
			pkgs, err := reg.DiscoverPackageVersions(ctx, key, dep.Predicates...)
			if err != nil {
				return nil, err
			}
			if len(pkgs) == 0 {
				continue
			}
			localPkg, err := pkgs[0].Resolve(ctx)
			if err != nil {
				return nil, err
			}
			return localPkg, nil
		}
	}
	return nil, nil
}

// offlineRegistry is a registry that resolves a package without fetching anything, as a local one only looks at the disk.
type offlineRegistry interface {
	ResolvesOffline() bool
}

// tryResolveOffline resolves a dependency through the registries that fetch nothing, which read-only mode may consult: a local dependency is found on disk or not at all, and installing cannot change that.
func (t *InstallationTask) tryResolveOffline(ctx context.Context, dep cavefile.Dependency) (registry.ResolvedPackage, error) {
	for _, key := range dependencyKeys(dep) {
		for _, reg := range t.pkgmanager.registries {
			if offline, ok := reg.(offlineRegistry); !ok || !offline.ResolvesOffline() {
				continue
			}
			pkgs, err := reg.DiscoverPackageVersions(ctx, key, dep.Predicates...)
			if err != nil {
				return nil, err
			}
			if len(pkgs) > 0 {
				return pkgs[0].Resolve(ctx)
			}
		}
	}
	return nil, nil
}

func dependencyKeys(dep cavefile.Dependency) []string {
	keys := make([]string, 0, 2)
	if dep.Source != "" {
		keys = append(keys, dep.Source)
	}
	if dep.Name != "" && dep.Name != dep.Source {
		keys = append(keys, dep.Name)
	}
	return keys
}
