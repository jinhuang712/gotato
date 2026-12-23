package window

import (
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// modelNamed finds the catalog's model a reply names that passes want: the
// entry of that ID or of that name at its provider, else of the name the
// model's own starts with, as a provider may add a date.
func (a *App) modelNamed(model string, want func(contract.ModelInfo) bool) (contract.ModelInfo, bool) {
	for _, names := range []func(id, model string) bool{namesExactly, namesByPrefix} {
		for _, m := range a.catalog.Get().Models {
			if want(m) && names(m.ID, model) {
				return m, true
			}
		}
	}
	return contract.ModelInfo{}, false
}

// ratesOf finds the rates of the model a reply names.
func (u *usage) ratesOf(model string) (contract.Rates, bool) {
	m, ok := u.a.modelNamed(model, func(m contract.ModelInfo) bool { return m.Rates != nil })
	if !ok {
		return contract.Rates{}, false
	}
	return *m.Rates, true
}

// namesExactly reports whether a reply's model is the catalog's model id:
// its whole ID or its name at its provider.
func namesExactly(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return id == model || name == model
}

// namesByPrefix reports whether a reply's model starts with the name of
// the catalog's model id at its provider.
func namesByPrefix(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return model != "" && name != "" && strings.HasPrefix(model, name)
}
