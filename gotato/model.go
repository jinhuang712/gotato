package gotato

import "github.com/jinhuang712/gotato/models"

// samplingOver returns s with every field it leaves unset taken from defaults: the
// Sampling a Session sends is its own WithSampling over the Model's.
func samplingOver(s, defaults models.Sampling) models.Sampling {
	if s.Temperature == nil {
		s.Temperature = defaults.Temperature
	}
	if s.MaxTokens == 0 {
		s.MaxTokens = defaults.MaxTokens
	}
	if s.ReasoningEffort == "" {
		s.ReasoningEffort = defaults.ReasoningEffort
	}
	if s.ReasoningSummary == "" {
		s.ReasoningSummary = defaults.ReasoningSummary
	}
	return s
}
