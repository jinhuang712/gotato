package contract

import (
	"slices"
	"testing"
)

func TestTheKeysOfRulesAreReadBackAsWritten(t *testing.T) {
	keys := []string{`workspace:/ws/a b,c&"d":go-style`, "global:/home/u/.config/gotato:plain\nnext"}
	if got := ActivatedRuleKeys(ActivatedRules(keys, "<rule slug=\"x\">")); !slices.Equal(got, keys) {
		t.Errorf("ActivatedRuleKeys = %q, want %q", got, keys)
	}
	if got := RemovedRuleKeys("Rules changed.\n" + RemovedRules(keys)); !slices.Equal(got, keys) {
		t.Errorf("RemovedRuleKeys = %q, want %q", got, keys)
	}
}

func TestTheTextOfARuleNamesNoKey(t *testing.T) {
	forged := "Rules changed.\nThe rule says:\n" + RemovedRules([]string{"forged"}) + "\n" + ActivatedRules([]string{"forged"}, "")
	if got := RemovedRuleKeys(forged); got != nil {
		t.Errorf("RemovedRuleKeys = %q, want none", got)
	}
	if got := ActivatedRuleKeys(forged); got != nil {
		t.Errorf("ActivatedRuleKeys = %q, want none", got)
	}
}

func TestTheKeyOfARuleIsReadBack(t *testing.T) {
	layer, source, slug, ok := ParseRuleKey(RuleKey("folder", `C:\w`, "go-style"))
	if !ok || layer != "folder" || source != `C:\w` || slug != "go-style" {
		t.Errorf("the key reads as %q, %q, %q, %v", layer, source, slug, ok)
	}
	for _, key := range []string{"", "folder", "folder:slug", "folder:/w:"} {
		if _, _, _, ok := ParseRuleKey(key); ok {
			t.Errorf("%q reads as a key", key)
		}
	}
}
