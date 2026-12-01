package models_test

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestToolEffectOrdering(t *testing.T) {
	order := []models.ToolEffect{models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal, models.ToolEffectDestructive}
	for i, e := range order {
		if e.Rank() != i+1 {
			t.Errorf("%s.Rank() = %d, want %d", e, e.Rank(), i+1)
		}
		if !e.Valid() {
			t.Errorf("%s is not Valid", e)
		}
	}
	if models.ToolEffectUnspecified.Rank() != models.ToolEffectDestructive.Rank() {
		t.Error("an unspecified effect must rank as destructive")
	}
	if models.ToolEffectUnspecified.Within(models.ToolEffectWriteExternal) {
		t.Error("an unspecified effect passed a write_external ceiling")
	}
	if !models.ToolEffectRead.Within(models.ToolEffectWriteLocal) || models.ToolEffectWriteExternal.Within(models.ToolEffectWriteLocal) {
		t.Error("Within does not follow the ordering")
	}
	if models.ToolEffect("mutate").Valid() {
		t.Error("an unknown effect is Valid")
	}
}
