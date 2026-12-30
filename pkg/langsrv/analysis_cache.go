package langsrv

import (
	"sync"

	"code.knabel.dev/zirric-lang/zirric/pkg/analyzer"
	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
)

// analysisEntry holds one module's analysis, run at most once per parse of it.
type analysisEntry struct {
	once sync.Once
	errs []analyzer.AnalysisError
}

// analyzeModule analyzes module once and returns its errors, so that requests and diagnostics stop re-walking it and everything it imports on every call. The cache is cleared with the module cache, on every edit, since analysis results live in the parsed AST itself.
func (ls *zirricLangserver) analyzeModule(module *ast.ContextModule) []analyzer.AnalysisError {
	ls.moduleCacheMu.Lock()
	if ls.analyses == nil {
		ls.analyses = make(map[*ast.ContextModule]*analysisEntry)
	}
	entry, ok := ls.analyses[module]
	if !ok {
		entry = &analysisEntry{}
		ls.analyses[module] = entry
	}
	ls.moduleCacheMu.Unlock()

	entry.once.Do(func() {
		// Analysis also writes to the modules this one imports, such as the prelude, so analyses take turns.
		ls.analyzeMu.Lock()
		defer ls.analyzeMu.Unlock()
		if ls.analyzer == nil {
			ls.analyzer = analyzer.New(ls.resolver)
		}
		entry.errs, _ = ls.analyzer.Analyze(module, false)
	})
	return entry.errs
}

// cacheScope says how much an event can have changed, and so how much of the caches it drops.
type cacheScope int

const (
	// scopeNone changed no source, such as a finished test run whose results only need showing.
	scopeNone cacheScope = iota - 1
	// scopeProjectContents is an edit to the text of a project file that already exists.
	scopeProjectContents cacheScope = iota
	// scopeProjectFiles may also have added or removed project files.
	scopeProjectFiles
	// scopeEverything may have changed dependencies too, such as a save or an install.
	scopeEverything
)

// resetModuleCache drops the parsed and analyzed modules, so the next request sees the current sources. Short of scopeEverything, the resolver keeps dependencies and the standard library, and the analyzer keeps their analysis: re-analyzing them made up most of every request after an edit.
func (ls *zirricLangserver) resetModuleCache(scope cacheScope) {
	if scope == scopeNone {
		return
	}
	ls.moduleCacheMu.Lock()
	ls.moduleCache = make(map[string]*moduleCacheEntry)
	ls.analyses = nil
	ls.moduleCacheMu.Unlock()

	full := scope == scopeEverything || ls.resolver == nil
	if ls.resolver != nil {
		if full {
			ls.resolver.InvalidateModules()
		} else {
			ls.resolver.InvalidateProjectModules(scope == scopeProjectFiles)
		}
	}

	ls.moduleCacheMu.Lock()
	for module := range ls.srcToPaths {
		if full || !ls.resolver.Holds(module) {
			delete(ls.srcToPaths, module)
		}
	}
	ls.moduleCacheMu.Unlock()

	ls.analyzeMu.Lock()
	defer ls.analyzeMu.Unlock()
	if full || ls.analyzer == nil {
		ls.analyzer = nil
		return
	}
	ls.analyzer.Retain(ls.resolver.Holds)
}
