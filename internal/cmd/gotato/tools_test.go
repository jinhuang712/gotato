package main

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
)

func TestToolsActivationIsSessionState(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var listing toolListing
	h.mustJSON(h.ok("tools", "list", "--json"), &listing)
	if listing.Agent != "echo" {
		t.Fatalf("tools list agent = %q, want echo", listing.Agent)
	}
	if len(listing.Tools) != 2 {
		t.Fatalf("tools list = %+v", listing)
	}
	byID := map[string]toolView{}
	for _, view := range listing.Tools {
		byID[view.ID] = view
	}
	echo, ok := byID["demo.echo"]
	if !ok || !echo.Active || len(echo.InputSchema) == 0 {
		t.Fatalf("demo.echo = %+v (found=%v)", echo, ok)
	}
	id := h.newSession()
	h.ok("tools", "deactivate", "time.now", "--session", id, "--json")
	h.mustJSON(h.ok("tools", "active", "--session", id, "--json"), &listing)
	if len(listing.Tools) != 3 || listing.Tools[0].ID != "demo.echo" || listing.Tools[1].ID != "read_result" || listing.Tools[2].ID != "read_segment" {
		t.Fatalf("active = %+v", listing.Tools)
	}
	var view toolView
	h.mustJSON(h.ok("tools", "describe", "time.now", "--session", id, "--json"), &view)
	if view.Active {
		t.Fatalf("time.now should be inactive: %+v", view)
	}
	h.ok("tools", "activate", "time.now", "--session", id)
	h.mustJSON(h.ok("tools", "active", "--session", id, "--json"), &listing)
	if len(listing.Tools) != 4 {
		t.Fatalf("after activate = %+v", listing.Tools)
	}
	if code, _, _ := h.run("tools", "activate", "time.now"); code != ExitUsage {
		t.Fatalf("activate without --session exit = %d", code)
	}
	if code, _, _ := h.run("tools", "describe", "nope", "--json"); code != ExitNotFound {
		t.Fatalf("describe unknown exit = %d", code)
	}
}

func TestToolsListReportsTheEffectCap(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	lookup := models.ToolWithEffect(testkit.NewFakeTool("lookup", "found"), models.ToolEffectRead)
	push := testkit.NewFakeTool("push", "pushed") // declares no Effect, so it ranks as destructive
	h.agents = []profile.AgentProfile{{Name: "reader", Model: testkit.EchoModel{}, Tools: []models.Tool{lookup, push}, MaxEffect: models.ToolEffectRead}}

	var listing toolListing
	h.mustJSON(h.ok("tools", "list", "--model", "reader", "--json"), &listing)
	if listing.MaxEffect != "read" || len(listing.Tools) != 1 || listing.Tools[0].ID != "lookup" {
		t.Fatalf("tools list = %+v, want max_effect read and only lookup", listing)
	}
	if code, _, _ := h.run("tools", "describe", "push", "--model", "reader", "--json"); code != ExitNotFound {
		t.Fatalf("describe a hidden tool exit = %d, want %d", code, ExitNotFound)
	}
	if out := h.ok("tools", "list", "--model", "reader"); !strings.HasPrefix(out, "max effect: read\n") {
		t.Fatalf("human tools list = %q", out)
	}
	// An Agent without a cap reports none.
	var open toolListing
	h.mustJSON(h.ok("tools", "list", "--json"), &open)
	if open.MaxEffect != "" {
		t.Fatalf("uncapped tools list max_effect = %q", open.MaxEffect)
	}
}
