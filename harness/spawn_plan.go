package harness

import (
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

type validatedSpawn struct {
	prompt  string
	mode    string
	ctxMode string
	model   string
	effort  string
	// presetModel is the scenario's model, which the caller did not name.
	presetModel bool
	workspace   string
	output      string
	schedKind   string
	schedExpr   string
	nextRun     time.Time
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
	schedKind, schedExpr, nextRun, errMsg := h.validateSpawnSchedule(args)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
	}
	mode, errMsg := validateSpawnMode(args.Mode, schedKind)
	if errMsg != "" {
		return validatedSpawn{}, errMsg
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
		prompt: prompt, mode: mode, ctxMode: ctxMode,
		model: strings.TrimSpace(args.Model), effort: strings.TrimSpace(args.Effort), workspace: strings.TrimSpace(args.Workspace),
		presetModel: presetModel,
		output:      output, schedKind: schedKind, schedExpr: schedExpr, nextRun: nextRun,
	}, ""
}

func validateSpawnMode(raw, schedKind string) (string, string) {
	mode := strings.TrimSpace(raw)
	if mode == "" {
		if schedKind != "" {
			return contract.SpawnModeNotify, ""
		}
		return contract.SpawnModeWait, ""
	}
	if mode != contract.SpawnModeWait && mode != contract.SpawnModeNotify && mode != contract.SpawnModeDetach {
		return "", fmt.Sprintf("invalid mode %q; use wait, notify, or detach.", mode)
	}
	if schedKind != "" && mode == contract.SpawnModeWait {
		return "", "mode='wait' cannot be combined with after, every, or cron; use mode='notify' or mode='detach'."
	}
	return mode, ""
}

func validateSpawnContext(raw string) (string, string) {
	ctxMode := strings.TrimSpace(raw)
	if ctxMode == "" {
		return contract.SpawnContextFresh, ""
	}
	if ctxMode != contract.SpawnContextFresh && ctxMode != contract.SpawnContextFork {
		return "", fmt.Sprintf("invalid context %q; use fresh or fork.", ctxMode)
	}
	return ctxMode, ""
}

func (h *Harness) validateSpawnSchedule(args contract.SpawnArgs) (kind, expr string, next time.Time, errMsg string) {
	after, every, cronExpr := strings.TrimSpace(args.After), strings.TrimSpace(args.Every), strings.TrimSpace(args.Cron)
	n := countNonEmpty(after, every, cronExpr)
	if n == 0 {
		return "", "", time.Time{}, ""
	}
	if n > 1 {
		return "", "", time.Time{}, "specify at most one of after, every, or cron."
	}
	now := h.now()
	if after != "" {
		return parseDurationSchedule("after", contract.ScheduleKindOnce, after, now)
	}
	if every != "" {
		return parseDurationSchedule("every", contract.ScheduleKindInterval, every, now)
	}
	return parseCronSchedule(cronExpr, now)
}

func countNonEmpty(values ...string) int {
	n := 0
	for _, s := range values {
		if s != "" {
			n++
		}
	}
	return n
}

func parseDurationSchedule(label, kind, raw string, now time.Time) (string, string, time.Time, string) {
	d, err := time.ParseDuration(raw)
	if err != nil || d < minScheduleInterval || d > maxAfterDelay {
		return "", "", time.Time{}, fmt.Sprintf("invalid %s duration %q (must be between %s and %s).", label, raw, minScheduleInterval, maxAfterDelay)
	}
	return kind, raw, now.Add(d), ""
}

func parseCronSchedule(cronExpr string, now time.Time) (string, string, time.Time, string) {
	parsed, err := parseCron(cronExpr)
	if err != nil {
		return "", "", time.Time{}, err.Error()
	}
	nextAt, ok := parsed.nextAfter(now)
	if !ok {
		return "", "", time.Time{}, fmt.Sprintf("cron expression %q has no upcoming trigger.", cronExpr)
	}
	return contract.ScheduleKindCron, cronExpr, nextAt, ""
}
