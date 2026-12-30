package harness

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/sessiondir"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

const (
	// keptFileMode is the mode of a file a message carried: the person's own,
	// as the Record is.
	keptFileMode = 0o600
	// keptNameBytes is how much of a file's hash names it.
	keptNameBytes = 8
)

// keptEndings are the endings of the files a message may carry, by the type
// their first bytes tell. A file of another type has none.
var keptEndings = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "application/pdf": ".pdf",
}

// spoken is a message to a Session, whose files are prepared once, whichever way
// it goes first: into the queue of a Run, or as a Run of its own.
type spoken struct {
	// Prompt is the message as it was sent. Its Attachments are those that are
	// not prepared yet: all, or none.
	contract.Prompt

	// from is who sent it, and nil for the person.
	from *contract.Sender
	// wakes says that a Run it starts is one of a Session at rest that no person
	// started. The first Run of a helper is not.
	wakes bool
	// lead is what the model is told before the message.
	lead string
	// files are the files that were prepared.
	files handedOver
}

// byPerson is the message p of the person. One of files alone says their marks.
func byPerson(p contract.Prompt) spoken {
	if strings.TrimSpace(p.Text) == "" {
		p.Text = contract.Marks(p.Attachments)
	}
	return spoken{Prompt: p}
}

// said is the message as the Session keeps it, once its files are prepared.
func (p *spoken) said() wording.Said {
	return wording.Said{From: p.from, Words: contract.RenameMarks(p.Text, p.files.labels), Files: p.files.files}
}

// prepare makes the files handed over with a message for the Session id ready
// for the model, unless they are: each gets its reference, which the
// AttachmentStore keeps for the Session, its note and its label. Who made p
// calls freeLabels when no message came of it.
func (h *Harness) prepare(ctx context.Context, id string, p *spoken) error {
	if len(p.Attachments) == 0 {
		return nil
	}
	f, err := h.facts(ctx, id)
	if err != nil {
		return err
	}
	ready := make([]contract.Attachment, len(p.Attachments))
	for i, file := range p.Attachments {
		if ready[i], err = h.keepFile(ctx, f.filesOf(id), file); err != nil {
			return err
		}
	}
	if p.files, err = h.number(ctx, id, ready); err != nil {
		return err
	}
	p.Attachments = nil
	return nil
}

// freeLabels lets the next message have the labels of the files of p, when err
// says that nothing came of p.
func (h *Harness) freeLabels(id string, p *spoken, err error) {
	if models.NotRun(err) {
		h.labels.drop(id, p.files.files)
	}
}

// keepFile is file with the reference that the AttachmentStore keeps for
// folder, and its note.
func (h *Harness) keepFile(ctx context.Context, folder string, file contract.Attachment) (contract.Attachment, error) {
	ref, err := h.cfg.Attachments.Keep(ctx, folder, file)
	if err != nil {
		return file, err
	}
	file.Path, file.Data = ref, nil
	// [CONTRACT] a path of two lines, an empty ref, or a label of another form does not tell the model where the file is.
	if !file.Valid() || strings.TrimSpace(file.Path) == "" {
		return file, models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("cannot attach %q at %q", file.Label, file.Path))
	}
	note, err := h.cfg.Attachments.Describe(ctx, file.Path)
	file.Note = wording.OneLine(strings.TrimSpace(note))
	return file, err
}

// localAttachmentStore is the default AttachmentStore: a folder of this machine
// for each Session, or for the Sessions forked from one.
type localAttachmentStore struct {
	// dirs is the folders, or nil when the Daemon keeps no files.
	dirs *sessiondir.Dirs
	// describe is Config.DescribeFile, which may be nil.
	describe func(path string) string
}

var _ AttachmentStore = (*localAttachmentStore)(nil)

// newLocalAttachmentStore returns the store of the directory dir, which keeps
// no files when dir is empty.
func newLocalAttachmentStore(dir string, describe func(path string) string) *localAttachmentStore {
	s := &localAttachmentStore{describe: describe}
	if dir != "" {
		s.dirs = sessiondir.New(dir)
	}
	return s
}

func (s *localAttachmentStore) Keep(_ context.Context, folder string, file contract.Attachment) (string, error) {
	if len(file.Data) > 0 {
		return s.put(folder, file.Data)
	}
	// [DATA-LOSS] the folder of another Session goes with it, and a message that named a file there would lose the file.
	if s.dirs == nil || !filepath.IsAbs(file.Path) || !s.dirs.OfAnother(folder, file.Path) {
		return file.Path, nil
	}
	data, err := os.ReadFile(file.Path)
	if errors.Is(err, fs.ErrNotExist) {
		// Describe refuses it and says that it is not there.
		return file.Path, nil
	}
	if err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	return s.put(folder, data)
}

// put writes data into folder, under a name its content gives, and returns
// where.
func (s *localAttachmentStore) put(folder string, data []byte) (string, error) {
	if s.dirs == nil {
		return "", models.ErrorOf(models.CodeInvalidArgument, "this Daemon keeps no files")
	}
	if _, err := s.dirs.Path(folder); err != nil {
		return "", models.ErrorOf(models.CodeInvalidArgument, "keep a file of the message: "+err.Error())
	}
	dir, err := s.dirs.Make(folder)
	if err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(dir, contract.PastedPrefix+hex.EncodeToString(sum[:keptNameBytes])+keptEndings[http.DetectContentType(data)])
	if err := atomicfile.Write(path, data, keptFileMode); err != nil {
		return "", fmt.Errorf("harness: keep a file of the message: %w", err)
	}
	return path, nil
}

func (s *localAttachmentStore) Describe(_ context.Context, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", models.ErrorOf(models.CodeInvalidArgument, "cannot attach relative path "+path)
	}
	if _, err := os.Stat(path); err != nil {
		// The last part of the message stands alone in a window, which shows it to a person who handed over several files.
		reason := "is not there"
		if pathErr, ok := errors.AsType[*fs.PathError](err); ok && !errors.Is(err, fs.ErrNotExist) {
			reason = "cannot be read (" + pathErr.Err.Error() + ")"
		}
		return "", models.ErrorOf(models.CodeInvalidArgument, "cannot attach: "+filepath.Base(path)+" "+reason)
	}
	if s.describe == nil {
		return "file", nil
	}
	return s.describe(path), nil
}

func (s *localAttachmentStore) Sweep(_ context.Context, active func() (map[string]bool, error)) error {
	if s.dirs == nil {
		return nil
	}
	return s.dirs.Sweep(func() (func(dir string) bool, error) {
		used, err := active()
		if err != nil {
			// [DATA-LOSS] a list that is not whole would take a Session's files; the next deletion sweeps again.
			return nil, fmt.Errorf("list the sessions whose files are kept: %w", err)
		}
		names := sessiondir.Names(used)
		return func(dir string) bool { return names[filepath.Base(dir)] }, nil
	})
}
