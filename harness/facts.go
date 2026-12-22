package harness

import (
	"slices"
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
	// forked says the Session was forked and had no Run since, so its
	// metadata does not say what wrote the Messages above.
	forked bool
	// files is the folder of the Session's kept files, when it is not its own.
	files string
	// frozenMCP holds the upfront active MCP tool specs frozen for the Session
	// until compaction rebases them; mcpFrozen distinguishes an explicit empty
	// freeze (0 MCP servers at Turn 1) from a Session that has not frozen yet.
	frozenMCP      []frozenMCPTool
	rawMCP         string
	mcpFrozen      bool
	mcpInStore     bool
	frozenMCPDirty bool
	// rememberFrozen holds "on" or "off" once Turn 1 (or compaction) freezes
	// ToolRemember exposure for the Session so mid-Session toggles stay append-only.
	rememberFrozen string
	rawRemember    string
	rememberDirty  bool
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
	metadata    map[string]string
	runs        int
	createdAt   time.Time
	hasEndedRun bool
}

// factsOfInfo reads the facts of a Session from its stored Info summary.
func factsOfInfo(info record.Info) facts {
	return buildFacts(factsInput{
		metadata:    info.Metadata,
		runs:        info.Runs,
		createdAt:   info.CreatedAt,
		hasEndedRun: info.Runs > 1 || info.LastRun != nil,
	})
}

// factsOfDoc reads the facts of a Session from its Document snapshot.
func factsOfDoc(doc record.Document) facts {
	runs := len(doc.Runs)
	f := buildFacts(factsInput{
		metadata:    doc.Metadata,
		runs:        runs,
		createdAt:   doc.CreatedAt,
		hasEndedRun: runs > 1 || (runs == 1 && !doc.Runs[0].EndedAt.IsZero()),
	})
	f.epoch = doc.RecordEpoch
	return f
}

func buildFacts(in factsInput) facts {
	metadata := in.metadata
	model, effort := parseProfile(metadata[agentKey])
	frozen, hasFrozen := parseFrozenMCP(metadata[contract.SessionMCPTools])
	rawRem := metadata[contract.SessionRememberTool]
	remFrozen := rawRem
	if remFrozen == "" && in.hasEndedRun {
		remFrozen = rememberStateOff
	}
	depth, _ := strconv.Atoi(metadata[contract.SessionSpawnDepth])
	return facts{
		ran:            in.runs > 0,
		runs:           in.runs,
		createdAt:      in.createdAt,
		workspace:      metadata[contract.SessionWorkspace],
		title:          metadata[contract.SessionTitle],
		parent:         metadata[contract.SessionParent],
		model:          model,
		effort:         effort,
		byPerson:       metadata[contract.SessionTitleBy] == contract.TitleByPerson,
		versions:       metadata[contract.SessionVersions],
		forked:         metadata[contract.SessionForked] != "",
		files:          metadata[contract.SessionFiles],
		frozenMCP:      frozen,
		rawMCP:         metadata[contract.SessionMCPTools],
		mcpFrozen:      hasFrozen || in.hasEndedRun,
		mcpInStore:     hasFrozen,
		rememberFrozen: remFrozen,
		rawRemember:    rawRem,
		cacheKey:       metadata[cacheKeyKey],
		collabGroup:    metadata[contract.SessionCollabGroup],
		spawnMode:      metadata[contract.SessionSpawnMode],
		spawnDepth:     depth,
		spawnCall:      metadata[contract.SessionSpawnCall],
		spawnOutput:    metadata[contract.SessionSpawnOutput],
		notified:       metadata[contract.SessionNotified] == "true",
		humanStopped:   metadata[contract.SessionHumanStopped] == "true",
		noSubagents:    metadata[contract.SessionNoSubagents] == "true",
		meta:           callerMetadata(metadata),
	}
}

// isHarnessKey reports whether key is owned internally by the harness.
func isHarnessKey(key string) bool {
	switch key {
	case contract.SessionTitle, contract.SessionTitleBy, contract.SessionWorkspace, contract.SessionParent,
		contract.SessionVersions, contract.SessionForked, contract.SessionFiles, contract.SessionMCPTools,
		contract.SessionRememberTool, scopeLeaseKey,
		contract.SessionCollabGroup, contract.SessionSpawnMode, contract.SessionSpawnDepth,
		contract.SessionSpawnCall, contract.SessionSpawnOutput, contract.SessionNotified,
		contract.SessionHumanStopped, contract.SessionNoSubagents:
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

// mergeMode distinguishes merging cached facts while this Instance owns an
// active Run/admission on the Session versus an idle read.
type mergeMode uint8

const (
	mergeIdle mergeMode = iota
	mergeActive
)

func mergeFacts(old, next facts, mode mergeMode) facts {
	if keepPendingTitle(old, next) {
		next.reported = old.reported
	}
	next.byPerson = next.byPerson || old.byPerson
	next.ran = next.ran || old.ran
	if next.epoch == "" {
		next.epoch = old.epoch
	}
	mergeFrozenMCP(old, &next, mode)
	mergeFrozenRemember(old, &next)
	return next
}

func mergeFrozenMCP(old facts, next *facts, mode mergeMode) {
	if old.frozenMCPDirty || (old.mcpFrozen && !next.mcpInStore) {
		next.frozenMCP = slices.Clone(old.frozenMCP)
		next.rawMCP = old.rawMCP
		next.mcpFrozen = old.mcpFrozen
		next.mcpInStore = old.mcpInStore
		next.frozenMCPDirty = old.frozenMCPDirty
		return
	}
	if mode == mergeActive && !old.mcpFrozen && !next.mcpInStore {
		// [CONCURRENCY] never let a concurrent reread clobber pending Turn 1 MCP discovery on this Instance.
		next.mcpFrozen = false
		next.frozenMCP = nil
	}
}

func mergeFrozenRemember(old facts, next *facts) {
	if old.rememberDirty || (old.rememberFrozen != "" && next.rawRemember == "") {
		next.rememberFrozen = old.rememberFrozen
		next.rawRemember = old.rawRemember
		next.rememberDirty = old.rememberDirty
	}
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
