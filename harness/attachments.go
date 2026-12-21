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
	out := make([]contract.Attachment, 0, len(files))
	for _, file := range files {
		if len(file.Data) > 0 {
			kept, err := h.attachments.Put(ctx, f.filesOf(id), file.Data)
			if err != nil {
				return "", err
			}
			file.Path, file.Data = kept, nil
		}
		// [CONTRACT] a path of two lines, an empty ref, or a label of another form could not be read back from the message.
		if !file.Valid() || strings.TrimSpace(file.Path) == "" {
			return "", models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: cannot attach %q at %q", file.Label, file.Path))
		}
		note, err := h.attachments.Describe(ctx, file.Path)
		if err != nil {
			return "", err
		}
		file.Note = sanitizeAttachmentNote(note)
		out = append(out, file)
	}
	return contract.JoinAttachments(text, out), nil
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
}

var _ AttachmentStore = localAttachmentStore{}

func (s localAttachmentStore) Put(_ context.Context, folder string, data []byte) (string, error) {
	if s.dir == "" {
		return "", models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon keeps no files")
	}
	if folder == "" || folder == "." || folder == ".." {
		return "", models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: invalid attachment folder %q", folder))
	}
	dir := filepath.Join(s.dir, fsname.Encode(folder))
	if err := os.MkdirAll(dir, keptDirMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(dir, contract.PastedName+hex.EncodeToString(sum[:keptNameBytes])+keptEndings[http.DetectContentType(data)])
	if err := os.WriteFile(path, data, keptFileMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	return path, nil
}

func (s localAttachmentStore) Describe(_ context.Context, path string) (string, error) {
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

func (s localAttachmentStore) Sweep(_ context.Context, active func() (map[string]bool, error)) error {
	if s.dir == "" {
		return nil
	}
	// [DATA-LOSS] the folders are read before the Sessions: a folder made later may belong to a Session the list does not have.
	folders, err := os.ReadDir(s.dir)
	if err != nil || len(folders) == 0 {
		return nil
	}
	used, err := active()
	if err != nil {
		// [DATA-LOSS] a list that is not whole would take a Session's files; the next deletion sweeps again.
		return fmt.Errorf("list the sessions whose files are kept: %w", err)
	}
	encoded := make(map[string]bool, len(used))
	for id := range used {
		encoded[fsname.Encode(id)] = true
	}
	for _, folder := range folders {
		if encoded[folder.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.dir, folder.Name())); err != nil {
			log.Printf("harness: remove the files of a deleted session: %v", err)
		}
	}
	return nil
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
