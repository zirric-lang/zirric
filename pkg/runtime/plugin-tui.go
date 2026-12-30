package runtime

import (
	"fmt"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
)

var (
	_ ExternPlugin = &TuiLayoutPlugin{}
	_ ExternPlugin = &TuiStylePlugin{}
)

// TuiLayoutPlugin measures and cuts text by the cells it occupies on screen, which needs the host's Unicode tables.
type TuiLayoutPlugin struct{}

func (*TuiLayoutPlugin) Module() string { return "tui.layout" }

// Bind implements ExternPlugin.
func (*TuiLayoutPlugin) Bind(ctx BindContext, module *ast.SymbolTable, decl *ast.Symbol) RuntimeValue {
	switch decl.Name {
	case "_cells":
		return MakeExternFunc(decl, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			text, err := stringArg("tui.layout._cells", args[0])
			if err != nil {
				return nil, err
			}
			return Int(displayWidth(text)), nil
		})
	case "_cut":
		return MakeExternFunc(decl, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			text, err := stringArg("tui.layout._cut", args[0])
			if err != nil {
				return nil, err
			}
			width, ok := args[1].(Int)
			if !ok {
				return nil, fmt.Errorf("tui.layout._cut expects an Int width, got %s", TypeName(args[1]))
			}
			return String(cutCells(text, int(width))), nil
		})
	}
	return nil
}

// TuiStylePlugin rewrites the style sequences tui.style writes, which needs both a scan and the default value of every one of the 256 colors.
type TuiStylePlugin struct{}

func (*TuiStylePlugin) Module() string { return "tui.style" }

// Bind implements ExternPlugin.
func (*TuiStylePlugin) Bind(ctx BindContext, module *ast.SymbolTable, decl *ast.Symbol) RuntimeValue {
	switch decl.Name {
	case "fit":
		return MakeExternFunc(decl, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			text, err := stringArg("tui.style.fit", args[0])
			if err != nil {
				return nil, err
			}
			palette := TypeName(args[1])
			if !isPalette(palette) {
				return nil, fmt.Errorf("tui.style.fit expects a terminal.Palette, got %s", palette)
			}
			return String(fitStyles(text, palette)), nil
		})
	}
	return nil
}

func isPalette(name string) bool {
	switch name {
	case palettePlain, paletteMonochrome, paletteAnsi16, paletteAnsi256, paletteTrueColor:
		return true
	}
	return false
}

func stringArg(name string, value RuntimeValue) (string, error) {
	text, ok := value.(String)
	if !ok {
		return "", fmt.Errorf("%s expects a String, got %s", name, TypeName(value))
	}
	return string(text), nil
}
