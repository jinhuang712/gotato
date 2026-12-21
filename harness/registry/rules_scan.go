package registry

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/rules"
)

// scanAtomicRules discovers Gotato-specific atomic rule files across global,
// workspace, and bound-folder layers, sorted deterministically.
func scanAtomicRules(globalDir, workspace string, named *Named) (found []rules.Rule, problems []string) {
	if globalDir != "" {
		g, probs := rules.ScanDir(rules.LayerGlobal, globalDir)
		found = append(found, g...)
		problems = append(problems, probs...)
	}
	if workspace != "" {
		w, probs := rules.ScanDir(rules.LayerWorkspace, workspace)
		found = append(found, w...)
		problems = append(problems, probs...)
	}
	if named != nil {
		for _, f := range named.Folders {
			if f.Missing {
				continue
			}
			b, probs := rules.ScanDir(rules.LayerFolder, f.Dir)
			found = append(found, b...)
			problems = append(problems, probs...)
		}
	}
	rules.Sort(found)
	return found, problems
}

// atomicRulesStamp fingerprints atomic rules by key, path, and raw content
// revision so same-size edits with preserved timestamps always trigger rebuild.
func atomicRulesStamp(list []rules.Rule) string {
	var b strings.Builder
	for _, r := range list {
		b.WriteString(r.Key)
		b.WriteByte('\x00')
		b.WriteString(r.Path)
		b.WriteByte('\x00')
		b.WriteString(r.Revision)
		b.WriteByte('\n')
	}
	return b.String()
}

// populateAtomicRules indexes discovered atomic rules and their version maps on snap.
func populateAtomicRules(snap *Snapshot, list []rules.Rule) {
	snap.AtomicRules = list
	snap.AtomicRuleVersions = map[string]string{}
	snap.PathRuleVersions = map[string]string{}
	snap.atomicRulesByKey = map[string]rules.Rule{}
	for _, r := range list {
		snap.atomicRulesByKey[r.Key] = r
		if !r.Active() {
			continue
		}
		if r.IsPathScoped() {
			snap.PathRuleVersions[r.Key] = r.Hash
		} else {
			snap.AtomicRuleVersions[r.Key] = r.Hash
		}
	}
}

// parseSourceAtomicRules parses atomic rule documents supplied by a custom Source.
func parseSourceAtomicRules(docs []AtomicRuleDoc) (found []rules.Rule, problems []string) {
	for _, d := range docs {
		if !rules.ValidateLayer(d.Layer) {
			problems = append(problems, fmt.Sprintf("%s: unsupported rule layer %q", d.Path, d.Layer))
			continue
		}
		if err := rules.ValidSlug(d.Slug); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", d.Path, err))
			continue
		}
		parsed, err := rules.Parse(d.Content)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", d.Path, err))
			continue
		}
		parsed.Layer = d.Layer
		parsed.Slug = d.Slug
		parsed.Source = d.Source
		parsed.Path = d.Path
		parsed.Key = rules.RuleKey(d.Layer, d.Source, d.Slug)
		parsed.Hash = parsed.ContentHash()
		found = append(found, parsed)
	}
	rules.Sort(found)
	return found, problems
}
