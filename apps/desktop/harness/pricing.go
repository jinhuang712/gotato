package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// pricedModels returns the offered models with the rates the person states
// in <GlobalDir>/pricing.json, read anew each call, as the key file is. With
// no file, or no GlobalDir, no model has rates. A file that does not parse
// gives no rates and a problem to show.
func (h *Harness) pricedModels() ([]contract.ModelInfo, string) {
	models := make([]contract.ModelInfo, len(h.models))
	copy(models, h.models)
	if h.cfg.GlobalDir == "" {
		return models, ""
	}
	rates, err := readRates(filepath.Join(h.cfg.GlobalDir, contract.PricingFile))
	if err != nil {
		return models, err.Error()
	}
	for i, m := range models {
		if r, ok := rates[m.ID]; ok {
			models[i].Rates = &r
		}
	}
	return models, ""
}

// readRates reads a pricing file: the Rates of each model, by model ID. A
// missing file is no rates.
func readRates(path string) (map[string]contract.Rates, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]contract.Rates{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var rates map[string]contract.Rates
	if err := json.Unmarshal(raw, &rates); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return rates, nil
}
