package main

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// openAIProvider is the catalog's id of OpenAI, whose models a ChatGPT plan
// runs.
const openAIProvider = "openai"

// ratesOf returns the catalog's rates of a "<provider>/<model>". A model of a
// ChatGPT plan takes the rates of the OpenAI model of its name, so its cost
// reads as the API would charge it, though the plan pays.
func ratesOf(cat catalog.Catalog, model string) (catalog.Rates, error) {
	id, name, _ := strings.Cut(model, "/")
	if id == provider.ChatGPT {
		id = openAIProvider
	}
	rates := cat.Providers[id].Models[name].Rates
	if rates == nil {
		return catalog.Rates{}, fmt.Errorf("the model %s has no rates in the catalog, so its cost cannot be capped", model)
	}
	return *rates, nil
}
