package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// A Daemon upgrade preserves the provider-facing instruction and tool list
// until compaction. Execution always uses the current Daemon's tools.

const (
	// prefixDir is the directory of Config.DataDir that holds the prefixes, each
	// in a file that its content names. Most Sessions of a version share one.
	prefixDir     = "prefixes"
	prefixDirMode = 0o700
)

// sentPrefixes holds references only. The store repeats metadata on every write.
type sentPrefixes struct {
	// Segment is the number of the last Segment closed before them.
	Segment int                   `json:"segment"`
	By      map[string]sentPrefix `json:"by"`
}

// sentPrefix is a prefix that a Daemon of Version made and sent, with the name of
// its file.
type sentPrefix struct {
	Version string `json:"version"`
	Name    string `json:"name"`
}

// sentSince reads the sentPrefixes of a Session whose last Segment is segment.
// Those from before a compaction count no more.
func sentSince(encoded string, segment int) sentPrefixes {
	var sent sentPrefixes
	if json.Unmarshal([]byte(encoded), &sent) != nil || sent.Segment != segment || sent.By == nil {
		return sentPrefixes{Segment: segment, By: map[string]sentPrefix{}}
	}
	return sent
}

// prefixOwner is what one version makes a prefix for: another model may have
// other tools, and a fork without subagents another instruction.
func (f facts) prefixOwner(model string) string {
	if f.noSubagents {
		return model + " " + contract.SessionNoSubagents
	}
	return model
}

// runPrefix is what the requests of a Run open with. Nobody changes one: the
// inFlight gets another.
type runPrefix struct {
	// kept is the prefix of another version, or nil when this one's own is sent.
	kept    *core.ContextPrefix
	owner   string
	segment int
	// noted records one save attempt per Run and segment.
	noted bool
}

// pinPrefix finds what the requests of the Run about to start open with.
func (h *Harness) pinPrefix(id string, run plannedRun) {
	if h.cfg.DataDir == "" {
		return
	}
	owner := run.facts.prefixOwner(run.model)
	h.setRunPrefix(id, runPrefix{kept: h.keptPrefix(run.facts, owner), owner: owner, segment: run.facts.segment})
}

func (h *Harness) setRunPrefix(id string, prefix runPrefix) {
	h.sessions.withRun(id, func(run *inFlight) { run.prefix = &prefix })
}

// runPrefixOf is what pinPrefix found for the Run in flight, or nil.
func (h *Harness) runPrefixOf(id string) (prefix *runPrefix) {
	h.sessions.withRun(id, func(run *inFlight) { prefix = run.prefix })
	return prefix
}

// keptPrefix is what another version opened the requests of a Session with, or
// nil when there is none to go on with, or its file is gone.
func (h *Harness) keptPrefix(f facts, owner string) *core.ContextPrefix {
	sent, ok := sentSince(f.stored[contract.SessionPrefixes], f.segment).By[owner]
	if !ok || sent.Version == h.cfg.Version {
		return nil
	}
	return h.readPrefix(sent.Name)
}

// contextBuilder is that of the Registry, with the prefix a Session goes on with.
// Within a Run it reads no file and no store.
func (h *Harness) contextBuilder() core.ContextBuilder {
	base := h.cfg.Registry.ContextBuilder()
	if h.cfg.DataDir == "" {
		return base
	}
	if base == nil {
		base = core.FullHistoryContext()
	}
	return core.ContextBuilderFunc(func(ctx context.Context, snapshot core.ContextSnapshot) (core.ModelContext, error) {
		built, err := base.Build(ctx, snapshot)
		if err != nil {
			return built, err
		}
		if run := h.runPrefixOf(string(snapshot.SessionID)); run != nil {
			built.Prefix = run.kept
		} else if snapshot.RunID == "" {
			built.Prefix = h.idlePrefix(ctx, string(snapshot.SessionID))
		}
		return built, nil
	})
}

// idlePrefix is what the next Run of an idle Session opens with, for an inspection
// and for the Recap of a compaction.
func (h *Harness) idlePrefix(ctx context.Context, id string) *core.ContextPrefix {
	f, err := h.factsNow(ctx, id)
	if err != nil {
		return nil
	}
	return h.keptPrefix(f, f.prefixOwner(f.model))
}

// prefixPreparer keeps the prefix this version sends, before it is sent, for the
// version after it, and has a Session leave that of another version once a
// compaction closed a Segment. It comes after AutoCompactor.
type prefixPreparer struct{ h *Harness }

var (
	_ core.TurnPreparer      = prefixPreparer{}
	_ core.AdvisoryExtension = prefixPreparer{}
)

// Advisory implements core.AdvisoryExtension: with a prefix that cannot be kept,
// the next version opens the Session's requests with its own.
func (prefixPreparer) Advisory() bool { return true }

// PrepareTurn writes only when the prefix is another than the one it kept last.
func (p prefixPreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (prepared core.TurnPrepared, err error) {
	id, request := string(pending.SessionID), pending.Request
	rec, run := recordOf(pending), p.h.runPrefixOf(id)
	if rec == nil || run == nil {
		return prepared, nil
	}
	segment := rec.NextSegment() - 1
	// Native declarations stay fixed during a Run. Dynamic tools arrive as notices.
	if segment == run.segment && (run.kept != nil || run.noted) {
		return prepared, nil
	}
	if run.kept != nil {
		run = &runPrefix{owner: run.owner, segment: segment}
		p.h.setRunPrefix(id, *run)
		prepared.Changed = true
		if request, err = pending.RequestFor(ctx, pending.Transcript.Messages()); err != nil {
			return prepared, err
		}
	}
	p.h.setRunPrefix(id, runPrefix{owner: run.owner, segment: segment, noted: true})
	return prepared, p.h.keepPrefix(rec, run.owner, segment, request)
}

// keepPrefix keeps what request opens with, which this version made, for the next
// one to go on with.
func (h *Harness) keepPrefix(rec *record.Record, owner string, segment int, request models.ModelRequest) error {
	data, err := json.Marshal(core.ContextPrefix{SystemInstructions: request.SystemInstructions, Tools: request.Tools})
	if err != nil {
		return err
	}
	name := prefixName(data)
	encoded, _ := rec.Get(contract.SessionPrefixes)
	sent, own := sentSince(encoded, segment), sentPrefix{Version: h.cfg.Version, Name: name}
	if sent.By[owner] == own {
		return nil
	}
	// The file comes first, so the metadata names none that is not there.
	if err := h.writePrefix(name, data); err != nil {
		return err
	}
	sent.By[owner] = own
	update, err := json.Marshal(sent)
	if err != nil {
		return err
	}
	// It is stored with the start of the model call.
	rec.Set(contract.SessionPrefixes, string(update))
	return nil
}

// prefixName is the name of the prefix data.
func prefixName(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (h *Harness) prefixPath(name string) string {
	return filepath.Join(h.cfg.DataDir, prefixDir, name+".json")
}

// readPrefix reads the prefix of a name, or returns nil when it is not there whole.
func (h *Harness) readPrefix(name string) *core.ContextPrefix {
	// [CONTRACT] the name is of the metadata, and one that is no digest could lead out of the directory.
	if sum, err := hex.DecodeString(name); err != nil || len(sum) != sha256.Size {
		return nil
	}
	data, err := os.ReadFile(h.prefixPath(name))
	var prefix core.ContextPrefix
	// [CONTRACT] a file that was changed since is not what the model was sent, and nothing else goes to it as the instruction.
	if err != nil || prefixName(data) != name || json.Unmarshal(data, &prefix) != nil {
		return nil
	}
	return &prefix
}

// writePrefix keeps the prefix data under its name, unless it is there.
func (h *Harness) writePrefix(name string, data []byte) error {
	path := h.prefixPath(name)
	if held, err := os.ReadFile(path); err == nil && bytes.Equal(held, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), prefixDirMode); err != nil {
		return fmt.Errorf("harness: keep a prefix: %w", err)
	}
	if err := atomicfile.Write(path, data, keptFileMode); err != nil {
		return fmt.Errorf("harness: keep a prefix: %w", err)
	}
	return nil
}
