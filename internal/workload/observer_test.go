package workload

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The time of a Run that is not the model's or a tool's is Gotato's, so a Recap
// written between two Turns, a reply that was sent again and tools that ran
// side by side each go where they were spent, once.
func TestTheTimeOfARunIsCountedWhereItWasSpent(t *testing.T) {
	t.Parallel()
	start := time.Now()
	at := func(milliseconds int) core.Header {
		return core.Header{Time: start.Add(time.Duration(milliseconds) * time.Millisecond)}
	}
	for name, c := range map[string]struct {
		events      []core.Event
		model, tool time.Duration
	}{
		"a Recap": {
			events: []core.Event{
				core.CompactionEnded{Header: at(40), Compaction: &core.Compaction{ElapsedMS: 35, RecapElapsedMS: 30}},
				core.CompactionEnded{Header: at(50)},
				core.CompactionFailed{Header: at(80), ElapsedMS: 25, RecapElapsedMS: 20},
			},
			model: 50 * time.Millisecond,
		},
		"a reply sent again": {
			events: []core.Event{
				core.ContextBuilt{Header: at(0)}, core.ReplyStarted{Header: at(0)}, core.ReplyCutOff{Header: at(10)},
				core.ReplyStarted{Header: at(12)}, core.ReplyEnded{Header: at(32)},
			},
			model: 30 * time.Millisecond,
		},
		"tools side by side": {
			events: []core.Event{
				core.ToolStarted{Header: at(0), CallID: "a"}, core.ToolStarted{Header: at(5), CallID: "b"},
				core.ToolEnded{Header: at(20), CallID: "a", Status: models.ToolResultStatusOK},
				core.ToolEnded{Header: at(30), CallID: "b", Status: models.ToolResultStatusOK},
				core.ToolStarted{Header: at(40), CallID: "c"},
				core.ToolEnded{Header: at(45), CallID: "c", Status: models.ToolResultStatusOK},
			},
			tool: 35 * time.Millisecond,
		},
	} {
		var p play
		o := playObserver{play: &p, running: map[models.ToolCallID]bool{}}
		for _, e := range c.events {
			o.observe(e)
		}
		if p.stats.model != c.model || p.stats.tool != c.tool {
			t.Errorf("%s: %s of the model and %s of tools, want %s and %s", name, p.stats.model, p.stats.tool, c.model, c.tool)
		}
	}
}

// slowRecap is a Model that takes delay to answer a request for a Recap.
type slowRecap struct {
	models.Model

	delay  time.Duration
	recaps *atomic.Int64
}

func (m slowRecap) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if text.IsRecapAsk(models.TextOf(request.Messages[len(request.Messages)-1])) {
		m.recaps.Add(1)
		time.Sleep(m.delay)
	}
	return m.Model.Stream(ctx, request)
}

// The calls that write the Recaps of a long session count as the model's time.
func TestALongSessionCountsItsRecapsAsTheModelsTime(t *testing.T) {
	t.Parallel()
	task := reftasks.LongSession(reftasks.LongSessionConfig{Turns: 100, PerRun: 10, ResultBytes: 4096, Window: 32_000, Recap: true})
	const delay = 50 * time.Millisecond
	var recaps atomic.Int64
	task.Model = slowRecap{Model: task.Model, delay: delay, recaps: &recaps}
	report := playLong(t, task)
	if want := ms(delay) * float64(recaps.Load()); want == 0 || report.Time.ModelMS < want {
		t.Errorf("the model took %v ms, and its %d Recaps alone %v", report.Time.ModelMS, recaps.Load(), want)
	}
}
