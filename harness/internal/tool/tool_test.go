package tool

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

type args struct {
	Path string `json:"path"`
}

// A spec has the schema of its struct, and only a sequential one says so.
func TestSpecDescribesItsArguments(t *testing.T) {
	spec := Spec[args]("look", "Looks.", models.ToolEffectWriteLocal)
	if spec.ID != "look" || spec.Description != "Looks." || spec.Effect != models.ToolEffectWriteLocal || spec.Sequential {
		t.Errorf("spec = %+v", spec)
	}
	if !strings.Contains(string(spec.InputSchema), `"path"`) {
		t.Errorf("schema = %s", spec.InputSchema)
	}
	if !Sequential(spec).Sequential {
		t.Error("Sequential did not mark the spec")
	}
}

// Arguments that do not decode are told to the model.
func TestDecodeTellsWhatIsWrong(t *testing.T) {
	var got args
	if failure := Decode(models.ToolUse{Arguments: []byte(`{"path":"a"}`)}, &got); failure != "" || got.Path != "a" {
		t.Errorf("Decode = %q, args %+v", failure, got)
	}
	if failure := Decode(models.ToolUse{Arguments: []byte(`{"path":1}`)}, &got); !strings.HasPrefix(failure, "The arguments are not valid: ") {
		t.Errorf("Decode of a bad path = %q", failure)
	}
}
