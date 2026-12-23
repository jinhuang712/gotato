package harness

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// factoryModels is the Models of a Harness configured with NewModel alone:
// every model ID and effort is accepted and delegated to Config.NewModel, while
// account/catalog mutation routes remain disabled.
type factoryModels struct{}

func (factoryModels) Catalog() contract.Catalog {
	return contract.Catalog{Providers: []contract.ProviderInfo{}, KeySet: true}
}

func (factoryModels) Provider(string) (contract.ProviderModels, bool) {
	return contract.ProviderModels{}, false
}

func (factoryModels) Choose(id, effort string) (model, chosen string, ok bool) {
	if strings.Contains(effort, contract.ProfileSeparator) {
		return id, "", true
	}
	return id, effort, true
}

// Model is never called: Harness builds every model via Config.NewModel.
func (factoryModels) Model(string, string) models.Model { return nil }

func (factoryModels) SoftCeiling(string) int { return 0 }

func (factoryModels) SetSoftCeiling(contract.SetSoftCeiling) error { return errNoModels }

func (factoryModels) Scenarios() map[string]contract.Scenario { return nil }

func (factoryModels) SetScenario(contract.NamedScenario) error { return errNoModels }

func (factoryModels) Refresh(context.Context) error { return errNoModels }

func (factoryModels) SetKey(string, string) error { return errNoModels }

func (factoryModels) RemoveKey(string) error { return errNoModels }

func (factoryModels) ShowModel(contract.ShowModel) error { return errNoModels }

func (factoryModels) SetDefault(string) error { return errNoModels }

func (factoryModels) AddProvider(contract.NewProvider) (contract.ProviderInfo, error) {
	return contract.ProviderInfo{}, errNoModels
}

func (factoryModels) SignIn(context.Context, string, func(error)) (string, error) {
	return "", errNoModels
}
