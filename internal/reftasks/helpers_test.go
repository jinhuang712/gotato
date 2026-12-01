package reftasks_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// play runs a task on a plain live Session and returns its Record and each Run's
// final text.
func play(t *testing.T, task reftasks.Task) (*record.Record, []string) {
	t.Helper()
	s := record.New()
	for _, message := range task.History {
		if err := s.Append(message); err != nil {
			t.Fatal(err)
		}
	}
	options := []core.SessionOption{
		core.WithModel(task.Model),
		core.WithInstruction(task.Instruction),
		core.WithTranscript(s),
	}
	for _, tool := range task.Tools {
		options = append(options, core.WithTools(tool))
	}
	for _, set := range task.ToolSets {
		switch set.Mode {
		case profile.ToolSetFolded:
			options = append(options, core.WithFoldedToolSet(set.Set))
		case profile.ToolSetActive:
			options = append(options, core.WithActiveToolSet(set.Set))
		default:
			options = append(options, core.WithToolSet(set.Set))
		}
	}
	if task.Limits != nil {
		options = append(options, core.WithLimits(*task.Limits))
	}
	agent, err := core.NewSession(context.Background(), options...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	var answers []string
	for _, prompt := range task.Prompts {
		result, err := agent.Prompt(context.Background(), models.UserMessage(prompt))
		if err != nil {
			t.Fatalf("%s: %q: %v", task.Name, prompt, err)
		}
		answers = append(answers, models.TextOf(*result.FinalMessage))
	}
	return s, answers
}
