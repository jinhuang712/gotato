package window

import (
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/egoist/mygo/ui"
)

// cacheRecord is the input of the replies of speedRecord and how much of it was
// read from the cache. The provider reported no writes.
var cacheRecord = [][2]uint64{
	{4285, 512}, {6737, 4224}, {10186, 6656}, {11180, 10112}, {13138, 11136}, {14681, 13056}, {6805, 1792}, {8239, 6784},
	{9646, 8192}, {11046, 9600}, {12430, 11008}, {14585, 12416}, {7605, 4480}, {9539, 7552}, {12591, 9472}, {14118, 12544},
	{15684, 14080}, {8682, 5248}, {10448, 8576}, {11888, 10368}, {13306, 11776}, {14674, 13184}, {9591, 6272}, {11001, 9472},
	{12431, 10880}, {13918, 12416}, {15495, 13824}, {9160, 3584}, {10556, 9088}, {11927, 10496}, {13855, 11904}, {15245, 13824},
	{8661, 3584}, {10124, 8576}, {11599, 10112}, {13000, 11520}, {14787, 12928}, {10710, 6400}, {13140, 10624}, {15364, 13056},
	{9028, 3584}, {10546, 8960}, {12230, 10496}, {13794, 12160}, {15737, 13696}, {10713, 6656}, {12605, 10624}, {14097, 12544},
	{15523, 14080}, {9254, 3584}, {10755, 9216}, {12210, 10752}, {14070, 12160}, {15517, 13952}, {9598, 3584}, {11027, 9472},
	{12491, 11008}, {13936, 12416}, {15481, 13824}, {10033, 3584}, {11066, 9984}, {21022, 11008}, {22483, 20992}, {24452, 22400},
	{25928, 24448}, {27836, 25856}, {30565, 27776},
}

// recordInputs are the inputs of cacheRecord.
func recordInputs() []models.Usage {
	out := make([]models.Usage, len(cacheRecord))
	for i, r := range cacheRecord {
		out[i] = models.Usage{InputTokens: r[0], CacheReadTokens: r[1]}
	}
	return out
}

// writtenInputs are those of the record where the provider reports as written
// three fifths of what a reply did not read.
func writtenInputs() []models.Usage {
	out := recordInputs()
	for i := range out {
		out[i].CacheWriteTokens = (out[i].InputTokens - out[i].CacheReadTokens) * 3 / 5
	}
	return out
}

// cacheEvents are the Events of the first replies of speedRecord with the given
// inputs, answered by a model with rates.
func cacheEvents(inputs []models.Usage) []core.Event {
	events := speedEvents(speedRecord[:len(inputs)])
	for i, e := range events {
		switch e := e.(type) {
		case core.ReplyEnded:
			e.Model = pricedModel
			events[i] = e
		case core.TurnEnded:
			use := inputs[e.Turn-1]
			use.OutputTokens = e.Usage.OutputTokens
			e.Usage = use
			events[i] = e
		}
	}
	return events
}

// cacheApp is an App whose open conversation has the given inputs, 18 minutes
// after its last request.
func cacheApp(t *testing.T, inputs []models.Usage) (*App, *conversation) {
	t.Helper()
	a, cv := usageAppWith(t, cacheEvents(inputs))
	now := speedStart.Add(time.Duration(speedRecord[len(inputs)-1].at)*time.Microsecond + usageAge)
	a.cfg.Now = func() time.Time { return now }
	return a, cv
}

// cacheRig is a conversation of the given inputs with the Cache view open.
func cacheRig(t *testing.T, inputs []models.Usage, width, height float32) *cardRig {
	t.Helper()
	a, _ := cacheApp(t, inputs)
	return cacheRigOf(t, a, width, height)
}

func cacheRigOf(t *testing.T, a *App, width, height float32) *cardRig {
	t.Helper()
	r := &cardRig{t, a, ui.NewTester(a.View, width, height)}
	a.panes.openInspection(inspectionTarget{card: cardCache})
	settle(r.tt)
	return r
}

// cachePoint is reply i of n on a chart of the Cache view, from 1.
func (r *cardRig) cachePoint(name string, i, n int) ui.Point {
	r.t.Helper()
	foot := float32(trendFoot)
	if name == "Input tokens chart" {
		foot = trendAxisFoot
	}
	area := trendRoom{cacheGutter, cacheGutter, foot}.area(r.mustFind(name))
	return ui.Point{X: area.X + area.W*float32(i-1)/float32(n-1), Y: area.Y + area.H/2}
}

// recordCache is the series of the given inputs.
func recordCache(t *testing.T, inputs []models.Usage) *cacheSeries {
	t.Helper()
	a, cv := cacheApp(t, inputs)
	return a.usage.cacheSeriesOf(cv.state().Requests())
}

// numbers are the numbers of replies.
func numbers(replies []cacheReply) []int {
	var out []int
	for _, r := range replies {
		out = append(out, r.turn.Number)
	}
	return slices.Clip(out)
}
