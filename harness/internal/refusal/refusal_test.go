package refusal

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestARefusalKeepsItsCodeAndItsSentinel(t *testing.T) {
	missing := models.ErrorOf(models.CodeNotFound, "shop: not found")
	other := models.ErrorOf(models.CodeNotFound, "shop: another")
	err := Because(missing, "no %q here", "tea")
	if !errors.Is(err, missing) || errors.Is(err, other) || !models.IsCode(err, models.CodeNotFound) {
		t.Errorf("%v is not the one sentinel with its code", err)
	}
	if got := Text(err); got != `shop: not found: no "tea" here` {
		t.Errorf("Text = %q", got)
	}
	if got := Text(fmt.Errorf("outer: %w", err)); got != `outer: shop: not found: no "tea" here` {
		t.Errorf("Text of an error around it = %q", got)
	}
}
