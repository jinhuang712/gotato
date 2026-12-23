package window

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// speedReply is one reply of a conversation made for the Speed view: when its
// request started after the first one, how long it took, its time to the first
// token, all in microseconds, its output tokens, and whether a compaction came
// before it.
type speedReply struct {
	at, elapsed, first int64
	output             uint64
	compacted          bool
}

// speedStart is when the first request of the record started.
var speedStart = time.Date(2026, 12, 14, 7, 6, 16, 150495000, time.UTC)

// speedRecord is the conversation the prototype of the view was approved with:
// 67 replies and 12 compactions.
var speedRecord = []speedReply{
	{0, 15013695, 1559038, 1641, false}, {15021169, 23438156, 952947, 2608, false}, {38464266, 2690509, 1287069, 163, false},
	{41158507, 9450735, 1108501, 1123, false}, {50615387, 5897000, 956198, 712, false}, {56519455, 5069695, 1075771, 623, false},
	{69491741, 5310489, 1502246, 594, true}, {74813175, 4713050, 1033662, 577, false}, {79530186, 4987429, 1185738, 565, false},
	{84522484, 4744414, 1536287, 556, false}, {89270009, 10190548, 986653, 1344, false}, {99470458, 4845940, 1526548, 570, false},
	{110141466, 8833221, 1011156, 1103, true}, {118980177, 19569030, 1326421, 2216, false}, {138552206, 6139344, 1284116, 698, false},
	{144697643, 6413050, 1144140, 746, false}, {151115374, 5835602, 1196744, 640, false}, {163894460, 8771930, 1261665, 954, true},
	{172672169, 5467014, 1041078, 608, false}, {178144217, 4963272, 1101059, 580, false}, {183112526, 4936470, 1345391, 564, false},
	{188054689, 4658660, 1240128, 563, false}, {203811816, 5513237, 1347425, 592, true}, {209330406, 5068663, 939904, 603, false},
	{214404385, 5977542, 1156442, 662, false}, {220385382, 6744852, 1192395, 762, false}, {227135725, 4812256, 1228995, 534, false},
	{274319555, 5777305, 1898906, 570, true}, {280101598, 4858386, 1295852, 558, false}, {284965969, 9352071, 1132001, 1091, false},
	{294322888, 5176207, 1331419, 576, false}, {299516117, 5406734, 1119539, 600, false}, {374794896, 5722231, 1221311, 653, true},
	{380524019, 5944415, 1465495, 659, false}, {386498521, 5072953, 1298738, 583, false}, {391577775, 8109657, 1646640, 956, false},
	{399694165, 9250879, 1190859, 1136, false}, {418162920, 12540486, 1344077, 1607, true}, {430708685, 10182942, 1230961, 1394, false},
	{440897178, 6066913, 1313857, 705, false}, {500061823, 6088393, 1379927, 698, true}, {506156245, 7288242, 1334091, 870, false},
	{513451050, 6461397, 1156240, 733, false}, {519917780, 8948860, 1311092, 1103, false}, {528872704, 9593651, 1460345, 1209, false},
	{547369954, 10781457, 2003133, 1075, true}, {558156968, 6284343, 1488029, 664, false}, {564446573, 5384669, 1320588, 614, false},
	{569837295, 6491361, 1509537, 653, false}, {640092202, 6159779, 1453388, 688, true}, {646257448, 5778170, 1411253, 635, false},
	{652040644, 8286820, 1176878, 1050, false}, {660333474, 5457844, 1201143, 624, false}, {665794945, 5269853, 1215724, 599, false},
	{752309495, 5920876, 1420278, 592, true}, {758258326, 5834493, 1329576, 646, false}, {764097428, 5641108, 1468899, 606, false},
	{769743235, 6350595, 1172193, 714, false}, {776102171, 5231766, 1194727, 612, false}, {904751119, 5261927, 1212164, 603, true},
	{910019043, 7428201, 1166911, 708, false}, {917450906, 12543834, 1582889, 1322, false}, {930005356, 5468864, 1632302, 634, false},
	{935538271, 7333634, 1737534, 723, false}, {942920161, 2270552, 1461685, 142, false}, {945205871, 2421190, 1694393, 144, false},
	{947640737, 3626844, 1924176, 277, false},
}

// manyReplies is a conversation of n replies ten seconds apart, compacted
// before each fiftieth.
func manyReplies(n int) []speedReply {
	out := make([]speedReply, n)
	for i := range out {
		out[i] = speedReply{int64(i) * 10_000_000, 5_000_000 + int64(i%7)*400_000, 900_000 + int64(i%5)*100_000, 500 + uint64(i%11)*20, i > 0 && i%50 == 0}
	}
	return out
}

// speedEvents are the Events of a conversation of the given replies in one Run.
func speedEvents(replies []speedReply) []core.Event {
	var events []core.Event
	// Each header is numbered as it is made, in the order of the Events.
	var number uint64
	head := func(turn int, at time.Time) core.Header {
		number++
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: models.TurnNumber(turn), Number: number, Time: at}
	}
	events = append(events, core.RunStarted{Header: head(0, speedStart)})
	for i, r := range replies {
		at := speedStart.Add(time.Duration(r.at) * time.Microsecond)
		after := func(us int64) time.Time { return at.Add(time.Duration(us) * time.Microsecond) }
		if r.compacted {
			events = append(events, core.CompactionEnded{Header: head(i, at), Why: core.CompactionWhyPastCeiling, Compaction: &core.Compaction{At: at}})
		}
		id := models.MessageID(fmt.Sprint("reply-", i))
		message := models.AssistantMessage("Done.")
		message.ID, message.Usage.OutputTokens = id, r.output
		events = append(events, core.TurnStarted{Header: head(i+1, at)}, core.ReplyStarted{Header: head(i+1, at), MessageID: id})
		if r.first > 0 {
			events = append(events, core.TextDelta{Header: head(i+1, after(r.first)), MessageID: id, Text: "Done."})
		}
		events = append(events, core.ReplyEnded{Header: head(i+1, after(r.elapsed)), Message: message},
			core.TurnEnded{Header: head(i+1, after(r.elapsed)), Usage: message.Usage})
	}
	return append(events, core.RunEnded{Header: head(len(replies), speedStart)})
}

// speedRig is a conversation of the given replies with the Speed view open.
func speedRig(t *testing.T, replies []speedReply, width, height float32) *cardRig {
	t.Helper()
	a, _ := usageAppWith(t, speedEvents(replies))
	return viewRig(t, a, cardSpeed, width, height)
}

// click clicks what is labeled or shows name.
func (r *cardRig) click(name string) {
	r.t.Helper()
	if err := r.tt.Click(name); err != nil {
		r.t.Fatalf("%v: %q", err, r.tt.Texts())
	}
	settle(r.tt)
}

// chartArea is where the curve of a measure is drawn.
func (r *cardRig) chartArea(m speedMetric) ui.Rect {
	r.t.Helper()
	c := (&speedView{kit: r.app.kit}).speedCharts()[m]
	return c.room.area(r.mustFind(c.title + " chart"))
}

// plotted is the whole record as the view draws it on an axis.
func plotted(t *testing.T, axis int) *speedPlot {
	t.Helper()
	return newSpeedPlot(recordSeries(t).within(speedWindow{}), axis)
}

// sample is the point of the reply of the given number, spaced evenly.
func (r *cardRig) sample(m speedMetric, number int) ui.Point {
	r.t.Helper()
	area := r.chartArea(m)
	n := len(speedSeriesOf(r.app.usage.requests.Peek()).samples)
	return ui.Point{X: area.X + area.W*float32(number-1)/float32(n-1), Y: area.Y + area.H/2}
}

// shownGap is the gap of the record the tests point at, a compaction of 2m 03s.
const shownGap = 11

// gapPoint is the middle of that gap on the time axis.
func (r *cardRig) gapPoint() ui.Point {
	r.t.Helper()
	from, to := plotted(r.t, axisTime).span(shownGap)
	area := r.chartArea(speedRate)
	return ui.Point{X: area.X + area.W*(from+to)/2, Y: area.Y + area.H/2}
}

// track is the point a fraction along the track of the session.
func (r *cardRig) track(f float32) ui.Point {
	r.t.Helper()
	box := r.mustFind("Time range")
	area := trackArea(box)
	return ui.Point{X: area.X + area.W*f, Y: box.Y + box.H/2}
}

// trackRange is the range the track says it holds, to the second.
func (r *cardRig) trackRange() timeRange {
	r.t.Helper()
	info, ok := r.tt.AccessNamed("Time range")
	if !ok || len(info.Value) != len("00:00:00 – 00:00:00") {
		r.t.Fatalf("the track says %q", info.Value)
	}
	from, err := time.Parse(secondLayout, info.Value[:8])
	if err != nil {
		r.t.Fatal(err)
	}
	to, err := time.Parse(secondLayout, info.Value[len(info.Value)-8:])
	if err != nil {
		r.t.Fatal(err)
	}
	return timeRange{from, to}
}
