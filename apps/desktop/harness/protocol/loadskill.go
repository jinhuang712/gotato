package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/registry"
	"github.com/jinhuang712/gotato/gotato"
)

const loadSkillDescription = "Load the instructions of a skill from the list of skills. " +
	"Load a skill before you follow it."

// loadSkill reads skills from the snapshot a Session's Run pinned.
type loadSkill struct {
	spec   gotato.ToolSpec
	pinned func(gotato.SessionID) *registry.Snapshot
}

// LoadSkill returns a skill's body from the snapshot the calling Session's
// Run pinned.
func LoadSkill(pinned func(gotato.SessionID) *registry.Snapshot) gotato.Tool {
	// The spec and its schema come from a function tool; Execute is this
	// type's own, since it needs the calling Session.
	schema, err := gotato.NewFuncTool(contract.ToolLoadSkill, loadSkillDescription,
		func(context.Context, contract.LoadSkillArgs) (string, error) { return "", nil })
	// [IMPORTANT] the argument struct is fixed in code, so a schema error is a programming error.
	if err != nil {
		panic(fmt.Sprintf("protocol: build %s: %v", contract.ToolLoadSkill, err))
	}
	spec := schema.Spec()
	spec.Effect = gotato.ToolEffectRead
	return &loadSkill{spec: spec, pinned: pinned}
}

// Spec implements gotato.Tool.
func (t *loadSkill) Spec() gotato.ToolSpec { return t.spec }

// Execute implements gotato.Tool.
func (t *loadSkill) Execute(_ context.Context, use gotato.ToolUse, _ gotato.ToolProgressFunc) (gotato.ToolResult, error) {
	var args contract.LoadSkillArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failed("The arguments are not valid JSON: give {\"name\": \"...\"}."), nil
	}
	snap := t.pinned(use.SessionID)
	// [CONTRACT] a skill is read only from the snapshot the Run pinned.
	if snap == nil {
		return failed("No skills are available to this Session."), nil
	}
	body, err := snap.SkillBody(args.Name)
	if err != nil {
		return failed(unknownSkill(args.Name, snap)), nil
	}
	return ok(body, map[string]string{contract.MetaSkill: args.Name}), nil
}

// unknownSkill names the skills that exist.
func unknownSkill(name string, snap *registry.Snapshot) string {
	if len(snap.Skills) == 0 {
		return fmt.Sprintf("There is no skill named %q, and no skills exist.", name)
	}
	names := make([]string, len(snap.Skills))
	for i, skill := range snap.Skills {
		names[i] = skill.Name
	}
	return fmt.Sprintf("There is no skill named %q. The skills are: %s.", name, strings.Join(names, ", "))
}

var _ gotato.Tool = (*loadSkill)(nil)
