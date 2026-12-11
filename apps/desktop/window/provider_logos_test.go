package window

import (
	"image/color"
	"io/fs"
	"slices"
	"sort"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Every embedded logo parses, has a size, holds nothing MyGo leaves out,
// and draws, alone and in a frame of the window.
func TestProviderLogosParse(t *testing.T) {
	names, err := fs.Glob(providerLogoFS, "logos/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 20 {
		t.Fatalf("%d logos embedded, want at least 20", len(names))
	}
	total := 0
	for _, name := range names {
		data, err := providerLogoFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		total += len(data)
		svg, err := ui.ParseSVG(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("%s: size %vx%v", name, w, h)
		}
		if u := svg.Unsupported(); len(u) > 0 {
			t.Errorf("%s: MyGo leaves out %v", name, u)
		}
		if img := svg.Image(32, 32, color.Black); img == nil {
			t.Errorf("%s: drew no image", name)
		}
	}
	if total >= 2<<20 {
		t.Errorf("logos take %d bytes, want under 2 MiB", total)
	}
	ids := make([]string, 0, len(providerLogos))
	for id := range providerLogos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	tt := ui.NewTester(func() {
		ui.Row().Style(s.Wrap(true)).Children(func() {
			for _, id := range ids {
				ui.Icon(providerLogos[id]).Key(id).Style(s.Width(16), s.Height(16))
			}
		})
	}, 800, 800)
	defer tt.Close()
	tt.Frame()
}

// A provider finds its own logo, an alias's, or its prefix's, and an
// unknown one finds none.
func TestProviderLogoLookup(t *testing.T) {
	if providerLogo(contract.ProviderChatGPT) != providerLogos["openai"] {
		t.Errorf("chatgpt does not show the logo of openai")
	}
	for _, id := range []string{
		contract.ProviderChatGPT, "anthropic", "openai", "google", "openrouter", "deepseek",
		"alibaba-cn", "alibaba-coding-plan-cn", "moonshotai-cn", "zhipuai-coding-plan", " Anthropic ",
	} {
		if providerLogo(id) == nil {
			t.Errorf("providerLogo(%q) = nil, want a logo", id)
		}
	}
	for _, id := range []string{"", "  ", "unknown-custom-provider"} {
		if providerLogo(id) != nil {
			t.Errorf("providerLogo(%q) is a logo, want nil", id)
		}
	}
}

// A known provider's mark draws its logo, and an unknown one's the first
// letter of its name, or a question mark when it has none.
func TestProviderMarkFallbackAndLogo(t *testing.T) {
	a := settingsApp(pageModels, new([]string), new([]string))
	for _, c := range []struct {
		id, name, letter string
		logo             bool
	}{
		{"anthropic", "Anthropic", "A", true},
		{contract.ProviderChatGPT, "ChatGPT", "C", true},
		{"unknown-custom-provider", "Xylo", "X", false},
		{"unknown-custom-provider", "", "?", false},
	} {
		tt := ui.NewTester(func() { a.providerMark(c.id, c.name, providerMarkSize) }, 100, 100)
		tt.Frame()
		hasLetter := slices.Contains(tt.Texts(), c.letter)
		tt.Close()
		if hasLetter == c.logo {
			t.Errorf("mark of %q (%q): letter shown = %v, want %v", c.id, c.name, hasLetter, !c.logo)
		}
	}
}
