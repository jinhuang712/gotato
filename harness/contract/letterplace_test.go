package contract

import "testing"

func TestThePlaceOfASessionIsReadBack(t *testing.T) {
	for name, c := range map[string]struct {
		text, folder, name string
	}{
		"folder":          {FolderPlace("/w/a&copy <b>"), "/w/a&copy <b>", ""},
		"delta":           {WorkspaceDelta([]string{FolderPlace("/w/b"), "more"}), "/w/b", ""},
		"named Workspace": {NamedPlace("Taxes & <co>", "/w/s", "The work is here.", "It holds settings."), "/w/s", "Taxes & <co>"},
		"unbound":         {UnboundPlace("Default working directory: /d"), "", ""},
	} {
		folder, named, ok := PlaceIn(c.text)
		if !ok || folder != c.folder || named != c.name {
			t.Errorf("%s: place %q of %q, %v, of\n%s", name, folder, named, ok, c.text)
		}
	}
	if _, _, ok := PlaceIn("<skills>\nNone.\n</skills>"); ok {
		t.Error("a text with no place names one")
	}
}
