package window

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// providerLogoFS holds the logos of the catalog's providers, fetched by
// scripts/desktop-logos.py, each in currentColor where it is monochrome.
//
//go:embed logos/*.svg
var providerLogoFS embed.FS

// providerLogos are the logos drawn so far, by provider ID. There are hundreds,
// a window draws a few of them, and the Daemon and the command of the same
// program draw none, so each is parsed as it is first drawn.
var providerLogos = struct {
	sync.Mutex

	drawn map[string]*ui.SVG
}{drawn: map[string]*ui.SVG{}}

// providerLogoAliases name the logo of a provider that has none of its own.
var providerLogoAliases = map[string]string{
	contract.ProviderChatGPT: "openai",
	"openai-codex":           "openai",
}

// embeddedLogo returns the logo embedded under a provider ID, or nil when there
// is none. A logo of the program that does not parse is a bug of the build, so
// it panics as MustParseSVG does.
func embeddedLogo(id string) *ui.SVG {
	providerLogos.Lock()
	defer providerLogos.Unlock()
	if logo := providerLogos.drawn[id]; logo != nil {
		return logo
	}
	data, err := providerLogoFS.ReadFile("logos/" + id + ".svg")
	if err != nil {
		return nil
	}
	logo := ui.MustParseSVG(data)
	providerLogos.drawn[id] = logo
	return logo
}

// providerLogo returns the logo of a provider: its own, an alias's, or that
// of its longest prefix cut at a dash, as alibaba's for alibaba-cn. It
// returns nil when none has one.
func providerLogo(id string) *ui.SVG {
	id = strings.ToLower(strings.TrimSpace(id))
	for id != "" {
		if svg := embeddedLogo(id); svg != nil {
			return svg
		}
		if svg := embeddedLogo(providerLogoAliases[id]); svg != nil {
			return svg
		}
		cut := strings.LastIndexByte(id, '-')
		if cut < 0 {
			break
		}
		id = id[:cut]
	}
	return nil
}
