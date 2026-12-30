package debuginfo

import (
	"sort"

	"code.knabel.dev/zirric-lang/zirric/pkg/op"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

// Names are what a stream calls its frame's slots, so a debugger can show variables by name.
type Names struct {
	// Locals is indexed by local slot; an empty name is a slot the compiler took for itself.
	Locals []string
	// Free is indexed by a closure's capture slot.
	Free []string
}

// Global is a module-level variable or constant, and the slot that holds it.
type Global struct {
	Name string
	Id   int
}

type named struct {
	length int
	names  Names
}

// Name records what the slots of a finished stream are called.
//
// Like Attach, it must only be called once the stream is complete.
func (t *Table) Name(instructions op.Instructions, names Names) {
	if t == nil || len(instructions) == 0 || (len(names.Locals) == 0 && len(names.Free) == 0) {
		return
	}
	if t.names == nil {
		t.names = map[uintptr]named{}
	}
	t.names[keyOf(instructions)] = named{length: len(instructions), names: names}
}

// NamesOf returns what the slots of a stream are called.
func (t *Table) NamesOf(instructions op.Instructions) Names {
	if t == nil || len(instructions) == 0 {
		return Names{}
	}
	found, ok := t.names[keyOf(instructions)]
	if !ok || found.length != len(instructions) {
		return Names{}
	}
	return found.names
}

// MarkBreakpoint records that a debugger may pause at source.
func (t *Table) MarkBreakpoint(source *token.Source) {
	if t == nil || source == nil || source.Line <= 0 {
		return
	}
	if t.breakpoints == nil {
		t.breakpoints = map[string]map[int]struct{}{}
	}
	lines, ok := t.breakpoints[source.File]
	if !ok {
		lines = map[int]struct{}{}
		t.breakpoints[source.File] = lines
	}
	lines[source.Line] = struct{}{}
}

// BreakpointLines returns the lines of file a debugger may pause at, in order.
func (t *Table) BreakpointLines(file string) []int {
	if t == nil {
		return nil
	}
	lines := make([]int, 0, len(t.breakpoints[file]))
	for line := range t.breakpoints[file] {
		lines = append(lines, line)
	}
	sort.Ints(lines)
	return lines
}

// BreakpointFiles returns every file that has a line a debugger may pause at.
func (t *Table) BreakpointFiles() []string {
	if t == nil {
		return nil
	}
	files := make([]string, 0, len(t.breakpoints))
	for file := range t.breakpoints {
		files = append(files, file)
	}
	sort.Strings(files)
	return files
}

// DeclareGlobal records a module-level variable or constant of a module.
func (t *Table) DeclareGlobal(module string, global Global) {
	if t == nil {
		return
	}
	if t.globals == nil {
		t.globals = map[string][]Global{}
	}
	for _, known := range t.globals[module] {
		if known == global {
			return
		}
	}
	t.globals[module] = append(t.globals[module], global)
}

// DeclareFile records which module a file belongs to.
func (t *Table) DeclareFile(file string, module string) {
	if t == nil || file == "" {
		return
	}
	if t.files == nil {
		t.files = map[string]string{}
	}
	t.files[file] = module
}

// GlobalsOf returns the module-level variables and constants visible from file, sorted by name.
func (t *Table) GlobalsOf(file string) []Global {
	if t == nil {
		return nil
	}
	module, ok := t.files[file]
	if !ok {
		return nil
	}
	globals := append([]Global(nil), t.globals[module]...)
	sort.Slice(globals, func(i, j int) bool { return globals[i].Name < globals[j].Name })
	return globals
}
