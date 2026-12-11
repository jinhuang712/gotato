package window

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// providerLogoFS holds the logos of the catalog's providers, fetched by
// scripts/desktop-logos.py, each in currentColor where it is monochrome.
//
//go:embed logos/*.svg
var providerLogoFS embed.FS

// providerLogos are the parsed logos, by provider ID.
var providerLogos = loadProviderLogos()

// providerLogoAliases name the logo of a provider that has none of its own.
var providerLogoAliases = map[string]string{
	contract.ProviderChatGPT: "openai",
	"openai-codex":           "openai",
}

// loadProviderLogos parses every embedded logo. A logo of the program that
// does not parse is a bug of the build, so it panics as MustParseSVG does.
func loadProviderLogos() map[string]*ui.SVG {
	names, err := fs.Glob(providerLogoFS, "logos/*.svg")
	if err != nil {
		panic(err)
	}
	logos := make(map[string]*ui.SVG, len(names))
	for _, name := range names {
		data, err := providerLogoFS.ReadFile(name)
		if err != nil {
			panic(err)
		}
		logos[strings.TrimSuffix(path.Base(name), ".svg")] = ui.MustParseSVG(data)
	}
	return logos
}

// providerLogo returns the logo of a provider: its own, an alias's, or that
// of its longest prefix cut at a dash, as alibaba's for alibaba-cn. It
// returns nil when none has one.
func providerLogo(id string) *ui.SVG {
	id = strings.ToLower(strings.TrimSpace(id))
	for id != "" {
		if svg := providerLogos[id]; svg != nil {
			return svg
		}
		if svg := providerLogos[providerLogoAliases[id]]; svg != nil {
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
