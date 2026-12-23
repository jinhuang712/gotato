package models_test

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// Each effect is within itself and every one above it, and in none below. One
// that is not named counts as destructive.
func TestToolEffectOrdering(t *testing.T) {
	order := []models.ToolEffect{models.ToolEffectRead, models.ToolEffectWriteLocal, models.ToolEffectWriteExternal, models.ToolEffectDestructive}
	for i, e := range order {
		if !e.Valid() {
			t.Errorf("%s is not Valid", e)
		}
		for j, ceiling := range order {
			if got := e.Within(ceiling); got != (i <= j) {
				t.Errorf("%s within %s = %v", e, ceiling, got)
			}
		}
	}
	for _, e := range []models.ToolEffect{models.ToolEffectUnspecified, "mutate"} {
		if e.Within(models.ToolEffectWriteExternal) || !e.Within(models.ToolEffectDestructive) || !models.ToolEffectDestructive.Within(e) {
			t.Errorf("%q does not count as destructive", e)
		}
	}
	if models.ToolEffect("mutate").Valid() {
		t.Error("an unknown effect is Valid")
	}
}
