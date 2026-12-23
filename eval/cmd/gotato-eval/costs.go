package main

import "math"

// costs is what trials cost, by task, to estimate a trial before it ends:
// the trials that ended, and the costs known before, such as a baseline's.
type costs struct {
	ended, known map[string][]float64
}

// costsOf is the costs of a run's trials, known before any other ends.
func costsOf(r *run) *costs {
	c := &costs{}
	for _, t := range r.trials {
		if t.Metrics.CostUSD != nil {
			c.know(t.Task, *t.Metrics.CostUSD)
		}
	}
	return c
}

// add counts a trial of task that cost cost.
func (c *costs) add(task string, cost float64) {
	if c.ended == nil {
		c.ended = map[string][]float64{}
	}
	c.ended[task] = append(c.ended[task], cost)
}

// know counts cost as known of a trial of task before any ends.
func (c *costs) know(task string, cost float64) {
	if c.known == nil {
		c.known = map[string][]float64{}
	}
	c.known[task] = append(c.known[task], cost)
}

// estimate is what a trial of task is likely to cost: the mean of its
// trials that ended, or else of its known costs, or else of every trial that
// ended, or else of every known cost. A known cost is raised by drift. With
// none of them it is +Inf, so that a trial of a cost unknown runs alone until
// it ends.
func (c *costs) estimate(task string) float64 {
	ended, known := c.ended[task], c.known[task]
	switch {
	case len(ended) > 0:
		return mean(ended)
	case len(known) > 0:
		return mean(known) * c.drift()
	case len(c.ended) > 0:
		return mean(allOf(c.ended))
	case len(c.known) > 0:
		return mean(allOf(c.known))
	}
	return math.Inf(1)
}

// drift is how many times what was known of their tasks the trials that ended
// cost, and at least 1: a run whose trials cost more than those of its
// baseline is taken to go on so, and one whose trials cost less may not.
func (c *costs) drift() float64 {
	ended, known := 0.0, 0.0
	for task, costs := range c.ended {
		if before := c.known[task]; len(before) > 0 {
			ended += mean(costs)
			known += mean(before)
		}
	}
	if known == 0 {
		return 1
	}
	return max(1, ended/known)
}

// allOf is every cost of byTask.
func allOf(byTask map[string][]float64) []float64 {
	var all []float64
	for _, costs := range byTask {
		all = append(all, costs...)
	}
	return all
}

// mean is the mean of values, which are not empty.
func mean(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}
