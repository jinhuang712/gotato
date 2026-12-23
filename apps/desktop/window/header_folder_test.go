package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A new conversation picks its folder under the composer. Once there is a
// conversation its folder stands under its title, and its panel shows it in
// Finder.
func TestTheFolderStandsUnderTheTitle(t *testing.T) {
	r := newRigListing(t, []contract.SessionInfo{{ID: "s1", Title: "Sort the invoices", Workspace: "/Users/sam/invoices"}})
	var shown []string
	r.app.opener.reveal = func(path string) { shown = append(shown, path) }
	r.app.workspace.Set("/Users/sam/new")
	// The sidebar names the conversation too.
	r.app.ToggleSidebar()
	settle(r.tt)
	if at, ok := r.tt.Find("~/new"); !ok || at.Y < headerHeight {
		t.Errorf("the folder of a new conversation is at %v, %v, want it under the composer", at, ok)
	}

	r.app.open("s1")
	settle(r.tt)
	title, _ := r.tt.Find("Sort the invoices")
	folder, ok := r.tt.Find("~/invoices")
	if !ok || folder.X != title.X || folder.Y < title.Y+title.H || folder.Y+folder.H > headerHeight {
		t.Errorf("the folder is at %v, %v, want it in the header under the title at %v", folder, ok, title)
	}
	r.press("~/invoices")
	settle(r.tt)
	r.press("Reveal in Finder")
	settle(r.tt)
	if want := []string{"/Users/sam/invoices"}; !slices.Equal(shown, want) {
		t.Errorf("Finder showed %q, want %q", shown, want)
	}

	r.app.ToggleContext()
	settle(r.tt)
	if at, ok := r.tt.Find("~/invoices"); ok {
		t.Errorf("the Context view shows the folder at %v", at)
	}
}
