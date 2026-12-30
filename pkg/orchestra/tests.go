package orchestra

import (
	"fmt"
	"regexp"
	"strings"
)

// DefaultTestProgram runs every test of the project, which is what `zirric test` does when a project declares no task of its own.
const DefaultTestProgram = `import runner = tests.runner

runner.runT()
`

// testNamePattern keeps a selected name from being anything but a dotted path, since it is spliced into generated source.
var testNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// NamedTestProgram runs only the tests names select: a test's full name, or a module's.
func NamedTestProgram(names []string) (string, error) {
	quoted := make([]string, len(names))
	for i, name := range names {
		if !testNamePattern.MatchString(name) {
			return "", fmt.Errorf("not a test or module name: %q", name)
		}
		quoted[i] = `"` + name + `"`
	}
	return "import runner = tests.runner\n\nrunner.runNamed([" + strings.Join(quoted, ", ") + "])\n", nil
}
