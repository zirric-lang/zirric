package langsrv

import (
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/codefmt"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func (ls *zirricLangserver) textDocumentFormatting(
	ctx *glsp.Context,
	params *protocol.DocumentFormattingParams,
) ([]protocol.TextEdit, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentFormatting: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	text, formatted, ok := ls.formatDocument(ctx, path, params.Options)
	if !ok {
		return nil, nil
	}
	return []protocol.TextEdit{minimalEdit(text, formatted)}, nil
}

// textDocumentRangeFormatting formats the whole document but applies only the changes that touch the selected lines, so formatting a selection leaves the rest of the file as it is.
func (ls *zirricLangserver) textDocumentRangeFormatting(
	ctx *glsp.Context,
	params *protocol.DocumentRangeFormattingParams,
) ([]protocol.TextEdit, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentRangeFormatting: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	text, formatted, ok := ls.formatDocument(ctx, path, params.Options)
	if !ok {
		return nil, nil
	}
	first, last := int(params.Range.Start.Line), int(params.Range.End.Line)
	// A selection ending at the start of a line does not take that line in.
	if last > first && params.Range.End.Character == 0 {
		last--
	}
	return hunksTouching(lineHunks(text, formatted), first, last), nil
}

// hunksTouching keeps the edits of the hunks that change a line in [first, last], or insert lines next to them.
func hunksTouching(hunks []lineHunk, first, last int) []protocol.TextEdit {
	var edits []protocol.TextEdit
	for _, h := range hunks {
		touches := h.beforeStart <= last && h.beforeEnd > first
		if h.beforeStart == h.beforeEnd {
			touches = h.beforeStart >= first && h.beforeStart <= last+1
		}
		if touches {
			edits = append(edits, h.edit)
		}
	}
	return edits
}

// onTypeTriggers are the characters that reformat while typing: a closing brace formats its block, a newline the line it ended.
var onTypeTriggers = []string{"}", "\n"}

func (ls *zirricLangserver) textDocumentOnTypeFormatting(
	ctx *glsp.Context,
	params *protocol.DocumentOnTypeFormattingParams,
) ([]protocol.TextEdit, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentOnTypeFormatting: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	text, formatted, ok := ls.formatDocument(ctx, path, params.Options)
	if !ok {
		return nil, nil
	}
	line := int(params.Position.Line)
	hunks := lineHunks(text, formatted)
	switch params.Ch {
	case "}":
		open, ok := openingBrace(text, offsetForPosition(text, params.Position)-1)
		if !ok {
			return nil, nil
		}
		return hunksTouching(hunks, int(positionForOffset(text, open).Line), line), nil
	case "\n":
		if line == 0 {
			return nil, nil
		}
		if edits, ok := ls.formatAboveCursorLine(ctx, path, params.Options, line); ok {
			return edits, nil
		}
		// The cursor's own line holds the indentation the editor just typed; rewriting it would move the cursor.
		var kept []lineHunk
		for _, h := range hunks {
			if h.beforeEnd <= line && (h.beforeStart != h.beforeEnd || h.beforeStart != line) {
				kept = append(kept, h)
			}
		}
		return hunksTouching(kept, line-1, line-1), nil
	}
	return nil, nil
}

// cursorMarker stands in for the blank line the cursor sits on, which the formatter would otherwise drop and merge into the change to the line above.
const cursorMarker = "//zirric-on-type-cursor"

// formatAboveCursorLine formats the line a newline just ended while the cursor's line is still blank, by formatting with a marker in its place and comparing only the lines above it.
func (ls *zirricLangserver) formatAboveCursorLine(ctx *glsp.Context, path string, options protocol.FormattingOptions, line int) ([]protocol.TextEdit, bool) {
	if !ls.mayFormat(ctx, path) {
		return nil, true
	}
	text, ok := ls.documentText(path)
	if !ok {
		return nil, true
	}
	lineStart := offsetForPosition(text, protocol.Position{Line: protocol.UInteger(line)})
	lineEnd := strings.IndexByte(text[lineStart:], '\n')
	if lineEnd < 0 {
		lineEnd = len(text)
	} else {
		lineEnd += lineStart
	}
	if strings.TrimSpace(text[lineStart:lineEnd]) != "" {
		return nil, false
	}
	formatted, ok := ls.formatText(ctx, path, text[:lineStart]+cursorMarker+text[lineEnd:], options)
	if !ok {
		return nil, true
	}
	marker := strings.Index(formatted, cursorMarker)
	if marker < 0 {
		return nil, true
	}
	above := formatted[:strings.LastIndexByte(formatted[:marker], '\n')+1]
	return hunksTouching(lineHunks(text[:lineStart], above), line-1, line-1), true
}

// openingBrace finds the "{" that the "}" at closing closes, skipping strings and comments.
func openingBrace(text string, closing int) (int, bool) {
	if closing < 0 || closing >= len(text) || text[closing] != '}' {
		return 0, false
	}
	var opens []int
	found, at := false, 0
	scanSyntax(text, 0, func(i int, c byte, inString bool) bool {
		if inString {
			return i < closing
		}
		switch c {
		case '{':
			opens = append(opens, i)
		case '}':
			if len(opens) == 0 {
				return i < closing
			}
			if i == closing {
				found, at = true, opens[len(opens)-1]
				return false
			}
			opens = opens[:len(opens)-1]
		}
		return i < closing
	})
	return at, found
}

// formatDocument formats path, reporting false when it is excluded, unchanged or cannot be formatted.
func (ls *zirricLangserver) formatDocument(ctx *glsp.Context, path string, options protocol.FormattingOptions) (text, formatted string, ok bool) {
	if !ls.mayFormat(ctx, path) {
		return "", "", false
	}
	text, ok = ls.documentText(path)
	if !ok {
		return "", "", false
	}
	formatted, ok = ls.formatText(ctx, path, text, options)
	if !ok || formatted == text {
		// Returning an empty edit would mark a clean buffer dirty.
		return "", "", false
	}
	return text, formatted, true
}

// mayFormat reports whether path may be rewritten at all.
func (ls *zirricLangserver) mayFormat(ctx *glsp.Context, path string) bool {
	// A Cavefile that does not parse may declare excludes we cannot see, so stop rather than rewrite a file meant to be left alone.
	if cavefile, broken := ls.cavefileIsUnreadable(); broken {
		ls.logMessage(ctx, "not formatting %s: %s is malformed, so its formatting excludes cannot be read", path, cavefile)
		return false
	}

	if ls.formattingExcludes().Match(path) {
		ls.logMessage(ctx, "not formatting %s: excluded by @cave.FormattingExcludes", path)
		return false
	}

	return true
}

func (ls *zirricLangserver) formatText(ctx *glsp.Context, path, text string, options protocol.FormattingOptions) (string, bool) {
	formatted, err := codefmt.String(path, text, codefmt.DefaultOptions().FromLSP(options))
	if err != nil {
		// Reporting this as an error would raise a dialog on every save of a half-typed buffer.
		ls.logMessage(ctx, "not formatting %s: %v", path, err)
		return "", false
	}
	return formatted, true
}

// cavefileIsUnreadable reports a Cavefile that fails to parse; having none at all is fine.
func (ls *zirricLangserver) cavefileIsUnreadable() (string, bool) {
	path := orchestra.DefaultCavefileName
	if ls.orch != nil {
		if p := ls.orch.CavefilePath(); p != "" {
			path = p
		}
	}
	if ls.fs == nil {
		return "", false
	}
	if _, err := ls.fs.Stat(path); err != nil {
		return "", false
	}
	_, parseErrs, _, err := ls.parseCavefileModule(path)
	if err != nil {
		return path, true
	}
	for _, errs := range parseErrs {
		if len(errs) > 0 {
			return path, true
		}
	}
	return "", false
}

// formattingExcludes is empty without a usable Cavefile, so formatting still works.
func (ls *zirricLangserver) formattingExcludes() codefmt.Excludes {
	if ls.orch == nil {
		return nil
	}
	return codefmt.Excludes(ls.orch.Cavefile().FormattingExcludes)
}

// documentText prefers the open buffer, which may hold unsaved edits.
func (ls *zirricLangserver) documentText(path string) (string, bool) {
	if snapshot, ok := ls.docs.Snapshot(path); ok {
		return snapshot.Text, true
	}
	if ls.fs == nil {
		return "", false
	}
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return "", false
	}
	return text, true
}

// minimalEdit replaces only the changed lines, since a whole-document edit discards folding and cursor state in several editors.
func minimalEdit(before, after string) protocol.TextEdit {
	beforeLines := strings.SplitAfter(before, "\n")
	afterLines := strings.SplitAfter(after, "\n")

	prefix := 0
	for prefix < len(beforeLines) && prefix < len(afterLines) &&
		beforeLines[prefix] == afterLines[prefix] {
		prefix++
	}

	suffix := 0
	for suffix < len(beforeLines)-prefix && suffix < len(afterLines)-prefix &&
		beforeLines[len(beforeLines)-1-suffix] == afterLines[len(afterLines)-1-suffix] {
		suffix++
	}

	start := 0
	for _, line := range beforeLines[:prefix] {
		start += len(line)
	}
	end := len(before)
	for _, line := range beforeLines[len(beforeLines)-suffix:] {
		end -= len(line)
	}

	replacement := strings.Join(afterLines[prefix:len(afterLines)-suffix], "")

	return protocol.TextEdit{
		Range:   rangeForOffsets(before, start, end),
		NewText: replacement,
	}
}

// lineHunk is one run of changed lines: before's lines [beforeStart, beforeEnd) become the edit's text.
type lineHunk struct {
	beforeStart, beforeEnd int
	edit                   protocol.TextEdit
}

// maxDiffCells bounds the line diff's table; past it the changes are reported as one hunk.
const maxDiffCells = 4_000_000

// lineHunks splits the change from before to after into separate runs of changed lines.
func lineHunks(before, after string) []lineHunk {
	a := strings.SplitAfter(before, "\n")
	b := strings.SplitAfter(after, "\n")

	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	ma, mb := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]

	offsets := make([]int, len(a)+1)
	for i, line := range a {
		offsets[i+1] = offsets[i] + len(line)
	}
	hunk := func(aStart, aEnd int, lines []string) lineHunk {
		return lineHunk{
			beforeStart: aStart,
			beforeEnd:   aEnd,
			edit: protocol.TextEdit{
				Range:   rangeForOffsets(before, offsets[aStart], offsets[aEnd]),
				NewText: strings.Join(lines, ""),
			},
		}
	}
	if len(ma) == 0 && len(mb) == 0 {
		return nil
	}
	if (len(ma)+1)*(len(mb)+1) > maxDiffCells {
		return []lineHunk{hunk(prefix, prefix+len(ma), mb)}
	}

	// lcs[i][j] is the longest common subsequence of ma[i:] and mb[j:].
	lcs := make([][]int, len(ma)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(mb)+1)
	}
	for i := len(ma) - 1; i >= 0; i-- {
		for j := len(mb) - 1; j >= 0; j-- {
			if ma[i] == mb[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	var hunks []lineHunk
	i, j := 0, 0
	for i < len(ma) || j < len(mb) {
		if i < len(ma) && j < len(mb) && ma[i] == mb[j] {
			i++
			j++
			continue
		}
		si, sj := i, j
		for i < len(ma) || j < len(mb) {
			if i < len(ma) && j < len(mb) && ma[i] == mb[j] {
				break
			}
			if j == len(mb) || (i < len(ma) && lcs[i+1][j] >= lcs[i][j+1]) {
				i++
			} else {
				j++
			}
		}
		if i-si == j-sj {
			// Line for line, so each line can be applied, or left alone, on its own.
			for k := 0; k < i-si; k++ {
				hunks = append(hunks, hunk(prefix+si+k, prefix+si+k+1, mb[sj+k:sj+k+1]))
			}
			continue
		}
		hunks = append(hunks, hunk(prefix+si, prefix+i, mb[sj:j]))
	}
	return hunks
}
