package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// setLiveModel sets the Model that -live names, if it names one, and its price
// when the catalog states one. A model whose price rises with the prompt needs
// -price, since a report has one price.
func (c config) setLiveModel(cfg *workload.Config, getenv func(string) string) error {
	if c.live == "" {
		return nil
	}
	account, err := c.liveAccount(getenv)
	if err != nil {
		return err
	}
	accounts := []provider.Account{account}
	found, ok := provider.Find(accounts, c.live)
	if !ok {
		return usageError{fmt.Errorf("-live %s: the provider %s has no such model", c.live, account.ID)}
	}
	if !account.Connected() {
		return fmt.Errorf("-live %s: set the key of the provider in %s", c.live, account.KeyVariable())
	}
	if found.Rates != nil && len(found.Rates.Tiers) == 0 {
		cfg.Price = found.Rates.Prices
	}
	cfg.ModelName = found.ID
	cfg.Model, err = provider.New(accounts, found.ID, found.EffortOr(""))
	return err
}

// liveAccount is the provider of the model that -live names, with its key from
// the environment.
func (c config) liveAccount(getenv func(string) string) (provider.Account, error) {
	providers, err := c.providers()
	if err != nil {
		return provider.Account{}, err
	}
	id, _, _ := strings.Cut(c.live, "/")
	stated, ok := providers.Providers[id]
	if !ok {
		return provider.Account{}, usageError{fmt.Errorf("-live %s: the catalog has no provider %q", c.live, id)}
	}
	key := ""
	for _, variable := range stated.Env {
		key = cmp.Or(key, getenv(variable))
	}
	return provider.NewAccount(id, stated, key), nil
}

// providers are those of the file that -catalog names, or of the catalog that
// ships.
func (c config) providers() (catalog.Catalog, error) {
	if c.catalog == "" {
		return catalog.Embedded(), nil
	}
	raw, err := os.ReadFile(c.catalog)
	if err != nil {
		return catalog.Catalog{}, err
	}
	providers, err := catalog.Parse(raw)
	if err != nil {
		return catalog.Catalog{}, fmt.Errorf("read %s: %w", c.catalog, err)
	}
	return providers, nil
}

// checkCost refuses a cost cap that could not hold, and a task that only a real
// model plays when there is none or its price is not known.
func (c config) checkCost(price catalog.Prices, tasks []reftasks.Task) error {
	noPrice := price == (catalog.Prices{})
	// [IMPORTANT] a cap that counts nothing would let a paid run go on.
	if c.maxCost > 0 && noPrice {
		return errors.New("-max-cost needs a price, from -price or the catalog")
	}
	for _, task := range tasks {
		// [IMPORTANT] these tasks cost dollars, so they run only when the cost is counted.
		if task.Model == nil && (c.live == "" || noPrice) {
			return fmt.Errorf("the task %s needs -live and a price, from -price or the catalog", task.Name)
		}
	}
	return nil
}
