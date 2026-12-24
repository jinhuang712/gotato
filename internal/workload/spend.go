package workload

import (
	"context"
	"errors"
	"sync"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// codeMaxCost is the code of a Run that the cost cap stopped. It is the
// driver's own: no Run ends with it.
const codeMaxCost models.ErrorCode = "max_cost"

// errMaxCost refuses a model call once the spend has passed Config.MaxCostUSD.
var errMaxCost = errors.New("workload: the spend passed the cost cap")

// spend adds up what the model calls of a workload run cost, a Recap's
// included, against Config.MaxCostUSD. Its methods serve concurrent plays.
type spend struct {
	rates catalog.Rates
	limit float64

	mu  sync.Mutex
	usd float64
}

// newSpend starts the spend of a run, or returns nil when it has no cap.
func newSpend(price catalog.Prices, limit float64) *spend {
	if limit <= 0 {
		return nil
	}
	// [IMPORTANT] a cache price left out would count cached tokens as free, and the cap would not hold.
	if price.CacheRead == 0 {
		price.CacheRead = price.Input
	}
	if price.CacheWrite == 0 {
		price.CacheWrite = price.Input
	}
	return &spend{rates: catalog.Rates{Prices: price}, limit: limit}
}

func (s *spend) add(usage models.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usd += s.rates.Cost(usage)
}

// total is the spend so far, 0 without a cap.
func (s *spend) total() float64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usd
}

// passed reports whether the spend is past the cap.
func (s *spend) passed() bool { return s != nil && s.total() > s.limit }

// stopped is f, or the failure of a Run that the cap stopped once the spend is
// past it.
func (s *spend) stopped(f failure) failure {
	if !s.passed() {
		return f
	}
	f = newFailure(KindRun, CauseLimit, errMaxCost.Error())
	f.Code = codeMaxCost
	return f
}

// cappedModel refuses every call once the spend is past the cap. Calls that
// already run are not cut short.
type cappedModel struct {
	models.Model

	spend *spend
}

// Stream implements models.Model.
func (m cappedModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	if m.spend.passed() {
		return nil, errMaxCost
	}
	stream, err := m.Model.Stream(ctx, request)
	if err != nil || stream == nil {
		return stream, err
	}
	return &cappedStream{ModelStream: stream, spend: m.spend, request: request}, nil
}

// cappedStream adds the usage of one reply to the spend when it is closed.
//
// [LIMITATION] a reply that broke off and was sent again counts once here: the stream does not say where the second begins.
type cappedStream struct {
	models.ModelStream

	spend   *spend
	request models.ModelRequest
	usage   models.Usage
	closed  bool
}

// Recv implements models.ModelStream.
func (s *cappedStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	event, err := s.ModelStream.Recv(ctx)
	if event.Usage != (models.Usage{}) {
		s.usage = event.Usage
	}
	return event, err
}

// Close implements models.ModelStream.
func (s *cappedStream) Close() error {
	if !s.closed {
		s.closed = true
		// [IMPORTANT] a reply that reports no usage would be free, and the cap would not hold.
		if s.usage == (models.Usage{}) {
			s.usage.InputTokens = uint64(reftasks.RequestTokens(s.request))
		}
		s.spend.add(s.usage)
	}
	return s.ModelStream.Close()
}
