package contract

import "strings"

// SessionAgent is the metadata key that holds the profile a Session runs with
// (ProfileName). The runtime's Runner owns the key and writes it.
const SessionAgent = "gotato.agent"

// ProfileSeparator joins a model and an effort into the name of a profile. No
// effort holds it.
const ProfileSeparator = "@"

// ProfileName names the profile of a model and an effort.
func ProfileName(model, effort string) string { return model + ProfileSeparator + effort }

// ParseProfile reads the model and the effort of a profile name. It splits on
// the last separator, since a model's ID can hold one (such as Vertex AI's).
func ParseProfile(name string) (model, effort string) {
	model, effort, _ = strings.CutLast(name, ProfileSeparator)
	return model, effort
}
