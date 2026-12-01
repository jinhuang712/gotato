package testkit_test

import (
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestSessionFixture(t *testing.T) {
	s := testkit.NewRecord("q", "a", "q2")
	messages := s.Messages()
	if len(messages) != 3 || messages[1].Role != models.RoleAssistant || messages[2].ID != "fixture-3" {
		t.Fatalf("fixture = %+v", messages)
	}
}
