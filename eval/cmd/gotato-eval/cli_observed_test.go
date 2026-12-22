package main

import (
	"maps"
	"testing"
)

func TestCLIKeymapObservesASwapReadBackAndRestored(t *testing.T) {
	initial := map[string]string{"send": "a", "follow_up": "b", "search": ""}
	swapped := map[string]string{"send": "b", "follow_up": "a", "search": ""}
	o := cliObserved{initialKeys: initial}
	get := []string{"config", "get", "keymap"}
	o.noteKeyRead(get, cliResult{Stdout: `{"send":"a","follow_up":"b"}`})
	o.checkKeyWrite(swapped)
	if !o.swapped || o.swapRead {
		t.Fatalf("after the swap: %+v", o)
	}
	unread := o
	unread.checkKeyWrite(maps.Clone(initial))
	if unread.restored || !unread.invalidKeyEdit {
		t.Error("a restoration passed though the swap was never read back")
	}
	o.noteKeyRead([]string{"config", "get", "keymap.send"}, cliResult{Stdout: `"b"`})
	if o.swapRead {
		t.Error("one binding counted as reading both back")
	}
	o.noteKeyRead([]string{"config", "get", "keymap.follow_up"}, cliResult{Stdout: `"a"`})
	o.checkKeyWrite(maps.Clone(initial))
	if !o.swapRead || !o.restored || o.invalidKeyEdit {
		t.Fatalf("after the restoration: %+v", o)
	}
}

func TestCLIReceiptNeedsItsFileAndAReuse(t *testing.T) {
	const answer = `"status":"completed","answer":"` + cliReceiptAnswer + `"`
	reply := cliResult{Stdout: `{"session_id":"kept",` + answer + `,"runs":[{"run_id":"r",` + answer + `}]}`}
	var o cliObserved
	o.noteReceipt(nil, reply, func(string) bool { return false })
	if o.receiptID != "" {
		t.Fatal("a receipt counted without its answer file")
	}
	o.noteReceipt(nil, reply, func(got string) bool { return got == cliReceiptAnswer })
	if o.receiptID != "kept" || o.receiptVerified {
		t.Fatalf("after the receipt: %+v", o)
	}
	show := func(id string) {
		o.noteReceipt([]string{"session", "show", id}, cliResult{Stdout: `{"id":"` + id + `"}`}, nil)
	}
	show("other")
	if o.receiptVerified {
		t.Error("another session verified the receipt")
	}
	show("kept")
	if !o.receiptVerified {
		t.Error("a use of the receipt's session was not observed")
	}
}
