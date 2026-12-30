package langsrv

import (
	"path/filepath"
	"slices"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// fileRenameOptions asks to hear of renamed .zirr files and of renamed folders, which may hold modules.
func fileRenameOptions() *protocol.FileOperationRegistrationOptions {
	file, folder := protocol.FileOperationPatternKindFile, protocol.FileOperationPatternKindFolder
	return &protocol.FileOperationRegistrationOptions{Filters: []protocol.FileOperationFilter{
		{Pattern: protocol.FileOperationPattern{Glob: "**/*.zirr", Matches: &file}},
		{Pattern: protocol.FileOperationPattern{Glob: "**", Matches: &folder}},
	}}
}

// moduleMove is a module whose directory is renamed, by its fully qualified path before and after.
type moduleMove struct{ from, to string }

// workspaceWillRenameFiles keeps modules consistent with the folders that name them: a moved file's `mod` follows its new folder, and when a whole module moves, so do its `mod` lines and every import of it.
func (ls *zirricLangserver) workspaceWillRenameFiles(ctx *glsp.Context, params *protocol.RenameFilesParams) (*protocol.WorkspaceEdit, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in workspaceWillRenameFiles: %v", r)
		}
	}()
	if ls.declaredPackageBase() == "" {
		return nil, nil
	}

	// modLines maps a file to the module its `mod` must name after the rename.
	modLines := map[string]string{}
	var moves []moduleMove
	for _, rename := range params.Files {
		oldPath, ok := ls.pathForURI(protocol.DocumentUri(rename.OldURI))
		if !ok {
			continue
		}
		newPath, ok := ls.pathForURI(protocol.DocumentUri(rename.NewURI))
		if !ok {
			continue
		}
		info, err := ls.fs.Stat(oldPath)
		if err != nil {
			continue
		}
		if info.IsDir() {
			for _, dir := range ls.collectModuleDirs(oldPath) {
				newDir := filepath.Join(newPath, strings.TrimPrefix(dir, oldPath))
				if !ls.isModuleDirPath(newDir) {
					continue
				}
				move := moduleMove{from: ls.moduleOfDir(dir), to: ls.moduleOfDir(newDir)}
				moves = append(moves, move)
				for _, file := range ls.zirrFilesIn(dir) {
					modLines[file] = move.to
				}
			}
			continue
		}
		if !strings.HasSuffix(oldPath, ".zirr") || ls.isCavefilePath(oldPath) {
			continue
		}
		oldDir, newDir := filepath.Dir(oldPath), filepath.Dir(newPath)
		if oldDir == newDir || !ls.isModuleDirPath(newDir) {
			continue
		}
		modLines[oldPath] = ls.moduleOfDir(newDir)
		// A module's only file moving to a folder without one moves the module itself.
		if len(ls.zirrFilesIn(oldDir)) == 1 && len(ls.zirrFilesIn(newDir)) == 0 {
			moves = append(moves, moduleMove{from: ls.moduleOfDir(oldDir), to: ls.moduleOfDir(newDir)})
		}
	}
	if len(modLines) == 0 && len(moves) == 0 {
		return nil, nil
	}

	changes := map[protocol.DocumentUri][]protocol.TextEdit{}
	for _, dir := range ls.collectModuleDirs(".") {
		module, _, srcToPath, err := ls.parseModuleFiles(dir)
		if err != nil {
			continue
		}
		for _, sf := range module.Files {
			path, ok := srcToPath[sf.Path]
			if !ok {
				continue
			}
			text, ok := ls.documentText(path)
			if !ok {
				continue
			}
			edits := ls.renameEditsIn(sf, text, modLines[path], moves)
			if len(edits) > 0 {
				changes[ls.fileURI(path)] = edits
			}
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	return &protocol.WorkspaceEdit{Changes: changes}, nil
}

func (ls *zirricLangserver) renameEditsIn(sf *ast.SourceFile, text, newModule string, moves []moduleMove) []protocol.TextEdit {
	var edits []protocol.TextEdit
	seen := map[int]bool{}
	edit := func(ref ast.StaticReference, replacement string) {
		first, last := ref[0].Token, ref[len(ref)-1].Token
		if first.Source == nil || last.Source == nil || first.Source.File != sf.Path || seen[first.Source.Offset] {
			return
		}
		seen[first.Source.Offset] = true
		edits = append(edits, protocol.TextEdit{
			Range:   rangeForOffsets(text, first.Source.Offset, last.Source.Offset+len(last.Literal)),
			NewText: replacement,
		})
	}
	walkASTNode(sf, func(node ast.Node) {
		switch n := node.(type) {
		case *ast.DeclModule:
			if ref := ast.StaticReference(n.Path); newModule != "" && len(ref) > 0 && ref.String() != newModule {
				edit(ref, newModule)
			}
		case *ast.DeclImport:
			ls.importRenameEdit(n, moves, edit)
		case ast.DeclImport:
			ls.importRenameEdit(&n, moves, edit)
		}
	})
	slices.SortFunc(edits, func(a, b protocol.TextEdit) int {
		return offsetForPosition(text, a.Range.Start) - offsetForPosition(text, b.Range.Start)
	})
	return edits
}

// importRenameEdit points an import of a moved module at its new path, written the way it was: in full, or relative to the package base. An import that bound the old last segment keeps that name through an alias, so its uses stay as they are.
func (ls *zirricLangserver) importRenameEdit(imp *ast.DeclImport, moves []moduleMove, edit func(ast.StaticReference, string)) {
	ref := ast.StaticReference(imp.ModuleName)
	if len(ref) == 0 {
		return
	}
	written := ref.String()
	base := string(ls.declaredPackageBase())
	for _, move := range moves {
		full := written
		relative := !strings.HasPrefix(written, base+".") && written != base
		if relative {
			full = base + "." + written
		}
		var target string
		switch {
		case full == move.from:
			target = move.to
		case strings.HasPrefix(full, move.from+"."):
			target = move.to + strings.TrimPrefix(full, move.from)
		default:
			continue
		}
		if relative {
			target = strings.TrimPrefix(target, base+".")
		}
		last := ref[len(ref)-1]
		implicitAlias := imp.Alias.Token.Source != nil && last.Token.Source != nil && imp.Alias.Token.Source.Offset == last.Token.Source.Offset
		if implicitAlias && lastSegment(target) != imp.Alias.Value {
			target = imp.Alias.Value + " = " + target
		}
		edit(ref, target)
		return
	}
}

func lastSegment(module string) string {
	return module[strings.LastIndexByte(module, '.')+1:]
}

// moduleOfDir is the fully qualified module a directory of the workspace holds.
func (ls *zirricLangserver) moduleOfDir(dir string) string {
	return ls.impliedModuleName(filepath.Join(dir, "x.zirr"))
}

// isModuleDirPath reports whether every folder on the way to dir may name a module.
func (ls *zirricLangserver) isModuleDirPath(dir string) bool {
	if dir == "." {
		return true
	}
	for _, segment := range strings.Split(filepath.ToSlash(dir), "/") {
		if !isValidModuleDirName(segment) {
			return false
		}
	}
	return true
}

func (ls *zirricLangserver) zirrFilesIn(dir string) []string {
	entries, err := ls.fs.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".zirr") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files
}
