package langsrv

import (
	"encoding/json"
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// A client's progress token used to arrive empty, decoded into a copy by glsp, so a command's progress went nowhere.
func TestExecuteCommandKeepsTheClientsProgressToken(t *testing.T) {
	cases := []struct {
		name, params string
		want         any
	}{
		{"a string", `{"command":"zirric.test","arguments":[["proj.calc._t"]],"workDoneToken":"tok1"}`, "tok1"},
		{"an integer", `{"command":"zirric.test","workDoneToken":7}`, protocol.Integer(7)},
		{"none", `{"command":"zirric.test"}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got *protocol.ExecuteCommandParams
			method := executeCommandMethod(func(_ *glsp.Context, params *protocol.ExecuteCommandParams) (any, error) {
				got = params
				return nil, nil
			})
			if _, err := method(&glsp.Context{Params: json.RawMessage(c.params)}); err != nil {
				t.Fatal(err)
			}
			if got.Command != "zirric.test" {
				t.Errorf("command = %q", got.Command)
			}
			if c.want == nil {
				if got.WorkDoneToken != nil {
					t.Errorf("expected no token, got %#v", got.WorkDoneToken)
				}
				return
			}
			if got.WorkDoneToken == nil || got.WorkDoneToken.Value != c.want {
				t.Errorf("token = %#v, want %#v", got.WorkDoneToken, c.want)
			}
		})
	}
}
