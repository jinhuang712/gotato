package harness

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// keepsFiles gives a rig a place for the files messages carry.
func keepsFiles(cfg *testConfig) { cfg.FilesDir = filepath.Join(cfg.DataDir, "attachments") }

// pasted is a file with no path: the first bytes of a PNG, and more.
func pasted(more string) []byte { return []byte("\x89PNG\r\n\x1a\n" + more) }

// lastSent returns the files of the last message the model was sent.
func lastSent(t *testing.T, model *testkit.FakeModel) (text string, files []contract.Attachment) {
	t.Helper()
	requests := model.Requests()
	if len(requests) == 0 {
		t.Fatal("the model was sent nothing")
	}
	for _, m := range requests[len(requests)-1].Messages {
		if m.Role == models.RoleUser {
			text, files = contract.SplitAttachments(models.TextOf(m))
		}
	}
	return text, files
}

// A file handed over reaches the model as its mark in the text and a line with
// its path: the person's own path for a file that has one, and for one with
// none a copy the Daemon keeps, as large as a screenshot gets.
func TestAMessageCarriesFiles(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, keepsFiles)
	s := r.create(t.TempDir())
	own := filepath.Join(t.TempDir(), "lease (signed).pdf")
	if err := os.WriteFile(own, []byte("%PDF-"), 0o600); err != nil {
		t.Fatal(err)
	}
	shot := pasted(strings.Repeat("x", 4<<20))
	r.completes(s.ID, contract.Prompt{Text: "[Image #1] Does [File #2] say so?", Attachments: []contract.Attachment{
		{Label: "Image #1", Data: shot}, {Label: "File #2", Path: own},
	}}, 1)

	text, files := lastSent(t, model)
	if text != "[Image #1] Does [File #2] say so?" || len(files) != 2 || files[1].Path != own {
		t.Fatalf("the model was sent %q with %+v", text, files)
	}
	kept, err := os.ReadFile(files[0].Path)
	if err != nil || !bytes.Equal(kept, shot) || filepath.Ext(files[0].Path) != ".png" {
		t.Errorf("the pasted image is kept at %s with %d bytes: %v", files[0].Path, len(kept), err)
	}
	if title := r.session(s.ID).Title; title != "Image 1 Does File 2 say so?" {
		t.Errorf("the conversation is titled %q, want no brackets", title)
	}
}

// A message queued during a Run carries its files too, and the answer tells
// the Client the message as the model will read it.
func TestAQueuedMessageCarriesFiles(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("one"), testkit.Text("two"))
	defer release()
	r := newRig(t, model, keepsFiles)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	var sent contract.Sent
	m := contract.Message{Kind: contract.MessageFollowUp, Text: "and [Image #1]", Attachments: []contract.Attachment{{Label: "Image #1", Data: pasted("a")}}}
	if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), m, &sent); status != http.StatusAccepted || !sent.Queued {
		t.Fatalf("message = %d, %+v", status, sent)
	}
	release()
	testkit.Eventually(t, "the Run to end", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	text, files := lastSent(t, model)
	if text != m.Text || len(files) != 1 || sent.Text != contract.JoinAttachments(text, files) {
		t.Errorf("the model was sent %q with %+v, and the Client was told %q", text, files, sent.Text)
	}
}

// A file that cannot be handed over refuses the message, and no Run starts.
func TestAMessageWithABadFileIsRefused(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, keepsFiles)
	s := r.create(t.TempDir())
	for name, file := range map[string]contract.Attachment{
		"gone":     {Label: "File #1", Path: filepath.Join(t.TempDir(), "gone.txt")},
		"relative": {Label: "File #1", Path: "notes.txt"},
		"label":    {Label: "Photo", Path: t.TempDir()},
		"empty":    {Label: "Image #1"},
	} {
		if status, _ := r.prompt(s.ID, contract.Prompt{Text: "see", Attachments: []contract.Attachment{file}}); status != http.StatusBadRequest {
			t.Errorf("%s: prompt = %d, want 400", name, status)
		}
	}
	if n := len(model.Requests()); n != 0 {
		t.Errorf("the model got %d requests", n)
	}
}

// Of several files, the person is told which one could not be handed over: the
// last part of the refusal, which a window shows alone, names it.
func TestTheRefusalOfAFileNamesIt(t *testing.T) {
	t.Parallel()
	store := newLocalAttachmentStore(t.TempDir(), nil)
	_, err := store.Describe(t.Context(), filepath.Join(t.TempDir(), "b.png"))
	if err == nil {
		t.Fatal("a file that is not there was handed over")
	}
	if _, last, _ := strings.CutLast(err.Error(), ": "); last != "b.png is not there" {
		t.Errorf("the refusal ends with %q", last)
	}
}

// The files a conversation carried go as it is deleted, and stay while a fork
// of it, whose copied messages name them, is there.
func TestKeptFilesGoWithTheLastConversationThatNamesThem(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, keepsFiles)
	hand := func(id, data string, runs int) string {
		t.Helper()
		r.completes(id, contract.Prompt{Text: "see [Image #1]", Attachments: []contract.Attachment{{Label: "Image #1", Data: pasted(data)}}}, runs)
		_, files := lastSent(t, model)
		return files[0].Path
	}
	remove := func(id string) {
		t.Helper()
		if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); status != http.StatusOK {
			t.Fatalf("delete = %d", status)
		}
	}
	there := func(path string) bool { _, err := os.Stat(path); return err == nil }

	first, other, alone := r.create(t.TempDir()), r.create(t.TempDir()), r.create(t.TempDir())
	shared, kept, gone := hand(first.ID, "a", 1), hand(other.ID, "b", 1), hand(alone.ID, "c", 1)
	fork := r.fork(first.ID, "")
	again := r.fork(fork.ID, "")
	added := hand(again.ID, "d", 2)
	remove(first.ID)
	remove(fork.ID)
	remove(alone.ID)
	testkit.Eventually(t, "the files of a deleted conversation to go", func() bool { return !there(gone) })
	if !there(shared) || !there(added) || !there(kept) {
		t.Fatalf("a deletion took files still named: shared %t, added %t, another's %t", there(shared), there(added), there(kept))
	}
	remove(again.ID)
	testkit.Eventually(t, "the shared files to go with the last fork", func() bool { return !there(shared) && !there(added) })
	if !there(kept) {
		t.Error("another conversation's file went too")
	}
}

// A file the Daemon keeps for one conversation, handed to another by its path as
// a Client does with a message it took back, is kept for that one too, so it
// outlives the first. A fork shares the folder of its source and copies
// nothing.
func TestAKeptFileHandedToAnotherConversationStaysWithIt(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, keepsFiles)
	hand := func(id string, file contract.Attachment, runs int) string {
		t.Helper()
		r.completes(id, contract.Prompt{Text: "see [Image #1]", Attachments: []contract.Attachment{file}}, runs)
		_, files := lastSent(t, model)
		return files[0].Path
	}
	first, second := r.create(t.TempDir()), r.create(t.TempDir())
	kept := hand(first.ID, contract.Attachment{Label: "Image #1", Data: pasted("a")}, 1)
	fork := r.fork(first.ID, "")
	if inFork := hand(fork.ID, contract.Attachment{Label: "Image #1", Path: kept}, 2); inFork != kept {
		t.Errorf("a fork was given %s for the file it shares at %s", inFork, kept)
	}
	moved := hand(second.ID, contract.Attachment{Label: "Image #1", Path: kept}, 1)
	for _, id := range []string{first.ID, fork.ID} {
		if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); status != http.StatusOK {
			t.Fatalf("delete = %d", status)
		}
	}
	testkit.Eventually(t, "the files of the deleted conversations to go", func() bool {
		_, err := os.Stat(kept)
		return os.IsNotExist(err)
	})
	if got, err := os.ReadFile(moved); err != nil || !bytes.Equal(got, pasted("a")) {
		t.Errorf("the second conversation's file at %s is gone: %v", moved, err)
	}
}

// memoryAttachmentStore stores blobs in memory under s3:// URIs without
// touching the local filesystem.
type memoryAttachmentStore struct {
	mu          sync.Mutex
	blobs       map[string][]byte
	sweeps      int
	activeCalls int
	callActive  bool
}

func (s *memoryAttachmentStore) Keep(_ context.Context, folder string, file contract.Attachment) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blobs == nil {
		s.blobs = map[string][]byte{}
	}
	data := file.Data
	if len(data) == 0 {
		blob, mine := s.blobs[file.Path]
		if !mine || strings.HasPrefix(file.Path, "s3://attachments/"+folder+"/") {
			return file.Path, nil
		}
		data = blob
	}
	ref := fmt.Sprintf("s3://attachments/%s/blob-%d.png", folder, len(s.blobs)+1)
	s.blobs[ref] = bytes.Clone(data)
	return ref, nil
}

func (s *memoryAttachmentStore) Describe(_ context.Context, ref string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.blobs[ref]
	if !ok {
		return "", models.ErrorOf(models.CodeInvalidArgument, "missing object "+ref)
	}
	return fmt.Sprintf("blob %d bytes", len(data)), nil
}

func (s *memoryAttachmentStore) Sweep(_ context.Context, active func() (map[string]bool, error)) error {
	s.mu.Lock()
	s.sweeps++
	call := s.callActive
	s.mu.Unlock()
	if call {
		if _, err := active(); err != nil {
			return err
		}
		s.mu.Lock()
		s.activeCalls++
		s.mu.Unlock()
	}
	return nil
}

// A custom AttachmentStore handles URI references (such as s3://) with no
// local FilesDir, and can handle deletion sweeps without scanning all Sessions.
func TestCustomAttachmentStore(t *testing.T) {
	t.Parallel()
	blobs := &memoryAttachmentStore{}
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Attachments = blobs
		cfg.FilesDir = ""
	})
	s := r.create("cloud-ws")
	r.completes(s.ID, contract.Prompt{
		Text:        "check [Image #1]",
		Attachments: []contract.Attachment{{Label: "Image #1", Data: pasted("cloud")}},
	}, 1)

	text, files := lastSent(t, model)
	if text != "check [Image #1]" || len(files) != 1 || !strings.HasPrefix(files[0].Path, "s3://attachments/"+s.ID+"/") || files[0].Note != "blob 13 bytes" {
		t.Fatalf("sent = %q %+v", text, files)
	}
	missing := contract.Prompt{
		Text:        "bad [File #1]",
		Attachments: []contract.Attachment{{Label: "File #1", Path: "s3://attachments/missing"}},
	}
	if status, _ := r.prompt(s.ID, missing); status != http.StatusBadRequest {
		t.Fatalf("missing remote attachment = %d, want 400", status)
	}
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	testkit.Eventually(t, "sweep called on delete", func() bool {
		blobs.mu.Lock()
		defer blobs.mu.Unlock()
		return blobs.sweeps >= 1
	})
	blobs.mu.Lock()
	defer blobs.mu.Unlock()
	if blobs.activeCalls != 0 {
		t.Errorf("active scan called %d times, want 0 when adapter skips scan", blobs.activeCalls)
	}
}

// Mixed-case custom Session IDs map to distinct local attachment folders so
// deleting one never removes the other's files on case-insensitive disks, and
// custom Describe notes containing parentheses or newlines round-trip cleanly.
func TestAttachmentFolderEncodingAndNoteSanitization(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := newLocalAttachmentStore(dir, nil)
	ctx := t.Context()
	pUpper, err := st.Keep(ctx, "Project", contract.Attachment{Data: pasted("upper")})
	if err != nil {
		t.Fatal(err)
	}
	pLower, err := st.Keep(ctx, "project", contract.Attachment{Data: pasted("lower")})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(pUpper) == filepath.Dir(pLower) {
		t.Fatalf("Project and project shared attachment dir: %s", filepath.Dir(pUpper))
	}
	if err := st.Sweep(ctx, func() (map[string]bool, error) { return map[string]bool{"project": true}, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pUpper); !os.IsNotExist(err) {
		t.Errorf("expected Project attachment removed, got %v", err)
	}
	if _, err := os.Stat(pLower); err != nil {
		t.Errorf("deleting Project removed project attachment: %v", err)
	}

	note := sanitizeAttachmentNote("PDF (2 pages)\nsecond line")
	joined := contract.JoinAttachments("look [File #1]", []contract.Attachment{{Label: "File #1", Path: "s3://b/doc.pdf", Note: note}})
	text, files := contract.SplitAttachments(joined)
	if text != "look [File #1]" || len(files) != 1 || files[0].Path != "s3://b/doc.pdf" || files[0].Note != "PDF [2 pages] second line" {
		t.Fatalf("round-trip failed: text=%q files=%+v", text, files)
	}
}

// Local attachment Sweep preserves pre-upgrade raw mixed-case folders for
// active Sessions and never deletes a folder recreated via Put after Sweep's
// directory snapshot.
func TestLocalAttachmentSweepPreservesLegacyAndRecreatedFolders(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := newLocalAttachmentStore(dir, nil)
	ctx := t.Context()

	legacyFile := filepath.Join(dir, "LegacyProj", "old.png")
	if err := os.MkdirAll(filepath.Dir(legacyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFile, pasted("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Keep(ctx, "Reused", contract.Attachment{Data: pasted("before")}); err != nil {
		t.Fatal(err)
	}
	orphanPath, err := st.Keep(ctx, "Deleted", contract.Attachment{Data: pasted("orphan")})
	if err != nil {
		t.Fatal(err)
	}

	var recreatedPath string
	err = st.Sweep(ctx, func() (map[string]bool, error) {
		var putErr error
		recreatedPath, putErr = st.Keep(ctx, "Reused", contract.Attachment{Data: pasted("after")})
		if putErr != nil {
			return nil, putErr
		}
		return map[string]bool{"LegacyProj": true}, nil
	})
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if _, err := os.Stat(legacyFile); err != nil {
		t.Errorf("Sweep removed legacy raw folder file: %v", err)
	}
	if _, err := os.Stat(recreatedPath); err != nil {
		t.Errorf("Sweep removed concurrently recreated attachment: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(orphanPath)); !os.IsNotExist(err) {
		t.Errorf("Sweep did not remove orphan attachment folder: %v", err)
	}
}

// A directory that cannot be read is an error, not a clean sweep.
func TestLocalAttachmentSweepSaysThatItCouldNotRead(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "attachments")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := newLocalAttachmentStore(file, nil).Sweep(t.Context(), func() (map[string]bool, error) { return nil, nil })
	if err == nil {
		t.Error("Sweep of a directory that is a file succeeded")
	}
}
