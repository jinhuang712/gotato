package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// The list is the array of the Daemon's schedules with every field as the
// contract has it, those that are done among them.
func TestScheduleListPrintsTheSchedulesOfTheContract(t *testing.T) {
	for name, want := range map[string]string{
		"none": `[]`,
		"some": `[{"id":"sched-2","kind":"cron","expr":"0 9 * * *","prompt":"a < b","mode":"notify","context":"fresh","parent_session":"p",
			"workspace":"/w","model":"m","effort":"low","output":"o","created_at":"2026-06-15T08:50:00Z","next_run_at":"2026-06-16T09:00:00Z",
			"last_run_at":"2026-06-15T09:00:00Z","last_session_id":"s","last_status":"completed","run_count":1,"enabled":true},
			{"id":"sched-1","kind":"once","expr":"10m","prompt":"done","mode":"detach","created_at":"2026-06-14T08:50:00Z","run_count":1,"enabled":false}]`,
	} {
		t.Run(name, func(t *testing.T) {
			c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != contract.RouteSchedules {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				fmt.Fprintf(w, `{"schedules":%s}`, want)
			})
			got, err := answerOf[any](t, c, failingReader{}, "schedule", "list")
			if err != nil {
				t.Fatal(err)
			}
			var wanted any
			if err := json.Unmarshal([]byte(want), &wanted); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, wanted) {
				t.Errorf("printed %v, want %v", got, wanted)
			}
		})
	}
}

// A cancel deletes the one schedule it names and touches no Session, so a Run
// that the schedule started goes on.
func TestScheduleCancelDeletesOnlyTheSchedule(t *testing.T) {
	var seen []string
	c := sessionServer(t, func(w http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err != nil || len(body) > 0 {
			t.Errorf("body = %q, %v", body, err)
		}
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})
	out, err := operate(t, c, failingReader{}, "schedule", "cancel", "sched-1")
	if err != nil || out != "{\"ok\":true}\n" {
		t.Fatalf("printed %q, %v", out, err)
	}
	if want := []string{"DELETE /daemon/v1/schedules/sched-1"}; !slices.Equal(seen, want) {
		t.Errorf("requests = %q, want %q", seen, want)
	}
}

func TestScheduleCancelReportsAnUnknownID(t *testing.T) {
	c := sessionServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":"not_found","message":"no such schedule"}`)
	})
	out, err := operate(t, c, nil, "schedule", "cancel", "sched-gone")
	if !client.IsCode(err, "not_found") || exitCode(err) != exitFailure || out != "" {
		t.Errorf("stdout %q, error %v", out, err)
	}
}

func TestSchedulesAreDiscoverable(t *testing.T) {
	cmd := Command{}
	list, cancel := cmd.manual("schedule list"), cmd.manual("schedule cancel")
	if list.Usage != "gotato schedule list" || list.IO["effect"] != effectRead || len(list.Arguments) != 0 || len(list.Options) != 0 {
		t.Errorf("list: %+v", list)
	}
	if want := []argument{{Name: "ID", Type: "string", Count: "1"}}; cancel.Usage != "gotato schedule cancel ID" || !reflect.DeepEqual(cancel.Arguments, want) {
		t.Errorf("cancel: %+v", cancel)
	}
	if cancel.IO["effect"] != "cancel" || !slices.Equal(cancel.Examples, []string{`gotato schedule cancel "$id"`}) {
		t.Errorf("cancel: %v, examples %q", cancel.IO, cancel.Examples)
	}
	// Only the runs to come are canceled, and the manual says how to stop one under way.
	if !strings.Contains(cancel.Notes, "schedule list") || !strings.Contains(cancel.Notes, "session stop") {
		t.Errorf("cancel note: %q", cancel.Notes)
	}
	var out, notes bytes.Buffer
	if code := cmd.Execute([]string{"schedule"}, failingReader{}, &out, &notes); code != exitOK || notes.Len() > 0 {
		t.Fatalf("exited %d: %s", code, &notes)
	}
	for _, name := range []string{"list ", "cancel "} {
		if !strings.Contains(out.String(), "\n"+name) {
			t.Errorf("the group shows no %s:\n%s", name, &out)
		}
	}
}

const (
	schedulesDropped = "--temporary drops active schedules on exit: 1. Run without it to keep them."
	detachedStopped  = "--temporary stops running detached sessions on exit: 1. Run without it to keep them."
)

// spawning is a fake provider whose model makes one spawn call of args, and then
// answers as after does. A Session it starts gets no reply before the test or
// the harness ends.
func spawning(t *testing.T, args string, after http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	ended := t.Context().Done()
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch body := string(raw); {
		case strings.Contains(body, "Spawned session rules"):
			select {
			case <-r.Context().Done():
			case <-ended:
			}
		case strings.Contains(body, "tool_result"):
			after(w, r)
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, spawnCall(args))
		}
	}
}

// What ends with a --temporary harness is said on standard error alone, in every
// form of output, and the prompt still succeeds.
func TestTemporaryWarnsOfWhatEndsWithIt(t *testing.T) {
	const scheduled, detached = `{"prompt":"later","after":"1h"}`, `{"prompt":"hold on","mode":"detach"}`
	asText := func(t *testing.T, out string) {
		t.Helper()
		if out != "pong\n" {
			t.Errorf("printed %q, want the answer alone", out)
		}
	}
	for _, tc := range []struct {
		name, spawn, notes string
		args               []string
		check              func(t *testing.T, out string)
	}{
		{"schedule as text", scheduled, "gotato: " + schedulesDropped + "\n", nil, asText},
		{"detached session", detached, "gotato: " + detachedStopped + "\n", nil, asText},
		{"JSON result", scheduled, "gotato: " + schedulesDropped + "\n", []string{"--format", "json"}, func(t *testing.T, out string) {
			t.Helper()
			var got receipt
			if err := json.Unmarshal([]byte(out), &got); err != nil || got.Status != "completed" || got.Answer != "pong" || got.Error != "" {
				t.Errorf("printed %s (%v)", out, err)
			}
		}},
		{"JSON events", scheduled, "gotato: " + schedulesDropped + "\n", []string{"--json"}, func(t *testing.T, out string) {
			t.Helper()
			events := eventsOf(t, out)
			if last := events[len(events)-1]; last["kind"] != "run_ended" || last["status"] != "completed" {
				t.Errorf("the last Event = %v", last)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeProvider(t, spawning(t, tc.spawn, pong))
			var out, notes bytes.Buffer
			args := slices.Concat([]string{"--temporary"}, tc.args, []string{"start it"})
			if code := (Command{}).Execute(args, strings.NewReader(""), &out, &notes); code != exitOK {
				t.Fatalf("exited %d: %s", code, &notes)
			}
			if notes.String() != tc.notes {
				t.Errorf("said %q, want %q", &notes, tc.notes)
			}
			tc.check(t, out.String())
		})
	}
}

func TestTemporaryWarnsInJSONWithJSONErrors(t *testing.T) {
	fakeProvider(t, spawning(t, `{"prompt":"later","every":"1h","mode":"detach"}`, pong))
	var out, notes bytes.Buffer
	if code := (Command{}).Execute([]string{"--json-errors", "--temporary", "start it"}, strings.NewReader(""), &out, &notes); code != exitOK {
		t.Fatalf("exited %d: %s", code, &notes)
	}
	var got map[string]string
	want := map[string]string{"kind": "warning", "message": schedulesDropped}
	if err := json.Unmarshal(notes.Bytes(), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("said %s (%v), want %v", &notes, err, want)
	}
}

// Control+C drops a schedule as any other exit does, and still exits 130.
func TestTemporaryWarnsAfterControlC(t *testing.T) {
	hold := newHolding()
	fakeProvider(t, spawning(t, `{"prompt":"later","after":"1h"}`, hold.ServeHTTP))
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	type result struct {
		notes string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		_, notes, err := invoke(ctx, "", "--temporary", "start it")
		done <- result{notes, err}
	}()
	testkit.Receive(t, "the request after the spawn", hold.arrived)
	interrupt()
	got := testkit.Receive(t, "the command to return after the interrupt", done)
	if !errors.Is(got.err, errInterrupted) || got.notes != "gotato: "+schedulesDropped+"\n" {
		t.Errorf("said %q with error %v", got.notes, got.err)
	}
}

// What is over is not warned of, nor the conversation itself, and a list that
// cannot be read is no reason to say or fail anything.
func TestTemporaryIsQuietWhenNothingIsDropped(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"nothing active": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == contract.RouteSchedules {
				fmt.Fprint(w, `{"schedules":[{"id":"sched-1","kind":"once","enabled":false}]}`)
				return
			}
			fmt.Fprint(w, `{"sessions":[{"id":"ended","spawn_mode":"detach"},{"id":"own","running":true}]}`)
		},
		"unreadable": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
	} {
		t.Run(name, func(t *testing.T) {
			var notes bytes.Buffer
			invocation{notes: &notes}.sayDropped(t.Context(), sessionServer(t, handler))
			if notes.Len() > 0 {
				t.Errorf("said %q, want nothing", &notes)
			}
		})
	}
}
