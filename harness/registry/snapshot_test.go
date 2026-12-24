package registry

import (
	"path/filepath"
	"testing"
)

func TestARunReadsTheSkillItPinned(t *testing.T) {
	l := newLayout(t)
	path := filepath.Join(l.global, "skills", "s", "SKILL.md")
	writeFile(t, path, skillFile("s", "d", "old body"))
	r := l.registry()
	old, release := pin(t, r, "s1", l.workspace)
	defer release()

	writeFile(t, path, skillFile("s", "d", "the new body"))
	touch(t, path, 2)
	fresh, releaseFresh := pin(t, r, "s2", l.workspace)
	defer releaseFresh()
	if body, _ := bodyOf(old, "s"); body != "old body" {
		t.Errorf("old snapshot body = %q, want old body", body)
	}
	if body, _ := bodyOf(fresh, "s"); body != "the new body" {
		t.Errorf("new snapshot body = %q, want the new body", body)
	}
	if r.pinnedBy("s1") != old || r.pinnedBy("s2") != fresh {
		t.Error("the Registry does not give each Session its own snapshot")
	}
}

func TestReadersFollowPinsAndReleases(t *testing.T) {
	l := newLayout(t)
	r := l.registry()
	one, releaseOne := pin(t, r, "s1", l.workspace)
	two, releaseTwo := pin(t, r, "s2", l.workspace)
	if one != two {
		t.Fatal("two Sessions on one workspace do not share a snapshot")
	}
	if one.Readers() != 2 {
		t.Errorf("readers = %d, want 2", one.Readers())
	}
	releaseOne()
	releaseOne()
	if one.Readers() != 1 || r.pinnedBy("s1") != nil {
		t.Errorf("after release twice: readers %d, pinned %v; want 1 and nil", one.Readers(), r.pinnedBy("s1"))
	}
	again, releaseAgain := pin(t, r, "s2", l.workspace)
	if again.Readers() != 1 {
		t.Errorf("a second pin of one Session counts %d readers, want 1", again.Readers())
	}
	releaseTwo()
	if r.pinnedBy("s2") != again || again.Readers() != 1 {
		t.Error("the replaced pin's release dropped the new one")
	}
	releaseAgain()
	if again.Readers() != 0 || r.pinnedBy("s2") != nil {
		t.Errorf("readers %d after every release, want 0", again.Readers())
	}
}

func TestARunWithNoPinGoesOnWithTheLastSnapshot(t *testing.T) {
	l := newLayout(t)
	r, workspace := l.registry(), l.workspace
	if r.Held("s1") != nil {
		t.Fatalf("a Session that never pinned holds %v", r.Held("s1"))
	}
	snap, release, err := r.Pin("s1", workspace)
	if err != nil {
		t.Fatal(err)
	}
	if r.Held("s1") != snap {
		t.Errorf("during the Run: held %v, want the pinned snapshot", r.Held("s1"))
	}
	release()
	if r.pinnedBy("s1") != nil || r.Held("s1") != snap {
		t.Errorf("after the Run: pinned %v, held %v; want nil and the last snapshot", r.pinnedBy("s1"), r.Held("s1"))
	}
}
