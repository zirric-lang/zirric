package tui

import "embed"

// Each submodule is listed rather than matched with a wildcard, so that a _t directory is never shipped as part of the standard library.
//
//go:embed *.zirr style/*.zirr layout/*.zirr
var FS embed.FS
