package cmds

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(testCmd)
}

// defaultTestProgram is what `zirric test` runs when a project declares no task of its own.
const defaultTestProgram = `import runner = tests.runner

runner.runT()
`

// testNamePattern keeps a selected name from being anything but a dotted path, since it is spliced into generated source.
var testNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// namedTestProgram runs only the tests names select: a test's full name, or a module's.
func namedTestProgram(names []string) (string, error) {
	quoted := make([]string, len(names))
	for i, name := range names {
		if !testNamePattern.MatchString(name) {
			return "", fmt.Errorf("not a test or module name: %q", name)
		}
		quoted[i] = `"` + name + `"`
	}
	return "import runner = tests.runner\n\nrunner.runNamed([" + strings.Join(quoted, ", ") + "])\n", nil
}

var testCmd = &cobra.Command{
	Use:     "test [names...]",
	GroupID: commandGroupProject,
	Short:   "Run the project's tests",
	Long: "Run the project's tests.\n\n" +
		"A project that declares a `test` task runs that instead, arguments and all.\n" +
		"Otherwise every @tests.Test function in a module whose name ends in _t is run,\n" +
		"or, given names, only the tests they select: a test's full name such as\n" +
		"example.strings._t.testJoins, or a module's name for all of its tests.",
	Args: cobra.ArbitraryArgs,
	// A declared task owns its own flags, and they must reach it rather than be parsed away here.
	DisableFlagParsing: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		projectFS, err := cwdFS()
		if err != nil {
			return err
		}
		orch, err := newOrchestra(projectFS, currentDirPackageName())
		if err != nil {
			return err
		}

		ran, err := runTaskInstead(cmd, cmd.Name(), args)
		if ran {
			return err
		}
		program := defaultTestProgram
		if len(args) > 0 {
			if program, err = namedTestProgram(args); err != nil {
				return err
			}
		}
		return orch.RunSource(context.Background(), "test.zirr", program)
	},
}
