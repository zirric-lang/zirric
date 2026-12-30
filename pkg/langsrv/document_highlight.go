package langsrv

import (
	"path/filepath"
	"slices"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func (ls *zirricLangserver) textDocumentDocumentHighlight(
	ctx *glsp.Context,
	params *protocol.DocumentHighlightParams,
) ([]protocol.DocumentHighlight, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentDocumentHighlight: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}

	// Only the requesting file's module is searched: highlights fire on every cursor move, so a workspace-wide search would be wasted.
	result := ls.resolveSymbolReferencesIn(path, params.Position, filepath.Dir(path))
	if result == nil {
		return nil, nil
	}

	uri := ls.fileURI(path)
	read := protocol.DocumentHighlightKindRead
	write := protocol.DocumentHighlightKindWrite
	var highlights []protocol.DocumentHighlight
	if result.declLocation != nil && result.declLocation.URI == uri {
		highlights = append(highlights, protocol.DocumentHighlight{Range: result.declLocation.Range, Kind: &write})
	}
	for _, loc := range result.locations {
		if loc.URI == uri {
			highlights = append(highlights, protocol.DocumentHighlight{Range: loc.Range, Kind: &read})
		}
	}
	slices.SortFunc(highlights, func(a, b protocol.DocumentHighlight) int {
		if a.Range.Start.Line != b.Range.Start.Line {
			return int(a.Range.Start.Line) - int(b.Range.Start.Line)
		}
		return int(a.Range.Start.Character) - int(b.Range.Start.Character)
	})
	return highlights, nil
}
