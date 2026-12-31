package langsrv

import (
	"encoding/json"
	"errors"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// glsp only speaks LSP 3.16, so the methods 3.17 added are served here, ahead of its handler.

const methodTextDocumentInlayHint = "textDocument/inlayHint"

// extendedHandler answers the 3.17 methods in methods and hands everything else to base.
type extendedHandler struct {
	base    *protocol.Handler
	methods map[string]func(ctx *glsp.Context) (any, error)
	// onInitialize sees the raw initialize params, whose 3.17 client capabilities glsp's types drop.
	onInitialize func(params json.RawMessage)
}

func (h *extendedHandler) Handle(ctx *glsp.Context) (r any, validMethod bool, validParams bool, err error) {
	if ctx.Method == protocol.MethodInitialize && h.onInitialize != nil {
		h.onInitialize(ctx.Params)
	}
	method, ok := h.methods[ctx.Method]
	if !ok {
		return h.base.Handle(ctx)
	}
	if !h.base.IsInitialized() {
		return nil, true, true, errors.New("server not initialized")
	}
	r, err = method(ctx)
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
		return nil, true, false, err
	}
	return r, true, true, err
}

// typedMethod decodes a method's params before calling it.
func typedMethod[P any, R any](fn func(ctx *glsp.Context, params *P) (R, error)) func(ctx *glsp.Context) (any, error) {
	return func(ctx *glsp.Context) (any, error) {
		var params P
		if err := json.Unmarshal(ctx.Params, &params); err != nil {
			return nil, err
		}
		return fn(ctx, &params)
	}
}

// executeCommandMethod decodes a command's params with the client's progress token intact. glsp decodes a ProgressToken through UnmarshalJSON on a value receiver, which fills a copy and leaves the token empty, so every command reported its progress nowhere.
func executeCommandMethod(fn func(ctx *glsp.Context, params *protocol.ExecuteCommandParams) (any, error)) func(ctx *glsp.Context) (any, error) {
	return func(ctx *glsp.Context) (any, error) {
		var params protocol.ExecuteCommandParams
		if err := json.Unmarshal(ctx.Params, &params); err != nil {
			return nil, err
		}
		token, err := progressToken(ctx.Params)
		if err != nil {
			return nil, err
		}
		params.WorkDoneToken = token
		return fn(ctx, &params)
	}
}

// progressToken reads the workDoneToken of a request's params, an integer or a string, or nil when there is none.
func progressToken(raw json.RawMessage) (*protocol.ProgressToken, error) {
	var params struct {
		WorkDoneToken json.RawMessage `json:"workDoneToken"`
	}
	if err := json.Unmarshal(raw, &params); err != nil || len(params.WorkDoneToken) == 0 || string(params.WorkDoneToken) == "null" {
		return nil, err
	}
	var number protocol.Integer
	if err := json.Unmarshal(params.WorkDoneToken, &number); err == nil {
		return &protocol.ProgressToken{Value: number}, nil
	}
	var text string
	if err := json.Unmarshal(params.WorkDoneToken, &text); err != nil {
		return nil, err
	}
	return &protocol.ProgressToken{Value: text}, nil
}

// serverCapabilities adds the 3.17 capabilities to glsp's.
type serverCapabilities struct {
	protocol.ServerCapabilities
	InlayHintProvider     any `json:"inlayHintProvider,omitempty"`
	TypeHierarchyProvider any `json:"typeHierarchyProvider,omitempty"`
	DiagnosticProvider    any `json:"diagnosticProvider,omitempty"`
}

type initializeResult struct {
	Capabilities serverCapabilities                   `json:"capabilities"`
	ServerInfo   *protocol.InitializeResultServerInfo `json:"serverInfo,omitempty"`
}

type inlayHintParams struct {
	TextDocument protocol.TextDocumentIdentifier `json:"textDocument"`
	Range        protocol.Range                  `json:"range"`
}

type inlayHintKind int

const (
	inlayHintKindType      inlayHintKind = 1
	inlayHintKindParameter inlayHintKind = 2
)

type inlayHint struct {
	Position     protocol.Position `json:"position"`
	Label        string            `json:"label"`
	Kind         inlayHintKind     `json:"kind,omitempty"`
	PaddingLeft  bool              `json:"paddingLeft,omitempty"`
	PaddingRight bool              `json:"paddingRight,omitempty"`
}
