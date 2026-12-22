package harness

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Models is where the Harness finds the models a Run can use and changes
// the person's choices of them. Each call reads them as they stand.
type Models interface {
	// Catalog is the providers, the models offered, the default and the
	// problems of the person's choices; KeySet reports whether a provider
	// is connected.
	Catalog() contract.Catalog
	// Provider is the provider of an ID with every model it has, which of
	// them the composer offers, and the default model.
	Provider(id string) (contract.ProviderModels, bool)
	// Choose finds the model of an ID on a connected provider: its whole
	// ID, the effort it is given (effort when it takes it, else its own),
	// and whether it takes effort. ok is false when no connected provider
	// has it.
	Choose(id, effort string) (model, chosen string, takes, ok bool)
	// Model is the model of a whole ID and an effort.
	Model(id, effort string) models.Model
	// SoftCeiling is the soft ceiling the person states for the model of an
	// ID, in tokens (compaction.CompactPolicy.SoftCeilingTokens): 0 states none,
	// and a negative one turns it off.
	SoftCeiling(id string) int
	// SetSoftCeiling states the soft ceiling of a model; 0 takes the person's
	// away.
	SetSoftCeiling(s contract.SetSoftCeiling) error
	// Scenarios are what the person states of the kinds of work a Session is
	// spawned for, by name.
	Scenarios() map[string]contract.Scenario
	// SetScenario puts a scenario in place of the person's of its name, and
	// takes that away when it states nothing.
	SetScenario(s contract.NamedScenario) error
	// Refresh fetches the catalog of providers again.
	Refresh(ctx context.Context) error
	// SetKey writes the key of a variable, and RemoveKey removes it.
	SetKey(variable, value string) error
	RemoveKey(variable string) error
	// ShowModel shows a model in the composer, or stops showing it.
	ShowModel(m contract.ShowModel) error
	// SetDefault makes a model the default of a new conversation.
	SetDefault(model string) error
	// AddProvider adds the catalog's provider of p.ID, or one of the
	// person's own when p has a name, and returns it as the catalog route
	// lists it.
	AddProvider(p contract.NewProvider) (contract.ProviderInfo, error)
	// SignIn starts the sign-in of the provider of an ID and returns the URL
	// the person opens. It goes on in the background, bounded by ctx, and
	// finished is called once with its outcome: nil when the provider is
	// connected.
	SignIn(ctx context.Context, id string, finished func(error)) (string, error)
}

// errNoModels refuses a change of the person's choices when the Harness has
// no Models.
var errNoModels = models.ErrorOf(models.CodeInvalidArgument, "harness: the Daemon reads no models")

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

func (factoryModels) Choose(id, effort string) (string, string, bool, bool) {
	if strings.Contains(effort, profileSeparator) {
		return id, "", false, true
	}
	return id, effort, true, true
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
