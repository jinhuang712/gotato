package workload

import "time"

// stats sums one play's time by where it was spent, from the play's Events.
type stats struct {
	run, model, tool, load, save time.Duration
	// beforeRequest sums each Run's time to its first request; firstToken
	// sums the model's time to its first text token over firstTokens Turns.
	beforeRequest, firstToken time.Duration
	firstTokens               int
}

func (s *stats) add(other stats) {
	s.run += other.run
	s.model += other.model
	s.tool += other.tool
	s.load += other.load
	s.save += other.save
	s.beforeRequest += other.beforeRequest
	s.firstToken += other.firstToken
	s.firstTokens += other.firstTokens
}

func (s *stats) timing(elapsed time.Duration, turns, runs int) Timing {
	gotatoTime := max(s.run-s.model-s.tool-s.load, 0)
	t := Timing{
		ElapsedMS: ms(elapsed),
		RunMS:     ms(s.run),
		ModelMS:   ms(s.model),
		ToolMS:    ms(s.tool),
		LoadMS:    ms(s.load),
		SaveMS:    ms(s.save),
		GotatoMS:  ms(gotatoTime),
	}
	if turns > 0 {
		t.GotatoPerTurnMS = t.GotatoMS / float64(turns)
	}
	if runs > 0 {
		t.LoadPerRunMS = t.LoadMS / float64(runs)
		t.BeforeRequestPerRunMS = ms(s.beforeRequest) / float64(runs)
	}
	if s.firstTokens > 0 {
		t.ModelFirstTokenMS = ms(s.firstToken) / float64(s.firstTokens)
	}
	// Below a millisecond the model's time is a fake model's, and a ratio
	// against it says nothing.
	if s.model >= time.Millisecond {
		gotatoShare := t.GotatoMS / t.ModelMS
		loadShare := t.LoadMS / t.ModelMS
		t.GotatoToModel, t.LoadToModel = &gotatoShare, &loadShare
	}
	return t
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
