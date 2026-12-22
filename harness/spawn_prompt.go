package harness

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

type spawnPromptSpec struct {
	ctxMode  string
	mode     string
	callerID string
	output   string
	prompt   string
}

func buildSpawnPrompt(spec spawnPromptSpec) string {
	var prefix []string
	if spec.ctxMode == contract.SpawnContextFork {
		prefix = append(prefix, "Note: You are a forked session split off mid-turn from an active conversation. Any interrupted or unfinished tool call immediately above belongs to the parent session — do not re-run it; focus only on the task below.")
	}
	if spec.mode != contract.SpawnModeWait && spec.callerID != "" {
		prefix = append(prefix, fmt.Sprintf("Origin session: %s (you can communicate with it using send if needed).", spec.callerID))
	}
	prefix = append(prefix, spawnDisciplineLine(spec.mode, spec.output))
	return strings.Join(prefix, "\n") + "\n\n" + spec.prompt
}

func spawnDisciplineLine(mode, output string) string {
	base := "Spawned session rules: Stay focused on the task below. Batch independent read/bash calls in parallel within one turn, use targeted searches instead of reading whole files, and stop as soon as you have the answer. You cannot spawn another session during this task. Do not write narration or progress text between tool calls"
	if isHelperMode(mode) {
		base += ", and do not call update_session."
	} else {
		base += "."
	}
	switch output {
	case contract.SpawnOutputNone:
		return base + " Do not write a summary or reply body; finish silently once done (if a token is required to finish, reply only OK)."
	case "":
		return base + " Emit one concise final reply at the very end with exact facts, paths, and symbols — no preamble, no filler, and no restating the prompt."
	default:
		return base + " Emit only one final reply strictly matching this required format with no extra prose: " + output
	}
}
