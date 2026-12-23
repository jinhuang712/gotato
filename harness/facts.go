package harness

import (
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// facts is what the Harness keeps of a Session between reads of the store.
type facts struct {
	workspace string
	title     string
	parent    string
	model     string
	effort    string
	// reported is a title the Agent reported, or the person gave, that no
	// write has stored yet.
	reported string
	// byPerson says the person gave the title: the Agent's reports then
	// leave it as it is.
	byPerson bool
	// ran says a Run of the Session was admitted, so model wrote its replies.
	ran bool
	// stopped is the Session's last Run when it was stopped and its notice is
	// not in the Record.
	stopped models.RunID
	// versions are the encoded Versions of the Session's last Run.
	versions string
	// segment is the number of the last Segment the Record closed, also one
	// the Session went back past. A Session's Info does not say it.
	segment int
	// forked says the Session was forked and had no Run since, so its
	// metadata does not say what wrote the Messages above.
	forked bool
	// files is the folder of the Session's kept files, when it is not its own.
	files string
	// meta holds caller-supplied metadata keys outside runtime and harness keys.
	meta map[string]string
	// orchestration metadata owned by the harness.
	cacheKey     string
	collabGroup  string
	spawnMode    string
	spawnDepth   int
	spawnCall    string
	spawnOutput  string
	notified     bool
	humanStopped bool
	noSubagents  bool
	// mcpOff names the MCP servers that are off for this Session.
	mcpOff []string
	// createdAt, epoch, and runs identify the Record generation to avoid
	// merging cached facts or launching prompts across a deleted and recreated
	// Session with the same ID.
	createdAt time.Time
	epoch     string
	runs      int
}

// filesOf is the folder of the kept files of the Session id.
func (f facts) filesOf(id string) string { return orDefault(f.files, id) }

// shownTitle is the title the list shows.
func (f facts) shownTitle() string { return orDefault(f.reported, f.title) }

type factsInput struct {
	metadata  map[string]string
	runs      int
	createdAt time.Time
}

// factsOfInfo reads the facts of a Session from its stored Info summary.
func (h *Harness) factsOfInfo(info record.Info) facts {
	return h.buildFacts(factsInput{
		metadata:  info.Metadata,
		runs:      info.Runs,
		createdAt: info.CreatedAt,
	})
}

// factsOfDoc reads the facts of a Session from its Document snapshot.
func (h *Harness) factsOfDoc(doc record.Document) facts {
	f := h.buildFacts(factsInput{metadata: doc.Metadata, runs: len(doc.Runs), createdAt: doc.CreatedAt})
	f.epoch = doc.RecordEpoch
	return f
}

func (h *Harness) buildFacts(in factsInput) facts {
	metadata := in.metadata
	model, effort := contract.ParseProfile(metadata[contract.SessionAgent])
	depth, _ := strconv.Atoi(metadata[contract.SessionSpawnDepth])
	return facts{
		ran:          in.runs > 0,
		runs:         in.runs,
		createdAt:    in.createdAt,
		workspace:    h.nameWorkspace(metadata[contract.SessionWorkspace]),
		title:        metadata[contract.SessionTitle],
		parent:       metadata[contract.SessionParent],
		model:        model,
		effort:       effort,
		byPerson:     metadata[contract.SessionTitleBy] == contract.TitleByPerson,
		versions:     metadata[contract.SessionVersions],
		forked:       metadata[contract.SessionForked] != "",
		files:        metadata[contract.SessionFiles],
		cacheKey:     metadata[cacheKeyKey],
		collabGroup:  metadata[contract.SessionCollabGroup],
		spawnMode:    metadata[contract.SessionSpawnMode],
		spawnDepth:   depth,
		spawnCall:    metadata[contract.SessionSpawnCall],
		spawnOutput:  metadata[contract.SessionSpawnOutput],
		notified:     metadata[contract.SessionNotified] == "true",
		humanStopped: metadata[contract.SessionHumanStopped] == "true",
		noSubagents:  metadata[contract.SessionNoSubagents] == "true",
		mcpOff:       splitServers(metadata[contract.SessionMCPOff]),
		meta:         callerMetadata(metadata),
	}
}

// The keys in which earlier versions kept the tools a Session had frozen. No
// code reads them.
// [CONTRACT] a stored Session may hold them, and they are not a caller's metadata.
const (
	retiredMCPTools     = "mcp_tools"
	retiredRememberTool = "remember_tool"
)

// isHarnessKey reports whether key is owned internally by the harness.
func isHarnessKey(key string) bool {
	switch key {
	case contract.SessionTitle, contract.SessionTitleBy, contract.SessionWorkspace, contract.SessionParent,
		contract.SessionVersions, contract.SessionForked, contract.SessionFiles, scopeLeaseKey,
		retiredMCPTools, retiredRememberTool,
		contract.SessionCollabGroup, contract.SessionSpawnMode, contract.SessionSpawnDepth,
		contract.SessionSpawnCall, contract.SessionSpawnOutput, contract.SessionNotified,
		contract.SessionHumanStopped, contract.SessionNoSubagents, contract.SessionMCPOff:
		return true
	}
	return false
}

// callerMetadata returns the non-reserved, non-harness metadata entries, or
// nil when none exist.
func callerMetadata(metadata map[string]string) map[string]string {
	var out map[string]string
	for k, v := range metadata {
		if strings.HasPrefix(k, host.ReservedPrefix) || isHarnessKey(k) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out
}

// mergeFacts is next, read from the store, with what this Instance has yet to
// store of old.
func mergeFacts(old, next facts) facts {
	if keepPendingTitle(old, next) {
		next.reported = old.reported
	}
	next.byPerson = next.byPerson || old.byPerson
	next.ran = next.ran || old.ran
	// [CONCURRENCY] a helper reports once and is detached for good, so a read from before either does not take it back.
	next.notified = next.notified || old.notified
	if old.spawnMode == contract.SpawnModeDetach {
		next.spawnMode = old.spawnMode
	}
	if next.epoch == "" {
		next.epoch = old.epoch
	}
	return next
}

func keepPendingTitle(old, next facts) bool {
	if old.reported == "" {
		return false
	}
	if next.title == old.reported && (!old.byPerson || next.byPerson) {
		return false
	}
	return !next.byPerson || next.title == old.title
}

func sameRecordGeneration(old, next facts) bool {
	if old.epoch != "" && next.epoch != "" && old.epoch != next.epoch {
		return false
	}
	if !old.createdAt.IsZero() && !next.createdAt.IsZero() && !old.createdAt.Equal(next.createdAt) {
		return false
	}
	return next.runs >= old.runs
}
