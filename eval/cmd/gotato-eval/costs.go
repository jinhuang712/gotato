package main

import (
	"cmp"
	"math"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// pricedModel is a model with its rates.
type pricedModel struct {
	name  string
	rates catalog.Rates
}

// spending is what one trial of a task cost, on its model, with the tokens its
// requests named.
type spending struct {
	model pricedModel
	task  string
	usage models.Usage
	usd   float64
	// side is the run whose trial was seen to cost usd, and nil for a cost that
	// was estimated, known in part or known before.
	side *run
}

// spendingOf is what t cost, usd.
func spendingOf(t trial, usd float64) spending {
	s := spending{model: pricedModel{name: t.Trace.Env.Model}, task: t.Task, usd: usd}
	if t.Trace.Env.Rates != nil {
		s.model.rates = *t.Trace.Env.Rates
	}
	for _, r := range t.Trace.Requests {
		if r.Usage != nil {
			s.usage = s.usage.Add(*r.Usage)
		}
	}
	return s
}

// on is what the trial would have cost on m: the same tokens at the prices of m.
// [LIMITATION] with no rates of one of the two models there is no ratio, and the cost is taken as it is.
func (s spending) on(m pricedModel) float64 {
	if s.model.name == m.name {
		return s.usd
	}
	usage := cmp.Or(s.usage, models.Usage{InputTokens: 1, OutputTokens: 1})
	// The usage adds up every request, while a tier goes by the size of one.
	was := catalog.Rates{Prices: s.model.rates.Prices}.Cost(usage)
	is := catalog.Rates{Prices: m.rates.Prices}.Cost(usage)
	if was == 0 || is == 0 {
		return s.usd
	}
	return s.usd * is / was
}

// costs is what trials cost, to estimate a trial before it ends: the trials
// that ended, and those known before, such as a baseline's.
type costs struct{ ended, known []spending }

// costsOf is the costs of a run's trials, known before any other ends.
func costsOf(r *run) *costs {
	c := &costs{}
	for _, t := range r.trials {
		if t.Metrics.CostUSD != nil {
			c.known = append(c.known, spendingOf(t, *t.Metrics.CostUSD))
		}
	}
	return c
}

// estimate is what a trial of task on m is likely to cost: the mean of the
// trials nearest to it, which are those of the task on m, then of the task on
// any model, then of any task on m, then all. Among them the trials that ended
// go before the known ones, whose cost is raised by drift. With none it is
// +Inf, so that a trial of a cost unknown runs alone until it ends.
func (c *costs) estimate(task string, m pricedModel) float64 {
	drift := c.drift(m)
	for _, near := range []func(spending) bool{
		func(s spending) bool { return s.task == task && s.model.name == m.name },
		func(s spending) bool { return s.task == task },
		func(s spending) bool { return s.model.name == m.name },
		func(spending) bool { return true },
	} {
		if usd, ok := meanOn(m, c.ended, near); ok {
			return usd
		}
		if usd, ok := meanOn(m, c.known, near); ok {
			return usd * drift
		}
	}
	return math.Inf(1)
}

// drift is how many times what was known of their tasks the trials that ended
// on m cost, and at least 1: a run whose trials cost more than those of its
// baseline is taken to go on so, and one whose trials cost less may not.
func (c *costs) drift(m pricedModel) float64 {
	ended, known := 0.0, 0.0
	for _, s := range c.ended {
		before, ok := meanOn(m, c.known, func(k spending) bool { return k.task == s.task })
		if ok && s.model.name == m.name {
			ended += s.usd
			known += before
		}
	}
	if known == 0 {
		return 1
	}
	return max(1, ended/known)
}

// meanOn is the mean on m of the spendings that near picks, or false when it
// picks none.
func meanOn(m pricedModel, all []spending, near func(spending) bool) (float64, bool) {
	sum, n := 0.0, 0
	for _, s := range all {
		if near(s) {
			sum += s.on(m)
			n++
		}
	}
	return sum / float64(max(n, 1)), n > 0
}
