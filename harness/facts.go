package harness

import (
	"cmp"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// facts is what the Harness knows of a Session between two reads of the store:
// its metadata, and what tells its Record from another under the same ID.
type facts struct {
	sessionMetadata

	// stored is the metadata as the store has it, and unstored what is so and no
	// write has stored yet. sessionMetadata is read out of both (with), and
	// neither map is written in place.
	stored, unstored map[string]string
	// ran says a Run of the Session was admitted, so model wrote its replies.
	ran bool
	// lostStop is the Session's last Run when it was stopped and its notice is
	// not in the Record.
	lostStop models.RunID
	// segment is the number of the last Segment the Record closed, also one
	// the Session went back past. A Session's Info does not say it.
	segment int
	// createdAt, epoch, and runs identify the Record generation to avoid
	// merging cached facts or launching prompts across a deleted and recreated
	// Session with the same ID.
	createdAt time.Time
	epoch     string
	runs      int
}

// sessionMetadata is what the metadata of a Session says to the Harness.
type sessionMetadata struct {
	workspace string
	title     string
	// byPerson says the person gave the title: the Agent's reports then
	// leave it as it is.
	byPerson bool
	parent   string
	// model and effort are of the Session's last Run.
	model, effort string
	// versions are the encoded versions of the Session's last Run.
	versions string
	// forked says the Session was forked and had no Run since, so its
	// metadata does not say what wrote the Messages above.
	forked bool
	// files is the folder of the Session's kept files, when it is not its own.
	files        string
	cacheKey     string
	collabGroup  string
	spawnMode    string
	spawnDepth   int
	spawnCall    string
	spawnOutput  string
	locked       bool
	notified     bool
	humanStopped bool
	noSubagents  bool
	// mcpOff names the MCP servers that are off for this Session.
	mcpOff []string
	// callers holds the keys that are neither the runtime's nor the Harness's.
	callers map[string]string
}

// metadataTrue is the value of a metadata key that only says yes.
const metadataTrue = "true"

func readMetadata(metadata map[string]string) sessionMetadata {
	model, effort := contract.ParseProfile(metadata[contract.SessionAgent])
	depth, _ := strconv.Atoi(metadata[contract.SessionSpawnDepth])
	return sessionMetadata{
		workspace:    metadata[contract.SessionWorkspace],
		title:        metadata[contract.SessionTitle],
		byPerson:     metadata[contract.SessionTitleBy] == contract.TitleByPerson,
		parent:       metadata[contract.SessionParent],
		model:        model,
		effort:       effort,
		versions:     metadata[contract.SessionVersions],
		forked:       metadata[contract.SessionForked] != "",
		files:        metadata[contract.SessionFiles],
		cacheKey:     metadata[cacheKeyKey],
		collabGroup:  metadata[contract.SessionCollabGroup],
		spawnMode:    metadata[contract.SessionSpawnMode],
		spawnDepth:   depth,
		spawnCall:    metadata[contract.SessionSpawnCall],
		spawnOutput:  metadata[contract.SessionSpawnOutput],
		locked:       metadata[contract.SessionLocked] == metadataTrue,
		notified:     metadata[contract.SessionNotified] == metadataTrue,
		humanStopped: metadata[contract.SessionHumanStopped] == metadataTrue,
		noSubagents:  metadata[contract.SessionNoSubagents] == metadataTrue,
		mcpOff:       splitServers(metadata[contract.SessionMCPOff]),
		callers:      callerMetadata(metadata),
	}
}

// filesOf is the folder of the kept files of the Session id.
func (m sessionMetadata) filesOf(id string) string { return cmp.Or(m.files, id) }

// isHelper reports whether the Session is a helper: one that another spawned and
// that depends on it.
func (m sessionMetadata) isHelper() bool { return m.parent != "" && isHelperMode(m.spawnMode) }

// owesReport reports whether the Session is a background helper whose parent has
// not read how it ended.
func (m sessionMetadata) owesReport() bool {
	return m.parent != "" && m.spawnMode == contract.SpawnModeNotify && !m.notified
}

// isHelperOf reports whether the Session is a helper of parent.
func (m sessionMetadata) isHelperOf(parent string) bool { return m.isHelper() && m.parent == parent }

// takesNoMessages reports whether the Session is locked. One that was detached is a
// conversation of its own, and the lock is off.
func (m sessionMetadata) takesNoMessages() bool { return m.locked && m.isHelper() }

// titleMetadata is the metadata that stores title: with who gave it, when
// the person did.
func (m sessionMetadata) titleMetadata(title string) map[string]string {
	update := map[string]string{contract.SessionTitle: title}
	if m.byPerson {
		update[contract.SessionTitleBy] = contract.TitleByPerson
	}
	return update
}

// with is f with other metadata. A title the Agent gave does not count as
// unstored once the person gave one. That the store has a value by now takes
// nothing off here (heldFacts.over, sessionBook.settle).
func (f facts) with(stored, unstored map[string]string) facts {
	left := maps.Clone(unstored)
	if stored[contract.SessionTitleBy] == contract.TitleByPerson {
		delete(left, contract.SessionTitle)
	}
	f.stored, f.unstored = stored, left
	f.sessionMetadata = readMetadata(joined(stored, left))
	return f
}

// joined is a new map of base with over laid on it.
func joined(base, over map[string]string) map[string]string {
	all := make(map[string]string, len(base)+len(over))
	maps.Copy(all, base)
	maps.Copy(all, over)
	return all
}

// leftFor is what f has yet to store when the store holds stored by now. It is
// empty for another Record, and holds no title once somebody else gave one.
func (f facts) leftFor(stored facts) map[string]string {
	if !f.createdAt.Equal(stored.createdAt) {
		return nil
	}
	left := maps.Clone(f.unstored)
	if stored.byPerson || stored.title != "" && stored.title != f.stored[contract.SessionTitle] {
		delete(left, contract.SessionTitle)
	}
	return left
}

// factsOfInfo reads the facts of a Session from its stored Info summary.
func (h *Harness) factsOfInfo(info record.Info) facts {
	return facts{ran: info.Runs > 0, runs: info.Runs, createdAt: info.CreatedAt}.with(h.withNamedWorkspace(info.Metadata), nil)
}

// withNamedWorkspace is metadata with the workspace as Config.NameWorkspace
// names it.
func (h *Harness) withNamedWorkspace(metadata map[string]string) map[string]string {
	stored, ok := metadata[contract.SessionWorkspace]
	if !ok {
		return metadata
	}
	return joined(metadata, map[string]string{contract.SessionWorkspace: h.nameWorkspace(stored)})
}

// factsOfRecord reads the facts of a Session from its Record.
func (h *Harness) factsOfRecord(rec *record.Record) facts {
	f := h.factsOfInfo(rec.Info())
	f.epoch, f.lostStop, f.segment = rec.RecordEpoch(), lostStop(rec), rec.NextSegment()-1
	return f
}

// harnessKeys are the metadata keys the Harness owns. One is true when a fork
// starts without it (startOfFork), since it is of the Session as a helper, of a
// stop, or of a Run.
var harnessKeys = map[string]bool{
	contract.SessionTitle:        false,
	contract.SessionTitleBy:      false,
	contract.SessionWorkspace:    false,
	contract.SessionVersions:     false,
	contract.SessionPrefixes:     false,
	contract.SessionForked:       false,
	contract.SessionFiles:        false,
	contract.SessionNoSubagents:  false,
	contract.SessionMCPOff:       false,
	contract.SessionParent:       true,
	contract.SessionCollabGroup:  true,
	contract.SessionSpawnMode:    true,
	contract.SessionSpawnDepth:   true,
	contract.SessionSpawnCall:    true,
	contract.SessionSpawnOutput:  true,
	contract.SessionLocked:       true,
	contract.SessionNotified:     true,
	contract.SessionHumanStopped: true,
	scopeLeaseKey:                true,
}

// isHarnessKey reports whether key is owned internally by the harness.
func isHarnessKey(key string) bool {
	_, ok := harnessKeys[key]
	return ok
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

// isOlderRecord reports whether read is of a Record that was made before that of
// held.
func isOlderRecord(read, held facts) bool {
	return !read.createdAt.IsZero() && read.createdAt.Before(held.createdAt)
}

// sameRecord reports whether two facts of one Session ID are of one Record. Of
// one that does not say when it was made, a later read has as many Runs or more.
func sameRecord(old, next facts) bool {
	if old.epoch != "" && next.epoch != "" && old.epoch != next.epoch {
		return false
	}
	if !old.createdAt.IsZero() && !next.createdAt.IsZero() {
		return old.createdAt.Equal(next.createdAt)
	}
	return next.runs >= old.runs
}
