package contract

// Catalog is what a new Run would be built from.
type Catalog struct {
	// KeySet reports whether a provider is connected. Without one a Prompt
	// is refused with CodeNoKey.
	KeySet bool `json:"key_set"`
	// Providers are every provider a model can be reached through, by ID.
	Providers []ProviderInfo `json:"providers"`
	// Models are the models offered, grouped by provider.
	Models        []ModelInfo `json:"models"`
	DefaultModel  string      `json:"default_model"`
	DefaultEffort string      `json:"default_effort,omitempty"`
	Workspace     string      `json:"workspace,omitempty"`
	Rules         []RuleInfo  `json:"rules,omitempty"`
	Skills        []SkillInfo `json:"skills,omitempty"`
	Problems      []string    `json:"problems,omitempty"`
}

// ProviderInfo is one provider of models.
type ProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Connected is true when its key is set, in the environment or in
	// KeyFile.
	Connected bool `json:"connected"`
	// KeyVariable is the variable to set its key in.
	KeyVariable string `json:"key_variable,omitempty"`
	// Added is true when the person names it in ModelsFile: one they added
	// from the catalog, or one of their own.
	Added bool `json:"added,omitempty"`
}

// ProviderModels is the answer of GET RouteProvider: the provider, every
// model it has, newest first, and the default model.
type ProviderModels struct {
	Provider     ProviderInfo `json:"provider"`
	Models       []ShownModel `json:"models"`
	DefaultModel string       `json:"default_model"`
}

// ShownModel is one model of a provider, and whether the composer offers
// it.
type ShownModel struct {
	ModelInfo

	Shown bool `json:"shown"`
}

// NewProvider is the body of POST RouteProviders. With ID alone it adds the
// catalog's provider of that ID. With Name, Wire, Endpoint and KeyVariable
// it adds a provider of the person's own, whose ID is made from its name.
type NewProvider struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Wire        string `json:"wire,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"`
	KeyVariable string `json:"key_variable,omitempty"`
	// Models are the names of the provider's models, as it knows them.
	Models []string `json:"models,omitempty"`
}

// SetKey is the body of POST RouteProviderKey.
type SetKey struct {
	Value string `json:"value"`
}

// ProviderChatGPT is the provider that runs models on the person's ChatGPT
// plan once they sign in with ChatGPT (RouteProviderSignIn).
const ProviderChatGPT = "chatgpt"

// The states of a SignIn.
const (
	// SignInPending is a sign-in that waits for the person's browser.
	SignInPending = "pending"
	// SignInConnected is a sign-in that connected the provider.
	SignInConnected = "connected"
	// SignInFailed is a sign-in that ended without connecting it; its
	// Message says why.
	SignInFailed = "failed"
)

// SignIn is the answer of RouteProviderSignIn: a sign-in to a provider.
type SignIn struct {
	// URL is where the person signs in, in their browser. It holds no
	// token.
	URL string `json:"url,omitempty"`
	// State is one of SignInPending, SignInConnected and SignInFailed.
	State string `json:"state"`
	// Message says why a sign-in failed.
	Message string `json:"message,omitempty"`
}

// ShowModel is the body of POST RouteShowModel. Model is
// "<provider>/<model>".
type ShowModel struct {
	Model string `json:"model"`
	Shown bool   `json:"shown"`
}

// SetDefault is the body of POST RouteDefaultModel. Model is
// "<provider>/<model>"; the effort stays when the model takes it.
type SetDefault struct {
	Model string `json:"model"`
}

// SoftCeilings is the answer of GET RouteSoftCeilings.
type SoftCeilings struct {
	Models []SoftCeiling `json:"models"`
	// Compactions is how many compactions of the stored Sessions say what a
	// compaction costs, and NeedsCompactions the fewest a suggestion rests on.
	// Both are 0 when no suggestion was asked for.
	Compactions      int `json:"compactions,omitempty"`
	NeedsCompactions int `json:"needs_compactions,omitempty"`
}

// SoftCeiling is the size past which the conversations of a model are
// compacted when a Run ends.
type SoftCeiling struct {
	// Model is "<provider>/<model>".
	Model string `json:"model"`
	// Tokens is the size in force. Zero is none: a conversation is compacted
	// only when the model's window is nearly full.
	Tokens int `json:"tokens"`
	// Stated is true when the person states the size in ModelsFile.
	Stated bool `json:"stated,omitempty"`
	// Suggested is a size that would have served the person better. Nil is
	// none, or one that is not sure enough; a size the person states gets none.
	Suggested *SuggestedCeiling `json:"suggested,omitempty"`
}

// SuggestedCeiling is a soft ceiling worked out from the person's own work on
// the model, the best balance of what that work would have cost and how often it
// would have been compacted. Each share is of what the work comes to at the size
// in force, and a negative one is a change the other way.
type SuggestedCeiling struct {
	Tokens int `json:"tokens"`
	// CostLess is how much less the work would have cost, 0.06 for 6%.
	CostLess float64 `json:"cost_less"`
	// TimeMore is how much longer the Agent would have worked, since it reads
	// files again after each compaction, and CompactionsMore how many more
	// compactions there would have been.
	TimeMore        float64 `json:"time_more"`
	CompactionsMore float64 `json:"compactions_more"`
}

// SetSoftCeiling is the body of POST RouteSoftCeilings. Model is
// "<provider>/<model>". Tokens of 0 takes the person's size out of ModelsFile,
// and a negative one turns the soft ceiling off.
type SetSoftCeiling struct {
	Model  string `json:"model"`
	Tokens int    `json:"tokens"`
}

// ModelInfo is one model a Run can use.
type ModelInfo struct {
	// ID is "<provider>/<model>".
	ID string `json:"id"`
	// Name is the name the person reads. Empty is the ID.
	Name string `json:"name,omitempty"`
	// Provider is the name of the model's provider.
	Provider string `json:"provider,omitempty"`
	// WindowTokens is the size of the model's context window. Zero is not
	// known.
	WindowTokens int `json:"window_tokens"`
	// Efforts are the efforts the model takes, least first. None is a model
	// that takes no effort.
	Efforts []string `json:"efforts,omitempty"`
	// Rates are the model's prices. Nil is not known, and then no cost is
	// shown for it.
	Rates *Rates `json:"rates,omitempty"`
	// CacheMinutes is how long the model's provider keeps the prompt cache a
	// request writes or reads. Zero is not known.
	CacheMinutes int `json:"cache_minutes,omitempty"`
}

// The files in the configuration directory the person states their models
// in. Each is read again every time it is needed.
const (
	// KeyFile holds lines of NAME=value: the keys of the providers.
	KeyFile = "env"
	// ModelsFile holds the default model, the models offered, and the
	// providers the catalog lacks or that differ from it.
	ModelsFile = "models.json"
	// WebFile names the search services of ToolWebSearch, in the order they
	// are asked.
	WebFile = "web.json"
)

// Rates are the prices of a model, in US dollars per million tokens: input
// sent fresh, input read from the prompt cache, input written to it, and
// output. A request whose prompt is larger than a tier's AboveTokens is
// priced at that tier's rates.
type Rates struct {
	Input      float64    `json:"input"`
	CacheRead  float64    `json:"cache_read"`
	CacheWrite float64    `json:"cache_write"`
	Output     float64    `json:"output"`
	Tiers      []RateTier `json:"tiers,omitempty"`
}

// At is the rates of a request whose prompt holds prompt tokens: those of the
// largest tier the prompt is larger than, else the base rates.
func (r Rates) At(prompt uint64) Rates {
	out, above := r, 0
	for _, t := range r.Tiers {
		if prompt > uint64(max(t.AboveTokens, 0)) && t.AboveTokens >= above {
			above = t.AboveTokens
			out = Rates{Input: t.Input, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Output: t.Output}
		}
	}
	return out
}

// RateTier is the prices of a request whose prompt is larger than
// AboveTokens.
type RateTier struct {
	AboveTokens int     `json:"above_tokens"`
	Input       float64 `json:"input"`
	CacheRead   float64 `json:"cache_read"`
	CacheWrite  float64 `json:"cache_write"`
	Output      float64 `json:"output"`
}

// RuleInfo is one rule file of the configuration.
type RuleInfo struct {
	Layer string `json:"layer"`
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// SkillInfo is one skill of the configuration.
type SkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Layer       string `json:"layer"`
	Path        string `json:"path"`
	Bytes       int    `json:"bytes"`
}
