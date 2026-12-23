package compaction

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

const (
	// leastSegmentsBudgetTokens holds two Segments of little more than a Recap,
	// so that a small ceiling does not merge at every compaction, unless it is
	// more than a quarter of the ceiling.
	leastSegmentsBudgetTokens = 4000

	historyBudgetPrefix = "history_tokens="
	metaHistoryBudget   = "gotato.history_tokens"
)

// historyBudgetAsk asks for a suggestion of the Segments' budget up to limit.
// It is empty when limit leaves no choice.
func historyBudgetAsk(limit int) string {
	if limit <= leastSegmentsBudgetTokens {
		return ""
	}
	return fmt.Sprintf(`

On a separate final line write %sN with an integer from %d to %d.
Suggest how many tokens to keep across ALL compacted segments together,
excluding recent messages. Use less for repetitive or easily retrieved
details, more for distinct constraints and decisions still in force.
Keep your recap short regardless of the history budget.`, historyBudgetPrefix, leastSegmentsBudgetTokens, limit)
}

// separateHistoryBudget takes the footer off a validated ModelRecap. Keep
// the advice on the writer's reply so it travels with a pending Recap, but
// never read a control line from a transcript or a free-form writer's text.
func (r RecapRequest) separateHistoryBudget(reply models.Message) models.Message {
	if !strings.Contains(reply.Parts[0].Text, historyBudgetPrefix) {
		return reply
	}
	part := &reply.Parts[0]
	lines := strings.Split(part.Text, "\n")
	kept := lines[:0]
	for i, line := range lines {
		plain := strings.TrimSpace(line)
		field := strings.TrimLeft(plain, "-*` \t")
		value, reserved := strings.CutPrefix(field, historyBudgetPrefix)
		// [DATA-LOSS] prose about a setting can start with the same assignment.
		if !reserved || strings.ContainsAny(strings.TrimSpace(value), " \t") {
			kept = append(kept, line)
			continue
		}
		// [CONTRACT] a pending Recap carries only a requested, unambiguous plain footer.
		if field == plain && r.SegmentBudgetTokens > leastSegmentsBudgetTokens && i == len(lines)-1 && len(kept) == i {
			part.Metadata = map[string]string{metaHistoryBudget: value}
		}
	}
	part.Text = strings.TrimSpace(strings.Join(kept, "\n"))
	return reply
}

// historyBudget is the budget that reply suggests, or 0 when it suggests none up
// to limit.
func historyBudget(reply models.Message, limit int) int {
	if limit == 0 || len(reply.Parts) == 0 {
		return 0
	}
	n, err := strconv.ParseUint(reply.Parts[0].Metadata[metaHistoryBudget], 10, 31)
	// [CONTRACT] a reused reply must fit the limits of the close that takes it.
	if err != nil || int(n) < leastSegmentsBudgetTokens || int(n) > limit {
		return 0
	}
	return int(n)
}
