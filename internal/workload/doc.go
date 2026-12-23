// Package workload drives the reference workload, which the Runtime's goals
// measure, through a host.Runner, and reports what it saw: how each task went,
// every failed Run, tool call and check with its cause, token usage and cost,
// the time Gotato adds per Turn next to the model's own time, the time to load
// a Session, and whether each Turn's Context matches an inspection of the
// Transcript it was built from (O9).
//
// In CI the tasks from reftasks.ReferenceTasks run with their fake Models. The
// live run passes a real Model and its price:
//
//	report, err := workload.Run(ctx, workload.Config{
//	    Model:     client,
//	    ModelName: "your-model",
//	    Price:     catalog.Prices{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75},
//	}, reftasks.ReferenceTasks())
//
// Every number about a Run comes from the Runner's Events and RunResults,
// including the store's time to load and save the Session (session_loaded and
// session_saved), so a team can compute the same numbers from its own
// telemetry.
package workload
