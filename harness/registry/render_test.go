package registry

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// The block that says where a Session works tells a Client the place too, as
// its path and its name are and not as the model reads them.
func TestTheWorkspaceBlockTellsThePlace(t *testing.T) {
	const folder = "/w/a <b>"
	for name, c := range map[string]struct {
		workspace, standard string
		named               *Named
		want                wording.Place
	}{
		"a folder":          {workspace: folder, want: wording.Place{Folder: folder}},
		"a named Workspace": {workspace: "/w/s", named: &Named{Name: "Taxes & <co>"}, want: wording.Place{Folder: "/w/s", Name: "Taxes & <co>"}},
		"none":              {},
		"the standard one":  {standard: "/d"},
	} {
		var got []wording.Place
		for fact := range wording.Facts(models.Message{Notice: &models.NoticeInfo{}, Parts: renderWorkspaceBlock(c.workspace, c.standard, c.named)}) {
			got = append(got, *fact.Place)
		}
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: the places are %+v, want %+v", name, got, c.want)
		}
	}
}
