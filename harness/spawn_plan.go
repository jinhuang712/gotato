package harness

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
)

type validatedSpawn struct {
	// title is empty where the call gives none, and the prompt names the Session.
	title   string
	prompt  string
	mode    string
	ctxMode string
	model   string
	effort  string
	// presetModel says that model is the scenario's and not one the caller named.
	presetModel bool
	workspace   string
	output      string
	locked      bool
	// timing and first say when a schedule comes due, and first is zero for a
	// spawn that starts now.
	timing schedule.Timing
	first  time.Time
}

func (h *Harness) validateSpawn(args contract.SpawnArgs) (validatedSpawn, string) {
	prompt := strings.TrimSpace(args.Prompt)
	if prompt == "" {
		return validatedSpawn{}, "prompt is required."
	}
	presetModel, errMsg := h.applyScenario(&args)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
	}
	timing, first, errMsg := h.validateSpawnSchedule(args)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
	}
	mode, errMsg := validateSpawnMode(args.Mode, timing)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
	}
	// [CONTRACT] a detached Session is the person's conversation and has no reply for a lock to keep.
	if args.Locked && mode == contract.SpawnModeDetach {
		return validatedSpawn{}, "locked cannot be combined with mode='detach'; use mode='wait' or mode='notify'."
	}
	ctxMode, errMsg := validateSpawnContext(args.Context)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
	}
	output := strings.TrimSpace(args.Output)
	if strings.EqualFold(output, contract.SpawnOutputNone) {
		output = contract.SpawnOutputNone
	}
	return validatedSpawn{
		title: titleFrom(args.Title), prompt: prompt, mode: mode, ctxMode: ctxMode,
		model: strings.TrimSpace(args.Model), effort: strings.TrimSpace(args.Effort), workspace: strings.TrimSpace(args.Workspace),
		presetModel: presetModel,
		output:      output, locked: args.Locked, timing: timing, first: first,
	}, ""
}

func validateSpawnMode(raw string, timing schedule.Timing) (mode, errMsg string) {
	mode = strings.TrimSpace(raw)
	if mode == "" {
		if timing.Kind != "" {
			return contract.SpawnModeNotify, ""
		}
		return contract.SpawnModeWait, ""
	}
	if mode != contract.SpawnModeWait && mode != contract.SpawnModeNotify && mode != contract.SpawnModeDetach {
		return "", fmt.Sprintf("invalid mode %q; use wait, notify, or detach.", mode)
	}
	if timing.Kind != "" && mode == contract.SpawnModeWait {
		return "", "mode='wait' cannot be combined with after, every, or cron; use mode='notify' or mode='detach'."
	}
	return mode, ""
}

func validateSpawnContext(raw string) (ctxMode, errMsg string) {
	ctxMode = cmp.Or(strings.TrimSpace(raw), contract.SpawnContextFresh)
	if ctxMode != contract.SpawnContextFresh && ctxMode != contract.SpawnContextFork {
		return "", fmt.Sprintf("invalid context %q; use fresh or fork.", ctxMode)
	}
	return ctxMode, ""
}

// validateSpawnSchedule reads when the spawn is to run: its timing and the first
// time, both zero for one that starts now.
func (h *Harness) validateSpawnSchedule(args contract.SpawnArgs) (timing schedule.Timing, first time.Time, errMsg string) {
	given := slices.DeleteFunc([]schedule.Timing{
		{Kind: contract.ScheduleKindOnce, Expr: strings.TrimSpace(args.After)},
		{Kind: contract.ScheduleKindInterval, Expr: strings.TrimSpace(args.Every)},
		{Kind: contract.ScheduleKindCron, Expr: strings.TrimSpace(args.Cron)},
	}, func(t schedule.Timing) bool { return t.Expr == "" })
	switch len(given) {
	case 0:
		return schedule.Timing{}, time.Time{}, ""
	case 1:
	default:
		return schedule.Timing{}, time.Time{}, "specify at most one of after, every, or cron."
	}
	timing, errMsg = schedule.Parse(given[0].Kind, given[0].Expr)
	if errMsg != "" {
		return schedule.Timing{}, time.Time{}, errMsg
	}
	first, ok := timing.Next(time.Time{}, h.sched.now())
	if !ok {
		return schedule.Timing{}, time.Time{}, fmt.Sprintf("cron expression %q has no upcoming trigger.", timing.Expr)
	}
	return timing, first, ""
}
