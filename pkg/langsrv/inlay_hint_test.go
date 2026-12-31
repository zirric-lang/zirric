package langsrv

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func inlayHintsFor(t *testing.T, ls *zirricLangserver, path string, r protocol.Range) []string {
	t.Helper()
	hints, err := ls.textDocumentInlayHint(nil, &inlayHintParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)},
		Range:        r,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range hints {
		got = append(got, fmt.Sprintf("%d:%d %s", h.Position.Line, h.Position.Character, h.Label))
	}
	return got
}

func TestInlayHints(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"util/util.zirr": "mod util\n\nfn scale(value, factor) -> Int { value }\n",
		"main.zirr": "mod main\n\nimport util\n\ndata Person {\n\tname: String\n\tage: Int\n}\n\nfn greet(person: Person, loud) -> String { \"hi\" }\n\n" +
			"const alice = Person(\"Alice\", 30)\nconst greeting = greet(alice, true)\nconst person = alice\nconst again = greet(person, false)\nconst big = util.scale(2, 3)\nconst noArgs = Person()\n",
	})
	all := protocol.Range{End: protocol.Position{Line: 100}}
	want := []string{
		"11:21 name:", "11:30 age:",
		"12:14 : String", "12:23 person:", "12:30 loud:",
		"14:11 : String", "14:28 loud:",
		"15:9 : Int", "15:23 value:", "15:26 factor:",
	}
	if diff := cmp.Diff(want, inlayHintsFor(t, ls, "main.zirr", all)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}

	onlyLine12 := protocol.Range{Start: protocol.Position{Line: 12}, End: protocol.Position{Line: 13}}
	if diff := cmp.Diff([]string{"12:14 : String", "12:23 person:", "12:30 loud:"}, inlayHintsFor(t, ls, "main.zirr", onlyLine12)); diff != "" {
		t.Errorf("within a range (-want +got):\n%s", diff)
	}
}

// An empty string literal has an empty token literal, which used to leave the argument without a span and so without a hint.
func TestInlayHintsNameAnEmptyStringArgument(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"main.zirr": "mod main\n\ndata Ctx {\n\tmode\n\tprefix\n\tsuffix\n}\n\nconst c = Ctx(\n\t\"normal\",\n\t\"\",\n\t\"\",\n)\nconst d = Ctx(\"\", \"x\", \"\")\n",
	})
	all := protocol.Range{End: protocol.Position{Line: 100}}
	want := []string{
		"9:1 mode:", "10:1 prefix:", "11:1 suffix:",
		"13:14 mode:", "13:18 prefix:", "13:23 suffix:",
	}
	if diff := cmp.Diff(want, inlayHintsFor(t, ls, "main.zirr", all)); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}
