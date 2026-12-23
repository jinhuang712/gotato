package timeline_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// planner builds the Events of an Agent that reports plans.
type planner struct {
	t      *testing.T
	q      *seq
	events []core.Event
	calls  int
}

func newPlanner(t *testing.T) *planner {
	t.Helper()
	return &planner{t: t, q: newSeq()}
}

// says adds one accepted report and returns when it was accepted.
func (p *planner) says(u contract.SessionUpdate) time.Time {
	p.calls++
	id := models.ToolCallID(fmt.Sprint("c", p.calls))
	p.events = append(p.events,
		core.ReplyEnded{Header: p.q.stored(), Message: replyMsg(models.MessageID("m-"+id), "", "", call(p.t, id, contract.ToolUpdateSession, u))},
		core.ToolResultCommitted{Header: p.q.stored(), CallID: id, Status: models.ToolResultStatusOK, Message: resultMsg(models.MessageID("r-"+id), id, models.ToolResultStatusOK, "ok", nil)})
	return p.q.at
}

// lists adds a report of a list alone: "a:done b:pending".
func (p *planner) lists(list string) time.Time {
	return p.says(contract.SessionUpdate{Steps: stepList(list)})
}

func stepList(list string) []contract.Step {
	steps := []contract.Step{}
	for field := range strings.FieldsSeq(list) {
		label, state, _ := strings.Cut(field, ":")
		steps = append(steps, contract.Step{Label: label, State: contract.StepState(state)})
	}
	return steps
}

// planText writes a plan: its name, its status, its steps and its time.
func planText(name, status, list string, at time.Time) string {
	return fmt.Sprintf("%s|%s|%s|%s", name, status, list, at.Format(time.TimeOnly))
}

func planTexts(plans []timeline.Plan) []string {
	out := []string{}
	for _, p := range plans {
		var steps []string
		for _, st := range p.Steps {
			steps = append(steps, st.Label+":"+string(st.State))
		}
		out = append(out, planText(p.Name, p.Status, strings.Join(steps, " "), p.At))
	}
	return out
}

// wantPlans fails unless the earlier plans are want, folded live and folded
// again from the same Events, and over a State that has them already.
func (p *planner) wantPlans(want ...string) {
	p.t.Helper()
	s := fold(p.events)
	applyAll(s, p.events)
	for name, s := range map[string]*timeline.State{"live": fold(p.events), "replayed": s} {
		if got := planTexts(s.EarlierPlans()); !slices.Equal(got, append([]string{}, want...)) {
			p.t.Errorf("%s: the earlier plans are\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A list that shares no label with the one before starts a new plan, and the
// earlier ones come newest first, as they were last reported.
func TestAListOfOtherStepsIsAnotherPlan(t *testing.T) {
	p := newPlanner(t)
	p.wantPlans()
	p.lists("a:in_progress b:pending")
	p.wantPlans()
	first := p.lists("a:done b:blocked")
	p.lists("c:pending")
	second := p.lists("c:done d:pending")
	p.lists("e:pending")
	p.wantPlans(planText("c", "", "c:done d:pending", second), planText("a", "", "a:done b:blocked", first))
}

// Steps that come, go or change their state leave it the same plan while one
// label stays from each list to the next.
func TestAChangedListIsTheSamePlan(t *testing.T) {
	p := newPlanner(t)
	for _, list := range []string{"a:pending b:pending", "a:done b:done", "b:done c:pending d:pending", "d:in_progress", "d:done"} {
		p.lists(list)
	}
	p.wantPlans()
}

// An empty list ends the plan that stood, and is none itself. The next list is
// another plan, though it has the same steps.
func TestAClearedListEndsItsPlan(t *testing.T) {
	p := newPlanner(t)
	p.lists("")
	p.wantPlans()
	first := p.lists("a:done")
	p.says(contract.SessionUpdate{Title: "Later", Status: "Rest", Steps: []contract.Step{}})
	want := planText("a", "", "a:done", first)
	p.wantPlans(want)
	p.lists("")
	p.says(contract.SessionUpdate{Status: "Nothing to do"})
	p.wantPlans(want)
	second := p.lists("a:pending")
	p.wantPlans(want)
	p.lists("")
	p.wantPlans(planText("a", "", "a:pending", second), want)
}

// A plan has the title and the status reported while it stood, and not those
// of the plans beside it. A report without a list belongs to it too.
func TestAPlanHasItsOwnNameAndStatus(t *testing.T) {
	p := newPlanner(t)
	p.says(contract.SessionUpdate{Title: "Before", Status: "Looking"})
	first := p.lists("a:pending")
	p.says(contract.SessionUpdate{Title: "Second", Status: "On c", Steps: stepList("c:pending")})
	p.says(contract.SessionUpdate{Title: "Second, named again"})
	second := p.says(contract.SessionUpdate{Status: "c is done"})
	third := p.lists("d:done")
	p.lists("e:done")
	p.wantPlans(
		planText("d", "", "d:done", third),
		planText("Second, named again", "c is done", "c:pending", second),
		planText("a", "", "a:pending", first))
}

// A report the tool refused makes no plan.
func TestARefusedReportIsNoPlan(t *testing.T) {
	p := newPlanner(t)
	p.lists("a:done")
	p.lists("b:done")
	refused, ok := p.events[len(p.events)-1].(core.ToolResultCommitted)
	if !ok {
		t.Fatalf("the last Event is %T, not a tool result", p.events[len(p.events)-1])
	}
	refused.Status = models.ToolResultStatusFailed
	p.events[len(p.events)-1] = refused
	p.wantPlans()
}

// A Session that went back has the plans of what it kept, and a report that was
// left behind changes none of them.
func TestARewindTakesItsPlansBack(t *testing.T) {
	p := newPlanner(t)
	first := p.lists("a:done")
	p.lists("b:pending")
	kept := p.q.number
	second := p.q.at
	p.lists("b:done")
	p.lists("c:done")
	p.lists("d:done")
	p.events = append(p.events, core.SessionRewound{Header: p.q.stored(), Kept: kept})
	a := planText("a", "", "a:done", first)
	p.wantPlans(a)
	p.lists("e:done")
	p.wantPlans(planText("b", "", "b:pending", second), a)
}

// The part of a conversation that was left has the plans of its own.
func TestABranchHasItsEarlierPlans(t *testing.T) {
	k := &talk{t: t, q: newSeq(), before: map[string]uint64{}}
	k.run("a")
	k.run("b")
	k.run("c")
	k.back("b")
	k.run("d")
	s := fold(k.events)
	names := func(plans []timeline.Plan) (out []string) {
		for _, p := range plans {
			out = append(out, p.Name)
		}
		return out
	}
	branch, _ := s.BranchOf("u-b")
	if got := names(branch.EarlierPlans); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("the branch of b has the earlier plans %q", got)
	}
	if got := names(s.EarlierPlans()); !slices.Equal(got, []string{"a"}) {
		t.Errorf("the conversation as it stands has the earlier plans %q", got)
	}
}

// A compaction in the middle of a plan does not part it, and the copied log a
// fork starts with shows its plans once.
func TestACompactionAndAForkRepeatNoPlan(t *testing.T) {
	p := newPlanner(t)
	p.events = append(p.events, core.SessionCreated{Header: p.q.stored()})
	first := p.lists("a:done")
	p.lists("b:pending")
	p.events = append(p.events, core.CompactionStarted{Header: p.q.stored()}, core.CompactionEnded{Header: p.q.stored(), Compaction: &core.Compaction{}})
	p.lists("b:pending")
	second := p.lists("b:done")
	want := []string{planText("a", "", "a:done", first)}
	p.wantPlans(want...)

	// The fork's log is the parent's with a session_created of its own.
	created, ok := p.events[0].(core.SessionCreated)
	if !ok {
		t.Fatalf("the first Event is %T, not session_created", p.events[0])
	}
	created.ForkedFrom = &core.ForkedFrom{SessionID: "s0", Number: p.q.number}
	p.events[0] = created
	p.wantPlans(want...)
	p.lists("c:done")
	p.wantPlans(append([]string{planText("b", "", "b:done", second)}, want...)...)
}

// Every plan has a number of its own, which stays as others come.
func TestPlansAreToldApart(t *testing.T) {
	p := newPlanner(t)
	for _, list := range []string{"a:done", "", "a:done", "", "a:done", ""} {
		p.lists(list)
	}
	plans := fold(p.events).EarlierPlans()
	if len(plans) != 3 || plans[0].Number <= plans[1].Number || plans[1].Number <= plans[2].Number {
		t.Fatalf("plans: %+v", plans)
	}
	p.lists("b:done")
	p.lists("c:done")
	if later := fold(p.events).EarlierPlans(); len(later) != 4 || later[3].Number != plans[2].Number || later[1].Number != plans[0].Number {
		t.Errorf("after another plan: %+v", later)
	}
}
