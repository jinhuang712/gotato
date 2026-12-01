package core_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
)

func TestToolEffectOrdering(t *testing.T) {
	order := []core.ToolEffect{core.ToolEffectRead, core.ToolEffectWriteLocal, core.ToolEffectWriteExternal, core.ToolEffectDestructive}
	for i, e := range order {
		if e.Rank() != i+1 {
			t.Errorf("%s.Rank() = %d, want %d", e, e.Rank(), i+1)
		}
		if !e.Valid() {
			t.Errorf("%s is not Valid", e)
		}
	}
	if core.ToolEffectUnspecified.Rank() != core.ToolEffectDestructive.Rank() {
		t.Error("an unspecified effect must rank as destructive")
	}
	if core.ToolEffectUnspecified.Within(core.ToolEffectWriteExternal) {
		t.Error("an unspecified effect passed a write_external ceiling")
	}
	if !core.ToolEffectRead.Within(core.ToolEffectWriteLocal) || core.ToolEffectWriteExternal.Within(core.ToolEffectWriteLocal) {
		t.Error("Within does not follow the ordering")
	}
	if core.ToolEffect("mutate").Valid() {
		t.Error("an unknown effect is Valid")
	}
}
