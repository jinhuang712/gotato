package core

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/token"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/layercheck"
	"github.com/jinhuang712/gotato/models"
)

// An Event is one flat JSON object whose kind names its type, and it comes back
// as the type it was.
func TestEventJSONIsFlatAndRoundTrips(t *testing.T) {
	t.Parallel()
	ended := RunEnded{
		Time: time.Date(2026, 10, 18, 1, 2, 3, 0, time.UTC), SessionID: "s1", Number: 7, RunID: "r1", Turn: 2,
		Status: RunStatusFailed, Cause: models.CodeModelFailure, Turns: 2, Usage: models.Usage{InputTokens: 5},
	}
	data, err := MarshalEvent(ended)
	if err != nil {
		t.Fatal(err)
	}
	var flat map[string]any
	if err := json.Unmarshal(data, &flat); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"kind", "time", "session_id", "number", "run_id", "turn", "status", "cause"} {
		if _, ok := flat[key]; !ok {
			t.Errorf("RunEnded JSON has no %q: %s", key, data)
		}
	}
	if flat["kind"] != "run_ended" {
		t.Fatalf("kind = %v", flat["kind"])
	}
	back, err := UnmarshalEvent(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, Event(ended)) {
		t.Fatalf("round trip = %#v, want %#v", back, ended)
	}
}

func TestCompactionTokenRateJSON(t *testing.T) {
	t.Parallel()
	for _, rate := range []float64{0, 2.5} {
		ended := CompactionEnded{Compaction: &Compaction{Recap: "none", TokenRate: rate}}
		data, err := MarshalEvent(ended)
		if err != nil {
			t.Fatal(err)
		}
		if hasRate := strings.Contains(string(data), `"token_rate":`); hasRate != (rate != 0) {
			t.Errorf("wrong token_rate presence in %s", data)
		}
		back, err := UnmarshalEvent(data)
		if err != nil || !reflect.DeepEqual(back, ended) {
			t.Errorf("round trip of %s = %+v, %v, want %+v", data, back, err, ended)
		}
	}
}

func TestCompactionFailedRecapUsageJSON(t *testing.T) {
	t.Parallel()
	header := Header{Time: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
	failed := CompactionFailed{Header: header, Why: CompactionWhyOnDemand, Cause: models.CodeCanceled}
	for _, usage := range []*models.Usage{nil, {InputTokens: 9, OutputTokens: 3, TotalTokens: 12, CacheReadTokens: 4}} {
		failed.RecapUsage = usage
		data, err := MarshalEvent(failed)
		if err != nil {
			t.Fatal(err)
		}
		if hasUsage := strings.Contains(string(data), `"recap_usage":`); hasUsage != (usage != nil) {
			t.Errorf("wrong recap_usage presence in %s", data)
		}
		back, err := UnmarshalEvent(data)
		if err != nil || !reflect.DeepEqual(back, failed) {
			t.Errorf("round trip of %s = %+v, %v, want %+v", data, back, err, failed)
		}
	}
}

// Every kind round-trips through JSON as its own type, and names itself.
func TestEveryKindDecodesToItsType(t *testing.T) {
	t.Parallel()
	for kind, decode := range eventDecoders {
		event, err := decode([]byte(`{"time":"2026-10-18T00:00:00Z"}`))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if event.Kind() != kind {
			t.Errorf("a %s decodes to a type that says %s", kind, event.Kind())
		}
		data, err := json.Marshal(event)
		if err != nil || !strings.Contains(string(data), `"kind":"`+string(kind)+`"`) {
			t.Errorf("%s marshals as %s (%v)", kind, data, err)
		}
		switch event.Class() {
		case EventClassStored, EventClassDelta, EventClassInstance:
		default:
			t.Errorf("%s has class %q, want one of the three", kind, event.Class())
		}
	}
}

// A message_queued that v0.3.10 stored names its message by a message_id of its
// own. The ID is read into the Message, unless the Message has one, and an
// Event is written with the Message alone.
func TestAQueuedMessageKeepsItsIDFromAnEarlierVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, data string
		want       models.Message
	}{
		{"legacy", `{"kind":"message_queued","number":4,"run_id":"r1","message_id":"m1","source":"steer"}`, models.Message{ID: "m1"}},
		{"current", `{"kind":"message_queued","number":4,"run_id":"r1","message":{"id":"m2","role":"user"},"source":"steer"}`, models.Message{ID: "m2", Role: models.RoleUser}},
		{"both", `{"kind":"message_queued","number":4,"run_id":"r1","message_id":"m1","message":{"id":"m2","role":"user"},"source":"steer"}`, models.Message{ID: "m2", Role: models.RoleUser}},
	} {
		event, err := UnmarshalEvent([]byte(tc.data))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		header := Header{Number: 4, RunID: "r1"}
		want := MessageQueued{Header: header, Message: tc.want, Source: MessageSourceSteer}
		if !reflect.DeepEqual(event, Event(want)) {
			t.Errorf("%s: event = %#v, want %#v", tc.name, event, want)
		}
		again, err := MarshalEvent(event)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if strings.Contains(string(again), `"message_id"`) || !strings.Contains(string(again), `"message":{"id":"`+string(tc.want.ID)+`"`) {
			t.Errorf("%s: written again as %s, want the Message alone", tc.name, again)
		}
	}
}

// A kind this version does not know is kept, not refused.
func TestUnknownKindIsKept(t *testing.T) {
	t.Parallel()
	data := []byte(`{"kind":"from_the_future","time":"2026-10-18T00:00:00Z","session_id":"s","number":3,"extra":1}`)
	event, err := UnmarshalEvent(data)
	if err != nil {
		t.Fatal(err)
	}
	unknown, ok := event.(UnknownEvent)
	if !ok || unknown.Kind() != "from_the_future" || unknown.Head().Number != 3 {
		t.Fatalf("event = %#v", event)
	}
	again, _ := json.Marshal(unknown)
	if !bytes.Equal(again, data) {
		t.Fatalf("an unknown Event is passed on as it was: %s", again)
	}
}

// A reasoning delta from the model is sent as a ReasoningDelta, and never
// stored.
func TestReasoningDeltaIsSentNotStored(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{{
		{Kind: models.ModelEventKindReasoningDelta, Text: "think"},
		{Kind: models.ModelEventKindReasoningDelta, Text: " hard"},
		{Kind: models.ModelEventKindTextDelta, Text: "answer"},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)
	if _, err := agent.Prompt(context.Background(), models.UserMessage("hi")); err != nil {
		t.Fatal(err)
	}
	var text []string
	for _, event := range seen.events() {
		if e, ok := event.(ReasoningDelta); ok {
			text = append(text, e.Text)
			if e.Class() != EventClassDelta || e.MessageID == "" {
				t.Fatalf("ReasoningDelta = %+v", e)
			}
		}
	}
	if len(text) != 2 || text[0] != "think" || text[1] != " hard" {
		t.Fatalf("ReasoningDelta texts = %q", text)
	}
}

// TestEventFieldsAreWrittenOneWay pins the JSON keys that name the same thing
// the same way on every Event: a Tool is tool_id, a duration is a
// number with its fraction, and a notice that waits is a whole Message, as one
// that was committed is.
func TestEventFieldsAreWrittenOneWay(t *testing.T) {
	t.Parallel()
	notice := newNotice(models.NoticeSourceService, "order_update", nil)
	said := map[string]any{"role": "notice", "notice": map[string]any{"kind": "order_update", "source": "service"}}
	events := []struct {
		event Event
		want  map[string]any
		gone  []string
	}{
		{NoticeQueued{Message: notice}, map[string]any{"kind": "notice_queued", "message": said}, []string{"notice_kind", "text"}},
		{NoticeCommitted{Message: notice}, map[string]any{"kind": "notice_committed", "message": said}, nil},
		{ToolEnded{}, map[string]any{"tool_id": ""}, nil},
		{ToolResultSpilled{}, map[string]any{"tool_id": ""}, nil},
		{TurnEnded{ElapsedMS: 1.25}, map[string]any{"elapsed_ms": 1.25}, nil},
		{RunEnded{ElapsedMS: 2.5}, map[string]any{"elapsed_ms": 2.5}, nil},
		{ModelRetried{WaitMS: 0.5}, map[string]any{"wait_ms": 0.5}, nil},
		{CompactionFailed{ElapsedMS: 12.5}, map[string]any{"elapsed_ms": 12.5}, nil},
	}
	for _, c := range events {
		data, err := json.Marshal(c.event)
		if err != nil {
			t.Fatalf("%T: %v", c.event, err)
		}
		var got map[string]any
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("%T: %v", c.event, err)
		}
		for key, want := range c.want {
			if g, ok := got[key]; !ok || !jsonEqual(g, want) {
				t.Errorf("%T: %q = %v (present %v), want %v in %s", c.event, key, g, ok, want, data)
			}
		}
		for _, key := range c.gone {
			if _, ok := got[key]; ok {
				t.Errorf("%T: old key %q still written in %s", c.event, key, data)
			}
		}
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// classOfKind is the class of the type that decodes the kind, or "" when
// no type of this package does.
func classOfKind(kind EventKind) EventClass {
	decode, ok := eventDecoders[kind]
	if !ok {
		return ""
	}
	event, err := decode([]byte(`{}`))
	if err != nil {
		return ""
	}
	return event.Class()
}

// The files that declare a package's Events: the types in eventsFile, and
// their kinds there or in eventKindsFile.
const (
	eventsFile     = "events.go"
	eventKindsFile = "eventkinds.go"
)

// Every Event type is declared in its package's events.go, and every kind
// there or in eventkinds.go, so what a user can read is in one place per
// package, and a new Event is added there on purpose.
func TestEventsAreDeclaredInOneFile(t *testing.T) {
	t.Parallel()
	found := 0
	eachFile(t, extensionPackages, func(pkg string, file layercheck.File) {
		for _, name := range eventTypes(file.File) {
			found++
			if file.Name != eventsFile {
				t.Errorf("the Event %s.%s is declared in %s: move it to %s/%s", pkg, name, file.Name, pkg, eventsFile)
			}
		}
		for _, name := range eventKinds(file.File) {
			if file.Name != eventsFile && file.Name != eventKindsFile {
				t.Errorf("the kind %s.%s is declared in %s: move it to %s/%s or %s", pkg, name, file.Name, pkg, eventsFile, eventKindsFile)
			}
		}
	})
	if found == 0 {
		t.Fatal("no Event type was found: the check reads nothing")
	}
}

// eventTypes returns the exported struct types of file that embed a Header,
// which is what makes a type an Event.
func eventTypes(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			typ, ok := spec.(*ast.TypeSpec)
			if !ok || !typ.Name.IsExported() {
				continue
			}
			if st, ok := typ.Type.(*ast.StructType); ok && embedsHeader(st) {
				out = append(out, typ.Name.Name)
			}
		}
	}
	return out
}

// embedsHeader reports whether st embeds Header, or core.Header.
func embedsHeader(st *ast.StructType) bool {
	for _, field := range st.Fields.List {
		if len(field.Names) != 0 {
			continue
		}
		switch e := field.Type.(type) {
		case *ast.Ident:
			if e.Name == "Header" {
				return true
			}
		case *ast.SelectorExpr:
			if e.Sel.Name == "Header" {
				return true
			}
		}
	}
	return false
}

// eventKinds returns the exported constants of file whose type is EventKind.
func eventKinds(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typ := ""
			switch e := value.Type.(type) {
			case *ast.Ident:
				typ = e.Name
			case *ast.SelectorExpr:
				typ = e.Sel.Name
			}
			if typ != "EventKind" {
				continue
			}
			for _, name := range value.Names {
				if name.IsExported() {
					out = append(out, name.Name)
				}
			}
		}
	}
	return out
}

// The error text of a Recap is written when there is one, and reads back.
func TestCompactionEndedRecapErrorTextJSON(t *testing.T) {
	t.Parallel()
	ended := CompactionEnded{Compaction: &Compaction{Recap: "none", RecapError: "model_failure"}}
	for _, message := range []string{"", "HTTP 400: Request is missing x-opencode-session"} {
		ended.Compaction.RecapErrorText = message
		data, err := MarshalEvent(ended)
		if err != nil {
			t.Fatal(err)
		}
		if hasText := strings.Contains(string(data), `"recap_error_text":`); hasText != (message != "") {
			t.Errorf("wrong recap_error_text presence in %s", data)
		}
		back, err := UnmarshalEvent(data)
		if err != nil || !reflect.DeepEqual(back, ended) {
			t.Errorf("round trip of %s = %+v, %v, want %+v", data, back, err, ended)
		}
	}
}

func TestNewHeaderUsesUTC(t *testing.T) {
	t.Parallel()
	h := NewHeader("s1", "r1", 1)
	if h.Time.Location().String() != "UTC" {
		t.Errorf("NewHeader().Time.Location() = %q, want UTC", h.Time.Location())
	}
}
