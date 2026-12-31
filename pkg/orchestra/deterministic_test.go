package orchestra_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
)

// TestCompilingIsDeterministic is a regression test for #205: IDs were handed out in Go's random map order, so the same sources compiled to different bytecode.
func TestCompilingIsDeterministic(t *testing.T) {
	source := "mod main\n\nvar alpha = 1\nvar bravo = 2\nvar charlie = 3\nconst delta = alpha + bravo\nfn echo() { charlie + delta }\ndata Foxtrot { x }\nconst golf = echo()\n"
	seen := map[string]int{}
	for range 50 {
		projectFS := memfs.New()
		writeFile(t, projectFS, "main.zirr", source)
		bytecode, _, err := newTestOrchestra(t, projectFS, "project").CompileForDebugging(context.Background(), "main.zirr")
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.New()
		_, _ = fmt.Fprint(hash, bytecode.Instructions.String())
		for _, global := range bytecode.Globals {
			if global != nil {
				_, _ = fmt.Fprint(hash, "|", global.Instructions.String())
			}
		}
		seen[fmt.Sprintf("%x", hash.Sum(nil))]++
	}
	if len(seen) != 1 {
		t.Errorf("expected one bytecode for 50 compiles of the same source, got %d", len(seen))
	}
}
