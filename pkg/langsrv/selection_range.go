package langsrv

import (
	"slices"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// textDocumentSelectionRange grows a selection through the syntax around each position: the word, then every enclosing node, then the whole file.
func (ls *zirricLangserver) textDocumentSelectionRange(
	ctx *glsp.Context,
	params *protocol.SelectionRangeParams,
) ([]protocol.SelectionRange, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentSelectionRange: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return nil, nil
	}
	var spans []span
	if module, _, _, err := ls.parseModuleFilesForPath(path); err == nil {
		if sf := findSourceFile(module, string(registry.JoinModuleURI("", path))); sf != nil {
			spans = nodeSpans(sf, text)
		}
	}

	ranges := make([]protocol.SelectionRange, 0, len(params.Positions))
	for _, pos := range params.Positions {
		ranges = append(ranges, selectionRangeAt(text, spans, pos))
	}
	return ranges, nil
}

// span is a half-open byte range of the source.
type span struct{ start, end int }

func (s span) contains(o span) bool { return s.start <= o.start && o.end <= s.end }

// nodeSpans lists the source range of every node written in sf. A node's tokens give where it starts and ends; closing brackets and quotes the AST keeps no token for are found in the text.
func nodeSpans(sf *ast.SourceFile, text string) []span {
	seen := make(map[span]bool)
	var spans []span
	walkASTNode(sf, func(node ast.Node) {
		if _, isFile := node.(*ast.SourceFile); isFile {
			return
		}
		s, ok := tokenSpan(node, sf.Path)
		if !ok {
			return
		}
		s = closeOpenSyntax(text, s)
		if !seen[s] {
			seen[s] = true
			spans = append(spans, s)
		}
	})
	return spans
}

// tokenSpan covers the tokens of node and its descendants that were read from file.
func tokenSpan(node ast.Node, file string) (span, bool) {
	s := span{start: -1}
	add := func(n ast.Node) {
		tok := n.TokenLiteral()
		// A token with no literal was made up by the parser, except an empty string, whose literal is its empty contents.
		if tok.Source == nil || tok.Source.File != file || (tok.Literal == "" && tok.Type != token.STRING) {
			return
		}
		if s.start < 0 || tok.Source.Offset < s.start {
			s.start = tok.Source.Offset
		}
		if end := tok.Source.Offset + len(tok.Literal); end > s.end {
			s.end = end
		}
	}
	add(node)
	node.EnumerateChildNodes(add)
	return s, s.start >= 0
}

// closeOpenSyntax widens s to the brackets and strings it leaves open: backwards to an opening bracket it closes without, forwards past what it opens without closing.
func closeOpenSyntax(text string, s span) span {
	if s.end > len(text) {
		s.end = len(text)
	}
	if missing := -minDepth(text, s); missing > 0 {
		for i := s.start - 1; i >= 0; i-- {
			switch text[i] {
			case ')', ']', '}':
				missing++
			case '(', '[', '{':
				missing--
			}
			if missing == 0 {
				s.start = i
				break
			}
		}
	}

	depth := 0
	scanSyntax(text, s.start, func(i int, c byte, inString bool) bool {
		if i >= s.end && depth <= 0 && !inString {
			s.end = i
			return false
		}
		if !inString {
			depth += bracketDelta(c)
		}
		if i == len(text)-1 {
			s.end = len(text)
		}
		return true
	})
	return s
}

// minDepth is the lowest bracket depth reached inside s, negative when s closes brackets it did not open.
func minDepth(text string, s span) int {
	depth, lowest := 0, 0
	scanSyntax(text, s.start, func(i int, c byte, inString bool) bool {
		if i >= s.end {
			return false
		}
		if !inString {
			depth += bracketDelta(c)
			lowest = min(lowest, depth)
		}
		return true
	})
	return lowest
}

func bracketDelta(c byte) int {
	switch c {
	case '(', '[', '{':
		return 1
	case ')', ']', '}':
		return -1
	}
	return 0
}

// scanSyntax calls visit for each byte from start, skipping comments; inString marks the bytes of a string literal, its quotes included.
func scanSyntax(text string, start int, visit func(i int, c byte, inString bool) bool) {
	inString := false
	for i := start; i < len(text); i++ {
		c := text[i]
		switch {
		case inString:
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				// The closing quote still belongs to the string.
				inString = false
				if !visit(i, c, true) {
					return
				}
				continue
			}
		case c == '"':
			inString = true
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i+1 < len(text) && text[i+1] != '\n' {
				i++
			}
			continue
		}
		if !visit(i, c, inString) {
			return
		}
	}
}

func selectionRangeAt(text string, spans []span, pos protocol.Position) protocol.SelectionRange {
	offset := offsetForPosition(text, pos)
	var chain []span
	if _, wordRange := wordAtPosition(text, pos); wordRange != (protocol.Range{}) {
		start, end := wordRange.IndexesIn(text)
		if start < end {
			chain = append(chain, span{start, end})
		}
	}
	for _, s := range spans {
		if s.start <= offset && offset <= s.end {
			chain = append(chain, s)
		}
	}
	chain = append(chain, span{0, len(text)})
	slices.SortStableFunc(chain, func(a, b span) int { return (a.end - a.start) - (b.end - b.start) })

	// Each range must contain the one before it; a span that does not is not an ancestor of the cursor's node.
	var nested []span
	for _, s := range chain {
		if len(nested) > 0 && (s == nested[len(nested)-1] || !s.contains(nested[len(nested)-1])) {
			continue
		}
		nested = append(nested, s)
	}
	if len(nested) == 0 {
		nested = []span{{offset, offset}}
	}

	var parent *protocol.SelectionRange
	for i := len(nested) - 1; i >= 0; i-- {
		r := &protocol.SelectionRange{Range: rangeForOffsets(text, nested[i].start, nested[i].end), Parent: parent}
		parent = r
	}
	return *parent
}
