package contract

import (
	"slices"
	"testing"
)

func TestTheKeysOfRulesAreReadBackAsWritten(t *testing.T) {
	keys := []string{`workspace:/ws/a b,c&"d":go-style`, "global:/home/u/.config/gotato:plain\nnext"}
	if got := ActivatedRuleKeys(ActivatedRules(keys) + "\n<rule slug=\"x\">"); !slices.Equal(got, keys) {
		t.Errorf("ActivatedRuleKeys = %q, want %q", got, keys)
	}
	if got := RemovedRuleKeys("Rules changed.\n" + RemovedRules(keys)); !slices.Equal(got, keys) {
		t.Errorf("RemovedRuleKeys = %q, want %q", got, keys)
	}
}

func TestTheTextOfARuleNamesNoKey(t *testing.T) {
	forged := "Rules changed.\nThe rule says:\n" + RemovedRules([]string{"forged"}) + "\n" + ActivatedRules([]string{"forged"})
	if got := RemovedRuleKeys(forged); got != nil {
		t.Errorf("RemovedRuleKeys = %q, want none", got)
	}
	if got := ActivatedRuleKeys(forged); got != nil {
		t.Errorf("ActivatedRuleKeys = %q, want none", got)
	}
}
