package wiretest

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var directive = regexp.MustCompile(`\[quirk:([A-Za-z0-9-]*)(?:=([^\]]*))?\]`)

// The quirks, by the name their directive has.
const (
	quirkOverflow          = "overflow"
	quirkOverflowMidstream = "overflow-midstream"
	quirkCutAfterText      = "cut-after-text"
	quirkCutInArgs         = "cut-in-args"
	quirkCached            = "cached"
	quirkReasoning         = "reasoning"
	quirkDelay             = "delay"
)

// The flags a directive may carry after its "=", joined by "+".
const (
	flagOnce   = "once"
	flagFailed = "failed"
)

// quirkFlags are the quirks that take no value of their own, with their flags.
var quirkFlags = map[string][]string{
	quirkOverflow:          {flagOnce},
	quirkOverflowMidstream: {flagFailed},
	quirkCutAfterText:      nil,
	quirkCutInArgs:         nil,
	quirkReasoning:         nil,
}

// quirks are the quirks of one request.
type quirks struct {
	byName map[string]string
	delay  time.Duration
	cached int
	// key identifies the conversation for the quirks that play once.
	key string
}

func (q *quirks) has(name string) bool { _, ok := q.byName[name]; return ok }

// flag reports whether the directive of a quirk carries flag.
func (q *quirks) flag(name, flag string) bool { return slices.Contains(flags(q.byName[name]), flag) }

// flags are the flags in the value of a directive.
func flags(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, "+")
}

// extractQuirks reads the directives of the last user text, and returns the
// text without them.
func extractQuirks(p *parsed, api string) (*quirks, string, error) {
	q := &quirks{byName: map[string]string{}}
	i := p.lastUser()
	if i < 0 {
		return q, "", nil
	}
	raw := p.events[i].text
	for _, m := range directive.FindAllStringSubmatch(raw, -1) {
		if err := q.set(m[1], m[2]); err != nil {
			return nil, "", err
		}
	}
	q.key = api + "|" + raw
	return q, strings.TrimSpace(directive.ReplaceAllString(raw, "")), nil
}

// set adds a quirk. It refuses one the fake does not know, and a value or a
// flag it does not understand, so a typo fails loudly.
func (q *quirks) set(name, value string) error {
	var err error
	switch name {
	case quirkDelay:
		if q.delay, err = time.ParseDuration(value); err != nil {
			return fmt.Errorf("fakemodel: quirk delay=%q is not a duration", value)
		}
	case quirkCached:
		if value == "" {
			return errors.New("fakemodel: quirk cached needs a count, as cached=1200")
		}
		if q.cached, err = strconv.Atoi(value); err != nil || q.cached < 0 {
			return fmt.Errorf("fakemodel: quirk cached=%q is not a count", value)
		}
	default:
		if err := checkFlags(name, value); err != nil {
			return err
		}
	}
	q.byName[name] = value
	return nil
}

// checkFlags refuses a quirk the fake does not know, and a flag that the quirk
// does not have.
func checkFlags(name, value string) error {
	known, ok := quirkFlags[name]
	if !ok {
		return fmt.Errorf("fakemodel: unknown quirk %q", name)
	}
	for _, flag := range flags(value) {
		if !slices.Contains(known, flag) {
			return fmt.Errorf("fakemodel: quirk %s has no flag %q", name, flag)
		}
	}
	return nil
}

// chunked is a part of the reply that streams in chunks, named by the quirk
// that cuts the stream after its first chunk: the text, or a tool call's
// arguments.
type chunked string

const (
	textChunks chunked = quirkCutAfterText
	argsChunks chunked = quirkCutInArgs
)

// The size of a chunk of each part, in bytes or so.
const (
	textChunkBytes      = 5
	argsChunkBytes      = 6
	reasoningChunkBytes = 12
)

// size is the size of a chunk of the part.
func (c chunked) size() int {
	if c == argsChunks {
		return argsChunkBytes
	}
	return textChunkBytes
}
