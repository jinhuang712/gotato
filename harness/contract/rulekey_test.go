package contract

import "testing"

func TestTheKeyOfARuleIsReadBack(t *testing.T) {
	name, ok := ParseRuleKey(RuleKey("folder", `C:\w`, "go-style"))
	if !ok || name != (RuleName{Layer: "folder", Source: `C:\w`, Slug: "go-style"}) {
		t.Errorf("the key reads as %+v, %v", name, ok)
	}
	for _, key := range []string{"", "folder", "folder:slug", "folder:/w:"} {
		if _, ok := ParseRuleKey(key); ok {
			t.Errorf("%q reads as a key", key)
		}
	}
}
