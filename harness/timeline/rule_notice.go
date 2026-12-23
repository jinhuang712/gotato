package timeline

import (
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// rulesIn returns the rules a notice gives, in its order, and the lines outside
// them.
func rulesIn(text string) (rules []Rule, rest []string) {
	blocks, rest := contract.ReadRuleBlocks(text)
	for _, b := range blocks {
		rules = append(rules, Rule{
			Slug:  b.Attr(contract.RuleSlugAttr),
			Layer: b.Attr(contract.RuleLayerAttr),
			Path:  b.Attr(contract.RulePathAttr),
			Paths: b.ListAttr(contract.RulePathsAttr),
			Text:  strings.TrimSpace(b.Body),
		})
	}
	return rules, rest
}
