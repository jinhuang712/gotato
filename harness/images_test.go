package harness

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

func TestImagesAsLinesNamesCommittedToolImage(t *testing.T) {
	t.Parallel()
	const path = "reports/chart.png"
	m := models.Message{
		Role:       models.RoleToolResult,
		Parts:      []models.ContentPart{{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte("png")}},
		ToolResult: &models.ToolResult{Metadata: map[string]string{contract.MetaPath: path}},
	}
	input := []models.Message{m}
	out, err := (imagesAsLines{}).Convert(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	const want = "[image: " + path + imageNotShown
	if got := models.TextOf(out[0]); got != want || out[0].ToolResult.Content != nil {
		t.Fatalf("converted image = %q, want %q in Parts alone", got, want)
	}
	if input[0].Parts[0].Kind != models.ContentKindImage {
		t.Fatal("conversion changed the original image part")
	}
}
