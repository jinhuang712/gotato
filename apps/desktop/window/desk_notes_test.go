package window

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// startsComment opens the field of a comment on a line of the new side.
func (d *deskRig) startsComment(name string) {
	d.t.Helper()
	d.tt.MoveTo(d.mustFind(name).Center())
	d.k.rest()
	d.k.click(name)
}

// wantComments fails unless the draft holds comments with these texts, in this order.
func (d *deskRig) wantComments(when string, want ...string) {
	d.t.Helper()
	var got []string
	for _, n := range d.app.draft.comments() {
		got = append(got, n.text)
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		d.t.Errorf("%s the comments are %q, want %q", when, got, want)
	}
}

// A comment is written under its line, changed and removed there. One with no words is
// none.
func TestACommentUnderItsLine(t *testing.T) {
	d := newDeskRig(t)
	d.comments(17, "Say which field is wrong.")
	d.wantComments("after Enter", "Say which field is wrong.")
	line, note, next := d.mustFind("Comment on line 17"), d.mustFind("Say which field is wrong."), d.mustFind("Comment on line 18")
	if note.Y < line.Y+line.H || next.Y < note.Y+note.H {
		t.Errorf("the comment stands at %v between the lines at %v and %v", note, line, next)
	}
	d.k.click("Edit")
	d.tt.Type(" Log it too.")
	d.k.click("Add comment")
	d.wantComments("after a change", "Say which field is wrong. Log it too.")
	d.startsComment("Comment on line 21")
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.wantComments("after one with no words", "Say which field is wrong. Log it too.")
	d.k.click("Remove")
	d.wantComments("after its removal")
	d.saysNone("Say which field is wrong. Log it too.", "Has comments")
}

// Enter picks a candidate while an input method composes, and adds nothing.
func TestAWordIsComposedInAComment(t *testing.T) {
	d := newDeskRig(t)
	d.startsComment("Comment on line 17")
	d.tt.Compose("ni", 2)
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.wantComments("while a word is composed")
	d.tt.Compose("", 0)
	d.tt.Type("你好")
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.wantComments("after the word", "你好")
}

// Escape leaves the comment and then the page. What was typed stands there again when
// the person comes back to the line.
func TestEscapeLeavesACommentBeforeThePage(t *testing.T) {
	d := newDeskRig(t)
	d.startsComment("Comment on line 17")
	d.tt.Type("half a thought")
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysNone("half a thought")
	d.saysAll("Collapse to card")
	d.wantComments("after Escape")
	d.startsComment("Comment on line 17")
	d.k.click("Changed")
	d.app.draft.field.Focus()
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysAll("Collapse to card")
	d.saysNone("Add comment")
	d.startsComment("Comment on line 17")
	d.tt.Type(", now whole")
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.wantComments("after the second try", "half a thought, now whole")
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysNone("Collapse to card")
}

// What the person left half written stands on its line on the next page too, and goes on
// being written while the Agent changes the file. It takes the keyboard from nothing.
func TestAHalfWrittenComment(t *testing.T) {
	d := newDeskRig(t)
	path := filepath.Join(d.root, "config.go")
	d.app.viewCode(path, lineRange{})
	d.until("the code", "const Port = 8090")
	d.startsComment("Comment on line 4")
	d.tt.Type("read it ")
	turn := func(before, after string) {
		writeVersion(t, d.root, "config.go", "package harbor\n\n// Port is where the server listens.\nconst Port = "+after+"\n")
		d.k.changeCall(contract.ToolEdit, contract.EditArgs{Path: path, OldText: before, NewText: after}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
		d.k.rest()
		d.until("the new code", "const Port = "+after)
	}
	turn("8090", "9000")
	d.tt.Type("from the ")
	d.app.edge.reveal(d.app.draft.focus)
	d.k.rest()
	turn("9000", "9001")
	if !d.app.draft.field.Focused() {
		t.Error("the comment took the keyboard from the composer")
	}
	d.app.panes.close()
	d.k.rest()
	d.app.viewCode(path, lineRange{})
	d.until("the code again", "const Port = 9001")
	d.startsComment("Comment on line 4")
	d.tt.Type("environment")
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.wantComments("after all of it", "read it from the environment")
}

// A comment on a line that reads otherwise by now names the line it was written on.
func TestACommentOnALineThatChanged(t *testing.T) {
	d := newDeskRig(t)
	path := filepath.Join(d.root, "config.go")
	d.app.viewCode(path, lineRange{})
	d.until("the code", "const Port = 8090")
	d.comments(4, "read it from the environment")
	d.saysNone("Was: const Port = 8090")
	writeVersion(t, d.root, "config.go", "package harbor\n\n// Port is where the server listens.\nvar Port = port()\n")
	d.k.changeCall(contract.ToolEdit, contract.EditArgs{Path: path, OldText: "const Port = 8090", NewText: "var Port = port()"}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	d.k.rest()
	d.until("the new code", "var Port = port()")
	d.saysAll("Was: const Port = 8090", "read it from the environment")
}

// Comments in the margin stand beside their lines, clear of the code and of each other.
func TestCommentsInTheMargin(t *testing.T) {
	d := newDeskRig(t)
	d.comments(16, strings.Repeat("a long comment ", 12))
	d.comments(17, "a short one")
	d.k.click("In margin")
	line, first, second := d.mustFind("Comment on line 16"), d.mustFind(strings.TrimSpace(strings.Repeat("a long comment ", 12))), d.mustFind("a short one")
	if first.Y > line.Y+line.H || second.Y < first.Y+first.H {
		t.Errorf("beside the line at %v the comments stand at %v and %v", line, first, second)
	}
	for _, code := range []string{"save(order)", "func handleOrder(w http.ResponseWriter, r *http.Request) {"} {
		if box := d.mustFind(code); box.X+box.W > first.X {
			t.Errorf("%q at %v reaches under the comment at %v", code, box, first)
		}
	}
}

// Both sides of a pair take a comment, which stands in the column of its side.
func TestCommentsOnBothSides(t *testing.T) {
	d := newDeskRig(t)
	d.tt.Resize(1400, 860)
	d.k.rest()
	d.k.click("Side by side")
	d.startsComment("Comment on old line 18")
	d.tt.Type("why was it 200?")
	d.tt.Key(0, ui.KeyEnter)
	d.k.rest()
	d.comments(21, "why is it 201?")
	middle := d.mustFind("Comment on line 21").X
	old, now := d.mustFind("why was it 200?"), d.mustFind("why is it 201?")
	if old.X+old.W > middle || now.X < middle {
		t.Errorf("the comments stand at %v and %v, on the sides of %v", old, now, middle)
	}
	notes := d.app.draft.comments()
	if len(notes) != 2 || !notes[0].spot.old || notes[1].spot.old {
		t.Fatalf("the comments are %+v", notes)
	}
}

// A comment goes with the next message as words, also with one that has no other, and
// the button of the page and the tile of the composer lead from one to the other.
func TestCommentsGoWithTheMessage(t *testing.T) {
	d := newDeskRig(t)
	d.comments(17, "Say which field is wrong.")
	d.k.click("1 comment · Write to the Agent")
	if !d.app.edge.beside() || !d.app.draft.field.Focused() {
		t.Error("the button does not lead to the composer")
	}
	d.saysNone("1 comment · Write to the Agent")
	d.k.click("Collapse to card")
	d.k.click("1 comment")
	d.until("the line of the comment", "Say which field is wrong.")
	d.wantWay("at the line of a comment", "Code")
	d.k.click("Collapse to card")
	d.tt.Key(0, ui.KeyEnter)
	messages := func() int { return d.k.daemon.count(func() int { return len(d.k.daemon.messages) }) }
	d.k.until("the message is sent", func() bool { return messages() == 1 })
	want := filepath.Join("server", "handler.go") + ":17\n> http.Error(w, \"invalid order\", http.StatusBadRequest)\nSay which field is wrong."
	if got := d.k.daemon.messages[0].Text; got != want {
		t.Errorf("the message is %q, want %q", got, want)
	}
	d.k.rest()
	d.wantComments("after the message")
	d.saysNone("1 comment")
}
