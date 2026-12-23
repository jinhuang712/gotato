package harness

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// builtInScenarios are the kinds of work a Session is spawned for that the
// harness names itself. They preset nothing, so each runs on the caller's
// model and effort until the person's models file says otherwise.
var builtInScenarios = map[string]string{
	"advising":      "get a second opinion on a hard decision",
	"code-review":   "review a change for mistakes",
	"investigation": "find the cause of a problem",
	"plan-review":   "check a plan before it is carried out",
	"reading":       "read large files and report what the task needs from them",
	"search":        "find files, code or facts spread over many places",
}

// scenarios are the scenarios a spawn can name.
func (h *Harness) scenarios() map[string]contract.Scenario {
	all := h.allScenarios()
	maps.DeleteFunc(all, func(_ string, s contract.Scenario) bool { return s.Disabled })
	return all
}

// allScenarios are the built-in scenarios with the person's put over them by
// name, the disabled ones included.
func (h *Harness) allScenarios() map[string]contract.Scenario {
	merged := make(map[string]contract.Scenario, len(builtInScenarios))
	for name, description := range builtInScenarios {
		merged[name] = contract.Scenario{Description: description}
	}
	for name, stated := range h.models.Scenarios() {
		stated.Description = cmp.Or(stated.Description, merged[name].Description)
		merged[name] = stated
	}
	return merged
}

// listScenarios answers GET RouteScenarios.
func (h *Harness) listScenarios(w http.ResponseWriter, _ *http.Request) {
	all, answer := h.allScenarios(), contract.ScenarioList{Scenarios: []contract.NamedScenario{}}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		_, builtIn := builtInScenarios[name]
		answer.Scenarios = append(answer.Scenarios, contract.NamedScenario{Name: name, BuiltIn: builtIn, Scenario: all[name]})
	}
	WriteJSON(w, http.StatusOK, answer)
}

// setScenario answers POST RouteScenarios.
func (h *Harness) setScenario(w http.ResponseWriter, r *http.Request) {
	var body contract.NamedScenario
	if !DecodeJSON(w, r, &body) {
		return
	}
	// A Client sends back the description it listed, which is not the person's own.
	if body.Description == builtInScenarios[body.Name] {
		body.Description = ""
	}
	h.changed(w, h.models.SetScenario(body))
}

// applyScenario fills the arguments a spawn leaves out from the scenario it
// names, and reports whether the model is the scenario's. What the call states
// wins, and a call that names a model takes no effort from the scenario, since
// that effort was chosen for another model.
func (h *Harness) applyScenario(args *contract.SpawnArgs) (presetModel bool, errMsg string) {
	name := strings.TrimSpace(args.Scenario)
	if name == "" {
		return false, ""
	}
	known := h.scenarios()
	s, ok := known[name]
	if !ok {
		return false, "There is no scenario " + name + ". Nothing was started. Leave scenario out, or name one of: " + strings.Join(slices.Sorted(maps.Keys(known)), ", ") + "."
	}
	args.Context = cmp.Or(args.Context, s.Context)
	if args.Model != "" {
		return false, ""
	}
	args.Model, args.Effort = s.Model, cmp.Or(args.Effort, s.Effort)
	return s.Model != "", ""
}

// presetHint is what a failure adds when the scenario presets the model, so the
// caller knows that it can name another.
func (l spawnLaunch) presetHint() string {
	if !l.plan.presetModel {
		return ""
	}
	return "\nIt ran on " + l.model + ", which the scenario presets. Set model and effort yourself to run it on others."
}

// renderScenarios is the block that tells the model which scenarios there are,
// what each presets, and the command whose help says how to change them.
func renderScenarios(scenarios map[string]contract.Scenario) string {
	var b strings.Builder
	b.WriteString("Kinds of work to spawn a session for. Name one in spawn's scenario:")
	for _, name := range slices.Sorted(maps.Keys(scenarios)) {
		s := scenarios[name]
		b.WriteString("\n- " + contract.Inline(name))
		if preset := presetOf(s); preset != "" {
			b.WriteString(" (" + preset + ")")
		}
		if s.Description != "" {
			b.WriteString(": " + strings.Join(strings.Fields(s.Description), " "))
		}
	}
	b.WriteString("\nA scenario runs on your model and effort unless it presets others. gotato config scenarios --help shows how to change or add one.")
	return contract.LineBlock("scenarios", b.String())
}

// presetOf names what a scenario presets, or nothing.
func presetOf(s contract.Scenario) string {
	var parts []string
	if s.Context != "" {
		parts = append(parts, s.Context)
	}
	if s.Model != "" {
		parts = append(parts, s.Model)
	}
	if s.Effort != "" {
		parts = append(parts, "effort "+s.Effort)
	}
	return strings.Join(parts, ", ")
}

// contextVersions are the Versions of a Session's pinned configuration, with
// the scenarios added for a Session that can spawn.
func (h *Harness) contextVersions(id string) (Versions, error) {
	if h.cfg.Versions == nil {
		return Versions{}, nil
	}
	now := h.cfg.Versions(models.SessionID(id))
	if now.ContextText == "" {
		return now, nil
	}
	if off, err := h.SubagentsDisabled(models.SessionID(id)); off || err != nil {
		return now, err
	}
	now.ScenariosText = renderScenarios(h.scenarios())
	sum := sha256.Sum256([]byte(now.ScenariosText))
	now.Scenarios = hex.EncodeToString(sum[:scenarioVersionBytes])
	now.ContextText += "\n" + now.ScenariosText
	return now, nil
}

// scenarioVersionBytes is how much of the block's SHA-256 its version keeps.
const scenarioVersionBytes = 6
