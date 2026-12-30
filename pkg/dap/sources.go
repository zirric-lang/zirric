package dap

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"

	"code.knabel.dev/zirric-lang/zirric/pkg/debuginfo"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/google/go-dap"
)

// sourceMap translates between the file names positions carry and the files a client knows.
//
// A file on disk is named by its path. A source that never was on disk, such as the standard library embedded in the binary, is handed out by reference instead, and its contents are sent when asked for.
type sourceMap struct {
	resolver *orchestra.ModuleResolver
	table    *debuginfo.Table
	// byPath maps a file on disk to the file names its positions carry; the same file can be reached as more than one module.
	byPath map[string][]string
	pathOf map[string]string
	refs   map[string]int
	byRef  []string
}

func newSourceMap(resolver *orchestra.ModuleResolver, table *debuginfo.Table) *sourceMap {
	m := &sourceMap{resolver: resolver, table: table, byPath: map[string][]string{}, pathOf: map[string]string{}, refs: map[string]int{}}
	if resolver == nil {
		return m
	}
	for _, src := range resolver.Sources() {
		located, ok := src.(registry.LocatedSource)
		if !ok || located.Location() == "" {
			continue
		}
		if _, err := os.Stat(located.Location()); err != nil {
			continue
		}
		file := string(src.URI())
		key := normalizePath(located.Location())
		m.byPath[key] = append(m.byPath[key], file)
		m.pathOf[file] = located.Location()
	}
	return m
}

// normalizePath makes two spellings of the same file compare equal, such as a path through a symbolic link.
func normalizePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return filepath.Clean(p)
}

// filesOf returns the file names positions carry for a source the client names.
func (m *sourceMap) filesOf(source dap.Source) []string {
	if source.SourceReference > 0 && source.SourceReference <= len(m.byRef) {
		return []string{m.byRef[source.SourceReference-1]}
	}
	if source.Path == "" {
		return nil
	}
	return m.byPath[normalizePath(source.Path)]
}

// describe is how the client is told about a file positions name.
func (m *sourceMap) describe(file string) *dap.Source {
	if file == "" {
		return nil
	}
	name := path.Base(file)
	if p, ok := m.pathOf[file]; ok {
		return &dap.Source{Name: name, Path: p}
	}
	ref, ok := m.refs[file]
	if !ok {
		m.byRef = append(m.byRef, file)
		ref = len(m.byRef)
		m.refs[file] = ref
	}
	return &dap.Source{Name: name, SourceReference: ref, PresentationHint: "deemphasize", Origin: "Zirric"}
}

// content returns the text of a source handed out by reference.
func (m *sourceMap) content(ref int) (string, error) {
	if ref <= 0 || ref > len(m.byRef) || m.resolver == nil {
		return "", fmt.Errorf("no source has the reference %d", ref)
	}
	file := m.byRef[ref-1]
	src, ok := m.resolver.Source(file)
	if !ok {
		return "", fmt.Errorf("the source of %s is not known", file)
	}
	data, err := src.Read()
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// breakpointLine is the line a breakpoint asked for at line actually pauses at: the first line at or after it that has a statement.
func (m *sourceMap) breakpointLine(files []string, line int) (int, bool) {
	best := 0
	for _, file := range files {
		lines := m.table.BreakpointLines(file)
		at := sort.SearchInts(lines, line)
		if at < len(lines) && (best == 0 || lines[at] < best) {
			best = lines[at]
		}
	}
	return best, best > 0
}

// linesBetween returns the lines from first to last that have a statement.
func (m *sourceMap) linesBetween(files []string, first, last int) []int {
	seen := map[int]bool{}
	var lines []int
	for _, file := range files {
		for _, line := range m.table.BreakpointLines(file) {
			if line >= first && line <= last && !seen[line] {
				seen[line] = true
				lines = append(lines, line)
			}
		}
	}
	sort.Ints(lines)
	return lines
}
