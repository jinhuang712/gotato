package window

import "testing"

// The first heading of a page of Settings stands as far under the page's name
// on every page that has one.
func TestTheFirstHeadingsOfSettingsStandAlike(t *testing.T) {
	r, _ := newModelsRig(t)
	gap := func(page settingsPage, name, head string) float32 {
		t.Helper()
		r.app.panes.showPage(page)
		settle(r.tt)
		var title float64
		for _, info := range r.tt.Access().Nodes {
			if title == 0 && info.Label == name && info.Bounds.X > 200 {
				title = info.Bounds.Y + info.Bounds.H
			}
		}
		box, ok := r.tt.Find(head)
		if !ok || title == 0 {
			t.Fatalf("no %q under %q in %q", head, name, r.tt.Texts())
		}
		return box.Y - float32(title)
	}
	models, keys := gap(pageModels, "Models", "Providers"), gap(pageKeymap, "Keymap", "Composer")
	if models != keys {
		t.Errorf("the first heading stands %v under Models and %v under Keymap", models, keys)
	}
}
