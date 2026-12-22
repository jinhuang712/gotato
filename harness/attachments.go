package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/models"
)

// AttachmentStore persists and describes files attached to messages.
type AttachmentStore interface {
	// Put persists data under folder (the Session's attachment group, shared
	// with forks) and returns the reference carried in the message.
	Put(ctx context.Context, folder string, data []byte) (ref string, err error)
	// Describe validates ref and returns a short human-readable note for the
	// model (such as format and size).
	Describe(ctx context.Context, ref string) (note string, err error)
	// Sweep removes attachment folders no longer present in active, when
	// active is called. Adapters that manage blob lifecycle externally may
	// return nil without calling active.
	Sweep(ctx context.Context, active func() (map[string]bool, error)) error
}

const (
	// maxMessageBody is the largest body of a request that carries a message,
	// whose files are in base64.
	maxMessageBody = 64 << 20
	// keptDirMode and keptFileMode are the modes of the files a message
	// carried: the person's own, as the Record is.
	keptDirMode  = 0o700
	keptFileMode = 0o600
	// keptNameBytes is how much of a file's hash names it.
	keptNameBytes = 8
)

// keptEndings are the endings of the files a message may carry, by the type
// their first bytes tell. A file of another type has none.
var keptEndings = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "application/pdf": ".pdf",
}

// attach returns the message of text and the files handed over with it: a
// file the request carried is persisted via the AttachmentStore, and each gets
// its reference and note.
func (h *Harness) attach(ctx context.Context, id string, f facts, text string, files []contract.Attachment) (string, error) {
	out, err := h.prepareAttachments(ctx, id, f, files)
	if err != nil {
		return "", err
	}
	return contract.JoinAttachments(text, out), nil
}

func (h *Harness) prepareAttachments(ctx context.Context, id string, f facts, files []contract.Attachment) ([]contract.Attachment, error) {
	out := make([]contract.Attachment, 0, len(files))
	for _, file := range files {
		if len(file.Data) > 0 {
			kept, err := h.attachments.Put(ctx, f.filesOf(id), file.Data)
			if err != nil {
				return nil, err
			}
			file.Path, file.Data = kept, nil
		}
		// [CONTRACT] a path of two lines, an empty ref, or a label of another form could not be read back from the message.
		if !file.Valid() || strings.TrimSpace(file.Path) == "" {
			return nil, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: cannot attach %q at %q", file.Label, file.Path))
		}
		note, err := h.attachments.Describe(ctx, file.Path)
		if err != nil {
			return nil, err
		}
		file.Note = sanitizeAttachmentNote(note)
		out = append(out, file)
	}
	return out, nil
}

// sanitizeAttachmentNote makes a custom AttachmentStore's description safe for
// contract.JoinAttachments and SplitAttachments, which delimit notes with
// parentheses on a single line.
func sanitizeAttachmentNote(note string) string {
	note = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "(", "[", ")", "]").Replace(note)
	return strings.TrimSpace(note)
}

// sweepFiles asks the AttachmentStore to remove folders no Session uses.
func (h *Harness) sweepFiles(ctx context.Context) {
	err := h.attachments.Sweep(ctx, func() (map[string]bool, error) {
		return h.filesInUse(ctx)
	})
	if err != nil {
		log.Printf("harness: sweep attachments: %v", err)
	}
}

// localAttachmentStore is the default AttachmentStore backed by a local
// directory (Config.FilesDir) and Config.DescribeFile.
type localAttachmentStore struct {
	dir      string
	describe func(path string) string

	mu      sync.Mutex
	gen     uint64
	touched map[string]uint64
}

var _ AttachmentStore = (*localAttachmentStore)(nil)

func (s *localAttachmentStore) touchAndMkdir(name, dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.touched == nil {
		s.touched = map[string]uint64{}
	}
	s.gen++
	s.touched[name] = s.gen
	return os.MkdirAll(dir, keptDirMode)
}

func (s *localAttachmentStore) snapshotFolders() ([]fs.DirEntry, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen := s.gen
	folders, err := os.ReadDir(s.dir)
	return folders, gen, err
}

func (s *localAttachmentStore) removeFolderIfUntouched(name string, snapshotGen uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// [DATA-LOSS] a Session recreated after the sweep snapshot wrote into this folder; leave it intact.
	if s.touched[name] > snapshotGen {
		return nil
	}
	return os.RemoveAll(filepath.Join(s.dir, name))
}

func (s *localAttachmentStore) Put(_ context.Context, folder string, data []byte) (string, error) {
	if s.dir == "" {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon keeps no files")
	}
	if folder == "" || folder == "." || folder == ".." {
		return "", models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: invalid attachment folder %q", folder))
	}
	encoded := fsname.Encode(folder)
	dir := filepath.Join(s.dir, encoded)
	if err := s.touchAndMkdir(encoded, dir); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(dir, contract.PastedName+hex.EncodeToString(sum[:keptNameBytes])+keptEndings[http.DetectContentType(data)])
	if err := os.WriteFile(path, data, keptFileMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	return path, nil
}

func (s *localAttachmentStore) Describe(_ context.Context, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: cannot attach relative path "+path)
	}
	if _, err := os.Stat(path); err != nil {
		reason := err.Error()
		if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
			reason = pathErr.Err.Error()
		}
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: cannot attach "+path+": "+reason)
	}
	if s.describe == nil {
		return "file", nil
	}
	return s.describe(path), nil
}

func (s *localAttachmentStore) Sweep(_ context.Context, active func() (map[string]bool, error)) error {
	if s.dir == "" {
		return nil
	}
	// [DATA-LOSS] the folders and touch generation are read before listing Sessions so a recreated Session's folder is never removed as an orphan.
	folders, snapshotGen, err := s.snapshotFolders()
	if err != nil || len(folders) == 0 {
		return nil
	}
	used, err := active()
	if err != nil {
		// [DATA-LOSS] a list that is not whole would take a Session's files; the next deletion sweeps again.
		return fmt.Errorf("list the sessions whose files are kept: %w", err)
	}
	keep := attachmentKeepNames(used)
	for _, folder := range folders {
		if keep[folder.Name()] {
			continue
		}
		if err := s.removeFolderIfUntouched(folder.Name(), snapshotGen); err != nil {
			log.Printf("harness: remove the files of a deleted session: %v", err)
		}
	}
	return nil
}

// attachmentKeepNames preserves both fsname-encoded folders and pre-upgrade
// single-segment raw folder names for active Sessions.
func attachmentKeepNames(used map[string]bool) map[string]bool {
	keep := make(map[string]bool, len(used)*2)
	for id, ok := range used {
		if !ok {
			continue
		}
		keep[fsname.Encode(id)] = true
		if id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`) {
			keep[id] = true
		}
	}
	return keep
}

// sweepScratch removes orphan Scratchpads of deleted Sessions and stale
// Scratchpads untouched for longer than scratchMaxAge.
func (h *Harness) sweepScratch(ctx context.Context) {
	if h.cfg.SweepScratch == nil {
		return
	}
	err := h.cfg.SweepScratch(func() (map[string]bool, map[string]bool, error) {
		return h.scratchSessions(ctx)
	}, scratchMaxAge)
	if err != nil {
		log.Printf("harness: sweep scratchpads: %v", err)
	}
}
