package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
)

// Versions are the rule files, by path, and the skills, by name, that a Run
// is given, each with a version that changes with its text. A Session keeps
// those of its last Run in its metadata, so any Daemon sees what changed.
type Versions struct {
	Rules  map[string]string `json:"rules,omitempty"`
	Skills map[string]string `json:"skills,omitempty"`
}

// noteConfigChange tells the model of the Run about to start which rule files
// changed since the Messages above it were written, and which skills that its
// Context holds. given are the encoded Versions those Messages were written
// with. It returns the Versions to keep with the Run, or "" when the Session
// keeps them already. The caller holds the Session's reservation.
func (h *Harness) noteConfigChange(ctx context.Context, id, given string) string {
	if h.cfg.Versions == nil {
		return ""
	}
	now := h.cfg.Versions(models.SessionID(id))
	encoded, err := json.Marshal(now)
	if err != nil {
		return ""
	}
	var before Versions
	// With no Versions given, no Run above kept any: nothing to compare.
	if given != "" && given != string(encoded) && json.Unmarshal([]byte(given), &before) == nil {
		for _, letter := range h.configLetters(ctx, id, before, now) {
			// [LIMITATION] a letter the runtime refuses is dropped: it is not worth refusing the prompt for.
			_ = h.office.Send(ctx, letter)
		}
	}
	if string(encoded) == h.lastVersions(id) {
		return ""
	}
	return string(encoded)
}

// lastVersions are the encoded Versions of the Session's last Run, or none.
func (h *Harness) lastVersions(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil {
		return f.versions
	}
	return ""
}

// givenAbove returns the encoded Versions that the last Message the Context
// holds after going back was written with, or none when it holds only
// Segments: the metadata stays as it is when a Session goes back, so it names
// those of a Run that may be left behind.
func givenAbove(rewound core.SessionRewound, events []core.Event) string {
	if len(rewound.Tail) == 0 {
		return ""
	}
	last, given := rewound.Tail[len(rewound.Tail)-1].Number, ""
	for _, event := range events {
		if event.Head().Number > last {
			break
		}
		switch e := event.(type) {
		case core.SessionCreated:
			given = e.Metadata[contract.SessionVersions]
		case core.MetadataChanged:
			if e.Key == contract.SessionVersions {
				given = e.Value
			}
		}
	}
	return given
}

// configLetters are the letters of what changed from before to now: one for
// each rule file, and one for each skill the Session's Context holds.
func (h *Harness) configLetters(ctx context.Context, id string, before, now Versions) []postoffice.Letter {
	var letters []postoffice.Letter
	rules := changes(before.Rules, now.Rules)
	for _, path := range slices.Sorted(maps.Keys(rules)) {
		letters = append(letters, postoffice.RulesChanged(id, path, rules[path]))
	}
	skills := changes(before.Skills, now.Skills)
	if len(skills) == 0 {
		return letters
	}
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return letters
	}
	loaded := loadedSkills(doc.Messages)
	for _, name := range slices.Sorted(maps.Keys(skills)) {
		change := skills[name]
		if change == postoffice.Added {
			// A loaded skill that is new was removed for a while and is back.
			change = postoffice.Changed
		}
		if loaded[name] {
			letters = append(letters, postoffice.SkillChanged(id, name, change))
		}
	}
	return letters
}

// changes names what differs between two sets of versions, and how.
func changes(before, now map[string]string) map[string]postoffice.Change {
	out := map[string]postoffice.Change{}
	for name, version := range now {
		old, had := before[name]
		switch {
		case !had:
			out[name] = postoffice.Added
		case old != version:
			out[name] = postoffice.Changed
		}
	}
	for name := range before {
		if _, has := now[name]; !has {
			out[name] = postoffice.Removed
		}
	}
	return out
}

// loadedSkills names the skills whose text messages hold. A compaction takes
// the text out, and the model then loads the skill again by itself.
func loadedSkills(messages []models.Message) map[string]bool {
	loaded := map[string]bool{}
	for _, message := range messages {
		if result := message.ToolResult; result != nil && result.Status == models.ToolResultStatusOK && result.Metadata[contract.MetaSkill] != "" {
			loaded[result.Metadata[contract.MetaSkill]] = true
		}
	}
	return loaded
}
