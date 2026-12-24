// Command gotato-workload runs the reference workload, which the Runtime's
// goals measure, and prints its report as JSON on stdout.
//
// With no flags it plays every task with its fake model, as CI does. With
// -live it plays them against a model of the catalog, named as
// provider/model: the live run. The live run calls a paid model, so it runs on
// demand, never in CI.
//
//	gotato-workload -tasks lookup,history_100 -plays 20 -concurrency 4
//	gotato-workload -live opencode-go/deepseek-v4.1-flash
//
// The key is read from the variable that the catalog names for the provider.
// -catalog reads the providers from a file instead of the catalog that ships,
// for a gateway of your own. The file is in the catalog's own form:
//
//	{"providers": {"mine": {
//	  "env": ["MY_GATEWAY_KEY"],
//	  "wire": "openai-chat-completions",
//	  "endpoint": "https://gateway.example.com/v1/chat/completions",
//	  "models": {"my-model": {"window": 200000}}
//	}}}
//
// -recap-check runs the payments check instead of the tasks: it plays a
// conversation whose facts only Tool Results held, compacts the Session with
// the Recap the model writes, and prints the share of questions answered before
// and after. A team runs it on its own gateway before it turns the model's
// Recap on:
//
//	gotato-workload -recap-check -live mine/my-model -catalog gateway.json -min-share 0.8 -price 3,15,0.3 -max-cost 1
//
// -tasks long_session (or long_session_recap, with the model's Recap on) plays
// 2,000 Turns of 20 KB Tool Results on one Session against a fake model with a
// 128K-token window, and reports the size of its requests against the window.
// It plays only when named.
//
// Three tasks play only when named and only with -live and a price, since a
// real model plays them at length. Their report has a "live" part with the
// tokens, the cost and the time of the calls measured:
//
//   - live_long_session plays -turns Turns of the long session with the model's
//     Recap on, and reports the call at Turn 1, 10, 100, 1,000 and 2,000, as far
//     as it got, and every compaction with its Recap call.
//   - idle_return caches a history, waits -pause and sends one prompt, and
//     reports that first request. idle_return_compacted compacts the
//     Session halfway through the pause.
//
// For example:
//
//	gotato-workload -live opencode-go/deepseek-v4.1-flash -max-cost 4 -tasks live_long_session -turns 100
//	gotato-workload -live opencode-go/deepseek-v4.1-flash -max-cost 1 -tasks idle_return,idle_return_compacted -pause 6m
//
// -max-cost, in US dollars, stops the run before the next model call once the
// calls so far cost more, and still prints the report. An interrupt prints the
// report of the tasks played before it.
//
// -price is the model's price in US dollars per million tokens: input,
// output, cache read and cache write. Without it the price is the catalog's.
// Keep the model and its price fixed from one release to the next, so the
// numbers compare.
//
// Exit codes: 0 when the report shows no failure caused by Gotato or the store
// and no Turn whose Context differed from its inspection; 1 on an error, and
// when -max-cost or an interrupt stopped the run; 2 on a usage error; 3 when
// one of those goals failed. With -recap-check, 0 means the model wrote a Recap
// and the share answered after the compaction reached -min-share, and 3 means
// it did not.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/runtime/store"
)

const (
	exitOK         = 0
	exitError      = 1
	exitUsage      = 2
	exitGoalFailed = 3
)

// recapTokensCap is the largest -recap-max-tokens the command passes on, so the value fits the Recap's uint32 limit.
const recapTokensCap = 1 << 31

// priceFields is the number of prices in -price: input, output, cache_read and cache_write.
const priceFields = 4

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	c, code, ok := parseFlags(args, stderr)
	if !ok {
		return code
	}
	cfg, tasks, err := c.workload(getenv)
	if err != nil {
		fmt.Fprintln(stderr, "gotato-workload:", err)
		if _, ok := errors.AsType[usageError](err); ok {
			return exitUsage
		}
		return exitError
	}

	if c.recapCheck {
		return runRecapCheck(ctx, workload.RecapCheckConfig{
			Model: cfg.Model, ModelName: cfg.ModelName, Store: cfg.Store,
			Price: cfg.Price, MaxCostUSD: cfg.MaxCostUSD, MaxTokens: uint32(min(c.recapTokens, recapTokensCap)),
		}, c.minShare, stdout, stderr)
	}
	return runTasks(ctx, cfg, tasks, stdout, stderr)
}

// config holds the command's flags.
type config struct {
	live        string
	catalog     string
	price       string
	tasks       string
	plays       int
	concurrency int
	storeDir    string
	recapCheck  bool
	minShare    float64
	recapTokens uint
	skipContext bool
	turns       int
	pause       time.Duration
	maxCost     float64
}

// The sizes the live tasks play at by default.
const (
	// defaultTurns reaches the third Turn the report names and several compactions.
	defaultTurns = 100
	// minTurns is one Run that calls the Tool and answers.
	minTurns = 2
	// defaultPause is just past the 5 minutes a provider keeps its cache for
	// at the least.
	defaultPause = 6 * time.Minute
)

// parseFlags reads and checks the flags. When ok is false the command exits
// with code.
func parseFlags(args []string, stderr io.Writer) (c config, code int, ok bool) {
	flags := flag.NewFlagSet("gotato-workload", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&c.live, "live", "", "play the tasks against this model of the catalog, as provider/model")
	flags.StringVar(&c.catalog, "catalog", "", "with -live: read the providers from this file, in the catalog's own form (default the catalog that ships)")
	flags.StringVar(&c.price, "price", "", "the model's price in USD per million tokens: input,output,cache_read,cache_write (default the catalog's)")
	flags.StringVar(&c.tasks, "tasks", "", "comma-separated tasks to play (default all)")
	flags.IntVar(&c.plays, "plays", 1, "how many times each task is played")
	flags.IntVar(&c.concurrency, "concurrency", 1, "how many plays of a task run at once")
	flags.StringVar(&c.storeDir, "store", "", "keep Sessions in a file store in this directory (default in memory)")
	flags.BoolVar(&c.recapCheck, "recap-check", false, "run the payments check instead of the tasks: compact with the model's Recap and ask what only Tool Results held")
	flags.Float64Var(&c.minShare, "min-share", 0, "with -recap-check: exit 3 when the share answered after the compaction is below this (0 to 1)")
	flags.UintVar(&c.recapTokens, "recap-max-tokens", 0, "with -recap-check: the Recap's output limit (default 8192)")
	flags.BoolVar(&c.skipContext, "skip-context-check", false, "do not compare each Turn's Context with an inspection")
	flags.IntVar(&c.turns, "turns", defaultTurns, "with live_long_session: how many Turns to play, rounded down to whole Runs of 20")
	flags.DurationVar(&c.pause, "pause", defaultPause, "with idle_return: how long the user is away; longer than the provider keeps its cache")
	flags.Float64Var(&c.maxCost, "max-cost", 0, "stop before the next model call once the run has cost this many USD at -price (default no cap)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return c, exitOK, false
		}
		return c, exitUsage, false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "gotato-workload: unexpected argument %q\n", flags.Arg(0))
		return c, exitUsage, false
	}
	if problem := c.problem(); problem != "" {
		fmt.Fprintln(stderr, "gotato-workload:", problem)
		return c, exitUsage, false
	}
	return c, exitOK, true
}

// problem says which flag has a value it cannot have, or "" when none has.
func (c config) problem() string {
	switch {
	case c.minShare < 0 || c.minShare > 1:
		return "-min-share is between 0 and 1"
	case c.plays < 1 || c.concurrency < 1:
		return "-plays and -concurrency must be at least 1"
	case c.turns < minTurns:
		return "-turns must be at least 2"
	case c.pause <= 0:
		return "-pause must be above 0"
	case !(c.maxCost >= 0):
		return "-max-cost cannot be negative"
	}
	return ""
}

// usageError says why the flags cannot be used as they were given.
type usageError struct{ error }

// workload is what the flags ask to play, and the tasks to play.
func (c config) workload(getenv func(string) string) (cfg workload.Config, tasks []reftasks.Task, err error) {
	cfg = workload.Config{Plays: c.plays, Concurrency: c.concurrency, SkipContextCheck: c.skipContext, MaxCostUSD: c.maxCost}
	if tasks, err = selectTasks(c.tasks, reftasks.LiveLongSession(c.turns), reftasks.IdleReturn(c.pause), reftasks.IdleReturnCompacted(c.pause)); err != nil {
		return cfg, nil, usageError{err}
	}
	if err := c.setLiveModel(&cfg, getenv); err != nil {
		return cfg, nil, err
	}
	if c.price != "" {
		if cfg.Price, err = parsePrice(c.price); err != nil {
			return cfg, nil, usageError{err}
		}
	}
	if err := c.checkCost(cfg.Price, tasks); err != nil {
		return cfg, nil, usageError{err}
	}
	cfg.Store, err = c.store()
	return cfg, tasks, err
}

// store is the store of files that -store names, or none, which leaves the
// workload its own in memory.
func (c config) store() (store.Store, error) {
	if c.storeDir == "" {
		return store.Store{}, nil
	}
	files, err := store.NewFileStore(c.storeDir)
	if err != nil {
		return store.Store{}, err
	}
	return store.Store{Records: files, Liveness: files}, nil
}

// runTasks plays the tasks and prints the report. It exits 3 when a failure
// was caused by Gotato or the store, or a Turn's Context differed from its
// inspection.
func runTasks(ctx context.Context, cfg workload.Config, tasks []reftasks.Task, stdout, stderr io.Writer) int {
	report, err := workload.Run(ctx, cfg, tasks)
	if err != nil {
		// The tasks played before were paid for, so they are printed.
		if len(report.Tasks) > 0 {
			printReport(stdout, stderr, report)
		}
		fmt.Fprintln(stderr, "gotato-workload:", err)
		return exitError
	}
	if !printReport(stdout, stderr, report) {
		return exitError
	}
	if report.GotatoFailures > 0 || report.ContextMismatches > 0 {
		fmt.Fprintf(stderr, "gotato-workload: %d failures caused by Gotato or the store, %d Turns whose Context differed from its inspection\n",
			report.GotatoFailures, report.ContextMismatches)
		return exitGoalFailed
	}
	if report.StoppedAtMaxCost {
		return costLimit(stderr, report.SpentUSD)
	}
	return exitOK
}

func costLimit(stderr io.Writer, spent float64) int {
	fmt.Fprintf(stderr, "gotato-workload: stopped by -max-cost after $%.4f, so the report is not complete\n", spent)
	return exitError
}

// printReport writes the report to stdout as indented JSON. When it cannot, it
// says so on stderr and returns false.
func printReport[T any](stdout, stderr io.Writer, report T) bool {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintln(stderr, "gotato-workload:", err)
		return false
	}
	return true
}

// runRecapCheck plays the payments check and prints its report. It exits 3 when
// the model wrote no Recap that passed the rules, or when the share answered
// after the compaction is below minShare.
func runRecapCheck(ctx context.Context, cfg workload.RecapCheckConfig, minShare float64, stdout, stderr io.Writer) int {
	report, err := workload.RunRecapCheck(ctx, cfg, reftasks.PaymentsRecapCheck())
	if report.StoppedAtMaxCost {
		printReport(stdout, stderr, report)
		return costLimit(stderr, report.SpentUSD)
	}
	if err != nil {
		fmt.Fprintln(stderr, "gotato-workload:", err)
		return exitError
	}
	if !printReport(stdout, stderr, report) {
		return exitError
	}
	fmt.Fprintf(stderr, "gotato-workload: answered %d of %d before the compaction, %d of %d after it\n",
		report.Before.Correct, report.Questions, report.After.Correct, report.Questions)
	switch {
	case !report.RecapWritten:
		fmt.Fprintln(stderr, "gotato-workload: the model wrote no Recap that passed the rules, so the Segment has none")
		return exitGoalFailed
	case report.After.Share < minShare:
		fmt.Fprintf(stderr, "gotato-workload: the share answered after the compaction, %.2f, is below -min-share %.2f\n", report.After.Share, minShare)
		return exitGoalFailed
	}
	return exitOK
}

// parsePrice reads "input,output,cache_read,cache_write"; the cache prices
// may be left out.
func parsePrice(value string) (catalog.Prices, error) {
	if strings.TrimSpace(value) == "" {
		return catalog.Prices{}, nil
	}
	fields := strings.Split(value, ",")
	if len(fields) < 2 || len(fields) > priceFields {
		return catalog.Prices{}, fmt.Errorf("-price wants input,output[,cache_read[,cache_write]], got %q", value)
	}
	numbers := make([]float64, priceFields)
	for i, field := range fields {
		n, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
		if err != nil || n < 0 {
			return catalog.Prices{}, fmt.Errorf("-price: %q is not a price", field)
		}
		numbers[i] = n
	}
	return catalog.Prices{Input: numbers[0], Output: numbers[1], CacheRead: numbers[2], CacheWrite: numbers[3]}, nil
}

// selectTasks picks reference tasks by name, in the order given. With no names
// it returns the reference workload; long_session and long_session_recap, which
// play 2,000 Turns, and the live tasks run only when named.
func selectTasks(names string, live ...reftasks.Task) ([]reftasks.Task, error) {
	reference := reftasks.ReferenceTasks()
	if strings.TrimSpace(names) == "" {
		return reference, nil
	}
	named := slices.Concat(reference, []reftasks.Task{reftasks.LongSessionTask(), reftasks.LongSessionRecapTask()}, live)
	byName := map[string]reftasks.Task{}
	known := make([]string, 0, len(named))
	for _, task := range named {
		byName[task.Name] = task
		known = append(known, task.Name)
	}
	var tasks []reftasks.Task
	for name := range strings.SplitSeq(names, ",") {
		task, ok := byName[strings.TrimSpace(name)]
		if !ok {
			return nil, fmt.Errorf("unknown task %q (known: %s)", name, strings.Join(known, ", "))
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}
